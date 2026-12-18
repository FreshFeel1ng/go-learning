// Package server exposes the web app's HTTP API, static assets and the SSE
// event stream. It binds to localhost only: the API can run code.
package server

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golearnapp/internal/catalog"
	"golearnapp/internal/debugger"
	"golearnapp/internal/progress"
	"golearnapp/internal/runner"
	"golearnapp/internal/workspace"
)

//go:embed all:web_dist
var embedded embed.FS

// Options configures a Server.
type Options struct {
	Course    *catalog.Course
	Workspace *workspace.Manager
	Runner    *runner.Manager
	Debugger  *debugger.Manager
	Progress  *progress.Store
	StaticDir string // serve live files from disk (development); empty = embedded
	GoVersion string
	GoRoot    string
	Dev       bool
}

// Server holds the long-lived state shared by handlers.
type Server struct {
	opts Options
	mux  *http.ServeMux
	hub  *hub
}

// New wires routes. Call Serve to start listening.
func New(opts Options) *Server {
	s := &Server{opts: opts, mux: http.NewServeMux(), hub: newHub()}
	s.wireDebugger()
	s.routes()
	return s
}

// wireDebugger forwards debugger events to the SSE hub. Tests that inject a
// debugger after construction call this to get the same wiring.
func (s *Server) wireDebugger() {
	if s.opts.Debugger != nil {
		s.opts.Debugger.SetEmit(func(chapter, event string, payload any) {
			s.hub.publish(chapter, event, payload)
		})
	}
}

// Handler returns the root handler.
func (s *Server) Handler() http.Handler {
	return securityHeaders(s.mux)
}

// Close releases resources held by open connections.
func (s *Server) Close() {
	s.hub.closeAll()
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("GET /api/course", s.handleCourse)
	m.HandleFunc("GET /api/chapters/{id}/lecture", s.handleLecture)
	m.HandleFunc("GET /api/chapters/{id}/files", s.handleFiles)
	m.HandleFunc("PUT /api/chapters/{id}/files/{name...}", s.handlePutFile)
	m.HandleFunc("POST /api/chapters/{id}/reset", s.handleReset)
	m.HandleFunc("POST /api/chapters/{id}/format", s.handleFormat)
	m.HandleFunc("POST /api/chapters/{id}/run", s.handleRun)
	m.HandleFunc("POST /api/chapters/{id}/stop", s.handleStop)
	m.HandleFunc("GET /api/chapters/{id}/debug", s.handleDebugGet)
	m.HandleFunc("POST /api/chapters/{id}/debug/start", s.handleDebugStart)
	m.HandleFunc("POST /api/chapters/{id}/debug/stop", s.handleDebugStop)
	m.HandleFunc("PUT /api/chapters/{id}/debug/breakpoints", s.handleDebugBreakpoints)
	m.HandleFunc("POST /api/chapters/{id}/debug/command", s.handleDebugCommand)
	m.HandleFunc("POST /api/chapters/{id}/debug/variables", s.handleDebugVariables)
	m.HandleFunc("GET /api/chapters/{id}/events", s.handleEvents)
	m.HandleFunc("GET /api/chapters/{id}/run/output", s.handleRunOutput)
	m.HandleFunc("GET /api/chapters/{id}/run", s.handleRunGet)
	m.HandleFunc("GET /api/progress", s.handleProgress)
	m.HandleFunc("PUT /api/progress/{id}", s.handleProgressSet)
	m.HandleFunc("POST /api/snippets/run", s.handleSnippetRun)

	m.Handle("GET /", http.HandlerFunc(s.handleStatic))
}

// --- helpers ---------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(ct, "application/json") {
		return errors.New("请求体必须是 JSON")
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<20))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("请求格式错误: %w", err)
	}
	return nil
}

func (s *Server) chapter(w http.ResponseWriter, r *http.Request) (catalog.Chapter, bool) {
	id := r.PathValue("id")
	ch, ok := s.opts.Course.Find(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "没有这个章节: "+id)
		return catalog.Chapter{}, false
	}
	return ch, true
}

// --- handlers --------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbg := map[string]any{"available": false}
	if s.opts.Debugger != nil {
		dbg["available"] = s.opts.Debugger.Available()
		if !s.opts.Debugger.Available() {
			dbg["message"] = s.opts.Debugger.Missing()
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "goVersion": s.opts.GoVersion, "goRoot": s.opts.GoRoot, "goBin": s.opts.Runner.GoBin(), "debug": dbg,
	})
}

func (s *Server) handleCourse(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"parts": s.opts.Course.Parts,
		"root":  s.opts.Course.Root,
	})
}

