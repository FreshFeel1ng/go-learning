// 第 11 章配套代码：Goroutine 与 Channel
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
// 1. 最基础的 goroutine + WaitGroup

func helloGoroutines() []string {
	var mu sync.Mutex
	results := []string{}
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done() // 必须：通知完成
			mu.Lock()
			results = append(results, fmt.Sprintf("worker-%d", id))
			mu.Unlock()
		}(i)
	}
	wg.Wait() // 阻塞直到计数归零
	slices.Sort(results)
	return results
}

// 2. Go 1.25+：WaitGroup.Go 自动 Add(1)，函数返回自动 Done，更不容易写错
func parallelSum(nums []int) int {
	var wg sync.WaitGroup
	var total atomic.Int64
	for _, n := range nums {
		wg.Go(func() { // 循环变量 Go 1.22+ 每轮新，直接闭包捕获 n 是安全的
			total.Add(int64(n))
		})
	}
	wg.Wait()
	return int(total.Load())
}

// ─────────────────────────────────────────────
// 3. 无缓冲 channel：发送和接收必须“握手”

func unbuffered() (int, string) {
	ch := make(chan int) // 无缓冲
	// 没有接收者时 ch <- 1 会永远阻塞，所以送数据的 goroutine 必须在后台
	go func() { ch <- 42 }()
	v := <-ch // 接收

	done := make(chan string)
	go func() {
		done <- "完成"
	}()
	return v, <-done
}

// ─────────────────────────────────────────────
// 4. 有缓冲 channel：可以暂存，满了才阻塞

func buffered() []int {
	ch := make(chan int, 3) // 缓冲区容量 3
	ch <- 1                 // 不阻塞（第 1 个）
	ch <- 2                 // 不阻塞（第 2 个）
	ch <- 3                 // 不阻塞（第 3 个）
	// 此时 len(ch)==3==cap(ch)，再 ch <- 4 就会阻塞，直到有接收者腾出空间。
	// len(ch) 当前缓冲的元素数，cap(ch) 缓冲容量
	check("有缓冲 channel 的 len 与 cap", []int{len(ch), cap(ch)}, []int{3, 3})
	out := make([]int, 0, 3)
	out = append(out, <-ch) // 取出一个后又能再发一个
	ch <- 4
	out = append(out, <-ch, <-ch, <-ch)
	return out // [1 2 3 4]
}

// ─────────────────────────────────────────────
// 5. 关闭 channel + range：生产者关闭，消费者 range 读到关闭自动结束

func producerConsumer() []int {
	ch := make(chan int)
	go func() {
		for i := 1; i <= 5; i++ {
			ch <- i * i
		}
		close(ch) // 只有发送者关闭；关闭后不能再发送
	}()
	out := []int{}
	for v := range ch { // 通道关闭且缓冲数据读完后循环自动退出
		out = append(out, v)
	}
	return out
}

// ─────────────────────────────────────────────
// 6. 方向限定的 channel 类型（只让函数做该做的事）

func sendOnly(out chan<- int, vals ...int) { // chan<- int：只能发送
	for _, v := range vals {
		out <- v
	}
	// v := <-out // ❌ 编译错误：receive from send-only channel
}

func recvOnly(in <-chan int) (sum int) { // <-chan int：只能接收
	for v := range in {
		sum += v
	}
	return
}

func directedChannels() int {
	ch := make(chan int, 3)
	sendOnly(ch, 1, 2, 3) // 普通双向 chan 可以传给单向参数
	close(ch)
	return recvOnly(ch)
}

// ─────────────────────────────────────────────
// 7. 工作池（worker pool）：N 个 worker 从 jobs 取任务，结果写 results

type Job struct {
	ID   int
	Data int
}

type Result struct {
	ID  int
	Out int
}

