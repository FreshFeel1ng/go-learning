// 第 1 章配套代码：环境搭建与第一个程序
// 运行（在本目录）：go run .
// 运行（在项目根目录）：go run ./01-Go基础/01-环境搭建与第一个程序
package main

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
)

// check 是所有章节示例共用的小断言工具：
// 如果 got 和 want 不相等，就打印具体差异并退出（退出码 1）。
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

// 导出的函数：首字母大写，其他包可以通过 包名.函数名 调用。
func Greet(name string) string {
	return "你好，" + name
}

// 未导出的函数：首字母小写，只在当前包（main 包）内可见。
func secret() string {
	return "只在包内可见"
}

// 多返回值：Go 函数可以一次返回多个结果。
func divmod(a, b int) (int, int) {
	return a / b, a % b
}

func main() {
	fmt.Println("=== 第 1 章：环境搭建与第一个程序 ===")

	// ─────────────────────────────────────────────
	section("1. 第一个程序与 fmt 输出")
	fmt.Println("Hello, Go!") // Println：输出后自动换行
	fmt.Println("第一行", "第二行") // 多个参数之间自动加空格

	name := "Gopher"
	age := 3
	// Printf：用格式化动词输出，不自动换行，需要自己写 \n
	fmt.Printf("姓名：%s，年龄：%d，类型：%T\n", name, age, age)
	fmt.Printf("十进制=%d 二进制=%b 八进制=%o 十六进制=%x 字符=%c\n", 255, 255, 255, 255, 'A')
	fmt.Printf("浮点=%f 保留两位=%.2f 科学计数=%e 一般=%g\n", 3.14159, 3.14159, 1234.5, 3.14159)
	fmt.Printf("布尔=%t 字符串=%q 指针=%p 通用=%v\n", true, "带引号", &name, []int{1, 2, 3})
	fmt.Printf("宽度与对齐：|%5d|%-5d|%05d|\n", 42, 42, 42)

	// Sprint 系列返回字符串而不是直接打印，适合拼接或写入日志。
	msg := fmt.Sprintf("%s 今年 %d 岁", name, age)
	fmt.Println("Sprintf 得到：", msg)
	check("Sprintf 生成字符串", msg, "Gopher 今年 3 岁")
	check("Sprintln 末尾带换行", fmt.Sprintln("hi"), "hi\n")

	// ─────────────────────────────────────────────
	section("2. 注释、导出与包内可见性")
	// 这是单行注释
	/* 这是块注释 */
	check("导出的 Greet 可以调用", Greet("小明"), "你好，小明")
	check("包内小写函数也可以调用", secret(), "只在包内可见")

	// ─────────────────────────────────────────────
	section("3. 函数与多返回值")
	q, r := divmod(17, 5)
	check("17/5 商", q, 3)
	check("17/5 余数", r, 2)

	// _ 用来忽略不想要的值
	q, _ = divmod(99, 10)
	check("忽略余数", q, 9)

	// ─────────────────────────────────────────────
	section("4. Go 工具链与运行环境")
	fmt.Println("Go 版本：", runtime.Version())
	fmt.Println("操作系统：", runtime.GOOS)
	fmt.Println("处理器架构：", runtime.GOARCH)
	fmt.Println("CPU 逻辑核心数：", runtime.NumCPU())
	check("GOARCH 是 amd64 或 arm64 之一", runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64", true)
	check("strings.Repeat 来自标准库", strings.Repeat("ab", 3), "ababab")

	// ─────────────────────────────────────────────
	section("5. 常见错误信息速览")
	// 下面这些错误故意写在注释里，因为一旦编译就会失败：
	//   declared and not used: x        → 声明了局部变量却没用（Go 不允许）
	//   imported and not used: "fmt"    → 导入了包却没用（Go 不允许）
	//   undefined: pritnln              → 拼错了名字
	//   syntax error: unexpected ...    → 少括号、少引号等语法错误
	// 解决办法：读第一行报错、看文件:行号、修正后重新 go run。
	fmt.Println("try: go fmt ./... / go vet ./... / go build")

	// ─────────────────────────────────────────────
	section("6. 程序入口约定")
	// 可执行程序必须：
	//   1) package main
	//   2) func main() 无参数、无返回值
	// main 返回（或执行到末尾）后，所有其他 goroutine 会被直接终止。
	fmt.Println("main 是入口；一个可执行包只能有一个 main 函数。")

	fmt.Println("\n🎉 第 1 章配套示例全部通过")
}
