package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"hey/internal/chat"
	"hey/internal/manpage"
)

const (
	// toolResultMax caps one tool result. A full page larger than this comes
	// back as its start plus the list of sections to ask for.
	toolResultMax = 24 * 1024
	// maxToolRounds is how many times per question the model may call tools
	// before it must answer with what it has.
	maxToolRounds = 3
)

var manpageTool = chat.Tool{
	Type: "function",
	Function: chat.Function{
		Name: "get_manpage",
		Description: "Read a man page installed on the user's system, in full or one section of it " +
			"(e.g. OPTIONS, EXAMPLES). Use it when the excerpt you were given is not enough, or for " +
			"another command's page. It only reads documentation.",
		Parameters: json.RawMessage(`{
  "type": "object",
  "properties": {
    "name": {"type": "string", "description": "Page name, e.g. \"ls\" or \"git-rebase\"."},
    "section": {"type": "string", "description": "Optional heading to return instead of the whole page, e.g. \"OPTIONS\"."}
  },
  "required": ["name"]
}`),
	},
}

// toolbox runs the tools hey offers. The only one reads man pages through a
// fixed `man` invocation; the model picks the page, never the program.
type toolbox struct {
	run    manpage.Runner
	status io.Writer        // dim progress lines for the user
	pages  map[string]*page // looked up this session, including misses
}

type page struct {
	text  string
	found bool
}

func newToolbox(run manpage.Runner, status io.Writer) *toolbox {
	return &toolbox{run: run, status: status, pages: map[string]*page{}}
}

func (tb *toolbox) tools() []chat.Tool { return []chat.Tool{manpageTool} }

// call runs one tool call and returns the text to send back to the model.
// Every failure is reported to the model as text, so it can carry on.
func (tb *toolbox) call(ctx context.Context, tc chat.ToolCall) string {
	if tc.Function.Name != manpageTool.Function.Name {
		return fmt.Sprintf("error: unknown tool %q", tc.Function.Name)
	}
	var args struct {
		Name    string `json:"name"`
		Section string `json:"section"`
	}
	if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
		return "error: arguments must be JSON like {\"name\": \"ls\"}"
	}
	name := strings.TrimSpace(args.Name)
	if !manpage.ValidName(name) {
		return fmt.Sprintf("error: %q is not a valid man page name", args.Name)
	}
	section := strings.TrimSpace(args.Section)
	if len(section) > 64 || strings.ContainsAny(section, "\n\x1b") {
		return "error: invalid section name"
	}

	label := "man " + name
	if section != "" {
		label += ": " + section
	}
	dimLine(tb.status, "reading "+label)

	p, err := tb.lookup(ctx, name)
	if err != nil {
		return fmt.Sprintf("error: could not read the man page for %q: %v", name, err)
	}
	if !p.found {
		dimLine(tb.status, "no man page for "+name)
		return fmt.Sprintf("There is no man page for %q on this system.", name)
	}
	return pageResult(name, section, p.text)
}

func (tb *toolbox) lookup(ctx context.Context, name string) (*page, error) {
	if p, ok := tb.pages[name]; ok {
		return p, nil
	}
	pg, err := manpage.Lookup(ctx, tb.run, []string{name})
	switch {
	case err == nil:
		tb.pages[name] = &page{text: pg.Text, found: true}
	case errors.Is(err, manpage.ErrNotFound):
		tb.pages[name] = &page{}
	default:
		return nil, err // not cached: a timeout may not recur
	}
	return tb.pages[name], nil
}

// pageResult renders a whole page or one section for the model, within
// toolResultMax.
func pageResult(name, section, text string) string {
	sections := strings.Join(manpage.SectionNames(text), ", ")
	if section != "" {
		body, ok := manpage.FindSection(text, section)
		if !ok {
			return fmt.Sprintf("The man page for %q has no section %q. Its sections are: %s.", name, section, sections)
		}
		cut, truncated := manpage.Excerpt(body, toolResultMax)
		head := fmt.Sprintf("Section %s of the man page for %q", section, name)
		if truncated {
			head += " (truncated)"
		}
		return head + ":\n" + cut
	}
	cut, truncated := manpage.Excerpt(text, toolResultMax)
	if !truncated {
		return fmt.Sprintf("Man page for %q:\n%s", name, text)
	}
	return fmt.Sprintf("Man page for %q, truncated to its first %d KiB. Its sections are: %s. "+
		"Ask for one section to read the rest.\n%s", name, toolResultMax/1024, sections, cut)
}

func dimLine(w io.Writer, s string) {
	if w != nil {
		_, _ = fmt.Fprintf(w, "\x1b[2m(%s)\x1b[0m\n", s)
	}
}
