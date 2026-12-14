package tree

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Laratechs/poe2-db-mcp/internal/index"
)

// Feasibility bands for the marginal cost of a node, in points.
const (
	BandAdjacent = 5
	BandNearby   = 10
	BandDetour   = 20
)

// Band names how far a marginal cost is: adjacent, nearby, detour or
// across the tree.
func Band(cost int) string {
	switch {
	case cost <= BandAdjacent:
		return "adjacent"
	case cost <= BandNearby:
		return "nearby"
	case cost <= BandDetour:
		return "detour"
	default:
		return "across the tree"
	}
}

// Build is what a query knows about the character. Every field may be empty.
type Build struct {
	Class      *Class
	Ascendancy *Ascendancy
	Allocated  map[int]bool
}

func (b *Build) clone() *Build {
	c := *b
	c.Allocated = maps.Clone(b.Allocated)
	if c.Allocated == nil {
		c.Allocated = map[int]bool{}
	}
	return &c
}

func (b *Build) unlocked(u *Unlock) bool {
	if u == nil {
		return true
	}
	if u.Ascendancy != "" && (b.Ascendancy == nil || b.Ascendancy.ID != u.Ascendancy) {
		return false
	}
	if len(u.Nodes) == 0 {
		return true
	}
	return slices.ContainsFunc(u.Nodes, func(id int) bool { return b.Allocated[id] })
}

// passable reports whether a path may go through or end at n.
func (b *Build) passable(n *Node) bool {
	switch n.Kind {
	case Mastery, AnointOnly, ClassStart, AscendancyStart:
		return false
	}
	if n.Ascendancy != "" && (b.Ascendancy == nil || b.Ascendancy.Tree != n.Ascendancy) {
		return false
	}
	return b.unlocked(n.Unlock)
}

// bfs returns the distance (in points) from the nearest source to every
// node, -1 where unreachable, and the parent each node was reached from.
// Neighbours are visited in ID order, so equal-length paths come out the
// same on every run.
func (g *Graph) bfs(sources []int, b *Build) (dist, parent []int32) {
	dist = make([]int32, len(g.list))
	parent = make([]int32, len(g.list))
	for i := range dist {
		dist[i], parent[i] = -1, -1
	}
	srcs := slices.Clone(sources)
	slices.Sort(srcs)
	queue := make([]int32, 0, len(g.list))
	for _, s := range srcs {
		if n := g.Nodes[s]; n != nil && dist[n.idx] < 0 {
			dist[n.idx] = 0
			queue = append(queue, n.idx)
		}
	}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for _, v := range g.list[u].links {
			if dist[v] >= 0 || !b.passable(g.list[v]) {
				continue
			}
			dist[v], parent[v] = dist[u]+1, u
			queue = append(queue, v)
		}
	}
	return dist, parent
}

// pathTo walks parents back from id to a source, returning the new nodes
// in order from the source's neighbour to id, and the source.
func (g *Graph) pathTo(parent []int32, id int) (path []int, from int) {
	i := g.Nodes[id].idx
	for parent[i] >= 0 {
		path = append(path, g.list[i].ID)
		i = parent[i]
	}
	slices.Reverse(path)
	return path, g.list[i].ID
}

// StartDistance is the cost of id from a class start (-1 if unreachable
// without an ascendancy or other nodes).
func (g *Graph) StartDistance(start, id int) int {
	d, ok := g.fromStart[start]
	n := g.Nodes[id]
	if !ok || n == nil {
		return -1
	}
	return int(d[n.idx])
}

// Distance is the number of points from a to b, given the build's gates
// (-1 if b cannot be reached from a).
func (g *Graph) Distance(a, b int, build *Build) int {
	if g.Nodes[a] == nil || g.Nodes[b] == nil {
		return -1
	}
	dist, _ := g.bfs([]int{a}, build)
	return int(dist[g.Nodes[b].idx])
}

