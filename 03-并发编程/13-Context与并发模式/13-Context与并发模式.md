# 第 13 章　Context 与常见并发模式

> 配套代码：[`main.go`](main.go)
> 运行（在本目录）：`go run .`
> 运行（在项目根目录）：`go run ./03-并发编程/13-Context与并发模式`

第 11 章学了 goroutine/channel，第 12 章学了 select/锁/原子。这一章把它们组合成真实项目里反复出现的模式：超时、取消、pipeline、fan-out/fan-in、worker pool、重试、限流，以及贯穿所有 I/O 的 `context.Context`。

---

## 13.1 为什么需要 context

一个请求进入服务端后，可能继续调用数据库、RPC、下游 HTTP。如果用户断开了连接或者总耗时超过限制，**所有这些下游操作都应该尽快停下来**，而不是继续消耗资源。`context` 包（Go 1.7 加入标准库）就是用来在 goroutine/调用链之间传递：

- **取消信号**（Cancellation）：调用方说“不用做了”。
- **截止时间/超时**（Deadline/Timeout）：“最多做到某个时间”。
- **请求域的少量元数据**（Value）：trace ID、用户身份、认证 token 等。

```go
import "context"

type Context interface {
    Deadline() (deadline time.Time, ok bool) // 有截止时间吗？何时？
    Done() <-chan struct{}                   // 取消时关闭的 channel；nil 表示永不取消
    Err() error                              // Done 关闭后：Canceled 或 DeadlineExceeded；nil
    Value(key any) any                       // 取出关联的值
}
```

**约定**：`Context` 作为函数的**第一个参数**，命名为 `ctx`：

```go
func Query(ctx context.Context, id int) (User, error)
func (s *Service) Handle(ctx context.Context, req Request) error
```

`ctx` 一般作为参数继续向下传，不要存进结构体字段（例外：`http.Request` 由标准库内部持有）。不要传 `nil` context：函数还没决定用哪个时先传 `context.TODO()` 占位；`main`/测试入口/顶层用 `context.Background()`。

```go
ctx := context.Background() // 根，永不取消，没有 deadline，没有值；只能在顶层/入口/测试使用
ctx := context.TODO()       // 同上，语义是“还没想好这里该用哪个 context”
```

---

## 13.2 四个派生函数

### WithCancel：手动取消

```go
ctx, cancel := context.WithCancel(parent)
defer cancel() // 函数返回时释放关联资源（即使已手动取消也安全多次调用）

go func() {
    select {
    case <-ctx.Done():
        log.Println("收到取消信号:", ctx.Err()) // context.Canceled
        return
    case work := <-jobs:
        process(work)
    }
}()

// 需要停止时
cancel() // 关闭 ctx.Done()，所有监听者被唤醒，派生链上的子 ctx 一并取消
```

- 返回新 context 和 `cancel` 函数。**拿到就 `defer cancel()`**：即便你很确定会手动取消，或者任务会正常提前完成，cancel 也能释放该 ctx 注册在父上的内部引用，防止父长期存活时造成内存泄漏（`go vet` 的 lostcancel 会检查常见遗漏）。
- **取消是向下传播的**：父被取消，所有派生的子、孙 `Done()` 都会关闭。子被取消不影响父和兄弟。
- `ctx.Err()` 在取消后返回 `context.Canceled`；超时截止返回 `context.DeadlineExceeded`。

### WithTimeout / WithDeadline：超时

```go
ctx, cancel := context.WithTimeout(parent, 2*time.Second) // 从现在起 2 秒
defer cancel()

ctx, cancel := context.WithDeadline(parent, time.Date(...)) // 绝对时间点
```

`WithTimeout` 等价于 `WithDeadline(now.Add(d))`。到达时间后 ctx 被取消，`Err()` 返回 `DeadlineExceeded`，同时 Done 关闭。若父 context 更早到期，则以父的为准。

### 怎么用超时

下游阻塞操作应该用 select 监听 `ctx.Done()`；标准库的网络/IO 已支持：`http.NewRequestWithContext`、`db.QueryContext`、`sql` 等：

```go
func slowOperation(ctx context.Context) (string, error) {
    select {
    case <-time.After(100 * time.Millisecond):
        return "完成", nil
    case <-ctx.Done():
        return "", ctx.Err()
    }
}
```

