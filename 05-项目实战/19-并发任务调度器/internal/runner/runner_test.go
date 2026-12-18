package runner

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// collect 在后台持续读取结果，返回一个函数用于在 Close 之后拿到所有结果。
func collect(r *Runner) func() []Result {
	done := make(chan []Result, 1)
	go func() {
		var all []Result
		for res := range r.Results() {
			all = append(all, res)
		}
		done <- all
	}()
	return func() []Result { return <-done }
}

func byID(results []Result) map[string]Result {
	m := make(map[string]Result, len(results))
	for _, r := range results {
		m[r.ID] = r
	}
	return m
}

func TestAllSucceed(t *testing.T) {
	r := New(Config{Workers: 4, QueueSize: 16})
	running := make(chan struct{})
	var done atomic.Int32
	for i := 0; i < 20; i++ {
		err := r.Submit(context.Background(), Task{
			ID: fmt.Sprintf("t-%d", i),
			Execute: func(ctx context.Context) error {
				<-running // 等所有任务都启动后再放行（用 close 广播）
				done.Add(1)
				return nil
			},
		})
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
	}
	// 注意：无缓冲的 running 会让先运行的 worker 阻塞，这里直接 close 放行
	close(running)
	got := collect(r)
	r.Close()
	results := got()
	if len(results) != 20 {
		t.Fatalf("结果数 = %d, want 20", len(results))
	}
	for _, res := range results {
		if res.Status != StatusSucceeded || res.Attempts != 1 || res.Err != nil {
			t.Errorf("任务 %s 结果异常: %+v", res.ID, res)
		}
	}
	if done.Load() != 20 {
		t.Errorf("完成计数 = %d, want 20", done.Load())
	}
}

func TestRetryThenSuccess(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 4, RetryDelay: time.Millisecond})
	var attempts atomic.Int32
	if err := r.Submit(context.Background(), Task{
		ID:         "flaky",
		MaxRetries: 3,
		Execute: func(ctx context.Context) error {
			if attempts.Add(1) <= 2 {
				return errors.New("transient")
			}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	got := collect(r)
	r.Close()
	results := got()
	if len(results) != 1 {
		t.Fatalf("结果数 = %d, want 1", len(results))
	}
	res := results[0]
	if res.Status != StatusSucceeded || res.Attempts != 3 {
		t.Errorf("结果 = %+v, want succeeded attempts=3", res)
	}
	if res.Err != nil {
		t.Errorf("成功后 Err 应为 nil，得到 %v", res.Err)
	}
	if attempts.Load() != 3 {
		t.Errorf("Execute 调用次数 = %d, want 3", attempts.Load())
	}
}

func TestRetriesExhausted(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 4})
	sentinel := errors.New("permanent")
	var attempts atomic.Int32
	r.Submit(context.Background(), Task{
		ID:         "always-fail",
		MaxRetries: 2,
		Execute: func(ctx context.Context) error {
			attempts.Add(1)
			return sentinel
		},
	})
	got := collect(r)
	r.Close()
	res := got()[0]
	if res.Status != StatusFailed {
		t.Errorf("Status = %s, want failed", res.Status)
	}
	if res.Attempts != 3 {
		t.Errorf("Attempts = %d, want 3 (1 次初次 + 2 次重试)", res.Attempts)
	}
	if !errors.Is(res.Err, sentinel) {
		t.Errorf("Err = %v, want sentinel", res.Err)
	}
	if attempts.Load() != 3 {
		t.Errorf("Execute 调用次数 = %d, want 3", attempts.Load())
	}
}

func TestTimeoutIsRetriedAndReportedAsDeadlineExceeded(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 4})
	var attempts atomic.Int32
	r.Submit(context.Background(), Task{
		ID:         "slow",
		Timeout:    10 * time.Millisecond,
		MaxRetries: 1,
		Execute: func(ctx context.Context) error {
			attempts.Add(1)
			<-ctx.Done() // 一直等到被超时取消
			return ctx.Err()
		},
	})
	got := collect(r)
	r.Close()
	res := got()[0]
	if res.Status != StatusFailed {
		t.Errorf("Status = %s, want failed", res.Status)
	}
	if res.Attempts != 2 {
		t.Errorf("Attempts = %d, want 2", res.Attempts)
	}
	if !errors.Is(res.Err, context.DeadlineExceeded) {
		t.Errorf("Err = %v, want context.DeadlineExceeded", res.Err)
	}
	if attempts.Load() != 2 {
		t.Errorf("尝试次数 = %d, want 2", attempts.Load())
	}
}

