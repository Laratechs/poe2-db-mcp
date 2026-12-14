package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Laratechs/poe2-db-mcp/internal/render"
	"github.com/Laratechs/poe2-db-mcp/internal/tree"
)

// Tree returns the passive tree, loading it on first use. After PageTTL it
// re-discovers the current version and revalidates the data with a
// conditional GET; the parsed graph is reused while the bytes are the same.
// If discovery fails, the loaded tree (or, before any load, the fallback
// version) is used.
func (s *Service) Tree(ctx context.Context) (*tree.Loaded, error) {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	if s.tree != nil && s.Now().Sub(s.treeChecked) < s.PageTTL {
		return s.tree, nil
	}
	return s.loadTree(ctx, s.PageTTL)
}

// RefreshTree re-discovers and revalidates the tree, bypassing the TTL.
func (s *Service) RefreshTree(ctx context.Context) (*tree.Loaded, error) {
	s.treeMu.Lock()
	defer s.treeMu.Unlock()
	return s.loadTree(ctx, 0)
}

func (s *Service) loadTree(ctx context.Context, ttl time.Duration) (*tree.Loaded, error) {
	src, err := tree.Discover(ctx, s.Client, ttl)
	if err != nil {
		if s.tree != nil {
			s.Client.Logger.Warn("tree discovery failed; keeping the loaded tree", "err", err)
			s.treeChecked = s.Now()
			return s.tree, nil
		}
		s.Client.Logger.Warn("tree discovery failed; trying the fallback version", "version", tree.FallbackVersion, "err", err)
		src = tree.Source{Version: tree.FallbackVersion, URL: tree.DataURL(s.Client.BaseURL, tree.FallbackVersion)}
	}
	l, err := tree.Load(ctx, s.Client, src, ttl, s.tree)
	if err != nil {
		if s.tree != nil {
			s.Client.Logger.Warn("tree reload failed; keeping the loaded tree", "err", err)
			s.treeChecked = s.Now()
			return s.tree, nil
		}
		return nil, err
	}
	s.tree, s.treeChecked = l, s.Now()
	return l, nil
}

// TreeResult is a tree answer: structured data plus its Markdown form.
type TreeResult struct {
	Data      any       `json:"data"`
	Version   string    `json:"tree_version"`
	Source    string    `json:"source"`
	FetchedAt time.Time `json:"fetched_at"`
	Note      string    `json:"note,omitempty"`
	Markdown  string    `json:"-"`
}

func treeResult(l *tree.Loaded, data any, note string, md func(render.TreeMeta) string) *TreeResult {
	m := render.TreeMeta{Version: l.Source.Version, FetchedAt: l.FetchedAt, Note: note}
	return &TreeResult{Data: data, Version: m.Version, Source: tree.PageURL, FetchedAt: m.FetchedAt, Note: note, Markdown: md(m)}
}

