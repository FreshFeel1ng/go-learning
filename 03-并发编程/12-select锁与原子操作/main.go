// 第 12 章配套代码：select、锁与原子操作
// 运行（在本目录）：go run .
package main

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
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
// 1. select：同时等待多个 channel

// selectDemo 在两个 channel 间等待，谁先到处理谁
func selectDemo() string {
	fast := make(chan string, 1)
	slow := make(chan string, 1)
	fast <- "fast"
	// slow 永远不会有值
	select {
	case v := <-fast:
		return v
	case v := <-slow:
		return v
	}
}

// 超时控制：等待结果最多 timeout
func withTimeout(work chan int, timeout time.Duration) (result string) {
	select {
	case v := <-work:
		return fmt.Sprintf("完成: %d", v)
	case <-time.After(timeout):
		return "超时"
	}
}

// 用 done channel 取消（比 time.After 更适合手动控制）
func cancellable(done <-chan struct{}) string {
	select {
	case <-done:
		return "已取消"
	case <-time.After(50 * time.Millisecond):
		return "正常完成"
	}
}

// 空的 select{} 永远阻塞（在 goroutine 中可用来永久挂起，但很少这样写）

// ─────────────────────────────────────────────
// 2. Mutex 互斥锁

type SafeCounter struct {
	mu sync.Mutex // 零值可用；不要拷贝含锁的结构体（用指针）
	n  int
}

func (c *SafeCounter) Inc() {
	c.mu.Lock()
	defer c.mu.Unlock() // defer 确保即使 panic 也会解锁
	c.n++
}

func (c *SafeCounter) Value() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// ─────────────────────────────────────────────
// 3. RWMutex 读写锁

type SafeCache struct {
	mu   sync.RWMutex
	data map[string]int
}

func NewSafeCache() *SafeCache { return &SafeCache{data: make(map[string]int)} }

func (c *SafeCache) Get(k string) (int, bool) {
	c.mu.RLock() // 读锁：多个读者可同时持有
	defer c.mu.RUnlock()
	v, ok := c.data[k]
	return v, ok
}

func (c *SafeCache) Set(k string, v int) {
	c.mu.Lock() // 写锁：独占，与所有读/写互斥
	defer c.mu.Unlock()
	c.data[k] = v
}

// ─────────────────────────────────────────────
// 4. sync.Once：只执行一次（单例/一次性初始化）

var (
	once     sync.Once
	instance *SafeCache
	initRuns atomic.Int32
)

func GetCache() *SafeCache {
	once.Do(func() {
		initRuns.Add(1)
		instance = NewSafeCache()
	})
	return instance
}

// ─────────────────────────────────────────────
// 5. atomic：无锁计数器

type AtomicCounter struct {
	n atomic.Int64
}

func (c *AtomicCounter) Inc()         { c.n.Add(1) }
func (c *AtomicCounter) Add(d int64)  { c.n.Add(d) }
func (c *AtomicCounter) Value() int64 { return c.n.Load() }

// CAS 无锁更新：CompareAndSwap 只有当当前值等于 old 才换成 new
func casAdd(addr *atomic.Int64, delta int64) bool {
	for {
		old := addr.Load()
		if addr.CompareAndSwap(old, old+delta) {
			return true
		}
		// 被其他 goroutine 抢先改了，重新读取再试
	}
}

// ─────────────────────────────────────────────
// 6. 原子值存指针 atomic.Pointer（Go 1.19+）

type Config struct {
	Host string
	Port int
}

func atomicPointerDemo() *Config {
	var cfg atomic.Pointer[Config]
	cfg.Store(&Config{Host: "localhost", Port: 8080})
	old := cfg.Load()
	cfg.Store(&Config{Host: "example.com", Port: 443})
	return old // 返回旧值验证不受影响
}

// ─────────────────────────────────────────────
// 7. sync.Pool：临时对象复用，减少 GC 压力

type BigBuf struct {
	data [1024]byte
}

func poolDemo() int {
	var pool = sync.Pool{
		New: func() any { return new(BigBuf) },
	}
	// 取一个（池空则调用 New）
	b := pool.Get().(*BigBuf)
	b.data[0] = 42
	// 用完放回（注意：放回后不要继续持有引用；池里的对象可能随时被 GC 清掉）
	pool.Put(b)
	got := pool.Get().(*BigBuf)
	// 刚刚放回的很可能被拿回来，但语义上 sync.Pool 不保证一定拿到同一个对象
	// ⚠️ sync.Pool 不是缓存，不保证数据持久
	got.data[0] = 0 // 放回前清理，避免把旧值带给下一个使用者
	pool.Put(got)
	return 1
}

// ─────────────────────────────────────────────
// 8. sync.Map：并发安全 map（适合读多写少、键集合稳定的场景）

