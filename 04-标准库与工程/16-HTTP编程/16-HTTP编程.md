# 第 16 章　用 net/http 写 HTTP 服务与客户端

> 配套代码：[`main.go`](main.go)
> 运行（在本目录）：`go run .`
> 运行（在项目根目录）：`go run ./04-标准库与工程/16-HTTP编程`
> 说明：示例用 `httptest.NewServer` 在 `127.0.0.1` 的随机端口启动临时服务器，不占用固定端口、不访问外网，运行结束自动关闭。

---

## 16.1 HTTP 回顾

一次 HTTP 交互：客户端发**请求**（方法、URL、头部、可选 body），服务器返回**响应**（状态码、头部、body）。

- 方法：`GET` 查、`POST` 创建/提交、`PUT` 整体替换、`PATCH` 局部更新、`DELETE` 删除。
- 状态码：1xx 信息；2xx 成功（200 OK、201 Created、204 No Content）；3xx 重定向；4xx 客户端错误（400 参数错、401 未认证、403 无权、404 不存在、405 方法不允许、409 冲突、413 太大、422 语义校验失败、429 限流）；5xx 服务端错误（500、503）。
- 头部：`Content-Type`（`application/json; charset=utf-8`、`text/html; charset=utf-8`）、`Content-Length`、`Authorization`、`Accept`、`Set-Cookie` 等。
- Body：JSON 是 API 最常用格式。

`net/http` 是标准库自带的 HTTP 客户端与服务器实现，生产可用（Go 1.22+ 的路由增强后更是够用），不需要框架即可写 API。

---

## 16.2 Handler 与 ServeMux

### 核心接口

```go
type Handler interface {
    ServeHTTP(ResponseWriter, *Request)
}
```

任何实现了 `ServeHTTP` 的类型都是处理器。函数适配器：

```go
type HandlerFunc func(w http.ResponseWriter, r *http.Request)
func (f HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) { f(w, r) }
```

所以 `func(w http.ResponseWriter, r *http.Request)` 签名的普通函数可以通过 `http.HandlerFunc(fn)` 变成 `Handler`；`mux.HandleFunc(pattern, fn)` 内部做了这个转换。需要携带依赖（store、logger）的处理器通常定义成结构体类型并实现 `ServeHTTP`（示例 `pongHandler`）。

