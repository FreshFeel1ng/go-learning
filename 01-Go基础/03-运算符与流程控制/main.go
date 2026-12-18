// 第 3 章配套代码：运算符与流程控制
// 运行（在本目录）：go run .
package main

import (
	"fmt"
	"math"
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

// 演示短路求值：右侧函数会不会被调用
func sideEffect(log *[]string, value bool) bool {
	*log = append(*log, fmt.Sprintf("调用了，返回 %v", value))
	return value
}

func fizzBuzz(n int) string {
	switch {
	case n%15 == 0:
		return "FizzBuzz"
	case n%3 == 0:
		return "Fizz"
	case n%5 == 0:
		return "Buzz"
	default:
		return fmt.Sprintf("%d", n)
	}
}

func sumTo(n int) int {
	sum := 0
	for i := 1; i <= n; i++ {
		sum += i
	}
	return sum
}

func main() {
	fmt.Println("=== 第 3 章：运算符与流程控制 ===")

	// ─────────────────────────────────────────────
	section("1. 算术、比较、逻辑与位运算")
	a, b := 7, 2
	check("加减乘", []int{a + b, a - b, a * b}, []int{9, 5, 14})
	check("整数除法与取余", []int{a / b, a % b}, []int{3, 1})
	check("自增自减是语句不是表达式", func() int { x := 5; x++; x--; x += 2; return x }(), 7)
	check("比较运算", []bool{a > b, a >= 7, a == 7, a != b, b < a}, []bool{true, true, true, true, true})
	check("逻辑运算", []bool{true && false, true || false, !false}, []bool{false, true, true})

	// Go 的 && 和 || 都是短路求值，返回 bool（不像 JS 返回操作数本身）。
	var log []string
	res1 := false && sideEffect(&log, true)
	check("&& 左边为 false 不执行右边", []any{res1, len(log)}, []any{false, 0})
	res2 := true || sideEffect(&log, false)
	check("|| 左边为 true 不执行右边", []any{res2, len(log)}, []any{true, 0})
	res3 := true && sideEffect(&log, true)
	check("右边必须执行时才会被调用", []any{res3, len(log)}, []any{true, 1})

	// 位运算
	x, y := 0b1100, 0b1010
	check("按位与 &", x&y, 0b1000)
	check("按位或 |", x|y, 0b1110)
	check("按位异或 ^", x^y, 0b0110)
	// 按位取反是 ^x：对固定宽度的无符号数取反，得到该宽度的全 1 位模式。
	var zero uint8 = 0
	check("按位取反 ^x（补码）", ^zero, uint8(255))
	check("左移 << 相当于乘 2^n", 1<<10, 1024)
	check("右移 >> 相当于除 2^n", uint8(8)>>1, uint8(4))
	// Go 的取反是 ^（不是 ~）；~ 只出现在泛型约束的底层类型中。
	fmt.Printf("二进制输出：x=%08b y=%08b x&y=%08b x|y=%08b x^y=%08b\n", x, y, x&y, x|y, x^y)

	// 补码：有符号整数的负数用补码表示
	var m1 int8 = -1
	check("int8(-1) 的位模式全是 1", fmt.Sprintf("%08b", uint8(m1)), "11111111")
	// 运行期溢出会回绕（编译期常量溢出则直接报错，所以要先放进变量再相加）
	var minInt8 int8 = math.MinInt8
	check("最小值的相反数仍是自己（溢出回绕）", -minInt8, int8(-128))

	// 优先级：乘除高于加减，位运算优先级低，建议加括号
	check("优先级与括号", c(), 14)

	// ─────────────────────────────────────────────
	section("2. if 语句（条件必须 bool，没有括号，必须有花括号）")
	score := 85
	if score >= 90 {
		fmt.Println("优秀")
	} else if score >= 60 {
		fmt.Println("及格")
	} else {
		fmt.Println("不及格")
	}
	check("if 条件判断", score >= 60, true)

	// if 可以带初始化语句，变量只在 if/else 作用域可见
	if half := score / 2; half > 40 {
		check("if 初始化语句里的变量", half, 42)
	}
	// fmt.Println(half) // ❌ 编译错误：undefined: half

	// Go 没有三元运算符 ?:，用 if 或小函数代替
	maxOf := func(a, b int) int {
		if a > b {
			return a
		}
		return b
	}
	check("没有三元运算符，用 if 表达", maxOf(3, 9), 9)

	// ─────────────────────────────────────────────
	section("3. for 循环（Go 只有 for 一种循环）")
	// 形式一：经典 for init; cond; post
	sum := 0
	for i := 1; i <= 100; i++ {
		sum += i
	}
	check("1 加到 100", sum, 5050)
	check("sumTo(10)", sumTo(10), 55)

	// 形式二：只有条件（相当于 while）
	n := 27
	steps := 0
	for n != 1 {
		if n%2 == 0 {
			n /= 2
		} else {
			n = 3*n + 1
		}
		steps++
	}
	check("Collatz 步数", steps, 111) // 27 的 Collatz 序列步数

	// 形式三：无限循环 for { }，用 break 退出
	count := 0
	for {
		count++
		if count >= 3 {
			break
		}
	}
	check("for {} + break", count, 3)

	// continue 跳过本次循环
	odds := []int{}
	for i := 1; i <= 10; i++ {
		if i%2 == 0 {
			continue
		}
		odds = append(odds, i)
	}
	check("continue 筛出奇数", odds, []int{1, 3, 5, 7, 9})

	// range 遍历
	nums := []int{10, 20, 30}
	total := 0
	for i, v := range nums { // 第一个是下标，第二个是值的副本
		total += i*100 + v
	}
	check("range 切片同时取下标和值", total, 360)
	onlySum := 0
	for _, v := range nums { // 不需要下标就用 _ 丢弃
		onlySum += v
	}
	check("range 丢弃下标", onlySum, 60)
	for i := range nums { // 只取下标
		nums[i] *= 2 // 修改的是原切片
	}
	check("通过下标修改原切片", nums, []int{20, 40, 60})

	// 遍历 map：顺序是随机的，不能依赖顺序
	scores := map[string]int{"语文": 90, "数学": 95}
	keys := []string{}
	for k, v := range scores {
		keys = append(keys, k)
		_ = v
	}
	check("range map 取到所有键", len(keys), 2)

	// 遍历字符串：按 rune 遍历，index 是字节下标
	chars := []rune{}
	indexes := []int{}
	for i, r := range "Go语言" {
		chars = append(chars, r)
		indexes = append(indexes, i)
	}
	check("range string 取字符", string(chars), "Go语言")
	check("range string 下标是字节位置", indexes, []int{0, 1, 2, 5})

	// 遍历整数（Go 1.22+）：for i := range 5 → 0,1,2,3,4
	five := []int{}
	for i := range 5 {
		five = append(five, i)
	}
	check("range 整数 n 生成 0..n-1", five, []int{0, 1, 2, 3, 4})

	// ─────────────────────────────────────────────
	section("4. switch 语句")
	check("FizzBuzz 15", fizzBuzz(15), "FizzBuzz")
	check("FizzBuzz 9", fizzBuzz(9), "Fizz")
	check("FizzBuzz 10", fizzBuzz(10), "Buzz")
	check("FizzBuzz 7", fizzBuzz(7), "7")

	// 自动 break：匹配到一个 case 后不会继续往下穿透
	fallCount := 0
	switch 2 {
	case 1:
		fallCount = 1
	case 2:
		fallCount = 2
	case 3:
		fallCount = 3
	}
	check("switch 默认自动 break", fallCount, 2)

	// 多值 case 与初始化语句
	day := "Sat"
	var kind string
	switch day {
	case "Sat", "Sun":
		kind = "周末"
	case "Mon", "Tue", "Wed", "Thu", "Fri":
		kind = "工作日"
	}
	check("多值 case", kind, "周末")

	// 无表达式的 switch：等价于 if/else if 链，更清晰
	check("无表达式 switch", fizzBuzz(45), "FizzBuzz")

	// 明确使用 fallthrough：会无条件执行下一个 case 的语句体
	penetrate := []int{}
	switch 1 {
	case 1:
		penetrate = append(penetrate, 1)
		fallthrough
	case 2:
		penetrate = append(penetrate, 2)
		fallthrough
	case 3:
		penetrate = append(penetrate, 3)
	case 4:
		penetrate = append(penetrate, 4)
	}
	check("fallthrough 穿透到下一个 case 后停止", penetrate, []int{1, 2, 3})

	// switch 里也能用初始化语句，并且可以没有条件
	switch v := 6; {
	case v > 5:
		check("无表达式 switch + 初始化", v, 6)
	default:
		check("不会走到这里", v, 6)
	}

	// ─────────────────────────────────────────────
	section("5. 带标签的 break / continue")
	// 跳出多层循环
	found := [2]int{-1, -1}
search:
	for i := 0; i < 5; i++ {
		for j := 0; j < 5; j++ {
			if i*5+j == 17 {
				found = [2]int{i, j}
				break search // 跳出 search 标记的那层循环
			}
		}
	}
	check("带标签 break 跳出两层循环", found, [2]int{3, 2})

	// 带标签的 continue 会直接进入被标记的那层循环的下一次迭代，
	// 内层剩下的 j=2 就被跳过了。
	pairs := [][2]int{}
outer:
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			if j == 1 {
				continue outer // j=1 时直接跳到外层 for 的 i++，j=2 不会再执行
			}
			pairs = append(pairs, [2]int{i, j})
		}
	}
	check("带标签 continue", pairs, [][2]int{{0, 0}, {1, 0}, {2, 0}})

	// 带标签的 break 也可以从 switch 里直接跳出外层循环
	stoppedAt := -1
checkOuter:
	for i := 0; i < 5; i++ {
		switch i {
		case 2:
			stoppedAt = i
			break checkOuter
		}
	}
	check("break 标签从 switch 跳出外层 for", stoppedAt, 2)

	// goto 了解即可：现代 Go 很少用，不要用它写普通循环。
	if a := 1; a == 1 {
		goto done
	}
	check("goto 被跳过", false, true)
done:
	check("goto 跳转成功", true, true)

	// ─────────────────────────────────────────────
	section("6. 综合小练习")
	// 9x9 乘法表只打印前几行验证
	var sb strings.Builder
	for i := 1; i <= 3; i++ {
		for j := 1; j <= 3; j++ {
			fmt.Fprintf(&sb, "%d×%d=%-2d ", i, j, i*j)
		}
		sb.WriteString("\n")
	}
	check("打印乘法表前 3 行", []any{sb.Len() > 0, strings.Count(sb.String(), "\n")}, []any{true, 3})

	fmt.Println("\n🎉 第 3 章配套示例全部通过")
}

func c() int {
	return 2 + 3*4
}
