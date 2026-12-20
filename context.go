package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"hey/internal/manpage"
	"hey/internal/shellstate"
)

// manExcerpt is how much of the last command's man page is sent up front: the
// name, synopsis and the start of the description, not the full option list.
const manExcerpt = 4 * 1024

// terminalContext is what hey knows about the terminal before the first
// question: the last command (from the zsh hook), its man page and the
// captured output. Any part may be missing.
type terminalContext struct {
	last     *shellstate.State
	command  *manpage.Command
	page     *manpage.Page
	noPage   bool // a command was found but has no man page
	captured string
}

// gatherContext looks up the man page for the last command, if there is one.
func gatherContext(ctx context.Context, last *shellstate.State, captured string, run manpage.Runner) terminalContext {
	tc := terminalContext{last: last, captured: captured}
	if last == nil {
		return tc
	}
	line := last.Expanded
	if line == "" {
		line = last.Command
	}
	cmd, ok := manpage.Parse(line)
	if !ok {
		return tc
	}
	tc.command = &cmd
	p, err := manpage.Lookup(ctx, run, cmd.Candidates)
	switch {
	case err == nil:
		tc.page = &p
	case errors.Is(err, manpage.ErrNotFound):
		tc.noPage = true
	}
	// Any other error (man not installed, timeout): send no man context.
	return tc
}

// status writes the dim lines that tell the user what context hey is using.
func (tc terminalContext) status(w io.Writer) {
	dim := func(s string) { _, _ = fmt.Fprintf(w, "\x1b[2m(%s)\x1b[0m\n", s) }
	if tc.last != nil {
		dim("command: " + oneLine(tc.last.Command, 70))
	}
	switch {
	case tc.page != nil:
		dim("using man " + tc.page.Name)
	case tc.noPage:
		dim("no man page for " + tc.command.Name)
	}
}

// preamble renders the context for the first message; "" when there is none.
func (tc terminalContext) preamble() string {
	var parts []string
	if l := tc.last; l != nil {
		head := "Last command"
		switch l.Status {
		case "":
			head += " (still running)"
		case "0":
			head += " (succeeded, exit status 0)"
		default:
			head += " (failed, exit status " + l.Status + ")"
		}
		if l.Cwd != "" {
			head += ", run in " + l.Cwd
		}
		parts = append(parts, head+":\n<command>\n"+l.Command+"\n</command>")
	}
	switch {
	case tc.page != nil:
		text, cut := manpage.Excerpt(tc.page.Text, manExcerpt)
		attrs := fmt.Sprintf("name=%q", tc.page.Name)
		if cut {
			attrs += ` truncated="true"`
		}
		head := "Start of the man page for that command"
		if cut {
			head += " (truncated; the full option list is not included)"
		}
		parts = append(parts, head+":\n<manpage "+attrs+">\n"+text+"\n</manpage>")
	case tc.noPage:
		parts = append(parts, fmt.Sprintf("There is no man page for %q on this system; don't guess its options, say if you are unsure.", tc.command.Name))
	}
	if tc.captured != "" {
		parts = append(parts, "Output of the last command:\n<terminal-output>\n"+tc.captured+"\n</terminal-output>")
	}
	return strings.Join(parts, "\n\n")
}

// oneLine shortens s to its first line and at most n runes, for status lines.
func oneLine(s string, n int) string {
	more := false
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s, more = s[:i], true
	}
	if r := []rune(s); len(r) > n {
		s, more = string(r[:n]), true
	}
	if more {
		s += "…"
	}
	return s
}