### ServeMux：路由多路复用器

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /hello", helloHandler)           // Go 1.22+ 方法 + 路径
mux.HandleFunc("GET /todos/{id}", getTodo)           // 路径参数
mux.Handle("/api/", http.StripPrefix("/api", api))   // 子树挂载
mux.Handle("GET /pong", myHandlerStruct)             // Handler 接口
http.ListenAndServe(":8080", mux)                    // 或自定义 http.Server{Handler: mux}
```

**Go 1.22 增强路由（重点）**：

| 模式 | 匹配 |
| --- | --- |
| `"GET /todos/{id}"` | 方法 GET，路径 /todos/123；`r.PathValue("id")` 得 `"123"` |
| `"GET /files/{path...}"` | 剩余部分通配（含斜杠） |
| `"POST /todos/{$}"` | `{$}` 表示路径精确结束 |
| `"GET /static/"` | 以 /static/ 开头的子树（旧的尾斜杠语义） |
| `"/"` | **匹配所有路径**（最低优先级兜底） |
| `"example.com/foo"` | 按 Host 匹配（了解） |

- **冲突检测**：两个模式语义重叠且都不更具体时，注册直接 **panic**（例如 `GET /todos/{id}` 和 `GET /todos/me`？后者更具体，不冲突；而两个都叫 `/{a}` 与 `/{b}` 冲突）。启动时暴露问题。
- **优先级**：更具体的模式胜出（字面量段 > 通配段，方法限定 > 无限定）。
- **方法不匹配返回 405** 并带 `Allow` 头——前提是没有被更宽的模式抢走，例如不要注册无方法的 `"/"` 捕获一切，否则 `DELETE /todos/1` 会进入你的兜底而不是 405。
- 路径参数 `r.PathValue("id")` **总是字符串**，需要自己解析校验并返回 400。`r.SetPathValue` 可修改（中间件用）。
- 模式首字母大写的使用不规范会被视为 Host 模式，方法名必须大写。
- 重定向：注册 `"/foo/"` 时请求 `/foo` 会 301 到 `/foo/`（ServeMux 的清理行为）。

⚠️ 老版本 Go（<1.22）不支持方法和 `{id}`，只能用 `"/todos/"` + 自己 `strings.TrimPrefix(r.URL.Path, ...)` 解析；阅读老项目时注意。

---

## 16.3 请求 *http.Request

```go
r.Method              // "GET"
r.URL.Path            // "/todos/1"
r.URL.Query()         // url.Values（map[string][]string），Get 返回第一个值
r.URL.RawQuery        // 原始查询串
r.Header.Get("Authorization")   // 首选 Get（大小写不敏感）；r.Header 是 map[string][]string
r.Host / r.RemoteAddr / r.UserAgent()
r.PathValue("id")     // Go 1.22+ 路径参数
r.Context()           // 请求的 context，客户端断开时会取消，下游调用应传递
r.Body                // io.ReadCloser，读完要 Close（服务器会自动 Close，但显式 defer 是好习惯）
r.ContentLength / r.Header.Get("Content-Type")
r.FormValue("k")      // 解析 query+POST form（会消耗 body，JSON API 不用它）
```

**查询参数**：

```go
q := r.URL.Query()
name := q.Get("name")           // 没有返回 ""
tags := q["tag"]                // 全部值 []string
limit := q.Get("limit")         // 需要自己转数字、设默认值、校验
```

**请求体大小**：`r.Body = http.MaxBytesReader(w, r.Body, 1<<20)` 限制 1MB；超限时 Decode 返回 `*http.MaxBytesError`（errors.As 取出），可响应 413。**永远不要无限制地把外部请求体读入内存**。

**读取 JSON 请求体**：

```go
var req struct{ Title string `json:"title"` }
dec := json.NewDecoder(r.Body)
dec.DisallowUnknownFields()
if err := dec.Decode(&req); err != nil { writeError(w, 400, ...); return }
```

`io.EOF` 表示空 body。是否 DisallowUnknownFields 看 API 严格程度（严格可以更早发现客户端字段拼错，宽松便于向后兼容）。解码成功后应确认没有多余的第二个 JSON 值（一般不用）。

---

## 16.4 响应 http.ResponseWriter

```go
type ResponseWriter interface {
    Header() Header               // 可读写的响应头 map；必须在 WriteHeader/Write 之前设置才生效
    Write([]byte) (int, error)    // 写 body；第一次调用时若未 WriteHeader 则隐式 200
    WriteHeader(statusCode int)   // 写状态码，只能生效一次；之后再调用无效并打日志
}
```

**顺序很重要**：

```go
w.Header().Set("Content-Type", "application/json; charset=utf-8") // 1. 设头
w.WriteHeader(http.StatusCreated)                                  // 2. 写状态码（可选，默认 200）
json.NewEncoder(w).Encode(todo)                                    // 3. 写 body
```

- `Header().Set(k, v)` 覆盖，`Add(k, v)` 追加多个同名头（如多个 Set-Cookie）。`Del` 删除。
- 一旦写了状态码或 body，就不能再改状态码或头（所以 handler 出错时要先判断再写响应）。
- 写完 body 后服务器自动 Content-Length（小响应）或 chunked；不要自己提前设错 Content-Length。
- 写错误（如客户端断开）：`Encode` 返回的错误已无法再响应，记录日志或忽略；业务错误通过状态码 JSON 返回。
- 默认 `Content-Type`  sniff 会检测；JSON/HTML/纯文本中文应显式设 `charset=utf-8`。
- 可选的接口扩展：`http.Flusher`（Flush 流式推送）、`http.Hijacker`（接管底层连接，WebSocket 用）、`http.Pusher`（HTTP/2），通过类型断言检测。
- 中间件包装 ResponseWriter（如示例 `statusRecorder`）记录状态码时记得也暴露 `Write` 行为并保留原始接口（高级场景需要实现 Flush 等）。

### 统一的响应工具

```go
func writeJSON(w http.ResponseWriter, status int, v any) {
    w.Header().Set("Content-Type", "application/json; charset=utf-8")
    w.WriteHeader(status)
    _ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, msg string) {
    writeJSON(w, status, APIError{Code: status, Message: msg})
}
```

错误响应也应是结构化 JSON（code + message），前端好处理。不要直接 `http.Error(w, msg, status)` 返回纯文本然后前端又按 JSON 解析——风格要统一。

---

## 16.5 完整 JSON API 示例流程

示例 `POST /api/todos`：

1. `MaxBytesReader` 限制请求体。
2. `defer r.Body.Close()`。
3. `json.Decoder` 严格解码进匿名结构体，出错分类：超大 413、空 body 400、语法 400。
4. 业务校验（空标题）→ 422（或 400，团队约定统一即可）。
5. 调用 store 创建，返回 201 + 实体 JSON。

`GET /todos/{id}`：

1. `r.PathValue("id")` 取字符串参数。
2. 解析成 int 失败 → 400。
3. store 查不到 → 404。
4. 找到 → 200 + JSON。

`DELETE /todos/1`（未注册 DELETE）→ ServeMux 自动 405 + `Allow: GET, HEAD`。

这些状态码的语义区分是 REST API 质量的关键：参数格式错 400、验证语义失败 422、资源不存在 404、方法不对 405、太大 413。

---

## 16.6 中间件（Middleware）

中间件是**接收一个 Handler 返回一个 Handler 的函数**，在不修改原 handler 的情况下加上横切功能（日志、认证、恢复 panic、CORS、限流、请求 ID）：

```go
type Middleware func(http.Handler) http.Handler

