package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveBinaryInExeDir(t *testing.T) {
	if _, _, hasEmbedded := embeddedEngineFS(); hasEmbedded {
		got, err := ResolveBinary(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveBinary (embedded) failed: %v", err)
		}
		if _, err := os.Stat(got); err != nil {
			t.Fatalf("extracted binary missing at %q: %v", got, err)
		}
		return
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, ServerBinaryName())
	if err := os.WriteFile(bin, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveBinary(dir)
	if err != nil {
		t.Fatalf("ResolveBinary failed: %v", err)
	}
	if got != bin {
		t.Fatalf("expected %q, got %q", bin, got)
	}
}