如果下游不支持 context 又可能永久阻塞，就无法靠 ctx 中断；只能把阻塞调用放子 goroutine，用 select 在超时后放弃等待（子 goroutine 仍会泄漏，所以 API 必须支持 ctx）。

### WithValue：元数据

```go
type ctxKey string // 自定义 key 类型，防止包之间 key 冲突
const requestIDKey ctxKey = "request-id"

ctx = context.WithValue(ctx, requestIDKey, "req-123")
id, ok := ctx.Value(requestIDKey).(string)
```

- key 类型应该是**不可比较失败的自定义类型**（不用 string 直接当 key，避免冲突；`context` 包内部 key 用的是私有结构体）。
- 值必须并发安全。
- **只用于请求域元数据**（traceID、请求 ID、认证主体、tracer、logger 等跨层透传的数据）。不要用它传业务参数或可选参数——函数签名不表达这些依赖，类型断言容易错，容易变成隐式全局。
- 子 ctx 继承父 ctx 的值；父看不到子加的值。WithValue 也派生链，查找沿链向上。

---

## 13.3 context 的使用原则

1. `ctx` 第一参数，命名 `ctx`。
2. 不存 struct 字段、不传 nil。
3. `cancel` 函数必须调用（推荐 `defer cancel()`）。
4. 取消/超时传播到所有下游阻塞操作：每个可能阻塞的地方都要有 `select { case <-ctx.Done(): ... }`。
5. 不要把 ctx 存到长期对象里跨请求复用；每次请求派生。
6. 服务器优雅退出：`signal.NotifyContext(context.Background(), os.Interrupt)` 拿到信号取消根 ctx（了解即可）。
7. `context.WithCancelCause`（Go 1.20+）可以带原因取消，`context.Cause(ctx)` 取出根因；`WithTimeoutCause` 类似。

---

## 13.4 pipeline（管道）

一组阶段（stage）用 channel 连接，每个阶段是一组 goroutine，接收上游数据、处理、发给下游。带 context 的版本：

```go
func gen(ctx context.Context, nums ...int) <-chan int {
    out := make(chan int)
    go func() {
        defer close(out)
        for _, n := range nums {
            select {
            case out <- n:
            case <-ctx.Done():
                return
            }
        }
    }()
    return out
}
```

- 每个输出 channel 由生成它的 goroutine 用 `defer close(out)` 关闭，关闭沿管道传递。
- 每个发送都监听 `ctx.Done()`，取消时所有阶段能及时退出（不泄漏 goroutine）。
- 调用方只拿 `<-chan int`（只读方向）。

---

## 13.5 fan-out / fan-in

**fan-out**：多个 goroutine 从同一个 channel 读取，分担工作（同一份输入被多个消费者竞争；每个元素只会被其中一个 worker 处理）。可加 channel 或信号量限制并发。

**fan-in**：多个输入 channel 合并到一个输出 channel。每个输入一个 goroutine 转发，WaitGroup 等全部转发完，关闭合并后的 out。

```go
func fanIn(ctx context.Context, inputs ...<-chan int) <-chan int {
    out := make(chan int)
    var wg sync.WaitGroup
    for _, in := range inputs {
        wg.Go(func() {
            for v := range in {
                select {
                case out <- v:
                case <-ctx.Done():
                    return
                }
            }
        })
    }
    go func() { wg.Wait(); close(out) }()
    return out
}
```

注意 fan-out 竞争共享输入时，**输入由谁关闭**：示例里输入 `src` 是调用方预填充后关闭的，worker 只读不关。一般原则仍然是：谁生产/拥有输入，谁负责关闭。

fan-in 的结果顺序不确定（先到先写），需要排序由调用方汇总后排序。

---

## 13.6 worker pool + context

第 11 章的 worker pool 增强版：任务可带耗时/超时；ctx 取消时 worker 通过 select 返回，不再接新任务；生产者投递任务也 select ctx.Done()，避免在 worker 都退出后卡在发送上。

要点：

- 取消后**尚未被投递/尚未开始的任务**不会产生结果，已经产生的结果（成功或取消错误）都会写到结果 channel。
- worker 被取消后 `return` 前会 `defer wg.Done()`；`wg.Wait` 完成后关闭结果 channel，收集者 `range` 正常结束，**收集者不会卡住**。
- 结果是 `Outcome{ID, Err}`，调用方可以区分成功/失败/取消。
- 这比 `errgroup` 的“一个失败取消全部”更适合“任务彼此独立、允许部分失败”的批处理。

