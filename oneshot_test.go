package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"hey/internal/chat"
)

// oneShotRun runs converse in one-shot mode against a fake server and returns
// the output, stderr and the number of requests made.
func oneShotRun(t *testing.T, question, questions string, fail bool) (out, errOut string, requests int32) {
	t.Helper()
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&n, 1)
		if fail {
			http.Error(w, "no route", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"the answer\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	var o, e strings.Builder
	err := converse(&chat.Client{URL: srv.URL}, nil, "ctx", question, "", nil, strings.NewReader(questions), &o, &e, options{oneShot: true}, nil)
	if (err != nil) != fail {
		t.Fatalf("err = %v, want failure=%v", err, fail)
	}
	return o.String(), e.String(), atomic.LoadInt32(&n)
}

// TestOneShotExitsAfterOneAnswer: with the question in argv, hey answers and
// stops even though more input is available at the prompt.
func TestOneShotExitsAfterOneAnswer(t *testing.T) {
	out, errOut, requests := oneShotRun(t, "what is this?", "a follow-up\nanother\n", false)
	if requests != 1 {
		t.Fatalf("requests = %d, want 1 (one-shot must not stay at the prompt)", requests)
	}
	if !strings.Contains(out, "the answer") || strings.Contains(out, "hey>") {
		t.Fatalf("out = %q; one-shot should not print the hey> prompt", out)
	}
	if errOut != "" {
		t.Fatalf("stderr = %q", errOut)
	}
}

// TestOneShotWithoutArgReadsOneQuestion: `echo "why?" | hey`-style use, or the
// hotkey with no question given: one question from the prompt, then exit.
func TestOneShotWithoutArgReadsOneQuestion(t *testing.T) {
	out, _, requests := oneShotRun(t, "", "what broke?\nsecond line ignored\n", false)
	if requests != 1 || !strings.Contains(out, "the answer") {
		t.Fatalf("requests = %d, out = %q", requests, out)
	}
	if !strings.Contains(out, "hey> ") {
		t.Fatalf("expected one prompt when the question is read from input: %q", out)
	}
}

// TestOneShotEmptyInputExits: no question at all is not an error and sends
// nothing.
func TestOneShotEmptyInputExits(t *testing.T) {
	_, _, requests := oneShotRun(t, "", "", false)
	if requests != 0 {
		t.Fatalf("requests = %d, want 0", requests)
	}
}

// TestOneShotFailureIsAnError: a failed answer returns the error (main prints
// it) rather than dropping it the way the interactive loop does.
func TestOneShotFailureIsAnError(t *testing.T) {
	_, errOut, _ := oneShotRun(t, "q", "", true)
	if errOut != "" {
		t.Fatalf("one-shot should not print the error itself; main does: %q", errOut)
	}
}
