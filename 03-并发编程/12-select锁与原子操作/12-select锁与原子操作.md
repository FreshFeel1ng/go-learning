# 第 12 章　select、锁与原子操作

> 配套代码：[`main.go`](main.go)
> 运行（在本目录）：`go run .`
> 运行（在项目根目录）：`go run ./03-并发编程/12-select锁与原子操作`

第 11 章用 channel 传递数据；这一章讲**多路等待**（select）和**共享内存的同步**（Mutex、atomic、Once、Pool、Map）。

---

## 12.1 select：同时等待多个 channel

`select` 像专门用于 channel 的 `switch`，同时监听多个发送/接收操作，**哪个先就绪就执行哪个**：

```go
select {
case v := <-ch1:
    // ch1 有数据可读
case ch2 <- x:
    // ch2 可以发送（缓冲区有空位或有接收者）
case <-done:
    // 取消/完成信号
default:
    // 没有任何分支就绪时立刻执行
}
```

规则：

1. 所有 case 的 channel 表达式都会被求值一次。
2. 如果多个 case 同时就绪，随机选一个（伪随机，保证公平），**不要依赖优先级**。
3. 永远没就绪的分支就阻塞；只有 `default` 时永不阻塞；`select {}`（无分支）永远阻塞。
4. 对 **nil channel** 的收发永远不就绪，所以在 select 中把某个变量设为 nil 可以“禁用”对应分支（动态增删监听的 channel 技巧）。
5. 只处理 channel 操作；case 里可以写发送或接收，接收也可以带 `v, ok := <-ch`。

### 超时

```go
select {
case v := <-work:
    return v, nil
case <-time.After(timeout):
    return 0, errors.New("timeout")
}
```

`time.After(d)` 返回 `<-chan time.Time`，到时发送一个时间值。在**循环里反复使用 `time.After`** 会在超时没触发前不断创建定时器（Go 1.23 前有 GC 延迟问题）；大量循环场景用 `time.NewTimer` + `Reset`，或干脆用 context（第 13 章）。一次性等待用 `time.After` 没问题。

### 取消 / 广播

```go
quit := make(chan struct{})
...
select {
case dataCh <- i:
case <-quit:
    return // 收到取消信号退出
}
...
close(quit) // 广播给所有监听者
```

`context.Context.Done()` 本质上也是这样一个 channel（第 13 章）。`close(quit)` 会唤醒所有等待者，且可以安全地多次读取。

### default：非阻塞

```go
select {
case ch <- v:
    // 发送成功
default:
    // 缓冲区满或没人接收，立即返回，不阻塞
}
```

常用于：尝试非阻塞写入、用 `default` 避免死锁、轮询多个 channel、把 select 当 while 循环中的节流。⚠️ 空 channel 上 `select { case <-ch: ... default: ... }` 每次都走 default，**用 select+default 轮询会忙等 CPU**，通常应加 `time.Sleep`/ticker 或直接用阻塞 select。

### for-select 循环

最常见的常驻 goroutine 形态：

```go
for {
    select {
    case msg := <-in:
        handle(msg)
    case <-ticker.C:
        flush()
    case <-ctx.Done():
        return // 优雅退出
    }
}
```

必须有明确的退出条件（ctx.Done、closed channel 读到 ok=false、return）。

---

## 12.2 数据竞争（race condition）

多个 goroutine 同时访问同一内存位置，至少有一个是写，且没有同步，就是数据竞争。结果不可预测（丢失更新、读到撕裂的值），`go run -race` 能检测（需要 CGO，本机无 gcc 不能启用，文档保留知识）。

```go
// ❌ 有数据竞争：100 个 goroutine 并发 counter++
var counter int
for i := 0; i < 100; i++ {
    go func() { counter++ }()
}
// counter++ 不是原子操作：读-改-写三步可能交错，最终值 < 100
```

修复方式：锁（Mutex）、原子操作（atomic）、channel 串行化，或避免共享（每个 goroutine 自己的局部变量最后汇总）。

---

## 12.3 sync.Mutex：互斥锁

```go
type SafeCounter struct {
    mu sync.Mutex
    n  int
}

func (c *SafeCounter) Inc() {
    c.mu.Lock()
    defer c.mu.Unlock() // 推荐：即使 panic 也解锁
    c.n++
}
```

