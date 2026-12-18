package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golearnapp/internal/catalog"
	"golearnapp/internal/debugger"
	"golearnapp/internal/progress"
	"golearnapp/internal/runner"
	"golearnapp/internal/workspace"
)

type testEnv struct {
	t      *testing.T
	root   string
	course *catalog.Course
	srv    *Server
	ts     *httptest.Server
	runMgr *runner.Manager
	dbg    *debugger.Manager
	ws     *workspace.Manager
	data   string
}

func findGoBin(t *testing.T) string {
	t.Helper()
	candidates := []string{}
	if p := os.Getenv("GOLEARN_GOROOT"); p != "" {
		candidates = append(candidates, filepath.Join(p, "bin", "go.exe"))
	}
	if runtime.GOOS == "windows" {
		candidates = append(candidates, `D:\xjh\go\go\bin\go.exe`)
	}
	if p, err := exec.LookPath("go"); err == nil {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return filepath.Dir(filepath.Dir(c))
		}
	}
	t.Skip("go toolchain not found for integration test")
	return ""
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	goRoot := findGoBin(t)
	base := t.TempDir()
	tutorial := filepath.Join(base, "tutorial")
	ch := filepath.Join(tutorial, "01-试验", "01-Hello")
	writeTestFile(t, filepath.Join(ch, "01-Hello.md"), "# 第 1 章 试验\n\n你好，世界。\n")
	writeTestFile(t, filepath.Join(ch, "go.mod"), "module test/ch01\n\ngo 1.25.0\n")
	writeTestFile(t, filepath.Join(ch, "main.go"), "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"time\"\n)\n\nfunc add(a, b int) int {\n\treturn a + b\n}\n\nfunc main() {\n\tmode := \"\"\n\tif len(os.Args) > 1 {\n\t\tmode = os.Args[1]\n\t}\n\tswitch mode {\n\tcase \"sleep\":\n\t\tfmt.Println(\"sleeping\")\n\t\ttime.Sleep(30 * time.Second)\n\tcase \"fail\":\n\t\tfmt.Fprintln(os.Stderr, \"intentional failure\")\n\t\tos.Exit(3)\n\tcase \"flood\":\n\t\tfor i := 0; i < 200000; i++ {\n\t\t\tfmt.Println(\"flood line\", i, \"padding padding padding padding padding\")\n\t\t}\n\tdefault:\n\t\tx := add(40, 2)\n\t\tfmt.Println(\"the answer is\", x)\n\t\tfor i := 0; i < 3; i++ {\n\t\t\tfmt.Println(\"Chinese ✅ 中文\", i)\n\t\t}\n\t}\n}\n")
	writeTestFile(t, filepath.Join(ch, "main_test.go"), "package main\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif add(1, 2) != 3 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n")

	course, err := catalog.Discover(tutorial)
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(base, "data")
	sources := map[string]string{}
	for _, c := range course.Chapters {
		sources[c.ID] = c.CodeDir
	}
	ws, err := workspace.New(data, sources)
	if err != nil {
		t.Fatal(err)
	}
	runMgr, err := runner.NewManager(goRoot, data, ws)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := progress.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	dbg := debugger.New(ws, runMgr.GoBin(), "", data, runMgr.Env())
	srv := New(Options{Course: course, Workspace: ws, Runner: runMgr, Debugger: dbg, Progress: prog, GoRoot: goRoot, GoVersion: "test"})
	if !dbg.Available() {
		// The repository's dlv binary sits at webapp/tools/bin; tests run from
		// internal/server, so point the manager at it explicitly when present.
		dlv := filepath.Join("..", "..", "tools", "bin", "dlv.exe")
		if runtime.GOOS != "windows" {
			dlv = filepath.Join("..", "..", "tools", "bin", "dlv")
		}
		if abs, err := filepath.Abs(dlv); err == nil {
			if _, err := os.Stat(abs); err == nil {
				dbg = debugger.New(ws, runMgr.GoBin(), abs, data, runMgr.Env())
				srv.opts.Debugger = dbg
				srv.wireDebugger()
			}
		}
	}
	ts := httptest.NewServer(srv.Handler())
	env := &testEnv{t: t, root: tutorial, course: course, srv: srv, ts: ts, runMgr: runMgr, dbg: dbg, ws: ws, data: data}
	t.Cleanup(func() {
		runMgr.StopAll()
		dbg.StopAll()
		ts.Close()
		srv.Close()
	})
	return env
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *testEnv) do(method, path string, body any, out any) int {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			e.t.Fatalf("%s %s: cannot decode %s: %v", method, path, data, err)
		}
	}
	return resp.StatusCode
}

