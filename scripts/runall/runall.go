// Package runall 实现一键运行 / 一键测试所有章节示例的逻辑。
// 单独拆成包是为了让脚本测试（scripts/runall/runall_test.go）也能被 go test 覆盖。
package runall

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Mode 表示运行模式。
type Mode string

const (
	ModeRun  Mode = "run"  // 对 01~04 章的 main 包执行 go run
	ModeTest Mode = "test" // 对所有带 _test.go 的目录执行 go test
)

// Chapter 描述一个章节目录。
type Chapter struct {
	Rel  string // 相对项目根目录的路径，例如 01-Go基础/02-变量常量与基本类型
	Name string // 展示名称
}

// Result 是一条命令的执行结果。
type Result struct {
	Chapter Chapter
	OK      bool
	Elapsed time.Duration
	Output  string
	Err     error
}

// DefaultDirs 是项目约定的四类章节目录（不包含 05-项目实战，实战有自己的脚本）。
var DefaultDirs = []string{"01-Go基础", "02-Go进阶", "03-并发编程", "04-标准库与工程"}

// Discover 在 root 下按目录名排序，找出 baseDirs 中所有包含 main.go 的子目录。
func Discover(root string, baseDirs []string) ([]Chapter, error) {
	var out []Chapter
	for _, base := range baseDirs {
		dir := filepath.Join(root, base)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue // 目录不存在就跳过，方便只放了一部分章节目录
			}
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(dir, e.Name(), "main.go")
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				out = append(out, Chapter{Rel: filepath.ToSlash(filepath.Join(base, e.Name())), Name: e.Name()})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out, nil
}

// TestDirs 找出 root 下所有包含 *_test.go 的目录（递归，但跳过隐藏目录和 scripts 自身）。
func TestDirs(root string) ([]string, error) {
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name != "." && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "webapp" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), "_test.go") {
			seen[filepath.ToSlash(filepath.Dir(p))] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

// RunChapter 在 root 目录下对 chapters 执行指定模式。
// goArgs 用于追加额外参数（例如 go test 的 -race）。
func RunChapter(root string, mode Mode, chapters []Chapter, goArgs []string, perTimeout time.Duration) []Result {
	results := make([]Result, 0, len(chapters))
	for _, ch := range chapters {
		start := time.Now()
		var args []string
		switch mode {
		case ModeRun:
			args = append([]string{"run"}, goArgs...)
		case ModeTest:
			args = append([]string{"test"}, goArgs...)
		default:
			args = []string{string(mode)}
		}
		args = append(args, "./"+ch.Rel)
		res := Result{Chapter: ch}
		if perTimeout > 0 {
			res = runWithTimeout(root, args, ch, perTimeout)
		} else {
			cmd := exec.Command("go", args...)
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			res.Output = string(out)
			res.Err = err
			res.OK = err == nil
		}
		res.Elapsed = time.Since(start)
		results = append(results, res)
	}
	return results
}

// goBin 间接调用，方便测试时替换。
var goBin = "go"

func runWithTimeout(root string, args []string, ch Chapter, timeout time.Duration) Result {
	// 由外部调用方负责超时：这里简单地把命令包装交给系统 go 命令本身。
	cmd := exec.Command(goBin, args...)
	cmd.Dir = root
	done := make(chan struct{})
	res := Result{Chapter: ch}
	var out []byte
	var err error
	go func() {
		out, err = cmd.CombinedOutput()
		close(done)
	}()
	select {
	case <-done:
		res.Output = string(out)
		res.Err = err
		res.OK = err == nil
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		res.Err = fmt.Errorf("timeout after %s", timeout)
		res.Output = string(out)
		res.OK = false
	}
	return res
}

// Summary 汇总结果，打印每个条目的耗时或失败输出，返回失败数量。
func Summary(w *os.File, results []Result, verbose bool) int {
	failed := 0
	for i, r := range results {
		label := fmt.Sprintf("[%02d/%02d] %s", i+1, len(results), r.Chapter.Name)
		if r.OK {
			fmt.Fprintf(w, "✅ %s  (%s)\n", label, r.Elapsed.Round(time.Millisecond))
		} else {
			failed++
			fmt.Fprintf(w, "❌ %s\n", label)
			if verbose {
				lines := strings.Split(strings.TrimSpace(r.Output), "\n")
				if len(lines) > 12 {
					lines = append(lines[:12], "…（输出过长，已截断）")
				}
				for _, l := range lines {
					fmt.Fprintf(w, "    %s\n", l)
				}
			}
		}
	}
	return failed
}