要点：

- **零值可用**：`var mu sync.Mutex` 无需初始化。
- **不能重入**：同一个 goroutine 连续 `Lock()` 两次会永久阻塞（自己等自己）。不要在已持有锁时调用会再次加锁的函数。
- **不能拷贝**：`mu2 := mu` 或把含锁结构体按值传给函数/作为值接收者/放进接口值，都会复制锁，锁失去保护意义。实践：**方法用指针接收者、传 `*T`**。`go vet` 的 copylocks 会报警，`go test` 自带 vet 也会检查。
- **defer Unlock** 是惯用法，但超热点代码手动 unlock 有时更快；务必保证所有路径都解锁。
- **锁的粒度**：临界区尽量小（只包住共享数据的读写），但别把一次业务操作拆成多次锁导致竞态。不要持有锁做网络 IO、文件 IO、调用未知回调。
- 只保护需要同步的数据；永远用同一把锁保护同一组不变量。

---

## 12.4 sync.RWMutex：读写锁

- `RLock()/RUnlock()`：读锁，多个读者可以**同时**持有（共享）。
- `Lock()/Unlock()`：写锁，独占，与所有读者和写者互斥。
- 适用：**读远多于写**、读操作耗时较长、且读操作不能并发修改状态。普通读也是 `RLock` 会带来额外的原子计数开销；读多写少不明显时普通 Mutex 已足够。

```go
func (c *SafeCache) Get(k string) (int, bool) {
    c.mu.RLock(); defer c.mu.RUnlock()
    v, ok := c.data[k]; return v, ok
}
func (c *SafeCache) Set(k string, v int) {
    c.mu.Lock(); defer c.mu.Unlock()
    c.data[k] = v
}
```

⚠️ 在持有读锁时**不能**再获取写锁（升级锁会死锁）；读锁内也不应修改 map（并发地读中写 map 会 fatal）。写者可能饥饿（持续有新读者时 Go 的 RWMutex 有写优先策略缓解，但不要依赖它保证实时性）。

---

## 12.5 sync.Once：只执行一次

```go
var (
    once     sync.Once
    instance *SafeCache
)

func GetCache() *SafeCache {
    once.Do(func() { instance = NewSafeCache() })
    return instance
}
```

- 多个 goroutine 同时调用 `Do`，**只有一个**会执行函数，其他阻塞到它完成再返回（保证完成后才返回，所以懒初始化线程安全）。
- 之后所有调用都不再执行函数。即使函数 panic，Once 也算“已执行”（Go 1.21 之前 panic 时 Once 不会重试，Go 1.21+ 只对 OnceFunc/OnceValue 等有不同行为，标准 `Once.Do` 仍只尝试一次并向外传播 panic）。
- 用于单例、一次性配置加载、只执行一次的初始化。
- Go 1.21+ 便捷版：`onceFunc := sync.OnceFunc(f)`（只执行一次无返回）、`sync.OnceValue(f)`（返回值）、`sync.OnceValues(f)`（两个返回值）。示例展示了 `OnceValue`。

⚠️ 传值拷贝 Once 同样无效；包里用包级变量。

---

## 12.6 sync/atomic：原子操作

对于简单计数器/标志位，原子操作比锁开销小。Go 1.19+ 推荐**类型化原子类型**（旧写法 `atomic.AddInt64(&x, 1)` 仍存在）：

```go
var n atomic.Int64
n.Add(1)
n.Load()
n.Store(5)
n.Swap(9)
n.CompareAndSwap(old, new)
```

| 类型 | 方法 |
| --- | --- |
| `atomic.Int32/Int64` | Add, Load, Store, Swap, CompareAndSwap |
| `atomic.Uint32/Uint64` | 同上 |
| `atomic.Bool` | Load, Store, Swap, CompareAndSwap |
| `atomic.Pointer[T]` | Load, Store, Swap, CompareAndSwap（泛型，无类型断言） |
| `atomic.Value` | 只能存同一具体类型，读无需断言（性能稍差） |

**CAS（Compare-And-Swap）**：仅当当前值等于期望值时才替换并返回 true，否则返回 false。用循环实现无锁更新：

