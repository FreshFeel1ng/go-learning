// 第 7 章配套代码：接口与类型系统
// 运行（在本目录）：go run .
package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"sort"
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
// 1. 接口定义与隐式实现

type Shape interface {
	Area() float64
	Perimeter() float64
}

type Circle struct{ R float64 }

func (c Circle) Area() float64      { return math.Pi * c.R * c.R }
func (c Circle) Perimeter() float64 { return 2 * math.Pi * c.R }

type Rect struct{ W, H float64 }

func (r Rect) Area() float64      { return r.W * r.H }
func (r Rect) Perimeter() float64 { return 2 * (r.W + r.H) }

// 函数只依赖接口，不关心具体类型：多态
func describeShapes(shapes ...Shape) []string {
	out := make([]string, 0, len(shapes))
	for _, s := range shapes {
		out = append(out, fmt.Sprintf("%T 面积=%.1f", s, s.Area()))
	}
	return out
}

func totalArea(shapes []Shape) float64 {
	total := 0.0
	for _, s := range shapes {
		total += s.Area()
	}
	return total
}

// ─────────────────────────────────────────────
// 2. 接口嵌入 / 组合

type Reader interface{ Read() string }
type Writer interface{ Write(s string) }
type ReadWriter interface {
	Reader
	Writer
}

type Buffer struct{ data []string }

func (b *Buffer) Read() string {
	if len(b.data) == 0 {
		return ""
	}
	return strings.Join(b.data, ",")
}
func (b *Buffer) Write(s string) { b.data = append(b.data, s) }

// ─────────────────────────────────────────────
// 3. 类型断言与 type switch

func whatAmI(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case int:
		return fmt.Sprintf("int:%d", x*2)
	case string:
		return fmt.Sprintf("string:%q(len=%d)", x, len(x))
	case []int:
		return fmt.Sprintf("[]int(len=%d)", len(x))
	case Shape:
		return fmt.Sprintf("Shape(面积=%.1f)", x.Area())
	case error:
		return "error:" + x.Error()
	case fmt.Stringer:
		return "Stringer:" + x.String()
	default:
		return fmt.Sprintf("其他类型:%T", x)
	}
}

// ─────────────────────────────────────────────
// 4. Stringer 与自定义类型

type Color int

const (
	Red Color = iota + 1
	Green
	Blue
)

func (c Color) String() string {
	switch c {
	case Red:
		return "红色"
	case Green:
		return "绿色"
	case Blue:
		return "蓝色"
	}
	return fmt.Sprintf("Color(%d)", int(c))
}

// ─────────────────────────────────────────────
// 5. error 是接口 + nil 接口陷阱

type ValidateError struct {
	Field string
	Msg   string
}

func (e *ValidateError) Error() string { return e.Field + ": " + e.Msg }

func validate(name string) error {
	if name == "" {
		// 返回一个 *ValidateError，它装了值，所以 error 接口不为 nil
		return &ValidateError{Field: "name", Msg: "不能为空"}
	}
	return nil
}

// ⚠️ 经典陷阱：函数返回类型是 error 接口，但实际返回了类型化的 nil 指针，接口值本身不是 nil
func badNil() error {
	var e *ValidateError // 类型 *ValidateError，值为 nil
	// 某种分支下认为“没有错误”直接 return e
	return e
}

func goodNil() error {
	var e *ValidateError
	if e == nil {
		return nil // 显式返回无类型 nil
	}
	return e
}

// ─────────────────────────────────────────────
// 6. 标准库接口示例：Stringer / error / io.Writer / sort.Interface

// 给 *Buffer 也实现 io.Writer 风格的 String 不重要，这里演示自定义 Sort.Interface（老的排序接口）
type byLength []string

func (s byLength) Len() int           { return len(s) }
func (s byLength) Less(i, j int) bool { return len(s[i]) < len(s[j]) }
func (s byLength) Swap(i, j int)      { s[i], s[j] = s[j], s[i] }