func (e *testEnv) waitRun(chapter, id string, timeout time.Duration) runner.Run {
	e.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var out struct {
			Run runner.Run `json:"run"`
		}
		e.do("GET", "/api/chapters/"+chapter+"/run", nil, &out)
		if out.Run.ID == id && out.Run.Status != runner.StatusRunning {
			return out.Run
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatalf("run %s did not finish within %s (status now %+v)", id, timeout, e.runMgr.SnapshotQuiet(chapter))
	return runner.Run{}
}

func TestStaticAndHealth(t *testing.T) {
	env := newTestEnv(t)
	resp, err := http.Get(env.ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "GoLearn") {
		t.Fatalf("index not served: status=%d len=%d", resp.StatusCode, len(body))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff header")
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("index content type = %q", ct)
	}
	var h struct {
		OK    bool `json:"ok"`
		Debug struct {
			Available bool `json:"available"`
		} `json:"debug"`
	}
	if code := env.do("GET", "/api/health", nil, &h); code != 200 || !h.OK {
		t.Fatalf("health = %d %+v", code, h)
	}
	if code := env.do("GET", "/api/nope", nil, nil); code != 404 {
		t.Errorf("unknown API path status = %d, want 404", code)
	}
	if code := env.do("GET", "/assets/app.js", nil, nil); code != 200 {
		t.Errorf("bundle status = %d", code)
	}
}

func TestCourseLectureAndFiles(t *testing.T) {
	env := newTestEnv(t)
	var course struct {
		Parts []catalog.Part `json:"parts"`
	}
	env.do("GET", "/api/course", nil, &course)
	if len(course.Parts) != 1 || len(course.Parts[0].Chapters) != 1 || course.Parts[0].Chapters[0].ID != "01" {
		t.Fatalf("course = %+v", course)
	}
	var lecture struct {
		Markdown string `json:"markdown"`
	}
	env.do("GET", "/api/chapters/01/lecture", nil, &lecture)
	if !strings.Contains(lecture.Markdown, "你好，世界") {
		t.Errorf("lecture markdown = %q", lecture.Markdown)
	}
	if code := env.do("GET", "/api/chapters/99/lecture", nil, nil); code != 404 {
		t.Errorf("unknown chapter lecture = %d, want 404", code)
	}
	var files struct {
		Files []workspace.File `json:"files"`
	}
	env.do("GET", "/api/chapters/01/files", nil, &files)
	if len(files.Files) != 2 || files.Files[0].Name != "main.go" {
		t.Fatalf("files = %+v", files)
	}
}

func TestEditSaveFormatResetAndIsolation(t *testing.T) {
	env := newTestEnv(t)
	chapter, _ := env.course.Find("01")
	originalPath := filepath.Join(chapter.CodeDir, "main.go")
	original, _ := os.ReadFile(originalPath)

	// PUT with sloppy formatting.
	messy := string(original) + "\nfunc   messy( ){x:=1+2;_=x}\n"
	if code := env.do("PUT", "/api/chapters/01/files/main.go", map[string]string{"content": messy}, nil); code != 200 {
		t.Fatalf("PUT main.go = %d", code)
	}
	// Path traversal attempts must fail.
	for _, p := range []string{"/api/chapters/01/files/..%2f..%2fevil.go", "/api/chapters/01/files/../evil.go"} {
		if code := env.do("PUT", p, map[string]string{"content": "package x"}, nil); code == 200 {
			t.Errorf("traversal PUT %s was accepted", p)
		}
	}
	// Non-Go files are rejected.
	if code := env.do("PUT", "/api/chapters/01/files/go.mod", map[string]string{"content": "module evil"}, nil); code != 400 {
		t.Errorf("PUT go.mod = %d, want 400", code)
	}
	// Wrong content type.
	req, _ := http.NewRequest("PUT", env.ts.URL+"/api/chapters/01/files/main.go", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "text/plain")
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("PUT with text/plain = %d, want 400", resp.StatusCode)
	}

	// Format: rewrites via gofmt.
	var fmtOut struct {
		Changed []string         `json:"changed"`
		Files   []workspace.File `json:"files"`
	}
	if code := env.do("POST", "/api/chapters/01/format", map[string]string{}, &fmtOut); code != 200 {
		t.Fatalf("format = %d", code)
	}
	if len(fmtOut.Changed) != 1 || fmtOut.Changed[0] != "main.go" {
		t.Fatalf("format changed = %v", fmtOut.Changed)
	}
	found := ""
	for _, f := range fmtOut.Files {
		if f.Name == "main.go" {
			found = f.Content
		}
	}
	if !strings.Contains(found, "func messy() { x := 1 + 2; _ = x }") || !strings.Contains(found, "x := 1 + 2") {
		t.Errorf("formatted main.go not as expected: %q", found[len(found)-40:])
	}
	// Second format is a no-op.
	env.do("POST", "/api/chapters/01/format", map[string]string{}, &fmtOut)
	if len(fmtOut.Changed) != 0 {
		t.Errorf("second format changed = %v, want none", fmtOut.Changed)
	}

	// Tutorial source untouched throughout.
	after, _ := os.ReadFile(originalPath)
	if string(after) != string(original) {
		t.Fatal("original tutorial file was modified by editing/formatting")
	}

	// Reset restores the workspace copy to pristine tutorial content.
	var reset struct {
		Files []workspace.File `json:"files"`
	}
	if code := env.do("POST", "/api/chapters/01/reset", map[string]string{}, &reset); code != 200 {
		t.Fatalf("reset = %d", code)
	}
	for _, f := range reset.Files {
		if f.Name == "main.go" && f.Content != string(original) {
			t.Errorf("reset content differs from original")
		}
	}
}

