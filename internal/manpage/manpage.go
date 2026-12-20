// Package manpage finds the program behind a command line and fetches a short
// excerpt of its man page. It only ever runs `man` with a fixed argument list
// and a validated page name; nothing it runs is chosen by the model.
package manpage

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// validName is what a page name may look like before it is passed to man.
var validName = regexp.MustCompile(`^[A-Za-z0-9_+][A-Za-z0-9._+-]*$`)

// ValidName reports whether name is safe to pass to man as a page name.
func ValidName(name string) bool {
	return len(name) <= 64 && validName.MatchString(name)
}

// wrappers run the command that follows them; their own options are skipped.
var wrappers = map[string]bool{
	"sudo": true, "doas": true, "env": true, "time": true, "nice": true,
	"nohup": true, "command": true, "builtin": true, "exec": true,
	"noglob": true, "nocorrect": true, "-": true, "strace": true,
	"ltrace": true, "watch": true, "xargs": true, "timeout": true,
}

// wrapperArgs are wrapper options that take a separate value (`sudo -u bob`).
var wrapperArgs = map[string]map[string]bool{
	"sudo":    {"-u": true, "-g": true, "-C": true, "-D": true, "-h": true, "-p": true, "-r": true, "-t": true, "-U": true},
	"doas":    {"-u": true, "-C": true},
	"env":     {"-u": true, "-C": true, "-S": true},
	"nice":    {"-n": true},
	"timeout": {"-s": true, "-k": true},
	"watch":   {"-n": true},
	"xargs":   {"-I": true, "-n": true, "-P": true, "-L": true, "-d": true, "-E": true, "-s": true},
	"strace":  {"-e": true, "-o": true, "-p": true, "-s": true},
	"ltrace":  {"-e": true, "-o": true, "-p": true, "-s": true},
}

// wrapperPositional is how many plain arguments a wrapper takes before the
// command (`timeout 5 make`).
var wrapperPositional = map[string]int{"timeout": 1}

// Command is the program a command line runs, as man page candidates.
type Command struct {
	Name       string   // program name, e.g. "git"
	Sub        string   // first subcommand-looking word, e.g. "rebase"; may be ""
	Candidates []string // pages to try, most specific first: git-rebase, git
}

// Parse finds the program behind the first simple command of line (aliases
// should already be expanded). ok is false when there is nothing to look up.
func Parse(line string) (Command, bool) {
	words := firstCommandWords(line)
	i := 0
	for i < len(words) {
		w := words[i]
		switch {
		case isAssignment(w):
			i++
		case wrappers[baseName(w)]:
			i = skipWrapper(words, i)
		default:
			return command(words[i:])
		}
	}
	return Command{}, false
}

func command(words []string) (Command, bool) {
	name := baseName(words[0])
	if !ValidName(name) {
		return Command{}, false
	}
	c := Command{Name: name}
	// A subcommand is the word right after the program (git rebase, docker
	// compose). Anything else (git -C dir rebase) falls back to the program.
	if len(words) > 1 {
		w := words[1]
		if !strings.HasPrefix(w, "-") && ValidName(w) && !strings.ContainsAny(w, "./") && isLetter(w[0]) {
			c.Sub = w
		}
	}
	if c.Sub != "" {
		c.Candidates = append(c.Candidates, name+"-"+c.Sub)
	}
	c.Candidates = append(c.Candidates, name)
	return c, true
}

func skipWrapper(words []string, i int) int {
	w := baseName(words[i])
	i++
	positional := wrapperPositional[w]
	for i < len(words) {
		a := words[i]
		switch {
		case a == "--":
			return i + 1
		case strings.HasPrefix(a, "-") && len(a) > 1:
			i++
			if wrapperArgs[w][a] && i < len(words) {
				i++ // the option's value
			}
		case w == "env" && isAssignment(a):
			i++
		case positional > 0:
			positional--
			i++
		default:
			return i
		}
	}
	return i
}

