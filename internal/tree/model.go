// Package tree loads poe2db.tw's copy of the Path of Exile 2 passive skill
// tree and answers locality questions about it: how many points a node costs
// from a class start or a build, what a path passes through, and what is
// nearby. The graph is read-only after Parse, so queries need no locking.
package tree

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Laratechs/poe2-db-mcp/internal/index"
)

// Default point budgets. Tree 1.0 has no points block; poe2db's own script
// falls back to these.
const (
	DefaultPoints           = 123
	DefaultAscendancyPoints = 8
)

// Kind is what a node is.
type Kind int

const (
	Small Kind = iota
	Notable
	Keystone
	JewelSocket
	Attribute
	ClassStart
	AscendancyStart
	Mastery
	AnointOnly
)

var kindNames = [...]string{"small", "notable", "keystone", "jewel socket", "attribute", "class start", "ascendancy start", "mastery", "anoint-only notable"}

func (k Kind) String() string { return kindNames[k] }

// MarshalText makes kinds read as words in JSON.
func (k Kind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// UnmarshalText reads a kind written by MarshalText.
func (k *Kind) UnmarshalText(b []byte) error {
	for i, n := range kindNames {
		if string(b) == n {
			*k = Kind(i)
			return nil
		}
	}
	return fmt.Errorf("unknown node kind %q", b)
}

// ParseKind reads a kind name, accepting plurals and "jewel"/"socket".
func ParseKind(s string) (Kind, bool) {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), "s")
	switch s {
	case "jewel", "socket", "jewel socket", "jewel_socket", "jewelsocket":
		return JewelSocket, true
	case "attribute":
		return Attribute, true
	case "small", "small passive":
		return Small, true
	}
	for i, n := range kindNames {
		if s == n {
			return Kind(i), true
		}
	}
	return 0, false
}

// Unlock is what a gated node needs before it can be allocated.
type Unlock struct {
	Ascendancy string `json:"ascendancy,omitempty"` // ascendancy ID, e.g. Druid1
	Nodes      []int  `json:"nodes,omitempty"`      // any one of these allocated
}

// Choice is one option of a multiple-choice node.
type Choice struct {
	Stats       []string `json:"stats,omitempty"`
	GrantsSkill string   `json:"grants_skill,omitempty"`
}

// Node is one passive skill.
type Node struct {
	ID           int      `json:"id"`
	Name         string   `json:"name"`
	Kind         Kind     `json:"kind"`
	Stats        []string `json:"stats,omitempty"` // markup removed
	Tags         []string `json:"tags,omitempty"`  // theme keywords from the stat markup
	Ascendancy   string   `json:"ascendancy,omitempty"`
	X            float64  `json:"-"`
	Y            float64  `json:"-"`
	Links        []int    `json:"-"`
	Recipe       []string `json:"recipe,omitempty"`
	Unlock       *Unlock  `json:"unlock,omitempty"`
	GrantsSkill  string   `json:"grants_skill,omitempty"`
	GrantsPoints int      `json:"grants_points,omitempty"`
	WeaponPoints int      `json:"weapon_points,omitempty"`
	Free         bool     `json:"free,omitempty"`
	Choices      []Choice `json:"choices,omitempty"`

	idx   int32   // position in Graph.list
	links []int32 // Links as list positions
}

// Override is a class's replacement for a node's name and stats.
type Override struct {
	Name  string   `json:"name"`
	Stats []string `json:"stats"`
	Tags  []string `json:"tags,omitempty"`
}

// Ascendancy is one ascendancy subtree.
type Ascendancy struct {
	ID        string           `json:"id"` // e.g. Witch3
	Name      string           `json:"name"`
	Slot      int              `json:"slot"` // 1-based position in the class's list, placeholders included; share links use it
	Tree      string           `json:"tree"` // ID of the subtree it allocates in: its own, or a base one it overrides
	Class     *Class           `json:"-"`
	Start     int              `json:"start"`
	Overrides map[int]Override `json:"-"`
}

// Class is a character class.
type Class struct {
	Index        int              `json:"index"`
	Name         string           `json:"name"`
	Str          int              `json:"str"`
	Dex          int              `json:"dex"`
	Int          int              `json:"int"`
	Start        int              `json:"start"`
	Ascendancies []*Ascendancy    `json:"ascendancies"`
	Overrides    map[int]Override `json:"-"`
}

// classAlias is a name one class or ascendancy reads a node under.
type classAlias struct {
	Node int
	Who  string // class or ascendancy name
}

// Start is a class start node, shared by a pair of classes.
type Start struct {
	Node    int      `json:"node"`
	Label   string   `json:"label"` // e.g. Witch/Sorceress
	Classes []*Class `json:"-"`
}

