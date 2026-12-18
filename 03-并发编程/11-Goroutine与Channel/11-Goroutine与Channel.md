# 第 11 章　Goroutine 与 Channel

> 配套代码：[`main.go`](main.go)
> 运行（在本目录）：`go run .`
> 运行（在项目根目录）：`go run ./03-并发编程/11-Goroutine与Channel`

并发是 Go 最大的卖点之一，也是面试和生产的核心。本章把基础打牢。

---

## 11.1 并发 vs 并行

| 概念 | 含义 | 类比 |
| --- | --- | --- |
| **并发 Concurrency** | 多个任务在时间上重叠、交替推进；处理多个任务的能力 | 一个人交替回多个人消息 |
| **并行 Parallelism** | 多个任务在同一时刻同时执行；需要多核 | 多个人同时回消息 |

Go 的 goroutine 天然支持并发；当 `GOMAXPROCS`（默认等于 CPU 核数）> 1 时多个 goroutine 会被调度到不同 OS 线程上**并行**执行。

### 进程、线程、协程

- **进程**：资源分配单位，独立地址空间。
- **线程**：OS 调度单位，共享进程内存，创建/切换成本较高（栈通常 MB 级）。
- **goroutine**：Go 运行时的用户态轻量线程，初始栈仅约 2KB，按需增长；由 Go 调度器（GMP 模型）多路复用到少量 OS 线程上；创建成本极低，开几十万个是常态。

GMP 简述：G = goroutine，M = 操作系统线程，P = 处理器上下文（数量默认 `GOMAXPROCS`）。P 持有本地运行队列，调度器在 goroutine 阻塞时（channel 等待、系统调用、网络 IO）切换到其他可运行的 goroutine，避免浪费线程。你不需要深入 GMP 就能写好并发代码，但要知道 **goroutine 是协作式抢占+运行时调度，阻塞 channel 会让出线程，CPU 死循环在 Go 1.14+ 也会被信号抢占**。

```go
fmt.Println(runtime.NumCPU(), runtime.GOMAXPROCS(0))
```

---

## 11.2 启动 goroutine

```go
go func() {
    fmt.Println("我在另一个 goroutine 里运行")
}()

go someFunction()         // 具名函数也可以
go func(n int) {
    fmt.Println("收到参数", n)
}(42)                     // 有参数的立即传参
```

**关键规则**：

1. **`main` 返回时整个进程退出，所有未完成的 goroutine 被直接终止**——不会等它们、不会执行它们的 defer。所以“启动后立刻结束”的例子可能什么都打印不出来。
2. 要等 goroutine 完成：`sync.WaitGroup`、channel、或其它同步原语。**不要用 `time.Sleep` 赌时间**。
3. **goroutine 里的 panic 无法被其他 goroutine 的 recover 捕获**，会导致整个进程崩溃。长时间运行的 goroutine（服务器每个连接一个、worker、定时任务）应在自己入口 `defer recover()`。
4. goroutine 是并发启动，但**不保证执行顺序**。不要写依赖执行先后顺序的代码。

```go
go func() {
    defer func() {
        if r := recover(); r != nil {
            log.Printf("goroutine panic: %v\n%s", r, debug.Stack())
        }
    }()
    work()
}()
```

---

## 11.3 sync.WaitGroup：等待一组 goroutine

```go
var wg sync.WaitGroup

for i := 0; i < 3; i++ {
    wg.Add(1)              // 计数 +1（必须在启动 goroutine 之前/或者保证 Wait 之前完成）
    go func(id int) {
        defer wg.Done()    // 完成时 -1；defer 保证即使 panic 也减少
        work(id)
    }(i)
}

wg.Wait() // 阻塞直到计数归零
```

规则与坑：

