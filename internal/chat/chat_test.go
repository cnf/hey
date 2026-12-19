package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	if got != "Hello" || out.String() != "Hello" {
		t.Fatalf("reply %q, written %q", got, out.String())
	}
}

func TestStreamWithoutDoneStillReturnsReply(t *testing.T) {
	srv := sse(t, nil, delta("partial"))
	defer srv.Close()
	got, err := (&Client{URL: srv.URL}).Stream(context.Background(), nil, &strings.Builder{})
	if err != nil || got != "partial" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestStreamErrorEvent(t *testing.T) {
	srv := sse(t, nil, delta("a"), `data: {"error":{"message":"upstream died"}}`)
	defer srv.Close()
	got, err := (&Client{URL: srv.URL}).Stream(context.Background(), nil, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "upstream died") || got != "a" {
		t.Fatalf("got %q, %v", got, err)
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

func TestRequestHasNoTools(t *testing.T) {
	b, err := json.Marshal(request{Model: "auto", Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "tool") {
		t.Fatalf("request carries tool fields: %s", b)
	}
}