func main() {
	fmt.Println("=== 第 7 章：接口与类型系统 ===")

	// ─────────────────────────────────────────────
	section("1. 接口是隐式实现的契约")
	c := Circle{R: 1}
	r := Rect{W: 2, H: 3}
	// 没有 `implements` 关键字：只要方法集包含接口要求的所有方法，就自动实现
	var s Shape = c
	check("Circle 赋给 Shape 接口", fmt.Sprintf("%T", s), "main.Circle")
	s = r
	check("Rect 也实现 Shape", fmt.Sprintf("%T", s), "main.Rect")
	check("多态：同一函数处理不同具体类型", describeShapes(c, r), []string{"main.Circle 面积=3.1", "main.Rect 面积=6.0"})
	shapes := []Shape{Circle{R: 1}, Rect{W: 2, H: 3}, Circle{R: 2}}
	check("接口切片总面积的求和", math.Round(totalArea(shapes)*100)/100, math.Round((math.Pi+6+4*math.Pi)*100)/100)

	// 接口的零值是 nil，接口值 = (动态类型, 动态值)
	var nilShape Shape
	check("nil 接口不能调用方法", nilShape == nil, true)
	// nilShape.Area() // ❌ panic: runtime error: invalid memory address or nil pointer dereference

	// 接口变量内部：类型 + 值
	var anyVal any = 42
	check("接口的动态类型是 int", fmt.Sprintf("%T", anyVal), "int")
	anyVal = "hello"
	check("同一接口变量可以装不同类型", fmt.Sprintf("%T", anyVal), "string")
	anyVal = nil
	check("接口可以置 nil", anyVal == nil, true)

	// 值类型 vs 指针接收者的方法集：决定谁能实现接口
	// Circle 的 Area/Perimeter 都是值接收者 → Circle 和 *Circle 都实现 Shape
	var _ Shape = Circle{}
	var _ Shape = &Circle{}
	fmt.Println("Circle 与 *Circle 都实现 Shape（值是方法集更小，指针包含值的方法）")

	// ─────────────────────────────────────────────
	section("2. 接口嵌入与组合")
	buf := &Buffer{}
	var rw ReadWriter = buf
	rw.Write("hello")
	rw.Write("world")
	check("接口嵌入 Reader+Writer", rw.Read(), "hello,world")
	check("rw 也可以单独作为 Reader 或 Writer 传", fmt.Sprint(rw.(Reader).Read()), "hello,world")

	// 小接口原则：io.Reader / io.Writer 都是单方法接口，任何类型都能轻松实现
	var out io.Writer = &strings.Builder{}
	fmt.Fprintln(out, "任意实现 io.Writer 的类型都能给 fmt.Fprintln 写内容")
	check("io.Writer 接口可接任意实现", strings.Contains(out.(*strings.Builder).String(), "任意实现"), true)

	// ─────────────────────────────────────────────
	section("3. 类型断言：从接口里取出具体类型")
	var v any = "golang"
	str, ok := v.(string)
	check("断言成功取回具体类型", []any{str, ok}, []any{"golang", true})
	n, ok := v.(int)
	check("断言失败返回零值和 false，不 panic", []any{n, ok}, []any{0, false})

	// 不带 ok 的单值断言失败会 panic；仅当确定类型时用
	n2 := any(123).(int)
	check("单值断言（确定类型时）", n2, 123)
	safeAssert := func() (panicked bool) {
		defer func() { panicked = recover() != nil }()
		_ = any("x").(int)
		return
	}
	check("单值断言类型不符会 panic", safeAssert(), true)

	// 接口断言：取回另一个接口
	var sh Shape = Circle{R: 1}
	if ar, ok := sh.(interface{ Area() float64 }); ok {
		check("断言到接口类型", math.Round(ar.Area()*100)/100, 3.14)
	}

	// ─────────────────────────────────────────────
	section("4. type switch：按动态类型分支")
	check("nil", whatAmI(nil), "nil")
	check("int 分支", whatAmI(21), "int:42")
	check("string 分支", whatAmI("abc"), `string:"abc"(len=3)`)
	check("切片分支", whatAmI([]int{1, 2, 3}), "[]int(len=3)")
	check("满足 Shape 分支", whatAmI(Circle{R: 1}), "Shape(面积=3.1)")
	check("error 分支", whatAmI(errors.New("boom")), "error:boom")
	check("满足 Stringer 分支", whatAmI(Green), "Stringer:绿色")
	check("default 分支", whatAmI(3.14), "其他类型:float64")
	// 注意 case 顺序：类型先匹配先命中；Circle 同时满足 Shape 和 any...
	// 另外 nil 的 case 和 default 不同：nil 接口进入 case nil

	// ─────────────────────────────────────────────
	section("5. fmt.Stringer 与 error 接口")
	paint := func(label string, v any) string { return fmt.Sprintf("[%s] %v (%T)", label, v, v) }
	check("Stringer 自动调用", fmt.Sprintf("%v %d %s", Green, Green, Blue), "绿色 2 蓝色")
	check("自定义颜色直接打印", fmt.Sprint(Red), "红色")
	// %d 打印的是底层整数，不走 String
	_ = paint

	var err error = &ValidateError{Field: "age", Msg: "必须为正"}
	check("error 也是接口，可以取回具体错误类型", func() bool {
		ve, ok := err.(*ValidateError)
		return ok && ve.Field == "age"
	}(), true)
	check("错误信息", err.Error(), "age: 必须为正")

	// ─────────────────────────────────────────────
	section("6. nil 接口陷阱")
	check("validate 正常返回 nil error", validate("小明") == nil, true)
	check("validate 失败返回非 nil error", validate("") != nil, true)
	// 关键：badNil() 返回的 error 接口里装的是 (*ValidateError, nil)，接口本身不为 nil！
	check("badNil() != nil（接口陷阱）", badNil() != nil, true)
	check("goodNil() == nil", goodNil() == nil, true)
	// 原因：接口值由（类型，值）两部分组成，只要类型部分不为 nil，接口就不等于 nil
	check("badNil 仍可当作 error 调用；这里类型断言成功但取到的指针是 nil", func() bool {
		ve, ok := badNil().(*ValidateError)
		return ok && ve == nil
	}(), true)
	// 结论：声明 error 变量时用 var err error（接口类型）而不是 var err *MyErr；返回时直接 return nil

	// ─────────────────────────────────────────────
	section("7. 接口比较规则")
	var i1 any = 42
	var i2 any = 42
	var i3 any = "42"
	check("同类型同值的接口相等", i1 == i2, true)
	check("不同类型不相等", i1 == i3, false)
	// 如果接口里的动态类型不可比较（slice/map），== 会运行期 panic
	panics := func() (p bool) {
		defer func() { p = recover() != nil }()
		var x any = []int{1}
		var y any = []int{1}
		return x == y
	}
	check("比较装着不可比较类型的接口会 panic", panics(), true)

	// ─────────────────────────────────────────────
	section("8. sort.Interface（老接口风格）与新 slices.SortFunc")
	words := byLength{"golang", "go", "js", "typescript"}
	sort.Sort(words) // 满足 Len/Less/Swap 三个方法即可被 sort.Sort 使用
	check("实现 sort.Interface 排序", []string(words), []string{"go", "js", "golang", "typescript"})

	// ─────────────────────────────────────────────
	section("9. 空接口 any 与泛型预告")
	// any 是 interface{} 的别名（Go 1.18+）：任何类型都满足它
	print := func(items ...any) string {
		parts := make([]string, len(items))
		for i, it := range items {
			parts[i] = fmt.Sprintf("%v", it)
		}
		return strings.Join(parts, " | ")
	}
	check("any 可接收任意值", print(1, "a", true, []int{2, 3}), "1 | a | true | [2 3]")
	fmt.Println("any 丢失了类型信息，取回来要断言；想要类型安全又通用用泛型（第 9 章）")

	check("所有示例通过", true, true)

	// 额外：errors.As 的用法第 8 章详解，这里预告自定义错误类型断言
	fmt.Printf("提示：errors.As(err, &target) 可以完成接口到 *ValidateError 的匹配\n")

	// 引用 reflect 只是为展示可检查接口底层类型（实际业务很少用反射）
	check("reflect.TypeOf 与 %T 一致", reflect.TypeOf(c).String(), "main.Circle")

	fmt.Println("\n🎉 第 7 章配套示例全部通过")
}