// NodeView is a node as a given class reads it.
type NodeView struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	Kind       Kind     `json:"kind"`
	Stats      []string `json:"stats,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Ascendancy string   `json:"ascendancy,omitempty"` // ascendancy name
	Overridden bool     `json:"class_override,omitempty"`
	BaseName   string   `json:"base_name,omitempty"` // the name other classes and poe2db's page use, when the override renames the node
}

// View returns n with the build's class and ascendancy overrides applied.
func (g *Graph) View(n *Node, b *Build) NodeView {
	v := NodeView{ID: n.ID, Name: n.Name, Kind: n.Kind, Stats: n.Stats, Tags: n.Tags}
	if b != nil && b.Ascendancy != nil && b.Ascendancy.Tree == n.Ascendancy {
		v.Ascendancy = b.Ascendancy.Name
	} else if a := g.Ascendancies[n.Ascendancy]; a != nil {
		v.Ascendancy = a.Name
	} else {
		v.Ascendancy = n.Ascendancy
	}
	apply := func(m map[int]Override) {
		if o, ok := m[n.ID]; ok {
			v.Name, v.Stats, v.Tags, v.Overridden = o.Name, o.Stats, o.Tags, true
		}
	}
	if b != nil && b.Class != nil {
		apply(b.Class.Overrides)
	}
	if b != nil && b.Ascendancy != nil {
		apply(b.Ascendancy.Overrides)
	}
	if v.Name != n.Name {
		v.BaseName = n.Name
	}
	return v
}

// name is n's name as b reads it.
func (g *Graph) name(n *Node, b *Build) string { return g.View(n, b).Name }

// variantClasses lists the classes (and ascendancies) whose overrides
// change n.
func (g *Graph) variantClasses(n *Node) []string {
	var out []string
	for _, c := range g.Classes {
		if o, ok := c.Overrides[n.ID]; ok {
			out = append(out, c.Name+": "+o.Name)
		}
		for _, a := range c.Ascendancies {
			if o, ok := a.Overrides[n.ID]; ok {
				out = append(out, a.Name+": "+o.Name)
			}
		}
	}
	return out
}

// ByName returns the IDs of the nodes with exactly this name (case and
// punctuation aside).
func (g *Graph) ByName(name string) []int { return g.byName[index.Normalize(name)] }

// Find resolves a node name or ID to node IDs. Names repeat ("Spell
// Damage"), so several IDs can come back. Base names always resolve, and
// so do the names b's class and ascendancy read nodes under ("Raw
// Destruction" for a Witch). A base name b reads differently, or another
// class's name for a node, resolves with a note naming both. A name that is
// not exact is resolved by fuzzy search, and note says so. b may be nil.
func (g *Graph) Find(q string, b *Build) (ids []int, note string, err error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, "", fmt.Errorf("node name is empty")
	}
	if id, err := strconv.Atoi(q); err == nil {
		if g.Nodes[id] == nil {
			return nil, "", fmt.Errorf("no node with ID %d in tree %s", id, g.Version)
		}
		return []int{id}, "", nil
	}
	if ids, note := g.exact(index.Normalize(q), q, b); len(ids) > 0 {
		return ids, note, nil
	}
	m := g.names.Search(q, "", 4)
	if len(m) == 0 {
		return nil, "", fmt.Errorf("no passive named %q in tree %s; check the spelling or use tree_nearby with a stat query", q, g.Version)
	}
	note = fmt.Sprintf("%q is not an exact node name; using %s (%s).", q, m[0].Name, m[0].Category)
	if len(m) > 1 {
		var others []string
		for _, o := range m[1:] {
			others = append(others, o.Name)
		}
		note += " Other matches: " + strings.Join(others, ", ") + "."
	}
	ids, more := g.exact(m[0].Slug, m[0].Name, b)
	return ids, joinNote(note, more), nil
}

// exact resolves a normalized name with no fuzzy matching: base names
// always, override names as b reads them, and other classes' override
// names only when nothing else matches.
func (g *Graph) exact(key, name string, b *Build) (ids []int, note string) {
	if key == "" {
		return nil, ""
	}
	reads := func(id int) bool { return index.Normalize(g.name(g.Nodes[id], b)) == key }
	ids = slices.Clone(g.byName[key])
	own := slices.ContainsFunc(ids, reads)
	for _, a := range g.byAlias[key] {
		if reads(a.Node) {
			ids, own = append(ids, a.Node), true
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	who := "the build"
	if b != nil && b.Ascendancy != nil {
		who = "the " + b.Ascendancy.Name
	} else if b != nil && b.Class != nil {
		who = "the " + b.Class.Name
	}
	if len(ids) > 0 {
		if own {
			return ids, ""
		}
		// A base name the build's class reads under another name.
		var as []string
		for _, id := range ids {
			if r := g.name(g.Nodes[id], b); !slices.Contains(as, r) {
				as = append(as, r)
			}
		}
		which := fmt.Sprintf("node %d", ids[0])
		if len(ids) > 1 {
			which = fmt.Sprintf("these %d nodes", len(ids))
		}
		return ids, fmt.Sprintf("%s is the base name; %s reads %s as %s.", name, who, which, strings.Join(as, " or "))
	}
	// Another class's (or ascendancy's) name for a node.
	byNode := map[int][]string{}
	for _, a := range g.byAlias[key] {
		if len(byNode[a.Node]) == 0 {
			ids = append(ids, a.Node)
		}
		byNode[a.Node] = append(byNode[a.Node], a.Who)
	}
	if len(ids) == 0 {
		return nil, ""
	}
	slices.Sort(ids)
	var parts []string
	for _, id := range ids {
		n := g.Nodes[id]
		p := fmt.Sprintf("%s is what the %s calls %s (node %d)", name, strings.Join(byNode[id], " and "), n.Name, id)
		if r := g.name(n, b); r != n.Name {
			p += fmt.Sprintf(", which %s reads as %s", who, r)
		}
		parts = append(parts, p)
	}
	return ids, fmt.Sprintf("%s. Pass class %s for that reading.", strings.Join(parts, "; "), byNode[ids[0]][0])
}

func joinNote(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + " " + b
}

// FindClass resolves a class name, an ascendancy name or ID, or a start
// label such as "Witch/Sorceress". The ascendancy is nil for a class.
func (g *Graph) FindClass(q string) (*Class, *Ascendancy, error) {
	k := index.Normalize(q)
	if k == "" {
		return nil, nil, nil
	}
	for _, c := range g.Classes {
		if index.Normalize(c.Name) == k {
			return c, nil, nil
		}
		for _, a := range c.Ascendancies {
			if index.Normalize(a.Name) == k || strings.EqualFold(a.ID, strings.TrimSpace(q)) {
				return c, a, nil
			}
		}
	}
	for _, s := range g.Starts {
		if index.Normalize(s.Label) == k {
			return s.Classes[0], nil, nil
		}
	}
	var names []string
	for _, c := range g.Classes {
		n := c.Name
		var as []string
		for _, a := range c.Ascendancies {
			as = append(as, a.Name)
		}
		if len(as) > 0 {
			n += " (" + strings.Join(as, ", ") + ")"
		}
		names = append(names, n)
	}
	return nil, nil, fmt.Errorf("no class or ascendancy %q. Classes (ascendancies): %s", q, strings.Join(names, "; "))
}

// why explains why n cannot be reached in build b.
func (g *Graph) why(n *Node, b *Build) string {
	switch n.Kind {
	case Mastery:
		return "a mastery: an empty decorative centre, not allocatable"
	case AnointOnly:
		return "has no links on the tree; it can only be anointed"
	case ClassStart, AscendancyStart:
		return "a starting point, not allocatable"
	}
	if n.Ascendancy != "" {
		a := g.Ascendancies[n.Ascendancy]
		name := n.Ascendancy
		if a != nil {
			name = a.Name + " (" + a.Class.Name + ")"
		}
		if b.Ascendancy == nil {
			return "in the " + name + " ascendancy; pass that ascendancy as the class to path to it"
		}
		if b.Ascendancy.Tree != n.Ascendancy {
			return "in the " + name + " ascendancy, not " + b.Ascendancy.Name
		}
	}
	if !b.unlocked(n.Unlock) {
		return "gated: " + g.unlockText(n.Unlock, b)
	}
	return "not connected to the build"
}

func (g *Graph) unlockText(u *Unlock, b *Build) string {
	var parts []string
	if u.Ascendancy != "" {
		name := u.Ascendancy
		if a := g.Ascendancies[u.Ascendancy]; a != nil {
			name = a.Name
		}
		parts = append(parts, "requires the "+name+" ascendancy")
	}
	if len(u.Nodes) > 0 {
		var names []string
		for _, id := range u.Nodes {
			if n := g.Nodes[id]; n != nil {
				names = append(names, g.name(n, b))
			}
		}
		parts = append(parts, "requires one of "+strings.Join(names, ", ")+" allocated")
	}
	return strings.Join(parts, " and ")
}

// Target is one thing to path to: a query and the nodes it names.
type Target struct {
	Query string
	IDs   []int
}

// Passes is what a path goes through on the way to its target.
type Passes struct {
	Notables   []string `json:"notables,omitempty"`
	Keystones  []string `json:"keystones,omitempty"`
	Sockets    int      `json:"jewel_sockets,omitempty"`
	Attributes int      `json:"attributes"`
	Small      []string `json:"small,omitempty"` // "Spell Damage ×2"
}

// Step connects one target to the growing build.
type Step struct {
	Target     string   `json:"target"`
	Node       NodeView `json:"node"`
	Cost       int      `json:"cost"`
	After      string   `json:"from"` // where the branch leaves the build
	Band       string   `json:"band"`
	Remaining  int      `json:"budget_left_before"`
	Path       []int    `json:"path"`
	Passes     Passes   `json:"passes"`
	Anoint     []string `json:"anoint,omitempty"` // recipe, when the target is far and can be anointed
	Ascendancy bool     `json:"ascendancy,omitempty"`
	Allocated  bool     `json:"already_allocated,omitempty"`
}

// Unreachable is a target that cannot be pathed to.
type Unreachable struct {
	Target string    `json:"target"`
	Node   *NodeView `json:"node,omitempty"`
	Reason string    `json:"reason"`
	Recipe []string  `json:"anoint,omitempty"`
}

// TagCount is one theme and how many nodes carry it.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// PathReport is the answer to tree_path.
type PathReport struct {
	Class       string        `json:"class"`
	Ascendancy  string        `json:"ascendancy,omitempty"`
	Start       string        `json:"start"`
	FromBuild   bool          `json:"from_allocated"`
	Spent       int           `json:"points_already_spent"`
	AscSpent    int           `json:"ascendancy_points_already_spent,omitempty"`
	Points      int           `json:"points"`
	AscPoints   int           `json:"ascendancy_points,omitempty"`
	Budget      int           `json:"budget"`
	AscBudget   int           `json:"ascendancy_budget"`
	Steps       []Step        `json:"steps"`
	Unreachable []Unreachable `json:"unreachable,omitempty"`
	Themes      []TagCount    `json:"themes_gained,omitempty"`
	Attributes  int           `json:"attribute_nodes"`
	Overrides   bool          `json:"class_overrides_applied"`
	Estimate    bool          `json:"estimate"` // greedy total over several targets: an upper bound
	Nodes       []int         `json:"nodes"`    // every new node, in allocation order
	Link        string        `json:"share_link,omitempty"`
}

// PlanPath connects every target to the build greedily: it repeatedly adds
// the cheapest remaining target by its shortest path from anything already
// allocated. Over several targets the total is an estimate (an upper bound
// on the minimum). Budgets of 0 mean the defaults.
func (g *Graph) PlanPath(b *Build, targets []Target, budget, ascBudget int) (*PathReport, error) {
	if b.Class == nil {
		return nil, fmt.Errorf("a class (or ascendancy) is needed to know where the build starts")
	}
	if budget <= 0 {
		budget = DefaultPoints
	}
	if ascBudget <= 0 {
		ascBudget = DefaultAscendancyPoints
	}
	work := b.clone()
	r := &PathReport{
		Class: b.Class.Name, Start: g.Nodes[b.Class.Start].Name, Budget: budget, AscBudget: ascBudget,
		Overrides: len(b.Class.Overrides) > 0 || (b.Ascendancy != nil && len(b.Ascendancy.Overrides) > 0),
		FromBuild: len(b.Allocated) > 0, Steps: []Step{},
	}
	mainSet := []int{b.Class.Start}
	var ascSet []int
	if b.Ascendancy != nil {
		r.Ascendancy = b.Ascendancy.Name
		ascSet = []int{b.Ascendancy.Start}
	}
	// landmark says where a branch leaves the build, and onPath which
	// earlier target's path a node was allocated for.
	landmark := map[int]string{b.Class.Start: "from the " + r.Start}
	onPath := map[int]string{}
	if b.Ascendancy != nil {
		landmark[b.Ascendancy.Start] = "from the " + b.Ascendancy.Name + " start"
	}
	for id := range b.Allocated {
		n := g.Nodes[id]
		if n == nil {
			continue
		}
		landmark[id] = "from allocated " + g.name(n, b)
		if n.Ascendancy == "" {
			mainSet = append(mainSet, id)
			r.Spent++
		} else {
			ascSet = append(ascSet, id)
			r.AscSpent++
		}
	}

	remaining := slices.Clone(targets)
	themes := map[string]int{}
	for len(remaining) > 0 {
		dMain, pMain := g.bfs(mainSet, work)
		var dAsc, pAsc []int32
		if len(ascSet) > 0 {
			dAsc, pAsc = g.bfs(ascSet, work)
		}
		best, bestID, bestDist := -1, 0, int32(-1)
		for i, t := range remaining {
			for _, id := range t.IDs {
				n := g.Nodes[id]
				d := int32(-1)
				switch {
				case work.Allocated[id]:
					d = 0
				case n.Ascendancy == "":
					d = dMain[n.idx]
				case dAsc != nil:
					d = dAsc[n.idx]
				}
				if d >= 0 && (bestDist < 0 || d < bestDist || (d == bestDist && i == best && id < bestID)) {
					best, bestID, bestDist = i, id, d
				}
			}
		}
		if best < 0 {
			break
		}
		t := remaining[best]
		remaining = slices.Delete(remaining, best, best+1)
		n := g.Nodes[bestID]
		st := Step{Target: t.Query, Node: g.View(n, work), Ascendancy: n.Ascendancy != ""}
		if work.Allocated[bestID] {
			st.Allocated, st.After, st.Band = true, "already allocated", Band(0)
			if p := onPath[bestID]; p != "" && !b.Allocated[bestID] {
				st.After = "already on the path to " + p
			}
			r.Steps = append(r.Steps, st)
			continue
		}
		parent := pMain
		if st.Ascendancy {
			parent = pAsc
		}
		path, from := g.pathTo(parent, bestID)
		st.Cost, st.Path, st.After, st.Band = len(path), path, landmark[from], Band(len(path))
		if st.After == "" {
			st.After = "from " + g.name(g.Nodes[from], work)
		}
		if st.Ascendancy {
			st.Remaining = ascBudget - r.AscSpent - r.AscPoints
			r.AscPoints += st.Cost
		} else {
			st.Remaining = budget - r.Spent - r.Points
			r.Points += st.Cost
		}
		for i, id := range path {
			pn := g.Nodes[id]
			work.Allocated[id] = true
			landmark[id] = "off the path to " + st.Node.Name
			onPath[id] = st.Node.Name
			if st.Ascendancy {
				ascSet = append(ascSet, id)
			} else {
				mainSet = append(mainSet, id)
			}
			r.Nodes = append(r.Nodes, id)
			v := g.View(pn, work)
			if pn.Kind == Attribute {
				r.Attributes++
				st.Passes.Attributes++
				continue
			}
			for _, tag := range v.Tags {
				themes[tag]++
			}
			if i == len(path)-1 {
				continue
			}
			switch pn.Kind {
			case Notable:
				st.Passes.Notables = append(st.Passes.Notables, v.Name)
			case Keystone:
				st.Passes.Keystones = append(st.Passes.Keystones, v.Name)
			case JewelSocket:
				st.Passes.Sockets++
			default:
				st.Passes.Small = append(st.Passes.Small, v.Name)
			}
		}
		landmark[bestID] = "after " + st.Node.Name
		st.Passes.Small = countNames(st.Passes.Small)
		if st.Cost > BandNearby && len(n.Recipe) > 0 {
			st.Anoint = RecipeNames(n.Recipe)
		}
		r.Steps = append(r.Steps, st)
	}
	for _, t := range remaining {
		r.Unreachable = append(r.Unreachable, g.unreachable(t, work))
	}
	r.Themes = sortedCounts(themes)
	r.Estimate = len(r.Steps) > 1
	return r, nil
}

func (g *Graph) unreachable(t Target, b *Build) Unreachable {
	u := Unreachable{Target: t.Query, Reason: "not found"}
	if len(t.IDs) == 0 {
		return u
	}
	// Repeated names share a reason in practice; explain the first.
	n := g.Nodes[t.IDs[0]]
	v := g.View(n, b)
	u.Node, u.Reason = &v, g.why(n, b)
	if len(n.Recipe) > 0 {
		u.Recipe = RecipeNames(n.Recipe)
	}
	return u
}

func countNames(names []string) []string {
	counts := map[string]int{}
	var order []string
	for _, n := range names {
		if counts[n] == 0 {
			order = append(order, n)
		}
		counts[n]++
	}
	out := make([]string, 0, len(order))
	for _, n := range order {
		if counts[n] > 1 {
			n = fmt.Sprintf("%s ×%d", n, counts[n])
		}
		out = append(out, n)
	}
	return out
}

func sortedCounts(m map[string]int) []TagCount {
	out := make([]TagCount, 0, len(m))
	for t, c := range m {
		out = append(out, TagCount{t, c})
	}
	slices.SortFunc(out, func(a, b TagCount) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Tag, b.Tag)) })
	return out
}

// RecipeNames turns anoint recipe IDs such as PotentLiquidContempt into
// words: Potent Liquid Contempt.
func RecipeNames(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		var b strings.Builder
		for j, r := range id {
			if j > 0 && unicode.IsUpper(r) {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
		}
		out[i] = b.String()
	}
	return out
}

// Hit is a node found near a build.
type Hit struct {
	Node NodeView `json:"node"`
	Dist int      `json:"points"`
}

// NearbyReport is one page of the answer to tree_nearby.
type NearbyReport struct {
	From    string `json:"from"`
	Within  int    `json:"within"`
	Kinds   []Kind `json:"kinds"`
	Query   string `json:"query,omitempty"`
	Hits    []Hit  `json:"results"`
	Offset  int    `json:"offset"`
	Next    int    `json:"next_offset"` // -1 when there is no more
	Total   int    `json:"total"`
	Nearest *Hit   `json:"nearest_beyond,omitempty"`
}

// Matcher returns a filter for Nearby: nodes of any of kinds (notables and
// keystones when empty) whose name, stats or theme tags match query.
func Matcher(kinds []Kind, query string) func(NodeView) bool {
	if len(kinds) == 0 {
		kinds = []Kind{Notable, Keystone}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	compact := strings.ReplaceAll(q, " ", "")
	return func(v NodeView) bool {
		if !slices.Contains(kinds, v.Kind) {
			return false
		}
		if q == "" {
			return true
		}
		for _, t := range v.Tags {
			if strings.HasPrefix(strings.ToLower(t), compact) {
				return true
			}
		}
		if strings.Contains(strings.ToLower(v.Name), q) {
			return true
		}
		for _, s := range v.Stats {
			if strings.Contains(strings.ToLower(s), q) {
				return true
			}
		}
		return false
	}
}

// Sources is where a build's paths can start: the class start, the
// ascendancy start, and every allocated node.
func (b *Build) Sources() []int {
	var out []int
	if b.Class != nil {
		out = append(out, b.Class.Start)
	}
	if b.Ascendancy != nil {
		out = append(out, b.Ascendancy.Start)
	}
	for id := range b.Allocated {
		out = append(out, id)
	}
	return out
}

// Nearby lists the unallocated nodes that match, reachable from sources
// within the given number of points, cheapest first. When none are that
// close, nearest is the closest match beyond the limit.
func (g *Graph) Nearby(b *Build, sources []int, within int, match func(NodeView) bool) (hits []Hit, nearest *Hit) {
	dist, _ := g.bfs(sources, b)
	for _, n := range g.list {
		d := int(dist[n.idx])
		if d <= 0 || b.Allocated[n.ID] {
			continue
		}
		v := g.View(n, b)
		if !match(v) {
			continue
		}
		h := Hit{Node: v, Dist: d}
		if d <= within {
			hits = append(hits, h)
		} else if nearest == nil || d < nearest.Dist || (d == nearest.Dist && v.Name < nearest.Node.Name) {
			nearest = &h
		}
	}
	slices.SortFunc(hits, func(a, b Hit) int {
		return cmp.Or(a.Dist-b.Dist, cmp.Compare(a.Node.Name, b.Node.Name), a.Node.ID-b.Node.ID)
	})
	if len(hits) > 0 {
		nearest = nil
	}
	return hits, nearest
}

// StartDist is a node's cost from one class start.
type StartDist struct {
	Start  string `json:"start"`
	Points int    `json:"points"` // -1: not reachable without an ascendancy or other nodes
}

// NodeReport is the answer to tree_node, for one node.
type NodeReport struct {
	Node         NodeView    `json:"node"`
	Unlock       string      `json:"gated,omitempty"`
	Unreachable  string      `json:"unreachable,omitempty"`
	Recipe       []string    `json:"anoint,omitempty"`
	GrantsSkill  string      `json:"grants_skill,omitempty"`
	GrantsPoints int         `json:"grants_points,omitempty"`
	WeaponPoints int         `json:"weapon_set_points,omitempty"`
	Choices      []Choice    `json:"choices,omitempty"`
	FromStarts   []StartDist `json:"from_class_starts,omitempty"`
	FromAscStart int         `json:"from_ascendancy_start,omitempty"`
	FromClass    *StartDist  `json:"from_class,omitempty"`
	Nearest      []Hit       `json:"nearest,omitempty"`
	Variants     []string    `json:"class_variants,omitempty"` // other classes' readings, when no class is given
	Page         string      `json:"page,omitempty"`           // the node's poe2db.tw page, when the index has one
}

// Describe reports one node: what it does for the build's class, where it
// sits, and the notables, keystones and jewel sockets nearest to it.
func (g *Graph) Describe(id int, b *Build) NodeReport {
	n := g.Nodes[id]
	nb := b.clone()
	if n.Ascendancy != "" && (nb.Ascendancy == nil || nb.Ascendancy.Tree != n.Ascendancy) {
		// Look around the node inside its own ascendancy.
		if a := g.Ascendancies[n.Ascendancy]; a != nil {
			nb.Ascendancy = a
		}
	}
	r := NodeReport{
		Node: g.View(n, b), GrantsSkill: n.GrantsSkill, GrantsPoints: n.GrantsPoints,
		WeaponPoints: n.WeaponPoints, Choices: n.Choices,
	}
	if len(n.Recipe) > 0 {
		r.Recipe = RecipeNames(n.Recipe)
	}
	if n.Unlock != nil {
		r.Unlock = g.unlockText(n.Unlock, b)
	}
	switch n.Kind {
	case Mastery, AnointOnly:
		r.Unreachable = g.why(n, b)
	}
	if b.Class == nil {
		r.Variants = g.variantClasses(n)
	}
	if n.Ascendancy == "" {
		for _, s := range g.Starts {
			r.FromStarts = append(r.FromStarts, StartDist{Start: s.Label, Points: g.StartDistance(s.Node, id)})
		}
		if b.Class != nil {
			d := g.Distance(b.Class.Start, id, nb)
			r.FromClass = &StartDist{Start: b.Class.Name, Points: d}
		}
	} else if a := g.Ascendancies[n.Ascendancy]; a != nil {
		r.FromAscStart = g.Distance(a.Start, id, nb)
	}

	dist, _ := g.bfs([]int{id}, nb)
	limits := map[Kind]int{Notable: 6, Keystone: 4, JewelSocket: 2}
	var hits []Hit
	for _, m := range g.list {
		d := int(dist[m.idx])
		if d <= 0 || limits[m.Kind] == 0 {
			continue
		}
		hits = append(hits, Hit{Node: g.View(m, b), Dist: d})
	}
	slices.SortFunc(hits, func(a, b Hit) int {
		return cmp.Or(a.Dist-b.Dist, cmp.Compare(a.Node.Name, b.Node.Name), a.Node.ID-b.Node.ID)
	})
	taken := map[Kind]int{}
	for _, h := range hits {
		if taken[h.Node.Kind] < limits[h.Node.Kind] {
			taken[h.Node.Kind]++
			h.Node.Stats, h.Node.Tags = nil, nil
			r.Nearest = append(r.Nearest, h)
		}
	}
	return r
}

// KeystoneDist is a keystone's cost from each class start.
type KeystoneDist struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Points []int  `json:"points"` // per start, in Overview.Starts order
}

// StartInfo is one class start and the classes sharing it.
type StartInfo struct {
	Label   string      `json:"label"`
	Classes []ClassInfo `json:"classes"`
}

// ClassInfo is a class's attributes and ascendancies.
type ClassInfo struct {
	Name         string   `json:"name"`
	Str          int      `json:"str"`
	Dex          int      `json:"dex"`
	Int          int      `json:"int"`
	Ascendancies []string `json:"ascendancies,omitempty"`
	Overrides    int      `json:"overridden_nodes,omitempty"`
}

// Overview is the answer to tree_overview.
type Overview struct {
	Version   string         `json:"version"`
	Starts    []StartInfo    `json:"starts"`
	Budget    int            `json:"budget"`
	AscBudget int            `json:"ascendancy_budget"`
	Counts    map[string]int `json:"counts"`
	SortedBy  string         `json:"sorted_by,omitempty"`
	Keystones []KeystoneDist `json:"keystones"`
}

// Overview maps the tree: starts, classes, budgets, and every keystone's
// cost from each start, sorted by cost from c's start when c is given.
func (g *Graph) Overview(c *Class) Overview {
	o := Overview{Version: g.Version, Budget: DefaultPoints, AscBudget: DefaultAscendancyPoints, Counts: map[string]int{}}
	col := -1
	for i, s := range g.Starts {
		si := StartInfo{Label: s.Label}
		for _, cl := range s.Classes {
			ci := ClassInfo{Name: cl.Name, Str: cl.Str, Dex: cl.Dex, Int: cl.Int, Overrides: len(cl.Overrides)}
			for _, a := range cl.Ascendancies {
				ci.Ascendancies = append(ci.Ascendancies, a.Name)
			}
			si.Classes = append(si.Classes, ci)
			if c == cl {
				col = i
			}
		}
		o.Starts = append(o.Starts, si)
	}
	for _, n := range g.list {
		if n.Ascendancy == "" {
			o.Counts["main tree nodes"]++
		}
		switch n.Kind {
		case Keystone:
			kd := KeystoneDist{ID: n.ID, Name: n.Name}
			for _, s := range g.Starts {
				kd.Points = append(kd.Points, g.StartDistance(s.Node, n.ID))
			}
			o.Keystones = append(o.Keystones, kd)
			o.Counts["keystones"]++
		case Notable:
			if n.Ascendancy == "" {
				o.Counts["notables"]++
			} else {
				o.Counts["ascendancy notables"]++
			}
		case JewelSocket:
			o.Counts["jewel sockets"]++
		case AnointOnly:
			o.Counts["anoint-only notables"]++
		}
	}
	slices.SortFunc(o.Keystones, func(a, b KeystoneDist) int {
		if col >= 0 {
			if d := cmp.Compare(a.Points[col], b.Points[col]); d != 0 {
				return d
			}
		}
		return cmp.Compare(a.Name, b.Name)
	})
	if col >= 0 {
		o.SortedBy = g.Starts[col].Label
	}
	return o
}

// Pair is the distance between two allocated nodes.
type Pair struct {
	A      string `json:"a"`
	B      string `json:"b"`
	Points int    `json:"points"`
}

// BuildReport is the answer to tree_build.
type BuildReport struct {
	Class        string     `json:"class"`
	Ascendancy   string     `json:"ascendancy,omitempty"`
	Points       int        `json:"points"`
	AscPoints    int        `json:"ascendancy_points"`
	Budget       int        `json:"budget"`
	AscBudget    int        `json:"ascendancy_budget"`
	Keystones    []string   `json:"keystones,omitempty"`
	Notables     []string   `json:"notables,omitempty"`
	AscNotables  []string   `json:"ascendancy_notables,omitempty"`
	Sockets      int        `json:"jewel_sockets"`
	Attributes   int        `json:"attribute_nodes"`
	Themes       []TagCount `json:"themes,omitempty"`
	Distances    []Pair     `json:"keystone_distances,omitempty"`
	Disconnected []string   `json:"disconnected,omitempty"`
	Unknown      []int      `json:"unknown_ids,omitempty"`
}

// Summarize describes an allocated build.
func (g *Graph) Summarize(b *Build, budget, ascBudget int) BuildReport {
	if budget <= 0 {
		budget = DefaultPoints
	}
	if ascBudget <= 0 {
		ascBudget = DefaultAscendancyPoints
	}
	r := BuildReport{Budget: budget, AscBudget: ascBudget}
	if b.Class != nil {
		r.Class = b.Class.Name
	}
	if b.Ascendancy != nil {
		r.Ascendancy = b.Ascendancy.Name
	}
	ids := slices.Sorted(maps.Keys(b.Allocated))
	themes := map[string]int{}
	var keystones []int
	for _, id := range ids {
		n := g.Nodes[id]
		if n == nil {
			r.Unknown = append(r.Unknown, id)
			continue
		}
		v := g.View(n, b)
		if n.Ascendancy == "" {
			r.Points++
		} else {
			r.AscPoints++
		}
		switch n.Kind {
		case Keystone:
			r.Keystones = append(r.Keystones, v.Name)
			keystones = append(keystones, id)
		case Notable:
			if n.Ascendancy == "" {
				r.Notables = append(r.Notables, v.Name)
			} else {
				r.AscNotables = append(r.AscNotables, v.Name)
			}
		case JewelSocket:
			r.Sockets++
		case Attribute:
			r.Attributes++
			continue
		}
		for _, t := range v.Tags {
			themes[t]++
		}
	}
	r.Themes = sortedCounts(themes)
	slices.Sort(r.Keystones)
	slices.Sort(r.Notables)
	slices.Sort(r.AscNotables)
	for i, a := range keystones {
		for _, c := range keystones[i+1:] {
			r.Distances = append(r.Distances, Pair{A: g.name(g.Nodes[a], b), B: g.name(g.Nodes[c], b), Points: g.Distance(a, c, b)})
		}
	}

	// Connected: reachable from a start through allocated nodes only.
	if b.Class != nil {
		only := &Build{Class: b.Class, Ascendancy: b.Ascendancy, Allocated: b.Allocated}
		reach := map[int]bool{}
		queue := []int{b.Class.Start}
		if b.Ascendancy != nil {
			queue = append(queue, b.Ascendancy.Start)
		}
		for len(queue) > 0 {
			u := queue[0]
			queue = queue[1:]
			for _, v := range g.Nodes[u].Links {
				if !reach[v] && b.Allocated[v] && only.passable(g.Nodes[v]) {
					reach[v] = true
					queue = append(queue, v)
				}
			}
		}
		for _, id := range ids {
			if n := g.Nodes[id]; n != nil && !reach[id] {
				r.Disconnected = append(r.Disconnected, g.name(n, b))
			}
		}
	}
	return r
}
