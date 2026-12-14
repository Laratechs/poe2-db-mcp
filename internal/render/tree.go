package render

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Laratechs/poe2-db-mcp/internal/tree"
)

// TreeMeta is what tree renderers need beyond the result.
type TreeMeta struct {
	Version   string
	FetchedAt time.Time
	Note      string // e.g. how a fuzzy name was resolved
}

// TreeSource is the citation line that ends every tree output.
func TreeSource(m TreeMeta) string {
	return fmt.Sprintf("Source: %s (tree %s, fetched %s)", tree.PageURL, m.Version, m.FetchedAt.UTC().Format("2006-01-02 15:04 UTC"))
}

func note(b *strings.Builder, m TreeMeta) {
	if m.Note != "" {
		fmt.Fprintf(b, "\n> %s\n", m.Note)
	}
}

func points(n int) string {
	if n == 1 {
		return "1 point"
	}
	return fmt.Sprintf("%d points", n)
}

func dist(n int) string {
	if n < 0 {
		return "—"
	}
	return fmt.Sprint(n)
}

// TreeOverview renders the map of the tree.
func TreeOverview(o tree.Overview, m TreeMeta) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Passive tree %s\n", o.Version)
	note(&b, m)
	fmt.Fprintf(&b, "Budget: %d passive points and %d ascendancy points (poe2db's defaults). Distances count the points spent after the class start, including the node itself.\n\n", o.Budget, o.AscBudget)
	b.WriteString("## Class starts\n")
	for _, s := range o.Starts {
		var cls []string
		for _, c := range s.Classes {
			d := fmt.Sprintf("%s (Str %d, Dex %d, Int %d", c.Name, c.Str, c.Dex, c.Int)
			if len(c.Ascendancies) > 0 {
				d += "; " + strings.Join(c.Ascendancies, ", ")
			} else {
				d += "; no ascendancies in this tree"
			}
			cls = append(cls, d+")")
		}
		fmt.Fprintf(&b, "- %s: %s\n", s.Label, strings.Join(cls, "; "))
	}
	b.WriteString("\nThe classes in a pair share the start, so distances are the same; some nodes read differently per class (pass class to tree_node or tree_path).\n")

	fmt.Fprintf(&b, "\n## Keystones: points from each start")
	if o.SortedBy != "" {
		fmt.Fprintf(&b, " (sorted by %s)", o.SortedBy)
	}
	b.WriteString("\n| Keystone |")
	for _, s := range o.Starts {
		fmt.Fprintf(&b, " %s |", s.Label)
	}
	b.WriteString("\n|---|" + strings.Repeat("---|", len(o.Starts)) + "\n")
	for _, k := range o.Keystones {
		fmt.Fprintf(&b, "| %s |", k.Name)
		for _, p := range k.Points {
			fmt.Fprintf(&b, " %s |", dist(p))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n— means not reachable from that start (ascendancy-only or gated).\n")
	fmt.Fprintf(&b, "Counts: %d main-tree nodes, %d notables, %d keystones, %d jewel sockets, %d anoint-only notables.\n",
		o.Counts["main tree nodes"], o.Counts["notables"], o.Counts["keystones"], o.Counts["jewel sockets"], o.Counts["anoint-only notables"])
	b.WriteString("Next: tree_node for one node, tree_path for a build's cost, tree_nearby for what is close.\n")
	fmt.Fprintf(&b, "\n%s\n", TreeSource(m))
	return b.String()
}

func kindLabel(v tree.NodeView) string {
	k := v.Kind.String()
	if v.Ascendancy != "" {
		k = v.Ascendancy + " " + k
	}
	return k
}

// TreeNode renders one or more node reports (names repeat on the tree).
func TreeNode(rs []tree.NodeReport, class string, m TreeMeta) string {
	var b strings.Builder
	if len(rs) > 1 {
		fmt.Fprintf(&b, "# %s (%d nodes with this name)\n", rs[0].Node.Name, len(rs))
	}
	note(&b, m)
	const full = 2 // nodes shown in full; the rest get one line each
	for i, r := range rs {
		if i >= full && len(rs) > full+1 {
			b.WriteString("## Other nodes with this name\n")
			for j, o := range rs[i:] {
				if j >= 12 {
					fmt.Fprintf(&b, "- … %d more\n", len(rs)-i-j)
					break
				}
				fmt.Fprintf(&b, "- node %d (%s): %s\n", o.Node.ID, kindLabel(o.Node), closest(o))
			}
			b.WriteString("Give a node ID to tree_node for one in full.\n")
			break
		}
		h := "#"
		if len(rs) > 1 {
			h = "##"
		}
		v := r.Node
		fmt.Fprintf(&b, "%s %s\n%s · node %d\n", h, v.Name, kindLabel(v), v.ID)
		if v.Overridden {
			fmt.Fprintf(&b, "(as the %s reads it)\n", class)
		}
		if v.BaseName != "" {
			fmt.Fprintf(&b, "Base name: %s (what other classes and poe2db call it)\n", v.BaseName)
		}
		if len(v.Stats) > 0 {
			b.WriteString("\n")
			for _, s := range v.Stats {
				fmt.Fprintf(&b, "- %s\n", s)
			}
		}
		for j, c := range r.Choices {
			parts := c.Stats
			if c.GrantsSkill != "" {
				parts = append([]string{"grants skill " + c.GrantsSkill}, parts...)
			}
			fmt.Fprintf(&b, "- choice %d: %s\n", j+1, strings.Join(parts, "; "))
		}
		if len(v.Tags) > 0 {
			fmt.Fprintf(&b, "Themes: %s\n", strings.Join(v.Tags, ", "))
		}
		if r.GrantsSkill != "" && !slices.ContainsFunc(v.Stats, func(s string) bool { return strings.Contains(s, r.GrantsSkill) }) {
			fmt.Fprintf(&b, "Grants skill: %s\n", r.GrantsSkill)
		}
		if r.GrantsPoints != 0 {
			fmt.Fprintf(&b, "Passive points: %+d\n", r.GrantsPoints)
		}
		if r.WeaponPoints != 0 {
			fmt.Fprintf(&b, "Weapon set points: %+d\n", r.WeaponPoints)
		}
		if r.Unreachable != "" {
			fmt.Fprintf(&b, "Not pathable: %s.\n", r.Unreachable)
		}
		if r.Unlock != "" {
			fmt.Fprintf(&b, "Gated: %s.\n", r.Unlock)
		}
		if len(r.Recipe) > 0 {
			fmt.Fprintf(&b, "Anoint: %s.\n", strings.Join(r.Recipe, " + "))
		}
		if len(r.Variants) > 0 {
			fmt.Fprintf(&b, "Reads differently for: %s. Pass class for that class's text.\n", strings.Join(r.Variants, "; "))
		}
		if len(r.FromStarts) > 0 && r.Unreachable == "" {
			var ds []string
			for _, s := range byDistance(r.FromStarts) {
				ds = append(ds, s.Start+" "+dist(s.Points))
			}
			fmt.Fprintf(&b, "Points from each start: %s\n", strings.Join(ds, ", "))
		}
		if r.FromClass != nil && r.FromClass.Points >= 0 && r.Unlock != "" {
			fmt.Fprintf(&b, "From the %s start with its gates: %s\n", r.FromClass.Start, points(r.FromClass.Points))
		}
		if v.Ascendancy != "" && r.FromAscStart > 0 {
			fmt.Fprintf(&b, "From the %s start: %s (of %d ascendancy points)\n", v.Ascendancy, points(r.FromAscStart), tree.DefaultAscendancyPoints)
		}
		if len(r.Nearest) > 0 {
			var ns []string
			for _, h := range r.Nearest {
				ns = append(ns, fmt.Sprintf("%s (%s, %d)", h.Node.Name, h.Node.Kind, h.Dist))
			}
			fmt.Fprintf(&b, "Nearest: %s\n", strings.Join(ns, ", "))
		}
		if r.Page != "" {
			fmt.Fprintf(&b, "Page: %s\n", r.Page)
		}
		if len(rs) > 1 && i < len(rs)-1 {
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "\n%s\n", TreeSource(m))
	return b.String()
}

// byDistance orders start distances cheapest first, unreachable last.
func byDistance(ds []tree.StartDist) []tree.StartDist {
	out := slices.Clone(ds)
	key := func(d tree.StartDist) int {
		if d.Points < 0 {
			return 1 << 30
		}
		return d.Points
	}
	slices.SortStableFunc(out, func(a, b tree.StartDist) int { return key(a) - key(b) })
	return out
}

// closest summarises where a node is, for the one-line list of repeats.
func closest(r tree.NodeReport) string {
	if r.FromClass != nil && r.FromClass.Points >= 0 {
		return fmt.Sprintf("%s from the %s start", points(r.FromClass.Points), r.FromClass.Start)
	}
	if v := r.Node; v.Ascendancy != "" && r.FromAscStart > 0 {
		return fmt.Sprintf("%s from the %s start", points(r.FromAscStart), v.Ascendancy)
	}
	if ds := byDistance(r.FromStarts); len(ds) > 0 && ds[0].Points >= 0 {
		return fmt.Sprintf("%s from %s", points(ds[0].Points), ds[0].Start)
	}
	return "not reachable from a class start"
}

func passesLine(p tree.Passes) string {
	var parts []string
	if len(p.Keystones) > 0 {
		parts = append(parts, "keystones "+strings.Join(p.Keystones, ", "))
	}
	if len(p.Notables) > 0 {
		parts = append(parts, "notables "+strings.Join(p.Notables, ", "))
	} else {
		parts = append(parts, "no notables")
	}
	if p.Sockets > 0 {
		parts = append(parts, fmt.Sprintf("%d jewel socket(s)", p.Sockets))
	}
	if p.Attributes > 0 {
		parts = append(parts, fmt.Sprintf("%d attribute nodes (+%d to any Attribute)", p.Attributes, 5*p.Attributes))
	}
	if len(p.Small) > 0 {
		parts = append(parts, "small: "+strings.Join(p.Small, ", "))
	}
	return strings.Join(parts, "; ")
}

// TreePath renders a path plan.
func TreePath(r *tree.PathReport, m TreeMeta) string {
	var b strings.Builder
	who := r.Class
	if r.Ascendancy != "" {
		who = r.Ascendancy + " (" + r.Class + ")"
	}
	var names []string
	for _, s := range r.Steps {
		names = append(names, s.Node.Name)
	}
	for _, u := range r.Unreachable {
		names = append(names, u.Target)
	}
	fmt.Fprintf(&b, "# Path: %s → %s\n", who, strings.Join(names, ", "))
	note(&b, m)
	from := "the " + r.Start
	if r.FromBuild {
		from = fmt.Sprintf("the build's %d allocated points", r.Spent)
		if r.AscSpent > 0 {
			from += fmt.Sprintf(" and %d ascendancy points", r.AscSpent)
		}
	}
	fmt.Fprintf(&b, "%s of %d", points(r.Points), r.Budget)
	if r.FromBuild {
		fmt.Fprintf(&b, " (%d already spent, %d left after)", r.Spent, r.Budget-r.Spent-r.Points)
	}
	if r.AscPoints > 0 {
		fmt.Fprintf(&b, ", plus %d of %d ascendancy points", r.AscPoints, r.AscBudget)
	}
	if r.Estimate {
		fmt.Fprintf(&b, ". Estimate: greedy shortest connections from %s, cheapest target first.\n", from)
	} else {
		fmt.Fprintf(&b, ", shortest path from %s.\n", from)
	}
	if len(r.Steps) > 0 {
		b.WriteString("\n")
	}
	for i, s := range r.Steps {
		if s.Allocated {
			fmt.Fprintf(&b, "%d. %s (%s): %s\n", i+1, s.Node.Name, kindLabel(s.Node), s.After)
			continue
		}
		plus := ""
		if i > 0 || r.FromBuild {
			plus = "+"
		}
		fmt.Fprintf(&b, "%d. %s (%s): %s%s %s, %s band", i+1, s.Node.Name, kindLabel(s.Node), plus, points(s.Cost), s.After, s.Band)
		if s.Remaining > 0 && s.Cost > 0 {
			fmt.Fprintf(&b, " (%d%% of the %d points left)", (100*s.Cost+s.Remaining/2)/s.Remaining, s.Remaining)
		} else if s.Remaining <= 0 {
			b.WriteString(" (over budget)")
		}
		fmt.Fprintf(&b, "\n   passes: %s\n", passesLine(s.Passes))
		if len(s.Anoint) > 0 {
			fmt.Fprintf(&b, "   or anoint it instead: %s\n", strings.Join(s.Anoint, " + "))
		}
	}
	if len(r.Unreachable) > 0 {
		b.WriteString("\nCannot path:\n")
		for _, u := range r.Unreachable {
			name := u.Target
			if u.Node != nil {
				name = fmt.Sprintf("%s (%s)", u.Node.Name, kindLabel(*u.Node))
			}
			fmt.Fprintf(&b, "- %s: %s.", name, u.Reason)
			if len(u.Recipe) > 0 {
				fmt.Fprintf(&b, " Anoint: %s.", strings.Join(u.Recipe, " + "))
			}
			b.WriteString("\n")
		}
	}
	if len(r.Themes) > 0 || r.Attributes > 0 {
		var ts []string
		for _, t := range r.Themes[:min(len(r.Themes), 12)] {
			ts = append(ts, fmt.Sprintf("%s %d", t.Tag, t.Count))
		}
		if len(ts) == 0 {
			ts = []string{"none"}
		}
		fmt.Fprintf(&b, "\nThemes gained: %s (plus %d attribute nodes)\n", strings.Join(ts, ", "), r.Attributes)
	}
	if r.Overrides {
		fmt.Fprintf(&b, "Class overrides applied for %s.\n", who)
	}
	b.WriteString("This is the shortest path by point count, not a judgement of value; weigh what it passes against the build.\n")
	if r.Link != "" {
		fmt.Fprintf(&b, "Share link (view on poe2db, or pass as allocated): %s\n", r.Link)
	}
	fmt.Fprintf(&b, "\n%s\n", TreeSource(m))
	return b.String()
}

// TreeNearby renders one page of nearby nodes.
func TreeNearby(r tree.NearbyReport, m TreeMeta) string {
	var b strings.Builder
	var kinds []string
	for _, k := range r.Kinds {
		kinds = append(kinds, k.String()+"s")
	}
	what := strings.Join(kinds, " and ")
	if r.Query != "" {
		what += fmt.Sprintf(" matching %q", r.Query)
	}
	fmt.Fprintf(&b, "# Near %s: %s within %s\n", r.From, what, points(r.Within))
	note(&b, m)
	if r.Total == 0 {
		b.WriteString("\nNone that close.")
		if r.Nearest != nil {
			fmt.Fprintf(&b, " The nearest is %s (%s) at %s", r.Nearest.Node.Name, kindLabel(r.Nearest.Node), points(r.Nearest.Dist))
			if len(r.Nearest.Node.Stats) > 0 {
				fmt.Fprintf(&b, ": %s", strings.Join(r.Nearest.Node.Stats, "; "))
			}
			b.WriteString(".")
		} else {
			b.WriteString(" Nothing on the tree matches.")
		}
		fmt.Fprintf(&b, "\n\n%s\n", TreeSource(m))
		return b.String()
	}
	fmt.Fprintf(&b, "Results %d–%d of %d, cheapest first (points = marginal cost from the build).", r.Offset+1, r.Offset+len(r.Hits), r.Total)
	if r.Next >= 0 {
		fmt.Fprintf(&b, " More: call again with offset=%d.", r.Next)
	}
	b.WriteString("\n\n")
	for _, h := range r.Hits {
		fmt.Fprintf(&b, "- %d · %s (%s)", h.Dist, h.Node.Name, kindLabel(h.Node))
		if len(h.Node.Stats) > 0 {
			fmt.Fprintf(&b, ": %s", cut(strings.Join(h.Node.Stats, "; "), 240))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\n%s\n", TreeSource(m))
	return b.String()
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := strings.LastIndex(s[:n], " ")
	if i < n/2 {
		i = n
	}
	return s[:i] + "…"
}

// TreeBuild renders a build summary.
func TreeBuild(r tree.BuildReport, link string, m TreeMeta) string {
	var b strings.Builder
	who := r.Class
	if r.Ascendancy != "" {
		who = r.Ascendancy + " (" + r.Class + ")"
	}
	fmt.Fprintf(&b, "# Build: %s\n", who)
	note(&b, m)
	fmt.Fprintf(&b, "%d of %d passive points, %d of %d ascendancy points.\n", r.Points, r.Budget, r.AscPoints, r.AscBudget)
	if len(r.Keystones) > 0 {
		fmt.Fprintf(&b, "\nKeystones: %s\n", strings.Join(r.Keystones, ", "))
	}
	if len(r.Distances) > 0 {
		var ds []string
		for _, p := range r.Distances {
			ds = append(ds, fmt.Sprintf("%s ↔ %s %s", p.A, p.B, dist(p.Points)))
		}
		fmt.Fprintf(&b, "Keystone distances (points): %s\n", strings.Join(ds, "; "))
	}
	if len(r.Notables) > 0 {
		fmt.Fprintf(&b, "Notables (%d): %s\n", len(r.Notables), strings.Join(r.Notables, ", "))
	}
	if len(r.AscNotables) > 0 {
		fmt.Fprintf(&b, "Ascendancy notables: %s\n", strings.Join(r.AscNotables, ", "))
	}
	fmt.Fprintf(&b, "Jewel sockets: %d. Attribute nodes: %d (+%d to any Attribute).\n", r.Sockets, r.Attributes, 5*r.Attributes)
	if len(r.Themes) > 0 {
		var ts []string
		for _, t := range r.Themes[:min(len(r.Themes), 15)] {
			ts = append(ts, fmt.Sprintf("%s %d", t.Tag, t.Count))
		}
		fmt.Fprintf(&b, "Themes (nodes per tag): %s\n", strings.Join(ts, ", "))
	}
	if len(r.Disconnected) > 0 {
		fmt.Fprintf(&b, "\nNot connected to the start (the link may be from another tree version): %s\n", strings.Join(r.Disconnected, ", "))
	}
	if len(r.Unknown) > 0 {
		fmt.Fprintf(&b, "Node IDs not in tree %s: %v\n", m.Version, r.Unknown)
	}
	b.WriteString("\nNext: tree_nearby or tree_path with this link as allocated, to cost additions from this build.\n")
	if link != "" {
		fmt.Fprintf(&b, "Link: %s\n", link)
	}
	fmt.Fprintf(&b, "\n%s\n", TreeSource(m))
	return b.String()
}
