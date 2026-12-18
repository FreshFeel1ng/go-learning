// Package workspace manages private, editable copies of each chapter's code.
// The original tutorial files are never modified: edits land in
// <data-dir>/workspaces/<chapter-id>, seeded from the chapter on first use.
package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// File is one editable source file. Name uses forward slashes and is relative
// to the workspace root, e.g. "main.go" or "internal/runner/runner.go".
type File struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// Manager owns the workspaces directory.
type Manager struct {
	mu      sync.Mutex
	dataDir string
	roots   map[string]string // chapter id -> source code dir
}

// New creates a manager whose copies live under dataDir/workspaces.
func New(dataDir string, sources map[string]string) (*Manager, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "workspaces"), 0o755); err != nil {
		return nil, err
	}
	return &Manager{dataDir: dataDir, roots: sources}, nil
}

// Dir returns the working copy directory for a chapter, seeding it if needed.
// Callers must not hold m.mu.
func (m *Manager) Dir(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensureLocked(id)
}

func (m *Manager) ensureLocked(id string) (string, error) {
	src, ok := m.roots[id]
	if !ok {
		return "", fmt.Errorf("未知章节 %q", id)
	}
	dst := filepath.Join(m.dataDir, "workspaces", id)
	if st, err := os.Stat(dst); err == nil && st.IsDir() {
		return dst, nil
	}
	// Seed into a temporary directory then rename, so an interrupted first
	// copy can never leave a half-populated workspace behind.
	tmp := dst + ".seeding"
	_ = os.RemoveAll(tmp)
	if err := copyTree(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("初始化工作区失败: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("初始化工作区失败: %w", err)
	}
	return dst, nil
}

// copyTree copies the runnable files of a chapter. Lecture Markdown is left
// out because it is served separately; tests, testdata-like assets and
// subpackages are all copied so go test ./... keeps working.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		name := d.Name()
		if d.IsDir() {
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".md" || ext == ".exe" || ext == ".tmp" || ext == ".syso" {
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
}

// List returns the editable Go source files of a chapter's workspace.
func (m *Manager) List(id string) ([]File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	dir, err := m.ensureLocked(id)
	if err != nil {
		return nil, err
	}
	return listFilesLocked(dir)
}

func listFilesLocked(dir string) ([]File, error) {
	var names []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, ".golearn.go") {
			names = append(names, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(names, func(i, j int) bool { return fileOrder(names[i]) < fileOrder(names[j]) })
	files := make([]File, 0, len(names))
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		files = append(files, File{Name: name, Content: string(b)})
	}
	return files, nil
}

// fileOrder puts main.go first, then top-level files, then nested packages.
func fileOrder(name string) string {
	depth := strings.Count(name, "/")
	rank := "1"
	if name == "main.go" {
		rank = "0"
	}
	return fmt.Sprintf("%d%s%04d%s", depth, rank, len(name), name)
}

// CleanName normalizes a workspace-relative source name without checking the
// extension. It returns "" for names that could escape the workspace.
func CleanName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if name == "" || strings.Contains(name, ":") || strings.HasPrefix(name, "/") || strings.ContainsRune(name, 0) {
		return ""
	}
	clean := filepath.ToSlash(filepath.Clean(name))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".." || strings.HasPrefix(part, ".") {
			return ""
		}
	}
	return clean
}

// ValidateName rejects anything that could escape the workspace.
func ValidateName(name string) (string, error) {
	if name == "" || len(name) > 240 {
		return "", errors.New("文件名不合法")
	}
	if strings.Contains(name, "\\") || strings.ContainsRune(name, 0) {
		return "", errors.New("文件名不合法")
	}
	if strings.HasPrefix(name, "/") || filepath.IsAbs(name) || strings.Contains(name, ":") {
		return "", errors.New("文件名不合法")
	}
	clean := CleanName(name)
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || !strings.HasSuffix(clean, ".go") {
		return "", errors.New("只允许编辑工作区内的 .go 文件")
	}
	return clean, nil
}

// Read returns one source file.
func (m *Manager) Read(id, name string) (string, error) {
	clean, err := ValidateName(name)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	dir, err := m.ensureLocked(id)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(clean)))
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败: %w", clean, err)
	}
	return string(b), nil
}

// Write saves one source file atomically. The chapter must already exist.
func (m *Manager) Write(id, name, content string) error {
	clean, err := ValidateName(name)
	if err != nil {
		return err
	}
	if len(content) > 4<<20 {
		return errors.New("文件过大（上限 4 MB）")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	dir, err := m.ensureLocked(id)
	if err != nil {
		return err
	}
	target := filepath.Join(dir, filepath.FromSlash(clean))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", target, os.Getpid())
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Reset throws away local edits and restores the original chapter files.
func (m *Manager) Reset(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.roots[id]; !ok {
		return fmt.Errorf("未知章节 %q", id)
	}
	dst := filepath.Join(m.dataDir, "workspaces", id)
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	_, err := m.ensureLocked(id)
	return err
}
