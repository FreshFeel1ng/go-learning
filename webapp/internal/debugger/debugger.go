// Package debugger drives Delve's Debug Adapter Protocol server so learners can
// set breakpoints, step through Go programs and inspect variables from the web UI.
package debugger

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"golearnapp/internal/runner"
	"golearnapp/internal/workspace"
)

// debugBinaryName is the base name of the instrumented binary compiled with
// optimizations and inlining disabled. Each session gets its own file
// (golearn_debug_<id>.exe, see debugBinaryPath) so a quick restart can never
// delete or overwrite a binary another launch is about to execute.
const debugBinaryName = "golearn_debug.exe"

// BinaryPrefix is the stable prefix shared by every session's binary name.
const BinaryPrefix = "golearn_debug_"

func debugBinaryPath(dir, sessionID string) string {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	if sessionID == "" {
		return filepath.Join(dir, "golearn_debug"+ext)
	}
	return filepath.Join(dir, BinaryPrefix+sessionID+ext)
}

// Snapshot is what the browser knows about one debug session.
type Snapshot struct {
	Active    bool   `json:"active"`
	SessionID string `json:"sessionId,omitempty"`
	Status    string `json:"status"` // building | launching | running | stopped | exited | error
	// Launching is true between the launch request and Delve's "initialized"
	// event. Status already reads "running" for the UI's spinner, but the
	// debuggee has not executed any code yet, so status-derived transitions
	// (like moving the paused line) must not fire during this window.
	Launching  bool       `json:"launching,omitempty"`
	Chapter    string     `json:"chapter,omitempty"`
	StopReason string     `json:"stopReason,omitempty"`
	ThreadID   int        `json:"threadId,omitempty"`
	Frames     []Frame    `json:"frames,omitempty"`
	Locals     []Variable `json:"locals,omitempty"`
	// ActiveFrame indexes Frames and marks the innermost frame of the
	// learner's own code. It equals 0 for ordinary breakpoints and steps, and
	// points past runtime frames when the program is paused inside the
	// standard library (e.g. pressing 暂停 during time.Sleep); Locals belong
	// to that frame.
	ActiveFrame int    `json:"activeFrame"`
	BuildOutput string `json:"buildOutput,omitempty"`
	Error       string `json:"error,omitempty"`
	ExitCode    *int   `json:"exitCode,omitempty"`
	BuildMs     int64  `json:"buildMs,omitempty"`
	RunMs       int64  `json:"runMs,omitempty"`
}

