// 第 5 章配套代码：函数、闭包与 defer
// 运行（在本目录）：go run .
package main

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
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
// 1. 基本函数：参数、返回值、命名返回值

func add(a, b int) int { // 相邻同类型参数可以合并写类型
	return a + b
}

func divmod(a, b int) (quotient, remainder int) { // 命名返回值，相当于在函数开头声明了两个零值变量
	quotient = a / b
	remainder = a % b
	return // 裸 return：返回当前的命名返回值
}

// 命名返回值 + defer：defer 可以修改返回值（返回值是具名变量时）
func doubleResult() (result int) {
	defer func() { result *= 2 }()
	return 21 // 先赋给 result，再执行 defer，最后真正返回 42
}

// 命名返回值也可以被 defer 用来补充错误信息
func mayFail(fail bool) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("操作失败: %w", err)
		}
	}()
	if fail {
		return errors.New("底层错误")
	}
	return nil
}

// ─────────────────────────────────────────────
// 2. 可变参数

func sum(nums ...int) int {
	total := 0
	for _, n := range nums {
		total += n
	}
	return total
}

// 可变参数前可以有固定参数
func greetAll(prefix string, names ...string) string {
	return prefix + ": " + strings.Join(names, ", ")
}

func namedSum(nums ...int) { // 可变参数在函数内是 []int 切片
	fmt.Printf("  可变参数类型 %T，长度 %d，内容 %v\n", nums, len(nums), nums)
}

// ─────────────────────────────────────────────
// 3. 函数是一等公民：函数类型、高阶函数

type BinaryOp func(int, int) int // 函数类型

func apply(a, b int, op BinaryOp) int {
	return op(a, b)
}

func multiply(a, b int) int { return a * b }

// 函数作为返回值：返回一个加法器
func makeAdder(base int) func(int) int {
	return func(x int) int { return base + x }
}

// 高阶函数模拟 map/filter/reduce
func mapInts(nums []int, f func(int) int) []int {
	out := make([]int, 0, len(nums))
	for _, n := range nums {
		out = append(out, f(n))
	}
	return out
}

func filterInts(nums []int, keep func(int) bool) []int {
	out := make([]int, 0)
	for _, n := range nums {
		if keep(n) {
			out = append(out, n)
		}
	}
	return out
}

func reduceInts(nums []int, init int, f func(acc, n int) int) int {
	acc := init
	for _, n := range nums {
		acc = f(acc, n)
	}
	return acc
}

// ─────────────────────────────────────────────
// 4. 闭包

func newCounter(start int) func() int {
	count := start // 被内部匿名函数捕获，生命周期延长
	return func() int {
		count++
		return count
	}
}

func newAccumulator() (add func(int) int, total func() int) {
	sum := 0
	add = func(x int) int {
		sum += x
		return sum
	}
	total = func() int { return sum }
	return
}

func newBankAccount(initial int) (deposit func(int) int, getBalance func() int) {
	balance := initial
	deposit = func(amount int) int {
		balance += amount
		return balance
	}
	getBalance = func() int { return balance }
	return
}

// ─────────────────────────────────────────────
// 5. defer

// 注意返回值是具名的 order：defer 修改的正是最终返回的那个变量。
// 如果返回值不具名，返回的切片头在 defer 执行前就已经被复制出去了，defer 里的 append 不会反映到返回值上。
func deferOrder() (order []string) {
	defer func() { order = append(order, "defer 1 (最先注册，最后执行)") }()
	defer func() { order = append(order, "defer 2") }()
	defer func() { order = append(order, "defer 3 (最后注册，最先执行)") }()
	order = append(order, "函数体结束")
	return order
}

// defer 的参数在 defer 语句执行时就立即求值，而不是在函数返回时
func deferArgEval() []int {
	x := 1
	defer func() {
		fmt.Printf("  defer 执行时 x=%d\n", x) // 闭包引用变量：看到的是最终值 100
	}()
	defer fmt.Printf("  defer 的参数立即求值：x=%d\n", x) // 这里 x 是 1，已经拷贝给 Printf
	x = 100
	return []int{x}
}