func TestTimeoutThenRetrySucceeds(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 4})
	var attempts atomic.Int32
	r.Submit(context.Background(), Task{
		ID:         "slow-first",
		Timeout:    15 * time.Millisecond,
		MaxRetries: 1,
		Execute: func(ctx context.Context) error {
			if attempts.Add(1) == 1 {
				<-ctx.Done() // 第一次故意超时
				return ctx.Err()
			}
			return nil // 第二次立即成功
		},
	})
	got := collect(r)
	r.Close()
	res := got()[0]
	if res.Status != StatusSucceeded || res.Attempts != 2 {
		t.Errorf("结果 = %+v, want succeeded attempts=2", res)
	}
}

func TestSubmitContextCancelSkipsTask(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 4})
	// 用一个阻塞任务占住唯一 worker，让第二个任务真正排队
	release := make(chan struct{})
	started := make(chan struct{})
	r.Submit(context.Background(), Task{
		ID: "blocker",
		Execute: func(ctx context.Context) error {
			close(started)
			<-release
			return nil
		},
	})
	<-started

	ctx, cancel := context.WithCancel(context.Background())
	var ran atomic.Bool
	if err := r.Submit(ctx, Task{
		ID: "queued-canceled",
		Execute: func(ctx context.Context) error {
			ran.Store(true)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	cancel() // 还在队列里就取消了提交上下文
	close(release)

	got := collect(r)
	r.Close()
	m := byID(got())
	if len(m) != 2 {
		t.Fatalf("应收到 2 个结果，实际 %d: %+v", len(m), m)
	}
	res := m["queued-canceled"]
	if res.Status != StatusCanceled || !errors.Is(res.Err, context.Canceled) {
		t.Errorf("排队期间取消的任务 = %+v, want canceled/context.Canceled", res)
	}
	if ran.Load() {
		t.Errorf("已被取消的排队任务不应执行 Execute")
	}
	if m["blocker"].Status != StatusSucceeded {
		t.Errorf("blocker = %+v, want succeeded", m["blocker"])
	}
}

func TestSubmitContextCancelRunningTask(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 4})
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	r.Submit(ctx, Task{
		ID:         "running",
		MaxRetries: 3, // 取消后不应重试
		Execute: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	<-started
	cancel()
	got := collect(r)
	r.Close()
	res := got()[0]
	if res.Status != StatusCanceled || res.Attempts != 1 || !errors.Is(res.Err, context.Canceled) {
		t.Errorf("结果 = %+v, want canceled, attempts=1, context.Canceled", res)
	}
}

func TestCancelRunnerStopsRunningAndQueued(t *testing.T) {
	r := New(Config{Workers: 2, QueueSize: 8})
	started := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		r.Submit(context.Background(), Task{
			ID: fmt.Sprintf("long-%d", i),
			Execute: func(ctx context.Context) error {
				started <- struct{}{}
				<-ctx.Done()
				return ctx.Err()
			},
		})
	}
	<-started
	<-started
	got := collect(r)
	start := time.Now()
	r.Cancel()
	results := got()
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Errorf("取消后收集结果耗时 %v，太慢", elapsed)
	}
	if len(results) != 2 {
		t.Fatalf("结果数 = %d, want 2", len(results))
	}
	for _, res := range results {
		if res.Status != StatusCanceled {
			t.Errorf("%s 状态 = %s, want canceled", res.ID, res.Status)
		}
		if !errors.Is(res.Err, context.Canceled) {
			t.Errorf("%s Err = %v, want context.Canceled", res.ID, res.Err)
		}
	}
	// Cancel 后 Submit 不应再接受任务（tasks 可能还没关，但 baseCtx 已取消）
	if err := r.Submit(context.Background(), Task{ID: "late", Execute: func(context.Context) error { return nil }}); err == nil {
		t.Errorf("Runner 取消后 Submit 应失败")
	}
	r.Close() // 清理 worker
}

