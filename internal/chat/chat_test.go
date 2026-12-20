package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func sse(t *testing.T, check func(*http.Request, request), events ...string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if check != nil {
			check(r, req)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			_, _ = fmt.Fprintf(w, "%s\n\n", e)
		}
	}))
}

func delta(s string) string {
	b, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"delta": map[string]any{"content": s}}},
	})
	return "data: " + string(b)
}

func TestStreamConcatenatesDeltas(t *testing.T) {
	srv := sse(t, func(r *http.Request, req request) {
		if !req.Stream || req.Model != "auto" || len(req.Messages) != 1 {
			t.Errorf("unexpected request: %+v", req)
		}
		if got := r.Header.Get("X-Session-Id"); got != "abc" {
			t.Errorf("X-Session-Id = %q", got)
		}
	}, ": keepalive", delta("Hel"), delta("lo"), `data: {"choices":[{"delta":{}}]}`, "data: [DONE]")
	defer srv.Close()

	c := &Client{URL: srv.URL, Model: "auto", SessionID: "abc"}
	var out strings.Builder
	got, err := c.Stream(context.Background(), []Message{{Role: "user", Content: "hi"}}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != "Hello" || out.String() != "Hello" || got.ToolCalls != nil {
		t.Fatalf("reply %+v, written %q", got, out.String())
	}
}

func TestStreamWithoutDoneStillReturnsReply(t *testing.T) {
	srv := sse(t, nil, delta("partial"))
	defer srv.Close()
	got, err := (&Client{URL: srv.URL}).Stream(context.Background(), nil, &strings.Builder{})
	if err != nil || got.Content != "partial" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestStreamErrorEvent(t *testing.T) {
	srv := sse(t, nil, delta("a"), `data: {"error":{"message":"upstream died"}}`)
	defer srv.Close()
	got, err := (&Client{URL: srv.URL}).Stream(context.Background(), nil, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "upstream died") || got.Content != "a" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestStreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no route", http.StatusBadGateway)
	}))
	defer srv.Close()
	_, err := (&Client{URL: srv.URL}).Stream(context.Background(), nil, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "502") || !strings.Contains(err.Error(), "no route") {
		t.Fatalf("err = %v", err)
	}
}

func TestStreamBearerToken(t *testing.T) {
	var got []string
	srv := sse(t, func(r *http.Request, _ request) {
		got = append(got, r.Header.Get("Authorization"))
	}, "data: [DONE]")
	defer srv.Close()

	for _, key := range []string{"sk-test-123", ""} {
		if _, err := (&Client{URL: srv.URL, APIKey: key}).Stream(context.Background(), nil, &strings.Builder{}); err != nil {
			t.Fatal(err)
		}
	}
	if got[0] != "Bearer sk-test-123" || got[1] != "" {
		t.Fatalf("Authorization headers %q; want the token, then none at all", got)
	}
}

func TestRequestWithoutToolsHasNoToolsField(t *testing.T) {
	b, err := json.Marshal(request{Model: "auto", Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "tool") {
		t.Fatalf("request carries tool fields: %s", b)
	}
}

// TestStreamReportsServedModel feeds model fields the way routers report the
// model that actually served the request: only on some chunks, the first one
// winning.
func TestStreamReportsServedModel(t *testing.T) {
	// Routers report the model that actually served the request, often only on
	// the first chunk; later chunks may name something else or nothing.
	srv := sse(t, nil,
		`data: {"choices":[{"delta":{"content":"a"}}]}`,
		`data: {"model":"openrouter/gpt-small","choices":[{"delta":{"content":"b"}}]}`,
		`data: {"model":"something-else","choices":[{"delta":{"content":"c"}}]}`,
		"data: [DONE]")
	defer srv.Close()
	got, err := (&Client{URL: srv.URL}).Stream(context.Background(), nil, &strings.Builder{})
	if err != nil || got.Model != "openrouter/gpt-small" || got.Content != "abc" {
		t.Fatalf("got %+v, %v", got, err)
	}

	srv2 := sse(t, nil, `data: {"choices":[{"delta":{"content":"x"}}]}`, "data: [DONE]")
	defer srv2.Close()
	if got, _ := (&Client{URL: srv2.URL}).Stream(context.Background(), nil, &strings.Builder{}); got.Model != "" {
		t.Fatalf("no model reported, got %q", got.Model)
	}
}

// TestStreamAssemblesToolCalls feeds tool calls split across chunks the way
// OpenAI-style streams send them: id and name first, arguments in pieces,
// two calls interleaved by index.
func TestStreamAssemblesToolCalls(t *testing.T) {
	tools := []Tool{{Type: "function", Function: Function{Name: "get_manpage", Description: "d", Parameters: json.RawMessage(`{"type":"object"}`)}}}
	srv := sse(t, func(_ *http.Request, req request) {
		if !reflect.DeepEqual(req.Tools, tools) {
			t.Errorf("tools sent: %+v", req.Tools)
		}
	},
		delta("Let me check. "),
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"get_manpage","arguments":""}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"get_manpage","arguments":"{\"name\":"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"name\":\"git\","}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"section\":\"OPTIONS\"}"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":"\"ls\"}"}}]}}]}`,
		"data: [DONE]")
	defer srv.Close()

	var out strings.Builder
	got, err := (&Client{URL: srv.URL, Tools: tools}).Stream(context.Background(), nil, &out)
	if err != nil {
		t.Fatal(err)
	}
	want := []ToolCall{
		{ID: "call_a", Type: "function", Function: FunctionCall{Name: "get_manpage", Arguments: `{"name":"git","section":"OPTIONS"}`}},
		{ID: "call_b", Type: "function", Function: FunctionCall{Name: "get_manpage", Arguments: `{"name":"ls"}`}},
	}
	if !reflect.DeepEqual(got.ToolCalls, want) {
		t.Fatalf("tool calls:\n got %+v\nwant %+v", got.ToolCalls, want)
	}
	if got.Content != "Let me check. " || out.String() != "Let me check. " {
		t.Fatalf("content %q, written %q (tool calls must not be printed)", got.Content, out.String())
	}
}

func TestStreamToolCallWithoutIDGetsOne(t *testing.T) {
	srv := sse(t, nil,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"get_manpage","arguments":"{}"}}]}}]}`)
	defer srv.Close()
	got, err := (&Client{URL: srv.URL}).Stream(context.Background(), nil, &strings.Builder{})
	if err != nil || len(got.ToolCalls) != 1 || got.ToolCalls[0].ID == "" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestMessageEncoding(t *testing.T) {
	cases := []struct {
		m    Message
		want string
	}{
		{Message{Role: "user", Content: "hi"}, `{"role":"user","content":"hi"}`},
		{Message{Role: "assistant", ToolCalls: []ToolCall{{ID: "c", Type: "function", Function: FunctionCall{Name: "f", Arguments: "{}"}}}},
			`{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"f","arguments":"{}"}}]}`},
		{Message{Role: "tool", ToolCallID: "c", Content: "page"}, `{"role":"tool","content":"page","tool_call_id":"c"}`},
	}
	for _, c := range cases {
		b, err := json.Marshal(c.m)
		if err != nil || string(b) != c.want {
			t.Errorf("got %s (%v), want %s", b, err, c.want)
		}
	}
}
