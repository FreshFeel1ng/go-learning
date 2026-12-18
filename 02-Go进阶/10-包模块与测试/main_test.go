package main

// 包内测试：与 main.go 同属 package main，可以直接测试 main.go 里的未导出函数。
// 测试文件以 _test.go 结尾，只在 go test 时编译，不会进入正式二进制。

import (
	"strings"
	"testing"
)

// sumEven 是被测的未导出函数（生产代码也可以直接放在 main.go 里；这里放测试文件只为演示包内测试）。
func sumEven(nums []int) int {
	total := 0
	for _, n := range nums {
		if n%2 == 0 {
			total += n
		}
	}
	return total
}

func TestSumEven(t *testing.T) {
	tests := []struct {
		name string
		in   []int
		want int
	}{
		{"混合", []int{1, 2, 3, 4, 5, 6}, 12},
		{"全奇数", []int{1, 3, 5}, 0},
		{"空切片", nil, 0},
		{"负数偶数", []int{-2, -3, 4}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sumEven(tt.in); got != tt.want {
				t.Errorf("sumEven(%v) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

// 测试 main 包内部也能使用 strings 等标准库
func TestPackageInternal(t *testing.T) {
	if !strings.Contains("golearning", "go") {
		t.Fatal("unreachable")
	}
}
