package model

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Candidate represents a discovered GGUF model file on disk.
type Candidate struct {
	Name string
	Path string
	Size int64
}

// HumanSize returns a human-readable file size (e.g., "2.40 GB").
func (c Candidate) HumanSize() string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case c.Size >= gb:
		return fmt.Sprintf("%.2f GB", float64(c.Size)/float64(gb))
	case c.Size >= mb:
		return fmt.Sprintf("%.1f MB", float64(c.Size)/float64(mb))
	case c.Size >= kb:
		return fmt.Sprintf("%.1f KB", float64(c.Size)/float64(kb))
	default:
		return fmt.Sprintf("%d B", c.Size)
	}
}

// Discover searches the given directories (and their immediate "models" subdir)
// for .gguf files, returning a deduplicated, sorted list.
func Discover(dirs ...string) ([]Candidate, error) {
	seen := make(map[string]struct{})
	var out []Candidate

	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		searchDirs := []string{dir, filepath.Join(dir, "models")}
		for _, sd := range searchDirs {
			entries, err := os.ReadDir(sd)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if !strings.EqualFold(filepath.Ext(name), ".gguf") {
					continue
				}
				full := filepath.Join(sd, name)
				abs, err := filepath.Abs(full)
				if err != nil {
					abs = full
				}
				if _, ok := seen[abs]; ok {
					continue
				}
				seen[abs] = struct{}{}

				info, err := e.Info()
				if err != nil {
					continue
				}
				out = append(out, Candidate{
					Name: name,
					Path: abs,
					Size: info.Size(),
				})
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Match filters candidates whose filenames contain every whitespace-separated
// token in query (case-insensitive).
func Match(candidates []Candidate, query string) []Candidate {
	tokens := strings.Fields(strings.ToLower(query))
	if len(tokens) == 0 {
		return candidates
	}
	var matched []Candidate
	for _, c := range candidates {
		lower := strings.ToLower(c.Name)
		ok := true
		for _, tok := range tokens {
			if !strings.Contains(lower, tok) {
				ok = false
				break
			}
		}
		if ok {
			matched = append(matched, c)
		}
	}
	return matched
}
