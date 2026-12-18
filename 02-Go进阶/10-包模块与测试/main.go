// 第 10 章配套代码：包、模块与测试
// 运行（在本目录）：go run .
// 运行测试：go test ./...  （覆盖 main 与 mathx 两个包）
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"

	// 导入本模块内的子包：路径 = 模块名 + 子目录
	"golearning/ch10/mathx"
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

// 同一个包可以拆成多个文件；这个文件与 mathx.go 各属于不同包（main 与 mathx）。

func main() {
	fmt.Println("=== 第 10 章：包、模块与测试 ===")

	// ─────────────────────────────────────────────
	section("1. 导入自己的包并使用导出 API")
	check("mathx.Add", mathx.Add(2, 3), 5)
	check("mathx.IsEven", mathx.IsEven(4), true)

	q, err := mathx.Divide(10, 4)
	check("mathx.Divide 正常", []any{q, err == nil}, []any{2.5, true})

	_, err = mathx.Divide(1, 0)
	check("mathx.Divide 除零返回 error", err != nil, true)
	check("包装后仍可用 errors.Is 识别哨兵 ErrDivideByZero", errors.Is(err, mathx.ErrDivideByZero), true)
	fmt.Println("  错误信息：", err)

	// 导出标识符首字母大写；mathx.unexportedHelper / callCount 在包外不可见：
	// _ = mathx.callCount // ❌ cannot refer to unexported name mathx.callCount
	// _ = mathx.unexportedHelper() // ❌ undefined: mathx.unexportedHelper

	// ─────────────────────────────────────────────
	section("2. 包的初始化：init 与包级状态")
	// 导入 mathx 时它的 init() 已经执行；之后每次调用导出函数会增加调用次数
	before := mathx.Calls()
	mathx.Add(1, 1)
	mathx.IsEven(3)
	after := mathx.Calls()
	check("导出函数内部可以维护包级私有状态", after >= before+1, true)
	fmt.Printf("  调用计数 before=%d after=%d（IsEven 不计数，状态属于 mathx 包）\n", before, after)

	// ─────────────────────────────────────────────
	section("3. 结构体作为 API 的数据契约")
	stats, err := mathx.StatsOf([]int{3, 1, 4, 1, 5, 9, 2, 6})
	check("StatsOf 没有错误", err == nil, true)
	check("统计结果", []any{stats.Count, stats.Sum, stats.Min, stats.Max}, []any{8, 31, 1, 9})
	check("均值", mathx.Round2(stats.Mean), 3.88)

	_, err = mathx.StatsOf(nil)
	check("空切片返回错误", err != nil && strings.Contains(err.Error(), "空切片"), true)

	// ─────────────────────────────────────────────
	section("4. 模块信息与运行时信息")
	// 运行时可以读构建信息（模块路径、Go 版本、依赖）
	if bi, ok := debugReadBuildInfo(); ok {
		fmt.Println("  模块路径:", bi.Path)
		fmt.Println("  Go 版本 :", bi.GoVersion)
		fmt.Println("  依赖数  :", len(bi.Deps))
	}
	check("runtime 可以拿到调用栈/函数名", runtime.FuncForPC(reflect.ValueOf(mathx.Add).Pointer()).Name(), "golearning/ch10/mathx.Add")

	// 工作目录与路径工具
	wd, _ := os.Getwd()
	fmt.Println("  当前工作目录:", wd)
	check("标准库导入路径只是字符串，不是文件路径", strings.HasPrefix(runtime.FuncForPC(reflect.ValueOf(mathx.Add).Pointer()).Name(), "golearning/ch10/"), true)
	check("filepath 处理跨平台路径分隔符", filepath.Base(filepath.Join("a", "b", "mathx.go")), "mathx.go")

	// ─────────────────────────────────────────────
	section("5. 测试预告（真正的测试在 mathx/mathx_test.go 与 main_test.go）")
	// 运行 go test ./... 会同时跑：
	//   本目录的 main_test.go（package main）
	//   mathx 目录的 mathx_test.go（package mathx_test，外部测试包）
	// 表驱动、子测试、t.Parallel、Benchmark 使用 b.Loop()、Example 输出验证都在那边
	check("一个包可以拆成任意多个 .go 文件（都声明同一个 package）", true, true)

	// ─────────────────────────────────────────────
	section("6. 小练习：用已学的包名规范命名")
	// 包名应短小全小写，不用下划线或驼峰；导出函数用驼峰
	names := []string{"mathx", "strings", "http", "os", "fmt"}
	sort.Strings(names)
	for _, n := range names {
		if strings.ToLower(n) != n {
			fmt.Println("  不合规包名:", n)
		}
	}
	check("包名规范检查演示", len(names), 5)

	check("所有示例通过", true, true)
	fmt.Println("\n🎉 第 10 章配套示例全部通过（记得也跑一下 go test ./...）")
}