func TestRunStreamAndResults(t *testing.T) {
	env := newTestEnv(t)

	// 1. Streaming SSE for a normal run must deliver complete output exactly once.
	sseCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(sseCtx, "GET", env.ts.URL+"/api/chapters/01/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("SSE content-type = %q", ct)
	}
	type sseMsg struct{ event, data string }
	msgs := make(chan sseMsg, 256)
	go func() {
		defer close(msgs)
		cur := ""
		buf := make([]byte, 4096)
		var acc strings.Builder
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				acc.Write(buf[:n])
				for {
					text := acc.String()
					idx := strings.Index(text, "\n\n")
					if idx < 0 {
						break
					}
					block := text[:idx]
					acc.Reset()
					acc.WriteString(text[idx+2:])
					ev, data := "", ""
					for _, line := range strings.Split(block, "\n") {
						if strings.HasPrefix(line, "event: ") {
							ev = strings.TrimPrefix(line, "event: ")
						} else if strings.HasPrefix(line, "data: ") {
							data = strings.TrimPrefix(line, "data: ")
						}
					}
					if ev != "" {
						msgs <- sseMsg{ev, data}
					}
					_ = cur
				}
			}
			if err != nil {
				return
			}
		}
	}()
	hello := <-msgs
	if hello.event != "hello" {
		t.Fatalf("first SSE event = %q, want hello", hello.event)
	}

	// Start a run with arguments and verify args reach the program.
	var started struct {
		Run runner.Run `json:"run"`
	}
	if code := env.do("POST", "/api/chapters/01/run", map[string]string{"action": "run", "args": ""}, &started); code != 202 {
		t.Fatalf("start run = %d", code)
	}
	done := env.waitRun("01", started.Run.ID, 60*time.Second)
	if done.Status != runner.StatusSuccess || done.ExitCode != 0 {
		out := env.runMgr.Output("01")
		t.Fatalf("run failed: %+v\n%s", done, out)
	}
	// Collect SSE output chunks.
	var streamed strings.Builder
	gotDone := false
	timeout := time.After(10 * time.Second)
	for !gotDone {
		select {
		case m := <-msgs:
			switch m.event {
			case "run:output":
				var p struct {
					RunID string `json:"runId"`
					Text  string `json:"text"`
				}
				_ = json.Unmarshal([]byte(m.data), &p)
				if p.RunID != started.Run.ID {
					t.Fatalf("output for unexpected run %q", p.RunID)
				}
				streamed.WriteString(p.Text)
			case "run:done":
				var r runner.Run
				_ = json.Unmarshal([]byte(m.data), &r)
				if r.ID == started.Run.ID {
					if r.Status != runner.StatusSuccess {
						t.Fatalf("run:done status = %q", r.Status)
					}
					gotDone = true
				}
			}
		case <-timeout:
			t.Fatal("timed out waiting for SSE run:done")
		}
	}
	full := env.runMgr.Output("01")
	if streamed.String() != full {
		t.Errorf("streamed output differs from captured output\nstreamed (%d): %q\nfull (%d): %q", streamed.Len(), streamed.String(), len(full), full)
	}
	for _, want := range []string{"the answer is 42", "Chinese ✅ 中文 0", "Chinese ✅ 中文 2"} {
		if !strings.Contains(streamed.String(), want) {
			t.Errorf("output missing %q: %q", want, streamed.String())
		}
	}
	// No duplicated lines: count occurrences.
	if strings.Count(streamed.String(), "the answer is 42") != 1 {
		t.Errorf("output line duplicated or missing: %q", streamed.String())
	}

	// 2. Program arguments and a failing program: go run reports exit code 1
	// and prints the program's own "exit status N" line on stderr.
	env.do("POST", "/api/chapters/01/run", map[string]string{"action": "run", "args": "fail"}, &started)
	done = env.waitRun("01", started.Run.ID, 30*time.Second)
	if done.Status != runner.StatusFailed || done.ExitCode != 1 {
		t.Errorf("fail run: status=%q exit=%d", done.Status, done.ExitCode)
	}
	if out := env.runMgr.Output("01"); !strings.Contains(out, "intentional failure") || !strings.Contains(out, "exit status 3") {
		t.Errorf("stderr not captured: %q", out)
	}

	// 3. Output cap: flooding program is truncated at ~1 MB and still ends normally.
	env.do("POST", "/api/chapters/01/run", map[string]string{"action": "run", "args": "flood"}, &started)
	done = env.waitRun("01", started.Run.ID, 60*time.Second)
	if done.Status != runner.StatusSuccess || !done.Truncated {
		t.Errorf("flood run: status=%q truncated=%v", done.Status, done.Truncated)
	}
	if n := len(env.runMgr.Output("01")); n > 1100*1024 {
		t.Errorf("captured output not capped: %d bytes", n)
	}

	// 4. Stop kills the process tree quickly.
	env.do("POST", "/api/chapters/01/run", map[string]string{"action": "run", "args": "sleep"}, &started)
	time.Sleep(1800 * time.Millisecond) // let go run compile and start the program
	if code := env.do("POST", "/api/chapters/01/stop", map[string]string{}, nil); code != 200 {
		t.Fatalf("stop = %d", code)
	}
	done = env.waitRun("01", started.Run.ID, 15*time.Second)
	if done.Status != runner.StatusStopped {
		t.Errorf("stopped run status = %q (exit %d)", done.Status, done.ExitCode)
	}

	// 5. Tests and vet.
	env.do("POST", "/api/chapters/01/run", map[string]string{"action": "test", "args": ""}, &started)
	done = env.waitRun("01", started.Run.ID, 60*time.Second)
	if done.Status != runner.StatusSuccess || !strings.Contains(env.runMgr.Output("01"), "PASS") && !strings.Contains(env.runMgr.Output("01"), "ok") {
		t.Errorf("test run: %+v\n%s", done, env.runMgr.Output("01"))
	}
	env.do("POST", "/api/chapters/01/run", map[string]string{"action": "vet", "args": ""}, &started)
	done = env.waitRun("01", started.Run.ID, 60*time.Second)
	if done.Status != runner.StatusSuccess {
		t.Errorf("vet run: %+v\n%s", done, env.runMgr.Output("01"))
	}
	// Unknown action and malformed args are rejected as client errors.
	if code := env.do("POST", "/api/chapters/01/run", map[string]string{"action": "rm -rf"}, nil); code != 400 {
		t.Errorf("unknown action = %d, want 400", code)
	}
	if code := env.do("POST", "/api/chapters/01/run", map[string]string{"action": "run", "args": `"unterminated`}, nil); code != 400 {
		t.Errorf("bad args = %d, want 400", code)
	}
}

