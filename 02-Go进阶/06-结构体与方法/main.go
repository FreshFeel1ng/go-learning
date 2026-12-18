// 第 6 章配套代码：结构体与方法
// 运行（在本目录）：go run .
package main

import (
	"encoding/json"
	"fmt"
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

// ─────────────────────────────────────────────
// 1. 结构体定义与字面量

type Point struct {
	X, Y int
}

type User struct {
	Name string
	Age  int
	Tags []string // 切片字段默认 nil
}

// 结构体字段首字母大写才能被其他包访问/被 json 包访问。
type Config struct {
	Host string         `json:"host"`
	Port int            `json:"port"`
	Note string         `json:"note,omitempty"`
	Skip string         `json:"-"`
	A    []int          `json:"a"`
	B    map[string]int // 无 tag：字段名 B 原样作为 JSON 键
}

// ─────────────────────────────────────────────
// 2. 方法：值接收者 vs 指针接收者

type Counter struct {
	n int
}

// 值接收者：拿到 Counter 的副本，修改副本不影响原变量
func (c Counter) ValueInc() int {
	c.n++
	return c.n
}

// 指针接收者：拿到地址，可以修改原变量
func (c *Counter) PtrInc() int {
	c.n++
	return c.n
}

func (c Counter) Get() int { return c.n }

// 指针接收者也可以被值类型变量调用（编译器自动取址 &c）
// 值类型变量调用指针方法要求变量可寻址；字面量/函数返回值不能直接调用指针方法。
func newCounter() Counter { return Counter{} }

// 链式调用：返回 *Counter
type Builder struct {
	parts []string
}

func NewBuilder() *Builder { return &Builder{} }
func (b *Builder) Add(s string) *Builder {
	b.parts = append(b.parts, s)
	return b
}
func (b *Builder) String() string { return strings.Join(b.parts, " ") }

// 实现 fmt.Stringer 接口：fmt.Println 会自动调用 String() string
type Color int

const (
	Red Color = iota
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
	default:
		return "未知颜色"
	}
}

// ─────────────────────────────────────────────
// 3. 嵌入（embedding）：Go 的组合式“继承”

type Base struct {
	ID   int
	Name string
}

func (b Base) Describe() string { return fmt.Sprintf("Base[%d](%s)", b.ID, b.Name) }

type Animal struct {
	Name string
}

func (a Animal) Speak() string { return a.Name + ": 我是一个动物" }

type Dog struct {
	Animal // 匿名嵌入：字段名默认是类型名 Animal
	Breed  string
}

// 重写方法：Dog 自己定义 Speak，会遮蔽提升来的 Animal.Speak
func (d Dog) Speak() string { return d.Name + "（" + d.Breed + "）: 汪汪" }

// 访问被遮蔽的字段/方法：d.Animal.Speak()

// 多层嵌入
type Person struct {
	Base // 嵌入 Base：Person 可以直接访问 ID、Name、Describe()
	Age  int
}

// 同名字段遮蔽演示
type A struct{ Name string }
type B struct{ Name string }
type AB struct {
	A
	B
}