func logging(logs *[]string) func(http.Handler) http.Handler {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            rec := &statusRecorder{ResponseWriter: w, status: 200}
            next.ServeHTTP(rec, r) // 调用下一个
            *logs = append(*logs, fmt.Sprintf("%s %s %d", r.Method, r.URL.Path, rec.status))
        })
    }
}
```

要点：

- `next.ServeHTTP(w, r)` 之前的代码在请求前执行，之后的代码在响应后执行（洋葱模型）；要修改请求用 `r.WithContext(ctx)` 或克隆请求，别直接改原对象影响外层。
- 包装 `ResponseWriter` 要同时实现原 writer 的附加接口（Flush/Hijack）以免破坏流式/WebSocket；示例的 `statusRecorder` 为简洁只包了 WriteHeader。
- **recover 中间件**：每个请求由独立 goroutine 处理，未捕获 panic 默认会被 net/http 的 conn.server recover 并打印堆栈、仅关闭当前连接，但用自定义 recover 能统一返回 JSON 500 并记录日志；注意 recover 之后向已经写过部分数据的 ResponseWriter 再写会失败，只能尽量处理。示例中 `recoverMiddleware` 捕获 `panic("模拟故障")` 返回 500。
- **认证中间件**：读取 `Authorization` 头、验证失败返回 401 并终止（不调用 next）。示例用固定 token 占位；真实项目校验 JWT/session 并把用户信息放进 `r.Context()` 供下游读取。
- **组合顺序**：`chain(h, m1, m2)` 实现为 `m1(m2(h))`，请求先进入 m1。日志中间件通常最外层、recover 在它里面（这样 panic 恢复后的 500 也能被日志记录）。
- **路由组**：可以像示例一样为受保护路由建一个子 mux 或对新 mux 套中间件，也可以 `root.Handle("/admin/", authMiddleware(adminMux))`。第三方框架（chi、gin）有 Group 语法，标准库用 mux 组合即可。
- `http.StripPrefix("/api", mux)`：去掉前缀后把剩余路径交给子 mux；注意子 handler 里 `r.URL.Path` 已经不包含 `/api` 了。`http.TimeoutHandler` 是现成的超时中间件。

---

## 16.7 HTTP 客户端

### 简单请求

```go
resp, err := http.Get("http://example.com")   // http.DefaultClient，无超时，不要用于外部调用
if err != nil { return err }
defer resp.Body.Close()
body, err := io.ReadAll(resp.Body)
if resp.StatusCode != http.StatusOK { ... }   // ⚠️ 非 2xx 不是 err！
```

- **`err != nil` 只表示网络/协议层失败**（连不上、超时、TLS、重定向过多），HTTP 404/500 时 `err` 仍为 nil，必须检查 `resp.StatusCode`。
- **一定要 `resp.Body.Close()`**（即使不读 body 也要关闭，且读了部分可以 drain）；否则连接无法复用、泄漏。
- 响应体可能很大：`io.ReadAll(io.LimitReader(resp.Body, maxSize))` 限制读取。
- `http.Post(url, contentType, body)`、`http.PostForm(url, url.Values{...})` 是便捷函数。

### 带超时、上下文的请求

```go
client := &http.Client{Timeout: 2 * time.Second} // 整个请求含连接、重定向、读 body 的总时长
ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
defer cancel()
req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
req.Header.Set("Content-Type", "application/json")
req.Header.Set("Authorization", "Bearer "+token)
resp, err := client.Do(req)
```

- `Client.Timeout` 是总超时；还可以通过自定义 `http.Transport{DialContext, TLSHandshakeTimeout, ResponseHeaderTimeout, IdleConnTimeout}` 精细控制（并设置连接池大小）。
- **复用 Client**：Client 是并发安全的，内部维护连接池；每次请求 `http.Client{}` 新实例会丢掉连接复用。生产用包级或注入的单例 Client。
- `http.NewRequestWithContext` 传 `r.Context()` 可让下游请求随客户端断开自动取消。
- 默认 Client 会跟随重定向（最多 10 次），需要禁止时 `CheckRedirect` 返回 `http.ErrUseLastResponse`。

### 解析响应

```go
if resp.StatusCode < 200 || resp.StatusCode >= 300 {
    body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
    return fmt.Errorf("HTTP %d: %s", resp.StatusCode, body)
}
if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") { ... }
var out Todo
if err := json.NewDecoder(resp.Body).Decode(&out); err != nil { ... }
```

用 `json.NewDecoder(resp.Body).Decode(&out)` 直接从 Body 流式解码，无需先 ReadAll（若需记录原始 body 再另外读）。

---

## 16.8 用 httptest 测试

标准库 `net/http/httptest` 是测试 HTTP 的利器：

```go
// 1) 直接测 handler，不经过网络
rec := httptest.NewRecorder()                         // 实现 ResponseWriter，记录到内存 buffer
req := httptest.NewRequest(http.MethodPost, "/todos", strings.NewReader(body))
req.Header.Set("Content-Type", "application/json")
mux.ServeHTTP(rec, req)                                // 直接调用
rec.Code            // 状态码
rec.Body.String()   // body
rec.Header().Get("Content-Type")
// httptest.NewRequest 的请求没经过真实网络，Host 是 example.com，RemoteAddr 是 192.0.2.1:1234

