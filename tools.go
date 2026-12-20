package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

// showImageTool asks hey to display an image in the terminal (kitty graphics).
var showImageTool = chat.Tool{
	Type: "function",
	Function: chat.Function{
		Name: "show_image",
		Description: "Display a PNG image file from the user's machine in their terminal, e.g. a diagram, " +
			"screenshot or plot that would help explain something. The user sees it; you do not. Give a short caption.",
		Parameters: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "Path to a PNG file, e.g. ~/plot.png or an absolute path."},
    "caption": {"type": "string", "description": "Optional one-line caption shown above the image."}
  },
  "required": ["path"]
}`),
	},
}

// manpageToolWithNotes is get_manpage plus a source argument, offered when the
// user has their own notes pages.
var manpageToolWithNotes = chat.Tool{
	Type: "function",
	Function: chat.Function{
		Name: "get_manpage",
		Description: "Read a man page, in full or one section of it (e.g. OPTIONS, EXAMPLES). " +
			"source \"system\" (default) reads the installed man pages; source \"notes\" reads the " +
			"user's own notes page for a command, which may hold their preferred usage. Use it when " +
			"the excerpt you were given is not enough, or for another command. It only reads documentation.",
		Parameters: json.RawMessage(`{
  "type": "object",
  "properties": {
    "name": {"type": "string", "description": "Page name, e.g. \"ls\" or \"git-rebase\"."},
    "section": {"type": "string", "description": "Optional heading to return instead of the whole page, e.g. \"OPTIONS\"."},
    "source": {"type": "string", "enum": ["system", "notes"], "description": "Which pages to read; default \"system\"."}
  },
  "required": ["name"]
}`),
	},
}

// toolbox runs the tools hey offers. The only one reads man pages through a
// fixed `man` invocation; the model picks the page, never the program.
type toolbox struct {
	run    manpage.Runner
	notes  *manpage.Source  // the user's notes pages; nil when not configured
	status io.Writer        // dim progress lines for the user
	pages  map[string]*page // looked up this session, including misses
	// redact masks secrets in a tool result before it is sent; nil = as is.
	redact func(string) (string, int)
	// showImage displays an image in the terminal; nil means show_image isn't
	// offered (e.g. not in kitty, or the model was started without it).
	showImage func(path, caption string) (string, error)
}

type page struct {
	text  string
	found bool
}

func newToolbox(run manpage.Runner, notes *manpage.Source, status io.Writer) *toolbox {
	return &toolbox{run: run, notes: notes, status: status, pages: map[string]*page{}}
}

func (tb *toolbox) tools() []chat.Tool {
	list := []chat.Tool{manpageTool}
	if tb.notes != nil {
		list[0] = manpageToolWithNotes
	}
	if tb.showImage != nil {
		list = append(list, showImageTool)
	}
	return list
}

// call runs one tool call and returns the text to send back to the model.
// Every failure is reported to the model as text, so it can carry on.
func (tb *toolbox) call(ctx context.Context, tc chat.ToolCall) string {
	if tc.Function.Name == showImageTool.Function.Name {
		return tb.callShowImage(tc)
	}
	if tc.Function.Name != manpageTool.Function.Name {
		return fmt.Sprintf("error: unknown tool %q", tc.Function.Name)
	}
	var args struct {
		Name    string `json:"name"`
		Section string `json:"section"`
		Source  string `json:"source"`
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
	var src manpage.Source
	what := "man " + name
	switch strings.TrimSpace(args.Source) {
	case "", "system":
	case "notes":
		if tb.notes == nil {
			return "error: the user has no notes pages configured"
		}
		src, what = *tb.notes, "your notes on "+name
	default:
		return `error: source must be "system" or "notes"`
	}

	label := what
	if section != "" {
		label += ": " + section
	}
	dimLine(tb.status, "reading "+label)

	p, err := tb.lookup(ctx, src, name)
	if err != nil {
		return fmt.Sprintf("error: could not read %s: %v", what, err)
	}
	if !p.found {
		dimLine(tb.status, "no "+what)
		if src.Dir != "" {
			return fmt.Sprintf("The user has no notes page for %q.", name)
		}
		return fmt.Sprintf("There is no man page for %q on this system.", name)
	}
	return tb.result(pageResult(name, section, p.text))
}

// callShowImage handles show_image: it displays the image for the user and
// tells the model what happened. It never reads images for the model; the user
// sees it, the model does not.
func (tb *toolbox) callShowImage(tc chat.ToolCall) string {
	if tb.showImage == nil {
		return "error: images can't be shown in this session"
	}
	var args struct {
		Path    string `json:"path"`
		Caption string `json:"caption"`
	}
	if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
		return `error: arguments must be JSON like {"path": "~/plot.png"}`
	}
	path := strings.TrimSpace(args.Path)
	if path == "" {
		return "error: path is required"
	}
	if strings.HasPrefix(path, "~/") {
		if home := os.Getenv("HOME"); home != "" {
			path = filepath.Join(home, path[2:])
		}
	}
	if len(path) > 4096 || strings.ContainsAny(path, "\n\x00") {
		return "error: invalid path"
	}
	res, err := tb.showImage(path, args.Caption)
	if err != nil {
		return "error: " + err.Error()
	}
	return res
}

// result applies redaction to a tool result on its way to the model.
func (tb *toolbox) result(s string) string {
	if tb.redact == nil {
		return s
	}
	masked, n := tb.redact(s)
	if note := redactNote(n); note != "" && tb.status != nil {
		dimLine(tb.status, note)
	}
	return masked
}

func (tb *toolbox) lookup(ctx context.Context, src manpage.Source, name string) (*page, error) {
	key := src.Dir + "\x00" + src.Section + "\x00" + name
	if p, ok := tb.pages[key]; ok {
		return p, nil
	}
	pg, err := manpage.LookupIn(ctx, tb.run, src, []string{name})
	switch {
	case err == nil:
		tb.pages[key] = &page{text: pg.Text, found: true}
	case errors.Is(err, manpage.ErrNotFound):
		tb.pages[key] = &page{}
	default:
		return nil, err // not cached: a timeout may not recur
	}
	return tb.pages[key], nil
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
