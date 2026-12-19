// Package chat is a minimal streaming client for an OpenAI-compatible
// /v1/chat/completions endpoint. It sends no tool definitions: the model can
// only reply with text.
package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Message is one chat turn.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Client talks to one chat/completions endpoint.
type Client struct {
	URL       string
	Model     string
	SessionID string // sent as X-Session-Id when non-empty
	HTTP      *http.Client
}

type request struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Stream sends msgs and writes the reply's text to w as it arrives. It returns
// the full reply text, including any part received before an error.
func (c *Client) Stream(ctx context.Context, msgs []Message, w io.Writer) (string, error) {
	body, err := json.Marshal(request{Model: c.Model, Messages: msgs, Stream: true})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if c.SessionID != "" {
		req.Header.Set("X-Session-Id", c.SessionID)
	}

	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}

	var reply strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue // comments, event:, id:, blank separators
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			return reply.String(), nil
		}
		var ch chunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			return reply.String(), fmt.Errorf("bad stream chunk: %w", err)
		}
		if ch.Error != nil {
			return reply.String(), errors.New(ch.Error.Message)
		}
		for _, choice := range ch.Choices {
			if choice.Delta.Content == "" {
				continue
			}
			reply.WriteString(choice.Delta.Content)
			if _, err := io.WriteString(w, choice.Delta.Content); err != nil {
				return reply.String(), err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return reply.String(), err
	}
	// Stream ended without [DONE]; treat what we got as the reply.
	return reply.String(), nil
}
