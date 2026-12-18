// 第 8 章配套代码：错误处理与 panic/recover
// 运行（在本目录）：go run .
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"strconv"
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
// 1. 哨兵错误（sentinel error）

var (
	ErrNotFound     = errors.New("资源不存在")
	ErrUnauthorized = errors.New("未授权")
)

// ─────────────────────────────────────────────
// 2. 自定义错误类型

type ValidationError struct {
	Field string
	Value any
	Msg   string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("字段 %q 校验失败（值 %v）: %s", e.Field, e.Value, e.Msg)
}

type User struct {
	Name string
	Age  int
}

// 返回带类型信息的错误，让调用方可以 errors.As 取出
func validateUser(u User) error {
	if strings.TrimSpace(u.Name) == "" {
		return &ValidationError{Field: "Name", Value: u.Name, Msg: "不能为空"}
	}
	if u.Age < 0 || u.Age > 150 {
		return &ValidationError{Field: "Age", Value: u.Age, Msg: "必须在 0~150 之间"}
	}
	return nil
}

// ─────────────────────────────────────────────
// 3. 用 %w 包装错误，形成错误链

func loadUser(id int) error {
	if id == 0 {
		return fmt.Errorf("loadUser(%d): %w", id, ErrNotFound)
	}
	return nil
}

func loadOrder(id int) error {
	if err := loadUser(id); err != nil {
		// %w：包装并保留原始错误，使 errors.Is/As 能继续向下查找
		return fmt.Errorf("加载订单失败: %w", err)
	}
	return nil
}

// 一次包装多个错误（Go 1.20+ 支持多个 %w），errors.Is 对任一个成立即可
func multiWrap() error {
	return fmt.Errorf("批量失败: %w; %w", ErrNotFound, ErrUnauthorized)
}

// ─────────────────────────────────────────────
// 4. 自定义 Is 方法（让 errors.Is 按业务语义判断）

type PermissionError struct {
	Resource string
	Action   string
}

func (e *PermissionError) Error() string {
	return fmt.Sprintf("无权对 %s 执行 %s", e.Resource, e.Action)
}

// 让 PermissionError 链满足 ErrUnauthorized：即使没有用 %w 包装，errors.Is 也会调用这个方法
func (e *PermissionError) Is(target error) bool {
	return target == ErrUnauthorized
}

// ─────────────────────────────────────────────
// 5. panic / recover

// 库函数应返回错误而不是 panic；只有在“编程错误”或无法继续时 panic
func mustPositive(n int) int {
	if n <= 0 {
		panic("n 必须为正数") // panic 参数可以是任意类型，通常是 string 或 error
	}
	return n
}

// safeDivide 把内部 panic 转成 error，在包/请求边界恢复
func safeDivide(a, b int) (result int, err error) {
	defer func() {
		if r := recover(); r != nil {
			// r 是 panic 的参数
			err = fmt.Errorf("除零错误: %v", r)
		}
	}()
	return a / b, nil
}

// recover 只在 defer 中直接调用才有效
func recoverWorks() (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprintf("捕获到: %v", r)
		}
	}()
	panic("出错了")
}

func recoverOnlyInDefer() (msg string) {
	// 在普通函数里调用 recover 永远是 nil
	if r := recover(); r != nil {
		msg = "永远不会到这里"
	}
	panic("这个 panic 不会被捕获，会传播给调用方")
}

// 重新 panic：记录日志后继续向上传播
func rethrow() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("  日志：记录了一次 panic:", r)
			panic(r) // 重新抛出
		}
	}()
	panic("原始故障")
}

// 有返回值时 recover 必须处理命名返回值，否则返回零值
func parseWithRecover(s string) (n int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("解析失败: %v", r)
			n = -1
		}
	}()
	return strconv.Atoi(s) // Atoi 本身不 panic，这里演示正常路径
}

// 真实会 panic 的例子：切片越界。recover 之后函数正常返回
func safeIndex(s []int, i int) (v int, err error) {
	defer func() {
		if r := recover(); r != nil {
			if msg, ok := r.(error); ok {
				err = fmt.Errorf("越界访问: %v", msg)
			} else {
				err = fmt.Errorf("panic: %v", r)
			}
		}
	}()
	return s[i], nil
}

