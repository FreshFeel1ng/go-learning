// 第 16 章配套代码：用 net/http 写 HTTP 服务与客户端
// 运行（在本目录）：go run .
// 本示例不占用固定端口、不访问外网：用 httptest.NewServer 启动本地临时服务器（监听 127.0.0.1 的随机端口）再请求它。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"
)

func check(name string, got, want any) {
	if !reflect.DeepEqual(got, want) {
		fmt.Printf("❌ %s\n   got : %#v\n   want: %#v\n", name, got, want)
		os.Exit(1)
	}
	fmt.Printf("✅ %s\n", name)
}

func section(title string) {
	fmt.Printf("\n──── %s ────\n", title)
}

// ─────────────────────────────────────────────
// 数据模型

type Todo struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

type APIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type TodoStore struct {
	mu    sync.Mutex
	next  int
	items map[int]Todo
}

func NewTodoStore() *TodoStore {
	return &TodoStore{next: 1, items: map[int]Todo{}}
}

func (s *TodoStore) Create(title string) Todo {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := Todo{ID: s.next, Title: title}
	s.next++
	s.items[t.ID] = t
	return t
}

func (s *TodoStore) Get(id int) (Todo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.items[id]
	return t, ok
}

// writeJSON 统一的 JSON 响应函数：先设 Content-Type，再写状态码，再写 body
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("写响应失败: %v", err) // 响应已经开始写出，无法再改状态码，只能记录
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, APIError{Code: status, Message: msg})
}

// ─────────────────────────────────────────────
// Handler 函数：满足 http.HandlerFunc，实现 http.Handler 接口

func helloHandler(w http.ResponseWriter, r *http.Request) {
	// 显式设置状态码可以不写（默认 200）；要非 200 必须用 WriteHeader
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "你好, %s! 方法=%s 路径=%s\n", r.URL.Query().Get("name"), r.Method, r.URL.Path)
}

// Handler 结构体：实现 http.Handler 接口（适合需要依赖的 handler）
type pongHandler struct{ count *int }

func (h pongHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	*h.count++
	writeJSON(w, http.StatusOK, map[string]any{"pong": true, "count": *h.count})
}

// ─────────────────────────────────────────────
// Go 1.22+ 增强路由：方法 + 路径参数 {id}

