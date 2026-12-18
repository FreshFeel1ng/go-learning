// Package runner executes Go commands for a chapter's private workspace and
// streams their output. Only fixed go subcommands are allowed; user input is
// limited to program arguments, so this is not a general shell.
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golearnapp/internal/workspace"
)

// Kind is one of the supported toolbar actions.
type Kind string

const (
	KindRun   Kind = "run"
	KindTest  Kind = "test"
	KindVet   Kind = "vet"
	KindDebug Kind = "debug"
)

// Run statuses.
const (
	StatusRunning = "running"
	StatusSuccess = "success"
	StatusFailed  = "failed"
	StatusStopped = "stopped"
	StatusTimeout = "timeout"
)

const (
	maxOutputBytes   = 1 << 20 // keep the newest output readable at 1 MiB
	defaultRunBudget = 30 * time.Second
)

// Run is a single execution of go run / go test / go vet. Its exported fields
// form the JSON snapshot sent to the browser; the mutex lives behind st so a
// snapshot is a plain value copy.
type Run struct {
	ID         string    `json:"id"`
	Chapter    string    `json:"chapter"`
	Kind       Kind      `json:"kind"`
	Args       []string  `json:"args"`
	Status     string    `json:"status"`
	ExitCode   int       `json:"exitCode"`
	StartedAt  time.Time `json:"startedAt"`
	EndedAt    time.Time `json:"endedAt,omitempty"`
	DurationMs int64     `json:"durationMs"`
	Size       int       `json:"size"` // byte length of Output, a cursor for streaming
	Truncated  bool      `json:"truncated"`

	st *runState
}

type runState struct {
	mu            sync.Mutex
	output        []byte
	finished      bool
	stopRequested bool
	timedOut      bool
	notify        chan struct{}
	pid           int
	timer         *time.Timer
}

// Snapshot returns a copy safe to encode while the run is still writing.
func (r *Run) Snapshot() Run {
	cp := *r
	cp.st = nil
	if r.st != nil {
		r.st.mu.Lock()
		cp.Size = len(r.st.output)
		r.st.mu.Unlock()
	}
	return cp
}