// 2) 启动本地真实测试服务器（测客户端、端到端）
srv := httptest.NewServer(handler)   // 监听 127.0.0.1 随机端口
defer srv.Close()
http.Get(srv.URL + "/hello")         // 像真实客户端一样访问
// srv.Client() 返回配置好访问该测试服务器的 *http.Client

// 3) TLS 测试服务器
srv := httptest.NewTLSServer(handler); defer srv.Close(); srv.Client().Get(srv.URL + "/")
```

表驱动 + 子测试 + httptest 是测试 HTTP handler 的标准组合。示例第 6 节演示了 Recorder 测试、POST、以及 `MaxBytesReader` 触发 413。

示例中启动真实测试服务器后，完整地走了 GET/POST/404/405/401 流程，证明路由、中间件、JSON、客户端在真实 TCP 上都正常。

---

## 16.9 配置 http.Server 与优雅关闭

```go
srv := &http.Server{
    Addr:              ":8080",
    Handler:           root,
    ReadHeaderTimeout: 5 * time.Second,  // 防慢速请求头攻击（Slowloris）
    ReadTimeout:       10 * time.Second,
    WriteTimeout:      10 * time.Second,
    IdleTimeout:       60 * time.Second, // keep-alive 空闲超时
    MaxHeaderBytes:    1 << 20,
}
// 启动（ListenAndServe 内部监听并阻塞 Serve）
go func() {
    if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
        log.Fatalf("listen: %v", err)
    }
}()

