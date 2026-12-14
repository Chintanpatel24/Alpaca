package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config controls how the local inference engine is started.
type Config struct {
	ModelPath string
	Host      string
	Port      int
	Context   int
	Threads   int
	GPULayers int // -1 means auto/default
	ExeDir    string
}

// Instance represents a running local llama-server process.
type Instance struct {
	Host   string
	Port   int
	cmd    *exec.Cmd
	stderr *tailBuffer
	done   chan error
}

// BaseURL returns the local HTTP base URL for the running engine.
func (i *Instance) BaseURL() string {
	host := i.Host
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s:%d", host, i.Port)
}

// Stop terminates the background engine process cleanly.
func (i *Instance) Stop() {
	if i == nil || i.cmd == nil || i.cmd.Process == nil {
		return
	}
	_ = i.cmd.Process.Kill()
	select {
	case <-i.done:
	case <-time.After(2 * time.Second):
	}
}

// ServerBinaryName returns the expected engine filename for the current OS.
func ServerBinaryName() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

// ResolveBinary finds or extracts the llama-server executable.
func ResolveBinary(exeDir string) (string, error) {
	if fsys, root, ok := embeddedEngineFS(); ok {
		return ensureExtractedFS(fsys, root)
	}

	name := ServerBinaryName()
	var candidates []string
	if exeDir != "" {
		candidates = append(candidates,
			filepath.Join(exeDir, name),
			filepath.Join(exeDir, "engine", name),
		)
	}
	if cwd, err := os.Getwd(); err == nil && cwd != exeDir {
		candidates = append(candidates,
			filepath.Join(cwd, name),
			filepath.Join(cwd, "engine", name),
		)
	}

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}

	if pathBin, err := exec.LookPath(name); err == nil {
		return pathBin, nil
	}

	return "", fmt.Errorf(
		"could not find %s\n\nPlace %s in the same folder as alpaca, or build alpaca with embedded engine (see README.md)",
		name, name,
	)
}

func ensureExtractedFS(fsys embed.FS, root string) (string, error) {
	entries, err := fs.ReadDir(fsys, root)
	if err != nil {
		return "", fmt.Errorf("read embedded engine: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	h := sha256.New()
	type fileData struct {
		name string
		data []byte
	}
	var files []fileData
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := fs.ReadFile(fsys, root+"/"+e.Name())
		if err != nil {
			return "", fmt.Errorf("read embedded %s: %w", e.Name(), err)
		}
		h.Write([]byte(e.Name()))
		h.Write(b)
		files = append(files, fileData{name: e.Name(), data: b})
	}
	if len(files) == 0 {
		return "", errors.New("embedded engine directory is empty")
	}

	tag := hex.EncodeToString(h.Sum(nil)[:8])
	dir := filepath.Join(os.TempDir(), "alpaca-engine-"+tag)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create engine cache dir: %w", err)
	}

	for _, f := range files {
		target := filepath.Join(dir, f.name)
		if info, err := os.Stat(target); err == nil && info.Size() == int64(len(f.data)) {
			continue
		}
		tmp := target + ".tmp"
		if err := os.WriteFile(tmp, f.data, 0o755); err != nil {
			return "", fmt.Errorf("extract %s: %w", f.name, err)
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("finalize %s: %w", f.name, err)
		}
	}

	bin := filepath.Join(dir, ServerBinaryName())
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("embedded %s missing after extract: %w", ServerBinaryName(), err)
	}
	return bin, nil
}

// Start launches llama-server on localhost and waits until /health responds 200.
func Start(ctx context.Context, cfg Config) (*Instance, error) {
	binPath, err := ResolveBinary(cfg.ExeDir)
	if err != nil {
		return nil, err
	}

	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}

	port := cfg.Port
	if port <= 0 {
		port, err = freePort()
		if err != nil {
			return nil, fmt.Errorf("allocate local port: %w", err)
		}
	}

	threads := cfg.Threads
	if threads <= 0 {
		threads = max(1, runtime.NumCPU()/2)
		if threads < 2 && runtime.NumCPU() >= 2 {
			threads = 2
		}
	}
	ctxSize := cfg.Context
	if ctxSize <= 0 {
		ctxSize = 4096
	}

	args := buildServerArgs(cfg, host, port, ctxSize, threads)

	cmd := exec.Command(binPath, args...)
	binDir := filepath.Dir(binPath)
	cmd.Dir = binDir
	if runtime.GOOS == "linux" {
		ldPath := binDir
		if prev := os.Getenv("LD_LIBRARY_PATH"); prev != "" {
			ldPath = binDir + ":" + prev
		}
		cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+ldPath)
	}
	stderrBuf := newTailBuffer(8192)
	cmd.Stderr = stderrBuf
	cmd.Stdout = stderrBuf

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", ServerBinaryName(), err)
	}

	inst := &Instance{
		Host:   host,
		Port:   port,
		cmd:    cmd,
		stderr: stderrBuf,
		done:   make(chan error, 1),
	}
	go func() {
		inst.done <- cmd.Wait()
	}()

	if err := waitReady(ctx, inst); err != nil {
		inst.Stop()
		return nil, err
	}
	return inst, nil
}

func buildServerArgs(cfg Config, host string, port, ctxSize, threads int) []string {
	args := []string{
		"-m", cfg.ModelPath,
		"--host", host,
		"--port", strconv.Itoa(port),
		"-c", strconv.Itoa(ctxSize),
		"-t", strconv.Itoa(threads),
		"--no-webui",
	}
	if runtime.GOOS == "linux" {
		args = append(args, "--jinja")
	}
	if cfg.GPULayers >= 0 {
		args = append(args, "-ngl", strconv.Itoa(cfg.GPULayers))
	}
	return args
}

func waitReady(ctx context.Context, inst *Instance) error {
	client := &http.Client{Timeout: 2 * time.Second}
	healthURL := inst.BaseURL() + "/health"
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-inst.done:
			details := strings.TrimSpace(inst.stderr.String())
			if details != "" {
				return fmt.Errorf("engine exited unexpectedly (%v):\n%s", err, details)
			}
			return fmt.Errorf("engine exited unexpectedly: %w", err)
		case <-ticker.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
			if err != nil {
				continue
			}
			resp, err := client.Do(req)
			if err != nil {
				continue
			}
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			if resp.StatusCode == http.StatusServiceUnavailable {
				// Still loading model weights.
				continue
			}
			if resp.StatusCode >= 400 {
				return errors.New("engine health check failed with status " + resp.Status)
			}
		}
	}
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("unexpected listener address type")
	}
	return addr.Port, nil
}

type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf bytes.Buffer
}

func newTailBuffer(max int) *tailBuffer {
	return &tailBuffer{max: max}
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(p) >= t.max {
		t.buf.Reset()
		_, _ = t.buf.Write(p[len(p)-t.max:])
		return len(p), nil
	}
	if t.buf.Len()+len(p) > t.max {
		overflow := t.buf.Len() + len(p) - t.max
		b := t.buf.Bytes()
		t.buf.Reset()
		_, _ = t.buf.Write(b[overflow:])
	}
	return t.buf.Write(p)
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}