func joinNotes(notes ...string) string {
	var out []string
	for _, n := range notes {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
}

// TreeOverview maps the tree, with keystones sorted by cost from class.
func (s *Service) TreeOverview(ctx context.Context, class string) (*TreeResult, error) {
	l, err := s.Tree(ctx)
	if err != nil {
		return nil, err
	}
	c, _, err := l.FindClass(class)
	if err != nil {
		return nil, err
	}
	o := l.Overview(c)
	return treeResult(l, o, "", func(m render.TreeMeta) string { return render.TreeOverview(o, m) }), nil
}

// TreeNode describes every node with the given name (or ID).
func (s *Service) TreeNode(ctx context.Context, name, class string) (*TreeResult, error) {
	l, err := s.Tree(ctx)
	if err != nil {
		return nil, err
	}
	c, a, err := l.FindClass(class)
	if err != nil {
		return nil, err
	}
	b := &tree.Build{Class: c, Ascendancy: a}
	ids, note, err := l.Find(name, b)
	if err != nil {
		return nil, err
	}
	var reports []tree.NodeReport
	for _, id := range ids {
		r := l.Describe(id, b)
		r.Page = s.pageFor(ctx, l.Nodes[id])
		reports = append(reports, r)
	}
	// Nearest to a class start first, so repeated names lead with the useful one.
	if c != nil {
		slices.SortStableFunc(reports, func(x, y tree.NodeReport) int {
			return cmp.Compare(reach(x.FromClass), reach(y.FromClass))
		})
	}
	who := ""
	if c != nil {
		who = c.Name
		if a != nil {
			who = a.Name
		}
	}
	return treeResult(l, reports, note, func(m render.TreeMeta) string { return render.TreeNode(reports, who, m) }), nil
}

func reach(d *tree.StartDist) int {
	if d == nil || d.Points < 0 {
		return 1 << 30
	}
	return d.Points
}

// pageFor is the node's poe2db.tw page when the search index has one.
func (s *Service) pageFor(ctx context.Context, n *tree.Node) string {
	switch n.Kind {
	case tree.Small, tree.Attribute, tree.ClassStart, tree.AscendancyStart, tree.Mastery:
		return ""
	}
	ix, err := s.Index(ctx)
	if err != nil {
		return ""
	}
	if e, ok := ix.Lookup(n.Name); ok {
		return e.URL()
	}
	return ""
}

// buildFrom resolves a class and an allocated list into a build. Allocated
// entries may be a poe2db share link (which also sets the class), node IDs,
// or node names; names are connected to the start by their shortest paths,
// since a build that has them must have a path to them.
func (s *Service) buildFrom(l *tree.Loaded, class string, allocated []string) (b *tree.Build, link, note string, err error) {
	c, a, err := l.FindClass(class)
	if err != nil {
		return nil, "", "", err
	}
	b = &tree.Build{Class: c, Ascendancy: a, Allocated: map[int]bool{}}
	var names []string
	var notes []string
	for _, entry := range allocated {
		entry = strings.TrimSpace(entry)
		switch {
		case entry == "":
		case tree.IsLink(entry):
			if link != "" {
				return nil, "", "", errors.New("allocated holds more than one share link; give one")
			}
			dl, err := tree.DecodeLink(entry)
			if err != nil {
				return nil, "", "", err
			}
			lb, unknown, err := l.BuildFromLink(dl)
			if err != nil {
				return nil, "", "", err
			}
			if c != nil && c != lb.Class {
				notes = append(notes, fmt.Sprintf("The share link is a %s build; using it rather than class %q.", lb.Class.Name, class))
			}
			b.Class, b.Ascendancy = lb.Class, lb.Ascendancy
			for id := range lb.Allocated {
				b.Allocated[id] = true
			}
			if len(unknown) > 0 {
				notes = append(notes, fmt.Sprintf("%d node IDs in the link are not in tree %s and were ignored.", len(unknown), l.Version))
			}
			link = dl.URL()
		default:
			if id, err := strconv.Atoi(entry); err == nil {
				if l.Nodes[id] == nil {
					return nil, "", "", fmt.Errorf("no node with ID %d in tree %s", id, l.Version)
				}
				b.Allocated[id] = true
				continue
			}
			names = append(names, entry)
		}
	}
	if len(names) > 0 {
		if b.Class == nil {
			return nil, "", "", errors.New("allocated names need a class (or a share link) to know where the build starts")
		}
		// Resolved after the loop: a share link later in the list can set
		// the class, and names resolve as that class reads them.
		var targets []tree.Target
		for _, entry := range names {
			ids, n, err := l.Find(entry, b)
			if err != nil {
				return nil, "", "", err
			}
			if n != "" {
				notes = append(notes, n)
			}
			targets = append(targets, tree.Target{Query: entry, IDs: ids})
		}
		plan, err := l.PlanPath(b, targets, 0, 0)
		if err != nil {
			return nil, "", "", err
		}
		var got []string
		for _, st := range plan.Steps {
			got = append(got, st.Node.Name)
		}
		for _, id := range plan.Nodes {
			b.Allocated[id] = true
		}
		notes = append(notes, fmt.Sprintf("Allocated %s by their shortest connections to the start: %d points.",
			strings.Join(got, ", "), plan.Points+plan.AscPoints))
		for _, u := range plan.Unreachable {
			notes = append(notes, fmt.Sprintf("Could not allocate %s: %s.", u.Target, u.Reason))
		}
	}
	return b, link, joinNotes(notes...), nil
}

// TreePathInput is a tree_path request.
type TreePathInput struct {
	Class     string
	Targets   []string
	Allocated []string
	Points    int
}

// TreePath plans the cheapest connection from the build to the targets.
func (s *Service) TreePath(ctx context.Context, in TreePathInput) (*TreeResult, error) {
	if len(in.Targets) == 0 {
		return nil, errors.New("targets is empty; name at least one notable, keystone or node")
	}
	l, err := s.Tree(ctx)
	if err != nil {
		return nil, err
	}
	b, _, note, err := s.buildFrom(l, in.Class, in.Allocated)
	if err != nil {
		return nil, err
	}
	if b.Class == nil {
		return nil, errors.New("class is needed to know where the build starts: give a class (e.g. Witch) or ascendancy (e.g. Lich), or a share link in allocated")
	}
	var targets []tree.Target
	var notes []string
	for _, t := range in.Targets {
		ids, n, err := l.Find(t, b)
		if err != nil {
			return nil, err
		}
		if n != "" {
			notes = append(notes, n)
		}
		targets = append(targets, tree.Target{Query: t, IDs: ids})
	}
	r, err := l.PlanPath(b, targets, in.Points, 0)
	if err != nil {
		return nil, err
	}
	all := slices.Sorted(func(yield func(int) bool) {
		for id := range b.Allocated {
			if !yield(id) {
				return
			}
		}
	})
	r.Link = l.Link(b, append(all, r.Nodes...)).URL()
	return treeResult(l, r, joinNotes(note, joinNotes(notes...)), func(m render.TreeMeta) string { return render.TreePath(r, m) }), nil
}

// TreeNearbyInput is a tree_nearby request.
type TreeNearbyInput struct {
	Class     string
	Allocated []string
	Within    int
	Kind      string // comma-separated kinds; default notables and keystones
	Query     string
	Offset    int
	Limit     int
}

// TreeNearby lists what a build can reach cheaply.
func (s *Service) TreeNearby(ctx context.Context, in TreeNearbyInput) (*TreeResult, error) {
	l, err := s.Tree(ctx)
	if err != nil {
		return nil, err
	}
	b, _, note, err := s.buildFrom(l, in.Class, in.Allocated)
	if err != nil {
		return nil, err
	}
	sources := b.Sources()
	if len(sources) == 0 {
		return nil, errors.New("give a class (e.g. Witch), allocated nodes, or a share link to search near")
	}
	var kinds []tree.Kind
	for k := range strings.SplitSeq(in.Kind, ",") {
		if strings.TrimSpace(k) == "" {
			continue
		}
		kind, ok := tree.ParseKind(k)
		if !ok {
			return nil, fmt.Errorf("unknown kind %q; use notable, keystone, jewel socket, small or attribute", k)
		}
		kinds = append(kinds, kind)
	}
	if len(kinds) == 0 {
		kinds = []tree.Kind{tree.Notable, tree.Keystone}
	}
	within := in.Within
	if within <= 0 {
		within = 10
	}
	hits, nearest := l.Nearby(b, sources, within, tree.Matcher(kinds, in.Query))
	limit := in.Limit
	if limit <= 0 {
		limit = 15
	}
	limit = min(limit, 100)
	offset := max(0, min(in.Offset, len(hits)))
	end := min(len(hits), offset+limit)
	from := "the build"
	switch {
	case len(b.Allocated) > 0 && b.Class != nil:
		from = fmt.Sprintf("the %s build (%d points)", b.Class.Name, len(b.Allocated))
	case b.Ascendancy != nil:
		from = "the " + b.Ascendancy.Name + " (" + b.Class.Name + ") start"
	case b.Class != nil:
		from = "the " + l.Nodes[b.Class.Start].Name
	}
	r := tree.NearbyReport{From: from, Within: within, Kinds: kinds, Query: in.Query, Hits: hits[offset:end],
		Offset: offset, Next: -1, Total: len(hits), Nearest: nearest}
	if r.Hits == nil {
		r.Hits = []tree.Hit{}
	}
	if end < len(hits) {
		r.Next = end
	}
	return treeResult(l, r, note, func(m render.TreeMeta) string { return render.TreeNearby(r, m) }), nil
}

// TreeBuild summarises a build from a share link (or a class and nodes).
func (s *Service) TreeBuild(ctx context.Context, class string, allocated []string, points int) (*TreeResult, error) {
	l, err := s.Tree(ctx)
	if err != nil {
		return nil, err
	}
	if class == "" && len(allocated) == 1 && !tree.IsLink(allocated[0]) {
		return nil, fmt.Errorf("%q is not a poe2db passive tree share link (https://poe2db.tw/us/passive-skill-tree/<code>)", allocated[0])
	}
	b, link, note, err := s.buildFrom(l, class, allocated)
	if err != nil {
		return nil, err
	}
	if len(b.Allocated) == 0 {
		return nil, errors.New("the build has no allocated nodes; give a poe2db share link or node names in allocated")
	}
	r := l.Summarize(b, points, 0)
	if link == "" {
		link = l.Link(b, slices.Sorted(func(yield func(int) bool) {
			for id := range b.Allocated {
				if !yield(id) {
					return
				}
			}
		})).URL()
	}
	return treeResult(l, r, note, func(m render.TreeMeta) string { return render.TreeBuild(r, link, m) }), nil
}

// treeLine is get_entity's one-line pointer into the tree for a passive,
// notable or keystone page: its cost from each class start.
func (s *Service) treeLine(ctx context.Context, name string) string {
	l, err := s.Tree(ctx)
	if err != nil {
		s.Client.Logger.Warn("tree unavailable for get_entity", "err", err)
		return ""
	}
	ids := l.ByName(name)
	if len(ids) == 0 {
		return ""
	}
	n := l.Nodes[ids[0]]
	switch n.Kind {
	case tree.AnointOnly:
		return fmt.Sprintf("Tree: anoint-only notable, not on any path (anoint: %s).", strings.Join(tree.RecipeNames(n.Recipe), " + "))
	case tree.Mastery, tree.ClassStart, tree.AscendancyStart:
		return ""
	}
	if n.Ascendancy != "" {
		a := l.Ascendancies[n.Ascendancy]
		if a == nil {
			return ""
		}
		return fmt.Sprintf("Tree: %s ascendancy (%s) node, %s from its start (tree_node for details).",
			a.Name, a.Class.Name, pts(l.Distance(a.Start, n.ID, &tree.Build{Ascendancy: a})))
	}
	type sd struct {
		label string
		d     int
	}
	var ds []sd
	for _, st := range l.Starts {
		best := -1
		for _, id := range ids {
			if d := l.StartDistance(st.Node, id); d >= 0 && (best < 0 || d < best) {
				best = d
			}
		}
		if best >= 0 {
			ds = append(ds, sd{st.Label, best})
		}
	}
	if len(ds) == 0 {
		if n.Unlock != nil {
			return "Tree: gated node, not reachable from any class start on its own (tree_node for details)."
		}
		return ""
	}
	slices.SortStableFunc(ds, func(a, b sd) int { return a.d - b.d })
	parts := make([]string, len(ds))
	for i, x := range ds {
		parts[i] = fmt.Sprintf("%s %d", x.label, x.d)
	}
	return fmt.Sprintf("Tree: points from each class start: %s. Before recommending it for a build or judging whether it fits one, call tree_path with the build's class and allocated nodes and report that cost: from a build it can be far more or less.", strings.Join(parts, ", "))
}

func pts(n int) string {
	if n < 0 {
		return "unreachable"
	}
	if n == 1 {
		return "1 point"
	}
	return fmt.Sprintf("%d points", n)
}