// 优雅关闭：收到退出信号时
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
if err := srv.Shutdown(ctx); err != nil { log.Printf("shutdown: %v", err) }
```

- 默认的 `http.ListenAndServe` **没有任何超时**，生产必须自定义 http.Server 至少设置 `ReadHeaderTimeout`。
- `Shutdown(ctx)` 立即关闭监听并**等待进行中的请求完成**直到 ctx 结束；`Close()` 直接强制关。
- 处理函数里的长任务是优雅退出的最大障碍：要用 `srv.BaseContext` 或请求 context 感知取消（`Shutdown` 不会取消进行中的请求的 context）。
- 想在测试或运行时动态拿端口：`ln, _ := net.Listen("tcp", "127.0.0.1:0"); go srv.Serve(ln); ln.Addr()` 拿实际端口。

---

## 16.10 常见坑与安全要点

| 坑 | 说明 / 解决 |
| --- | --- |
| `err == nil` 就以为成功 | 404/500 也是 nil error，必须检查 StatusCode |
| 忘 `resp.Body.Close()` | 连接泄漏、文件句柄耗尽；不读也要关 |
| 使用 `http.DefaultClient` 无超时 | 外部调用加 `Client{Timeout: ...}` + context |
| 每次请求新建 Client | 禁止连接复用，性能差；复用单例 |
| 先 `Write` 后 `Set` 头 | 头和状态码已经发出，设置无效 |
| 写响应后再写错误状态 | WriteHeader 只生效第一次；先判断再写 |
| 注册 `"/"` 捕获一切 | 未注册路径不返回 404、错误方法不返回 405；用 `GET /{$}` |
| 未限制请求体大小 | 内存耗尽；MaxBytesReader + LimitReader |
| 未校验路径参数 | 400；ID 用 strconv 解析并检查范围 |
| handler panic 未 recover | 自定义 recover 中间件 + 记录日志 |
| 请求体 JSON 字段拼错静默变零值 | DisallowUnknownFields 或前端严格测试 |
| 把 request context 存起来跨请求用 | r.Context() 随请求结束而取消 |
| 中间件里直接修改 r.Header 影响外层 | 用 `r.Clone(ctx)` 或 `r.Header.Clone()` |
| 明文传 token、日志打印 Authorization | 敏感头脱敏；生产用 HTTPS |

---

## 16.11 本章速记

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /todos/{id}", h)      // Go 1.22+ 方法+通配
mux.HandleFunc("GET /{$}", root)           // 只匹配根路径
id := r.PathValue("id")                    // 字符串，自行校验
w.Header().Set(...) → w.WriteHeader(code) → json.NewEncoder(w).Encode(v)
writeJSON / writeError 统一响应
http.MaxBytesReader + json.NewDecoder + DisallowUnknownFields
中间件: func(http.Handler) http.Handler；next.ServeHTTP(w, r)
恢复中间件 recover → 500；认证中间件 401
client := &http.Client{Timeout: ...}; http.NewRequestWithContext
client.Do → 检查 err 和 StatusCode → defer Body.Close → 限制读取 → Decode
httptest.NewRecorder + httptest.NewRequest；httptest.NewServer
http.Server 自定义超时 + Shutdown(ctx) 优雅关闭
```

