// 第 19 章配套代码：并发任务调度器演示
// 运行（在本目录）：go run .
// 运行（在项目根目录）：go run ./05-项目实战/19-并发任务调度器
// 测试：go test ./...
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"time"

	"golearning/scheduler/internal/runner"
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

func main() {
	fmt.Println("=== 第 19 章：并发任务调度器 ===")

	// ─────────────────────────────────────────────
	section("1. 提交多种任务：成功、重试后成功、总是失败、超时、取消")
	r := runner.New(runner.Config{Workers: 3, QueueSize: 16, RetryDelay: 4 * time.Millisecond})

	// 任务 A：一次成功
	var attemptsA int
	err := r.Submit(context.Background(), runner.Task{
		ID: "A-success",
		Execute: func(ctx context.Context) error {
			attemptsA++
			return nil
		},
	})
	check("提交 A 成功", err, nil)

	// 任务 B：前两次失败，第三次成功（MaxRetries=2 允许共 3 次尝试）
	var attemptsB int
	err = r.Submit(context.Background(), runner.Task{
		ID:         "B-retry-success",
		MaxRetries: 2,
		Execute: func(ctx context.Context) error {
			attemptsB++
			if attemptsB < 3 {
				return fmt.Errorf("第 %d 次尝试：模拟瞬时错误", attemptsB)
			}
			return nil
		},
	})
	check("提交 B 成功", err, nil)

	// 任务 C：总是失败，重试一次后放弃
	var attemptsC int
	err = r.Submit(context.Background(), runner.Task{
		ID:         "C-always-fail",
		MaxRetries: 1,
		Execute: func(ctx context.Context) error {
			attemptsC++
			return errors.New("永久性错误")
		},
	})
	check("提交 C 成功", err, nil)

	// 任务 D：执行时间超过单次超时 15ms；超时算一次尝试失败，可重试 1 次
	var attemptsD int
	err = r.Submit(context.Background(), runner.Task{
		ID:         "D-timeout",
		Timeout:    15 * time.Millisecond,
		MaxRetries: 1,
		Execute: func(ctx context.Context) error {
			attemptsD++
			select {
			case <-time.After(200 * time.Millisecond): // 故意很慢（会被 ctx 取消而提前返回）
				return nil
			case <-ctx.Done():
				return ctx.Err() // 必须响应 ctx，否则任务 goroutine 会泄漏
			}
		},
	})
	check("提交 D 成功", err, nil)

	// 任务 E：提交后立刻取消它的 ctx，任务不会执行
	ctxE, cancelE := context.WithCancel(context.Background())
	ranE := false
	err = r.Submit(ctxE, runner.Task{
		ID: "E-canceled-before-run",
		Execute: func(ctx context.Context) error {
			ranE = true
			return nil
		},
	})
	check("提交 E 成功", err, nil)
	cancelE()

	// 任务 F：执行中被取消（通过 ctx 在 5ms 后取消提交上下文）
	ctxF, cancelF := context.WithTimeout(context.Background(), 8*time.Millisecond)
	defer cancelF()
	err = r.Submit(ctxF, runner.Task{
		ID: "F-canceled-while-running",
		Execute: func(ctx context.Context) error {
			select {
			case <-time.After(500 * time.Millisecond):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	check("提交 F 成功", err, nil)

	// 关闭并收集所有结果
	r.Close()
	results := map[string]runner.Result{}
	for res := range r.Results() {
		results[res.ID] = res
	}
	ids := make([]string, 0, len(results))
	for id := range results {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	fmt.Println("  结果汇总：")
	for _, id := range ids {
		res := results[id]
		errText := "<nil>"
		if res.Err != nil {
			errText = res.Err.Error()
		}
		fmt.Printf("    %-26s status=%-9s attempts=%d err=%s\n", id, res.Status, res.Attempts, errText)
	}
	check("收到所有 6 个任务的结果", len(results), 6)

	// ─────────────────────────────────────────────
	section("2. 断言每个任务的结果")
	a := results["A-success"]
	check("A 一次成功", []any{a.Status, a.Attempts, a.Err == nil}, []any{runner.StatusSucceeded, 1, true})
	check("A 的 Execute 只调用了 1 次", attemptsA, 1)

	b := results["B-retry-success"]
	check("B 第 3 次尝试成功", []any{b.Status, b.Attempts}, []any{runner.StatusSucceeded, 3})
	check("B 实际执行 3 次且有退避等待", attemptsB, 3)
	check("B 成功后 Err 为 nil", b.Err, error(nil))

	c := results["C-always-fail"]
	check("C 最终失败", []any{c.Status, c.Attempts}, []any{runner.StatusFailed, 2})
	check("C 保留最后一次错误信息", c.Err.Error(), "永久性错误")
	check("C 实际执行 2 次（1 次 + 1 次重试）", attemptsC, 2)

	d := results["D-timeout"]
	check("D 两次都超时最终失败", []any{d.Status, d.Attempts}, []any{runner.StatusFailed, 2})
	check("D 的错误是 DeadlineExceeded", errors.Is(d.Err, context.DeadlineExceeded), true)
	check("D 实际执行了 2 次尝试", attemptsD, 2)

	eRes, ok := results["E-canceled-before-run"]
	check("E 的结果存在", ok, true)
	check("E 被标记为已取消", eRes.Status, runner.StatusCanceled)
	// E 提交后可能已经立刻被某个空闲 worker 取走执行了，这取决于调度时序。为了结果确定，
	// 这里不断言 ranE；真实使用中“取消一个刚提交的任务”是否已经执行是不确定的。

	f := results["F-canceled-while-running"]
	check("F 在执行中因提交 ctx 到期而被取消", f.Status, runner.StatusCanceled)
	fmt.Println("  （E 是否真正运行过取决于调度时机：", ranE, "）")

	// ─────────────────────────────────────────────
	section("3. 关闭后再提交")
	check("Close 后 Submit 返回 ErrClosed", errors.Is(r.Submit(context.Background(), runner.Task{ID: "X", Execute: func(ctx context.Context) error { return nil }}), runner.ErrClosed), true)

	// ─────────────────────────────────────────────
	section("4. 参数校验")
	bad := runner.New(runner.Config{Workers: 1, QueueSize: 4})
	defer bad.Close()
	check("空 ID 无效", errors.Is(bad.Submit(context.Background(), runner.Task{Execute: func(context.Context) error { return nil }}), runner.ErrInvalidTask), true)
	check("nil Execute 无效", errors.Is(bad.Submit(context.Background(), runner.Task{ID: "x"}), runner.ErrInvalidTask), true)
	check("负数 MaxRetries 或 Timeout 无效", []bool{
		errors.Is(bad.Submit(context.Background(), runner.Task{ID: "x", MaxRetries: -1, Execute: func(context.Context) error { return nil }}), runner.ErrInvalidTask),
		errors.Is(bad.Submit(context.Background(), runner.Task{ID: "x", Timeout: -1, Execute: func(context.Context) error { return nil }}), runner.ErrInvalidTask),
	}, []bool{true, true})

	// ─────────────────────────────────────────────
	section("5. 取消整个 Runner：运行中的任务收到 context.Canceled")
	r2 := runner.New(runner.Config{Workers: 2, QueueSize: 8})
	started := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("long-%d", i)
		r2.Submit(context.Background(), runner.Task{
			ID: id,
			Execute: func(ctx context.Context) error {
				started <- struct{}{}
				select {
				case <-time.After(10 * time.Second): // 永远等不到
					return nil
				case <-ctx.Done():
					return ctx.Err() // 收到取消，立刻返回
				}
			},
		})
	}
	// 等两个任务都开始运行，再取消 Runner
	<-started
	<-started
	start := time.Now()
	r2.Cancel()
	canceledResults := []runner.Result{}
	for res := range r2.Results() { // Cancel 后 Close 让 channel 关闭
		canceledResults = append(canceledResults, res)
	}
	elapsed := time.Since(start)
	check("Cancel 后两个任务都以 canceled 结束", []any{len(canceledResults), canceledResults[0].Status == runner.StatusCanceled, canceledResults[1].Status == runner.StatusCanceled}, []any{2, true, true})
	check("错误是 context.Canceled", errors.Is(canceledResults[0].Err, context.Canceled), true)
	check("取消立即生效而不是等 10 秒", elapsed < time.Second, true)
	fmt.Printf("  Cancel 后收集结果耗时 %v\n", elapsed.Round(time.Millisecond))

	// ─────────────────────────────────────────────
	section("6. Shutdown：正常等待完成 / 超时强制取消")
	r3 := runner.New(runner.Config{Workers: 2, QueueSize: 8})
	for i := 0; i < 4; i++ {
		r3.Submit(context.Background(), runner.Task{
			ID: fmt.Sprintf("fast-%d", i),
			Execute: func(ctx context.Context) error {
				time.Sleep(5 * time.Millisecond)
				return nil
			},
		})
	}
	// 提交顺序：由于 B/C/D 有重试/超时比 A 慢，结果到达顺序不确定，用 map 按 ID 汇总。
	// 在等待关闭的同时并发读取结果（这是使用本库的推荐方式，避免结果缓冲满时 worker 阻塞）。
	r3Done := make(chan struct{})
	var r3Results []runner.Result
	r3Wg := make(chan struct{})
	go func() {
		defer close(r3Wg)
		for res := range r3.Results() { // Results 最终关闭
			r3Results = append(r3Results, res)
		}
		close(r3Done)
	}()
	// 稍微等任务开始运行，然后调用 Shutdown（关闭不再接收新任务，等已提交任务完成）
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelShutdown()
	err = r3.Shutdown(shutdownCtx) // 等所有任务完成
	<-r3Wg                         // 等结果收集 goroutine 结束（结果 channel 已关闭）
	check("Shutdown 在超时前等到任务全部完成", err, nil)
	countSuccess := 0
	for _, res := range r3Results {
		if res.Status == runner.StatusSucceeded {
			countSuccess++
		}
	}
	check("4 个任务都成功", countSuccess, 4)

	// Shutdown 超时：任务响应 ctx 时会被取消并很快返回
	r4 := runner.New(runner.Config{Workers: 1, QueueSize: 4})
	r4Started := make(chan struct{})
	r4.Submit(context.Background(), runner.Task{
		ID: "blocked",
		Execute: func(ctx context.Context) error {
			close(r4Started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	<-r4Started
	r4Results := make(chan []runner.Result, 1)
	go func() {
		var all []runner.Result
		for res := range r4.Results() {
			all = append(all, res)
		}
		r4Results <- all
	}()
	shortCtx, cancelShort := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancelShort()
	err = r4.Shutdown(shortCtx)
	check("Shutdown 超时返回 DeadlineExceeded", errors.Is(err, context.DeadlineExceeded), true)
	// 超时后 Runner 已取消任务，结果 channel 最终关闭
	all4 := <-r4Results
	if len(all4) == 1 {
		check("被强制取消的任务状态", all4[0].Status, runner.StatusCanceled)
	} else {
		check("强制取消后结果条数（可能已交付也可能因无人读取而被丢弃）", len(all4) <= 1, true)
	}

	// ─────────────────────────────────────────────
	section("7. 并发上限：Workers 控制同时执行的任务数")
	r5 := runner.New(runner.Config{Workers: 2, QueueSize: 16})
	var cur, maxConcurrent, completed int
	var mu chan struct{} = make(chan struct{}, 1)
	mu <- struct{}{} // 用带缓冲的 channel 当锁，演示另一种互斥方式
	for i := 0; i < 8; i++ {
		r5.Submit(context.Background(), runner.Task{
			ID: fmt.Sprintf("limit-%d", i),
			Execute: func(ctx context.Context) error {
				<-mu
				cur++
				if cur > maxConcurrent {
					maxConcurrent = cur
				}
				mu <- struct{}{}
				time.Sleep(5 * time.Millisecond)
				<-mu
				cur--
				completed++
				mu <- struct{}{}
				return nil
			},
		})
	}
	r5.Close()
	for range r5.Results() {
	}
	check("8 个任务全部完成", completed, 8)
	check("并发数从未超过 Workers=2", maxConcurrent <= 2, true)
	fmt.Println("  观测到的最大并发数：", maxConcurrent)

	fmt.Println("\n🎉 第 19 章配套示例全部通过")
}
