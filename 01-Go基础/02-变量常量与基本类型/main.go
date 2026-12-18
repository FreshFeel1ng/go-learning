// 第 2 章配套代码：变量、常量与基本类型
// 运行（在本目录）：go run .
package main

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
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

// 包级变量：默认初始化为零值。
var packageLevel int

// 包级常量与枚举：iota 从 0 开始，每遇到一个 ConstSpec 自动加 1。
type Weekday int

const (
	Sunday Weekday = iota // 0
	Monday                // 1（隐式重复前一个表达式 iota）
	Tuesday
	Wednesday
	Thursday
	Friday
	Saturday
)

// 带类型的常量
const Pi float64 = 3.14159

// 无类型常量，使用时会根据上下文自动决定类型
const Big = 1 << 40

// 位标志常量常用左移 + iota
const (
	FlagRead  = 1 << iota // 1
	FlagWrite             // 2
	FlagExec              // 4
)

// 命名返回 / 多返回值示例
func describe() (bool, int, string) {
	var b bool
	var n int
	var s string
	return b, n, s
}

func main() {
	fmt.Println("=== 第 2 章：变量、常量与基本类型 ===")

	// ─────────────────────────────────────────────
	section("1. var、短变量声明与零值")
	var a int = 10
	var b int // 只声明 → 零值 0
	c := 20   // 短变量声明，只能在函数内使用，类型由编译器推断为 int
	var d, e = 1.5, "文本"
	check("var 显式类型", a, 10)
	check("未初始化的 int 是零值", b, 0)
	check("短变量声明", c, 20)
	check("短变量多赋值", []any{d, e}, []any{1.5, "文本"})
	check("包级变量零值", packageLevel, 0)

	// 至少要有一个新变量，短变量声明才能在已有变量上复用 :=
	c, f := 30, 40
	check(":= 同时赋值", []int{c, f}, []int{30, 40})

	// 零值表：每种类型不初始化时都有确定的零值
	var (
		zb  bool
		zi  int
		zu  uint
		zf  float64
		zs  string
		zp  *int
		zr  rune
		zby byte
	)
	check("bool 零值", zb, false)
	check("int 零值", zi, 0)
	check("uint 零值", zu, uint(0))
	check("float64 零值", zf, 0.0)
	check("string 零值", zs, "")
	check("指针零值", zp == nil, true)
	check("rune 零值", zr, rune(0))
	check("byte 零值", zby, byte(0))

	// 命名多返回值正好是各自的零值
	bb, nn, ss := describe()
	check("多返回值零值", []any{bb, nn, ss}, []any{false, 0, ""})

	// ─────────────────────────────────────────────
	section("2. 类型推断与类型转换（无隐式转换）")
	count := 7
	price := 19.9
	fmt.Printf("count 的类型 %T，price 的类型 %T\n", count, price)
	check("int + float 不能直接相加，必须显式转换", float64(count)+price, 26.9)
	// 浮点转 int 是截断而不是四舍五入。注意：常量转换要求目标类型能精确表示，
	// 所以下面必须先放进变量（运行期的 float64 值），才能演示 3.99 → 3。
	f1, f2 := 3.99, -3.99
	check("浮点转 int 是截断不是四舍五入", int(f1), 3)
	check("负数截断向零", int(f2), -3)
	check("整数除法向零取整", 7/2, 3)
	check("商和余数：-7/2 与 -7%2", []int{-7 / 2, -7 % 2}, []int{-3, -1})

	// 整数有明确宽度
	var small int8 = 127
	check("int8 最大值", small, int8(127))
	var u8 uint8 = 255
	check("uint8 最大值", u8, uint8(255))
	// int8(127) + 1 在运行期溢出会回绕成 -128；编译期常量溢出则是编译错误。
	overflow := small + 1
	check("运行期 int8 溢出回绕", overflow, int8(-128))
	fmt.Printf("int 的宽度：%d 位（不同平台可能不同），int64 固定 64 位\n", strconv.IntSize)

	// ─────────────────────────────────────────────
	section("3. 常量、iota 与无类型常量")
	check("常量 Pi", Pi, 3.14159)
	check("iota 枚举", int(Saturday), 6)
	check("iota 自动递增", int(Wednesday), 3)
	check("位标志左移", []int{FlagRead, FlagWrite, FlagExec}, []int{1, 2, 4})
	var bigInt int64 = Big // 无类型常量可按上下文变成 int64
	check("无类型常量适配上下文", bigInt, int64(1)<<40)
	fmt.Printf("Big 是常量，没有固定类型，可用于任意足够大的数值类型\n")

	// ─────────────────────────────────────────────
	section("4. 整数、浮点数与精度")
	var x1 float64 = 0.1
	var x2 float64 = 0.2
	sum := x1 + x2
	fmt.Printf("0.1 + 0.2 = %.20f\n", sum)
	check("浮点不精确：直接比较不相等", sum == 0.3, false)
	check("浮点比较用误差范围", math.Abs(sum-0.3) < 1e-9, true)
	check("金额用整数分", []int{1990 * 3 / 100, (1990 * 3) % 100}, []int{59, 70})

	// 特殊值
	nan := math.NaN()
	check("NaN 不等于自己", nan == nan, false)
	check("用 math.IsNaN 判断", math.IsNaN(nan), true)
	check("正无穷", math.IsInf(math.Inf(1), 1), true)
	var z float64
	fmt.Printf("0.0 / 0.0 会得到 NaN，但这里用 math 包提供常量，避免编译期常量除零：%v\n", z)
	check("float64 有安全整数范围", math.MaxInt64 > 1<<62, true)

	// ─────────────────────────────────────────────
	section("5. 布尔、字符串与字符")
	check("布尔运算", true && !false, true)
	check("字符串拼接", "Go"+"语言", "Go语言")
	s := "Hello, 世界"
	check("len 返回字节数不是字符数", len(s), 13)
	check("utf8.RuneCountInString 返回字符数", utf8.RuneCountInString(s), 9)
	check("字符串不可变：ToUpper 返回新串", []string{s, strings.ToUpper(s)}, []string{"Hello, 世界", "HELLO, 世界"})
	check("ToUpper 改变了 Hello", strings.ToUpper("Hello"), "HELLO")

	// 原始字符串：反引号内不做转义，可跨行
	raw := `第一行
第二行	有制表符 \n 原样显示`
	check("原始字符串保留换行", strings.Count(raw, "多行") == 0 && strings.Contains(raw, "\\n"), true)
	check("解释型字符串支持转义", "\n", "\n")

	// byte 是 uint8 的别名，rune 是 int32 的别名
	var chByte byte = 'A'
	var chRune rune = '中'
	check("byte 是 uint8", fmt.Sprintf("%T", chByte), "uint8")
	check("rune 是 int32", fmt.Sprintf("%T", chRune), "int32")
	check("byte 打印字符", string(chByte), "A")
	check("rune 打印字符", string(chRune), "中")
	check("ASCII 的字节与字符一致", []int{len("A"), utf8.RuneCountInString("A")}, []int{1, 1})
	check("中文占 3 个 UTF-8 字节", []int{len("中"), utf8.RuneCountInString("中")}, []int{3, 1})

	// 遍历字符串按字节 / 按 rune（第 4 章详讲 range）
	bytesCount := 0
	for range []byte(s) {
		bytesCount++
	}
	runeCount := 0
	for range s {
		runeCount++
	}
	check("[]byte 遍历字节", bytesCount, 13)
	check("range string 遍历字符（rune）", runeCount, 9)

	// ─────────────────────────────────────────────
	section("6. strconv 与 fmt：字符串 ↔ 数字")
	n, err := strconv.Atoi("42")
	check("Atoi 成功", []any{n, err == nil}, []any{42, true})
	_, err = strconv.Atoi("abc")
	check("Atoi 失败会返回 error", err != nil, true)
	check("Itoa", strconv.Itoa(2025), "2025")
	check("ParseInt 指定进制和位宽", func() int64 { v, _ := strconv.ParseInt("ff", 16, 64); return v }(), int64(255))
	check("ParseFloat", func() float64 { v, _ := strconv.ParseFloat("3.14", 64); return v }(), 3.14)
	check("FormatFloat 保留两位", strconv.FormatFloat(3.14159, 'f', 2, 64), "3.14")
	check("ParseBool", func() bool { v, _ := strconv.ParseBool("true"); return v }(), true)
	check("fmt.Sprintf 拼接", fmt.Sprintf("%s-%d", "id", 7), "id-7")

	// ─────────────────────────────────────────────
	section("7. 作用域与遮蔽（shadow）")
	outer := "外层"
	if true {
		outer := "内层" // 这是一个新变量，遮蔽了外层同名变量
		check("if 块内是新的 outer", outer, "内层")
	}
	check("离开 if 块外层不变", outer, "外层")
	// 常见坑：:= 会遮蔽外层 err / 变量，导致赋值没有生效
	{
		outer = "已被修改"
	}
	check("同一作用域用 = 才是真正修改", outer, "已被修改")

	// 未使用的局部变量会编译报错：
	// unused := 123 // ← 如果把注释去掉，go run 会报 declared and not used

	fmt.Println("\n🎉 第 2 章配套示例全部通过")
}
