package chat

import (
	"context"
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
