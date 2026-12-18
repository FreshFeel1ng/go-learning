package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateName(t *testing.T) {
	good := map[string]string{
		"main.go":                   "main.go",
		"mathx/mathx.go":            "mathx/mathx.go",
		"./main_test.go":            "main_test.go",
		"internal/runner/runner.go": "internal/runner/runner.go",
	}
	for in, want := range good {
		got, err := ValidateName(in)
		if err != nil || got != want {
			t.Errorf("ValidateName(%q) = %q, %v; want %q, nil", in, got, err, want)
		}
	}
	bad := []string{"", "../main.go", "a/../../b.go", "/etc/passwd", `..\main.go`, "main.go/../../x.go", ".hidden/x.go", "main.go.exe", "notes.txt", "C:/Windows/main.go"}
	for _, in := range bad {
		if got, err := ValidateName(in); err == nil {
			t.Errorf("ValidateName(%q) = %q, nil; want error", in, got)
		}
	}
}

// seedChapter builds a small chapter with a main file, a nested package, a
// test and a lecture that must not be copied into the workspace.
func seedChapter(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "src")
	writeFile(t, filepath.Join(src, "main.go"), "package main\n\nfunc main() { helper() }\n")
	writeFile(t, filepath.Join(src, "helper.go"), "package main\n\nfunc helper() { println(\"hi\") }\n")
	writeFile(t, filepath.Join(src, "main_test.go"), "package main\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n")
	writeFile(t, filepath.Join(src, "sub", "sub.go"), "package sub\n\nconst N = 1\n")
	writeFile(t, filepath.Join(src, "assets", "motd.txt"), "hello\n")
	writeFile(t, filepath.Join(src, "go.mod"), "module example/ch90\n\ngo 1.25.0\n")
	writeFile(t, filepath.Join(src, "chapter.md"), "# not copied\n")
	return src
}

func newManager(t *testing.T, src string) (*Manager, string) {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	m, err := New(data, map[string]string{"90": src})
	if err != nil {
		t.Fatal(err)
	}
	return m, data
}

func TestSeedingAndListing(t *testing.T) {
	src := seedChapter(t)
	m, _ := newManager(t, src)
	files, err := m.List("90")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
	}
	joined := strings.Join(names, ",")
	for _, want := range []string{"main.go", "helper.go", "main_test.go", "sub/sub.go"} {
		if !strings.Contains(joined, want) {
			t.Errorf("List missing %q: %v", want, names)
		}
	}
	if strings.Contains(joined, "chapter.md") {
		t.Errorf("lecture Markdown must not be copied into the workspace: %v", names)
	}
	if names[0] != "main.go" {
		t.Errorf("main.go should sort first, got %v", names)
	}
	dir, _ := m.Dir("90")
	if _, err := os.Stat(filepath.Join(dir, "assets", "motd.txt")); err != nil {
		t.Errorf("assets should be copied for go:embed chapters: %v", err)
	}
}

func TestEditIsIsolatedAndResetRestores(t *testing.T) {
	src := seedChapter(t)
	original, _ := os.ReadFile(filepath.Join(src, "main.go"))
	m, _ := newManager(t, src)

	if err := m.Write("90", "main.go", "package main\n\n// edited\nfunc main() { helper() }\n"); err != nil {
		t.Fatal(err)
	}
	got, err := m.Read("90", "main.go")
	if err != nil || !strings.Contains(got, "// edited") {
		t.Fatalf("Read after Write = %q, %v", got, err)
	}
	// The tutorial source must never be touched.
	after, _ := os.ReadFile(filepath.Join(src, "main.go"))
	if string(after) != string(original) {
		t.Fatalf("original tutorial file was modified: %q", after)
	}
	if err := m.Write("90", "../escape.go", "x"); err == nil {
		t.Error("Write accepted a path escaping the workspace")
	}
	if err := m.Reset("90"); err != nil {
		t.Fatal(err)
	}
	restored, _ := m.Read("90", "main.go")
	if restored != string(original) {
		t.Errorf("Reset did not restore original content: %q", restored)
	}
}

func TestEditsPersistAcrossManagerInstances(t *testing.T) {
	src := seedChapter(t)
	m, data := newManager(t, src)
	if err := m.Write("90", "main.go", "package main\n\n// draft survives restart\nfunc main() { helper() }\n"); err != nil {
		t.Fatal(err)
	}
	m2, err := New(data, map[string]string{"90": src})
	if err != nil {
		t.Fatal(err)
	}
	got, err := m2.Read("90", "main.go")
	if err != nil || !strings.Contains(got, "draft survives restart") {
		t.Errorf("edit lost after reopening workspace: %q, %v", got, err)
	}
}

func TestUnknownChapter(t *testing.T) {
	src := seedChapter(t)
	m, _ := newManager(t, src)
	if _, err := m.List("99"); err == nil {
		t.Error("expected error for unknown chapter")
	}
}