// Graph is a parsed passive tree.
type Graph struct {
	Version      string
	Nodes        map[int]*Node
	Classes      []*Class
	Starts       []*Start
	Ascendancies map[string]*Ascendancy // by ID

	list      []*Node
	byName    map[string][]int        // normalized base name → node IDs, ascending
	byAlias   map[string][]classAlias // normalized override name → the nodes it renames
	names     *index.Index            // unique base and override names, for fuzzy lookup
	fromStart map[int][]int32         // class start node → distance to every list position
}

// Raw JSON shapes, kept to the fields the graph needs. Strip marshals
// these to produce the test fixture, so anything not here is dropped.
type rawTree struct {
	Tree           string                 `json:"tree,omitempty"`
	Classes        []rawClass             `json:"classes"`
	Nodes          map[string]rawNode     `json:"nodes"`
	SkillOverrides map[string]rawOverride `json:"skillOverrides,omitempty"`
	Points         *rawPoints             `json:"points,omitempty"`
}

type rawPoints struct {
	TotalPoints      int `json:"totalPoints"`
	AscendancyPoints int `json:"ascendancyPoints"`
}

type rawClass struct {
	Name          string          `json:"name"`
	BaseStr       int             `json:"base_str"`
	BaseDex       int             `json:"base_dex"`
	BaseInt       int             `json:"base_int"`
	Ascendancies  []rawAscendancy `json:"ascendancies"`
	OverridePairs json.RawMessage `json:"overridePairs,omitempty"`
}

type rawAscendancy struct {
	ID            string          `json:"id"`
	Name          *string         `json:"name"`
	OverridePairs json.RawMessage `json:"overridePairs,omitempty"`
}

type rawOverride struct {
	Name  string   `json:"name"`
	Stats []string `json:"stats"`
}

type rawSkill struct {
	TypeLine string `json:"typeLine"`
}

type rawVariant struct {
	Effect       int       `json:"effect,omitempty"`
	Stats        []string  `json:"stats,omitempty"`
	GrantedSkill *rawSkill `json:"grantedSkill,omitempty"`
}

type rawUnlock struct {
	Nodes      []int  `json:"nodes,omitempty"`
	Ascendancy string `json:"ascendancy,omitempty"`
}

type rawNode struct {
	Skill                      int             `json:"skill,omitempty"`
	Name                       string          `json:"name,omitempty"`
	Stats                      []string        `json:"stats,omitempty"`
	Group                      int             `json:"group,omitempty"`
	X                          float64         `json:"x,omitempty"`
	Y                          float64         `json:"y,omitempty"`
	Out                        []string        `json:"out"`
	In                         []string        `json:"in"`
	IsNotable                  bool            `json:"isNotable,omitempty"`
	IsKeystone                 bool            `json:"isKeystone,omitempty"`
	IsMastery                  bool            `json:"isMastery,omitempty"`
	IsJewelSocket              bool            `json:"isJewelSocket,omitempty"`
	IsGenericAttribute         bool            `json:"isGenericAttribute,omitempty"`
	IsAscendancyStart          bool            `json:"isAscendancyStart,omitempty"`
	IsBlighted                 bool            `json:"isBlighted,omitempty"`
	IsFree                     bool            `json:"isFree,omitempty"`
	IsMultipleChoice           bool            `json:"isMultipleChoice,omitempty"`
	IsMultipleChoiceOption     bool            `json:"isMultipleChoiceOption,omitempty"`
	ClassStartIndex            json.RawMessage `json:"classStartIndex,omitempty"`
	AscendancyName             string          `json:"ascendancyName,omitempty"`
	Recipe                     []string        `json:"recipe,omitempty"`
	UnlockConstraint           *rawUnlock      `json:"unlockConstraint,omitempty"`
	GrantedSkill               *rawSkill       `json:"grantedSkill,omitempty"`
	GrantedPassivePoints       int             `json:"grantedPassivePoints,omitempty"`
	PassivePointsGranted       int             `json:"passivePointsGranted,omitempty"`
	WeaponPassivePointsGranted int             `json:"weaponPassivePointsGranted,omitempty"`
	VariantEffects             []rawVariant    `json:"variantEffects,omitempty"`
}