func main() {
	fmt.Println("=== 第 8 章：错误处理与 panic/recover ===")

	// ─────────────────────────────────────────────
	section("1. error 是普通返回值")
	n, err := strconv.Atoi("42")
	check("成功：err == nil", []any{n, err == nil}, []any{42, true})

	n, err = strconv.Atoi("abc")
	check("失败：返回零值 + 错误", n, 0)
	check("err 非 nil 且信息可读", err != nil && strings.Contains(err.Error(), "invalid syntax"), true)
	fmt.Println("  原始错误信息：", err)

	// errors.New 与 fmt.Errorf 构造错误
	e1 := errors.New("简单错误")
	e2 := fmt.Errorf("带参数的错误: code=%d name=%s", 404, "not found")
	check("errors.New", e1.Error(), "简单错误")
	check("fmt.Errorf 格式化错误", e2.Error(), "带参数的错误: code=404 name=not found")

	// ─────────────────────────────────────────────
	section("2. 哨兵错误与 errors.Is")
	_, err = os.Open("一个肯定不存在的文件.txt")
	check("打开不存在的文件返回错误", err != nil, true)
	check("errors.Is 判断是否为 os.ErrNotExist", errors.Is(err, os.ErrNotExist), true)
	check("errors.Is 也可以判断 fs.ErrNotExist（同一个值）", errors.Is(err, fs.ErrNotExist), true)
	fmt.Println("  os.Open 错误：", err)

	// 用哨兵错误表示业务错误
	lookup := func(id int) error {
		if id != 1 {
			return ErrNotFound
		}
		return nil
	}
	check("命中", lookup(1), nil)
	check("errors.Is 哨兵匹配", errors.Is(lookup(2), ErrNotFound), true)
	check("不是同一个哨兵的语义", errors.Is(lookup(2), ErrUnauthorized), false)

	// ─────────────────────────────────────────────
	section("3. 用 %w 包装错误链")
	err = loadOrder(0)
	check("包装后错误信息包含上下文", strings.Contains(err.Error(), "加载订单失败"), true)
	fmt.Println("  完整错误链：", err)
	check("errors.Is 穿透多层包装找到 ErrNotFound", errors.Is(err, ErrNotFound), true)
	check("errors.Is 不对无关错误成立", errors.Is(err, ErrUnauthorized), false)

	// Unwrap 可以手动拆开一层
	unwrapped := errors.Unwrap(err)
	check("errors.Unwrap 拆一层", unwrapped.Error(), "loadUser(0): 资源不存在")
	check("再拆一层得到哨兵本身", errors.Is(unwrapped, ErrNotFound), true)

	// %v 不建立链，只是把错误文本拼进去；%w 才能让 errors.Is/As 识别
	noWrap := fmt.Errorf("只是文本: %v", ErrNotFound)
	check("%v 不保留错误链", errors.Is(noWrap, ErrNotFound), false)
	withWrap := fmt.Errorf("包装: %w", ErrNotFound)
	check("%w 保留错误链", errors.Is(withWrap, ErrNotFound), true)

	// 多个 %w（Go 1.20+）
	mw := multiWrap()
	check("多错误包装：errors.Is 对任一个成立", []bool{errors.Is(mw, ErrNotFound), errors.Is(mw, ErrUnauthorized)}, []bool{true, true})

	// ─────────────────────────────────────────────
	section("4. errors.As：取出自定义错误类型")
	err = validateUser(User{Name: "", Age: 20})
	check("校验失败返回非 nil", err != nil, true)
	fmt.Println("  校验错误：", err)

	var ve *ValidationError
	check("errors.As 匹配具体类型", errors.As(err, &ve), true)
	check("取出后可以访问字段", ve.Field, "Name")

	wrapped := fmt.Errorf("创建用户失败: %w", err)
	var ve2 *ValidationError
	check("errors.As 也能穿透包装", errors.As(wrapped, &ve2), true)
	check("两层都能拿到同一条错误字段", ve2.Msg, "不能为空")

	var nf *ValidationError
	otherErr := validateUser(User{Name: "小明", Age: 200})
	check("errors.As 对另一种错误也能取到", errors.As(otherErr, &nf) && nf.Field == "Age", true)
	check("类型不匹配时 errors.As 返回 false 且 target 不变", errors.As(ErrNotFound, &nf) == false, true)

	// Go 1.26 新增了泛型版本 errors.AsType[*ValidationError](err)，返回 (target, found)，
	// 写法更简洁；本教程 go.mod 声明 go 1.25.0，为了版本兼容这里统一使用 errors.As。

	// errors.As 的第二个参数必须是指向目标类型的指针
	// errors.As(err, ve) // ❌ 传值而不是指针：panic: errors: target must be a non-nil pointer

	// ─────────────────────────────────────────────
	section("5. 自定义 Is 方法")
	pe := &PermissionError{Resource: "订单", Action: "删除"}
	check("自定义 Error()", pe.Error(), "无权对 订单 执行 删除")
	check("自定义 Is 让错误匹配更高层语义 ErrUnauthorized", errors.Is(pe, ErrUnauthorized), true)
	check("自定义 Is 不影响不匹配的目标", errors.Is(pe, ErrNotFound), false)
	wrappedPe := fmt.Errorf("操作被拒绝: %w", pe)
	check("包装后自定义 Is 依然有效", errors.Is(wrappedPe, ErrUnauthorized), true)

	// ─────────────────────────────────────────────
	section("6. panic 与 recover")
	// 正常执行时不会 panic
	check("正常调用", mustPositive(5), 5)

	// 捕获 panic 以免程序退出，同时验证发生了什么
	var caught any
	func() {
		defer func() { caught = recover() }()
		mustPositive(-1)
		fmt.Println("  这行不会执行")
	}()
	check("panic 被 recover 捕获", caught, "n 必须为正数")

	// 运行时 panic：除零
	var r any
	func() {
		defer func() { r = recover() }()
		x, y := 1, 0
		_ = x / y
	}()
	check("除以 0 触发运行时 panic", strings.Contains(fmt.Sprint(r), "divide by zero"), true)

	// 切片越界（要用变量下标，编译期常量越界直接编译错误）
	var r2 any
	func() {
		defer func() { r2 = recover() }()
		xs := []int{1, 2, 3}
		idx := 5
		_ = xs[idx]
	}()
	check("越界触发运行时 panic", strings.Contains(fmt.Sprint(r2), "index out of range"), true)
	fmt.Println("  越界 panic 信息：", r2)

	// nil map 赋值、nil 接口调用、单向关闭 channel 等都会 panic，见各章

	// 把 panic 转成 error 的标准写法
	res, err := safeDivide(10, 2)
	check("正常除法", []any{res, err == nil}, []any{5, true})
	res, err = safeDivide(10, 0)
	check("除零被转成 error", []any{res, err != nil, strings.Contains(err.Error(), "除零错误")}, []any{0, true, true})
	fmt.Println("  recover 后的错误：", err)

	// recover 只能在 defer 的直接函数中生效
	check("defer 中 recover 正常捕获", recoverWorks(), "捕获到: 出错了")

	// 普通函数里调用 recover 无效：这个 panic 会继续传播，这里用外层 defer 接住来演示
	outerCaught := func() (msg string) {
		defer func() {
			if r := recover(); r != nil {
				msg = fmt.Sprintf("外层捕获到: %v", r)
			}
		}()
		return recoverOnlyInDefer()
	}()
	check("recover 不在 defer 中调用无效", outerCaught, "外层捕获到: 这个 panic 不会被捕获，会传播给调用方")

	// 重新 panic（用外层捕获演示传播）
	reCaught := func() (msg string) {
		defer func() {
			if r := recover(); r != nil {
				msg = fmt.Sprintf("外层收到: %v", r)
			}
		}()
		rethrow()
		return "不会到这里"
	}
	check("记录日志后重新 panic，外层能再次 recover", reCaught(), "外层收到: 原始故障")

	// 有命名返回值时 recover 可以设置 err
	v, err := parseWithRecover("7")
	check("recover 配合命名返回值（正常路径）", []any{v, err == nil}, []any{7, true})

	// nil map 写入 panic 演示
	var r3 any
	func() {
		defer func() { r3 = recover() }()
		var m map[string]int
		m["a"] = 1
	}()
	check("nil map 写入 panic", strings.Contains(fmt.Sprint(r3), "assignment to entry in nil map"), true)

	// ─────────────────────────────────────────────
	section("7. panic 与 error 的取舍")
	// 用 error 返回（预期内的失败）：文件不存在、网络超时、输入校验失败、解析失败
	// 用 panic（程序 bug / 无法继续）：数组越界、nil 解引用、违反前置条件（库内部）、初始化失败
	// 原则：
	//   1. 库代码不要随意 panic，返回 error 让调用方决定
	//   2. 在 goroutine 里的 panic 无法被其他 goroutine recover，必须自己在 goroutine 内 defer recover
	//   3. recover 通常只在进程/请求/任务边界使用（如 HTTP 中间件、worker 顶层）
	//   4. 不要用 panic 做普通控制流或错误传递
	fmt.Println("  这条规则记牢：error 给调用方处理，panic 给程序员修 bug")

	// 错误处理最佳实践示例：补充上下文但不重复包装、不吞错
	process := func(id int) error {
		if err := loadOrder(id); err != nil {
			return fmt.Errorf("process order %d: %w", id, err) // 补充了什么操作失败
		}
		return nil
	}
	err = process(0)
	check("逐层补充上下文最终仍能 Is 到根因", errors.Is(err, ErrNotFound), true)
	fmt.Println("  带上下文的最终错误：", err)

	check("所有示例通过", true, true)
	fmt.Println("\n🎉 第 8 章配套示例全部通过")
}
