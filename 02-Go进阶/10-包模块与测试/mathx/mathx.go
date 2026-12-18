// Package mathx 是一个演示用的小型工具包，演示包的划分、导出规则与可测试性。
package mathx

import (
	"errors"
	"fmt"
	"math"
)

// ErrDivideByZero 是被零除时返回的哨兵错误，调用方可以用 errors.Is 判断。
var ErrDivideByZero = errors.New("除数不能为零")

// 包级变量（未导出）：只能在本包内部使用。
var callCount int

// init 在包被导入时自动执行，先于 main；常用于初始化配置或注册驱动。
// 同一个包可以有多个 init（按文件名字典序、文件内声明顺序执行），但一般只写一个且保持简单。
func init() {
	callCount = 0
}

// Add 返回两个整数的和。
func Add(a, b int) int {
	callCount++
	return a + b
}

// Divide 返回 a / b，b 为 0 时返回包装后的 ErrDivideByZero。
func Divide(a, b float64) (float64, error) {
	callCount++
	if b == 0 {
		return 0, fmt.Errorf("mathx.Divide(%v, %v): %w", a, b, ErrDivideByZero)
	}
	return a / b, nil
}

// Stats 是汇总统计结果，字段全部导出，便于 JSON 编码和外部读取。
type Stats struct {
	Count int     `json:"count"`
	Sum   int     `json:"sum"`
	Min   int     `json:"min"`
	Max   int     `json:"max"`
	Mean  float64 `json:"mean"`
}

// StatsOf 计算非空整数切片的统计信息；空切片返回错误。
func StatsOf(nums []int) (Stats, error) {
	if len(nums) == 0 {
		return Stats{}, errors.New("mathx: 空切片无法统计")
	}
	s := Stats{Min: nums[0], Max: nums[0]}
	for _, n := range nums {
		s.Count++
		s.Sum += n
		if n < s.Min {
			s.Min = n
		}
		if n > s.Max {
			s.Max = n
		}
	}
	s.Mean = float64(s.Sum) / float64(s.Count)
	return s, nil
}

// Calls 返回导出函数被调用的总次数，用于演示包级状态。
func Calls() int { return callCount }

// unexportedHelper 未导出：包外不可见。
func unexportedHelper() int { return callCount }

// Round2 保留两位小数（四舍五入），浮点显示常用。
func Round2(x float64) float64 {
	return math.Round(x*100) / 100
}

// IsEven 判断是否为偶数。
func IsEven(n int) bool { return n%2 == 0 }