// Parse builds a graph from poe2db.tw's data_us.json.
func Parse(data []byte, version string) (*Graph, error) {
	var raw rawTree
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse tree %s: %w", version, err)
	}
	if len(raw.Nodes) == 0 || len(raw.Classes) == 0 {
		return nil, fmt.Errorf("parse tree %s: no nodes or classes; the data format may have changed", version)
	}
	g := &Graph{Version: version, Nodes: make(map[int]*Node, len(raw.Nodes)), Ascendancies: map[string]*Ascendancy{}}

	for i, rc := range raw.Classes {
		c := &Class{Index: i, Name: rc.Name, Str: rc.BaseStr, Dex: rc.BaseDex, Int: rc.BaseInt}
		c.Overrides = overrides(rc.OverridePairs, raw.SkillOverrides)
		for slot, ra := range rc.Ascendancies {
			if ra.Name == nil || *ra.Name == "" {
				continue // placeholder slot, e.g. Ranger2
			}
			a := &Ascendancy{ID: ra.ID, Name: *ra.Name, Slot: slot + 1, Tree: ra.ID, Class: c, Overrides: overrides(ra.OverridePairs, raw.SkillOverrides)}
			c.Ascendancies = append(c.Ascendancies, a)
			g.Ascendancies[a.ID] = a
		}
		g.Classes = append(g.Classes, c)
	}

	for key, rn := range raw.Nodes {
		if key == "root" {
			continue
		}
		id, err := strconv.Atoi(key)
		if err != nil {
			continue
		}
		n := &Node{
			ID: id, Name: strings.TrimSpace(rn.Name), Ascendancy: rn.AscendancyName,
			X: rn.X, Y: rn.Y, Recipe: rn.Recipe, Free: rn.IsFree,
			GrantsPoints: rn.GrantedPassivePoints + rn.PassivePointsGranted, WeaponPoints: rn.WeaponPassivePointsGranted,
		}
		n.Stats, n.Tags = CleanStats(rn.Stats)
		n.Name, _ = cleanText(n.Name)
		if rn.GrantedSkill != nil {
			n.GrantsSkill = rn.GrantedSkill.TypeLine
		}
		for _, v := range rn.VariantEffects {
			ch := Choice{}
			ch.Stats, _ = CleanStats(v.Stats)
			if v.GrantedSkill != nil {
				ch.GrantsSkill = v.GrantedSkill.TypeLine
			}
			n.Choices = append(n.Choices, ch)
		}
		if u := rn.UnlockConstraint; u != nil {
			n.Unlock = &Unlock{Ascendancy: u.Ascendancy, Nodes: u.Nodes}
		}
		starts := classStarts(rn.ClassStartIndex)
		switch {
		case len(starts) > 0:
			n.Kind = ClassStart
			s := &Start{Node: id}
			var names []string
			for _, ci := range starts {
				if ci >= 0 && ci < len(g.Classes) {
					g.Classes[ci].Start = id
					s.Classes = append(s.Classes, g.Classes[ci])
					names = append(names, g.Classes[ci].Name)
				}
			}
			s.Label = strings.Join(names, "/")
			n.Name = s.Label + " start"
			g.Starts = append(g.Starts, s)
		case rn.IsAscendancyStart:
			n.Kind = AscendancyStart
			if a := g.Ascendancies[rn.AscendancyName]; a != nil {
				a.Start = id
				n.Name = a.Name + " start"
			}
		case rn.IsMastery:
			n.Kind = Mastery
		case rn.IsBlighted:
			n.Kind = AnointOnly
		case rn.IsKeystone:
			n.Kind = Keystone
		case rn.IsJewelSocket:
			n.Kind = JewelSocket
		case rn.IsNotable || rn.IsMultipleChoice || rn.IsMultipleChoiceOption:
			n.Kind = Notable
		case rn.IsGenericAttribute:
			n.Kind = Attribute
		}
		g.Nodes[id] = n
	}
	if len(g.Starts) == 0 {
		return nil, fmt.Errorf("parse tree %s: no class start nodes", version)
	}
	// A variant ascendancy without a subtree of its own (Abyssal Lich,
	// Witch3b) allocates in its base's subtree (Witch3), with overrides.
	for _, a := range g.Ascendancies {
		if a.Start != 0 {
			continue
		}
		base := g.Ascendancies[strings.TrimRightFunc(a.ID, unicode.IsLetter)]
		if base == nil || base.Start == 0 {
			return nil, fmt.Errorf("parse tree %s: ascendancy %s has no start node", version, a.ID)
		}
		a.Tree, a.Start = base.ID, base.Start
	}
	slices.SortFunc(g.Starts, func(a, b *Start) int { return a.Classes[0].Index - b.Classes[0].Index })

	// Links are undirected. They never cross between the main tree and an
	// ascendancy (or between ascendancies), and never touch masteries,
	// matching what poe2db's canvas draws and paths through.
	for key, rn := range raw.Nodes {
		id, err := strconv.Atoi(key)
		if err != nil {
			continue
		}
		a := g.Nodes[id]
		for _, o := range slices.Concat(rn.Out, rn.In) {
			oid, err := strconv.Atoi(o)
			b := g.Nodes[oid]
			if err != nil || b == nil || b == a || a.Ascendancy != b.Ascendancy || a.Kind == Mastery || b.Kind == Mastery {
				continue
			}
			a.Links = append(a.Links, oid)
			b.Links = append(b.Links, id)
		}
	}

	g.list = make([]*Node, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		slices.Sort(n.Links)
		n.Links = slices.Compact(n.Links)
		g.list = append(g.list, n)
	}
	slices.SortFunc(g.list, func(a, b *Node) int { return a.ID - b.ID })
	for i, n := range g.list {
		n.idx = int32(i)
	}
	g.byName = map[string][]int{}
	var entries []index.Entry
	for _, n := range g.list {
		n.links = make([]int32, len(n.Links))
		for i, l := range n.Links {
			n.links[i] = g.Nodes[l].idx
		}
		key := index.Normalize(n.Name)
		if key == "" {
			continue
		}
		if len(g.byName[key]) == 0 {
			entries = append(entries, index.Entry{Name: n.Name, Slug: key, Category: n.Kind.String()})
		}
		g.byName[key] = append(g.byName[key], n.ID)
	}
	// Override names resolve too: tools print them, so a model passes them
	// back. A name that is also a base name keeps its base-name entry.
	g.byAlias = map[string][]classAlias{}
	alias := func(who string, m map[int]Override) {
		for _, id := range slices.Sorted(maps.Keys(m)) {
			n, key := g.Nodes[id], index.Normalize(m[id].Name)
			if n == nil || key == "" || key == index.Normalize(n.Name) {
				continue
			}
			if len(g.byName[key]) == 0 && len(g.byAlias[key]) == 0 {
				entries = append(entries, index.Entry{Name: m[id].Name, Slug: key, Category: n.Kind.String()})
			}
			g.byAlias[key] = append(g.byAlias[key], classAlias{Node: id, Who: who})
		}
	}
	for _, c := range g.Classes {
		alias(c.Name, c.Overrides)
		for _, a := range c.Ascendancies {
			alias(a.Name, a.Overrides)
		}
	}
	g.names = index.New(entries)

	g.fromStart = map[int][]int32{}
	for _, s := range g.Starts {
		g.fromStart[s.Node], _ = g.bfs([]int{s.Node}, &Build{})
	}
	return g, nil
}