```go
func casAdd(addr *atomic.Int64, delta int64) bool {
    for {
        old := addr.Load()
        if addr.CompareAndSwap(old, old+delta) { return true }
        // 被别人抢先改过，重新读取重试
    }
}
```

使用约束：

- 不要直接对 atomic 类型做普通读写 `n++`；必须用方法。
- atomic 变量不能拷贝（`go vet copylocks` 也会检查）。应是包级、字段指针、或避免移动。
- 内存序：Go 的 atomic 默认提供顺序一致（sequentially consistent）语义；比 Java 简单，但普通变量的可见性仍需要同步。
- 优先用类型化 `atomic.Int64`，旧函数式 `atomic.AddInt64(&v, 1)` 在维护老代码时见到。

**原子操作只适合简单的值**：多个字段要一起保持一致不变式时用 Mutex；不要用 atomic 拼复杂的无锁数据结构，除非你确实知道自己在做什么。

---

## 12.7 sync.Pool：临时对象复用

```go
var bufPool = sync.Pool{
    New: func() any { return new(bytes.Buffer) },
}

b := bufPool.Get().(*bytes.Buffer)
b.Reset() // ⚠️ 取出的对象可能有旧数据，务必重置
// ... 使用 b ...
bufPool.Put(b)
```

- 目的是减少频繁的堆分配和 GC 压力，服务大量分配临时缓冲区的场景（`fmt`、`encoding/json`、`net/http` 内部都大量使用）。
- 取出的对象状态未知，使用前必须 Reset/清零。
- 放回的必须是可复用且不再被外部引用的对象。
- **不是缓存**：池里的对象可能在任意 GC 时被清空，不能用来保存需要持久的数据。
- 池是并发安全的。

---

## 12.8 sync.Map 与普通 map + RWMutex

Go 的普通 map 不能并发读写（运行时检测到会直接 fatal error: concurrent map read and map write，不能 recover）。

```go
var m sync.Map
m.Store(k, v)
v, ok := m.Load(k)
m.LoadOrStore(k, v)   // 不存在才存
m.LoadAndDelete(k)    // 读取并删除
v, loaded := m.LoadOrDelete(k) // 老 API
m.Delete(k)
m.Range(func(k, v any) bool { ... return true }) // 返回继续遍历
```

`sync.Map` 的键值都是 any，有类型断言开销，并且不提供 len（需要 Range 统计）。它的设计针对**键集合相对稳定、读多写少**场景（如缓存元数据）。绝大多数情况 **`map[K]V` + `sync.RWMutex`** 类型安全、更简单，应作为默认选择。Go 1.23 之后 sync.Map 内部有改进，但选型建议不变。

---

## 12.9 死锁的避免

多把锁时若不同的 goroutine 以不同顺序获取锁，可能：

```
goroutine A: 锁 acct1 → 等待锁 acct2
goroutine B: 锁 acct2 → 等待锁 acct1
```

经典解法：**全局固定的加锁顺序**。示例的 `transfer` 按账户 ID 排序后加锁：无论转账方向如何，都是先小 ID 后大 ID，不会循环等待。其他建议：

- 一把锁能解决就别用两把。
- 使用 `defer` 解锁。
- 带超时的尝试（Go 的 `sync.Mutex` 没有 TryLock 的常见用法其实有 `TryLock`，但少用）不如从设计上避免。
- 不在持有锁时调用可能获取其他锁的回调/外部代码。
- 可以在测试里启用 `go test -race`。

---

## 12.10 选型总览

| 需求 | 选择 |
| --- | --- |
| goroutine 间传数据、管道 | channel |
| 等多个 channel / 超时 / 取消信号 | select + context |
| 保护共享结构不能同时修改 | sync.Mutex（默认） |
| 读多写少共享 map/配置 | sync.RWMutex |
| 简单计数/标志 | atomic.Int64 / atomic.Bool |
| 一次性初始化 / 单例 | sync.Once / OnceValue |
| 复用临时对象降低 GC | sync.Pool |
| 键集稳定的高并发热点缓存 | sync.Map（否则 map+RWMutex） |
| 条件等待 | sync.Cond（少用，优先 channel） |

