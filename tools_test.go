package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"hey/internal/chat"
)

const gitPage = `GIT-REBASE(1)                      Git Manual                     GIT-REBASE(1)

NAME
       git-rebase - Reapply commits on top of another base tip

OPTIONS
       --onto <newbase>
           Starting point at which to create the new commits.

       -i, --interactive
           Make a list of the commits which are about to be rebased.

EXAMPLES
       git rebase -i HEAD~3

Git 2.47.3                         07/30/2025                     GIT-REBASE(1)`

// scriptedModel is a fake chat/completions server. Each request gets the next
// scripted response: SSE "data:" payloads (without the prefix).
type scriptedModel struct {
	t        *testing.T
	mu       sync.Mutex
	script   [][]string
	requests []recordedRequest
}

type recordedRequest struct {
	Messages []chat.Message  `json:"messages"`
	Tools    json.RawMessage `json:"tools"`
}

func (m *scriptedModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req recordedRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		m.t.Errorf("decode: %v", err)
	}
	m.mu.Lock()
	n := len(m.requests)
	m.requests = append(m.requests, req)
	m.mu.Unlock()
	if n >= len(m.script) {
		m.t.Errorf("unexpected request %d", n+1)
		http.Error(w, "no more script", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, d := range m.script[n] {
		_, _ = fmt.Fprintf(w, "data: %s\n\n", d)
	}
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
}

func text(s string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": s}}}})
	return string(b)
}

func toolCall(index int, id, args string) string {
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{
		"tool_calls": []any{map[string]any{"index": index, "id": id, "type": "function",
			"function": map[string]any{"name": "get_manpage", "arguments": args}}},
	}}}})
	return string(b)
}

func runConverse(t *testing.T, script [][]string, questions string, man *fakeMan) (*scriptedModel, string, string) {
	t.Helper()
	model := &scriptedModel{t: t, script: script}
	srv := httptest.NewServer(model)
	t.Cleanup(srv.Close)
	var out, status, errOut strings.Builder
	tb := newToolbox(man.run, nil, &status)
	client := &chat.Client{URL: srv.URL, Tools: tb.tools()}
	if err := converse(client, tb, "ctx", "", strings.NewReader(questions), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr: %s", errOut.String())
	}
	return model, out.String(), status.String()
}

func TestToolLoopReadsSection(t *testing.T) {
	man := &fakeMan{pages: map[string]string{"git-rebase": gitPage}}
	model, out, status := runConverse(t, [][]string{
		{toolCall(0, "c1", `{"name":"git-rebase","section":"options"}`)},
		{text("Use --onto.")},
	}, "what does --onto do?\nexit\n", man)

	if len(model.requests) != 2 {
		t.Fatalf("requests = %d", len(model.requests))
	}
	if !strings.Contains(string(model.requests[0].Tools), `"get_manpage"`) {
		t.Fatalf("tool not offered: %s", model.requests[0].Tools)
	}
	second := model.requests[1].Messages
	// system, user, assistant(tool_calls), tool
	if len(second) != 4 || second[2].Role != "assistant" || len(second[2].ToolCalls) != 1 ||
		second[3].Role != "tool" || second[3].ToolCallID != "c1" {
		t.Fatalf("second request messages: %+v", second)
	}
	result := second[3].Content
	if !strings.Contains(result, "--onto <newbase>") || strings.Contains(result, "EXAMPLES") || strings.Contains(result, "Git 2.47.3") {
		t.Fatalf("tool result should be the OPTIONS section only:\n%s", result)
	}
	if !strings.Contains(out, "Use --onto.") || !strings.Contains(status, "(reading man git-rebase: options)") {
		t.Fatalf("out %q status %q", out, status)
	}
	if !reflect.DeepEqual(man.asked, []string{"git-rebase"}) {
		t.Fatalf("man asked for %v", man.asked)
	}
}

