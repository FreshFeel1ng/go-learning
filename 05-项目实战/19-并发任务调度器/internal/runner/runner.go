// Package runner 实现一个小而完整的并发任务调度器：
//   - 固定数量的 worker 并发执行任务
//   - 每个任务独立超时（Task.Timeout）
//   - 失败自动重试（Task.MaxRetries），带指数退避（Config.RetryDelay * 2^attempt）
//   - 支持取消：Cancel 取消整个 Runner；Submit 传入的 ctx 被取消时阻止任务继续执行
//   - 优雅关闭：Close 停止接收新任务并等待已提交任务处理完毕；Shutdown 带超时
//
// 所有 goroutine 都有明确退出路径，结果 channel 在最后一个 worker 退出后关闭。
package runner

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// 哨兵错误
var (
	ErrClosed      = errors.New("runner: 已关闭，不再接收任务")
	ErrInvalidTask = errors.New("runner: 无效任务")
)

// Task 是一个待执行的任务。
// Execute 收到的 ctx 在以下任一情况取消：任务级超时、Runner 被取消（Cancel）；
// 如果 Submit 时传入的 ctx 被取消，Runner 也不会再开始/继续该任务。
type Task struct {
	ID         string
	Execute    func(ctx context.Context) error
	MaxRetries int           // 失败后最多重试几次（总尝试次数 = MaxRetries + 1）
	Timeout    time.Duration // 单次尝试的超时；0 表示不单独设置超时，仅受 Runner context 约束
}

// Status 是任务最终状态。
type Status string

const (
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCanceled  Status = "canceled"
)

// Result 是一个任务的最终结果。
type Result struct {
	ID       string
	Status   Status
	Attempts int           // 实际尝试次数（含成功或最后一次失败）
	Err      error         // Status 为 Failed 或 Canceled 时的错误
	Duration time.Duration // 从第一次尝试开始到最终结束的实际耗时
}

// Config 是 Runner 的配置。
type Config struct {
	Workers    int                                  // 并发 worker 数；<=0 时默认为 1
	QueueSize  int                                  // 待处理任务队列容量；<=0 时无缓冲
	RetryDelay time.Duration                        // 第一次重试前等待时间，之后每次翻倍
	Now        func() time.Time                     // 可注入时钟（测试用）；nil 时使用 time.Now
	After      func(time.Duration) <-chan time.Time // 可注入等待（测试用）；nil 时使用 time.After
}

type submission struct {
	task Task
	ctx  context.Context // 提交时的上下文：用于在排队、执行、退避阶段感知提交方取消
}

// Runner 调度任务并发执行。创建后即可 Submit；使用完毕必须调用 Close 或 Shutdown。
type Runner struct {
	cfg Config

	mu       sync.Mutex
	closed   bool
	canceled bool
	tasks    chan submission
	results  chan Result

	// baseCtx 是本 Runner 的取消源：Cancel 时取消，所有任务和退避等待都能感知
	baseCtx    context.Context
	baseCancel context.CancelFunc

	submitWg  sync.WaitGroup // 正在执行 Submit 的调用者
	workersWg sync.WaitGroup // worker goroutine
	closeOnce sync.Once      // 保证 tasks channel 只被关闭一次（Close 可重复调用）
}

// New 创建并启动 Runner。
func New(cfg Config) *Runner {
	if cfg.Workers <= 0 {
		cfg.Workers = 1
	}
	if cfg.QueueSize < 0 {
		cfg.QueueSize = 0
	}
	if cfg.RetryDelay < 0 {
		cfg.RetryDelay = 0
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.After == nil {
		cfg.After = time.After
	}
	baseCtx, baseCancel := context.WithCancel(context.Background())
	r := &Runner{
		cfg:        cfg,
		tasks:      make(chan submission, cfg.QueueSize),
		results:    make(chan Result, cfg.Workers*4+cfg.QueueSize),
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
	}
	for i := 0; i < cfg.Workers; i++ {
		r.workersWg.Add(1)
		go r.worker()
	}
	go func() {
		r.workersWg.Wait() // 所有 worker 退出（tasks 已关闭且被取空）
		close(r.results)   // 此后 Results() 的 range 会正常结束
	}()
	return r
}

// Results 返回只读的结果 channel；全部 worker 退出后该 channel 被关闭。
func (r *Runner) Results() <-chan Result { return r.results }

// Submit 提交任务。以下情况返回错误：
//   - 任务字段非法：ErrInvalidTask
//   - Runner 已关闭：ErrClosed
//   - 等待队列空位期间 ctx 取消：ctx.Err()
//
// ctx 还决定该任务是否需要继续执行：ctx 取消后，任务不会开始、不会重试，正在执行的任务 ctx 也会被取消。
func (r *Runner) Submit(ctx context.Context, t Task) error {
	if err := validate(t); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	// 把“检查 closed/canceled + 登记”放进临界区：Cancel 也会在锁内置位 canceled，保证此后不会再有提交被接受
	r.mu.Lock()
	if r.closed || r.canceled || r.baseCtx.Err() != nil {
		r.mu.Unlock()
		if r.closed {
			return ErrClosed
		}
		return context.Canceled
	}
	r.submitWg.Add(1) // 在锁内登记：保证 Close 在关闭 tasks 后调用 submitWg.Wait 时不会与新的 Add 竞态
	r.mu.Unlock()
	defer r.submitWg.Done()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.baseCtx.Done():
		return context.Canceled
	case r.tasks <- submission{task: t, ctx: ctx}:
		return nil
	}
}

