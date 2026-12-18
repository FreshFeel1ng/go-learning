package progress

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProgressRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 0 {
		t.Fatalf("fresh store should be empty: %v", s.List())
	}
	if err := s.Set("09", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("01", true); err != nil {
		t.Fatal(err)
	}
	if got, want := s.List(), []string{"01", "09"}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("List = %v, want %v", got, want)
	}
	// Reopen: progress survives a restart of the app.
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s2.List()[0] != "01" || len(s2.List()) != 2 {
		t.Fatalf("reopened store = %v", s2.List())
	}
	if err := s2.Set("09", false); err != nil {
		t.Fatal(err)
	}
	if got := s2.List(); len(got) != 1 || got[0] != "01" {
		t.Fatalf("after unset = %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "progress.json")); err != nil {
		t.Fatalf("progress.json missing: %v", err)
	}
}

func TestCorruptProgressStartsEmpty(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "progress.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open should tolerate corrupt progress: %v", err)
	}
	if len(s.List()) != 0 {
		t.Fatalf("corrupt progress should start empty, got %v", s.List())
	}
}