func TestToolLoopKeepsExchangeInHistory(t *testing.T) {
	man := &fakeMan{pages: map[string]string{"git-rebase": gitPage}}
	model, _, _ := runConverse(t, [][]string{
		{toolCall(0, "c1", `{"name":"git-rebase"}`)},
		{text("first answer")},
		{text("second answer")},
	}, "q1\nq2\nexit\n", man)

	third := model.requests[2].Messages
	roles := make([]string, len(third))
	for i, m := range third {
		roles[i] = m.Role
	}
	want := []string{"system", "user", "assistant", "tool", "assistant", "user"}
	if !reflect.DeepEqual(roles, want) {
		t.Fatalf("follow-up history roles %v, want %v", roles, want)
	}
	if !strings.Contains(third[3].Content, `Man page for "git-rebase"`) {
		t.Fatalf("whole-page result: %q", third[3].Content)
	}
}

func TestToolLoopRejectsBadNamesWithoutRunningMan(t *testing.T) {
	man := &fakeMan{}
	model, _, _ := runConverse(t, [][]string{
		{
			toolCall(0, "a", `{"name":"-P sh"}`),
			toolCall(1, "b", `{"name":"../../etc/passwd"}`),
			toolCall(2, "c", `not json`),
			toolCall(3, "d", `{"name":"nosuch"}`),
		},
		{text("ok")},
	}, "q\nexit\n", man)

	if !reflect.DeepEqual(man.asked, []string{"nosuch"}) {
		t.Fatalf("man was run for %v; only the valid name may reach it", man.asked)
	}
	results := map[string]string{}
	for _, m := range model.requests[1].Messages {
		if m.Role == "tool" {
			results[m.ToolCallID] = m.Content
		}
	}
	for id, want := range map[string]string{
		"a": "not a valid man page name",
		"b": "not a valid man page name",
		"c": "arguments must be JSON",
		"d": `There is no man page for "nosuch"`,
	} {
		if !strings.Contains(results[id], want) {
			t.Errorf("result %s = %q, want it to contain %q", id, results[id], want)
		}
	}
}

func TestToolLoopIsCapped(t *testing.T) {
	man := &fakeMan{pages: map[string]string{"ls": "NAME\n       ls - list"}}
	call := []string{toolCall(0, "x", `{"name":"ls"}`)}
	script := [][]string{}
	for i := 0; i < maxToolRounds; i++ {
		script = append(script, call)
	}
	script = append(script, []string{text("final")})
	model, out, _ := runConverse(t, script, "q\nexit\n", man)

	if len(model.requests) != maxToolRounds+1 {
		t.Fatalf("requests = %d, want %d", len(model.requests), maxToolRounds+1)
	}
	if last := model.requests[maxToolRounds]; last.Tools != nil {
		t.Fatalf("last request still offered tools: %s", last.Tools)
	}
	if !strings.Contains(out, "final") {
		t.Fatalf("out %q", out)
	}
	if len(man.asked) != 1 {
		t.Fatalf("repeat lookups should be cached, man asked %v", man.asked)
	}
}

func TestPageResultTruncatesAndListsSections(t *testing.T) {
	big := "NAME\n       big - big\n\nOPTIONS\n" + strings.Repeat("       --flag  does a thing\n", 2000) + "\nEXAMPLES\n       big --flag\n"
	got := pageResult("big", "", big)
	if len(got) > toolResultMax+512 || !strings.Contains(got, "Its sections are: NAME, OPTIONS, EXAMPLES") {
		t.Fatalf("len %d, head %.200q", len(got), got)
	}
	if got := pageResult("big", "EXAMPLES", big); !strings.Contains(got, "big --flag") || strings.Contains(got, "does a thing") {
		t.Fatalf("section: %q", got)
	}
	if got := pageResult("big", "BUGS", big); !strings.Contains(got, `has no section "BUGS"`) {
		t.Fatalf("missing section: %q", got)
	}
}
