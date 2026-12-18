// Package catalog discovers the tutorial chapters that live alongside the web app.
package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Chapter is one lecture plus the directory holding its runnable program.
type Chapter struct {
	ID        string `json:"id"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	PartID    string `json:"partId"`
	PartTitle string `json:"partTitle"`
	Lecture   string `json:"lecture"`
	CodeDir   string `json:"-"`
	HasTests  bool   `json:"hasTests"`
}

// Part groups consecutive chapters, e.g. "02-Go进阶".
type Part struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Chapters []Chapter `json:"chapters"`
}

// Course is the thing the sidebar renders.
type Course struct {
	Root     string    `json:"-"`
	Parts    []Part    `json:"parts"`
	Chapters []Chapter `json:"-"`
}

var numberedDir = regexp.MustCompile(`^(\d{2})-(.+)$`)

// Discover scans root for "<part>/<chapter>/<chapter>.md" folders.
func Discover(root string) (*Course, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("读取教程根目录失败: %w", err)
	}
	course := &Course{Root: root}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pm := numberedDir.FindStringSubmatch(e.Name())
		if pm == nil {
			continue
		}
		part := Part{ID: e.Name(), Title: pm[2]}
		partDir := filepath.Join(root, e.Name())
		children, err := os.ReadDir(partDir)
		if err != nil {
			continue
		}
		for _, ce := range children {
			if !ce.IsDir() {
				continue
			}
			cm := numberedDir.FindStringSubmatch(ce.Name())
			if cm == nil {
				continue
			}
			codeDir := filepath.Join(partDir, ce.Name())
			lecture := filepath.Join(codeDir, ce.Name()+".md")
			if _, err := os.Stat(lecture); err != nil {
				continue
			}
			number, _ := strconv.Atoi(cm[1])
			ch := Chapter{
				ID:        cm[1],
				Number:    number,
				Title:     cm[2],
				PartID:    e.Name(),
				PartTitle: pm[2],
				Lecture:   lecture,
				CodeDir:   codeDir,
				HasTests:  hasTests(codeDir),
			}
			part.Chapters = append(part.Chapters, ch)
		}
		if len(part.Chapters) > 0 {
			sort.Slice(part.Chapters, func(i, j int) bool { return part.Chapters[i].Number < part.Chapters[j].Number })
			course.Parts = append(course.Parts, part)
		}
	}
	for _, p := range course.Parts {
		course.Chapters = append(course.Chapters, p.Chapters...)
	}
	if len(course.Chapters) == 0 {
		return nil, fmt.Errorf("在 %s 下没有找到课程章节（期望形如 01-Go基础/01-xxx/01-xxx.md）", root)
	}
	return course, nil
}

func hasTests(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "assets" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), "_test.go") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// Find returns the chapter with the given two-digit id.
func (c *Course) Find(id string) (Chapter, bool) {
	for _, ch := range c.Chapters {
		if ch.ID == id {
			return ch, true
		}
	}
	return Chapter{}, false
}

// Lecture returns the raw Markdown of a chapter, read fresh from disk.
func (c *Course) ReadLecture(id string) (string, error) {
	ch, ok := c.Find(id)
	if !ok {
		return "", fmt.Errorf("未知章节 %q", id)
	}
	b, err := os.ReadFile(ch.Lecture)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
