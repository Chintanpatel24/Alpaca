package main

import (
	"bufio"
	"strings"
	"testing"
	"time"
)

func TestReadPromptInput(t *testing.T) {
	t.Run("normal single line", func(t *testing.T) {
		ch := startLineReader(bufio.NewReader(strings.NewReader("hello world\n")))
		got, err := readPromptInput(ch, 15*time.Millisecond)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "hello world" {
			t.Fatalf("expected %q, got %q", "hello world", got)
		}
	})

	t.Run("coalesces multi-line paste", func(t *testing.T) {
		ch := startLineReader(bufio.NewReader(strings.NewReader("line one\nline two\nline three\n")))
		got, err := readPromptInput(ch, 15*time.Millisecond)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "line one\nline two\nline three"
		if got != want {
			t.Fatalf("expected %q, got %q", want, got)
		}
	})
}
