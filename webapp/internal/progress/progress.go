// Package progress keeps the learner's "chapter finished" marks on disk.
package progress

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Store persists a set of completed chapter ids in progress.json.
type Store struct {
	mu        sync.Mutex
	path      string
	Completed map[string]bool `json:"completed"`
}

// Open loads progress.json if it exists, otherwise starts empty.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "progress.json"), Completed: map[string]bool{}}
	b, err := os.ReadFile(s.path)
	if err == nil {
		_ = json.Unmarshal(b, s)
		if s.Completed == nil {
			s.Completed = map[string]bool{}
		}
	}
	return s, nil
}

// List returns completed chapter ids.
func (s *Store) List() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.Completed))
	for id, done := range s.Completed {
		if done {
			out = append(out, id)
		}
	}
	// Stable order makes the JSON easy to read; the client treats it as a set.
	sortStrings(out)
	return out
}

// Set marks a chapter finished or unfinished and saves the file atomically.
func (s *Store) Set(id string, done bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if done {
		s.Completed[id] = true
	} else {
		delete(s.Completed, id)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}