func (s *Server) handleLecture(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	md, err := s.opts.Course.ReadLecture(ch.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取讲义失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": ch.ID, "markdown": md})
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	files, err := s.opts.Workspace.List(ch.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handlePutFile(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.opts.Workspace.Write(ch.ID, r.PathValue("name"), body.Content); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	s.stopEverything(ch.ID)
	if err := s.opts.Workspace.Reset(ch.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	files, err := s.opts.Workspace.List(ch.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) stopEverything(id string) {
	s.opts.Runner.Stop(id)
	if s.opts.Debugger != nil {
		s.opts.Debugger.Stop(id)
	}
}

func (s *Server) handleFormat(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	if s.opts.Debugger != nil {
		// Formatting changes the source under the debug build; end the session first.
		s.opts.Debugger.Stop(ch.ID)
	}
	changed, err := s.opts.Runner.Format(ch.ID)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	files, err := s.opts.Workspace.List(ch.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": changed, "files": files})
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	var body struct {
		Action string `json:"action"`
		Args   string `json:"args"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var kind runner.Kind
	switch body.Action {
	case "run", "test", "vet":
		kind = runner.Kind(body.Action)
	default:
		writeErr(w, http.StatusBadRequest, "action 只能是 run、test 或 vet")
		return
	}
	if s.opts.Debugger != nil {
		// Don't let a program edited-and-run collide with a paused debuggee.
		s.opts.Debugger.Stop(ch.ID)
	}
	args, err := runner.SplitArgs(body.Args)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if kind == runner.KindRun && ch.HasTests && len(args) == 0 {
		// A chapter with tests may still have a demo main (ch10, ch17-19 all do).
	}
	run, err := s.opts.Runner.Start(ch.ID, kind, args)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	s.opts.Runner.Stop(ch.ID)
	if s.opts.Debugger != nil {
		s.opts.Debugger.Stop(ch.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDebugStart(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	if s.opts.Debugger == nil {
		writeErr(w, http.StatusServiceUnavailable, "调试功能未启用")
		return
	}
	var body struct {
		File        string           `json:"file"`
		Lines       []int            `json:"lines"`
		Breakpoints map[string][]int `json:"breakpoints"`
		Args        string           `json:"args"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	args, err := runner.SplitArgs(body.Args)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// A normal run and a debug session must not fight over the same source copy.
	s.opts.Runner.Stop(ch.ID)
	snap, err := s.opts.Debugger.Start(debugger.Options{Chapter: ch.ID, File: body.File, Lines: body.Lines, Files: body.Breakpoints, Args: args})
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"debug": snap})
}

func (s *Server) handleDebugGet(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	if s.opts.Debugger == nil {
		writeJSON(w, http.StatusOK, map[string]any{"debug": debugger.Snapshot{Active: false}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"debug": s.opts.Debugger.Snapshot(ch.ID)})
}

func (s *Server) handleDebugStop(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	if s.opts.Debugger != nil {
		s.opts.Debugger.Stop(ch.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDebugBreakpoints(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	if s.opts.Debugger == nil {
		writeErr(w, http.StatusServiceUnavailable, "调试功能未启用")
		return
	}
	var body struct {
		File  string `json:"file"`
		Lines []int  `json:"lines"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	report, err := s.opts.Debugger.SetBreakpoints(ch.ID, body.File, body.Lines)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleDebugCommand(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	if s.opts.Debugger == nil {
		writeErr(w, http.StatusServiceUnavailable, "调试功能未启用")
		return
	}
	var body struct {
		Command string `json:"command"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.opts.Debugger.Command(ch.ID, body.Command); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDebugVariables(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	if s.opts.Debugger == nil {
		writeErr(w, http.StatusServiceUnavailable, "调试功能未启用")
		return
	}
	var body struct {
		Ref int `json:"ref"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	vars, err := s.opts.Debugger.Variables(ch.ID, body.Ref)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"variables": vars})
}

func (s *Server) handleRunGet(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	snap, ok := s.opts.Runner.Snapshot(ch.ID)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"run": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": snap})
}

func (s *Server) handleRunOutput(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	snap, ok := s.opts.Runner.Snapshot(ch.ID)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"run": nil, "output": ""})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": snap, "output": s.opts.Runner.Output(ch.ID)})
}

func (s *Server) handleProgress(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"completed": s.opts.Progress.List()})
}

func (s *Server) handleProgressSet(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	var body struct {
		Done bool `json:"done"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.opts.Progress.Set(ch.ID, body.Done); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存进度失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"completed": s.opts.Progress.List()})
}

// handleSnippetRun compiles and runs a complete Go program taken from a
// lecture code block in an isolated temporary module.
func (s *Server) handleSnippetRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	result := s.opts.Runner.RunSnippet(r.Context(), body.Code)
	writeJSON(w, http.StatusOK, result)
}

// --- SSE -------------------------------------------------------------------

type hub struct {
	mu          sync.Mutex
	subscribers map[string]map[chan sseEvent]struct{}
	closed      bool
}

type sseEvent struct {
	Event   string
	Payload any
}

func newHub() *hub {
	return &hub{subscribers: map[string]map[chan sseEvent]struct{}{}}
}

func (h *hub) publish(chapter, event string, payload any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	for ch := range h.subscribers[chapter] {
		select {
		case ch <- sseEvent{event, payload}:
		default:
			// The subscriber is too slow; drop this event. It will refetch
			// snapshots from the REST endpoints when it reconnects.
		}
	}
}

func (h *hub) subscribe(chapter string) chan sseEvent {
	ch := make(chan sseEvent, 256)
	h.mu.Lock()
	defer h.mu.Unlock()
	set, ok := h.subscribers[chapter]
	if !ok {
		set = map[chan sseEvent]struct{}{}
		h.subscribers[chapter] = set
	}
	set[ch] = struct{}{}
	return ch
}

func (h *hub) unsubscribe(chapter string, ch chan sseEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if set, ok := h.subscribers[chapter]; ok {
		delete(set, ch)
		if len(set) == 0 {
			delete(h.subscribers, chapter)
		}
	}
}

func (h *hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for _, set := range h.subscribers {
		for ch := range set {
			close(ch)
		}
	}
	h.subscribers = map[string]map[chan sseEvent]struct{}{}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	ch, ok := s.chapter(w, r)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "服务器不支持流式响应")
		return
	}
	chans := s.hub.subscribe(ch.ID)
	defer s.hub.unsubscribe(ch.ID, chans)

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	send := func(event string, payload any) error {
		if _, err := fmt.Fprintf(w, "event: %s\ndata: ", event); err != nil {
			return err
		}
		if err := enc.Encode(payload); err != nil {
			return err
		}
		if _, err := fmt.Fprint(w, "\n"); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
	// Tell the client it is connected; it will then sync debug state itself.
	if err := send("hello", map[string]any{"chapter": ch.ID}); err != nil {
		return
	}
	// Each connection follows the chapter's newest job on its own: the hub
	// only carries debugger events, while run output is read straight from
	// the runner. Polling every 25ms keeps ordering trivial — the browser
	// always receives the complete output exactly once, in one SSE stream.
	var following string
	offset := 0
	finalSent := false
	pump := func() error {
		cur := s.opts.Runner.RunOf(ch.ID)
		if cur == nil {
			return nil
		}
		id := cur.ID
		if id != following {
			following = id
			offset = 0
			finalSent = false
			// "run:started" always carries a running snapshot, even when the
			// program already finished between ticks: the browser must first
			// echo the command and only then receive output and "run:done".
			// Sending a finished snapshot here would let the UI briefly show
			// the final status before the command line and output arrive.
			snap := cur.Snapshot()
			snap.Status = runner.StatusRunning
			snap.EndedAt = time.Time{}
			snap.DurationMs = 0
			if err := send("run:started", snap); err != nil {
				return err
			}
		}
		if finalSent {
			return nil
		}
		chunk, finished := cur.OutputFrom(offset)
		if len(chunk) > 0 {
			if err := send("run:output", map[string]any{"runId": id, "text": string(chunk)}); err != nil {
				return err
			}
			offset += len(chunk)
		}
		if finished {
			// Pick up any bytes that raced in with the finishing write.
			if extra, _ := cur.OutputFrom(offset); len(extra) > 0 {
				if err := send("run:output", map[string]any{"runId": id, "text": string(extra)}); err != nil {
					return err
				}
				offset += len(extra)
			}
			finalSent = true
			if err := send("run:done", cur.Snapshot()); err != nil {
				return err
			}
		}
		return nil
	}
	poll := time.NewTicker(25 * time.Millisecond)
	defer poll.Stop()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	if err := pump(); err != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-poll.C:
			if err := pump(); err != nil {
				return
			}
		case ev, open := <-chans:
			if !open {
				return
			}
			if err := send(ev.Event, ev.Payload); err != nil {
				return
			}
		}
	}
}

// --- static files ----------------------------------------------------------

func (s *Server) staticFS() (fs.FS, string, error) {
	if s.opts.StaticDir != "" {
		return os.DirFS(s.opts.StaticDir), s.opts.StaticDir, nil
	}
	sub, err := fs.Sub(embedded, "web_dist")
	return sub, "embedded web_dist", err
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	assets, label, err := s.staticFS()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" || p == "index.html" {
		s.serveIndex(w, r, assets, label)
		return
	}
	if strings.Contains(p, "..") || strings.Contains(p, "\\") {
		http.NotFound(w, r)
		return
	}
	f, err := assets.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// The frontend bundle is rebuilt locally; always revalidate so an updated
	// build is picked up on refresh.
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, st.Name(), st.ModTime(), bytes.NewReader(data))
}

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request, assets fs.FS, label string) {
	data, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Sprintf("缺少前端构建产物（%s）。请先在 webapp 目录运行 npm install && npm run build。%v", label, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// Serve runs the HTTP server until ctx is cancelled, then shuts it down.
func (s *Server) Serve(ctx context.Context, addr string, ready func(actual string)) error {
	ln, err := listen(addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errc <- err
	}()
	if ready != nil {
		ready("http://" + ln.Addr().String())
	}
	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return nil
	case err := <-errc:
		return err
	}
}

// WorkspaceDir returns the private copies root, mainly for startup logs.
func WorkspaceDir(dataDir string) string { return filepath.Join(dataDir, "workspaces") }
