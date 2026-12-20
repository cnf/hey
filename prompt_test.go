package main

import (
	"strings"
	"testing"
)

// feed gives the prompt reader scripted bytes and returns what next() read and
// what it echoed (with escape sequences visible as \x1b).
func feed(t *testing.T, input string, asks int) (questions []string, out string) {
	t.Helper()
	pr := newPromptReader(strings.NewReader(input))
	var echo strings.Builder
	for i := 0; i < asks; i++ {
		q, ok := pr.next(&echo)
		if !ok {
			break
		}
		questions = append(questions, q)
	}
	return questions, echo.String()
}

func TestPromptPlainLines(t *testing.T) {
	qs, out := feed(t, "first question\nsecond\n", 3)
	if len(qs) != 2 || qs[0] != "first question" || qs[1] != "second" {
		t.Fatalf("questions %q", qs)
	}
	if !strings.Contains(out, "\nhey> ") || !strings.Contains(out, "first question") {
		t.Fatalf("echo %q", out)
	}
}

// TestPromptBracketedPaste: a multi-line paste arrives between ESC[200~ and
// ESC[201~ and is one question with its newlines kept, not one question per
// line; the text itself is not echoed back, only a "[pasted 3 lines] note".
func TestPromptBracketedPaste(t *testing.T) {
	input := "explain this: " + pasteStart + "error: cannot find -lfoo\nmake: *** [all] Error 2\nline three" + pasteEnd + "\n" + "and what about it?\n"
	qs, out := feed(t, input, 3)
	if len(qs) != 2 {
		t.Fatalf("questions = %d: %q", len(qs), qs)
	}
	want := "explain this: error: cannot find -lfoo\nmake: *** [all] Error 2\nline three"
	if qs[0] != want {
		t.Fatalf("pasted question:\n got %q\nwant %q", qs[0], want)
	}
	if qs[1] != "and what about it?" {
		t.Fatalf("follow-up %q", qs[1])
	}
	if !strings.Contains(out, "[pasted 3 lines]") {
		t.Fatalf("no paste note in %q", out)
	}
	if strings.Contains(out, "*** [all]") {
		t.Fatalf("pasted text was echoed: %q", out)
	}
}

// TestPromptPasteAlone: a paste with no typed text is the whole question.
func TestPromptPasteAlone(t *testing.T) {
	qs, _ := feed(t, pasteStart+"a\nb"+pasteEnd+"\n", 1)
	if len(qs) != 1 || qs[0] != "a\nb" {
		t.Fatalf("got %q", qs)
	}
}

// TestPromptArrowKeysIgnored: cursor keys arrive as escape sequences and must
// not end up in the question.
func TestPromptArrowKeysIgnored(t *testing.T) {
	qs, _ := feed(t, "ab\x1b[Ac\x1bODd\n", 1)
	if len(qs) != 1 || qs[0] != "abcd" {
		t.Fatalf("got %q", qs)
	}
}

func TestPromptBackspaceAndCtrlC(t *testing.T) {
	qs, _ := feed(t, "abx\x7fc\n", 1)
	if len(qs) != 1 || qs[0] != "abc" {
		t.Fatalf("backspace: got %q", qs)
	}
	// Ctrl-C clears the line and prompts again in the same call.
	qs, _ = feed(t, "nope\x03ok\n", 1)
	if len(qs) != 1 || qs[0] != "ok" {
		t.Fatalf("ctrl-c: got %q", qs)
	}
}

func TestPromptCRLFAndTrimming(t *testing.T) {
	qs, _ := feed(t, "  spaced  \r\n"+pasteStart+"a\r\nb\r\n"+pasteEnd+"\r\n", 2)
	if qs[0] != "spaced" || qs[1] != "a\nb" {
		t.Fatalf("got %q", qs)
	}
}

func TestPromptCtrlD(t *testing.T) {
	pr := newPromptReader(strings.NewReader("first\n\x04"))
	var out strings.Builder
	if q, ok := pr.next(&out); !ok || q != "first" {
		t.Fatalf("first: %q %v", q, ok)
	}
	if _, ok := pr.next(&out); ok {
		t.Fatal("Ctrl-D should end input")
	}
}

func TestPromptHugePasteTruncated(t *testing.T) {
	big := strings.Repeat("x", maxQuestion+500)
	qs, _ := feed(t, pasteStart+big+pasteEnd+"\n", 1)
	if len(qs) != 1 || len(qs[0]) > maxQuestion+60 || !strings.HasSuffix(qs[0], "[... question truncated ...]") {
		t.Fatalf("len %d, suffix %q", len(qs[0]), qs[0][max(0, len(qs[0])-40):])
	}
}