// Close 优雅关闭：停止接收新任务，等待已提交的任务全部处理完，然后返回。
// Close 不会取消任务；需要强制取消请用 Shutdown 超时或 Cancel。
//
// ⚠️ 使用约束：每个已提交任务的结果都会写入 Results channel。Close 会等全部 worker 退出，
// 而 worker 在结果缓冲满且无人读取时会阻塞在写结果上。因此调用 Close 时应保证：
//   - 另一个 goroutine 正在（或即将）读取 Results，或
//   - 结果总数不超过结果缓冲容量（New 按 Workers*4+QueueSize 预留）。
//
// 典型用法：起一个收集 goroutine `for res := range r.Results()`，再 Close/Shutdown。
func (r *Runner) Close() {
	r.closeTasks()    // 1. 标记 closed：之后新的 Submit 直接返回 ErrClosed
	r.submitWg.Wait() // 2. 等待已经登记、可能正在向 tasks 发送的 Submit 全部返回（不会再有发送者）
	r.closeOnce.Do(func() {
		close(r.tasks) // 3. 此时才能安全关闭 tasks：没有发送者，worker 读完缓冲后 range 自然退出
	})
	r.workersWg.Wait()
}

// closeTasks 只是停止接收新任务（设置 closed 标志），并不关闭 tasks channel。
func (r *Runner) closeTasks() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
}

// Shutdown 优雅关闭并带超时：停止接收新任务，在 ctx 到期前等待任务处理完；
// 如果 ctx 先到期，则取消所有运行中的任务（等价于 Cancel）并返回 ctx.Err()。
// 返回 nil 表示所有 worker 已退出、Results() 已关闭。
func (r *Runner) Shutdown(ctx context.Context) error {
	// 先同步停止接收新任务，再异步执行优雅关闭并等待；这样进入超时分支时也不会有新任务被接收。
	r.closeTasks()
	done := make(chan struct{})
	go func() {
		r.Close()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		r.Cancel() // 超时：强制取消运行中任务、退避等待
		<-done     // 等 worker 退出（响应 ctx 的任务会很快结束；不响应 ctx 的任务仍可能拖住这里）
		return ctx.Err()
	}
}

// Cancel 取消所有任务：运行中的 Execute ctx 取消、阻止未来重试、唤醒退避等待，并拒绝之后的新 Submit。
// 已提交任务的结果仍可通过 Results 读取，worker 在交付完手头结果后退出并关闭 Results。
func (r *Runner) Cancel() {
	r.mu.Lock()
	r.canceled = true
	r.mu.Unlock()
	r.baseCancel()
}

func validate(t Task) error {
	if t.ID == "" {
		return fmt.Errorf("%w: ID 不能为空", ErrInvalidTask)
	}
	if t.Execute == nil {
		return fmt.Errorf("%w: %s 的 Execute 不能为空", ErrInvalidTask, t.ID)
	}
	if t.MaxRetries < 0 {
		return fmt.Errorf("%w: %s 的 MaxRetries 不能为负", ErrInvalidTask, t.ID)
	}
	if t.Timeout < 0 {
		return fmt.Errorf("%w: %s 的 Timeout 不能为负", ErrInvalidTask, t.ID)
	}
	return nil
}

func (r *Runner) worker() {
	defer r.workersWg.Done()
	for {
		// 同时监听任务队列和取消信号：Cancel 后 worker 能及时退出，等待中的 Results 才会被关闭。
		select {
		case <-r.baseCtx.Done():
			return // 强制取消：丢弃尚未开始的任务，停止接收新任务
		case sub, ok := <-r.tasks:
			if !ok {
				return // tasks 已关闭且取空：正常优雅退出
			}
			if r.baseCtx.Err() != nil {
				return
			}
			// 已经成功提交的任务（即使排队期间提交方 ctx 被取消）都会产出一个 Result，调用方可 1:1 对账
			res := r.run(sub)
			if !r.deliver(res) {
				return
			}
		}
	}
}

