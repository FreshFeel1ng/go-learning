// 第 9 章配套代码：泛型
// 运行（在本目录）：go run .
package main

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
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
// 1. 泛型函数

// 没有泛型之前的写法：参数 any，返回值 any，用的时候要断言，类型不安全
func SumAny(nums []any) any {
	total := 0.0
	for _, n := range nums {
		total += n.(float64) // 类型不对运行期 panic
	}
	return total
}

// 泛型版本：T 是类型参数，约束是 ~float64 | ~int64 | ~int
// ~ 表示“底层类型是”，这样 type MyInt int 之类也能用
type Number interface {
	~int | ~int64 | ~float64
}

func Sum[T Number](nums []T) T {
	var total T // 零值可以是各种数值
	for _, n := range nums {
		total += n
	}
	return total
}

// 约束 any：不限制类型
func First[T any](items []T) (T, bool) {
	if len(items) == 0 {
		var zero T
		return zero, false
	}
	return items[0], true
}

// 约束 comparable：可用 == / !=，也能做 map 的 key
func Contains[T comparable](items []T, target T) bool {
	for _, it := range items {
		if it == target {
			return true
		}
	}
	return false
}

// 标准库 cmp.Ordered（~int | ~int8 ... | ~string | ~float64）
func Max[T cmp.Ordered](items []T) (T, error) {
	if len(items) == 0 {
		var zero T
		return zero, fmt.Errorf("空切片没有最大值")
	}
	m := items[0]
	for _, it := range items[1:] {
		if it > m {
			m = it
		}
	}
	return m, nil
}

// Map / Filter / Reduce
func Map[T, U any](items []T, f func(T) U) []U {
	out := make([]U, 0, len(items))
	for _, it := range items {
		out = append(out, f(it))
	}
	return out
}

func Filter[T any](items []T, keep func(T) bool) []T {
	out := make([]T, 0)
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}

func Reduce[T, Acc any](items []T, init Acc, f func(Acc, T) Acc) Acc {
	acc := init
	for _, it := range items {
		acc = f(acc, it)
	}
	return acc
}

// ─────────────────────────────────────────────
// 2. 泛型类型

// 栈：后进先出
type Stack[T any] struct {
	items []T
}

func (s *Stack[T]) Push(v T) { s.items = append(s.items, v) }

func (s *Stack[T]) Pop() (T, bool) {
	var zero T
	if len(s.items) == 0 {
		return zero, false
	}
	v := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return v, true
}

func (s *Stack[T]) Peek() (T, bool) {
	var zero T
	if len(s.items) == 0 {
		return zero, false
	}
	return s.items[len(s.items)-1], true
}

func (s *Stack[T]) Len() int      { return len(s.items) }
func (s *Stack[T]) IsEmpty() bool { return len(s.items) == 0 }

// 集合：底层还是 map[T]struct{}，但用起来类型安全
type Set[T comparable] map[T]struct{}

func NewSet[T comparable](items ...T) Set[T] {
	s := make(Set[T], len(items))
	for _, it := range items {
		s[it] = struct{}{}
	}
	return s
}

func (s Set[T]) Add(v T)           { s[v] = struct{}{} }
func (s Set[T]) Contains(v T) bool { _, ok := s[v]; return ok }
func (s Set[T]) Remove(v T)        { delete(s, v) }
func (s Set[T]) Len() int          { return len(s) }

// 两个集合的交集与并集（返回新集合）
func (s Set[T]) Union(other Set[T]) Set[T] {
	out := make(Set[T], len(s)+len(other))
	for k := range s {
		out[k] = struct{}{}
	}
	for k := range other {
		out[k] = struct{}{}
	}
	return out
}

func (s Set[T]) Intersect(other Set[T]) Set[T] {
	out := make(Set[T])
	for k := range s {
		if other.Contains(k) {
			out[k] = struct{}{}
		}
	}
	return out
}

// 缓存：键可比较，值任意
type Cache[K comparable, V any] struct {
	data map[K]V
}

func NewCache[K comparable, V any]() *Cache[K, V] {
	return &Cache[K, V]{data: make(map[K]V)}
}

func (c *Cache[K, V]) Get(key K) (V, bool) {
	v, ok := c.data[key]
	return v, ok
}

func (c *Cache[K, V]) Set(key K, value V) {
	c.data[key] = value
}

// GetOrLoad：不存在时用 loader 生成并缓存（经典用法）
func (c *Cache[K, V]) GetOrLoad(key K, loader func(K) V) V {
	if v, ok := c.Get(key); ok {
		return v
	}
	v := loader(key)
	c.Set(key, v)
	return v
}