func classStarts(raw json.RawMessage) []int {
	if len(raw) == 0 {
		return nil
	}
	var many []int
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	var one int
	if json.Unmarshal(raw, &one) == nil {
		return []int{one}
	}
	return nil
}

// overrides reads an overridePairs object (node → skillOverrides key). The
// field is an empty array, not an object, when there are none.
func overrides(raw json.RawMessage, table map[string]rawOverride) map[int]Override {
	var pairs map[string]int
	if len(raw) == 0 || json.Unmarshal(raw, &pairs) != nil {
		return nil
	}
	out := map[int]Override{}
	for node, key := range pairs {
		id, err := strconv.Atoi(node)
		o, ok := table[strconv.Itoa(key)]
		if err != nil || !ok {
			continue
		}
		ov := Override{Name: o.Name}
		ov.Stats, ov.Tags = CleanStats(o.Stats)
		out[id] = ov
	}
	return out
}

var (
	tagRe    = regexp.MustCompile(`\[([^\]|]+)(?:\|([^\]]*))?\]`)
	markupRe = regexp.MustCompile(`<[^<>{}]*>\{([^{}]*)\}`)
	spaceRe  = regexp.MustCompile(`[ \t]+`)
)

// CleanStats removes poe2db's markup from stat lines, splits lines that hold
// several stats, and collects the theme tags. "[Minion|Minions] deal 10%
// increased Damage" becomes "Minions deal 10% increased Damage" with tag
// Minion.
func CleanStats(lines []string) (stats, tags []string) {
	seen := map[string]bool{}
	for _, l := range lines {
		for part := range strings.SplitSeq(l, "\n") {
			text, t := cleanText(part)
			if text == "" {
				continue
			}
			stats = append(stats, text)
			for _, tag := range t {
				if !seen[tag] {
					seen[tag] = true
					tags = append(tags, tag)
				}
			}
		}
	}
	return stats, tags
}

func cleanText(s string) (string, []string) {
	var tags []string
	s = markupRe.ReplaceAllString(s, "$1")
	s = tagRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := tagRe.FindStringSubmatch(m)
		tags = append(tags, strings.TrimSpace(sub[1]))
		if sub[2] != "" {
			return sub[2]
		}
		return sub[1]
	})
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " ")), tags
}
