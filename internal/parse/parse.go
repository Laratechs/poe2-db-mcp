// Package parse turns a poe2db.tw page into a small structured Page: the
// item card (when the page has one) and the page's titled sections.
// It is a pure function of the HTML, so it is tested against saved pages.
package parse

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// Page is the useful content of one poe2db.tw page.
type Page struct {
	Slug     string    `json:"slug"`
	Title    string    `json:"title"`
	Summary  string    `json:"summary,omitempty"`
	Card     *Card     `json:"card,omitempty"`
	Sections []Section `json:"sections"`
}

// Card is the in-game item or gem tooltip shown at the top of a page.
type Card struct {
	Name     string  `json:"name"`
	TypeLine string  `json:"type_line,omitempty"`
	Blocks   []Block `json:"blocks"`
}

// Block is a run of card lines, optionally under a heading (a gem's
// "Fire-Infused" variant, for example).
type Block struct {
	Heading string `json:"heading,omitempty"`
	Lines   []Line `json:"lines"`
}

// Line is one card line. Kind is one of: property, requirements,
// description, implicit, explicit, enchant, rune, crafted, quality, label,
// flavour, hidden (internal stat ids the site collapses by default), text.
type Line struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Section is a titled card on the page: a table, or lines of text.
type Section struct {
	Title   string     `json:"title"`
	Count   int        `json:"count"` // count shown in the title ("Level Effect /30"), or -1
	Tab     string     `json:"tab,omitempty"`
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
	Text    []string   `json:"text,omitempty"`
}

// Size is the number of rows or text lines.
func (s Section) Size() int {
	if s.Columns != nil || s.Rows != nil {
		return len(s.Rows)
	}
	return len(s.Text)
}

var (
	countRe   = regexp.MustCompile(`^(.*?)\s*/\s*(\d+)$`)
	hasLetter = regexp.MustCompile(`\pL`)
)

// Parse extracts a Page from a poe2db.tw page's HTML.
func Parse(page []byte, slug string) (*Page, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(page))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", slug, err)
	}
	doc.Find("script, style, noscript, template, iframe, svg").Remove()

	p := &Page{Slug: slug}
	p.Title = strings.TrimSpace(strings.SplitN(doc.Find("title").First().Text(), " - PoE2DB", 2)[0])
	if v, ok := doc.Find(`meta[property="og:description"]`).Attr("content"); ok {
		p.Summary = clean(v)
	}
	if pop := doc.Find(".newItemPopup").First(); pop.Length() > 0 {
		p.Card = parseCard(pop)
		if p.Card.Name == "" {
			p.Card.Name = p.Title
		}
		if len(p.Card.Blocks) == 0 {
			p.Card = nil
		}
	}
	p.Sections = parseSections(doc)
	if p.Title == "" && p.Card == nil && len(p.Sections) == 0 {
		return nil, fmt.Errorf("parse %s: no title, item card or sections; not a poe2db.tw entity page?", slug)
	}
	return p, nil
}

var lineKinds = []struct{ class, kind string }{
	{"property", "property"},
	{"requirements", "requirements"},
	{"secDescrText", "description"},
	{"implicitMod", "implicit"},
	{"explicitMod", "explicit"},
	{"enchantMod", "enchant"},
	{"runeMod", "rune"},
	{"craftedMod", "crafted"},
	{"secondaryQualityMod", "quality"},
	{"qualityMod", "quality"},
	{"quality-text", "label"},
	{"flavourText", "flavour"},
	{"FlavourText", "flavour"},
}

func lineKind(s *goquery.Selection) string {
	for _, k := range lineKinds {
		if s.HasClass(k.class) {
			return k.kind
		}
	}
	return "text"
}

func parseCard(pop *goquery.Selection) *Card {
	c := &Card{
		Name:     text(pop.Find(".itemHeader .itemName").Not(".typeLine").First()),
		TypeLine: text(pop.Find(".itemHeader .itemName.typeLine").First()),
	}
	if c.Name == "" {
		c.Name, c.TypeLine = c.TypeLine, "" // single-line headers (currency, classes)
	}
	cur := &Block{}
	flush := func() {
		if len(cur.Lines) > 0 {
			c.Blocks = append(c.Blocks, *cur)
		}
	}
	add := func(s *goquery.Selection) {
		if s.HasClass("separator") {
			return
		}
		t := text(s)
		if t == "" {
			return
		}
		kind := lineKind(s)
		if hidden := s.Find(".secondary.collapse"); hidden.Length() > 0 && text(hidden) == t {
			kind = "hidden"
		}
		if kind == "description" || kind == "flavour" {
			cur.Lines = append(cur.Lines, Line{Kind: kind, Text: t})
			return
		}
		// One element can hold several mods separated by <br>.
		for _, l := range blockLines(s) {
			cur.Lines = append(cur.Lines, Line{Kind: kind, Text: l})
		}
	}
	content := pop.ChildrenFiltered(".content")
	if content.Length() == 0 {
		content = pop
	}
	content.Children().Each(func(_ int, s *goquery.Selection) {
		switch {
		case s.HasClass("itemHeader"):
		case s.HasClass("hybridHeader"):
			flush()
			cur = &Block{Heading: text(s)}
		case s.HasClass("Stats"):
			s.Children().Each(func(_ int, l *goquery.Selection) { add(l) })
		default:
			add(s)
		}
	})
	flush()
	return c
}

