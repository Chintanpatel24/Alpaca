package model

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	modelsDir := filepath.Join(dir, "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	files := []string{
		filepath.Join(dir, "alpha.gguf"),
		filepath.Join(dir, "README.txt"),
		filepath.Join(modelsDir, "Beta.GGUF"),
	}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Pass dir twice to ensure deduplication works.
	got, err := Discover(dir, dir)
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 models, got %d: %+v", len(got), got)
	}
	if got[0].Name != "alpha.gguf" || got[1].Name != "Beta.GGUF" {
		t.Fatalf("unexpected order/names: %+v", got)
	}
}

func TestHumanSize(t *testing.T) {
	c := Candidate{Size: 2 * 1024 * 1024 * 1024}
	if got := c.HumanSize(); got != "2.00 GB" {
		t.Fatalf("expected 2.00 GB, got %q", got)
	}
}

func TestMatch(t *testing.T) {
	candidates := []Candidate{
		{Name: "Qwen3-8B-Q4_K_M.gguf"},
		{Name: "qwen2.5-3.8b-instruct.gguf"},
		{Name: "llama-3.2-1b.gguf"},
	}

	got := Match(candidates, "qwen 3.8")
	if len(got) != 1 || got[0].Name != "qwen2.5-3.8b-instruct.gguf" {
		t.Fatalf("expected qwen2.5-3.8b-instruct.gguf, got %+v", got)
	}

	gotAllQwen := Match(candidates, "qwen")
	if len(gotAllQwen) != 2 {
		t.Fatalf("expected 2 qwen models, got %d", len(gotAllQwen))
	}
}