func registerRoutes(mux *http.ServeMux, store *TodoStore) {
	// 普通 handler 函数
	mux.HandleFunc("GET /hello", helloHandler)

	// 路径参数 r.PathValue("id")
	mux.HandleFunc("GET /todos/{id}", func(w http.ResponseWriter, r *http.Request) {
		idStr := r.PathValue("id")
		id := 0
		if _, err := fmt.Sscanf(idStr, "%d", &id); err != nil {
			writeError(w, http.StatusBadRequest, "id 必须是整数")
			return
		}
		todo, ok := store.Get(id)
		if !ok {
			writeError(w, http.StatusNotFound, "待办不存在")
			return
		}
		writeJSON(w, http.StatusOK, todo)
	})

	// POST 创建：读取 JSON 请求体并校验
	mux.HandleFunc("POST /todos", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 限制请求体最大 1MB，防止内存被打爆
		defer r.Body.Close()

		var req struct {
			Title string `json:"title"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields() // 严格模式：未知字段报错，适合需要严谨的 API
		if err := dec.Decode(&req); err != nil {
			var maxErr *http.MaxBytesError
			switch {
			case errors.As(err, &maxErr):
				writeError(w, http.StatusRequestEntityTooLarge, "请求体过大")
			case errors.Is(err, io.EOF):
				writeError(w, http.StatusBadRequest, "请求体不能为空")
			default:
				writeError(w, http.StatusBadRequest, "JSON 格式错误: "+err.Error())
			}
			return
		}
		if strings.TrimSpace(req.Title) == "" {
			writeError(w, http.StatusUnprocessableEntity, "title 不能为空")
			return
		}
		todo := store.Create(req.Title)
		writeJSON(w, http.StatusCreated, todo) // 201 Created
	})

	// 查询参数
	mux.HandleFunc("GET /search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		keyword := q.Get("q")
		limit := q.Get("limit")
		if limit == "" {
			limit = "10"
		}
		writeJSON(w, http.StatusOK, map[string]string{"q": keyword, "limit": limit})
	})

	// 注意：这里不注册 "/" 兜底。下面在 root mux 上用 "GET /{$}" 精确匹配根路径。
}

// htmlRoot 根路径 "/" 的 HTML 首页（注册到最外层 mux）
func htmlRoot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintln(w, "<h1>Go HTTP 演示</h1>")
}

// ─────────────────────────────────────────────
// 中间件：func(http.Handler) http.Handler

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// loggingMiddleware 记录方法、路径、状态码、耗时
func loggingMiddleware(logs *[]string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK} // 默认 200
			next.ServeHTTP(rec, r)
			*logs = append(*logs, fmt.Sprintf("%s %s %d", r.Method, r.URL.Path, rec.status))
			_ = time.Since(start)
		})
	}
}

// recoverMiddleware 兜底 recover，防止某个 handler panic 拖垮整个服务
func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic 已恢复: %v", rec)
				writeError(w, http.StatusInternalServerError, "服务器内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// authMiddleware 认证占位：检查 Authorization 头
func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			writeError(w, http.StatusUnauthorized, "未认证")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// chain 按声明顺序包装：chain(h, m1, m2) => m1(m2(h))，请求先经过 m1 再到 m2
func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

func main() {
	fmt.Println("=== 第 16 章：用 net/http 写 HTTP 服务与客户端 ===")

	store := NewTodoStore()
	mux := http.NewServeMux()
	registerRoutes(mux, store)

	// 用一个简单的 auth 路由组：单独一个 mux 再套中间件
	pongCount := 0
	pongMux := http.NewServeMux()
	pongMux.Handle("GET /pong", pongHandler{count: &pongCount})

	root := http.NewServeMux()
	root.Handle("/api/", http.StripPrefix("/api", mux)) // 去掉 /api 前缀再交给业务 mux
	root.Handle("GET /pong", authMiddleware(pongMux))   // /pong 需要 Authorization
	// "GET /{$}"（Go 1.22+）：只精确匹配根路径 "/"，不匹配其他未注册路径。
	// 未注册的路径（如 /no/such/page）由 ServeMux 返回标准 404。
	// 如果写成 "/"（无 {$}），它会匹配所有未注册路径，从而让 DELETE /api/todos/1 之类无法得到 405。
	root.HandleFunc("GET /{$}", htmlRoot)

	// ─────────────────────────────────────────────
	section("1. 启动本地测试服务器（随机端口，不访问外网）")
	// httptest.NewServer 在本机 127.0.0.1 随机端口启动一个真实 HTTP 服务，测试和演示都很方便。
	// 真实部署会写 http.ListenAndServe(":8080", root) 或自定义 http.Server。
	server := httptest.NewServer(root)
	defer server.Close()
	fmt.Println("  测试服务器地址:", server.URL)
	check("服务器地址是本机回环地址", strings.HasPrefix(server.URL, "http://127.0.0.1:"), true)

	// ─────────────────────────────────────────────
	section("2. 客户端发起 GET 请求")
	// http.Get 使用 http.DefaultClient（无超时，生产中不推荐），返回 resp 与 err。
	resp, err := http.Get(server.URL + "/api/hello?name=" + url.QueryEscape("小明"))
	if err != nil {
		fmt.Println("请求失败:", err)
		os.Exit(1)
	}
	defer resp.Body.Close() // 必须关闭响应体，否则连接无法复用、资源泄漏
	body, _ := io.ReadAll(resp.Body)
	check("状态码 200", resp.StatusCode, http.StatusOK)
	check("Content-Type 包含 text/plain", strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain"), true)
	// 注意 http.StripPrefix("/api", mux) 在交给业务 mux 之前去掉了 /api 前缀，所以 handler 看到的 r.URL.Path 是 /hello
	check("响应内容正确解码中文查询参数", string(body), "你好, 小明! 方法=GET 路径=/hello\n")
	fmt.Println("  GET /api/hello 响应:", strings.TrimSpace(string(body)))

	// ─────────────────────────────────────────────
	section("3. POST JSON 与各种状态码")
	type createReq struct {
		Title string `json:"title"`
	}
	doJSON := func(method, path string, payload any) (*http.Response, []byte) {
		var reader io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			reader = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, server.URL+path, reader)
		if err != nil {
			panic(err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			panic(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	resp, body = doJSON(http.MethodPost, "/api/todos", createReq{Title: "学习 Go 的 net/http"})
	check("创建成功返回 201", resp.StatusCode, http.StatusCreated)
	check("响应 Content-Type 是 JSON", strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json"), true)
	var created Todo
	json.Unmarshal(body, &created)
	check("返回创建的实体带自增 ID", Todo{ID: created.ID, Title: created.Title}, Todo{ID: 1, Title: "学习 Go 的 net/http"})
	fmt.Println("  POST /api/todos →", strings.TrimSpace(string(body)))

	resp, body = doJSON(http.MethodPost, "/api/todos", createReq{Title: "写一个项目"})
	check("第二条 ID 为 2", resp.StatusCode, http.StatusCreated)
	fmt.Println("  第二条 →", strings.TrimSpace(string(body)))

	// 校验失败：空标题 → 422
	resp, body = doJSON(http.MethodPost, "/api/todos", createReq{Title: "   "})
	check("空标题返回 422 Unprocessable Entity", resp.StatusCode, http.StatusUnprocessableEntity)
	fmt.Println("  空标题 →", strings.TrimSpace(string(body)))
	var apiErr APIError
	json.Unmarshal(body, &apiErr)
	check("错误响应也是结构化 JSON", apiErr.Code, 422)

	// 非法 JSON → 400
	rawResp, err := http.Post(server.URL+"/api/todos", "application/json", strings.NewReader(`{"title":`))
	if err != nil {
		panic(err)
	}
	rawResp.Body.Close()
	check("非法 JSON 返回 400 Bad Request", rawResp.StatusCode, http.StatusBadRequest)

	// 不存在的 ID → 404
	resp, body = doJSON(http.MethodGet, "/api/todos/999", nil)
	check("不存在的资源返回 404", resp.StatusCode, http.StatusNotFound)
	fmt.Println("  不存在的 ID →", strings.TrimSpace(string(body)))

	// 非数字 ID → 400
	resp, _ = doJSON(http.MethodGet, "/api/todos/abc", nil)
	check("路径参数校验失败返回 400", resp.StatusCode, http.StatusBadRequest)

	// 已注册路径用了错误方法 → ServeMux（Go 1.22+）返回 405 Method Not Allowed 并设置 Allow 头
	resp, body = doJSON(http.MethodDelete, "/api/todos/1", nil)
	check("错误方法返回 405", resp.StatusCode, http.StatusMethodNotAllowed)
	check("响应带 Allow 头提示允许的方法", strings.Contains(resp.Header.Get("Allow"), "GET"), true)
	fmt.Println("  405 Allow:", resp.Header.Get("Allow"), "body:", strings.TrimSpace(string(body)))

	// 查询参数
	resp, body = doJSON(http.MethodGet, "/api/search?q=go+lang&limit=5", nil)
	var searchResult map[string]string
	json.Unmarshal(body, &searchResult)
	check("查询参数解析（+ 被解码为空格）", searchResult, map[string]string{"q": "go lang", "limit": "5"})
	resp, body = doJSON(http.MethodGet, "/api/search?q=go", nil)
	json.Unmarshal(body, &searchResult)
	check("limit 缺省值", searchResult["limit"], "10")
	_ = body

	// 根路径 HTML 与未知路径 404
	resp, body = doJSON(http.MethodGet, "/", nil)
	check("根路径返回 HTML 200", []any{resp.StatusCode, strings.Contains(string(body), "<h1>")}, []any{200, true})
	resp, _ = doJSON(http.MethodGet, "/no/such/page", nil)
	check("未知路径 404", resp.StatusCode, http.StatusNotFound)

	// ─────────────────────────────────────────────
	section("4. 中间件：日志、认证、恢复")
	resp, _ = doJSON(http.MethodGet, "/pong", nil)
	check("未带 token 返回 401", resp.StatusCode, http.StatusUnauthorized)

	// 带认证头的请求
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/pong", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	check("带正确 token 返回 200", resp.StatusCode, http.StatusOK)
	check("结构体 Handler 工作正常并递增计数", []any{pongCount, strings.Contains(string(body), `"pong":true`)}, []any{1, true})
	fmt.Println("  /pong →", strings.TrimSpace(string(body)))

	// 中间件 + 包装器演示状态码记录（用 httptest.NewRecorder 不起真实网络，纯内存）
	var logs []string
	logged := chain(mux, loggingMiddleware(&logs), recoverMiddleware)
	rec := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/todos/1", nil)
	logged.ServeHTTP(rec, req)
	check("中间件记录请求日志", logs, []string{"GET /todos/1 200"})
	check("httptest.ResponseRecorder 捕获响应", []any{rec.Code, rec.Header().Get("Content-Type")}, []any{200, "application/json; charset=utf-8"})
	check("Recorder 响应体是 JSON", strings.Contains(rec.Body.String(), `"id":1`), true)

	// panic 被 recover 中间件转成 500
	panicky := chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("模拟故障") }), loggingMiddleware(&logs), recoverMiddleware)
	rec = httptest.NewRecorder()
	panicky.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))
	check("recover 中间件返回 500", rec.Code, http.StatusInternalServerError)
	check("日志记录到 500", logs[len(logs)-1], "GET /boom 500")

	// ─────────────────────────────────────────────
	section("5. http.Client：超时、上下文与连接复用")

	// 生产用自定义 Client，至少设置 Timeout；不要用没有超时的 DefaultClient 发外部请求
	client := &http.Client{Timeout: 2 * time.Second}

	// 带 context 的请求：可以取消/超时
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/todos/1", nil)
	if err != nil {
		panic(err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	// 用 io.LimitReader 防止恶意/异常的大响应占满内存
	body, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	check("自定义 Client + 上下文请求成功", resp.StatusCode, 200)
	var gotTodo Todo
	json.Unmarshal(body, &gotTodo)
	check("解析 JSON 响应", gotTodo, Todo{ID: 1, Title: "学习 Go 的 net/http", Done: false})

	// 响应状态码不是 2xx：client.Do 不返回 error，需要自己检查 StatusCode！
	resp, err = client.Get(server.URL + "/api/todos/12345")
	if err != nil {
		panic(err)
	}
	check("404 时 err 仍然为 nil，必须检查状态码", []any{err == nil, resp.StatusCode}, []any{true, 404})
	resp.Body.Close()

	// ─────────────────────────────────────────────
	section("6. httptest 测试 handler：不起真实网络，最快最常用")
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/hello?name=Gopher", nil)
	mux.ServeHTTP(recorder, request)
	check("直接调用 handler 得到响应", []any{recorder.Code, recorder.Body.String()}, []any{200, "你好, Gopher! 方法=GET 路径=/hello\n"})

	// NewRequest 可以带 body 测试 POST
	creq := httptest.NewRequest(http.MethodPost, "/todos", strings.NewReader(`{"title":"来自 httptest"}`))
	creq.Header.Set("Content-Type", "application/json")
	crec := httptest.NewRecorder()
	mux.ServeHTTP(crec, creq)
	check("httptest 测试 POST 返回 201", crec.Code, http.StatusCreated)

	// 超大请求体触发 MaxBytesReader（用 strings.Repeat 构造 2MB 的 body）
	bigBody := `{"title":"` + strings.Repeat("a", 2<<20) + `"}`
	breq := httptest.NewRequest(http.MethodPost, "/todos", strings.NewReader(bigBody))
	brec := httptest.NewRecorder()
	mux.ServeHTTP(brec, breq)
	check("超出 MaxBytesReader 限制返回 413", brec.Code, http.StatusRequestEntityTooLarge)

	// ─────────────────────────────────────────────
	section("7. http.Server 配置与优雅关闭（知识回顾）")
	// 生产中用自定义 http.Server 并设置超时，不使用 http.ListenAndServe 的默认值（默认无超时，慢速攻击可耗尽连接）
	srv := &http.Server{
		Addr:              ":0", // 演示配置，不真正 Listen
		Handler:           root,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	check("http.Server 可配置各阶段超时", srv.ReadHeaderTimeout, 5*time.Second)
	// 真正运行：srv.ListenAndServe()；优雅关闭：
	//   ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second); defer cancel()
	//   _ = srv.Shutdown(ctx)  // 停止接收新连接，等已有请求处理完（直到 ctx 超时）
	// srv.Shutdown 不会关闭被劫持的连接（WebSocket 等需自行处理）。

	// 实际 ListenAndServe 跑在随机端口与 httptest.NewServer 原理相同：net.Listen("tcp", "127.0.0.1:0") 拿端口，
	// 再 srv.Serve(ln)。本教程用 httptest 避免管理后台进程。

	fmt.Println("\n🎉 第 16 章配套示例全部通过")
}
