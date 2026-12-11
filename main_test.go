package main

import (
	"bufio"
	"strings"
	"testing"
)

func TestReadPromptInput(t *testing.T) {
	t.Run("normal line", func(t *testing.T) {
		r := bufio.NewReader(strings.NewReader("hello world\n"))
		got, err := readPromptInput(r)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "hello world" {
			t.Fatalf("expected %q, got %q", "hello world", got)
		}
	})

	t.Run("bracketed paste waits for enter", func(t *testing.T) {
		raw := "\x1b[200~line one\nline two\n\x1b[201~ and more\n"
		r := bufio.NewReader(strings.NewReader(raw))
		got, err := readPromptInput(r)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "line one\nline two\n and more"
		if got != want {
			t.Fatalf("expected %q, got %q", want, got)
		}
	})
}