---

## 13.7 超时重试与退避

```go
func withRetry(ctx context.Context, attempts int, delay time.Duration, op func(attempt int) error) (int, error) {
    var lastErr error
    for i := 1; i <= attempts; i++ {
        if err := ctx.Err(); err != nil { return i - 1, err }
        if err := op(i); err == nil { return i, nil } else { lastErr = err }
        if i == attempts { break }
        timer := time.NewTimer(delay)
        select {
        case <-ctx.Done(): timer.Stop(); return i, ctx.Err()
        case <-timer.C:
        }
    }
    return attempts, lastErr
}
```

- 重试前先检查 `ctx.Err()`：上下文已取消就不应再试。
- 等待时间用 timer + select 让它可被取消，而不是 `time.Sleep(delay)`（不可中断）。
- 生产环境通常用**指数退避 + 抖动（jitter）**：`delay = base * 2^(i-1)` 乘以随机扰动，避免大量客户端同时重试造成雪崩；并可加只对可重试错误（超时、5xx、限流）重试、幂等性保证。
- `time.NewTimer` 用完如果不等待其触发要 `Stop()`，避免资源滞留。

---

## 13.8 限流与节流

**并发限制（信号量）**：带缓冲 channel 当计数许可。

```go
sem := make(chan struct{}, limit) // 同时最多 limit 个
sem <- struct{}{}                  // 获取许可，满则阻塞
...
<-sem                              // 释放许可
```

**速率限制（ticker）**：`time.NewTicker(interval)` 每 interval 触发一次，从 `ticker.C` 读取即可控速；`defer ticker.Stop()`。ticker 是周期性的，`time.After` 是一次性的。

**令牌桶**（标准库 `golang.org/x/time/rate`，第三方）允许突发，更灵活；本教程只用标准库演示信号量与 ticker。

---

## 13.9 并发的“全部成功才算成功”：errgroup 思想

标准库没有 errgroup，第三方 `golang.org/x/sync/errgroup` 是常用选择。它的语义很简单：

- 并发跑多个函数 `func() error`。
- 等**全部**返回（`Wait()`）。
- 返回**第一个非 nil 的错误**。
- 带 context 版本：任一返回错误时自动取消传给所有任务的 ctx，让其他兄弟尽快停止。

示例 `runGroup` 手写了简化版：`sync.Once` 记录第一个错误，`cancel()` 传播取消。实际项目推荐用官方 `errgroup` 或 Go 1.25 标准库也有 `sync.WaitGroup.Go` + 自己组合。**核心思想**：即便有人失败，也要等已启动的 goroutine 全部结束再返回，不能提前 return 留下泄漏。

并发初始化（同时加载配置、连接数据库，全部就绪才继续）用 WaitGroup + 记录错误实现，示例 `initialize`。

---

## 13.10 常见并发模式速查

| 模式 | 用途 | 关键点 |
| --- | --- | --- |
| 管道 pipeline | 多阶段流水线处理 | 每阶段 close(out)，select ctx |
| fan-out | 多 worker 分担输入 | 输入由一个生产者负责关闭 |
| fan-in | 合并多路输出 | WaitGroup + 全部完后 close(out) |
| worker pool | 限制并发数、批量任务 | jobs / results 两个 channel |
| 信号量 | 限制同时进行的操作数 | 带缓冲 channel 或 `x/sync/semaphore` |
| 重试 + 退避 | 处理瞬时故障 | timer 可取消，ctx 感知 |
| 限流 | 控制请求速率 | ticker / rate.Limiter |
| errgroup | 并发任务首个错误 | 一个失败取消全部 |
| done channel | 广播取消 | close(done) 关闭所有等待者 |
| 单次初始化 | 延迟加载资源 | sync.Once |
| 优雅退出 | 等待任务完成再退出 | signal → cancel root ctx → wg.Wait |

---

## 13.11 常见错误

| 错误 | 后果 | 正确做法 |
| --- | --- | --- |
| 忘记调用 cancel | 资源/内存泄漏 | `defer cancel()` |
| 把 ctx 存进 struct/全局 | 生命周期混乱、取消不生效 | 传参 |
| 阻塞操作不监听 ctx.Done | 取消失效，goroutine 卡住 | select 或支持 ctx 的 API |
| 用 context.WithValue 传业务参数 | 隐式依赖、类型断言易错 | 显式参数 |
| 在 ctx 上存可变/非并发安全值 | 数据竞争 | 只存不可变元数据 |
| 循环中使用 WithTimeout 且忘记 cancel | 子 ctx 累积 | 每次循环作用域内 defer 或立即用完 cancel |
| 测试里依赖超时精确值 | flaky 测试 | 宽容阈值或可注入时钟 |
| 取消后仍往结果 chan 写但不检查 | 可能泄漏 | select 同时监听 ctx |