func syncMapDemo() int {
	var m sync.Map
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Go(func() { m.Store("key", i) })
	}
	wg.Wait()
	_, ok := m.Load("key")
	m.Store("counter", 0)
	m.LoadOrStore("counter", 1) // 已存在，不覆盖
	count := 0
	m.Range(func(k, v any) bool { count++; return true })
	return count + boolToInt(ok)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ─────────────────────────────────────────────
// 9. 避免死锁：固定锁顺序

type Account struct {
	id  int
	mu  sync.Mutex
	bal int64
}

func (a *Account) Balance() int64 { a.mu.Lock(); defer a.mu.Unlock(); return a.bal }

// 转账按账户 ID 排序加锁，避免 A→B 与 B→A 并发时互相等待
func transfer(from, to *Account, amount int64) error {
	if amount <= 0 {
		return fmt.Errorf("金额必须为正")
	}
	first, second := from, to
	if first.id > second.id {
		first, second = second, first
	}
	first.mu.Lock()
	defer first.mu.Unlock()
	second.mu.Lock()
	defer second.mu.Unlock()
	if from.bal < amount {
		return fmt.Errorf("余额不足")
	}
	from.bal -= amount
	to.bal += amount
	return nil
}

func main() {
	fmt.Println("=== 第 12 章：select、锁与原子操作 ===")

	// ─────────────────────────────────────────────
	section("1. select 多路复用")
	check("select 选择已就绪的分支", selectDemo(), "fast")

	work := make(chan int, 1)
	check("没人发送时超时返回兜底", withTimeout(work, time.Second), "超时") // 无缓冲不会成功，等待 1 秒后超时

	// 更快更可控的超时：先发送再等短超时
	quick := make(chan int, 1)
	quick <- 7
	check("有结果立即返回", withTimeout(quick, 10*time.Millisecond), "完成: 7")

	slowOne := make(chan int) // 永远不会发送
	check("超时返回兜底", withTimeout(slowOne, 10*time.Millisecond), "超时")

	// done 取消
	done := make(chan struct{})
	go func() { time.Sleep(5 * time.Millisecond); close(done) }()
	check("done 被取消", cancellable(done), "已取消")

	// select default：非阻塞
	empty := make(chan int)
	select {
	case v := <-empty:
		check("不会收到", v, 0)
	default:
		fmt.Println("  ✅ default 分支：没有就绪的 channel 时不阻塞")
	}

	// 循环 + select + done：优雅退出
	// 模式：生产者用 select 同时监听“发送数据”和“收到取消信号”；消费者收集完主动 close(quit) 广播取消。
	quit := make(chan struct{})
	dataCh := make(chan int) // 无缓冲
	received := []int{}
	var wg sync.WaitGroup
	wg.Go(func() {
		defer close(dataCh) // 唯一的生产者负责关闭
		for i := 1; i <= 5; i++ {
			select {
			case dataCh <- i:
			case <-quit:
				fmt.Println("  生产者被通知退出")
				return
			}
		}
	})
	for i := 0; i < 5; i++ {
		v, ok := <-dataCh
		if !ok {
			break
		}
		received = append(received, v)
	}
	check("select 循环收到 5 个值", received, []int{1, 2, 3, 4, 5})
	close(quit) // 广播退出信号（此时生产者可能已经结束，close 仍然安全）
	wg.Wait()   // 等 dataCh 被生产者 defer close 后再继续，避免用到未关闭的通道

	// 多 channel 就绪时 select 随机挑选（公平性），不能假设优先级
	chA := make(chan string, 1)
	chB := make(chan string, 1)
	got := map[string]bool{}
	for i := 0; i < 40; i++ {
		chA <- "A"
		chB <- "B"
		select {
		case v := <-chA:
			got[v] = true
			<-chB // 清掉本轮未选中的另一个，避免缓冲区残留
		case v := <-chB:
			got[v] = true
			<-chA
		}
	}
	check("两个就绪分支都可能被选中", len(got), 2)

	// ─────────────────────────────────────────────
	section("2. Mutex：修复并发计数器")
	c := &SafeCounter{}
	var wg2 sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg2.Go(func() {
			for j := 0; j < 100; j++ {
				c.Inc()
			}
		})
	}
	wg2.Wait()
	check("Mutex 保护后 100×100 次自增不丢失", c.Value(), 10000)

	// 不可重入：同一个 goroutine 重复 Lock 会死锁。需要通过设计避免（辅助函数不加锁等）
	// 不要拷贝锁；传 *SafeCounter 而不是 SafeCounter。
	// go vet 会警告 copying lock value。

	// ─────────────────────────────────────────────
	section("3. RWMutex：读多写少")
	cache := NewSafeCache()
	// 并发写 + 并发读
	var rw sync.WaitGroup
	for i := 0; i < 20; i++ {
		rw.Go(func() { cache.Set(fmt.Sprintf("k%d", i), i) })
	}
	rw.Wait()
	sum := atomic.Int64{}
	for i := 0; i < 20; i++ {
		rw.Go(func() {
			if v, ok := cache.Get(fmt.Sprintf("k%d", i)); ok {
				sum.Add(int64(v))
			}
		})
	}
	rw.Wait()
	check("RWMutex 保护并发读写", int(sum.Load()), 190)
	_, ok := cache.Get("不存在")
	check("读取不存在的键返回 false", ok, false)

	// ─────────────────────────────────────────────
	section("4. sync.Once：多 goroutine 只初始化一次")
	var owg sync.WaitGroup
	for i := 0; i < 50; i++ {
		owg.Go(func() { _ = GetCache() })
	}
	owg.Wait()
	check("50 个并发调用 Do 只执行了 1 次", initRuns.Load(), int32(1))
	check("所有调用拿到同一个实例", GetCache() == instance, true)

	// ─────────────────────────────────────────────
	section("5. atomic：无锁计数")
	ac := &AtomicCounter{}
	var awg sync.WaitGroup
	for i := 0; i < 100; i++ {
		awg.Go(func() {
			for j := 0; j < 100; j++ {
				ac.Inc()
			}
		})
	}
	awg.Wait()
	check("atomic 无锁自增结果正确", ac.Value(), int64(10000))
	ac.Add(5)
	check("Add 加任意值", ac.Value(), int64(10005))

	var x atomic.Int64
	check("CompareAndSwap 成功", x.CompareAndSwap(0, 10), true)
	check("CompareAndSwap 失败（期望值不匹配）", x.CompareAndSwap(0, 20), false)
	check("值仍是 10", x.Load(), int64(10))
	check("Swap 替换并返回旧值", []int64{x.Swap(99), x.Load()}, []int64{10, 99})
	var cnt atomic.Int64
	var casWg sync.WaitGroup
	for i := 0; i < 50; i++ {
		casWg.Go(func() { casAdd(&cnt, 2) })
	}
	casWg.Wait()
	check("CAS 循环累加", cnt.Load(), int64(100))

	// atomic.Bool / atomic.Value / atomic.Pointer
	var flag atomic.Bool
	flag.Store(true)
	check("atomic.Bool", flag.Load(), true)

	// ─────────────────────────────────────────────
	section("6. atomic.Pointer：并发安全地替换配置")
	old := atomicPointerDemo()
	check("旧的配置快照仍可读", []any{old.Host, old.Port}, []any{"localhost", 8080})

	// ─────────────────────────────────────────────
	section("7. sync.Pool")
	check("sync.Pool 基本使用", poolDemo(), 1)

	// ─────────────────────────────────────────────
	section("8. sync.Map")
	check("sync.Map 并发写入后元素个数（key, counter 等）", syncMapDemo() >= 2, true)

	// 普通 map + RWMutex 是更通用的组合；sync.Map 适合键集合相对固定且读远多于写的场景

	// ─────────────────────────────────────────────
	section("9. 多把锁的死锁避免：按 ID 排序加锁")
	a := &Account{id: 1, bal: 1000}
	b := &Account{id: 2, bal: 1000}
	var tw sync.WaitGroup
	for i := 0; i < 10; i++ {
		tw.Go(func() { _ = transfer(a, b, 10) })
		tw.Go(func() { _ = transfer(b, a, 10) })
	}
	tw.Wait()
	check("并发双向转账后总余额不变", a.Balance()+b.Balance(), int64(2000))
	// 注意：上面的既有 a→b 又有 b→a，如果 transfer 不排序锁顺序就可能死锁；按 id 排序后安全。
	fmt.Printf("  a=%d b=%d\n", a.Balance(), b.Balance())

	// 余额不足返回错误
	err := transfer(a, b, 1_000_000)
	check("余额不足返回错误", err != nil, true)

	// ─────────────────────────────────────────────
	section("10. 其他小知识")
	// sync.WaitGroup、sync.Mutex、sync.RWMutex、sync.Once、sync.Cond（条件变量，少用）
	// Go 1.21+ 还有 OnceFunc、OnceValue 简化版本
	onceFn := sync.OnceValue(func() int { initRuns.Add(100); return 7 })
	check("OnceValue 只计算一次", []int{onceFn(), onceFn()}, []int{7, 7})
	check("OnceValue 内部只执行一次", initRuns.Load() >= 101, true)

	// 排序验证
	xs := []int{3, 1, 2}
	slices.Sort(xs)
	check("排序", xs, []int{1, 2, 3})

	fmt.Println("\n🎉 第 12 章配套示例全部通过")
}
