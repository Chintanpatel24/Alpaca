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

func TestContextWindowBuildMessagesFitsWithinBudget(t *testing.T) {
	cw := NewContextWindow(600) // reserve 256 -> budget 344
	cw.AddTurn(strings.Repeat("a", 300), strings.Repeat("b", 300))
	cw.AddTurn(strings.Repeat("c", 300), strings.Repeat("d", 300))
	cw.AddTurn("short question", "short answer")

	msgs, evicted := cw.BuildMessages("You are helpful.", "latest question")
	if len(evicted) == 0 {
		t.Fatalf("expected older turns to be evicted from small context window")
	}
	if len(msgs) < 2 {
		t.Fatalf("expected system + latest user message, got %d messages", len(msgs))
	}
	if msgs[0].Role != "system" || msgs[0].Content != "You are helpful." {
		t.Fatalf("expected system prompt preserved at index 0, got %+v", msgs[0])
	}
	last := msgs[len(msgs)-1]
	if last.Role != "user" || last.Content != "latest question" {
		t.Fatalf("expected latest user message last, got %+v", last)
	}
}

func TestContextWindowTrimAndSummarizePreservesSessionMemory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "- User's name is Alice.\n- Working on Go CLI project."}},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	cw := NewContextWindow(600)
	cw.AddTurn("My name is Alice and I am building a Go CLI. "+strings.Repeat("x", 500), "Nice to meet you, Alice! "+strings.Repeat("y", 500))
	cw.AddTurn("What language are we using?", "We are using Go.")

	msgs := cw.TrimAndSummarize(context.Background(), client, "Be concise.", "What is my name?")
	if cw.Summary == "" {
		t.Fatalf("expected rolling summary to be populated after eviction")
	}
	if msgs[0].Role != "system" || !strings.Contains(msgs[0].Content, "Alice") {
		t.Fatalf("expected system message to carry rolling summary, got %+v", msgs[0])
	}
	if !strings.Contains(msgs[0].Content, "Be concise.") {
		t.Fatalf("expected original system prompt preserved alongside summary, got %q", msgs[0].Content)
	}
	st := cw.Stats("Be concise.")
	if !st.HasSummary || st.MaxTokens != 600 {
		t.Fatalf("unexpected stats: %+v", st)
	}

	cw.Clear()
	if cw.Summary != "" || len(cw.History) != 0 {
		t.Fatalf("expected Clear() to reset both history and summary")
	}
}

func TestContextWindowFallbackSummaryWhenModelFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	cw := NewContextWindow(600)
	cw.AddTurn("Remember my secret code 4242. "+strings.Repeat("x", 600), "Got it. "+strings.Repeat("y", 600))

	msgs := cw.TrimAndSummarize(context.Background(), client, "", "hello")
	if cw.Summary == "" || !strings.Contains(cw.Summary, "4242") {
		t.Fatalf("expected fallback summary to retain user prompt digest, got %q", cw.Summary)
	}
	if len(msgs) < 2 || msgs[len(msgs)-1].Content != "hello" {
		t.Fatalf("unexpected built messages: %+v", msgs)
	}
}

func TestStreamStopsRepetitionLoop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 20; i++ {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"repeat this phrase! \"}}]}\n\n")
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	chunks := 0
	reply, err := client.Stream(context.Background(), []Message{{Role: "user", Content: "hi"}}, 0.7, func(string) {
		chunks++
	})
	if err != nil {
		t.Fatalf("Stream returned unexpected error: %v", err)
	}
	if chunks >= 20 {
		t.Fatalf("expected repetition loop detector to stop early, got %d chunks (%q)", chunks, reply)
	}
}