---

## 13.12 本章速记

```go
ctx, cancel := context.WithCancel(parent); defer cancel()
ctx, cancel := context.WithTimeout(parent, d); defer cancel()
ctx, cancel := context.WithDeadline(parent, t)
ctx = context.WithValue(ctx, customKey, val)
select { case <-ctx.Done(): return ctx.Err(); case <-work: ... }
ctx.Err(): Canceled / DeadlineExceeded；取消向下传播
WithTimeout 超过父的截止时间则以父为准
pipeline: defer close(out) + select ctx
fan-in: wg.Wait() 后 close(out)
重试: ctx.Err() 检查 + timer select 等待，指数退避+抖动
限流: 带缓冲 chan 信号量 / time.NewTicker + Stop
errgroup 思想: 首个错误 + 取消兄弟 + 等全部结束
```

---

## 13.13 练习

1. 用 `context.WithTimeout` 给一个模拟 100ms 的函数设 30ms 超时，断言返回 `context.DeadlineExceeded`。
2. 实现 `fanIn` 的变体：限制同时合并的输入数量（例如最多 2 个输入同时转发）。说明为什么需要 context。
3. 实现带指数退避的重试，maxAttempts=4，基础延迟 10ms，并打印每次等待时长（不要求真实精确）。
4. 下面的代码有什么问题？
   ```go
   func handle(ctx context.Context) {
       ctx, _ = context.WithTimeout(ctx, time.Second)
       doWork(ctx)
   }
   ```
5. 用信号量 channel 限制同时最多 3 个 HTTP 请求（模拟即可），并统计最大并发数不超过 3。
6. 解释 errgroup 和 `sync.WaitGroup` 的区别，以及为什么一个任务出错时要 `cancel()` 兄弟任务。

<details>
<summary>参考答案</summary>

```go
// 1
ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
defer cancel()
err := doWorkCtx(ctx) // 内部 select time.After(100ms) 与 ctx.Done()
fmt.Println(errors.Is(err, context.DeadlineExceeded)) // true

// 2
// 用 sem := make(chan struct{}, 2) 在启动每个转发 goroutine 前 sem <- struct{}{}，结束释放。
// 转发 select 监听 ctx.Done()，取消时所有 goroutine 能退出，fanIn 不会永久阻塞，
// 输出 channel 才能被关闭，调用方 range 才能结束。

// 3
delay := time.Duration(10 * time.Millisecond)
for i := 1; i <= 4; i++ {
    fmt.Println("第", i, "次尝试")
    // ... 失败后：
    if i < 4 {
        fmt.Println("等待", delay)
        time.Sleep(delay) // 示例可被 ctx 取消的版本用 timer+select
        delay *= 2
    }
}

// 4
// 返回的 cancel 被丢弃（_），没有调用，计时器/子 ctx 的资源直到父取消或超时才释放，泄漏；
// 且新的 ctx 被重新赋值给参数变量，父函数的 defer 无法取消它。修复：ctx, cancel := ...; defer cancel()。

// 5
sem := make(chan struct{}, 3)
var cur, max atomic.Int32
var wg sync.WaitGroup
for i := 0; i < 20; i++ {
    sem <- struct{}{}
    wg.Go(func() {
        defer func() { <-sem }()
        n := cur.Add(1)
        for {
            old := max.Load(); if n <= old || max.CompareAndSwap(old, n) { break }
        }
        time.Sleep(2 * time.Millisecond) // 模拟请求
        cur.Add(-1)
    })
}
wg.Wait() // max <= 3

// 6
// WaitGroup 只等待计数归零，不返回错误。errgroup 并发跑 func() error，Wait 返回第一个错误；
// 带 ctx 版本还提供取消：一个任务失败说明整体目标已无法达成，cancel 让其他仍在执行的任务尽快返回，节省资源。
```

</details>

---

**下一章** → [`14-字符串正则与时间.md`](../../04-标准库与工程/14-字符串正则与时间/14-字符串正则与时间.md)
