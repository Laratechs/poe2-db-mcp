package parse

import (
	"strings"
)

// FindSection returns the section best matching name: an exact title
// (case-insensitive), then a title starting with name, then a title
// containing it, then one whose words all start with name's words.
func (p *Page) FindSection(name string) (Section, bool) {
	q := strings.ToLower(strings.Join(strings.Fields(name), " "))
	if q == "" {
		return Section{}, false
	}
	tests := []func(t string) bool{
		func(t string) bool { return t == q },
		func(t string) bool { return strings.HasPrefix(t, q) },
		func(t string) bool { return strings.Contains(t, q) },
		func(t string) bool { return wordsPrefix(strings.Fields(q), strings.Fields(t)) },
	}
	for _, match := range tests {
		for _, s := range p.Sections {
			if match(strings.ToLower(s.Title)) {
				return s, true
			}
		}
	}
	return Section{}, false
}

// SectionTitles lists the page's section titles in page order.
func (p *Page) SectionTitles() []string {
	out := make([]string, len(p.Sections))
	for i, s := range p.Sections {
		out[i] = s.Title
	}
	return out
}

func wordsPrefix(q, t []string) bool {
	if len(q) > len(t) {
		return false
	}
	used := make([]bool, len(t))
outer:
	for _, w := range q {
		for i, tw := range t {
			if !used[i] && strings.HasPrefix(tw, w) {
				used[i] = true
				continue outer
			}
		}
		return false
	}
	return true
}
