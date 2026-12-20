package manpage

import (
	"regexp"
	"strings"
)

// Section is one top-level heading of a man page and the text under it.
type Section struct {
	Name string // e.g. "OPTIONS"
	Text string // the heading line and its body
}

// titleLine matches man's header and footer lines, which end in the page
// reference: "LS(1)   User Commands   LS(1)", "GNU coreutils 9.7  June 2025  LS(1)".
var titleLine = regexp.MustCompile(`\S\(\w+\)\s*$`)

// Sections splits cleaned man text at its headings: unindented lines other
// than the header and footer. Text before the first heading is dropped.
func Sections(text string) []Section {
	var (
		out  []Section
		cur  *Section
		body []string
	)
	flush := func() {
		if cur != nil {
			cur.Text = strings.TrimRight(strings.Join(body, "\n"), "\n")
			out = append(out, *cur)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if titleLine.MatchString(line) && !strings.HasPrefix(line, " ") {
			continue
		}
		if line != "" && line[0] != ' ' && line[0] != '\t' {
			flush()
			cur = &Section{Name: strings.TrimSpace(line)}
			body = []string{line}
			continue
		}
		if cur != nil {
			body = append(body, line)
		}
	}
	flush()
	return out
}

// FindSection returns the text of every section whose heading matches name,
// ignoring case, joined in page order. ok is false when none matches.
func FindSection(text, name string) (string, bool) {
	name = strings.TrimSpace(name)
	var parts []string
	for _, s := range Sections(text) {
		if strings.EqualFold(s.Name, name) {
			parts = append(parts, s.Text)
		}
	}
	return strings.Join(parts, "\n\n"), len(parts) > 0
}

// SectionNames lists a page's headings in order, without duplicates.
func SectionNames(text string) []string {
	var names []string
	seen := map[string]bool{}
	for _, s := range Sections(text) {
		if !seen[s.Name] {
			seen[s.Name] = true
			names = append(names, s.Name)
		}
	}
	return names
}
