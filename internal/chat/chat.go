// Package chat is a minimal streaming client for an OpenAI-compatible
// /v1/chat/completions endpoint. The model can call only the tools the
// caller lists in Client.Tools; with none, it can only reply with text.
package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// Message is one chat turn.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`   // assistant asking for tools
	ToolCallID string     `json:"tool_call_id,omitempty"` // role "tool": which call this answers
	Images     []Image    `json:"-"`                      // user turn: attached images (see MarshalJSON)
}

// Image is an image attached to a user message.
type Image struct {
	MediaType string // e.g. "image/png"
	Data      []byte
}

// contentPart is the OpenAI vision content array element shape.
type contentPart struct {
	Type     string    `json:"type"` // "text" or "image_url"
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"` // data:<media type>;base64,<data>
}

// MarshalJSON sends a plain string when the message has no images (what every
// text-only server expects) and the content-parts array when it does.
func (m Message) MarshalJSON() ([]byte, error) {
	if len(m.Images) == 0 {
		type plain Message // without the method, so no recursion
		return json.Marshal(plain(m))
	}
	parts := make([]contentPart, 0, len(m.Images)+1)
	if m.Content != "" {
		parts = append(parts, contentPart{Type: "text", Text: m.Content})
	}
	for _, img := range m.Images {
		parts = append(parts, contentPart{Type: "image_url", ImageURL: &imageURL{
			URL: "data:" + img.MediaType + ";base64," + base64.StdEncoding.EncodeToString(img.Data),
		}})
	}
	type withParts struct {
		Role       string        `json:"role"`
		Content    []contentPart `json:"content"`
		ToolCalls  []ToolCall    `json:"tool_calls,omitempty"`
		ToolCallID string        `json:"tool_call_id,omitempty"`
	}
	return json.Marshal(withParts{Role: m.Role, Content: parts, ToolCalls: m.ToolCalls, ToolCallID: m.ToolCallID})
}

// ToolCall is a tool invocation requested by the model.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"` // always "function"
	Function FunctionCall `json:"function"`
}

// FunctionCall names the function and carries its JSON arguments.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool describes a function the model may call.
type Tool struct {
	Type     string   `json:"type"` // "function"
	Function Function `json:"function"`
}

// Function is a tool's name, description and JSON Schema parameters.
type Function struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// Reply is what the model sent back in one streamed response.
type Reply struct {
	Content   string
	ToolCalls []ToolCall
	Model     string // the model that actually answered, as the server reports it
}

// Client talks to one chat/completions endpoint.
type Client struct {
	URL       string
	Model     string
	APIKey    string // sent as "Authorization: Bearer <key>" when non-empty
	SessionID string // sent as X-Session-Id when non-empty
	Tools     []Tool // offered to the model; none means text only
	HTTP      *http.Client
}

type request struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Tools    []Tool    `json:"tools,omitempty"`
	Stream   bool      `json:"stream"`
}

type toolCallDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chunk struct {
	Model   string `json:"model"` // the model serving the request, e.g. after a router picked one
	Choices []struct {
		Delta struct {
			Content   string          `json:"content"`
			ToolCalls []toolCallDelta `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Stream sends msgs and writes the reply's text to w as it arrives. Tool calls
// are collected, not written. It returns everything received, including any
// part that arrived before an error.
func (c *Client) Stream(ctx context.Context, msgs []Message, w io.Writer) (Reply, error) {
	body, err := json.Marshal(request{Model: c.Model, Messages: msgs, Tools: c.Tools, Stream: true})
	if err != nil {
		return Reply{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return Reply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if c.SessionID != "" {
		req.Header.Set("X-Session-Id", c.SessionID)
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return Reply{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Reply{}, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}

	var (
		text  strings.Builder
		calls = map[int]*ToolCall{}
		model string
	)
	reply := func() Reply { return Reply{Content: text.String(), ToolCalls: collect(calls), Model: model} }

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue // comments, event:, id:, blank separators
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			return reply(), nil
		}
		var ch chunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			return reply(), fmt.Errorf("bad stream chunk: %w", err)
		}
		if ch.Error != nil {
			return reply(), errors.New(ch.Error.Message)
		}
		if model == "" && ch.Model != "" {
			model = ch.Model // routers may only report it on the first chunk
		}
		for _, choice := range ch.Choices {
			for _, d := range choice.Delta.ToolCalls {
				tc := calls[d.Index]
				if tc == nil {
					tc = &ToolCall{Type: "function"}
					calls[d.Index] = tc
				}
				if d.ID != "" {
					tc.ID = d.ID
				}
				tc.Function.Name += d.Function.Name
				tc.Function.Arguments += d.Function.Arguments
			}
			if choice.Delta.Content == "" {
				continue
			}
			text.WriteString(choice.Delta.Content)
			if _, err := io.WriteString(w, choice.Delta.Content); err != nil {
				return reply(), err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return reply(), err
	}
	// Stream ended without [DONE]; treat what we got as the reply.
	return reply(), nil
}

// collect orders tool calls by stream index and fills in missing IDs, which a
// tool result must reference.
func collect(calls map[int]*ToolCall) []ToolCall {
	if len(calls) == 0 {
		return nil
	}
	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	out := make([]ToolCall, 0, len(idx))
	for _, i := range idx {
		tc := *calls[i]
		if tc.ID == "" {
			tc.ID = "call_" + strconv.Itoa(i)
		}
		out = append(out, tc)
	}
	return out
}