func TestCancelDuringBackoff(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 4, RetryDelay: 10 * time.Second})
	attempted := make(chan struct{}, 2)
	got := collect(r)
	r.Submit(context.Background(), Task{
		ID:         "backoff",
		MaxRetries: 5,
		Execute: func(ctx context.Context) error {
			attempted <- struct{}{}
			return errors.New("fail once, then wait for retry backoff")
		},
	})
	<-attempted // 第一次尝试已失败，worker 正在退避等待 10 秒
	r.Cancel()
	start := time.Now()
	results := got()
	if time.Since(start) > 2*time.Second {
		t.Errorf("Cancel 应中断退避等待，实际等待了 %v", time.Since(start))
	}
	if len(results) != 1 || results[0].Status != StatusCanceled || results[0].Attempts != 1 {
		t.Errorf("结果 = %+v, want 1 个 canceled attempts=1", results)
	}
	r.Close()
}

func TestConcurrencyLimit(t *testing.T) {
	const workers = 3
	r := New(Config{Workers: workers, QueueSize: 64})
	var cur, peak, finished atomic.Int32
	for i := 0; i < 30; i++ {
		r.Submit(context.Background(), Task{
			ID: fmt.Sprintf("c-%d", i),
			Execute: func(ctx context.Context) error {
				n := cur.Add(1)
				for {
					old := peak.Load()
					if n <= old || peak.CompareAndSwap(old, n) {
						break
					}
				}
				time.Sleep(2 * time.Millisecond)
				cur.Add(-1)
				finished.Add(1)
				return nil
			},
		})
	}
	got := collect(r)
	r.Close()
	results := got()
	if len(results) != 30 || finished.Load() != 30 {
		t.Fatalf("完成任务数 = %d/%d, want 30", len(results), finished.Load())
	}
	if peak.Load() > workers {
		t.Errorf("最大并发 = %d, 超过 Workers=%d", peak.Load(), workers)
	}
	if peak.Load() < 2 {
		t.Logf("观测到的最大并发 = %d（可能调度器只用了较少并行度）", peak.Load())
	}
}

func TestCloseWaitsForSubmittedTasksAndRejectsNew(t *testing.T) {
	r := New(Config{Workers: 2, QueueSize: 32})
	var completed atomic.Int32
	for i := 0; i < 10; i++ {
		r.Submit(context.Background(), Task{
			ID: fmt.Sprintf("w-%d", i),
			Execute: func(ctx context.Context) error {
				time.Sleep(time.Millisecond)
				completed.Add(1)
				return nil
			},
		})
	}
	got := collect(r)
	r.Close() // 返回时所有已提交任务必须都完成了
	if completed.Load() != 10 {
		t.Errorf("Close 返回时完成了 %d 个，want 10", completed.Load())
	}
	results := got()
	if len(results) != 10 {
		t.Errorf("结果数 = %d, want 10", len(results))
	}
	if err := r.Submit(context.Background(), Task{ID: "late", Execute: func(context.Context) error { return nil }}); !errors.Is(err, ErrClosed) {
		t.Errorf("Close 后 Submit err = %v, want ErrClosed", err)
	}
	// 幂等：再次 Close 不应 panic
	r.Close()
}

func TestCloseWithBufferOnlyNoReader(t *testing.T) {
	// 结果总数小于缓冲容量时，不读取也能 Close（不阻塞）
	r := New(Config{Workers: 2, QueueSize: 4})
	for i := 0; i < 4; i++ {
		r.Submit(context.Background(), Task{ID: fmt.Sprintf("b-%d", i), Execute: func(context.Context) error { return nil }})
	}
	done := make(chan struct{})
	go func() { r.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("结果缓冲足够时 Close 不应阻塞")
	}
	count := 0
	for range r.Results() {
		count++
	}
	if count != 4 {
		t.Errorf("结果数 = %d, want 4", count)
	}
}

