package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mk(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "01-Go基础", "01-入门", "01-入门.md"), "# 入门\n")
	mk(t, filepath.Join(root, "01-Go基础", "01-入门", "main.go"), "package main\n")
	mk(t, filepath.Join(root, "01-Go基础", "02-变量", "02-变量.md"), "# 变量\n")
	mk(t, filepath.Join(root, "01-Go基础", "02-变量", "main.go"), "package main\n")
	mk(t, filepath.Join(root, "02-进阶", "05-接口", "05-接口.md"), "# 接口\n")
	mk(t, filepath.Join(root, "02-进阶", "05-接口", "x_test.go"), "package p\n")
	// Noise that must be ignored: non-numbered dirs, folders without a lecture.
	mk(t, filepath.Join(root, "webapp", "main.go"), "package main\n")
	mk(t, filepath.Join(root, "01-Go基础", "scratch", "scratch.md"), "# no number\n")
	mk(t, filepath.Join(root, "02-进阶", "notes", "readme.txt"), "x")

	c, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Parts) != 2 || len(c.Chapters) != 3 {
		t.Fatalf("got %d parts, %d chapters", len(c.Parts), len(c.Chapters))
	}
	first := c.Chapters[0]
	if first.ID != "01" || first.Title != "入门" || first.PartTitle != "Go基础" || first.Number != 1 {
		t.Fatalf("unexpected first chapter: %+v", first)
	}
	if c.Parts[0].Title != "Go基础" || c.Parts[1].Title != "进阶" {
		t.Fatalf("part titles: %q, %q", c.Parts[0].Title, c.Parts[1].Title)
	}
	found, ok := c.Find("05")
	if !ok || found.Title != "接口" {
		t.Fatalf("Find(05) = %+v, %v", found, ok)
	}
	if !found.HasTests {
		t.Error("chapter with _test.go should report HasTests")
	}
	if c.Parts[0].Chapters[0].HasTests {
		t.Error("chapter without tests should not report HasTests")
	}
	md, err := c.ReadLecture("02")
	if err != nil || !strings.Contains(md, "# 变量") {
		t.Fatalf("ReadLecture(02) = %q, %v", md, err)
	}
	if _, ok := c.Find("99"); ok {
		t.Error("Find(99) should not exist")
	}
	if _, err := c.ReadLecture("99"); err == nil {
		t.Error("ReadLecture(99) should fail")
	}
}

func TestDiscoverEmptyRoot(t *testing.T) {
	if _, err := Discover(t.TempDir()); err == nil {
		t.Error("empty directory should produce an error with guidance")
	}
}