// Output returns everything captured so far.
func (r *Run) Output() string {
	if r.st == nil {
		return ""
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	return string(r.st.output)
}

// HideWindow and KillTree expose the process helpers to sibling packages
// (the debugger spawns dlv and the instrumented binary).
func HideWindow(cmd *exec.Cmd) { hideWindow(cmd) }

// KillTree terminates a process and its children.
func KillTree(pid int) { killTree(pid) }

func (r *Run) appendOutput(p []byte) {
	st := r.st
	if st == nil {
		return
	}
	st.mu.Lock()
	if len(st.output) < maxOutputBytes {
		room := maxOutputBytes - len(st.output)
		if len(p) > room {
			st.output = append(st.output, p[:room]...)
			r.Truncated = true
		} else {
			st.output = append(st.output, p...)
		}
	} else if len(p) > 0 {
		r.Truncated = true
	}
	st.mu.Unlock()
	select {
	case st.notify <- struct{}{}:
	default:
	}
}

// Write implements io.Writer so stdout and stderr can share one stream.
func (r *Run) Write(p []byte) (int, error) {
	r.appendOutput(p)
	return len(p), nil
}

// Stream sends output to emit starting at the byte offset cursor, and finishes
// by calling done once the run has ended and all output was delivered.
func (r *Run) Stream(ctx context.Context, offset int, emit func(event string, payload any) error, done func(Run) error) error {
	st := r.st
	if st == nil {
		return done(r.Snapshot())
	}
	for {
		st.mu.Lock()
		if offset > len(st.output) {
			offset = len(st.output)
		}
		pending := st.output[offset:]
		// Never cut a multi-byte rune in half between two events.
		n := completeRunes(pending)
		chunk := string(pending[:n])
		finished := st.finished
		st.mu.Unlock()

		if chunk != "" {
			if err := emit("output", map[string]string{"text": chunk}); err != nil {
				return err
			}
			offset += n
			continue
		}
		if finished {
			return done(r.Snapshot())
		}
		select {
		case <-st.notify:
		case <-ctx.Done():
			return nil
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// OutputFrom returns the run's output starting at byte offset, along with
// whether the process has finished. Only whole UTF-8 runes are returned, so
// multi-byte characters are never split across two streamed chunks.
func (r *Run) OutputFrom(offset int) ([]byte, bool) {
	if r.st == nil {
		return nil, true
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	if offset < 0 {
		offset = 0
	}
	if offset > len(r.st.output) {
		offset = len(r.st.output)
	}
	pending := r.st.output[offset:]
	n := completeRunes(pending)
	if n == 0 {
		return nil, r.st.finished
	}
	chunk := make([]byte, n)
	copy(chunk, pending[:n])
	return chunk, r.st.finished && n == len(pending)
}

// completeRunes returns the length of the longest prefix of b that does not
// end in the middle of a UTF-8 sequence.
func completeRunes(b []byte) int {
	if len(b) == 0 || utf8.Valid(b) {
		return len(b)
	}
	for i := 1; i <= 3 && i <= len(b); i++ {
		c := b[len(b)-i]
		if utf8.RuneStart(c) {
			if !utf8.FullRune(b[len(b)-i:]) {
				return len(b) - i
			}
			return len(b)
		}
	}
	return len(b)
}

// Manager starts runs and remembers the latest one per chapter.
type Manager struct {
	dataDir  string
	goBin    string
	gofmtBin string
	ws       *workspace.Manager
	budget   time.Duration

	mu     sync.Mutex
	runs   map[string]*Run // newest run per chapter
	nextID atomic.Int64
}

// NewManager locates the go and gofmt binaries under goRoot (falling back to
// PATH) and prepares the runner.
func NewManager(goRoot, dataDir string, ws *workspace.Manager) (*Manager, error) {
	goBin, gofmtBin, err := findGoTools(goRoot)
	if err != nil {
		return nil, err
	}
	return &Manager{
		dataDir:  dataDir,
		goBin:    goBin,
		gofmtBin: gofmtBin,
		ws:       ws,
		budget:   defaultRunBudget,
		runs:     map[string]*Run{},
	}, nil
}

func findGoTools(goRoot string) (string, string, error) {
	exe := "go"
	fmtName := "gofmt"
	if runtime.GOOS == "windows" {
		exe = "go.exe"
		fmtName = "gofmt.exe"
	}
	var candidates []string
	if goRoot != "" {
		candidates = append(candidates, filepath.Join(goRoot, "bin", exe))
	}
	if p, err := exec.LookPath(exe); err == nil {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			abs, _ := filepath.Abs(c)
			sibling := filepath.Join(filepath.Dir(abs), fmtName)
			if st, err := os.Stat(sibling); err == nil && !st.IsDir() {
				return abs, sibling, nil
			}
			if p, err := exec.LookPath("gofmt"); err == nil {
				return abs, p, nil
			}
			return abs, "gofmt", nil
		}
	}
	return "", "", fmt.Errorf("找不到 go 命令：请在启动时用 -goroot 指定 Go 安装目录（当前查找位置：%s）", strings.Join(candidates, "、"))
}

// GoBin returns the absolute go executable path.
func (m *Manager) GoBin() string { return m.goBin }

// GoVersion asks the toolchain for its version banner.
func (m *Manager) GoVersion(ctx context.Context) string {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, m.goBin, "version")
	cmd.Env = m.env()
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// env prepares the child process environment. The Go bin directory is put
// first on PATH so Delve finds the right toolchain.
func (m *Manager) env() []string {
	env := os.Environ()
	goBinDir := filepath.Dir(m.goBin)
	out := make([]string, 0, len(env)+3)
	pathSet := false
	for _, kv := range env {
		upper := strings.ToUpper(kv)
		if strings.HasPrefix(upper, "PATH=") {
			out = append(out, "PATH="+goBinDir+string(os.PathListSeparator)+kv[5:])
			pathSet = true
			continue
		}
		if strings.HasPrefix(upper, "GOFLAGS=") || strings.HasPrefix(upper, "GO111MODULE=") || strings.HasPrefix(upper, "GOWORK=") {
			continue
		}
		out = append(out, kv)
	}
	if !pathSet {
		out = append(out, "PATH="+goBinDir)
	}
	// Each chapter copy is its own module. Ignore any go.work found in a
	// parent directory (the tutorial's or this app's) so `go run .` always
	// builds the learner's edited copy.
	out = append(out, "GOWORK=off")
	return out
}

// Env exposes the prepared environment for the debugger.
func (m *Manager) Env() []string { return m.env() }

// buildArgs maps a toolbar action to the go command line.
func buildArgs(kind Kind, userArgs []string) ([]string, error) {
	switch kind {
	case KindRun:
		return append([]string{"run", "."}, userArgs...), nil
	case KindTest:
		return append([]string{"test", "-count=1", "./..."}, userArgs...), nil
	case KindVet:
		if len(userArgs) > 0 {
			return nil, errors.New("go vet 检查不需要额外参数")
		}
		return []string{"vet", "./..."}, nil
	default:
		return nil, fmt.Errorf("不支持的操作 %q", kind)
	}
}

// Start launches an action for a chapter, stopping that chapter's previous
// run first. The returned snapshot is already running.
func (m *Manager) Start(chapter string, kind Kind, userArgs []string) (Run, error) {
	args, err := buildArgs(kind, userArgs)
	if err != nil {
		return Run{}, err
	}
	dir, err := m.ws.Dir(chapter)
	if err != nil {
		return Run{}, err
	}
	run := &Run{
		ID:        fmt.Sprintf("r%d", m.nextID.Add(1)),
		Chapter:   chapter,
		Kind:      kind,
		Args:      args,
		Status:    StatusRunning,
		StartedAt: time.Now(),
		st:        &runState{notify: make(chan struct{}, 1)},
	}

	cmd := exec.Command(m.goBin, args...)
	cmd.Dir = dir
	cmd.Env = m.env()
	hideWindow(cmd)
	cmd.Stdout = run
	cmd.Stderr = run
	cmd.WaitDelay = 5 * time.Second

	m.mu.Lock()
	previous := m.runs[chapter]
	m.runs[chapter] = run
	m.mu.Unlock()
	if previous != nil {
		m.stop(previous)
	}

	if err := cmd.Start(); err != nil {
		run.finish(StatusFailed, -1)
		return run.Snapshot(), fmt.Errorf("启动 go %s 失败: %w", kind, err)
	}
	run.st.mu.Lock()
	run.st.pid = cmd.Process.Pid
	run.st.timer = time.AfterFunc(m.budget, func() { m.expire(run) })
	run.st.mu.Unlock()
	go func() {
		waitErr := cmd.Wait()
		status := StatusSuccess
		code := 0
		if waitErr != nil {
			status = StatusFailed
			code = -1
			var ee *exec.ExitError
			if errors.As(waitErr, &ee) {
				code = ee.ExitCode()
			}
		}
		run.st.mu.Lock()
		stopped, timedOut := run.st.stopRequested, run.st.timedOut
		run.st.mu.Unlock()
		switch {
		case timedOut:
			status, code = StatusTimeout, -1
		case stopped:
			status, code = StatusStopped, -1
		}
		run.finish(status, code)
	}()
	return run.Snapshot(), nil
}

// Output returns everything captured by the chapter's newest run, or "".
func (m *Manager) Output(chapter string) string {
	r := m.RunOf(chapter)
	if r == nil {
		return ""
	}
	return r.Output()
}

// RunOf returns the newest run for a chapter, or nil.
func (m *Manager) RunOf(chapter string) *Run {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runs[chapter]
}

// Snapshot returns the newest job for a chapter, or false when none exists.
func (m *Manager) Snapshot(chapter string) (Run, bool) {
	r := m.RunOf(chapter)
	if r == nil {
		return Run{}, false
	}
	return r.Snapshot(), true
}

// SnapshotQuiet returns a short textual status of the chapter's job, for
// diagnostics and tests.
func (m *Manager) SnapshotQuiet(chapter string) string {
	r := m.RunOf(chapter)
	if r == nil {
		return "none"
	}
	s := r.Snapshot()
	return fmt.Sprintf("%s %s exit=%d", s.ID, s.Status, s.ExitCode)
}

func (r *Run) finish(status string, code int) {
	st := r.st
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.finished {
		st.mu.Unlock()
		return
	}
	st.finished = true
	if st.timer != nil {
		st.timer.Stop()
	}
	r.Status = status
	r.ExitCode = code
	r.EndedAt = time.Now()
	r.DurationMs = r.EndedAt.Sub(r.StartedAt).Milliseconds()
	if r.Truncated && len(st.output) < maxOutputBytes {
		st.output = append(st.output, "\n… 输出超过 1 MB，后续内容已省略。\n"...)
	}
	st.mu.Unlock()
	select {
	case st.notify <- struct{}{}:
	default:
	}
}

func (m *Manager) expire(r *Run) {
	st := r.st
	st.mu.Lock()
	if st.finished {
		st.mu.Unlock()
		return
	}
	st.timedOut = true
	pid := st.pid
	st.mu.Unlock()
	killTree(pid)
}

func (m *Manager) stop(r *Run) {
	st := r.st
	if st == nil {
		return
	}
	st.mu.Lock()
	if st.finished {
		st.mu.Unlock()
		return
	}
	st.stopRequested = true
	pid := st.pid
	st.mu.Unlock()
	killTree(pid)
}

// Stop asks the chapter's current run to terminate.
func (m *Manager) Stop(chapter string) {
	m.mu.Lock()
	r := m.runs[chapter]
	m.mu.Unlock()
	if r != nil {
		m.stop(r)
	}
}

// StopAll terminates every running job; used when the server shuts down.
func (m *Manager) StopAll() {
	m.mu.Lock()
	runs := make([]*Run, 0, len(m.runs))
	for _, r := range m.runs {
		runs = append(runs, r)
	}
	m.mu.Unlock()
	for _, r := range runs {
		m.stop(r)
	}
}

// Format rewrites badly formatted Go files in a chapter workspace with
// gofmt. It returns the workspace-relative names of files that changed.
func (m *Manager) Format(chapter string) ([]string, error) {
	dir, err := m.ws.Dir(chapter)
	if err != nil {
		return nil, err
	}
	list := exec.Command(m.gofmtBin, "-l", "-e", ".")
	list.Dir = dir
	list.Env = m.env()
	hideWindow(list)
	var stdout, stderr bytes.Buffer
	list.Stdout = &stdout
	list.Stderr = &stderr
	if err := list.Run(); err != nil || strings.TrimSpace(stderr.String()) != "" {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = fmt.Sprintf("gofmt 执行失败: %v", err)
		}
		return nil, errors.New(msg)
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(filepath.ToSlash(line), "./")
		if _, err := workspace.ValidateName(line); err != nil {
			continue
		}
		names = append(names, line)
	}
	if len(names) == 0 {
		return names, nil
	}
	args := append([]string{"-w"}, names...)
	write := exec.Command(m.gofmtBin, args...)
	write.Dir = dir
	write.Env = m.env()
	hideWindow(write)
	var werr bytes.Buffer
	write.Stderr = &werr
	if err := write.Run(); err != nil {
		return nil, fmt.Errorf("gofmt 写入失败: %s", strings.TrimSpace(werr.String()))
	}
	return names, nil
}

var _ io.Writer = (*Run)(nil)