func TestSnippetRun(t *testing.T) {
	env := newTestEnv(t)
	var res runner.SnippetResult
	code := env.do("POST", "/api/snippets/run", map[string]string{"code": "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"snippet ✅ ok\") }\n"}, &res)
	if code != 200 || !res.OK || !strings.Contains(res.Output, "snippet ✅ ok") {
		t.Fatalf("snippet run = %d %+v", code, res)
	}
	// Compile error is reported with compiler text, not a server failure.
	env.do("POST", "/api/snippets/run", map[string]string{"code": "package main\nfunc main() { undefined() }\n"}, &res)
	if res.OK || res.ExitCode == 0 || !strings.Contains(res.Output, "undefined") {
		t.Errorf("bad snippet = %+v", res)
	}
	// Snippets live in throwaway directories that are removed after running.
	entries, _ := os.ReadDir(filepath.Join(env.data, "snippets"))
	if len(entries) != 0 {
		t.Errorf("snippet temp dirs not cleaned: %v", entries)
	}
	// Empty code is rejected quickly.
	env.do("POST", "/api/snippets/run", map[string]string{"code": "  "}, &res)
	if res.OK || res.Error == "" {
		t.Errorf("empty snippet = %+v", res)
	}
}

func TestProgressEndpoints(t *testing.T) {
	env := newTestEnv(t)
	var p struct {
		Completed []string `json:"completed"`
	}
	env.do("GET", "/api/progress", nil, &p)
	if len(p.Completed) != 0 {
		t.Fatalf("initial progress = %v", p.Completed)
	}
	env.do("PUT", "/api/progress/01", map[string]bool{"done": true}, &p)
	if len(p.Completed) != 1 || p.Completed[0] != "01" {
		t.Fatalf("progress after set = %v", p.Completed)
	}
	if code := env.do("PUT", "/api/progress/99", map[string]bool{"done": true}, nil); code != 404 {
		t.Errorf("unknown chapter progress = %d, want 404", code)
	}
	env.do("PUT", "/api/progress/01", map[string]bool{"done": false}, &p)
	if len(p.Completed) != 0 {
		t.Fatalf("progress after unset = %v", p.Completed)
	}
}