func main() {
	fmt.Println("=== 第 5 章：函数、闭包与 defer ===")

	// ─────────────────────────────────────────────
	section("1. 基本函数与多返回值")
	check("普通函数", add(2, 3), 5)
	q, r := divmod(17, 5)
	check("多返回值", []int{q, r}, []int{3, 2})
	q, _ = divmod(99, 10) // 不需要的余数用 _ 忽略
	check("忽略返回值", q, 9)

	// 命名返回值被 defer 修改
	check("命名返回值被 defer 翻倍", doubleResult(), 42)
	err := mayFail(true)
	check("defer 包装错误信息", err.Error(), "操作失败: 底层错误")
	check("成功时 err 为 nil", mayFail(false), nil)

	// Go 没有默认参数、没有函数重载、没有关键字参数；用可变参数/选项函数/不同函数名代替。

	// ─────────────────────────────────────────────
	section("2. 可变参数")
	check("可变参数求和", sum(), 0) // 不传也行，nums 是 nil 切片
	check("传多个", sum(1, 2, 3, 4), 10)
	nums := []int{5, 6, 7}
	check("传切片要在后面加 ...", sum(nums...), 18)
	check("可变参数前有固定参数", greetAll("成员", "小明", "小红"), "成员: 小明, 小红")
	check("没有可变参数时", greetAll("空"), "空: ")
	namedSum(1, 2, 3)

	// ─────────────────────────────────────────────
	section("3. 函数是一等公民")
	var op BinaryOp = add // 函数可以赋给变量
	check("函数值赋给变量", op(3, 4), 7)
	check("函数作为参数", apply(3, 4, multiply), 12)
	check("传入匿名函数（lambda）", apply(10, 3, func(a, b int) int { return a - b }), 7)

	op = nil
	check("函数类型的零值是 nil", op == nil, true)
	// op(1, 2) // ❌ panic: invalid memory address or nil pointer dereference（调用 nil 函数）

	// 返回函数：柯里化 / 偏函数
	add5 := makeAdder(5)
	check("闭包保存了 base", add5(10), 15)
	check("同一个生成器多次调用各自保存 base", []int{add5(1), makeAdder(100)(1)}, []int{6, 101})

	// map / filter / reduce
	xs := []int{1, 2, 3, 4, 5}
	check("map：平方", mapInts(xs, func(n int) int { return n * n }), []int{1, 4, 9, 16, 25})
	check("filter：偶数", filterInts(xs, func(n int) bool { return n%2 == 0 }), []int{2, 4})
	check("reduce：求和", reduceInts(xs, 0, func(acc, n int) int { return acc + n }), 15)
	check("reduce：拼接字符串", reduceInts([]int{1, 2, 3}, 0, func(acc, _ int) int { return acc*10 + 1 }), 111)

	// 与 JS/Python 对比：Go 没有内置 map/filter/reduce 方法，要自己写泛型函数（第 9 章）或直接写 for 循环。
	// 在 Go 里，显式的 for 循环通常比链式高阶函数更清晰、更快。

	// ─────────────────────────────────────────────
	section("4. 闭包：函数捕获外部变量")
	counter := newCounter(0)
	check("第一次调用", counter(), 1)
	check("第二次调用", counter(), 2)
	check("第三次调用", counter(), 3)

	counterA := newCounter(0)
	counterB := newCounter(100)
	counterA()
	check("不同闭包实例的状态互相独立", []int{counterA(), counterB()}, []int{2, 101})

	add, total := newAccumulator()
	add(10)
	add(20)
	check("闭包共享同一个被捕获变量", total(), 30)
	add(5)
	check("继续累加", total(), 35)

	deposit, getBalance := newBankAccount(50)
	deposit(30)
	check("闭包封装余额（类私有字段的替代）", getBalance(), 80)

	// 经典闭包陷阱：循环中创建闭包
	// Go 1.22+ 循环变量每轮是新的，所以正确捕获 0 1 2
	funcs := make([]func() int, 0, 3)
	for i := 0; i < 3; i++ {
		funcs = append(funcs, func() int { return i })
	}
	got := []int{}
	for _, f := range funcs {
		got = append(got, f())
	}
	check("Go 1.22+ 每次迭代的循环变量都是新的", got, []int{0, 1, 2})

	// 如果需要在旧语义下也正确，或想捕获“当轮快照”，显式拷贝一份
	funcsOld := make([]func() int, 0, 3)
	for i := 0; i < 3; i++ {
		v := i // 每轮新建变量
		funcsOld = append(funcsOld, func() int { return v * 10 })
	}
	gotOld := []int{}
	for _, f := range funcsOld {
		gotOld = append(gotOld, f())
	}
	check("显式拷贝后捕获的是快照", gotOld, []int{0, 10, 20})

	// Go 1.22 起 range 循环变量同样是每轮新的
	rfuncs := []func() string{}
	for _, s := range []string{"a", "b", "c"} {
		rfuncs = append(rfuncs, func() string { return s })
	}
	rgot := []string{}
	for _, f := range rfuncs {
		rgot = append(rgot, f())
	}
	check("range 循环变量同理", rgot, []string{"a", "b", "c"})

	// 闭包最常见的用途
	// 1) 状态封装（计数器/账户）
	// 2) 回调与排序规则
	// 3) 延迟计算
	// 4) 装饰器/中间件（包装函数）

	// ─────────────────────────────────────────────
	section("5. defer：延迟到函数返回前执行")
	check("defer 是 LIFO 栈顺序", deferOrder(), []string{
		"函数体结束",
		"defer 3 (最后注册，最先执行)",
		"defer 2",
		"defer 1 (最先注册，最后执行)",
	})

	check("defer 参数立即求值，闭包捕获变量", deferArgEval(), []int{100})

	// defer 在最常见的用途：资源清理（在同一个函数里依次打开两个资源，返回时逆序关闭）
	cleanups := []string{}
	func() {
		cleanups = append(cleanups, "打开 文件")
		defer func() { cleanups = append(cleanups, "关闭 文件") }()
		cleanups = append(cleanups, "打开 数据库")
		defer func() { cleanups = append(cleanups, "关闭 数据库") }()
		// 即使后面 panic，defer 也会执行（第 8 章）
		cleanups = append(cleanups, "业务处理完成")
	}()
	check("defer 逆序清理资源", cleanups, []string{
		"打开 文件", "打开 数据库", "业务处理完成",
		"关闭 数据库", "关闭 文件",
	})

	// 循环里 defer 的坑：defer 直到函数返回才执行，循环里大量 defer 会堆积
	// ✅ 正确做法：把循环体抽成函数，或用显式 Close
	{
		cnt := 0
		for i := 0; i < 3; i++ {
			func() {
				defer func() { cnt++ }()
			}()
		}
		check("每次小函数返回时 defer 就执行了", cnt, 3)
	}

	// defer 修改命名返回值 vs 修改普通返回值
	check("命名返回值被 defer 修改", doubleResult(), 42)

	// ─────────────────────────────────────────────
	section("6. 值传递语义总览")
	// Go 只有值传递：函数拿到的是实参的副本。
	// - int/string/bool/array/struct：整个拷贝，函数内修改不影响调用方
	// - slice/map：拷贝的是“描述符”（指针/长度/容量），底层数据共享，所以能通过它修改内容
	// - 需要修改调用方变量本身：传指针 *T
	modifyInt := func(x int) { x = 100 }
	v := 1
	modifyInt(v)
	check("int 是值传递", v, 1)

	modifyPtr := func(p *int) { *p = 100 }
	modifyPtr(&v)
	check("指针可以修改调用方", v, 100)

	// 函数值可以比较是否等于 nil，但不能比较两个函数是否相等（只能和 nil 比）
	// fmt.Println(add == multiply) // ❌ func can only be compared to nil

	// 递归复习：汉诺塔步数、斐波那契
	var fib func(n int) int
	fib = func(n int) int {
		if n < 2 {
			return n
		}
		return fib(n-1) + fib(n-2)
	}
	check("递归斐波那契 fib(10)", fib(10), 55)

	check("所有示例通过", true, true)
	fmt.Println("\n🎉 第 5 章配套示例全部通过")
}
