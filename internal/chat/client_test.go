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

func TestClientStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunks := []string{
			`data: {"choices":[{"delta":{"content":"Hello"}}]}`,
			`data: {"choices":[{"delta":{"content":" world!"}}]}`,
			`data: [DONE]`,
		}
		for _, c := range chunks {
			fmt.Fprintf(w, "%s\n\n", c)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	var streamed strings.Builder
	reply, err := client.Stream(context.Background(), []Message{{Role: "user", Content: "hi"}}, 0.7, func(tok string) {
		streamed.WriteString(tok)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if reply != "Hello world!" || streamed.String() != "Hello world!" {
		t.Fatalf("unexpected reply=%q streamed=%q", reply, streamed.String())
	}
}

func TestToolCallingJSONSerialization(t *testing.T) {
	req := completionRequest{
		Messages: []Message{
			{Role: "user", Content: "Read README.md"},
			{
				Role: "assistant",
				ToolCalls: []ToolCall{
					{
						ID:   "call_1",
						Type: "function",
						Function: ToolCallFunction{
							Name:      "read",
							Arguments: `{"path":"README.md"}`,
						},
					},
				},
			},
			{
				Role:       "tool",
				Content:    "file contents",
				ToolCallID: "call_1",
			},
		},
		Tools: []Tool{
			{
				Type: "function",
				Function: ToolFunction{
					Name:        "read",
					Description: "Read a file",
				},
			},
		},
		Stream:      false,
		Temperature: 0.1,
	}

	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded completionRequest
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if len(decoded.Tools) != 1 || decoded.Tools[0].Function.Name != "read" {
		t.Fatalf("unexpected decoded tools: %+v", decoded.Tools)
	}
	if len(decoded.Messages) != 3 || len(decoded.Messages[1].ToolCalls) != 1 {
		t.Fatalf("unexpected decoded messages: %+v", decoded.Messages)
	}
	if decoded.Messages[2].ToolCallID != "call_1" {
		t.Fatalf("expected ToolCallID call_1, got %q", decoded.Messages[2].ToolCallID)
	}
}