// TestDebuggerSession drives a real Delve session through the HTTP API:
// build, stop at a breakpoint, inspect locals/stack, step, and run to exit.
func TestDebuggerSession(t *testing.T) {
	env := newTestEnv(t)
	if !env.dbg.Available() {
		t.Skip("dlv binary not installed: " + env.dbg.Missing())
	}
	// Breakpoint on the `return a + b` line of add(): line 10 of the test file.
	// (1 package, 2 blank, 3-7 import block, 8 blank, 9 func add, 10 return.)
	const bpLine = 10
	var started struct {
		Debug debugger.Snapshot `json:"debug"`
	}
	code := env.do("POST", "/api/chapters/01/debug/start", map[string]any{
		"file": "main.go", "lines": []int{bpLine}, "breakpoints": map[string][]int{"main.go": {bpLine}},
	}, &started)
	if code != 202 {
		t.Fatalf("debug start = %d", code)
	}
	deadline := time.Now().Add(60 * time.Second)
	var snap debugger.Snapshot
	for time.Now().Before(deadline) {
		env.do("GET", "/api/chapters/01/debug", nil, &struct {
			Debug *debugger.Snapshot `json:"debug"`
		}{Debug: &snap})
		if snap.Status == "stopped" || snap.Status == "error" || snap.Status == "exited" {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if snap.Status != "stopped" || snap.StopReason != "breakpoint" {
		t.Fatalf("debugger did not stop at breakpoint: %+v", snap)
	}
	if len(snap.Frames) == 0 || snap.Frames[0].Name != "main.add" || !snap.Frames[0].IsUser || snap.Frames[0].File != "main.go" {
		t.Fatalf("top frame = %+v", snap.Frames)
	}
	if snap.Frames[0].Line != bpLine {
		t.Errorf("paused at line %d, want %d", snap.Frames[0].Line, bpLine)
	}
	// Inside add(a, b), a and b should be visible.
	found := map[string]bool{}
	for _, v := range snap.Locals {
		found[v.Name] = true
	}
	if !found["a"] || !found["b"] {
		t.Errorf("locals missing a/b: %+v", snap.Locals)
	}
	// Step out of add back into main.
	if code := env.do("POST", "/api/chapters/01/debug/command", map[string]string{"command": "stepOut"}, nil); code != 200 {
		t.Fatalf("stepOut = %d", code)
	}
	changed := false
	for i := 0; i < 100; i++ {
		env.do("GET", "/api/chapters/01/debug", nil, &struct {
			Debug *debugger.Snapshot `json:"debug"`
		}{Debug: &snap})
		if snap.Status == "stopped" && len(snap.Frames) > 0 && snap.Frames[0].Name == "main.main" {
			changed = true
			break
		}
		time.Sleep(60 * time.Millisecond)
	}
	if !changed {
		t.Fatalf("stepOut did not return to main.main: %+v", snap)
	}
	// Continue to completion.
	if code := env.do("POST", "/api/chapters/01/debug/command", map[string]string{"command": "continue"}, nil); code != 200 {
		t.Fatalf("continue = %d", code)
	}
	exited := false
	for i := 0; i < 200; i++ {
		env.do("GET", "/api/chapters/01/debug", nil, &struct {
			Debug *debugger.Snapshot `json:"debug"`
		}{Debug: &snap})
		if snap.Status == "exited" {
			exited = true
			break
		}
		time.Sleep(60 * time.Millisecond)
	}
	if !exited || snap.ExitCode == nil || *snap.ExitCode != 0 {
		t.Fatalf("debuggee did not exit cleanly: %+v", snap)
	}
	// Stop closes the session.
	if code := env.do("POST", "/api/chapters/01/debug/stop", map[string]string{}, nil); code != 200 {
		t.Fatalf("debug stop = %d", code)
	}
	env.do("GET", "/api/chapters/01/debug", nil, &struct {
		Debug *debugger.Snapshot `json:"debug"`
	}{Debug: &snap})
	if snap.Active {
		t.Errorf("debug snapshot still active after stop: %+v", snap)
	}
	// The instrumented binary is removed from the workspace copy after stop.
	dir, _ := env.ws.Dir("01")
	deadline = time.Now().Add(6 * time.Second)
	cleaned := false
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(dir)
		leftover := false
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), debugger.BinaryPrefix) {
				leftover = true
			}
		}
		if !leftover {
			cleaned = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !cleaned {
		t.Errorf("debug binary was not cleaned up from %s", dir)
	}
	// Original sources are untouched by debugging.
	orig, _ := os.ReadFile(filepath.Join(env.root, "01-试验", "01-Hello", "main.go"))
	if !strings.Contains(string(orig), "the answer is") {
		t.Errorf("tutorial source changed during debugging")
	}
}

var _ = fmt.Sprintf
