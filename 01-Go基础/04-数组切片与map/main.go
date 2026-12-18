// 第 4 章配套代码：数组、切片与 map
// 运行（在本目录）：go run .
package main

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"sort"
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

// 修改切片的元素会通过底层数组影响调用方（因为切片头里的数组指针是拷贝的，但指向同一块数组）
func doubleAll(nums []int) {
	for i := range nums {
		nums[i] *= 2
	}
}

// 修改数组形参不会影响调用方（数组是值类型，整个拷贝）
func doubleArr(arr [3]int) {
	for i := range arr {
		arr[i] *= 2
	}
}

// 在函数里 append 一个元素：如果容量还够，可能修改原数组；不够则会分配新数组
// 更重要的陷阱：append 后返回的新切片必须由调用方接收（长度变了）
func appendOne(nums []int) []int {
	return append(nums, 999)
}

func main() {
	fmt.Println("=== 第 4 章：数组、切片与 map ===")

	// ─────────────────────────────────────────────
	section("1. 数组：值类型，长度是类型的一部分")
	var a1 [3]int           // 零值数组 [0 0 0]
	a2 := [3]int{1, 2, 3}   // 显式长度
	a3 := [...]int{1, 2, 3} // 长度由元素个数推断，仍是 [3]int
	check("零值数组", a1, [3]int{0, 0, 0})
	check("数组字面量", a2, [3]int{1, 2, 3})
	check("[...] 推断长度且类型相同", fmt.Sprintf("%T %T", a2, a3), "[3]int [3]int")
	check("数组长度 len 是固定值", len(a2), 3)

	// 数组是值类型：赋值拷贝整个数组
	copied := a2
	copied[0] = 100
	check("修改副本不影响原数组", []int{a2[0], copied[0]}, []int{1, 100})

	// 传给函数也是拷贝
	doubleArr(a2)
	check("函数内修改数组形参不影响实参", a2, [3]int{1, 2, 3})

	// 长度不同的数组是不同类型，不可互相赋值
	// var b [4]int = a2  // ❌ cannot use a2 (variable of type [3]int) as [4]int value
	check("相同类型和元素的数组可以直接比较", a2 == a3, true)

	// ─────────────────────────────────────────────
	section("2. 切片：引用底层数组的“窗口”")
	// 切片的三要素：指针（指向底层数组某处）、长度 len、容量 cap
	s := []int{1, 2, 3, 4, 5}
	check("切片字面量", s, []int{1, 2, 3, 4, 5})
	check("len 与 cap", []int{len(s), cap(s)}, []int{5, 5})

	// make：类型、长度、可选容量
	m1 := make([]string, 3) // len=3 cap=3，内容是零值 ""
	m2 := make([]int, 2, 8) // len=2 cap=8
	check("make 指定长度得到零值", m1, []string{"", "", ""})
	check("make 的长度与容量", []int{len(m2), cap(m2)}, []int{2, 8})

	// 切片的切分：s[low:high] 左闭右开，low 省略为 0，high 省略为 len
	check("切片 s[1:4] 不含下标 4", s[1:4], []int{2, 3, 4})
	check("省略左端 s[:2]", s[:2], []int{1, 2})
	check("省略右端 s[3:]", s[3:], []int{4, 5})
	check("完整复制 s[:] 与原切片共享底层数组", s[:], []int{1, 2, 3, 4, 5})

	// 切片是“视图”：修改子切片会修改原切片
	sub := s[1:3]
	sub[0] = 20
	check("子切片修改原切片", s, []int{1, 20, 3, 4, 5})
	s[1] = 2 // 改回来

	// nil slice vs 空切片
	var nilSlice []int
	emptySlice := []int{}
	check("nil 切片长度 0、容量 0、等于 nil", []any{len(nilSlice), cap(nilSlice), nilSlice == nil}, []any{0, 0, true})
	check("空切片不等于 nil", []any{len(emptySlice), emptySlice == nil}, []any{0, false})
	check("nil 切片也能直接 append", append(nilSlice, 1), []int{1})
	check("range nil 切片安全（不循环）", func() int {
		n := 0
		for range nilSlice {
			n++
		}
		return n
	}(), 0)
	fmt.Println("⚠️ JSON 序列化：nil 切片 → null，空切片 → []（第 15 章）")

	// ─────────────────────────────────────────────
	section("3. append、扩容与共享底层数组陷阱")
	base := make([]int, 2, 4) // len=2 cap=4，底层数组 [0,0,0,0]
	base[0], base[1] = 1, 2
	shared := append(base, 3) // 容量够用，直接在原底层数组写入 3
	check("append 后新切片长度", shared, []int{1, 2, 3})
	check("原切片长度不变（切片头是拷贝）", base, []int{1, 2})

	// base 再 append 一个值，会写到之前 3 的位置，从而“影响” shared
	overwritten := append(base, 99)
	check("共享底层数组：后写的 99 覆盖了 shared[2]", []int{overwritten[2], shared[2]}, []int{99, 99})
	shared[2] = 3 // 恢复现场

	// 超过容量后 append 会分配新数组，不再共享
	grown := append(shared, 4, 5, 6, 7)
	grown[0] = 888
	check("扩容后脱离共享：修改 grown 不影响 base", []int{base[0], grown[0], shared[0]}, []int{1, 888, 1})

	// 函数接收切片并修改元素，会影响调用方
	orig := []int{1, 2, 3}
	doubleAll(orig)
	check("函数内修改切片元素会影响调用方", orig, []int{2, 4, 6})

	// 但函数内 append 若扩容了，调用方看不到新元素
	small := make([]int, 2, 2) // len=cap=2
	res := appendOne(small)
	check("appendOne 返回值有 3 个元素", len(res), 3)
	check("调用方原切片长度仍为 2", len(small), 2)
	check("原切片缺少新增元素", small, []int{0, 0})
	// ✅ 结论：需要 append 的函数把结果返回，由调用方接收；想共享修改就传指针 *[]T 或直接修改下标。

	// append 也可以一次追加多个或追加另一个切片（后者要加 ...）
	p := []int{1}
	p = append(p, 2, 3)
	p = append(p, []int{4, 5}...)
	check("append 多个元素和展开切片", p, []int{1, 2, 3, 4, 5})

	// 三索引切片 s[low:high:max]：强制限制新切片的容量，防止 append 污染原数组
	full := []int{1, 2, 3, 4, 5}
	capLimited := full[1:3:3] // len=2, cap=3-1=2
	check("三索引切片限制容量", []int{len(capLimited), cap(capLimited)}, []int{2, 2})
	capLimited[0] = 20
	check("三索引切片仍与原切片共享前两个元素", full[1], 20)
	capLimited = append(capLimited, 100) // cap 已满，必扩容，不再影响 full
	check("三索引切片 append 后不再污染原数组", []int{capLimited[2], full[3]}, []int{100, 4})

	// ─────────────────────────────────────────────
	section("4. copy 与删除/插入")
	src := []int{1, 2, 3, 4, 5}
	dst := make([]int, 3)
	n := copy(dst, src) // 拷贝 min(len(dst), len(src)) 个元素，返回实际拷贝个数
	check("copy 返回拷贝个数", n, 3)
	check("copy 截断到目标长度", dst, []int{1, 2, 3})
	dst2 := make([]int, len(src))
	copy(dst2, src)
	dst2[0] = 99
	check("copy 后两个切片独立", []int{src[0], dst2[0]}, []int{1, 99})
	check("copy 到自身重叠区间也安全", func() []int { x := []int{1, 2, 3, 4, 5}; copy(x[1:], x[:4]); return x }(), []int{1, 1, 2, 3, 4})

	// 删除下标 i（保持顺序）：append(s[:i], s[i+1:]...)
	del := []int{10, 20, 30, 40}
	del = append(del[:1], del[2:]...)
	check("删除下标 1 并保持顺序", del, []int{10, 30, 40})

	// 删除下标 i（不保持顺序，O(1) 把末尾元素挪过来）
	fast := []int{10, 20, 30, 40}
	fast[1] = fast[len(fast)-1]
	fast = fast[:len(fast)-1]
	check("删除下标 1（打乱顺序）", fast, []int{10, 40, 30})
	// ⚠️ 删除后原切片尾部仍持有对被删元素的引用，若元素是大对象/指针，应把尾部置零防内存泄漏。
	del2 := []int{10, 20, 30}
	copy(del2[1:], del2[2:])  // 后面的元素前移：[10 30 30]
	del2[len(del2)-1] = 0     // 清理尾部旧值，防止持有已删除元素
	del2 = del2[:len(del2)-1] // 截短长度：[10 30]
	check("经典删除写法（清理尾部后截短）", del2, []int{10, 30})

	// 插入元素
	insert := []int{1, 2, 4}
	insert = append(insert, 0)   // 先扩容一格
	copy(insert[3:], insert[2:]) // 把位置腾出来
	insert[2] = 3                // 放入新元素
	check("在下标 2 插入 3", insert, []int{1, 2, 3, 4})

	// ─────────────────────────────────────────────
	section("5. slices 包（Go 1.21+，泛型，推荐优先使用）")
	nums := []int{3, 1, 4, 1, 5, 9, 2, 6}
	slices.Sort(nums) // 升序原地排序
	check("slices.Sort 升序", nums, []int{1, 1, 2, 3, 4, 5, 6, 9})
	check("slices.IsSorted", slices.IsSorted(nums), true)
	check("slices.Contains", []bool{slices.Contains(nums, 5), slices.Contains(nums, 7)}, []bool{true, false})
	check("slices.Index", slices.Index(nums, 4), 4)
	check("slices.Index 找不到返回 -1", slices.Index(nums, 7), -1)
	check("slices.Max/Min", []int{slices.Max(nums), slices.Min(nums)}, []int{9, 1})

	clone := slices.Clone(nums)
	clone[0] = 100
	check("slices.Clone 是独立副本", []int{nums[0], clone[0]}, []int{1, 100})
	check("slices.Equal 逐元素比较", slices.Equal([]int{1, 2}, []int{1, 2}), true)

	// 按自定义规则排序：SortFunc
	type Person struct {
		Name string
		Age  int
	}
	people := []Person{{"张三", 30}, {"李四", 25}, {"王五", 30}, {"赵六", 18}}
	slices.SortFunc(people, func(a, b Person) int {
		if a.Age != b.Age {
			return a.Age - b.Age // 年龄升序
		}
		return strings.Compare(a.Name, b.Name) // 年龄相同按姓名
	})
	check("SortFunc 多关键字排序", people[0], Person{"赵六", 18})
	check("SortFunc 同年龄按姓名", people[2], Person{"张三", 30})

	reversed := slices.Clone(nums)
	slices.Reverse(reversed)
	check("slices.Reverse 反转", reversed, []int{9, 6, 5, 4, 3, 2, 1, 1})

	delSlice := slices.Delete([]int{1, 2, 3, 4}, 1, 3)
	check("slices.Delete 删除区间 [1,3)", delSlice, []int{1, 4})
	check("slices.Compact 去相邻重复", slices.Compact([]int{1, 1, 2, 2, 2, 3, 1}), []int{1, 2, 3, 1})

	// 字符串排序常用：slices.Sort([]string{...})

	// 老代码里的 sort 包（sort.Ints/sort.Slice）仍广泛存在，认识即可
	old := []int{5, 2, 8}
	sort.Ints(old)
	check("sort.Ints 老写法", old, []int{2, 5, 8})

	// ─────────────────────────────────────────────
	section("6. map：键值映射")
	scores := map[string]int{ // 字面量
		"数学": 95,
		"语文": 88,
	}
	scores["英语"] = 76
	check("map 取值", scores["数学"], 95)
	check("取不存在的键得到零值", scores["物理"], 0)

	// comma-ok 判断键是否存在（零值和“不存在”不同）
	v, ok := scores["物理"]
	check("不存在的键 comma-ok", []any{v, ok}, []any{0, false})
	v, ok = scores["英语"]
	check("存在的键 comma-ok", []any{v, ok}, []any{76, true})
	check("len 返回键值对个数", len(scores), 3)

	delete(scores, "语文")
	check("delete 删除键", len(scores), 2)
	delete(scores, "不存在") // 删除不存在的键是安全的空操作

	// map 是引用类型：赋值给另一个变量指向同一个 map，修改互相可见
	alias := scores
	alias["数学"] = 100
	check("map 是引用语义：互相同步", scores["数学"], 100)
	scores["数学"] = 95

	// nil map：可以读、len、range、delete，但不能写入
	var nilMap map[string]int
	check("nil map 读取安全", nilMap["x"], 0)
	check("nil map 长度 0", len(nilMap), 0)
	check("nil map 可以 range", func() int {
		n := 0
		for range nilMap {
			n++
		}
		return n
	}(), 0)
	// nilMap["x"] = 1 // ❌ panic: assignment to entry in nil map
	made := make(map[string]int, 10) // 预设容量（只是性能提示）
	made["a"] = 1
	check("make 创建可写 map", made["a"], 1)

	// map 不能对元素取地址/直接增减字段
	// p := &scores["数学"]      // ❌ cannot take address of scores["数学"]
	// scores["数学"]++          // ✅ 自增合法（对整数 map 元素）
	scores["数学"]++
	check("整数 map 元素可以自增", scores["数学"], 96)
	scores["数学"]-- // 恢复

	// 修改 map 中结构体类型元素：必须整体取出、改副本、再放回
	type User struct {
		Name string
		Age  int
	}
	users := map[string]User{"a": {"小明", 18}}
	u := users["a"]
	u.Age++
	users["a"] = u
	check("修改 map 中 struct 值需整体赋回", users["a"].Age, 19)

	// 遍历顺序是随机的
	dishes := map[string]int{"苹果": 1, "香蕉": 2, "橙子": 3}
	seen := map[string]bool{}
	for k, val := range dishes {
		seen[k] = val > 0
	}
	check("range map 可以遍历所有键值对", len(seen), 3)

	// 稳定顺序：取出键、排序、按序取
	ordered := make([]string, 0, len(dishes))
	for k := range dishes {
		ordered = append(ordered, k)
	}
	slices.Sort(ordered)
	gotOrder := []string{}
	utfOrder := []string{}
	for _, k := range ordered {
		gotOrder = append(gotOrder, k)
		_ = dishes[k]
	}
	_ = utfOrder
	check("排序后的键顺序稳定", gotOrder, []string{"橙子", "苹果", "香蕉"}) // 按 UTF-8 字节序

	// Go 1.23+：maps.Keys / maps.Values 返回迭代器，配 slices.Sorted 一行排序
	check("slices.Sorted(maps.Keys(m)) 得到有序键", slices.Sorted(maps.Keys(dishes)), []string{"橙子", "苹果", "香蕉"})
	check("maps.Values 收集后排序", slices.Sorted(maps.Values(dishes)), []int{1, 2, 3})

	// maps 包其他常用函数
	check("maps.Equal 比较两个 map", maps.Equal(map[string]int{"a": 1}, map[string]int{"a": 1}), true)
	copiedMap := maps.Clone(dishes)
	copiedMap["苹果"] = 99
	check("maps.Clone 独立副本", []int{dishes["苹果"], copiedMap["苹果"]}, []int{1, 99})
	check("maps.Copy 合并", func() map[string]int { m := map[string]int{"x": 1}; maps.Copy(m, map[string]int{"y": 2}); return m }(), map[string]int{"x": 1, "y": 2})
	clean := maps.Clone(dishes)
	maps.DeleteFunc(clean, func(k string, v int) bool { return v == 2 })
	check("maps.DeleteFunc 删除符合条件的项", maps.Equal(clean, map[string]int{"苹果": 1, "橙子": 3}), true)

	// ─────────────────────────────────────────────
	section("7. 用 map 做集合（set）与计数")
	// set：map[T]struct{}，struct{} 不占内存
	set := map[string]struct{}{}
	for _, word := range []string{"go", "js", "go", "py", "js"} {
		set[word] = struct{}{}
	}
	_, exists := set["go"]
	check("set 去重", []any{len(set), exists}, []any{3, true})

	// 计数：map[T]int
	counts := map[rune]int{}
	for _, r := range "hello 世界" {
		counts[r]++
	}
	check("统计字符出现次数", []int{counts['l'], counts['世'], counts['x']}, []int{2, 1, 0})

	// 按出现次数降序排列的经典写法
	words := []string{"b", "a", "b", "c", "a", "b"}
	freq := map[string]int{}
	for _, w := range words {
		freq[w]++
	}
	keys := slices.Collect(maps.Keys(freq))
	slices.SortFunc(keys, func(a, b string) int {
		if freq[a] != freq[b] {
			return freq[b] - freq[a] // 次数多的在前
		}
		return strings.Compare(a, b)
	})
	check("按词频降序再按字典序", keys, []string{"b", "a", "c"})

	// ─────────────────────────────────────────────
	section("8. 二维切片与矩阵")
	matrix := make([][]int, 3)
	for i := range matrix {
		matrix[i] = make([]int, 4)
		for j := range matrix[i] {
			matrix[i][j] = i*4 + j
		}
	}
	check("3x4 矩阵", matrix[2][3], 11)
	sum := func(xs []int) int {
		total := 0
		for _, x := range xs {
			total += x
		}
		return total
	}
	check("矩阵行和", []int{sum(matrix[0]), sum(matrix[1]), sum(matrix[2])}, []int{6, 22, 38})
	// ⚠️ 不要 make([][]int, 3) 后直接 matrix[0][0] = 1，内层切片还没有分配。

	// 切片排序：按字符串长度排序
	lens := []string{"golang", "go", "javascript", "c"}
	slices.SortFunc(lens, func(a, b string) int { return len(a) - len(b) })
	check("按长度排序", lens, []string{"c", "go", "golang", "javascript"})

	// ─────────────────────────────────────────────
	section("9. 字符串 ↔ 字节/字符切片")
	str := "Go语言"
	bs := []byte(str)
	rs := []rune(str)
	check("[]byte 长度是字节数", len(bs), 8)
	check("[]rune 长度是字符数", len(rs), 4)
	check("[]rune 转回字符串", string(rs), "Go语言")
	check("[]byte 转回字符串", string(bs), "Go语言")
	// 修改字节切片再转回：只动了副本，原字符串不变
	bs[0] = 'g'
	check("字符串不可变，改动的是转换后的副本", []string{str, string(bs)}, []string{"Go语言", "go语言"})
	check("反转 []rune 实现字符串反转", func(s string) string { r := []rune(s); slices.Reverse(r); return string(r) }("Go语言"), "言语oG")

	// 内置的 strings/strconv 只是预告，第 14 章展开
	check("strings.Split 预告", strings.Split("a,b,c", ","), []string{"a", "b", "c"})

	// strconv 与数字切片拼装小例子
	numsText := make([]string, 0, 5)
	for i := 1; i <= 5; i++ {
		numsText = append(numsText, strconv.Itoa(i*i))
	}
	check("预分配 cap 再 append", []any{strings.Join(numsText, ","), cap(numsText)}, []any{"1,4,9,16,25", 5})

	fmt.Println("\n🎉 第 4 章配套示例全部通过")
}
