package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"hey/internal/chat"
)

// TestConverseMultiTurn drives the whole loop against a fake chat/completions
// server: argv question, one follow-up, then exit.
func TestConverseMultiTurn(t *testing.T) {
	var (
		mu   sync.Mutex
		seen [][]chat.Message
		sids []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []chat.Message  `json:"messages"`
			Tools    json.RawMessage `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
		}
		if req.Tools != nil {
			t.Errorf("request carried tools: %s", req.Tools)
		}
		mu.Lock()
		seen = append(seen, req.Messages)
		sids = append(sids, r.Header.Get("X-Session-Id"))
		n := len(seen)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer %d\"}}]}\n\ndata: [DONE]\n\n", n)
	}))
	defer srv.Close()

	client := &chat.Client{URL: srv.URL, Model: "auto", SessionID: "hey-test"}
	var out, errOut strings.Builder
	err := converse(client, nil, "error: cannot find -lfoo", "what does that error mean", "", nil,
		strings.NewReader("and the fix?\nexit\n"), &out, &errOut, options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr: %s", errOut.String())
	}
	if !strings.Contains(out.String(), "answer 1") || !strings.Contains(out.String(), "answer 2") {
		t.Fatalf("stdout: %q", out.String())
	}
	if len(seen) != 2 {
		t.Fatalf("requests = %d", len(seen))
	}

	// Turn 1: system + user (with captured output).
	t1 := seen[0]
	if len(t1) != 2 || t1[0].Role != "system" || !strings.Contains(t1[1].Content, "cannot find -lfoo") {
		t.Fatalf("turn 1 messages: %+v", t1)
	}
	// Turn 2: full history, follow-up sent bare (output not repeated).
	t2 := seen[1]
	if len(t2) != 4 || t2[2].Role != "assistant" || t2[2].Content != "answer 1" || t2[3].Content != "and the fix?" {
		t.Fatalf("turn 2 messages: %+v", t2)
	}
	if sids[0] != "hey-test" || sids[1] != "hey-test" {
		t.Fatalf("session ids: %v", sids)
	}
}

// TestConverseFailedTurnIsRetryable checks a failed first turn doesn't lose
// the captured output for the retry.
func TestConverseFailedTurnIsRetryable(t *testing.T) {
	calls := 0
	var second []chat.Message
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			http.Error(w, "no route", http.StatusBadGateway)
			return
		}
		var req struct {
			Messages []chat.Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		second = req.Messages
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	var out, errOut strings.Builder
	err := converse(&chat.Client{URL: srv.URL}, nil, "boom", "why?", "", nil, strings.NewReader("why?\n"), &out, &errOut, options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "502") {
		t.Fatalf("stderr: %q", errOut.String())
	}
	if len(second) != 2 || !strings.Contains(second[1].Content, "boom") {
		t.Fatalf("retry lost context: %+v", second)
	}
}