- `Add` 的 delta 在计数器从 0 开始、且有 `Wait` 等待时，**必须在 `Wait` 之前调用完毕**；通常就在 `go` 之前 Add。把 `wg.Add(1)` 放到 goroutine 内部是竞态，可能 Wait 提前返回。
- 必须传指针 `*sync.WaitGroup`，不能拷贝 WaitGroup（拷贝后计数不共享）。所以不要把它当函数参数值传。
- 每个 `Add(1)` 必须对应一个 `Done()`。用 `defer wg.Done()` 最稳。
- Go 1.25 新增 **`wg.Go(func() { ... })`**：自动 `Add(1)`，函数正常返回时自动 `Done()`。注意它要求 `f` 不能 panic（panic 时不会做 Done？官方文档：“The function f must not panic.”）。示例中 `parallelSum` 与 `workerPool` 使用了它。

---

## 11.4 channel：goroutine 之间的通信

Go 的格言：**“不要通过共享内存来通信；而要通过通信来共享内存。”** Channel 是带类型的管道，支持多个 goroutine 安全地在上面发送和接收。

```go
var ch chan int          // nil channel：收发都永远阻塞
ch = make(chan int)      // 无缓冲
ch = make(chan int, 3)   // 有缓冲，容量 3

ch <- 42                 // 发送
v := <-ch                // 接收
v, ok := <-ch            // 带 ok 的接收
close(ch)                // 关闭
for v := range ch { }    // 循环接收直到关闭且取空
```

### 无缓冲 channel：同步交接

- 发送 `ch <- v` 会阻塞，直到有另一个 goroutine 在同一 channel 上接收。
- 接收 `<-ch` 会阻塞，直到有发送者送入值。
- 两者像“面对面交接”：**双方都准备好才完成**。因此它是强同步点。

```go
ch := make(chan int)
go func() { ch <- 42 }() // 在别的 goroutine 里发送
v := <-ch                // 这里接收；两边“会合”后各自继续
```

⚠️ 在**同一个** goroutine 里先 `ch <- 1` 再 `<-ch` 无缓冲会死锁：发送等待接收者，但永远到不了接收那一行。Go 会检测到所有 goroutine 都在等待并报 `fatal error: all goroutines are asleep - deadlock!`。

### 有缓冲 channel：队列

- 缓冲区未满时发送不阻塞，满了才阻塞。
- 缓冲区非空时接收不阻塞，空了才阻塞。
- `len(ch)` 当前缓冲元素数，`cap(ch)` 缓冲容量。
- 有缓冲 channel 把“同步”放宽为“最多领先 cap 个元素”。`cap=1` 常用来做信号量/单槽锁。

### 关闭 channel

- **只有发送方应该关闭**；如果有多个发送者，要额外协调（WaitGroup 等），否则重复 close 会 panic。
- 向已关闭 channel **发送**会 panic；**接收**已关闭 channel 立即得到零值 + `ok=false`（缓冲里剩余数据先被读完）。
- `close` 之后 `range` 会读完缓冲数据然后自动退出。
- `close` 一个 channel 类似广播：所有阻塞在 `<-ch` 上的 goroutine 都会被唤醒并拿到零值。因此常用 `chan struct{}` + `close(done)` 广播“完成/取消”信号。
- 只负责接收的消费者不应关闭 channel。
- 对 nil channel 读写都永远阻塞（select 里可用来禁用某个分支，第 12 章）。

### 方向限定类型

```go
func sendOnly(out chan<- int)   // 只能发送
func recvOnly(in <-chan int)    // 只能接收
```

普通 `chan T` 可以隐式转成 `chan<- T` 或 `<-chan T`，反之不行。函数参数用方向类型可以表达意图并在编译期防止误用。它们都是引用类型（拷贝只复制指针），返回 `<-chan int` 是“只把管道接收端交给调用方”的常见 API 设计。

---

## 11.5 生产者-消费者与管道

```go
func producer() <-chan int {
    ch := make(chan int)
    go func() {
        defer close(ch)      // 生产完毕关闭，消费者 range 自动结束
        for i := 1; i <= 5; i++ { ch <- i * i }
    }()
    return ch
}
```

**管道（pipeline）**：阶段一输出 channel 作为阶段二输入：

```go
func generate(nums ...int) <-chan int { ... defer close(ch) ... }
func square(in <-chan int) <-chan int {
    out := make(chan int)
    go func() { defer close(out); for v := range in { out <- v * v } }()
    return out
}
sumChannel(square(generate(1, 2, 3, 4, 5))) // 55
```

