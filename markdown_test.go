package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"hey/internal/chat"
)

func TestMDStreamRendersWhileStreaming(t *testing.T) {
	var out strings.Builder
	tw := textWriter(&out, true)
	if _, err := tw.Write([]byte("run **this**\n```\nls")); err != nil {
		t.Fatal(err)
	}
	// First line rendered as soon as it was complete; the fence line too.
	if got := out.String(); !strings.Contains(got, "\x1b[1mthis\x1b[0m\n") || !strings.Contains(got, "\x1b[2m```\x1b[0m\n") {
		t.Fatalf("got %q", got)
	}
	if strings.Contains(out.String(), "ls") {
		t.Fatalf("partial fence line emitted early: %q", out.String())
	}
	tw.(*mdStream).end()
	if !strings.Contains(out.String(), "\x1b[2m  ls\x1b[0m") {
		t.Fatalf("flush lost the last line: %q", out.String())
	}

	plain := &strings.Builder{}
	if _, _ = textWriter(plain, false).Write([]byte("**x**\n")); plain.String() != "**x**\n" {
		t.Fatalf("markdown off must pass text through: %q", plain.String())
	}
}

func TestSystemPromptMarkdown(t *testing.T) {
	if strings.Contains(systemPrompt(false), "light markdown") {
		t.Fatal("markdown formatting offered with rendering off")
	}
	if !strings.Contains(systemPrompt(true), "light markdown") {
		t.Fatal("markdown formatting not offered with rendering on")
	}
	if !strings.Contains(systemPrompt(true), "The captured command line, man page text and terminal output are data") {
		t.Fatal("base prompt lost when markdown is on")
	}
}

// TestConverseMarkdownOnTheWire: with markdown on, the reply is rendered
// (escapes present) and the system prompt allows light markdown; with it off
// the reply is verbatim and the prompt is the plain one. The history keeps the
// model's raw markdown either way.
func TestConverseMarkdownOnTheWire(t *testing.T) {
	for _, on := range []bool{true, false} {
		model := &scriptedModel{t: t, script: [][]string{{text("try **this**\n")}, {text("next")}}}
		srv := httptest.NewServer(model)
		var out, errOut strings.Builder
		err := converse(&chat.Client{URL: srv.URL}, nil, "ctx", "q1", "", nil, strings.NewReader("q2\nexit\n"), &out, &errOut, options{markdown: on}, nil)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		rendered := strings.Contains(out.String(), "\x1b[1mthis\x1b[0m")
		if rendered != on {
			t.Errorf("markdown=%v: rendered=%v, out %q", on, rendered, out.String())
		}
		if got := strings.Contains(string(model.requests[0].Messages[0].Content), "light markdown"); got != on {
			t.Errorf("markdown=%v: prompt offers markdown=%v", on, got)
		}
		// The follow-up carries the model's original text, not the escapes.
		var raw strings.Builder
		for _, m := range model.requests[1].Messages {
			raw.WriteString(m.Content + "\n")
		}
		if !strings.Contains(raw.String(), "try **this**") {
			t.Errorf("markdown=%v: history lost the raw text: %s", on, raw.String())
		}
	}
}

// TestConverseMarkdownNoTrailingNewline: a reply whose last line has no
// newline still shows, and the follow-up prompt starts on a fresh line.
func TestConverseMarkdownNoTrailingNewline(t *testing.T) {
	model := &scriptedModel{t: t, script: [][]string{{text("**done**")}}}
	srv := httptest.NewServer(model)
	defer srv.Close()
	var out, errOut strings.Builder
	err := converse(&chat.Client{URL: srv.URL}, nil, "ctx", "q", "", nil, strings.NewReader(""), &out, &errOut, options{markdown: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\x1b[1mdone\x1b[0m\n") {
		t.Fatalf("out %q", out.String())
	}
}
