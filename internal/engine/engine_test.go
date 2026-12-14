package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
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

func TestBuildServerArgs(t *testing.T) {
	cfg := Config{
		ModelPath: "models/qwen.gguf",
		GPULayers: 16,
	}
	args := buildServerArgs(cfg, "127.0.0.1", 7070, 8192, 4)

	want := []string{
		"-m", "models/qwen.gguf",
		"--host", "127.0.0.1",
		"--port", "7070",
		"-c", "8192",
		"-t", "4",
		"--no-webui",
	}
	if runtime.GOOS == "linux" {
		want = append(want, "--jinja")
	}
	want = append(want, "-ngl", "16")

	if !slices.Equal(args, want) {
		t.Fatalf("buildServerArgs() = %v, want %v", args, want)
	}
}

func TestInstanceBaseURL(t *testing.T) {
	tests := []struct {
		name string
		inst Instance
		want string
	}{
		{name: "default host", inst: Instance{Port: 7070}, want: "http://127.0.0.1:7070"},
		{name: "wildcard host", inst: Instance{Host: "0.0.0.0", Port: 7070}, want: "http://127.0.0.1:7070"},
		{name: "custom host", inst: Instance{Host: "127.0.0.2", Port: 8080}, want: "http://127.0.0.2:8080"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.inst.BaseURL(); got != tc.want {
				t.Fatalf("BaseURL() = %q, want %q", got, tc.want)
			}
		})
	}
}