// Frame is one entry of the call stack.
type Frame struct {
	ID     int    `json:"id"`
	Index  int    `json:"index"`
	Name   string `json:"name"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	IsUser bool   `json:"isUser"`
}

// Variable is one local variable with its rendered value.
type Variable struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Type     string `json:"type,omitempty"`
	Children int    `json:"children,omitempty"`
}

// BreakpointReport says which requested lines could hold a breakpoint.
type BreakpointReport struct {
	Lines    []int `json:"lines"`
	Verified []int `json:"verified"`
	Unbound  []int `json:"unbound"`
}

// Options controls how a debug session starts.
type Options struct {
	Chapter string
	File    string
	Lines   []int
	// Files holds breakpoints for every workspace source file the learner has
	// marked, keyed by workspace-relative name. File/Lines are merged into it.
	Files map[string][]int
	Args  []string
}

// Manager owns all debug sessions of the process, keyed by chapter id.
type Manager struct {
	ws         *workspace.Manager
	goBin      string
	dlvBin     string
	env        []string
	dataDir    string
	mu         sync.Mutex
	emit       func(chapter string, event string, payload any)
	sessions   map[string]*session
	dlvMissing string
}

// SetEmit installs the callback used to push debug events to the browser.
func (m *Manager) SetEmit(fn func(chapter string, event string, payload any)) {
	m.mu.Lock()
	m.emit = fn
	m.mu.Unlock()
}

func (m *Manager) emitEvent(chapter, event string, payload any) {
	m.mu.Lock()
	fn := m.emit
	m.mu.Unlock()
	if fn != nil {
		fn(chapter, event, payload)
	}
}

// New prepares the debug manager. dlvPath may be empty, in which case
// tools/bin/dlv(.exe) is looked up next to the executable and source tree.
func New(ws *workspace.Manager, goBin, dlvPath, dataDir string, env []string) *Manager {
	return &Manager{
		ws:       ws,
		goBin:    goBin,
		dlvBin:   dlvPath,
		env:      env,
		dataDir:  dataDir,
		sessions: map[string]*session{},
	}
}

// Available reports whether a Delve binary could be located.
func (m *Manager) Available() bool { return m.resolveDlv() != "" }

// Missing explains why Delve is unavailable.
func (m *Manager) Missing() string { return m.dlvMissing }

func (m *Manager) resolveDlv() string {
	if m.dlvBin != "" {
		if st, err := os.Stat(m.dlvBin); err == nil && !st.IsDir() {
			return m.dlvBin
		}
	}
	names := []string{"dlv"}
	if os.PathSeparator == '\\' {
		names = []string{"dlv.exe"}
	}
	// Locate dlv relative to the executable and its ancestors (bin → webapp →
	// tutorial root) plus the working directory.
	var roots []string
	add := func(dir string) {
		dir = filepath.Clean(dir)
		for _, r := range roots {
			if r == dir {
				return
			}
		}
		roots = append(roots, dir)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for i := 0; i < 4; i++ {
			add(dir)
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	if wd, err := os.Getwd(); err == nil {
		dir := wd
		for i := 0; i < 3; i++ {
			add(dir)
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	if abs, err := filepath.Abs(m.dataDir); err == nil {
		add(filepath.Dir(abs))
	}
	var candidates []string
	for _, root := range roots {
		for _, n := range names {
			candidates = append(candidates, filepath.Join(root, "tools", "bin", n), filepath.Join(root, "bin", n), filepath.Join(root, n))
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				m.dlvBin = abs
				return abs
			}
		}
	}
	if p, err := exec.LookPath("dlv"); err == nil {
		m.dlvBin = p
		return p
	}
	m.dlvMissing = "未找到 Delve 调试器（dlv）。请确认 webapp/tools/bin/dlv.exe 存在，或用 -dlv 参数指定路径。"
	return ""
}

// Snapshot returns the current state of a chapter's session, or an inactive one.
func (m *Manager) Snapshot(chapter string) Snapshot {
	m.mu.Lock()
	s := m.sessions[chapter]
	m.mu.Unlock()
	if s == nil {
		return Snapshot{Active: false}
	}
	return s.snapshot()
}

// Start begins a debug session. Breakpoints for the entry file may be given up
// front or sent later with SetBreakpoints.
func (m *Manager) Start(opts Options) (Snapshot, error) {
	if opts.Chapter == "" {
		return Snapshot{}, errors.New("缺少章节")
	}
	dlv := m.resolveDlv()
	if dlv == "" {
		return Snapshot{}, errors.New(m.dlvMissing)
	}
	dir, err := m.ws.Dir(opts.Chapter)
	if err != nil {
		return Snapshot{}, err
	}
	file := workspace.CleanName(opts.File)
	if file == "" {
		file = "main.go"
	}
	m.Stop(opts.Chapter)

	sid := fmt.Sprintf("%d", time.Now().UnixNano())
	s := &session{mgr: m, chapter: opts.Chapter, dir: dir, dlv: dlv, args: opts.Args, bin: debugBinaryPath(dir, sid)}
	s.snap = Snapshot{Active: true, SessionID: "d" + sid, Status: "building", Chapter: opts.Chapter}
	for name, lines := range opts.Files {
		if clean := workspace.CleanName(name); clean != "" {
			s.setLines(clean, lines)
		}
	}
	if len(opts.Lines) > 0 || len(opts.Files) == 0 {
		s.setLines(file, opts.Lines)
	}
	m.mu.Lock()
	m.sessions[opts.Chapter] = s
	m.mu.Unlock()
	go s.run()
	return s.snapshot(), nil
}

// SetBreakpoints replaces the breakpoints of one workspace source file.
func (m *Manager) SetBreakpoints(chapter, file string, lines []int) (BreakpointReport, error) {
	s := m.get(chapter)
	if s == nil {
		return BreakpointReport{}, errors.New("当前章节没有进行中的调试会话，请先点击「调试」启动")
	}
	return s.setBreakpoints(file, lines)
}

// Command sends a DAP resume/step/pause request for the chapter's session.
func (m *Manager) Command(chapter, mode string) error {
	s := m.get(chapter)
	if s == nil {
		return errors.New("没有进行中的调试会话")
	}
	return s.command(mode)
}

// Variables loads the children of a structured local variable.
func (m *Manager) Variables(chapter string, ref int) ([]Variable, error) {
	s := m.get(chapter)
	if s == nil {
		return nil, errors.New("没有进行中的调试会话")
	}
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()
	if client == nil || ref <= 0 {
		return nil, errors.New("变量当前不可展开")
	}
	return fetchChildren(client, ref)
}

// Stop ends the chapter's debug session and kills the debuggee.
func (m *Manager) Stop(chapter string) {
	m.mu.Lock()
	s := m.sessions[chapter]
	delete(m.sessions, chapter)
	m.mu.Unlock()
	if s != nil {
		s.close()
		m.emitEvent(chapter, "debug:state", Snapshot{Active: false, Chapter: chapter})
	}
}

// StopAll ends every debug session (server shutdown).
func (m *Manager) StopAll() {
	m.mu.Lock()
	all := make([]*session, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.sessions = map[string]*session{}
	m.mu.Unlock()
	for _, s := range all {
		s.close()
	}
}

func (m *Manager) get(chapter string) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[chapter]
}

func (m *Manager) forget(chapter string, s *session) {
	m.mu.Lock()
	if m.sessions[chapter] == s {
		delete(m.sessions, chapter)
	}
	m.mu.Unlock()
}

type session struct {
	mgr     *Manager
	chapter string
	dir     string
	dlv     string
	args    []string
	// bin is the instrumented binary for THIS session. Including the session
	// id keeps a quick restart from deleting a binary another launch is about
	// to execute.
	bin string

	mu          sync.Mutex
	closed      bool
	proc        *exec.Cmd
	client      *dapClient
	launched    bool
	askedConfig bool
	initSignal  chan struct{}

	snap         Snapshot
	lines        map[string][]int
	stopWaiters  []chan struct{}
	runStartedAt time.Time
	stoppedAt    time.Time
}

var errSessionClosed = errors.New("调试会话已结束")

func (s *session) snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return copySnapshot(s.snap)
}

func copySnapshot(in Snapshot) Snapshot {
	out := in
	if in.Frames != nil {
		out.Frames = append([]Frame(nil), in.Frames...)
	}
	if in.Locals != nil {
		out.Locals = append([]Variable(nil), in.Locals...)
	}
	return out
}

// activeSession returns the chapter's current session for event delivery, or
// nil when it has been replaced by a newer Start or removed by Stop. Sessions
// emit asynchronously (event goroutine, onStopped goroutine, run goroutine),
// so without this check a late event from the previous session could corrupt
// the new session's state in the browser.
func (m *Manager) activeSession(chapter string) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[chapter]
}

func (s *session) emit(event string, payload any) {
	if s.mgr.activeSession(s.chapter) != s {
		return
	}
	s.mgr.emitEvent(s.chapter, event, payload)
}

// isCurrent reports whether s is still the chapter's registered session.
func (s *session) isCurrent() bool {
	return s.mgr.activeSession(s.chapter) == s
}

// update mutates the snapshot under the lock and broadcasts it.
func (s *session) update(fn func(*Snapshot)) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	fn(&s.snap)
	snap := copySnapshot(s.snap)
	s.mu.Unlock()
	s.emit("debug:state", snap)
}

func notify(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func cleanLines(lines []int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, l := range lines {
		if l > 0 && l < 10000000 && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	sort.Ints(out)
	return out
}

func (s *session) setLines(file string, lines []int) {
	s.mu.Lock()
	if s.lines == nil {
		s.lines = map[string][]int{}
	}
	clean := cleanLines(lines)
	if len(clean) == 0 {
		delete(s.lines, file)
	} else {
		s.lines[file] = clean
	}
	s.mu.Unlock()
}

func (s *session) setBreakpoints(file string, lines []int) (BreakpointReport, error) {
	clean := workspace.CleanName(file)
	if clean == "" {
		return BreakpointReport{}, errors.New("无效的源文件名")
	}
	cleanLines := cleanLines(lines)
	s.mu.Lock()
	if s.lines == nil {
		s.lines = map[string][]int{}
	}
	if len(cleanLines) == 0 {
		delete(s.lines, clean)
	} else {
		s.lines[clean] = cleanLines
	}
	client := s.client
	launched := s.launched
	s.mu.Unlock()
	if client == nil || !launched {
		// The session is still building or completing its DAP handshake. Keep
		// the request in s.lines; run() either includes it in the initial
		// batch or the caller's next call (after launch) sends it.
		return BreakpointReport{Lines: cleanLines, Verified: cleanLines, Unbound: []int{}}, nil
	}
	report, binding, err := applyBreakpoints(client, s.dir, clean, cleanLines)
	if err != nil {
		return report, err
	}
	s.emit("debug:breakpoints", map[string]any{"file": clean, "report": report})
	if binding > 0 {
		s.mu.Lock()
		s.askedConfig = true
		s.mu.Unlock()
		if err := client.call("configurationDone", map[string]any{}, nil); err != nil {
			return report, err
		}
	}
	return report, nil
}

// applyBreakpoints pushes one file's breakpoints to Delve. It returns the
// verification report and the number of bound breakpoints (0 if pending).
func applyBreakpoints(client *dapClient, dir, file string, lines []int) (BreakpointReport, int, error) {
	report := BreakpointReport{Lines: lines, Verified: []int{}, Unbound: []int{}}
	abs, err := filepath.Abs(filepath.Join(dir, filepath.FromSlash(file)))
	if err != nil {
		return report, 0, err
	}
	if _, err := os.Stat(abs); err != nil {
		return report, 0, fmt.Errorf("源文件不存在: %s", file)
	}
	// Delve on Windows reports paths with forward slashes; send the same form
	// so its breakpoint bookkeeping matches the paths in stack frames.
	req := map[string]any{
		"source":         map[string]any{"path": filepath.ToSlash(abs)},
		"breakpoints":    []map[string]any{},
		"lines":          lines,
		"sourceModified": false,
	}
	bps := make([]map[string]any, 0, len(lines))
	for _, l := range lines {
		bps = append(bps, map[string]any{"line": l})
	}
	req["breakpoints"] = bps
	var body struct {
		Breakpoints []struct {
			Verified bool `json:"verified"`
		} `json:"breakpoints"`
	}
	if err := client.call("setBreakpoints", req, &body); err != nil {
		return report, 0, err
	}
	bound := 0
	for i, bp := range body.Breakpoints {
		if i >= len(lines) {
			break
		}
		if bp.Verified {
			report.Verified = append(report.Verified, lines[i])
			bound++
		} else {
			report.Unbound = append(report.Unbound, lines[i])
		}
	}
	if len(lines) == 0 {
		// With no breakpoints left, Delve would keep running from the start.
		return report, 1, nil
	}
	return report, bound, nil
}

func (s *session) command(mode string) error {
	switch mode {
	case "continue", "pause", "stepIn", "stepOver", "stepOut", "next", "step":
	default:
		return fmt.Errorf("未知的调试动作 %q", mode)
	}
	if mode == "step" {
		mode = "next"
	}
	s.mu.Lock()
	client := s.client
	threadID := s.snap.ThreadID
	status := s.snap.Status
	s.mu.Unlock()
	if client == nil {
		return errors.New("调试器尚未就绪，请稍候")
	}
	if threadID == 0 {
		threadID = 1
	}
	switch mode {
	case "pause":
		if status != "running" {
			return errors.New("程序当前不在运行中")
		}
	case "continue":
		if status != "stopped" {
			return errors.New("程序当前没有停在断点或单步位置")
		}
	default:
		if status != "stopped" {
			return errors.New("程序当前没有停在断点或单步位置")
		}
	}
	if err := client.call(mode, map[string]any{"threadId": threadID}, nil); err != nil {
		return err
	}
	switch mode {
	case "continue":
		s.update(func(sn *Snapshot) { sn.Status = "running"; sn.StopReason = ""; sn.Frames = nil; sn.Locals = nil })
	case "pause":
		// A "stopped" event with reason "pause" follows.
	default:
		s.update(func(sn *Snapshot) { sn.StopReason = "step" })
	}
	return nil
}

// run builds the instrumented binary, launches Delve and serves the session
// until it ends or is closed.
func (s *session) run() {
	buildStarted := time.Now()
	bin := s.bin
	_ = os.Remove(bin)
	cmd := exec.Command(s.mgr.goBin, "build", "-gcflags", "all=-N -l", "-o", bin, ".")
	cmd.Dir = s.dir
	cmd.Env = s.mgr.env
	runner.HideWindow(cmd)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	buildMs := time.Since(buildStarted).Milliseconds()
	buildText := strings.TrimSpace(out.String())
	if s.isClosed() {
		return
	}
	if err != nil {
		output := buildText
		if output == "" {
			output = err.Error()
		}
		output += "\n\n（调试模式会关闭内联与优化重新编译，请先修复上面的编译错误。）"
		s.mu.Lock()
		s.snap.BuildMs = buildMs
		s.mu.Unlock()
		s.emit("debug:build", map[string]any{"status": "failed", "output": output, "durationMs": buildMs})
		s.failLaunchDetail("编译失败，无法进入调试。请先修复构建输出中的错误。", output)
		s.mgr.forget(s.chapter, s)
		return
	}
	s.emit("debug:build", map[string]any{"status": "success", "output": buildText, "durationMs": buildMs})
	s.update(func(sn *Snapshot) { sn.BuildMs = buildMs })

	dlvCmd := exec.Command(s.dlv, "dap", "--listen", "127.0.0.1:0")
	dlvCmd.Dir = s.dir
	dlvCmd.Env = s.mgr.env
	runner.HideWindow(dlvCmd)
	stdout, err := dlvCmd.StdoutPipe()
	if err != nil {
		s.failLaunch(fmt.Errorf("无法读取调试器输出: %w", err))
		return
	}
	stderr, err := dlvCmd.StderrPipe()
	if err != nil {
		s.failLaunch(fmt.Errorf("无法读取调试器输出: %w", err))
		return
	}
	if err := dlvCmd.Start(); err != nil {
		s.failLaunch(fmt.Errorf("启动 Delve 失败: %w", err))
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		runner.KillTree(dlvCmd.Process.Pid)
		return
	}
	s.proc = dlvCmd
	s.mu.Unlock()

	addrCh := make(chan string, 1)
	var logMu sync.Mutex
	var dlvLog strings.Builder
	scan := func(r io.ReadCloser) {
		defer r.Close()
		buf := make([]byte, 0, 4096)
		tmp := make([]byte, 1024)
		for {
			n, rerr := r.Read(tmp)
			if n > 0 {
				buf = append(buf, tmp[:n]...)
				for {
					idx := strings.IndexByte(string(buf), '\n')
					if idx < 0 {
						break
					}
					line := strings.TrimSpace(string(buf[:idx]))
					buf = buf[idx+1:]
					if line == "" {
						continue
					}
					logMu.Lock()
					if dlvLog.Len() < 8000 {
						dlvLog.WriteString(line + "\n")
					}
					logMu.Unlock()
					const marker = "DAP server listening at:"
					if i := strings.LastIndex(line, marker); i >= 0 {
						select {
						case addrCh <- strings.TrimSpace(line[i+len(marker):]):
						default:
						}
					}
				}
			}
			if rerr != nil {
				return
			}
		}
	}
	go scan(stdout)
	go scan(stderr)

	var addr string
	select {
	case addr = <-addrCh:
	case <-time.After(15 * time.Second):
		runner.KillTree(dlvCmd.Process.Pid)
		logMu.Lock()
		detail := strings.TrimSpace(dlvLog.String())
		logMu.Unlock()
		s.failLaunch(fmt.Errorf("Delve 调试器启动超时。%s", detail))
		return
	}
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		runner.KillTree(dlvCmd.Process.Pid)
		s.failLaunch(fmt.Errorf("连接 Delve 调试器失败（%s）: %w", addr, err))
		return
	}
	client := newDAPClient(conn, s.onDAPEvent, func(error) { /* reported via events */ })
	initCh := make(chan struct{}, 1)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		client.Close()
		return
	}
	s.client = client
	s.initSignal = initCh
	s.mu.Unlock()

	// Handshake. Remember the launching in the snapshot (launching=true) even
	// though we already report "running": it lets the status reader tell
	// "first launch, still waiting for initialized" apart from "program running".
	if err := client.call("initialize", map[string]any{
		"clientID": "golearn-web", "clientName": "GoLearn Web", "adapterID": "go",
		"linesStartAt1": true, "columnsStartAt1": true, "pathFormat": "path",
		"supportsVariableType": true, "supportsRunInTerminalRequest": false,
	}, nil); err != nil {
		s.failLaunch(fmt.Errorf("Delve 初始化失败: %w", err))
		return
	}
	// Delve's exec-mode launch emits the "initialized" event and only THEN
	// sends the LaunchResponse (see service/dap onLaunchRequest). We must not
	// block waiting for that response before answering configurationDone, or
	// Delve never resumes the debuggee to send the rest of the event stream.
	// So: send launch in the background, wait for "initialized", set
	// breakpoints, answer configurationDone, and only then confirm the launch.
	//
	// "outputMode": "remote" makes Delve send the debuggee's stdout/stderr
	// back as DAP output events; the default ("local") would write them to
	// dlv's own stdout, which is reserved here for the DAP listen address.
	s.update(func(sn *Snapshot) {
		sn.Status = "launching"
		sn.Launching = true
		sn.Error = ""
	})
	launchResult := make(chan error, 1)
	go func() {
		resp, err := client.request("launch", map[string]any{
			"mode": "exec", "program": bin, "cwd": s.dir, "args": append([]string{}, s.args...),
			"stopOnEntry": false, "backend": "default", "outputMode": "remote",
		}, 40*time.Second)
		if err != nil {
			launchResult <- err
			return
		}
		if !resp.Success {
			launchResult <- fmt.Errorf("%s %s", resp.Message, string(resp.Body))
			return
		}
		launchResult <- nil
	}()
	if !s.waitForEvent(initCh, 20*time.Second) {
		s.update(func(sn *Snapshot) { sn.Launching = false; sn.Status = "launching" })
		s.failLaunch(errors.New("Delve 初始化超时：没有收到 initialized 事件"))
		return
	}
	// From here on the debuggee is suspended at its entry point; clear the
	// flag first so a concurrent status reader never confuses a post-entry
	// "running" with the launch handshake.
	s.update(func(sn *Snapshot) { sn.Launching = false })

	// Push all requested breakpoints, then release the debuggee.
	s.mu.Lock()
	files := map[string][]int{}
	for f, lines := range s.lines {
		files[f] = append([]int{}, lines...)
	}
	s.launched = true
	s.runStartedAt = time.Now()
	s.mu.Unlock()
	names := make([]string, 0, len(files))
	for f := range files {
		names = append(names, f)
	}
	sort.Strings(names)
	boundTotal := 0
	requestedTotal := 0
	for _, f := range names {
		bps := files[f]
		if len(bps) == 0 {
			continue
		}
		requestedTotal += len(bps)
		report, bound, err := applyBreakpoints(client, s.dir, f, bps)
		if err != nil {
			s.emit("debug:notice", map[string]any{"message": fmt.Sprintf("设置 %s 的断点失败: %v", f, err), "level": "error"})
			continue
		}
		s.emit("debug:breakpoints", map[string]any{"file": f, "report": report})
		boundTotal += bound
	}
	if s.isClosed() {
		return
	}
	s.update(func(sn *Snapshot) {
		if sn.Status == "building" || sn.Status == "launching" {
			sn.Status = "running"
		}
		if requestedTotal > 0 && boundTotal == 0 {
			sn.Error = "没有生效的断点：请确认断点所在行是可执行语句（可在行号左侧点击设置断点）。"
		} else {
			sn.Error = ""
		}
	})
	if err := client.call("configurationDone", map[string]any{}, nil); err != nil {
		s.update(func(sn *Snapshot) { sn.Launching = false })
		s.failLaunch(fmt.Errorf("Delve 恢复执行失败: %w", err))
		return
	}
	// Delve finishes the launch handshake right after configurationDone.
	select {
	case err := <-launchResult:
		if err != nil && !s.isClosed() {
			s.failLaunch(fmt.Errorf("Delve 启动程序失败: %w", err))
		}
	case <-time.After(30 * time.Second):
		s.failLaunch(errors.New("Delve 在恢复执行后仍未确认启动"))
	}
}

// waitForEvent waits until the reader goroutine signals ch or the timeout passes.
func (s *session) waitForEvent(ch chan struct{}, timeout time.Duration) bool {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-ch:
		return true
	case <-t.C:
		return false
	}
}

func (s *session) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *session) failLaunch(err error) {
	s.failLaunchDetail(err.Error(), "")
}

// failLaunchDetail records an error status; buildOutput optionally carries
// compiler diagnostics so the UI can show them in the terminal.
func (s *session) failLaunchDetail(message, buildOutput string) {
	if s.isClosed() {
		return
	}
	s.update(func(sn *Snapshot) {
		sn.Status = "error"
		sn.Error = message
		if buildOutput != "" {
			sn.BuildOutput = buildOutput
		}
		sn.Frames = nil
		sn.Locals = nil
	})
	s.emit("debug:notice", map[string]any{"message": message, "level": "error"})
}

func (s *session) onDAPEvent(msg *dapMessage) {
	switch msg.Event {
	case "initialized":
		// Delve is ready for us to set breakpoints and answer configurationDone.
		s.mu.Lock()
		sig := s.initSignal
		s.mu.Unlock()
		if sig != nil {
			select {
			case sig <- struct{}{}:
			default:
			}
		}
	case "output":
		var body struct {
			Category string `json:"category"`
			Output   string `json:"output"`
		}
		if json.Unmarshal(msg.Body, &body) == nil {
			// "console" carries Delve's own banner; only relay program output.
			if body.Category == "stdout" || body.Category == "stderr" {
				s.emit("debug:output", map[string]any{"category": body.Category, "text": body.Output})
			}
		}
	case "stopped":
		var body struct {
			Reason   string `json:"reason"`
			ThreadID int    `json:"threadId"`
		}
		_ = json.Unmarshal(msg.Body, &body)
		go s.onStopped(body.Reason, body.ThreadID)
	case "continued":
		s.mu.Lock()
		current := s.snap.Status
		s.mu.Unlock()
		if current == "running" || current == "stopped" || current == "building" {
			s.update(func(sn *Snapshot) { sn.Status = "running"; sn.StopReason = "" })
		}
	case "exited":
		var body struct {
			ExitCode int `json:"exitCode"`
		}
		_ = json.Unmarshal(msg.Body, &body)
		s.mu.Lock()
		if s.snap.Status == "exited" {
			s.mu.Unlock()
			return
		}
		code := body.ExitCode
		s.snap.RunMs = s.elapsedRunMs()
		s.mu.Unlock()
		s.update(func(sn *Snapshot) {
			sn.Status = "exited"
			sn.ExitCode = &code
			sn.StopReason = ""
			sn.Frames = nil
			sn.Locals = nil
		})
	case "terminated":
		s.mu.Lock()
		client := s.client
		s.client = nil
		alreadyExited := s.snap.Status == "exited"
		if !alreadyExited {
			s.snap.Status = "exited"
			s.snap.RunMs = s.elapsedRunMs()
		}
		s.mu.Unlock()
		if client != nil {
			client.Close()
		}
		if alreadyExited {
			return
		}
		s.update(func(sn *Snapshot) {
			sn.Status = "exited"
			sn.StopReason = ""
			sn.Frames = nil
			sn.Locals = nil
		})
	}
}

// elapsedRunMs returns how long the debuggee ran between launch and the last
// stop. Caller holds s.mu (or accepts a benign read race for a progress field).
func (s *session) elapsedRunMs() int64 {
	if s.runStartedAt.IsZero() {
		return s.snap.RunMs
	}
	end := s.stoppedAt
	if end.IsZero() || end.Before(s.runStartedAt) {
		end = time.Now()
	}
	return end.Sub(s.runStartedAt).Milliseconds()
}

func (s *session) onStopped(reason string, threadID int) {
	s.mu.Lock()
	client := s.client
	s.stoppedAt = time.Now()
	if !s.runStartedAt.IsZero() {
		s.snap.RunMs = s.stoppedAt.Sub(s.runStartedAt).Milliseconds()
	}
	s.mu.Unlock()
	if client == nil {
		return
	}
	if threadID == 0 {
		threadID = 1
	}
	frames, err := s.fetchFrames(client, threadID)
	if err != nil {
		s.emit("debug:notice", map[string]any{"message": "读取调用栈失败: " + err.Error()})
	}
	// Prefer the innermost frame that belongs to the learner's code: a manual
	// pause often lands in runtime.gopark or time.Sleep, whose locals are
	// meaningless to show. Breakpoint stops in user code keep frame 0.
	active := 0
	for i, f := range frames {
		if f.IsUser {
			active = i
			break
		}
	}
	var locals []Variable
	if len(frames) > active {
		locals, err = s.fetchLocals(client, frames[active].ID)
		if err != nil {
			s.emit("debug:notice", map[string]any{"message": "读取变量失败: " + err.Error()})
		}
	}
	if locals == nil {
		locals = []Variable{}
	}
	if frames == nil {
		frames = []Frame{}
	}
	s.update(func(sn *Snapshot) {
		sn.Status = "stopped"
		sn.StopReason = reason
		sn.ThreadID = threadID
		sn.Frames = frames
		sn.ActiveFrame = active
		sn.Locals = locals
	})
}

func (s *session) normalizePath(p string) string {
	p = filepath.ToSlash(p)
	dir, err := filepath.Abs(s.dir)
	if err != nil {
		return ""
	}
	prefix := filepath.ToSlash(dir)
	if len(p) >= len(prefix) && strings.EqualFold(p[:len(prefix)], prefix) {
		rest := strings.TrimPrefix(p[len(prefix):], "/")
		if rest != "" && !strings.HasPrefix(rest, "..") {
			return rest
		}
	}
	return ""
}

func (s *session) fetchFrames(client *dapClient, threadID int) ([]Frame, error) {
	var body struct {
		StackFrames []struct {
			ID     int    `json:"id"`
			Name   string `json:"name"`
			Line   int    `json:"line"`
			Column int    `json:"column"`
			Source struct {
				Path string `json:"path"`
			} `json:"source"`
		} `json:"stackFrames"`
	}
	if err := client.call("stackTrace", map[string]any{"threadId": threadID, "startFrame": 0, "levels": 30}, &body); err != nil {
		return nil, err
	}
	frames := make([]Frame, 0, len(body.StackFrames))
	for i, f := range body.StackFrames {
		rel := s.normalizePath(f.Source.Path)
		frames = append(frames, Frame{ID: f.ID, Index: i, Name: f.Name, File: rel, Line: f.Line, Column: f.Column, IsUser: rel != ""})
	}
	return frames, nil
}

func (s *session) fetchLocals(client *dapClient, frameID int) ([]Variable, error) {
	var scopes struct {
		Scopes []struct {
			Name               string `json:"name"`
			VariablesReference int    `json:"variablesReference"`
		} `json:"scopes"`
	}
	if err := client.call("scopes", map[string]any{"frameId": frameID}, &scopes); err != nil {
		return nil, err
	}
	out := []Variable{}
	for _, sc := range scopes.Scopes {
		if !strings.EqualFold(sc.Name, "Locals") {
			continue
		}
		vars, err := fetchChildren(client, sc.VariablesReference)
		if err != nil {
			return nil, err
		}
		out = append(out, vars...)
	}
	return out, nil
}

func fetchChildren(client *dapClient, ref int) ([]Variable, error) {
	var body struct {
		Variables []struct {
			Name               string `json:"name"`
			Value              string `json:"value"`
			Type               string `json:"type"`
			VariablesReference int    `json:"variablesReference"`
		} `json:"variables"`
	}
	if err := client.call("variables", map[string]any{"variablesReference": ref}, &body); err != nil {
		return nil, err
	}
	out := make([]Variable, 0, len(body.Variables))
	for _, v := range body.Variables {
		out = append(out, Variable{Name: v.Name, Value: v.Value, Type: v.Type, Children: v.VariablesReference})
	}
	return out, nil
}

func (s *session) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	client := s.client
	proc := s.proc
	s.client = nil
	// Wake any goroutine blocked in the launch handshake.
	if s.initSignal != nil {
		close(s.initSignal)
		s.initSignal = nil
	}
	s.mu.Unlock()
	if client != nil {
		// Best-effort graceful shutdown of the debuggee; bounded by request timeout.
		go func() {
			_ = client.call("disconnect", map[string]any{"terminateDebuggee": true}, nil)
			client.Close()
		}()
	}
	if proc != nil && proc.Process != nil {
		runner.KillTree(proc.Process.Pid)
		_ = proc.Process.Kill()
	}
	go func() {
		// The debuggee holds the binary open briefly after termination; retry
		// removal for a few seconds instead of giving up after one attempt.
		for i := 0; i < 20; i++ {
			time.Sleep(250 * time.Millisecond)
			if err := os.Remove(s.bin); err == nil || os.IsNotExist(err) {
				return
			}
		}
	}()
}