func parseSections(doc *goquery.Document) []Section {
	var out []Section
	seen := map[string][]int{} // title → indexes in out
	doc.Find(".card").Each(func(_ int, card *goquery.Selection) {
		if card.ParentsFiltered(".card, .newItemPopup, .modal").Length() > 0 {
			return // nested in another card, a tooltip or a dialog
		}
		header := card.ChildrenFiltered(".card-header").First()
		if header.Length() == 0 {
			return
		}
		title, count := splitTitle(text(header))
		if !hasLetter.MatchString(title) {
			return
		}
		s := parseBody(card.Children().Not(".card-header"), count)
		if s.Size() == 0 {
			return
		}
		s.Title, s.Count = title, count
		s.Tab, _ = card.Closest(".tab-pane").Attr("id")
		for _, i := range seen[title] {
			if sameContent(out[i], s) {
				return // the site repeats some cards in several tabs
			}
		}
		if n := len(seen[title]); n > 0 {
			s.Title = fmt.Sprintf("%s #%d", title, n+1)
		}
		seen[title] = append(seen[title], len(out))
		out = append(out, s)
	})
	return out
}

// parseBody reads a card body as a table, a mod list, a list of entries or
// plain text. When a body could be read several ways, it picks the reading
// whose size is closest to the count the card's header declares.
func parseBody(body *goquery.Selection, count int) Section {
	var candidates []Section
	if tables := topLevel(visible(body, "table"), "table"); tables.Length() > 0 {
		var s Section
		s.Columns, s.Rows = parseTables(tables)
		candidates = append(candidates, s)
	}
	if mods := visible(body, ".mod-title"); mods.Length() > 0 {
		candidates = append(candidates, Section{Text: modLines(mods)})
	}
	if cols := topLevel(visible(body, ".col"), ".col"); cols.Length() > 0 {
		candidates = append(candidates, Section{Text: entryLines(cols)})
	}
	if len(candidates) == 0 {
		return Section{Text: blockLines(body)}
	}
	best := candidates[0]
	if count >= 0 {
		for _, c := range candidates[1:] {
			if abs(c.Size()-count) < abs(best.Size()-count) {
				best = c
			}
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func sameContent(a, b Section) bool {
	return slices.Equal(a.Columns, b.Columns) && slices.Equal(a.Text, b.Text) &&
		slices.EqualFunc(a.Rows, b.Rows, slices.Equal[[]string])
}

// topLevel drops elements nested inside another element matching sel.
func topLevel(s *goquery.Selection, sel string) *goquery.Selection {
	return s.FilterFunction(func(_ int, e *goquery.Selection) bool {
		return e.ParentsFiltered(sel).Length() == 0
	})
}

func splitTitle(t string) (string, int) {
	if m := countRe.FindStringSubmatch(t); m != nil {
		if n, err := strconv.Atoi(m[2]); err == nil {
			return strings.TrimSpace(m[1]), n
		}
	}
	return t, -1
}

// parseTables reads one table, or merges several. Tables with different
// headers (one per weapon type, say) become rows of [group, entry].
func parseTables(tables *goquery.Selection) ([]string, [][]string) {
	if tables.Length() == 1 {
		return parseTable(tables)
	}
	type tbl struct {
		cols []string
		rows [][]string
	}
	var all []tbl
	same := true
	tables.Each(func(i int, t *goquery.Selection) {
		c, r := parseTable(t)
		all = append(all, tbl{c, r})
		same = same && slices.Equal(c, all[0].cols)
	})
	var rows [][]string
	if same {
		for _, t := range all {
			rows = append(rows, t.rows...)
		}
		return all[0].cols, rows
	}
	for _, t := range all {
		group := strings.Join(nonEmpty(t.cols), " / ")
		for _, r := range t.rows {
			rows = append(rows, []string{group, strings.Join(nonEmpty(r), " | ")})
		}
	}
	return []string{"Group", "Entry"}, rows
}

func nonEmpty(ss []string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseTable(table *goquery.Selection) ([]string, [][]string) {
	var cols []string
	table.Find("thead tr").First().Children().Each(func(_ int, th *goquery.Selection) {
		cols = append(cols, text(th))
	})
	var rows [][]string
	table.Find("tr").Each(func(_ int, tr *goquery.Selection) {
		if tr.ParentsFiltered("thead").Length() > 0 || tr.ParentsFiltered("table").First().Get(0) != table.Get(0) {
			return
		}
		var row []string
		tr.ChildrenFiltered("td, th").Each(func(_ int, td *goquery.Selection) {
			row = append(row, strings.Join(blockLines(td), "; "))
		})
		if strings.Join(row, "") != "" {
			rows = append(rows, row)
		}
	})
	if cols == nil && len(rows) > 0 {
		cols = []string{}
	}
	return cols, rows
}

// visible finds elements matching sel under s that are not inside a dialog
// (the site puts detail tables in hidden .modal elements).
func visible(s *goquery.Selection, sel string) *goquery.Selection {
	return s.Find(sel).FilterFunction(func(_ int, e *goquery.Selection) bool {
		return e.ParentsFiltered(".modal").Length() == 0 && !e.HasClass("modal")
	})
}

// entryLines renders list entries (.col) one per line, joining each entry's
// own lines with " · ".
func entryLines(cols *goquery.Selection) []string {
	var out []string
	cols.Each(func(_ int, c *goquery.Selection) {
		if c.ParentsFiltered(".col").Length() > 0 {
			return
		}
		if l := strings.Join(blockLines(c), " · "); l != "" {
			out = append(out, l)
		}
	})
	return out
}

// modLines renders .mod-title rows as "mod text (tag; tiers 1, iLvL 1, weight 1)".
func modLines(mods *goquery.Selection) []string {
	var out []string
	mods.Each(func(_ int, m *goquery.Selection) {
		m = m.Clone()
		var meta, tags []string
		m.Find(".badge").Each(func(_ int, b *goquery.Selection) {
			if t, ok := b.Attr("title"); ok && t != "" {
				meta = append(meta, t+" "+text(b))
			} else if t := text(b); t != "" {
				tags = append(tags, t)
			}
			b.Remove()
		})
		l := text(m)
		if l == "" {
			return
		}
		if extra := strings.Join(slices.Concat(tags, meta), ", "); extra != "" {
			l += " (" + extra + ")"
		}
		out = append(out, l)
	})
	return out
}

// blockLines returns the text of a card body as lines, one per block-level
// element or line break.
func blockLines(s *goquery.Selection) []string {
	var lines []string
	for _, l := range strings.Split(rawText(s), "\n") {
		if l = clean(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// text returns s's visible text on one line.
func text(s *goquery.Selection) string {
	return clean(strings.ReplaceAll(rawText(s), "\n", " "))
}

var blockTags = map[string]bool{
	"br": true, "div": true, "p": true, "li": true, "tr": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "h5": true, "h6": true, "ul": true, "ol": true, "table": true,
}

// rawText concatenates text nodes, putting newlines around block elements
// and skipping elements the site hides or uses only for tooltips.
func rawText(s *goquery.Selection) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
			return
		case html.ElementNode:
			if skipElement(n) {
				return
			}
		}
		block := n.Type == html.ElementNode && blockTags[n.Data]
		if block {
			b.WriteByte('\n')
		}
		if n.Type == html.ElementNode && (n.Data == "td" || n.Data == "th") {
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if block {
			b.WriteByte('\n')
		}
	}
	for _, n := range s.Nodes {
		walk(n)
	}
	return b.String()
}

func skipElement(n *html.Node) bool {
	switch n.Data {
	case "script", "style", "img", "button", "select", "input", "svg":
		return true
	}
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				switch c {
				case "d-none", "modal", "dropdown-menu", "tooltip", "popover":
					return true
				}
			}
		}
		if a.Key == "style" && strings.Contains(strings.ReplaceAll(a.Val, " ", ""), "display:none") {
			return true
		}
	}
	return false
}

var spaceRe = regexp.MustCompile(`\s+`)
var spaceBeforePunct = regexp.MustCompile(` ([,.:;%)])`)

func clean(s string) string {
	s = strings.ReplaceAll(s, " ", " ")
	s = strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
	return spaceBeforePunct.ReplaceAllString(s, "$1")
}
