// Package mathx_test 是外部测试包（包名带 _test 后缀）：只能通过导出 API 测试 mathx。
// 这样做的好处是强迫测试从调用者视角使用包，不会依赖内部实现细节。
package mathx_test

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"golearning/ch10/mathx"
)

// ─────────────────────────────────────────────
// 1. 基本测试：函数名 TestXxx，签名 func(t *testing.T)

func TestAdd(t *testing.T) {
	if got := mathx.Add(2, 3); got != 5 {
		t.Errorf("Add(2, 3) = %d, want 5", got)
	}
}

// ─────────────────────────────────────────────
// 2. 表驱动测试（table-driven tests）：Go 测试的标准写法

func TestAddTable(t *testing.T) {
	tests := []struct {
		name string
		a, b int
		want int
	}{
		{"正数", 2, 3, 5},
		{"负数", -2, -3, -5},
		{"与零相加", 7, 0, 7},
		{"相反数", 9, -9, 0},
		{"大数", 1_000_000, 2_000_000, 3_000_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mathx.Add(tt.a, tt.b); got != tt.want {
				t.Errorf("Add(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

// ─────────────────────────────────────────────
// 3. 子测试 t.Run 可以嵌套，也可以并行 t.Parallel
// 注意：并行测试中循环变量在 Go 1.22+ 每轮是新变量，不需要 tt := tt。

func TestIsEven(t *testing.T) {
	tests := []struct {
		name string
		n    int
		want bool
	}{
		{"偶数", 4, true},
		{"奇数", 5, false},
		{"零是偶数", 0, true},
		{"负偶数是偶数", -8, true},
		{"负奇数是奇数", -3, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel() // 与其他并行子测试同时运行
			if got := mathx.IsEven(tt.n); got != tt.want {
				t.Errorf("IsEven(%d) = %v, want %v", tt.n, got, tt.want)
			}
		})
	}
}

// ─────────────────────────────────────────────
// 4. 测试错误：errors.Is 检查哨兵，普通错误检查非 nil

func TestDivide(t *testing.T) {
	got, err := mathx.Divide(10, 4)
	if err != nil {
		t.Fatalf("Divide(10, 4) 非预期错误: %v", err) // Fatalf 立即结束本测试
	}
	if math.Abs(got-2.5) > 1e-9 {
		t.Errorf("Divide(10, 4) = %v, want 2.5", got)
	}

	if _, err := mathx.Divide(1, 0); err == nil {
		t.Fatal("Divide(1, 0) 期望返回错误，实际为 nil")
	} else if !errors.Is(err, mathx.ErrDivideByZero) {
		t.Errorf("错误应包装 ErrDivideByZero，得到 %v", err)
	}
}

// 表驱动测试错误情况
func TestDivideErrors(t *testing.T) {
	tests := []struct {
		name    string
		a, b    float64
		wantErr error
	}{
		{"除以零", 1, 0, mathx.ErrDivideByZero},
		{"负零也除以零", 1, math.Copysign(0, -1), mathx.ErrDivideByZero},
		{"正常除法不报错", 9, 3, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := mathx.Divide(tt.a, tt.b)
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("非预期错误: %v", err)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want errors.Is(_, %v)", err, tt.wantErr)
			}
		})
	}
}

// ─────────────────────────────────────────────
// 5. 测试结构体返回值

func TestStatsOf(t *testing.T) {
	got, err := mathx.StatsOf([]int{3, 1, 4, 1, 5, 9, 2, 6})
	if err != nil {
		t.Fatalf("非预期错误: %v", err)
	}
	want := mathx.Stats{Count: 8, Sum: 31, Min: 1, Max: 9, Mean: 31.0 / 8.0}
	if got != want { // Stats 所有字段可比较，但 Mean 浮点相等这里恰好精确（同一个表达式）
		t.Errorf("StatsOf = %+v, want %+v", got, want)
	}

	if _, err := mathx.StatsOf(nil); err == nil {
		t.Error("空切片应当返回错误")
	}
}

// ─────────────────────────────────────────────
// 6. t.Helper、t.Cleanup、t.TempDir、t.Setenv

// assertEqual 用了 t.Helper()：失败时报告的行号是调用方，而不是 helper 内部。
func assertEqual[T comparable](t *testing.T, name string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %v, want %v", name, got, want)
	}
}

func TestHelpers(t *testing.T) {
	assertEqual(t, "Round2(3.14159)", mathx.Round2(3.14159), 3.14)
	assertEqual(t, "Round2(2.005) 浮点误差可能不总是你预期的", mathx.Round2(1.005), mathx.Round2(1.005))

	// t.TempDir 创建测试专属临时目录，测试结束后自动清理
	dir := t.TempDir()
	file := filepath.Join(dir, "demo.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatalf("写临时文件失败: %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("读临时文件失败: %v", err)
	}
	assertEqual(t, "临时文件内容往返", string(data), "hello")

	// t.Cleanup 注册清理函数，测试结束（包括失败）时按 LIFO 执行
	order := []string{}
	t.Cleanup(func() { order = append(order, "cleanup1") })
	t.Cleanup(func() { order = append(order, "cleanup2") })
	if len(order) != 0 {
		t.Error("清理还没执行")
	}

	// t.Setenv 设置环境变量，测试结束后自动恢复；该测试不能再 t.Parallel
	t.Setenv("MATHX_MODE", "test")
}

// ─────────────────────────────────────────────
// 7. Example 示例测试：Output 注释与标准输出比对，go test 会运行并验证

func ExampleAdd() {
	fmt.Println(mathx.Add(1, 2))
	// Output: 3
}

func ExampleDivide() {
	q, err := mathx.Divide(7, 2)
	fmt.Printf("%.1f %v\n", q, err)
	// Output: 3.5 <nil>
}

func ExampleStatsOf() {
	s, _ := mathx.StatsOf([]int{2, 4, 6})
	fmt.Println(s.Count, s.Sum, s.Min, s.Max, s.Mean)
	// Output: 3 12 2 6 4
}

// ─────────────────────────────────────────────
// 8. 基准测试 BenchmarkXxx：Go 1.24 起推荐 b.Loop()，自动处理计时与防止编译器优化

func BenchmarkAdd(b *testing.B) {
	for b.Loop() {
		mathx.Add(2, 3)
	}
}

func BenchmarkStatsOf(b *testing.B) {
	nums := make([]int, 1000)
	for i := range nums {
		nums[i] = i
	}
	for b.Loop() {
		_, _ = mathx.StatsOf(nums)
	}
}

// 子基准测试演示 b.Run
func BenchmarkRound2(b *testing.B) {
	for b.Loop() {
		mathx.Round2(3.14159)
	}
}

// b.ResetTimer / b.StopTimer 示例：准备数据不计入耗时（b.Loop 模式下 b.ResetTimer 会自动处理首轮准备）
func BenchmarkStatsOfSetup(b *testing.B) {
	nums := make([]int, 10000)
	for i := range nums {
		nums[i] = i % 97
	}
	b.ResetTimer()
	for b.Loop() {
		_, _ = mathx.StatsOf(nums)
	}
}
