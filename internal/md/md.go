// Package md renders the model's markdown for a terminal, streaming: each
// complete line is styled as soon as it arrives, so output still appears while
// the reply is being generated. It is deliberately small: fenced code blocks,
// headings, lists, quotes, inline code, bold, italic and links. Anything else
// passes through unchanged.
package md

import (
	"io"
	"regexp"
	"strings"
)

// Style escape sequences (dimmed/bold/italic/cyan), reset with \x1b[0m.
const (
	reset  = "\x1b[0m"
	bold   = "\x1b[1m"
	italic = "\x1b[3m"
	dim    = "\x1b[2m"
	cyan   = "\x1b[36m"
)

// Writer renders markdown written to it into dst, line by line. The last
// partial line is rendered on Flush.
type Writer struct {
	dst     io.Writer
	buf     string
	inFence bool
}

func NewWriter(dst io.Writer) *Writer { return &Writer{dst: dst} }

// Write buffers p and emits every line that is now complete.
func (w *Writer) Write(p []byte) (int, error) {
	w.buf += string(p)
	for {
		i := strings.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := w.buf[:i]
		w.buf = w.buf[i+1:]
		if err := w.line(line); err != nil {
			return len(p), err
		}
		if _, err := io.WriteString(w.dst, "\n"); err != nil {
			return len(p), err
		}
	}
	return len(p), nil
}

// Flush renders any pending partial line.
func (w *Writer) Flush() error {
	if w.buf == "" {
		return nil
	}
	line := w.buf
	w.buf = ""
	return w.line(line)
}

var (
	heading  = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.*?)\s*#*\s*$`)
	bullet   = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	quote    = regexp.MustCompile(`^\s*>\s?(.*)$`)
	rule     = regexp.MustCompile(`^\s{0,3}(-{3,}|\*{3,}|_{3,})\s*$`)
	fence    = regexp.MustCompile("^\\s*```(.*)$")
	codeSpan = regexp.MustCompile("`([^`]+)`")
	link     = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	boldRe   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	italRe   = regexp.MustCompile(`(^|[\s(])\*([^*\s][^*]*)\*`)
)

func (w *Writer) line(line string) error {
	if m := fence.FindStringSubmatch(line); m != nil {
		w.inFence = !w.inFence
		text := "```" + strings.TrimSpace(m[1])
		_, err := io.WriteString(w.dst, dim+text+reset)
		return err
	}
	if w.inFence {
		// Code passes through verbatim, indented and dimmed so it reads as
		// code without a background colour that would hurt low-contrast themes.
		_, err := io.WriteString(w.dst, dim+"  "+line+reset)
		return err
	}
	if rule.MatchString(line) {
		_, err := io.WriteString(w.dst, dim+"────────"+reset)
		return err
	}
	if m := heading.FindStringSubmatch(line); m != nil {
		_, err := io.WriteString(w.dst, bold+inline(m[1])+reset)
		return err
	}
	if m := bullet.FindStringSubmatch(line); m != nil {
		_, err := io.WriteString(w.dst, m[1]+"• "+inline(m[2]))
		return err
	}
	if m := quote.FindStringSubmatch(line); m != nil {
		_, err := io.WriteString(w.dst, dim+"│ "+inline(m[1])+reset)
		return err
	}
	_, err := io.WriteString(w.dst, inline(line))
	return err
}

// inline renders inline markdown in one line. Code spans are rendered first
// and their contents are not touched by the other rules.
func inline(s string) string {
	var spans []string
	s = codeSpan.ReplaceAllStringFunc(s, func(m string) string {
		spans = append(spans, m[1:len(m)-1])
		return "\x00" + string(rune('a'+len(spans)-1)) + "\x00"
	})
	s = link.ReplaceAllString(s, "$1 ("+dim+"$2"+reset+")")
	s = boldRe.ReplaceAllString(s, bold+"$1"+reset)
	s = italRe.ReplaceAllString(s, "$1"+italic+"$2"+reset)
	for i, span := range spans {
		s = strings.Replace(s, "\x00"+string(rune('a'+i))+"\x00", cyan+span+reset, 1)
	}
	return s
}
