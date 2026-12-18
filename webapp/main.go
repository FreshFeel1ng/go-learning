// Command golearn-web is a small local web app for learning Go:
// read each chapter while editing, formatting, running, testing and debugging
// the chapter's code copy side by side.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golearnapp/internal/catalog"
	"golearnapp/internal/debugger"
	"golearnapp/internal/progress"
	"golearnapp/internal/runner"
	"golearnapp/internal/server"
	"golearnapp/internal/workspace"
)

const (
	defaultGoRoot   = `D:\xjh\go\go`
	defaultAddr     = "127.0.0.1:4780"
	envDataDir      = "GOLEARN_DATA"
	envGoRoot       = "GOLEARN_GOROOT"
	appDisplayTitle = "GoLearn · Go 互动学习"
)

func main() {
	log.SetFlags(log.Ltime)
	log.SetPrefix("[golearn] ")
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "启动失败:", err)
		os.Exit(1)
	}
}

func run() error {
	exeDir := executableDir()
	flagAddr := flag.String("addr", defaultAddr, "HTTP 监听地址（只建议绑定 127.0.0.1）")
	flagRoot := flag.String("root", "", "教程根目录（包含 01-Go基础 等目录）；默认自动向上查找")
	flagGoRoot := flag.String("goroot", "", "Go 安装目录（包含 bin\\go.exe）；默认取 GOLEARN_GOROOT 或 "+defaultGoRoot)
	flagDlv := flag.String("dlv", "", "Delve 调试器路径（默认 tools\\bin\\dlv.exe 或 PATH 中的 dlv）")
	flagData := flag.String("data", "", "数据目录（工作区副本、学习进度）；默认 %LOCALAPPDATA%\\GoLearn")
	flagStatic := flag.String("static", "", "从磁盘目录提供前端静态文件（开发用）；默认使用内置前端")
	flagOpen := flag.Bool("open", false, "启动后打开默认浏览器")
	flag.Parse()

	root := firstNonEmpty(*flagRoot, os.Getenv("GOLEARN_ROOT"))
	if root == "" {
		root = findCourseRoot(exeDir)
	}
	if root == "" {
		return errors.New("找不到教程目录（期望里面有 01-Go基础、02-Go进阶 等文件夹）。请用 -root 指定 golearning 根目录。")
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	course, err := catalog.Discover(root)
	if err != nil {
		return err
	}

	goRoot := firstNonEmpty(*flagGoRoot, os.Getenv(envGoRoot))
	if goRoot == "" {
		if st, err := os.Stat(filepath.Join(defaultGoRoot, "bin", goExeName())); err == nil && !st.IsDir() {
			goRoot = defaultGoRoot
		}
	}

	dataDir := firstNonEmpty(*flagData, os.Getenv(envDataDir))
	if dataDir == "" {
		dataDir = defaultDataDir()
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("无法创建数据目录 %s: %w", dataDir, err)
	}

	sources := map[string]string{}
	for _, ch := range course.Chapters {
		sources[ch.ID] = ch.CodeDir
	}
	ws, err := workspace.New(dataDir, sources)
	if err != nil {
		return err
	}
	runMgr, err := runner.NewManager(goRoot, dataDir, ws)
	if err != nil {
		return err
	}
	if goRoot == "" {
		goRoot = filepath.Dir(filepath.Dir(runMgr.GoBin()))
	}
	prog, err := progress.Open(dataDir)
	if err != nil {
		return fmt.Errorf("无法读取学习进度: %w", err)
	}

	dbg := debugger.New(ws, runMgr.GoBin(), *flagDlv, dataDir, runMgr.Env())
	staticDir := *flagStatic
	if staticDir != "" {
		if abs, err := filepath.Abs(staticDir); err == nil {
			staticDir = abs
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	srv := server.New(server.Options{
		Course:    course,
		Workspace: ws,
		Runner:    runMgr,
		Debugger:  dbg,
		Progress:  prog,
		StaticDir: staticDir,
		GoVersion: runMgr.GoVersion(ctx),
		GoRoot:    goRoot,
	})

	// Run a real HTTP server; ready is invoked once the listener is bound.
	serveErr := make(chan error, 1)
	var actualURL string
	readyCh := make(chan string, 1)
	go func() {
		serveErr <- srv.Serve(ctx, *flagAddr, func(u string) { readyCh <- u })
	}()

	var url string
	select {
	case url = <-readyCh:
		actualURL = url
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		return nil
	}

	printBanner(course, runMgr, dbg, dataDir, actualURL, staticDir == "")
	if *flagOpen {
		go openBrowser(actualURL)
	}

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		fmt.Println("\n正在关闭：停止运行中的程序和调试会话…")
	}
	// Stop children first so no orphaned go.exe / dlv.exe survives shutdown.
	runMgr.StopAll()
	dbg.StopAll()
	srv.Close()
	select {
	case <-serveErr:
	case <-time.After(3 * time.Second):
	}
	return nil
}

func printBanner(course *catalog.Course, runMgr *runner.Manager, dbg *debugger.Manager, dataDir, url string, embeddedUI bool) {
	fmt.Println("┌──────────────────────────────────────────────────────────────┐")
	fmt.Printf("  %s\n", appDisplayTitle)
	fmt.Println("└──────────────────────────────────────────────────────────────┘")
	fmt.Printf("  本地地址   %s\n", url)
	fmt.Printf("  Go 版本    %s\n", runMgr.GoVersion(context.Background()))
	if dbg.Available() {
		fmt.Println("  调试器     Delve 已就绪（断点 / 单步 / 变量）")
	} else {
		fmt.Println("  调试器     不可用：" + dbg.Missing())
	}
	fmt.Printf("  教程       %s（%d 个分组，%d 章）\n", course.Root, len(course.Parts), len(course.Chapters))
	fmt.Printf("  你的副本   %s\n", filepath.Join(dataDir, "workspaces"))
	if !embeddedUI {
		fmt.Println("  前端       从磁盘静态目录提供（开发模式）")
	}
	fmt.Println()
	fmt.Println("  在浏览器打开上面的地址即可开始学习。按 Ctrl+C 停止服务。")
	fmt.Println("  说明：每个章节的代码编辑都在你的私有副本里，原始教程文件不会被修改。")
	fmt.Println()
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	dir := filepath.Dir(exe)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return dir
}

// findCourseRoot walks upward from the executable directory (and the current
// directory) looking for a folder that contains the tutorial's first part.
func findCourseRoot(start string) string {
	var bases []string
	if start != "" {
		bases = append(bases, start)
	}
	if wd, err := os.Getwd(); err == nil {
		bases = append(bases, wd)
	}
	for _, base := range bases {
		dir := base
		for i := 0; i < 5; i++ {
			if looksLikeCourse(dir) {
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return ""
}

func looksLikeCourse(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	hasPart, hasChapter := false, false
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "01-Go基础") {
			hasPart = true
		}
	}
	if !hasPart {
		return false
	}
	children, err := os.ReadDir(filepath.Join(dir, "01-Go基础"))
	if err != nil {
		return false
	}
	for _, c := range children {
		if c.IsDir() && strings.HasPrefix(c.Name(), "01-") {
			hasChapter = true
		}
	}
	return hasChapter
}

func defaultDataDir() string {
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			return filepath.Join(local, "GoLearn")
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".golearn")
	}
	return filepath.Join(os.TempDir(), "golearn-data")
}

func goExeName() string {
	if runtime.GOOS == "windows" {
		return "go.exe"
	}
	return "go"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func openBrowser(url string) {
	time.Sleep(350 * time.Millisecond)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