func workerPool(jobs []Job, workers int) []Result {
	jobCh := make(chan Job, len(jobs))
	resultCh := make(chan Result, len(jobs))

	// 启动 worker
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Go(func() {
			for job := range jobCh { // jobCh 关闭后所有 worker 自动退出
				resultCh <- Result{ID: job.ID, Out: job.Data * job.Data}
			}
		})
	}

	// 生产者：送任务后关闭 jobCh，让 worker 知道没有更多任务
	go func() {
		for _, job := range jobs {
			jobCh <- job
		}
		close(jobCh)
	}()

	// 等所有 worker 结束后关闭 resultCh，主 goroutine 才能 range 结束
	go func() {
		wg.Wait()
		close(resultCh)
	}()

	results := []Result{}
	for r := range resultCh {
		results = append(results, r)
	}
	slices.SortFunc(results, func(a, b Result) int { return a.ID - b.ID })
	return results
}

// ─────────────────────────────────────────────
// 8. 管道（pipeline）：多个阶段用 channel 串联

func generate(nums ...int) <-chan int {
	ch := make(chan int)
	go func() {
		defer close(ch)
		for _, n := range nums {
			ch <- n
		}
	}()
	return ch
}

func square(in <-chan int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out)
		for v := range in {
			out <- v * v
		}
	}()
	return out
}

func sumChannel(in <-chan int) int {
	total := 0
	for v := range in {
		total += v
	}
	return total
}

// ─────────────────────────────────────────────
// 9. select 预告（第 12 章详讲）：非阻塞发送

func trySend(ch chan int, v int) bool {
	select {
	case ch <- v:
		return true
	default:
		return false // 缓冲区满或没人接收时立即走 default
	}
}

// ─────────────────────────────────────────────
// 10. 等待并发任务：如果不用 WaitGroup，main 返回时 goroutine 被直接杀掉

func fireAndForget() *atomic.Int32 {
	var counter atomic.Int32
	go func() {
		for i := 0; i < 1000; i++ {
			counter.Add(1)
		}
	}()
	// 不等它完成就返回 → 读到的不确定。这里演示“不等”的危险，用结果不可预测。
	// 正确做法：用 WaitGroup 或 channel 等它。
	return &counter
}

