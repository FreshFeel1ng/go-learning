package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	snippetBudget    = 10 * time.Second
	maxSnippetSource = 64 << 10
	maxSnippetOutput = 128 << 10
)

// SnippetResult is the outcome of running a self-contained Go program taken
// from the lecture.
type SnippetResult struct {
	OK         bool   `json:"ok"`
	Output     string `json:"output"`
	ExitCode   int    `json:"exitCode"`
	DurationMs int64  `json:"durationMs"`
	TimedOut   bool   `json:"timedOut"`
	Truncated  bool   `json:"truncated"`
	Error      string `json:"error,omitempty"`
}

// RunSnippet compiles and runs code as a standalone program in its own
// throwaway module, so lecture experiments never touch the workspace copies.
// It is bounded by a 10 second budget and 128 KiB of captured output.
func (m *Manager) RunSnippet(ctx context.Context, code string) SnippetResult {
	started := time.Now()
	if strings.TrimSpace(code) == "" {
		return SnippetResult{OK: false, ExitCode: -1, Error: "代码为空"}
	}
	if len(code) > maxSnippetSource {
		return SnippetResult{OK: false, ExitCode: -1, Error: "代码过长（上限 64 KB）"}
	}
	root := filepath.Join(m.dataDir, "snippets")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return SnippetResult{OK: false, ExitCode: -1, Error: "无法创建临时运行目录: " + err.Error()}
	}
	dir, err := os.MkdirTemp(root, "snippet-*")
	if err != nil {
		return SnippetResult{OK: false, ExitCode: -1, Error: "无法创建临时运行目录: " + err.Error()}
	}
	defer os.RemoveAll(dir)

	goMod := "module snippet\n\ngo 1.25.0\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(code), 0o644); err != nil {
		return SnippetResult{OK: false, ExitCode: -1, Error: "写入临时代码失败: " + err.Error()}
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		return SnippetResult{OK: false, ExitCode: -1, Error: "写入临时模块失败: " + err.Error()}
	}

	cmd := exec.Command(m.goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = m.env()
	hideWindow(cmd)
	out := &cappedBuffer{limit: maxSnippetOutput}
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		return SnippetResult{OK: false, ExitCode: -1, Error: "启动失败: " + err.Error(), DurationMs: time.Since(started).Milliseconds()}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(snippetBudget)
	defer timer.Stop()
	timedOut := false
	var waitErr error
	select {
	case waitErr = <-done:
	case <-timer.C:
		timedOut = true
		KillTree(cmd.Process.Pid)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	case <-ctx.Done():
		// The browser navigated away or closed the request; stop the program.
		KillTree(cmd.Process.Pid)
		<-done
		return SnippetResult{OK: false, ExitCode: -1, Error: "已取消", DurationMs: time.Since(started).Milliseconds()}
	}
	res := SnippetResult{Output: out.String(), OK: !timedOut && waitErr == nil, TimedOut: timedOut, Truncated: out.truncated, DurationMs: time.Since(started).Milliseconds()}
	if timedOut {
		res.ExitCode = -1
		res.Error = "运行超时（超过 10 秒已自动终止）"
	} else if waitErr != nil {
		res.ExitCode = -1
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			res.ExitCode = ee.ExitCode()
		}
		res.Error = "程序以非零状态退出"
	}
	if out.truncated {
		res.Output += "\n… 输出过多，后续内容已省略。\n"
	}
	return res
}

// cappedBuffer keeps at most limit bytes and silently drops the rest.
type cappedBuffer struct {
	buf       strings.Builder
	limit     int
	truncated bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if len(p) > 0 && c.buf.Len() >= c.limit {
		c.truncated = true
		return len(p), nil
	}
	remaining := c.limit - c.buf.Len()
	if len(p) > remaining {
		c.buf.Write(p[:remaining])
		c.truncated = true
		return len(p), nil
	}
	c.buf.Write(p)
	return len(p), nil
}

func (c *cappedBuffer) String() string { return c.buf.String() }

var _ json.Marshaler = (*SnippetResult)(nil)

// MarshalJSON is the default encoding; declared so the type satisfies
// json.Marshaler explicitly in case fields are added later.
func (s SnippetResult) MarshalJSON() ([]byte, error) {
	type plain SnippetResult
	return json.Marshal(plain(s))
}

var _ = fmt.Sprintf
