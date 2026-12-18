package runall

import (
	"os"
	"path/filepath"
	"strings"
)

// VetAll 对全仓库每个含 .go 文件的目录运行 go vet。
func VetAll(root string) []Result {
	dirs := map[string]bool{}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name != "." && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "webapp" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".go") {
			rel, _ := filepath.Rel(root, filepath.Dir(p))
			dirs[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	var chapters []Chapter
	for d := range dirs {
		chapters = append(chapters, Chapter{Rel: d, Name: d})
	}
	// 稳定排序
	for i := 0; i < len(chapters); i++ {
		for j := i + 1; j < len(chapters); j++ {
			if chapters[j].Rel < chapters[i].Rel {
				chapters[i], chapters[j] = chapters[j], chapters[i]
			}
		}
	}
	return RunChapter(root, "vet", chapters, nil, 0)
}