// firstCommandWords splits the first simple command of line into words. It is
// a rough shell tokenizer: enough to find a program name, not to run anything.
func firstCommandWords(line string) []string {
	var (
		words []string
		cur   strings.Builder
		inTok bool
		quote rune
	)
	flush := func() {
		if inTok {
			words = append(words, cur.String())
			cur.Reset()
			inTok = false
		}
	}
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote, inTok = r, true
		case '\\':
			if i+1 < len(rs) {
				i++
				cur.WriteRune(rs[i])
				inTok = true
			}
		case ' ', '\t':
			flush()
		case '\n', ';', '|', '&', '(', ')', '<', '>', '{', '}':
			flush()
			if len(words) > 0 {
				return words
			}
			// A leading `(`, `{` or redirection: keep looking.
		default:
			cur.WriteRune(r)
			inTok = true
		}
	}
	flush()
	return words
}

func isAssignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	for i, r := range w[:eq] {
		if r != '_' && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func isLetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

func baseName(w string) string {
	if i := strings.LastIndexByte(w, '/'); i >= 0 {
		return w[i+1:]
	}
	return w
}

// ErrNotFound means man has no page by that name.
var ErrNotFound = errors.New("no man page")

// Runner runs man with the given arguments and returns its stdout. It exists
// so tests can stand in for man.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// ExecMan runs the real man, never through a shell. The pager is disabled and
// the width fixed so the text doesn't depend on the overlay's size; any
// remaining formatting is removed by Clean.
func ExecMan(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "man", args...)
	cmd.Env = append(cmd.Environ(), "MANPAGER=cat", "PAGER=cat", "MANWIDTH=80")
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && out.Len() == 0 {
			return nil, ErrNotFound
		}
		if out.Len() == 0 {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

// Page is a fetched man page.
type Page struct {
	Name string // the page that was found, e.g. "git-rebase"
	Text string // plain text, formatting removed
}

// Source says where man looks. The zero Source is the system manpath; a
// notes Source is one directory and one section, e.g. ~/.config/man and
// "um", read with `man -M dir -s section`, independent of MANPATH.
type Source struct {
	Dir     string
	Section string
}

var validSection = regexp.MustCompile(`^[A-Za-z0-9]{1,16}$`)

// Valid reports whether s is safe to pass to man: an absolute directory with
// no NUL or newline, and a short alphanumeric section.
func (s Source) Valid() bool {
	if s == (Source{}) {
		return true
	}
	return filepath.IsAbs(s.Dir) && !strings.ContainsAny(s.Dir, "\x00\n") &&
		validSection.MatchString(s.Section)
}

func (s Source) args(name string) []string {
	args := []string{"-P", "cat"}
	if s.Dir != "" {
		args = append(args, "-M", s.Dir)
	}
	if s.Section != "" {
		args = append(args, "-s", s.Section)
	}
	return append(args, "--", name)
}

// Lookup returns the first of candidates that has a system man page.
func Lookup(ctx context.Context, run Runner, candidates []string) (Page, error) {
	return LookupIn(ctx, run, Source{}, candidates)
}

// LookupIn returns the first of candidates that has a page in src.
func LookupIn(ctx context.Context, run Runner, src Source, candidates []string) (Page, error) {
	if !src.Valid() {
		return Page{}, errors.New("invalid man page source")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, name := range candidates {
		if !ValidName(name) {
			continue
		}
		out, err := run(ctx, src.args(name)...)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return Page{}, err
		}
		if text := Clean(string(out)); text != "" {
			return Page{Name: name, Text: text}, nil
		}
	}
	return Page{}, ErrNotFound
}

var (
	overstrike = regexp.MustCompile(`.\x08`)
	ansiSGR    = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	blankRuns  = regexp.MustCompile(`\n{3,}`)
)

// Clean strips man's terminal formatting (overstrike bold/underline, SGR
// colours) and collapses runs of blank lines.
func Clean(s string) string {
	s = overstrike.ReplaceAllString(s, "")
	s = ansiSGR.ReplaceAllString(s, "")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	s = strings.Join(lines, "\n")
	s = blankRuns.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// Excerpt returns at most max bytes from the start of text, cut at a line
// boundary, and whether anything was cut.
func Excerpt(text string, max int) (string, bool) {
	if len(text) <= max {
		return text, false
	}
	cut := text[:max]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, "\n"), true
}