// Pair 二元组
type Pair[A, B any] struct {
	First  A
	Second B
}

// 泛型类型的方法：可以引用类型自带的类型参数 T、K、V；
// 但是**方法本身不能再引入新的类型参数**（不能写 func (s *Stack[T]) MapTo[U any]() []U）。
// 需要新类型参数时写成顶层泛型函数。
func MapTo[T, U any](s *Stack[T], f func(T) U) []U {
	out := make([]U, 0, s.Len())
	for _, it := range s.items {
		out = append(out, f(it))
	}
	return out
}

// 带 ~ 的自定义类型约束
type MyInt int

func DoubleAll[T ~int | ~float64](nums []T) []T {
	out := make([]T, len(nums))
	for i, n := range nums {
		out[i] = n * 2
	}
	return out
}

func main() {
	fmt.Println("=== 第 9 章：泛型 ===")

	// ─────────────────────────────────────────────
	section("1. 类型参数与类型推断")
	check("泛型求和 int", Sum([]int{1, 2, 3, 4}), 10)
	check("泛型求和 float64", Sum([]float64{1.5, 2.5}), 4.0)
	// 类型实参通常可由编译器推断出来；也可以显式写出方括号
	check("显式类型实参", Sum[int64]([]int64{10, 20}), int64(30))

	// 自定义底层类型也满足 ~int 约束
	myNums := []MyInt{1, 2, 3}
	check("~ 允许底层类型为 int 的自定义类型", Sum(myNums), MyInt(6))
	check("~int 的通用函数", DoubleAll([]MyInt{1, 2}), []MyInt{2, 4})
	check("同时适用于 float64", DoubleAll([]float64{1.5, 2}), []float64{3, 4})

	check("any 约束：First 字符串", func() string { v, _ := First([]string{"a", "b"}); return v }(), "a")
	check("any 约束：空切片返回零值 false", func() bool { _, ok := First([]int{}); return ok }(), false)
	check("泛型也能用结构体", func() string {
		type P struct{ X, Y int }
		p, _ := First([]P{{X: 1, Y: 2}})
		return fmt.Sprintf("%d-%d", p.X, p.Y)
	}(), "1-2")

	check("comparable：可使用 ==", Contains([]string{"go", "js"}, "go"), true)
	check("comparable：不包含", Contains([]int{1, 2, 3}, 9), false)
	// Contains([][]int{{1}}, []int{1}) // ❌ []int 不满足 comparable

	// cmp.Ordered 内置约束
	mx, err := Max([]int{3, 9, 2, 7})
	check("cmp.Ordered 最大值", []any{mx, err == nil}, []any{9, true})
	mxs, _ := Max([]string{"apple", "banana", "cherry"})
	check("同一函数用于 string", mxs, "cherry")
	_, err = Max([]float64{})
	check("空切片返回 error", err != nil, true)

	// 显式类型实参在某些不能推断的场景需要：例如下面 U 不能从参数推断时
	// Map 的 T 从 items 推断，U 从 f 推断，都可以省略。

	// ─────────────────────────────────────────────
	section("2. any + 断言 vs 泛型")
	check("老写法 any", SumAny([]any{1.5, 2.5}), 4.0)
	// SumAny([]any{"a", "b"}) 编译通过，运行期 panic(type assertion)
	// Sum([]string{"a"}) 直接编译错误：string does not satisfy Number
	fmt.Println("  泛型把类型错误从运行期提前到编译期")

	// ─────────────────────────────────────────────
	section("3. Map / Filter / Reduce（泛型版）")
	nums := []int{1, 2, 3, 4, 5}
	check("Map 改变类型 int → string", Map(nums, func(n int) string { return fmt.Sprintf("#%d", n) }), []string{"#1", "#2", "#3", "#4", "#5"})
	check("Map 保持类型", Map(nums, func(n int) int { return n * n }), []int{1, 4, 9, 16, 25})
	check("Filter", Filter(nums, func(n int) bool { return n%2 == 1 }), []int{1, 3, 5})
	check("Reduce 求和", Reduce(nums, 0, func(acc, n int) int { return acc + n }), 15)
	check("Reduce 不同累加器类型", Reduce(nums, "", func(acc string, n int) string { return acc + fmt.Sprint(n) }), "12345")
	check("链式组合：先过滤奇数再平方", Map(Filter(nums, func(n int) bool { return n%2 == 1 }), func(n int) int { return n * n }), []int{1, 9, 25})

	// ─────────────────────────────────────────────
	section("4. 泛型类型：Stack")
	stack := &Stack[int]{}
	stack.Push(1)
	stack.Push(2)
	stack.Push(3)
	check("栈长度", stack.Len(), 3)
	peek, _ := stack.Peek()
	check("Peek 不弹出", []int{peek, stack.Len()}, []int{3, 3})
	top, ok := stack.Pop()
	check("Pop 后进先出", []any{top, ok, stack.Len()}, []any{3, true, 2})
	v, ok := (&Stack[int]{}).Pop()
	check("空栈 Pop 返回零值与 false", []any{v, ok}, []any{0, false})

	// 泛型类型可以自动推断参数：stack2 := Stack[string]{}（推导 T=string）
	stack2 := &Stack[string]{}
	stack2.Push("go")
	stack2.Push("generics")
	vals := MapTo(stack2, strings.ToUpper)
	check("顶层泛型函数给泛型类型扩展能力", vals, []string{"GO", "GENERICS"})
	check("空栈", (&Stack[float64]{}).IsEmpty(), true)

	// ─────────────────────────────────────────────
	section("5. 泛型类型：Set")
	evens := NewSet(2, 4, 6, 8)
	primes := NewSet(2, 3, 5, 7)
	check("set 包含", []bool{evens.Contains(4), evens.Contains(5)}, []bool{true, false})
	check("set 长度", evens.Len(), 4)
	evens.Add(10)
	check("set 新增", evens.Len(), 5)
	evens.Remove(10)
	check("set 删除", evens.Contains(10), false)

	union := evens.Union(primes)
	intersect := evens.Intersect(primes)
	check("并集", slices.Sorted(maps.Keys(union)), []int{2, 3, 4, 5, 6, 7, 8})
	check("交集", slices.Sorted(maps.Keys(intersect)), []int{2})

	// 字符串 set
	tags := NewSet("go", "backend", "go")
	check("string set 去重", tags.Len(), 2)

	// ─────────────────────────────────────────────
	section("6. 泛型类型：Cache")
	cache := NewCache[string, int]()
	cache.Set("a", 1)
	got, ok := cache.Get("a")
	check("缓存命中", []any{got, ok}, []any{1, true})
	_, ok = cache.Get("missing")
	check("缓存未命中", ok, false)

	loads := 0
	loader := func(key string) int {
		loads++
		return len(key) * 100
	}
	check("GetOrLoad 第一次调用 loader", cache.GetOrLoad("hello", loader), 500)
	check("GetOrLoad 第二次命中缓存不再调用", cache.GetOrLoad("hello", loader), 500)
	check("loader 只被调用 1 次", loads, 1)
	check("之后直接 Get 也命中", func() int { v, _ := cache.Get("hello"); return v }(), 500)

	// 不同的实例化是完全不同的类型，值不能混淆
	intCache := &Cache[int, string]{data: map[int]string{}}
	intCache.Set(1, "one")
	check("不同的类型参数实例互相独立", func() string { v, _ := intCache.Get(1); return v }(), "one")
	// cache = intCache // ❌ 类型不同：*Cache[int,string] 与 *Cache[string,int]

	// ─────────────────────────────────────────────
	section("7. 二元组与标准库泛型包")
	p := Pair[string, int]{First: "age", Second: 18}
	check("二元组", fmt.Sprintf("%s=%d", p.First, p.Second), "age=18")
	// 可直接用标准库或自写 Map，slices 包本身就是泛型的
	nums2 := []int{5, 2, 8}
	slices.Sort(nums2)
	check("标准库 slices.Sort 是泛型的", nums2, []int{2, 5, 8})
	check("slices.Index 泛型版", slices.Index([]string{"a", "b", "c"}, "c"), 2)
	check("maps.Keys 泛型迭代器", slices.Sorted(maps.Keys(map[string]int{"b": 2, "a": 1})), []string{"a", "b"})

	// 小练习：通用归并、二分查找
	check("泛型二分查找", BinarySearch([]int{1, 3, 5, 7, 9}, 7), 3)
	check("泛型二分查找不存在返回 -1", BinarySearch([]int{1, 3, 5}, 4), -1)

	check("所有示例通过", true, true)
	fmt.Println("\n🎉 第 9 章配套示例全部通过")
}

// BinarySearch 要求切片已按升序排好
func BinarySearch[T cmp.Ordered](sorted []T, target T) int {
	lo, hi := 0, len(sorted)-1
	for lo <= hi {
		mid := lo + (hi-lo)/2
		switch {
		case sorted[mid] == target:
			return mid
		case sorted[mid] < target:
			lo = mid + 1
		default:
			hi = mid - 1
		}
	}
	return -1
}