---

## 12.11 本章速记

```go
select { case v := <-ch: ...; case <-done: ...; default: ... }
多分支就绪随机选；nil channel 永远不就绪；select{} 永久阻塞
for { select { case <-ctx.Done(): return; ... } }  常驻循环标准形态
var mu sync.Mutex：零值可用、不可重入、不可拷贝、defer Unlock
RWMutex：RLock 多读者共享 / Lock 独占写
once.Do(f) 只执行一次；OnceValue 返回值版本
atomic.Int64：Add/Load/Store/Swap/CompareAndSwap
sync.Pool：复用临时对象，不是缓存，取出先 Reset
普通 map 并发读写 fatal；用 map+RWMutex 或 sync.Map
多锁按固定顺序（如 ID 排序）防止死锁
```

---

## 12.12 练习

1. 用 select + time.After 实现函数 `fetchWithTimeout(results <-chan string, d time.Duration) (string, error)`，超时返回错误。
2. 用 atomic.Int64 实现并发安全的计数器，并用 50 个 goroutine 各加 200 验证结果是 10000。
3. 写一个带缓存的 `fib(n int) int`（记忆化），用 sync.Mutex 或 sync.Once 保证并发安全。
4. 下面代码为什么可能死锁？如何修复？
   ```go
   var a, b sync.Mutex
   go func() { a.Lock(); b.Lock(); a.Unlock(); b.Unlock() }()
   go func() { b.Lock(); a.Lock(); b.Unlock(); a.Unlock() }()
   ```
5. 解释 `for { select { case v := <-ch: process(v); default: } }` 为什么不推荐。
6. `sync.Once.Do` 中执行的函数 panic 了会怎么样？后续调用 `Do` 还会再执行吗？

<details>
<summary>参考答案</summary>

```go
// 1
func fetchWithTimeout(results <-chan string, d time.Duration) (string, error) {
    select {
    case s := <-results:
        return s, nil
    case <-time.After(d):
        return "", errors.New("超时")
    }
}

// 2
var c atomic.Int64
var wg sync.WaitGroup
for i := 0; i < 50; i++ {
    wg.Go(func() { for j := 0; j < 200; j++ { c.Add(1) } })
}
wg.Wait()
fmt.Println(c.Load()) // 10000

// 3
type fibCache struct {
    mu sync.Mutex
    m  map[int]int
}
func (c *fibCache) fib(n int) int {
    c.mu.Lock(); defer c.mu.Unlock()
    if n < 2 { return n }
    if v, ok := c.m[n]; ok { return v }
    v := c.fib(n-1) + c.fib(n-2)   // ⚠️ 递归再次加锁会死锁！
    c.m[n] = v
    return v
}
// 上面的写法递归重入会死锁，改为：加锁锁内算好后再递归？更简单用只读/写完释放：
// 或者使用 sync.Once 包装每个值，或加锁读取缓存、解锁计算、加锁写回。
func (c *fibCache) fib(n int) int {
    if n < 2 { return n }
    c.mu.Lock()
    if v, ok := c.m[n]; ok { c.mu.Unlock(); return v }
    c.mu.Unlock()
    v := c.fib(n-1) + c.fib(n-2)
    c.mu.Lock(); c.m[n] = v; c.mu.Unlock()
    return v
}

// 4
// 两个 goroutine 获取 a、b 的两把锁的顺序相反，可能各自拿到一把并等待另一把。
// 修复：统一加锁顺序（如永远先 a 后 b）或只使用一把锁保护这两个资源。

// 5
// 当 ch 一直空时，每轮循环立即走到 default 然后立刻进入下一轮，占满一个 CPU 核心（忙等待）。
// 应去掉 default 让 select 阻塞等待，或加 time.Sleep/使用 ticker 限速。

// 6
// Do 中 f panic 时 panic 会传给调用 Do 的那个 goroutine；Once 仍会把自己标记为已完成（done 状态置位），
// 之后调用 Do 不会再次执行 f，直接返回。所以 f 内一定要处理好错误，不要依赖重试。
```

</details>

---

**下一章** → [`13-Context与并发模式.md`](../13-Context与并发模式/13-Context与并发模式.md)