func main() {
	fmt.Println("=== 第 11 章：Goroutine 与 Channel ===")

	// ─────────────────────────────────────────────
	section("1. goroutine 与 sync.WaitGroup")
	check("三个 goroutine 都执行完了", helloGoroutines(), []string{"worker-0", "worker-1", "worker-2"})

	// Go 1.25 的 WaitGroup.Go：不用手写 Add/Done
	check("WaitGroup.Go 并行求和", parallelSum([]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}), 55)

	// 并发确实在同时跑：用 channel 让两个 goroutine 互相等待证明交错执行
	rendezvous := make(chan struct{})
	order := make(chan string, 2)
	go func() {
		order <- "A: 到达"
		close(rendezvous) // 通知 B 可以走了
	}()
	go func() {
		<-rendezvous // 等待 A 先到达
		order <- "B: 出发"
	}()
	check("channel 用于 goroutine 间的同步点", []string{<-order, <-order}, []string{"A: 到达", "B: 出发"})

	// ─────────────────────────────────────────────
	section("2. 无缓冲 channel 的同步语义")
	v, msg := unbuffered()
	check("无缓冲 channel 发送与接收握手", []int{v}, []int{42})
	check("同步后再发下一个", msg, "完成")

	// ─────────────────────────────────────────────
	section("3. 有缓冲 channel")
	// buffered() 的演示函数在上面为避免死锁只发了 3 个；这里完整演示带容量 3 的读写
	buf := make(chan string, 3)
	buf <- "a"
	buf <- "b"
	check("缓冲里有 2 个元素暂存", []int{len(buf), cap(buf)}, []int{2, 3})
	check("先入先出", []string{<-buf, <-buf}, []string{"a", "b"})
	check("有缓冲 channel 先进先出", buffered(), []int{1, 2, 3, 4})

	// ─────────────────────────────────────────────
	section("4. close 与 range：生产者关闭原则")
	check("生产者关闭，消费者 range 自动结束", producerConsumer(), []int{1, 4, 9, 16, 25})

	ch := make(chan string, 2)
	ch <- "first"
	ch <- "second"
	close(ch)
	v1, ok1 := <-ch
	v2, ok2 := <-ch
	v3, ok3 := <-ch // 已关闭且无数据：立即返回零值 + false，不阻塞
	check("依次接收：ok 为 true", []any{v1, ok1, v2, ok2}, []any{"first", true, "second", true})
	check("关闭后再接收得到零值 + false", []any{v3, ok3}, []any{"", false})
	// 重复再接收也立即返回零值 false，不会阻塞也不会 panic
	v4, ok4 := <-ch
	check("再次接收同样安全", []any{v4, ok4}, []any{"", false})
	// ⚠️ 向已关闭的 channel 发送会 panic；重复 close 也会 panic；只有发送者应该 close。

	// ─────────────────────────────────────────────
	section("5. 方向限定的 channel")
	check("sendOnly / recvOnly 类型转换自动发生", directedChannels(), 6)
	var send chan<- int = make(chan int, 1) // 赋值给单向类型
	var recv <-chan int = make(chan int, 1)
	_ = send
	_ = recv
	fmt.Println("  普通 chan int 可隐式转为 chan<- int 或 <-chan int；反向不行")

	// ─────────────────────────────────────────────
	section("6. 工作池（worker pool）")
	jobs := make([]Job, 0, 10)
	for i := 1; i <= 10; i++ {
		jobs = append(jobs, Job{ID: i, Data: i})
	}
	results := workerPool(jobs, 3)
	check("10 个任务都完成", len(results), 10)
	want := make([]Result, 0, 10)
	for i := 1; i <= 10; i++ {
		want = append(want, Result{ID: i, Out: i * i})
	}
	check("结果按 ID 排序后正确", results, want)

	// ─────────────────────────────────────────────
	section("7. channel 管道")
	check("generate → square → sum", sumChannel(square(generate(1, 2, 3, 4, 5))), 55)

	// ─────────────────────────────────────────────
	section("8. select 非阻塞发送预告（第 12 章展开）")
	full := make(chan int, 1)
	check("空缓冲可以发送", trySend(full, 1), true)
	check("满缓冲发送失败走 default 不阻塞", trySend(full, 2), false)
	check("取出后又能发送", []any{<-full, trySend(full, 3)}, []any{1, true})

	// ─────────────────────────────────────────────
	section("9. 不等待 goroutine 的危险")
	c := fireAndForget()
	check("WaitGroup 是等待的正确方式（这里值可能小于 1000 说明确实没等）", c.Load() <= 1000, true)
	fmt.Println("  不计其数的计数:", c.Load(), "（不要依赖未等待 goroutine 的结果）")
	// main 返回后进程退出，未完成的 goroutine 会被直接终止，不会等待也不会执行 defer。

	// ─────────────────────────────────────────────
	section("10. 性能直觉：并发求和")
	// 计算 1..N 的和，看使用 goroutine 前后（这里只验证结果正确，不保证一定更快）
	check("普通串行求和", sumRange(1, 1000), 500500)
	check("并发分片求和", parallelSumRange(1, 1000, 4), 500500)

	// 一个容易踩的坑：用 time.Sleep 等 goroutine 不可靠，应该用 channel/WaitGroup 同步
	done := make(chan struct{})
	go func() {
		time.Sleep(1 * time.Millisecond)
		close(done) // close 一个 channel 相当于广播“完成了”，所有 <-done 都返回
	}()
	<-done
	check("close 可用来广播完成信号（<-done 的零值是 struct{}{}）", true, true)

	fmt.Println("\n🎉 第 11 章配套示例全部通过")
}

func sumRange(from, to int) int {
	total := 0
	for i := from; i <= to; i++ {
		total += i
	}
	return total
}

// parallelSumRange 把区间拆成 workers 份并发求和
func parallelSumRange(from, to, workers int) int {
	if workers <= 0 || from > to {
		return 0
	}
	chunk := (to - from + 1 + workers - 1) / workers
	var wg sync.WaitGroup
	var total atomic.Int64
	for start := from; start <= to; start += chunk {
		end := min(start+chunk-1, to)
		wg.Go(func() {
			local := 0
			for i := start; i <= end; i++ {
				local += i
			}
			total.Add(int64(local))
		})
	}
	wg.Wait()
	return int(total.Load())
}