---

## 16.12 练习

1. 给示例 API 增加 `GET /api/todos` 返回全部待办（可按 `done=true/false` 查询参数过滤），以及 `DELETE /api/todos/{id}` 删除（成功返回 204 No Content）。补充对应 httptest 测试。
2. 写一个中间件 `requestID`：为每个请求生成唯一 ID（可用原子自增计数），设置响应头 `X-Request-ID`，并放进 `r.Context()` 供 handler 读取。
3. 解释下面代码的问题：
   ```go
   http.HandleFunc("/items/", func(w http.ResponseWriter, r *http.Request) {
       data := r.URL.Query().Get("data")
       if r.Method == "POST" { w.WriteHeader(201) }
       json.NewEncoder(w).Encode(map[string]string{"data": data})
   })
   ```
4. 为什么 `client.Get(url)` 返回 `err == nil` 不代表请求成功？写正确判断响应状态的代码。
5. 用 httptest.NewServer 启动一个返回指定 JSON 的假下游服务，写客户端设置 100ms 超时并用 context.WithTimeout 50ms 请求它制造超时，断言 `errors.Is(err, context.DeadlineExceeded)`。
6. 解释 Go 1.22 的 `"GET /users/{id}"` 与旧式 `"/users/"` 的区别，以及 `{id...}` 的用途。

<details>
<summary>参考答案</summary>

```go
// 1
mux.HandleFunc("GET /todos", func(w http.ResponseWriter, r *http.Request) {
    doneFilter := r.URL.Query().Get("done")
    list := store.List() // 加锁返回快照
    out := make([]Todo, 0, len(list))
    for _, t := range list {
        switch doneFilter {
        case "true": if !t.Done { continue }
        case "false": if t.Done { continue }
        }
        out = append(out, t)
    }
    writeJSON(w, http.StatusOK, out) // 保证空时输出 [] 而非 null
})
mux.HandleFunc("DELETE /todos/{id}", func(w http.ResponseWriter, r *http.Request) {
    id, err := strconv.Atoi(r.PathValue("id"))
    if err != nil { writeError(w, 400, "id 无效"); return }
    if !store.Delete(id) { writeError(w, 404, "不存在"); return }
    w.WriteHeader(http.StatusNoContent) // 204 无 body
})

// 2
var seq atomic.Int64
func requestID(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        id := fmt.Sprintf("req-%d", seq.Add(1))
        w.Header().Set("X-Request-ID", id)
        ctx := context.WithValue(r.Context(), reqIDKey{}, id) // key 自定义私有类型
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}

// 3
// 未校验方法是 GET 等是否允许；只对 POST 设 201，其他方法也会走 JSON 输出默认 200；
// 未设置 Content-Type；未限制 body/读取；另外 "/items/" 是前缀匹配，任何子路径都进入此 handler，
// 应该用 "POST /items" 等明确方法和路径，并对错误方法返回 405。

// 4
// err 只代表传输层错误；404、500 等是服务器正常响应。应检查 resp.StatusCode 是否在 200~299，
// 不是则读取错误响应体并返回错误。

// 5
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    time.Sleep(200 * time.Millisecond)
    w.Write([]byte(`{"ok":true}`))
}))
defer srv.Close()
ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
defer cancel()
req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
_, err := (&http.Client{Timeout: 100 * time.Millisecond}).Do(req)
fmt.Println(errors.Is(err, context.DeadlineExceeded)) // true（ctx 先超时）

// 6
// "/users/" 是前缀匹配（子树），/users/1/profile 也会命中，需手动从 r.URL.Path 截取参数；
// "GET /users/{id}" 只匹配 GET /users/ 后恰好一段，r.PathValue("id") 取参数，其他方法自动 405。
// Go 1.22 还支持 {pathname...} 匹配剩余路径段（可含斜杠），适合代理/文件通配。
```

</details>

---

**下一章** → [`17-工程实践与性能优化.md`](../17-工程实践与性能优化/17-工程实践与性能优化.md)