每个阶段都是一个 goroutine，`defer close(out)` 把关闭信号沿管道传递。

---

## 11.6 Worker Pool（工作池）

限制并发数的经典模式：启动固定数量 N 的 worker，都从同一个 `jobs` channel 取任务，结果写到 `results` channel。

```
生产者 ──► jobs ──┬─► worker1 ──┐
                 ├─► worker2 ──┼──► results ──► 收集者
                 └─► worker3 ──┘
```

```go
func workerPool(jobs []Job, workers int) []Result {
    jobCh := make(chan Job, len(jobs))
    resultCh := make(chan Result, len(jobs))

    var wg sync.WaitGroup
    for w := 0; w < workers; w++ {
        wg.Go(func() {
            for job := range jobCh {          // 关闭后自动退出
                resultCh <- Result{ID: job.ID, Out: job.Data * job.Data}
            }
        })
    }
    go func() {                               // 送完任务 → 关闭 jobCh
        for _, job := range jobs { jobCh <- job }
        close(jobCh)
    }()
    go func() {                               // 等所有 worker 退出 → 关闭 resultCh
        wg.Wait()
        close(resultCh)
    }()

    var results []Result
    for r := range resultCh { results = append(results, r) } // 收集全部结果
    return results
}
```

要点：

- 结果顺序不保证（谁先完成谁先写）；需要稳定顺序按 ID 排序。
- `jobCh` 由发送方（生产者 goroutine）关闭；`resultCh` 由**最后一个发送者退出后**由 `wg.Wait` 的那个 goroutine 关闭——不能由收集者在读取途中关，那会 panic。
- worker 数是并发上限，不是总任务数。任务数可能远大于 worker 数。
- 简洁版本也可以用 `errgroup` 或信号量（第 13 章）。

---

## 11.7 死锁与 goroutine 泄漏

**死锁**：所有 goroutine 都在等待永远不会发生的事，运行时打印 `fatal error: all goroutines are asleep - deadlock!` 并退出（不可 recover）。常见来源：

```go
ch := make(chan int); ch <- 1; v := <-ch   // 同一 goroutine 无缓冲自锁
ch := make(chan int); <-ch                 // 没人发送
for { }                                    // 空循环（Go 1.14+ 有抢占，不一定报死锁但 CPU 100%）
mu.Lock(); mu.Lock()                       // 不可重入锁重复加锁
A 等 B 的 channel，B 等 A 的 channel       // 循环等待
```

**goroutine 泄漏**：goroutine 没有死锁整个程序，但永远阻塞再也无法退出，内存/资源持续增长。常见原因：

1. 向没人接收的 channel 发送（尤其是无缓冲）。
2. 从没人发送的 channel 接收。
3. `for { select { ... } }` 没有退出条件。
4. 获取锁后不释放。
5. 接到请求去调一个永远不返回的 API 且没有 context 超时。

**预防**：

- 每个 goroutine 都要有明确的退出路径（channel 关闭、context 取消、超时）。
- 使用 context（第 13 章）传递取消和截止时间。
- 尽量少自己启动无限 goroutine；用 worker pool。
- 测试可以用 `runtime.NumGoroutine()` 观察（但 GC/运行时后台 goroutine 会有波动，不要硬断言）。
- `go test -race` 检测数据竞争（本机无 gcc 不能跑，安装 MinGW-w64 后可用）。

---

## 11.8 channel 的使用建议

- **传递数据所有权**：生产者把数据写进 channel 后不再访问它，消费者接收后负责处理。
- **用 channel 做同步/信号**：`done := make(chan struct{})` 完成时 `close(done)`。
- **channel 不是队列**：它有容量上限且会阻塞；需要持久化/可回溯用真正的队列。
- **不要让 channel 参数化类型过于复杂**；`chan chan T` 很少见。
- 无缓冲用于“需要握手确认”，有缓冲用于“解耦生产消费速度”。
- 性能：channel 有锁开销，但现代 Go 已经很快。极热点用 atomic/mutex 可能更直接。