func TestInvalidTask(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 1})
	defer r.Close()
	ok := func(ctx context.Context) error { return nil }
	tests := []struct {
		name string
		task Task
	}{
		{"空 ID", Task{Execute: ok}},
		{"nil Execute", Task{ID: "x"}},
		{"负 MaxRetries", Task{ID: "x", MaxRetries: -1, Execute: ok}},
		{"负 Timeout", Task{ID: "x", Timeout: -time.Second, Execute: ok}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := r.Submit(context.Background(), tt.task); !errors.Is(err, ErrInvalidTask) {
				t.Errorf("err = %v, want ErrInvalidTask", err)
			}
		})
	}
}

func TestSubmitBlocksWhenQueueFullUntilCtxCanceled(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 1})
	release := make(chan struct{})
	started := make(chan struct{})
	r.Submit(context.Background(), Task{ID: "running", Execute: func(ctx context.Context) error {
		close(started)
		<-release
		return nil
	}})
	<-started
	// 队列容量 1：第一个排队任务占满队列（Submit 立即返回）
	r.Submit(context.Background(), Task{ID: "queued", Execute: func(context.Context) error { return nil }})
	// 再提交会被阻塞直到 ctx 取消
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := r.Submit(ctx, Task{ID: "blocked", Execute: func(context.Context) error { return nil }})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("队列满时 Submit err = %v, want DeadlineExceeded", err)
	}
	if time.Since(start) < 15*time.Millisecond {
		t.Errorf("应在等待约 20ms 后才返回，实际 %v", time.Since(start))
	}
	close(release)
	got := collect(r)
	r.Close()
	if len(got()) != 2 {
		t.Errorf("应只有 running 和 queued 两个结果，实际 %d", len(got()))
	}
}

func TestExponentialBackoffDelays(t *testing.T) {
	var mu sync.Mutex
	var delays []time.Duration
	r := New(Config{
		Workers:    1,
		QueueSize:  4,
		RetryDelay: 10 * time.Millisecond,
		Now:        func() time.Time { return time.Unix(0, 0) }, // 固定假时钟：Duration 恒为 0，测试不依赖真实等待
		After: func(d time.Duration) <-chan time.Time {
			mu.Lock()
			delays = append(delays, d)
			mu.Unlock()
			ch := make(chan time.Time, 1)
			ch <- time.Unix(0, 0) // 立即触发，无需真实 sleep
			return ch
		},
	})
	r.Submit(context.Background(), Task{
		ID:         "backoff",
		MaxRetries: 3,
		Execute:    func(ctx context.Context) error { return errors.New("always") },
	})
	got := collect(r)
	r.Close()
	res := got()[0]
	if res.Status != StatusFailed || res.Attempts != 4 {
		t.Fatalf("结果 = %+v, want failed attempts=4", res)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond}
	if len(delays) != len(want) {
		t.Fatalf("退避等待次数 = %d (%v), want %d", len(delays), delays, len(want))
	}
	for i := range want {
		if delays[i] != want[i] {
			t.Errorf("第 %d 次退避 = %v, want %v", i+1, delays[i], want[i])
		}
	}
}

func TestShutdownGraceful(t *testing.T) {
	r := New(Config{Workers: 2, QueueSize: 16})
	for i := 0; i < 6; i++ {
		r.Submit(context.Background(), Task{ID: fmt.Sprintf("g-%d", i), Execute: func(ctx context.Context) error {
			time.Sleep(3 * time.Millisecond)
			return nil
		}})
	}
	got := collect(r)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := r.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	results := got()
	if len(results) != 6 {
		t.Errorf("结果数 = %d, want 6", len(results))
	}
	for _, res := range results {
		if res.Status != StatusSucceeded {
			t.Errorf("%s = %s, want succeeded", res.ID, res.Status)
		}
	}
}

func TestShutdownTimeoutCancels(t *testing.T) {
	r := New(Config{Workers: 1, QueueSize: 4})
	started := make(chan struct{})
	got := collect(r)
	r.Submit(context.Background(), Task{
		ID:      "blocked",
		Timeout: 10 * time.Second, // 任务自身超时很长
		Execute: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := r.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown err = %v, want DeadlineExceeded", err)
	}
	results := got()
	if len(results) != 1 || results[0].Status != StatusCanceled {
		t.Errorf("结果 = %+v, want 1 个 canceled", results)
	}
}
