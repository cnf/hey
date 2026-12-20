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
// The user's own notes page, if any, gets its own budget of the same size.
const manExcerpt = 4 * 1024

// terminalContext is what hey knows about the terminal before the first
// question: the last command (from the zsh hook), its man page, the user's
// own notes on it and the captured output. Any part may be missing.
type terminalContext struct {
	last       *shellstate.State
	command    *manpage.Command
	page       *manpage.Page
	noPage     bool // a command was found but has no man page
	notes      *manpage.Page
	captured   string
	fromScreen bool // captured was read from kitty's screen, not piped in
}

// gatherContext looks up the man page and the user's notes (when notes is
// set) for the last command, if there is one. Redaction of what is sent
// happens in preamble, so the status line can still show the command as typed
// and the man page name comes from the real command.
func gatherContext(ctx context.Context, last *shellstate.State, captured string, run manpage.Runner, notes *manpage.Source) terminalContext {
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
	if notes != nil {
		if n, err := manpage.LookupIn(ctx, run, *notes, cmd.Candidates); err == nil {
			tc.notes = &n
		}
	}
	return tc
}

// status writes the dim lines that tell the user what context hey is using.
func (tc terminalContext) status(w io.Writer) {
	dim := func(s string) { dimLine(w, s) }
	if tc.last != nil {
		dim("command: " + oneLine(tc.last.Command, 70))
	}
	switch {
	case tc.page != nil:
		dim("using man " + tc.page.Name)
	case tc.noPage && tc.notes == nil:
		dim("no man page for " + tc.command.Name)
	}
	if tc.notes != nil {
		dim("using your notes on " + tc.notes.Name)
	}
}

// preamble renders the context for the first message; "" when there is none.
// It is not redacted: redaction happens on the whole outgoing message in
// converse, so the status line can still show the command as typed.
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
	if n := tc.notes; n != nil {
		text, cut := manpage.Excerpt(n.Text, manExcerpt)
		head := "The user's own notes on this command (their personal man page; prefer it where it applies)"
		if cut {
			head += " (truncated; use get_manpage with source \"notes\" for the rest)"
		}
		parts = append(parts, head+":\n<notes name=\""+n.Name+"\">\n"+text+"\n</notes>")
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
			head += " (truncated; use get_manpage for the rest)"
		}
		parts = append(parts, head+":\n<manpage "+attrs+">\n"+text+"\n</manpage>")
	case tc.noPage && tc.notes == nil:
		parts = append(parts, fmt.Sprintf("There is no man page for %q on this system; don't guess its options, say if you are unsure.", tc.command.Name))
	case tc.noPage:
		parts = append(parts, fmt.Sprintf("There is no system man page for %q, only the user's notes above.", tc.command.Name))
	}
	if tc.captured != "" {
		head := "Output of the last command"
		if tc.fromScreen {
			// kitty's last_non_empty_output: if the last command printed
			// nothing, this is an earlier command's output.
			head = "Most recent command output on screen (from the last command, or an earlier one if the last printed nothing)"
		}
		parts = append(parts, head+":\n<terminal-output>\n"+tc.captured+"\n</terminal-output>")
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