func main() {
	fmt.Println("=== 第 6 章：结构体与方法 ===")

	// ─────────────────────────────────────────────
	section("1. 结构体的创建与零值")
	var p1 Point             // 零值：所有字段都是零值
	p2 := Point{1, 2}        // 按字段顺序（不推荐，字段改了容易错位）
	p3 := Point{X: 3, Y: 4}  // 指定字段名（推荐）
	p4 := &Point{X: 5, Y: 6} // 取地址得到 *Point
	fmt.Printf("p3 = %v, p4 = %+v, p1 = %v, p4.X = %d\n", p3, *p4, p1, p4.X)
	check("零值结构体", p1, Point{0, 0})
	check("位置字面量", p2, Point{1, 2})
	check("健值字面量", p3, Point{X: 3, Y: 4})
	check("指针字面量访问字段可省略 * 和解引用", p4.X, 5)

	var u User
	check("结构体零值字段", []any{u.Name == "", u.Age == 0, u.Tags == nil}, []any{true, true, true})

	// 初始化函数（构造函数）：Go 没有构造函数语法，用 NewXxx 约定
	newUser := func(name string, age int) User { return User{Name: name, Age: age} }
	check("构造函数 NewXxx 约定", newUser("小明", 18), User{Name: "小明", Age: 18})

	// 匿名结构体
	event := struct {
		Type   string
		Detail string
	}{Type: "login", Detail: "ok"}
	check("匿名结构体", event.Type, "login")

	// 结构体是值类型：赋值会拷贝全部字段
	u1 := newUser("A", 1)
	u2 := u1
	u2.Name = "B"
	check("结构体赋值是拷贝", []string{u1.Name, u2.Name}, []string{"A", "B"})

	// ⚠️ 浅拷贝陷阱：切片/map/指针字段共享底层数据
	origin := User{Name: "X", Tags: []string{"go"}}
	shallow := origin
	shallow.Tags[0] = "changed"
	check("浅拷贝共享切片底层数组", origin.Tags[0], "changed")

	// 结构体可比较（当所有字段都可比较时）；含 slice/map/func 的结构体不可比较
	check("结构体可比较", p3 == Point{X: 3, Y: 4}, true)
	// origin == shallow // ❌ User 含 []string，不可比较

	// ─────────────────────────────────────────────
	section("2. 方法与接收者")
	c := Counter{n: 0}
	check("值接收者拿到副本：原先不变", []int{c.ValueInc(), c.n}, []int{1, 0})
	check("指针接收者真正修改", []int{c.PtrInc(), c.n}, []int{1, 1})

	// 值变量调用指针方法：编译器自动 &c
	c.PtrInc()
	check("自动取址", c.Get(), 2)

	// 指针变量调用值方法：编译器自动解引用 *p
	pc := &Counter{n: 10}
	check("自动解引用调用值方法", pc.Get(), 10)
	pc.ValueInc() // 等价于 (*pc).ValueInc()，修改的是副本
	check("指针调用值方法不改原值", pc.n, 10)

	// 指向结构体的字段可以取址，但没有取地址的临时值/返回值不能调用指针方法
	// newCounter().PtrInc()          // ❌ cannot call pointer method on newCounter()
	// Point{1,2}.PtrInc() 类同

	// 链式调用
	b := NewBuilder().Add("Go").Add("is").Add("fun")
	check("链式调用 Builder", b.String(), "Go is fun")

	// String() 方法实现 fmt.Stringer，打印自动使用
	check("Stringer 自动用于 fmt.Println", fmt.Sprint(Green), "绿色")
	check("Stringer 用于 %v 和 %s", fmt.Sprintf("%v %s", Blue, Red), "蓝色 红色")

	// ─────────────────────────────────────────────
	section("3. 嵌套、匿名嵌入、方法提升与遮蔽")
	d := Dog{Animal: Animal{Name: "旺财"}, Breed: "金毛"}
	check("提升字段可直访", d.Name, "旺财")
	check("Dog 自己的 Speak 遮蔽提升来的", d.Speak(), "旺财（金毛）: 汪汪")
	check("通过嵌入类型名调用被遮蔽的方法", d.Animal.Speak(), "旺财: 我是一个动物")

	var dog Animal = d.Animal
	_ = dog

	// Person 嵌入 Base：获得 ID/Name/Describe
	person := Person{Base: Base{ID: 7, Name: "小明"}, Age: 20}
	check("嵌入后直接访问字段", []any{person.ID, person.Name}, []any{7, "小明"})
	check("嵌入后直接调用方法", person.Describe(), "Base[7](小明)")

	// 外层可添加同名字段/方法覆盖
	// person.Name = "小红" 直接改外层（其实 Name 提升自 Base，可读写）

	// 多嵌入存在同名字段冲突：必须显式指明 d.A.Name / d.B.Name
	ab := AB{A: A{Name: "a"}, B: B{Name: "b"}}
	check("多嵌入冲突需指明", []string{ab.A.Name, ab.B.Name}, []string{"a", "b"})
	// _ = ab.Name // ❌ ambiguous selector ab.Name

	// 结构体嵌套普通字段（非匿名）与嵌入的区别：匿名嵌入才提升字段/方法
	type Outer struct{ Base }        // 匿名：提升
	type Outer2 struct{ Inner Base } // 普通字段：需 Outer2.Inner.ID
	o := Outer{Base: Base{ID: 1}}
	check("匿名嵌入提升字段", o.ID, 1)
	_ = Outer2{}

	// ─────────────────────────────────────────────
	section("4. struct tag 与 JSON（第 15 章详讲）")
	cfg := Config{Host: "localhost", Port: 8080, Skip: "secret", A: []int{1, 2}, B: map[string]int{"x": 1}}
	raw, err := json.Marshal(cfg)
	if err != nil {
		panic(err)
	}
	check("json 序列化使用 tag，omitempty 省略零值，- 跳过字段", string(raw), "{\"host\":\"localhost\",\"port\":8080,\"a\":[1,2],\"B\":{\"x\":1}}")

	var decoded Config
	if err := json.Unmarshal([]byte(`{"host":"example.com","port":443,"note":"hi"}`), &decoded); err != nil {
		panic(err)
	}
	check("json 反序列化回结构体", []any{decoded.Host, decoded.Port, decoded.Note, decoded.Skip}, []any{"example.com", 443, "hi", ""})
	check("tag 写在反引号字符串里，可由 reflect 读取", reflect.TypeOf(cfg).Field(0).Tag.Get("json"), "host")

	// ─────────────────────────────────────────────
	section("5. 值接收者还是指针接收者？")
	// 指针接收者：方法需要修改接收者；结构体较大（避免拷贝）；保持一致性（有一个指针方法就全部用指针）
	// 值接收者：不需要修改；小型不可变值（time.Time、Point、Color 等）；天然并发安全（副本）
	// 规则：同一类型的方法集最好统一风格；实现了接口的值类型 vs 指针类型有区别（见第 7 章）。
	var c1 Counter
	var c2 *Counter = &Counter{}
	check("方法集区别：先记住结论，第 7 章用接口验证", []any{c1.Get(), c2.Get()}, []any{0, 0})

	// nil 指针接收者：方法可以安全处理 c == nil
	type Node struct {
		Val  int
		Next *Node
	}
	var head *Node
	length := func(n *Node) (count int) {
		for ; n != nil; n = n.Next {
			count++
		}
		return
	}
	check("nil 指针作为接收者/参数可安全判断", length(head), 0)

	// 结构体包含不可拷贝字段时，值接收者会触发 vet copylocks（第 12 章的 sync.Mutex），必须用指针接收者。

	fmt.Println("\n🎉 第 6 章配套示例全部通过")
}
