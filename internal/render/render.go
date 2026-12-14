// Package render turns parsed pages into compact Markdown for models.
// Every output ends with a Source line naming the poe2db.tw page and when it
// was fetched, so answers can cite it.
package render

import (
	"fmt"
	"strings"
	"time"

	"github.com/Laratechs/poe2-db-mcp/internal/parse"
)

// Default output budgets, in characters.
const (
	EntityBudget  = 4000
	SectionBudget = 12000
	maxCell       = 500
)

// Meta is what render needs beyond the page itself.
type Meta struct {
	URL       string    // canonical page URL on poe2db.tw
	Category  string    // index category, if known
	FetchedAt time.Time // when the page was fetched from the site
	Note      string    // e.g. how a fuzzy name was resolved
	Tree      string    // passive tree locality line, if the entity is a node
}

// Source is the citation line that ends every output.
func Source(m Meta) string {
	return fmt.Sprintf("Source: %s (fetched %s)", m.URL, m.FetchedAt.UTC().Format("2006-01-02 15:04 UTC"))
}

// Entity renders a page's item card and its list of sections, within budget
// characters (0 means EntityBudget).
func Entity(p *parse.Page, m Meta, budget int) string {
	if budget <= 0 {
		budget = EntityBudget
	}
	var head, body, tail strings.Builder

	name := p.Title
	if p.Card != nil && p.Card.Name != "" {
		name = p.Card.Name
	}
	fmt.Fprintf(&head, "# %s\n", name)
	var kinds []string
	if m.Category != "" {
		kinds = append(kinds, m.Category)
	}
	if p.Card != nil && p.Card.TypeLine != "" {
		kinds = append(kinds, p.Card.TypeLine)
	}
	if len(kinds) > 0 {
		fmt.Fprintf(&head, "%s\n", strings.Join(kinds, " · "))
	}
	if m.Note != "" {
		fmt.Fprintf(&head, "\n> %s\n", m.Note)
	}

	if p.Card != nil {
		writeCard(&body, p.Card)
	} else if p.Summary != "" {
		fmt.Fprintf(&body, "\n%s\n", p.Summary)
	}

	if m.Tree != "" {
		fmt.Fprintf(&tail, "\n%s\n", m.Tree)
	}
	if len(p.Sections) > 0 {
		tail.WriteString("\n## Sections\nCall get_section with one of these titles for its rows.\n")
		for _, s := range p.Sections {
			fmt.Fprintf(&tail, "- %s (%s)\n", s.Title, sizeLabel(s))
		}
	}
	fmt.Fprintf(&tail, "\n%s\n", Source(m))

	room := budget - head.Len() - tail.Len()
	b := body.String()
	if len(b) > room && room > 0 {
		b = truncateLines(b, room-40) + "\n… (card truncated)\n"
	}
	return head.String() + b + tail.String()
}

func writeCard(w *strings.Builder, c *parse.Card) {
	for _, b := range c.Blocks {
		w.WriteString("\n")
		if b.Heading != "" {
			fmt.Fprintf(w, "**%s**\n", b.Heading)
		}
		for _, l := range b.Lines {
			switch l.Kind {
			case "hidden":
			case "description":
				fmt.Fprintf(w, "\n%s\n", l.Text)
			case "flavour":
				fmt.Fprintf(w, "\n_%s_\n", l.Text)
			case "label":
				fmt.Fprintf(w, "%s\n", l.Text)
			case "implicit":
				fmt.Fprintf(w, "- %s (implicit)\n", l.Text)
			case "enchant", "rune", "crafted":
				fmt.Fprintf(w, "- %s (%s)\n", l.Text, l.Kind)
			default:
				fmt.Fprintf(w, "- %s\n", l.Text)
			}
		}
	}
}

func sizeLabel(s parse.Section) string {
	n := s.Size()
	unit := "rows"
	if s.Columns == nil {
		unit = "entries"
	}
	if n == 1 {
		unit = strings.TrimSuffix(unit, "s")
		if unit == "entrie" {
			unit = "entry"
		}
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// Page is one window of a section's rows.
type Page struct {
	Offset, Shown, Total int
	Next                 int // offset of the next window, or -1
}

// Section renders rows [offset, offset+limit) of s as a Markdown table or
// list, stopping early to stay within budget characters (0 means
// SectionBudget).
func Section(entity string, s parse.Section, m Meta, offset, limit, budget int) (string, Page) {
	if budget <= 0 {
		budget = SectionBudget
	}
	total := s.Size()
	offset = max(0, min(offset, total))
	if limit <= 0 {
		limit = 25
	}
	end := min(total, offset+limit)

	var head strings.Builder
	fmt.Fprintf(&head, "# %s — %s\n", entity, s.Title)
	if m.Note != "" {
		fmt.Fprintf(&head, "\n> %s\n", m.Note)
	}
	var rows []string
	if s.Columns != nil {
		cols := s.Columns
		width := len(cols)
		for _, r := range s.Rows[offset:end] {
			width = max(width, len(r))
		}
		hdr := make([]string, width)
		for i := range hdr {
			if i < len(cols) && cols[i] != "" {
				hdr[i] = cell(cols[i])
			} else {
				hdr[i] = " "
			}
		}
		rows = append(rows, "| "+strings.Join(hdr, " | ")+" |", "|"+strings.Repeat("---|", width))
		for _, r := range s.Rows[offset:end] {
			cells := make([]string, width)
			for i := range cells {
				if i < len(r) {
					cells[i] = cell(r[i])
				}
			}
			rows = append(rows, "| "+strings.Join(cells, " | ")+" |")
		}
	} else {
		for _, t := range s.Text[offset:end] {
			rows = append(rows, "- "+clip(t))
		}
	}
	src := "\n" + Source(m) + "\n"
	room := budget - head.Len() - len(src) - 120
	headerRows := 0
	if s.Columns != nil {
		headerRows = 2
	}
	var body strings.Builder
	shown := 0
	for i, r := range rows {
		if i >= headerRows && body.Len()+len(r)+1 > room && shown > 0 {
			break
		}
		body.WriteString(r + "\n")
		if i >= headerRows {
			shown++
		}
	}
	pg := Page{Offset: offset, Shown: shown, Total: total, Next: -1}
	if offset+shown < total {
		pg.Next = offset + shown
	}
	var status string
	switch {
	case total == 0:
		status = "No rows."
	case shown == 0:
		status = fmt.Sprintf("Offset %d is past the last row (%d rows).", offset, total)
	default:
		status = fmt.Sprintf("Rows %d–%d of %d.", offset+1, offset+shown, total)
		if pg.Next >= 0 {
			status += fmt.Sprintf(" More: call again with offset=%d.", pg.Next)
		}
	}
	return head.String() + status + "\n\n" + body.String() + src, pg
}

func cell(s string) string {
	s = strings.ReplaceAll(clip(s), "|", `\|`)
	return strings.ReplaceAll(s, "\n", " ")
}

func clip(s string) string {
	if r := []rune(s); len(r) > maxCell {
		return string(r[:maxCell]) + "…"
	}
	return s
}

func truncateLines(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	cut := strings.LastIndexByte(s[:n], '\n')
	if cut < 0 {
		cut = n
	}
	return s[:cut]
}
