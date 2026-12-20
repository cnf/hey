package md

import (
	"bytes"
	"strings"
	"testing"
)

func render(t *testing.T, chunks ...string) string {
	t.Helper()
	var buf bytes.Buffer
	w := NewWriter(&buf)
	for _, c := range chunks {
		if _, err := w.Write([]byte(c)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestInline(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"run `make -j4` now", "run " + cyan + "make -j4" + reset + " now"},
		{"**bold** and *it*", bold + "bold" + reset + " and " + italic + "it" + reset},
		{"see [docs](https://x.dev/a)", "see docs (" + dim + "https://x.dev/a" + reset + ")"},
		// code spans are not touched by bold/italic/link rules
		{"a `**not bold** [x](y)` b", "a " + cyan + "**not bold** [x](y)" + reset + " b"},
		// a lone asterisk is not italics
		{"2 * 3 * 4", "2 * 3 * 4"},
	}
	for _, c := range cases {
		if got := inline(c.in); got != c.want {
			t.Errorf("inline(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

func TestBlocks(t *testing.T) {
	got := render(t,
		"## Heading\n",
		"- item one\n",
		"  * nested `x`\n",
		"> quoted\n",
		"---\n",
		"```sh\n",
		"ls -la **not bold**\n",
		"```\n",
		"after\n",
	)
	want := bold + "Heading" + reset + "\n" +
		"• item one\n" +
		"  • nested " + cyan + "x" + reset + "\n" +
		dim + "│ quoted" + reset + "\n" +
		dim + "────────" + reset + "\n" +
		dim + "```sh" + reset + "\n" +
		dim + "  ls -la **not bold**" + reset + "\n" +
		dim + "```" + reset + "\n" +
		"after\n"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// TestStreamingLines: text appears as each line completes, and a partial line
// is only rendered on Flush; a fence split across chunks still works.
func TestStreamingLines(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	_, _ = w.Write([]byte("first **bo"))
	if buf.Len() != 0 {
		t.Fatalf("emitted a partial line: %q", buf.String())
	}
	_, _ = w.Write([]byte("ld**\nsecond\n```\nco"))
	if got := buf.String(); got != "first "+bold+"bold"+reset+"\nsecond\n"+dim+"```"+reset+"\n" {
		t.Fatalf("got %q", got)
	}
	_ = w.Flush()
	if got := buf.String(); !strings.HasSuffix(got, dim+"  co"+reset) {
		t.Fatalf("flush: %q", got)
	}
}

// TestUnclosedFencePassesThrough: if the stream ends inside a code fence the
// remaining text was still shown verbatim, not dropped.
func TestUnclosedFencePassesThrough(t *testing.T) {
	got := render(t, "```\ncode\n")
	if !strings.Contains(got, "  code") {
		t.Fatalf("got %q", got)
	}
}

func TestNoMarkdownLeaks(t *testing.T) {
	// Stripping must not leave escape-sequence debris for plain prose.
	got := render(t, "just a sentence, with a comma & a [bracket] alone.\n")
	if got != "just a sentence, with a comma & a [bracket] alone.\n" {
		t.Fatalf("got %q", got)
	}
}
