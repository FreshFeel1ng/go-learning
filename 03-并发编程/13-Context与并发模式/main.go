// 第 13 章配套代码：Context 与常见并发模式
// 运行（在本目录）：go run .
package main

import (
	"context"
	"errors"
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
// 1. context.WithCancel：手动取消，取消向下传播

func work(ctx context.Context, id int, results chan<- int) {
	defer close(results)
	select {
	case <-ctx.Done():
		fmt.Printf("  worker %d 收到取消: %v\n", id, ctx.Err())
	case <-time.After(5 * time.Millisecond):
		results <- id * 10
	}
}

// 取消传播：父 ctx 取消时子 ctx 也跟着取消
func cancelPropagation() bool {
	parent, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()
	child, cancelChild := context.WithCancel(parent)
	defer cancelChild()

	// 给子 ctx 派生一个孙 ctx
	grand, cancelGrand := context.WithCancel(child)
	defer cancelGrand()

	cancelParent() // 只取消父
	<-grand.Done() // 孙也会被取消
	<-child.Done()
	return errors.Is(grand.Err(), context.Canceled)
}

// ─────────────────────────────────────────────
// 2. context.WithTimeout / WithDeadline：超时控制

func slowOperation(ctx context.Context) (string, error) {
	select {
	case <-time.After(100 * time.Millisecond): // 模拟耗时 100ms 的操作
		return "完成", nil
	case <-ctx.Done(): // 超时或被取消
		return "", ctx.Err()
	}
}

// ─────────────────────────────────────────────
// 3. context.WithValue：传递请求域元数据

type ctxKey string // 自定义 key 类型，避免与其他包的 key 冲突

const requestIDKey ctxKey = "request-id"

func withRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

func handle(ctx context.Context) string {
	id, ok := ctx.Value(requestIDKey).(string)
	if !ok {
		return "未知请求"
	}
	return "处理请求 " + id
}

// ─────────────────────────────────────────────
// 4. 用 context 控制 worker：循环中检测取消

func workerLoop(ctx context.Context, jobs []int, handle func(int) int) []int {
	results := []int{}
	for _, job := range jobs {
		select {
		case <-ctx.Done():
			return results // 优雅退出，不泄漏 goroutine
		default:
			results = append(results, handle(job))
		}
	}
	return results
}

// ─────────────────────────────────────────────
// 5. pipeline（阶段间用 channel + context 取消）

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

func square(ctx context.Context, in <-chan int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out)
		for v := range in {
			select {
			case out <- v * v:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// ─────────────────────────────────────────────
// 6. fan-out / fan-in

// fanOut：把输入 channel 的数据分发给多个 worker（同一个输入 channel 被多个 goroutine 竞争读取）
func fanOut(ctx context.Context, in <-chan int, workers int) []<-chan int {
	outs := make([]<-chan int, workers)
	for i := 0; i < workers; i++ {
		out := make(chan int)
		outs[i] = out
		go func() {
			defer close(out)
			for v := range in {
				select {
				case out <- v * 2:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	return outs
}

// fanIn：把多个 channel 合并成一个（直到所有输入关闭）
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

// ─────────────────────────────────────────────
// 7. worker pool + context 取消 + 结果汇总

type Task struct {
	ID  int
	Dur time.Duration // 模拟耗时
}

type Outcome struct {
	ID  int
	Err error
}

func runPool(ctx context.Context, tasks []Task, workers int) []Outcome {
	taskCh := make(chan Task)
	outCh := make(chan Outcome, len(tasks))

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range taskCh {
				select {
				case <-time.After(t.Dur):
					outCh <- Outcome{ID: t.ID}
				case <-ctx.Done():
					outCh <- Outcome{ID: t.ID, Err: ctx.Err()}
					return // 取消后这个 worker 不再接任务
				}
			}
		}()
	}

	go func() { // 生产者：注意取消时停止投递
		defer close(taskCh)
		for _, t := range tasks {
			select {
			case taskCh <- t:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() { wg.Wait(); close(outCh) }()

	out := []Outcome{}
	for o := range outCh {
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b Outcome) int { return a.ID - b.ID })
	return out
}

// ─────────────────────────────────────────────
// 8. 超时重试（带 context 和退避）

var errTransient = errors.New("临时错误")

func withRetry(ctx context.Context, attempts int, delay time.Duration, op func(attempt int) error) (int, error) {
	var lastErr error
	for i := 1; i <= attempts; i++ {
		if err := ctx.Err(); err != nil {
			return i - 1, err // 上下文已取消，不再重试
		}
		if err := op(i); err == nil {
			return i, nil
		} else {
			lastErr = err
		}
		if i == attempts {
			break
		}
		timer := time.NewTimer(delay) // 指数退避可以 delay *= 2
		select {
		case <-ctx.Done():
			timer.Stop()
			return i, ctx.Err()
		case <-timer.C:
		}
	}
	return attempts, lastErr
}

// ─────────────────────────────────────────────
// 9. 限流：带缓冲 channel 当信号量 / time.Ticker

func rateLimited(ctx context.Context, jobs []int, limit int) []int {
	sem := make(chan struct{}, limit) // 同时最多 limit 个在跑
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := []int{}

	for _, j := range jobs {
		select {
		case sem <- struct{}{}: // 获取许可（满则等待）
		case <-ctx.Done():
			wg.Wait()
			slices.Sort(done)
			return done
		}
		wg.Add(1)
		go func(job int) {
			defer wg.Done()
			defer func() { <-sem }() // 释放许可
			mu.Lock()
			done = append(done, job)
			mu.Unlock()
		}(j)
	}
	wg.Wait()
	slices.Sort(done)
	return done
}

// ticker 节流：每隔固定时间执行一次
func tickerDemo(ctx context.Context) []int {
	ticker := time.NewTicker(2 * time.Millisecond)
	defer ticker.Stop() // 必须 Stop 释放资源（Go 1.23 前未 Stop 的 ticker 不会被 GC 回收）
	out := []int{}
	for i := 0; i < 3; i++ {
		select {
		case <-ctx.Done():
			return out
		case <-ticker.C:
			out = append(out, i)
		}
	}
	return out
}

// ─────────────────────────────────────────────
// 10. errgroup 思想：手写简化版（不依赖第三方包）

type firstError struct {
	once   sync.Once
	err    error
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// 简版 group：任一任务返回错误时取消其余任务，最终返回第一个错误
func runGroup(parent context.Context, fns ...func(ctx context.Context) error) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	g := &firstError{cancel: cancel}
	for _, fn := range fns {
		g.wg.Add(1)
		go func(fn func(context.Context) error) {
			defer g.wg.Done()
			if err := fn(ctx); err != nil {
				g.once.Do(func() {
					g.err = err
					g.cancel() // 通知其他兄弟任务：别干了
				})
			}
		}(fn)
	}
	g.wg.Wait()
	return g.err
}

type AppConfig struct {
	Port int
	Name string
}

func Load(ctx context.Context) (*AppConfig, error) {
	select {
	case <-time.After(5 * time.Millisecond):
		return &AppConfig{Port: 8080, Name: "demo"}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func QueryDB(ctx context.Context) (string, error) {
	select {
	case <-time.After(3 * time.Millisecond):
		return "rows", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// 组合：并发启动相互独立的初始化任务，全部完成后才继续
func initialize(ctx context.Context) (*AppConfig, string, error) {
	var cfg *AppConfig
	var db string
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	fail := func(err error) {
		errOnce.Do(func() { firstErr = err })
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		c, err := Load(ctx)
		if err != nil {
			fail(err)
			return
		}
		cfg = c
	}()
	go func() {
		defer wg.Done()
		d, err := QueryDB(ctx)
		if err != nil {
			fail(err)
			return
		}
		db = d
	}()
	wg.Wait()
	if firstErr != nil {
		return nil, "", firstErr
	}
	return cfg, db, nil
}

func main() {
	fmt.Println("=== 第 13 章：Context 与并发模式 ===")

	// ─────────────────────────────────────────────
	section("1. context.Background / TODO 与 WithCancel")
	// Background 是根 context：永不取消、没有值、没有截止时间。不要把它存进结构体字段。
	root := context.Background()
	check("Background 没有 deadline", func() bool { _, ok := root.Deadline(); return ok }(), false)
	check("Background 的 Done 是 nil channel", root.Done() == nil, true)
	check("Background 的 Err 是 nil", root.Err() == nil, true)

	ctx, cancel := context.WithCancel(context.Background())
	resCh := make(chan int, 1)
	told := make(chan struct{})
	go func() {
		defer close(told)
		work(ctx, 1, resCh)
	}()
	cancel() // 立即取消，不等它完成；同时必须调用 cancel 释放资源
	<-told
	check("取消后 worker 收到 ctx.Err() == context.Canceled", ctx.Err(), context.Canceled)
	_, ok := <-resCh
	check("被取消的 worker 没产出结果并关闭了 channel", ok, false)

	check("取消向下传播到所有派生 context", cancelPropagation(), true)

	// ─────────────────────────────────────────────
	section("2. WithTimeout / WithDeadline")
	// 30ms 超时，但操作耗时 100ms → DeadlineExceeded
	timeoutCtx, cancelTimeout := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancelTimeout()
	start := time.Now()
	_, err := slowOperation(timeoutCtx)
	elapsed := time.Since(start)
	check("超时返回 DeadlineExceeded", errors.Is(err, context.DeadlineExceeded), true)
	check("ctx.Err() 也是 DeadlineExceeded", timeoutCtx.Err(), context.DeadlineExceeded)
	check("超时在约 30ms 触发（宽松判断 < 100ms）", elapsed < 100*time.Millisecond, true)
	fmt.Println("  耗时：", elapsed.Round(time.Millisecond))
	fmt.Println("  ctx.Done() 已关闭：", timeoutCtx.Done() != nil)

	// 1 秒超时对 100ms 的操作足够
	enough, cancelEnough := context.WithTimeout(context.Background(), time.Second)
	defer cancelEnough()
	res, err := slowOperation(enough)
	check("超时前完成", []any{res, err == nil}, []any{"完成", true})
	check("完成后 Err() 仍为 nil（cancel 尚未调用）", enough.Err() == nil, true)

	// 手动取消 WithTimeout 的 ctx：使用 defer cancel() 是好习惯，否则计时器在溢出前一直占用资源
	cancelEnough()
	check("手动 cancel 后 Err() == Canceled（而不是 DeadlineExceeded）", enough.Err(), context.Canceled)

	// WithDeadline：指定绝对时间
	deadline, cancelDeadline := context.WithDeadline(context.Background(), time.Now().Add(50*time.Millisecond))
	defer cancelDeadline()
	d, ok := deadline.Deadline()
	check("Deadline 返回截止时间", []any{ok, d.After(time.Now())}, []any{true, true})

	// ─────────────────────────────────────────────
	section("3. WithValue：只放请求域的元数据")
	reqCtx := withRequestID(context.Background(), "req-123")
	check("取出请求 ID", handle(reqCtx), "处理请求 req-123")
	check("没有存值的 context 返回 nil", root.Value(requestIDKey) == nil, true)
	check("key 类型不匹配返回 nil（自定义 key 类型防止冲突）", reqCtx.Value("request-id") == nil, true)

	// 派生链上的值可以被下层读到
	child := context.WithValue(reqCtx, ctxKey("role"), "admin")
	check("子 ctx 继承父的值", child.Value(requestIDKey), "req-123")
	check("子 ctx 自己的值", child.Value(ctxKey("role")), "admin")
	check("父 ctx 看不到子的值", reqCtx.Value(ctxKey("role")) == nil, true)

	// WithValue 不应传业务参数/可选参数（会让函数签名失去意义、类型断言易错）；只适合 traceID、用户身份、认证信息这类请求范围元数据。
	// key 用自定义类型防止不同包用相同字符串冲突。

	// ─────────────────────────────────────────────
	section("4. 可取消的循环")
	jobs := []int{1, 2, 3, 4, 5}
	// 可取消的循环：在已取消的 ctx 上，workerLoop 在处理任何任务前就退出
	cancelCtx, stop := context.WithCancel(context.Background())
	stop()
	afterCancel := workerLoop(cancelCtx, jobs, func(x int) int { return x * x })
	check("已取消的 ctx 不处理任何任务", len(afterCancel), 0)
	// 正常的 ctx：全部处理
	check("未取消时处理全部任务", workerLoop(context.Background(), jobs, func(x int) int { return x * x }), []int{1, 4, 9, 16, 25})
	fmt.Println("  提示：不要对“取消和执行的竞争”结果做断言（可能取消生效也可能任务已先完成）；应设计与时间无关的确定性测试")

	// ─────────────────────────────────────────────
	section("5. pipeline")
	check("pipeline：生成 → 平方", sumInts(square(context.Background(), gen(context.Background(), 1, 2, 3, 4, 5))), 55)

	// ─────────────────────────────────────────────
	section("6. fan-out / fan-in")
	fctx := context.Background()
	// 先做 fan-out（此时需要把输入先放进去，否则多个 worker 竞争一个空输入）
	src := make(chan int, 6)
	for i := 1; i <= 6; i++ {
		src <- i
	}
	close(src)
	outs := fanOut(fctx, src, 3)
	merged := fanIn(fctx, outs...)
	got := []int{}
	for v := range merged {
		got = append(got, v)
	}
	slices.Sort(got)
	check("fan-out 到 3 个 worker 再 fan-in，全部元素不丢不重", got, []int{2, 4, 6, 8, 10, 12})

	// ─────────────────────────────────────────────
	section("7. worker pool + context 取消")
	// 全部成功
	okCtx, okCancel := context.WithTimeout(context.Background(), time.Second)
	defer okCancel()
	// 用很短的假任务避免实际耗时
	fastTasks := []Task{{ID: 1, Dur: time.Millisecond}, {ID: 2, Dur: time.Millisecond}, {ID: 3, Dur: time.Millisecond}}
	outcomes := runPool(okCtx, fastTasks, 2)
	check("3 个任务全部成功", []any{len(outcomes), outcomes[0].Err == nil, outcomes[2].ID}, []any{3, true, 3})

	// 超时取消：任务耗时 200ms 但 ctx 只有 20ms 超时
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer shortCancel()
	slowTasks := []Task{{ID: 1, Dur: 200 * time.Millisecond}, {ID: 2, Dur: 200 * time.Millisecond}, {ID: 3, Dur: 200 * time.Millisecond}}
	outcomes = runPool(shortCtx, slowTasks, 2)
	// 至少一个任务会以超时错误结束；有的任务可能还没被投递到（生产者退出），总数可能小于 3
	hasDeadline := false
	for _, o := range outcomes {
		if errors.Is(o.Err, context.DeadlineExceeded) {
			hasDeadline = true
		}
	}
	check("超时后至少一个任务以 DeadlineExceeded 结束", hasDeadline, true)
	fmt.Printf("  实际返回 %d 条结果（取消时未开始的任务可能不产生结果）\n", len(outcomes))

	// ─────────────────────────────────────────────
	section("8. 超时重试")

	attemptsSeen := 0
	ctxWithTimeout, cancelRetry := context.WithTimeout(context.Background(), time.Second)
	defer cancelRetry()
	attempts, err := withRetry(ctxWithTimeout, 3, time.Millisecond, func(attempt int) error {
		attemptsSeen++
		if attempt < 3 {
			return errTransient // 前两次失败
		}
		return nil // 第三次成功
	})
	check("第三次重试成功", []any{attempts, err == nil, attemptsSeen}, []any{3, true, 3})

	// 一直失败
	_, err = withRetry(context.Background(), 2, time.Millisecond, func(int) error { return errTransient })
	check("重试用尽返回最后一次错误", errors.Is(err, errTransient), true)

	// context 已取消则不再重试
	cancelledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	tries := 0
	_, err = withRetry(cancelledCtx, 5, time.Millisecond, func(int) error { tries++; return errTransient })
	check("ctx 已取消时一次都不重试", []any{tries, errors.Is(err, context.Canceled)}, []any{0, true})

	// ─────────────────────────────────────────────
	section("9. 限流与节流")
	check("信号量限制并发：所有任务最终都完成", rateLimited(context.Background(), []int{5, 3, 1, 4, 2}, 2), []int{1, 2, 3, 4, 5})
	check("ticker 每 2ms 触发一次，共 3 次", tickerDemo(context.Background()), []int{0, 1, 2})

	// ─────────────────────────────────────────────
	section("10. 并发初始化与 errgroup 思想")
	cfg, db, err := initialize(context.Background())
	check("并发初始化成功", []any{err == nil, cfg.Port, cfg.Name, db}, []any{true, 8080, "demo", "rows"})

	// errgroup：任一子任务失败就取消其他任务
	errBoom := errors.New("子任务失败")
	slow := func(ctx context.Context) error {
		select {
		case <-time.After(time.Second):
			return nil
		case <-ctx.Done():
			return ctx.Err() // 被兄弟任务的错误取消
		}
	}
	start = time.Now()
	err = runGroup(context.Background(), slow, func(ctx context.Context) error { return errBoom }, slow)
	check("errgroup 返回第一个错误", errors.Is(err, errBoom), true)
	check("失败后迅速取消其他任务（不等 1 秒）", time.Since(start) < 200*time.Millisecond, true)

	// 全部成功
	err = runGroup(context.Background(), func(ctx context.Context) error { return nil }, func(ctx context.Context) error { return nil })
	check("errgroup 全部成功返回 nil", err == nil, true)

	// ─────────────────────────────────────────────
	section("11. 上下文相关最佳实践回顾")
	// - context.Context 作为函数第一个参数，命名 ctx
	// - 不要把 Context 存进 struct 字段；需要时传参（有少数例外如 http.Request 内部）
	// - 不要传 nil context：不知道用哪个就用 context.TODO() 占位，或 context.Background()
	// - 拿到 WithCancel/WithTimeout/WithDeadline 立即 defer cancel()，即使不打算手动取消
	// - WithValue 只放请求域元数据，key 用自定义类型
	// - 所有可能阻塞的 I/O、网络请求、channel 发送接收，都应能响应 ctx.Done()
	var shutdownWatchers atomic.Int32
	shutdownWatchers.Add(1)
	check("优雅退出通常由 main 捕获信号取消根 context（signal.NotifyContext），本教程不实际发信号", shutdownWatchers.Load(), int32(1))

	fmt.Println("\n🎉 第 13 章配套示例全部通过")
}

// sumInts 辅助：求和一个 channel
func sumInts(ch <-chan int) int {
	total := 0
	for v := range ch {
		total += v
	}
	return total
}

// 保留一个对 atomic 的引用，示范取消计数的用法已在别处
var _ = atomic.Int32{}