**channel vs mutex**：数据要在 goroutine 间传递 → channel；只是保护共享结构的状态（计数器、缓存 map）→ mutex/RWMutex（第 12 章）。不要教条化。

---

## 11.9 Go 1.22 循环变量与并发

```go
for _, v := range items {
    go func() { process(v) }() // Go 1.22+：每轮 v 是新变量，安全
}
```

Go 1.22 之前这里所有 goroutine 可能拿到最后一个元素，必须 `v := v`。本教程 go.mod 为 1.25，直接用即可。但如果在 goroutine 内修改外层共享变量仍需要锁/原子/通道。

---

## 11.10 本章速记

```go
go func(x int){...}(1)      启动 goroutine；main 退出不等待
var wg sync.WaitGroup; wg.Add(1); go func(){ defer wg.Done(); ... }(); wg.Wait()
Go 1.25: wg.Go(func(){...}) 自动 Add/Done
ch := make(chan T)          无缓冲：发送接收必须握手
ch := make(chan T, n)       有缓冲：满了才阻塞
ch <- v / v := <-ch / v, ok := <-ch
close(ch)：只有发送者关闭；关闭后接收拿到零值+false；range 自动结束
chan<- T 只发 / <-chan T 只收
worker pool：jobs 关闭 → worker range 退出 → wg.Wait → close(results)
死锁/泄漏：每个 goroutine 必须有退出路径
```

---

## 11.11 练习

1. 用 5 个 goroutine 各自计算 `1..i` 的和（i=1..5），把结果通过 channel 发给主 goroutine，汇总输出总和。
2. 写一个函数 `merge(chs ...<-chan int) <-chan int` 把多个 channel 的输出合并到一个新 channel（fan-in 的基础版），当所有输入都关闭后关闭输出。
3. 修改 worker pool 让每个 worker 记录自己处理了多少任务，并用 `-race`（如果环境支持）或结果断言检查正确性。
4. 下面的代码为什么会死锁？给出修复：
   ```go
   func main() {
       ch := make(chan int)
       ch <- 1
       fmt.Println(<-ch)
   }
   ```
5. 从已关闭的 channel 连续读取会发生什么？写入已关闭的 channel 呢？重复 close 呢？
6. 解释 `wg.Add(1)` 放在 `go func() { wg.Add(1); ... }()` 里为什么危险。

<details>
<summary>参考答案</summary>

```go
// 1
func main() {
    ch := make(chan int, 5)
    for i := 1; i <= 5; i++ {
        go func(n int) { ch <- n * (n + 1) / 2 }(i)
    }
    total := 0
    for i := 0; i < 5; i++ { total += <-ch }
    fmt.Println(total) // 1+3+6+10+15 = 35
}

// 2
func merge(chs ...<-chan int) <-chan int {
    out := make(chan int)
    var wg sync.WaitGroup
    for _, ch := range chs {
        wg.Go(func() {
            for v := range ch { out <- v }
        })
    }
    go func() { wg.Wait(); close(out) }()
    return out
}

// 3
// 在 worker 外声明 var processed atomic.Int64，worker 每处理一个任务 processed.Add(1)，
// 全部完成后断言 processed.Load() == int64(len(jobs))。汇总最好用 channel 收集每条 result。

// 4
// 同一 goroutine 向无缓冲 channel 发送会一直阻塞，永远到不了下一行的接收。
// 修复：go func(){ ch <- 1 }() 并在主 goroutine <-ch；或改成有缓冲 make(chan int, 1)。

// 5
// 从已关闭读：缓冲数据读完后立即返回零值 + ok=false，不阻塞不 panic，可无限次读。
// 向已关闭写：panic: send on closed channel。
// 重复 close：panic: close of closed channel。

// 6
// wg.Wait() 可能在某个 goroutine 来得及执行 wg.Add(1) 之前看到计数为 0 而返回，
// 把部分 goroutine 漏掉（数据竞争 + 结果错误）。Add 必须在启动 goroutine 前或在 Wait 之前完成。
```

</details>

---

**下一章** → [`12-select锁与原子操作.md`](../12-select锁与原子操作/12-select锁与原子操作.md)