// deliver 把结果写给调用方。正常路径阻塞直到有缓冲空位；被强制取消且无人读取时放弃，避免 worker 永久阻塞。
// 返回值表示 worker 是否应继续工作。
func (r *Runner) deliver(res Result) bool {
	// 缓冲有空间时优先直接交付，保证被取消任务的结果也尽量可达
	select {
	case r.results <- res:
		return true
	default:
	}
	select {
	case r.results <- res:
		return true
	case <-r.baseCtx.Done():
		// 强制取消后又无法立即写入：调用方可能已停止读取结果，丢弃以免泄漏 goroutine
		return false
	}
}

// run 执行一个任务：处理重试、单次超时、取消。
func (r *Runner) run(sub submission) Result {
	t := sub.task
	start := r.cfg.Now()
	res := Result{ID: t.ID}

	for attempt := 0; attempt <= t.MaxRetries; attempt++ {
		res.Attempts = attempt + 1

		// 提交方已取消 / Runner 已取消：一次也不执行
		if sub.ctx.Err() != nil {
			res.Status = StatusCanceled
			res.Err = sub.ctx.Err()
			res.Duration = r.cfg.Now().Sub(start)
			return res
		}
		if r.baseCtx.Err() != nil {
			res.Status = StatusCanceled
			res.Err = context.Canceled
			res.Duration = r.cfg.Now().Sub(start)
			return res
		}

		err := r.attempt(sub, t)
		if err == nil {
			res.Status = StatusSucceeded
			res.Err = nil
			res.Duration = r.cfg.Now().Sub(start)
			return res
		}
		res.Err = err

		// 区分“被取消”与“单次超时/普通失败”：
		// - Runner.Cancel() 或提交 ctx 取消 → StatusCanceled，不再重试
		// - 单次 Timeout 到期 → context.DeadlineExceeded，属于本次尝试失败，可以重试
		if canceled := r.cancellationCause(sub); canceled != nil {
			res.Status = StatusCanceled
			res.Err = canceled
			res.Duration = r.cfg.Now().Sub(start)
			return res
		}

		if attempt == t.MaxRetries {
			break // 重试次数用完
		}
		// 指数退避：RetryDelay * 2^attempt，等待期间可被取消
		delay := r.cfg.RetryDelay << attempt
		if delay > 0 {
			select {
			case <-r.cfg.After(delay):
			case <-r.baseCtx.Done():
				res.Status = StatusCanceled
				res.Err = context.Canceled
				res.Duration = r.cfg.Now().Sub(start)
				return res
			case <-sub.ctx.Done():
				res.Status = StatusCanceled
				res.Err = sub.ctx.Err()
				res.Duration = r.cfg.Now().Sub(start)
				return res
			}
		}
	}
	res.Status = StatusFailed
	res.Duration = r.cfg.Now().Sub(start)
	return res
}

// cancellationCause 返回取消原因；nil 表示不是取消（可能是普通失败或单次超时）。
func (r *Runner) cancellationCause(sub submission) error {
	if r.baseCtx.Err() != nil {
		return context.Canceled
	}
	if sub.ctx.Err() != nil {
		return sub.ctx.Err()
	}
	return nil
}

// attempt 执行单次尝试。合并 Runner baseCtx、提交 ctx、单次 Timeout 到一个派生 ctx 传给 Execute。
func (r *Runner) attempt(sub submission, t Task) error {
	attemptCtx, cancelAttempt := context.WithCancel(sub.ctx)
	defer cancelAttempt()
	stop := context.AfterFunc(r.baseCtx, cancelAttempt) // baseCtx 取消时也取消本次尝试（Go 1.21+）
	defer stop()

	if t.Timeout > 0 {
		var cancelTimeout context.CancelFunc
		attemptCtx, cancelTimeout = context.WithTimeout(attemptCtx, t.Timeout)
		defer cancelTimeout()
	}

	// 在独立 goroutine 中调用 Execute，用 select 等待它完成或 ctx 到期。
	// 缓冲 1：即使超时后 Execute 才返回，也不会让这个 goroutine 永远阻塞在发送上。
	done := make(chan error, 1)
	go func() { done <- t.Execute(attemptCtx) }()

	select {
	case err := <-done:
		return err
	case <-attemptCtx.Done():
		// 如果此刻 Execute 恰好也返回了，优先取真实结果，避免把已完成的任务误判为超时/取消
		select {
		case err := <-done:
			return err
		default:
		}
		if t.Timeout > 0 && errors.Is(attemptCtx.Err(), context.DeadlineExceeded) && r.baseCtx.Err() == nil && sub.ctx.Err() == nil {
			return attemptCtx.Err() // 单次超时：可重试
		}
		return attemptCtx.Err() // 取消，或提交方自己设置了更早的 deadline
	}
}
