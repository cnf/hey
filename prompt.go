package main

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"
)

// Bracketed-paste markers kitty sends around pasted text when the terminal is
// asked to (ESC[?2004h). A pasted block, which may span several lines, arrives
// between them and is taken as one question, newlines kept.
const (
	bracketedPasteOn  = "\x1b[?2004h"
	bracketedPasteOff = "\x1b[?2004l"
	pasteStart        = "\x1b[200~"
	pasteEnd          = "\x1b[201~"
)

// maxQuestion caps one question (a big paste); the rest is dropped with a note.
const maxQuestion = 32 * 1024

// promptReader reads questions for the hey> prompt. On a terminal (*os.File) it
// switches to raw mode while reading, so it controls echo and sees bracketed
// pastes: a multi-line paste becomes one question instead of being sent line by
// line. Off a terminal it reads the same byte stream without touching modes.
type promptReader struct {
	br  *bufio.Reader
	tty *os.File // non-nil when reading from a terminal
	// crPending is set when a question ended on a lone \r, so an immediately
	// following \n (the rest of a \r\n pair) is not taken as a second Enter.
	crPending bool
}

func newPromptReader(in io.Reader) *promptReader {
	pr := &promptReader{br: bufio.NewReader(in)}
	if f, ok := in.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			pr.tty = f
		}
	}
	return pr
}

// prompt states.
const (
	stBase = iota
	stEsc  // just saw ESC
	stCSI  // inside ESC [ ...
	stSS3  // inside ESC O <one byte>
	stPaste
)

// next shows the prompt and reads one question. ok is false at end of input.
// The returned text is trimmed; internal newlines from a paste are kept.
func (p *promptReader) next(out io.Writer) (string, bool) {
	if p.tty != nil {
		restore, err := enterRaw(p.tty)
		if err == nil {
			defer restore()
			// Ask the terminal to mark pastes, so a multi-line paste is taken
			// as one question.
			_, _ = io.WriteString(out, bracketedPasteOn)
			defer func() { _, _ = io.WriteString(out, bracketedPasteOff) }()
		}
	}
	_, _ = io.WriteString(out, "\nhey> ")

	var line, paste strings.Builder
	state := stBase
	var esc strings.Builder
	truncated := false

	finish := func() (string, bool) {
		q := strings.TrimSpace(normalizeNewlines(line.String()))
		if truncated {
			q += "\n[... question truncated ...]"
		}
		return q, true
	}

	for {
		b, err := p.br.ReadByte()
		if err != nil {
			if line.Len() > 0 || paste.Len() > 0 {
				_, _ = io.WriteString(out, "\n")
				return finish()
			}
			_, _ = io.WriteString(out, "\n")
			return "", false
		}
		switch state {
		case stPaste:
			paste.WriteByte(b)
			if s := paste.String(); strings.HasSuffix(s, pasteEnd) {
				body := strings.TrimSuffix(s, pasteEnd)
				paste.Reset()
				state = stBase
				if len(line.String())+len(body) > maxQuestion {
					room := maxQuestion - len(line.String())
					if room < 0 {
						room = 0
					}
					body = body[:room]
					truncated = true
				}
				line.WriteString(body)
				// The pasted text itself is not echoed; show what was taken.
				if n := strings.Count(body, "\n") + 1; n > 1 {
					_, _ = io.WriteString(out, "\x1b[2m[pasted "+strconv.Itoa(n)+" lines]\x1b[0m")
				} else {
					_, _ = io.WriteString(out, "\x1b[2m[pasted text]\x1b[0m")
				}
			}
		case stEsc:
			switch b {
			case '[':
				esc.Reset()
				esc.WriteString("\x1b[")
				state = stCSI
			case 'O':
				state = stSS3
			default:
				state = stBase // lone ESC: ignore
			}
		case stCSI:
			esc.WriteByte(b)
			if b >= 0x40 && b <= 0x7e { // final byte: the sequence is complete
				if esc.String() == pasteStart {
					state = stPaste
					paste.Reset()
				} else {
					state = stBase // arrows, function keys: ignored
				}
			}
		case stSS3:
			state = stBase // ESC O x: one final byte, ignored
		case stBase:
			switch {
			case b == 0x1b:
				state = stEsc
			case b == '\r' || b == '\n':
				if b == '\n' && p.crPending {
					p.crPending = false
					continue // the LF of a CRLF pair is not a second Enter
				}
				p.crPending = b == '\r'
				if line.Len() == 0 {
					return "", true // empty line: the caller treats it as done
				}
				_, _ = io.WriteString(out, "\n")
				return finish()
			case b == 0x03: // Ctrl-C: drop this question, stay at the prompt
				_, _ = io.WriteString(out, "^C")
				line.Reset()
				_, _ = io.WriteString(out, "\nhey> ")
			case b == 0x04: // Ctrl-D: end of input
				_, _ = io.WriteString(out, "\n")
				return "", false
			case b == 0x7f || b == 0x08: // backspace
				if s := line.String(); s != "" {
					r := []rune(s)
					line.Reset()
					line.WriteString(string(r[:len(r)-1]))
					_, _ = io.WriteString(out, "\b \b")
				}
			case b >= 0x20 && b != 0x7f: // printable: keep and echo
				if line.Len() < maxQuestion {
					line.WriteByte(b)
					_, _ = out.Write([]byte{b})
				} else {
					truncated = true
				}
			}
		}
	}
}

// normalizeNewlines turns the CR/CRLF line ends pasted text may carry into \n.
func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
