# 第 5 章　函数、闭包与 defer

> 配套代码：[`main.go`](main.go)
> 运行（在本目录）：`go run .`
> 运行（在项目根目录）：`go run ./01-Go基础/05-函数闭包与defer`

---

## 5.1 函数声明

```go
func add(a int, b int) int { return a + b }
func add2(a, b int) int { return a + b } // 相邻同类型参数可以合并写类型

// 多返回值
func divmod(a, b int) (int, int) { return a / b, a % b }

// 命名返回值：相当于在函数体开头声明了两个变量 q、r（零值 int）
func divmod2(a, b int) (q, r int) {
    q = a / b
    r = a % b
    return // 裸 return
}
```

### Go 函数的特点

- **没有默认参数**、**没有函数重载**、**没有关键字参数**、**没有可选参数**。变体用可变参数、选项函数模式（functional options，第 17 章）、或不同函数名表达。
- 函数可以返回多个值（`result, err` 是 Go 最经典的组合）。
- 函数是值：可以赋给变量、当参数传、当返回值。
- 函数不能比较（只能和 `nil` 比），不能重载。
- 不支持尾调用优化，深递归会栈增长（Go 栈是动态的，但递归太深仍可能内存耗尽）。

### 命名返回值的注意点

- 命名返回值经常用于“defer 里修改返回值”或“在 defer 里记录错误”。
- 函数很长时命名返回值会降低可读性（调用者可能误解 `return` 省略了哪些值），短函数和需要 defer 修改时再用。
- `return x, y` 显式返回会先把 `x, y` 赋给命名返回值，再执行 defer。

---

## 5.2 可变参数

最后一个参数类型写成 `...T`：

```go
func sum(nums ...int) int { ... }
sum()             // nums 是 nil 切片
sum(1, 2, 3)      // nums 是 []int{1, 2, 3}
s := []int{4, 5}
sum(s...)         // 传切片必须展开，否则类型不匹配
```

可变参数在函数内部就是一个 `[]T` 切片。常见于 `fmt.Println(a ...any)`、`append`、`log.Printf`、`slices.Concat`。

⚠️ 把外层切片直接 `append(s, other...)` 不会共享 other（它是函数调用不是语法）；但 `sum(s...)` 传进去的 `nums` 与 `s` 共享底层数组，函数内修改 `nums[0]` 会影响 `s`。

---

## 5.3 函数类型与高阶函数

```go
type BinaryOp func(int, int) int

func apply(a, b int, op BinaryOp) int { return op(a, b) }

mul := func(a, b int) int { return a * b } // 匿名函数赋给变量
apply(3, 4, mul)        // 12
apply(3, 4, func(a, b int) int { return a - b }) // 直接传匿名函数：7
```

函数类型的零值是 `nil`，调用 nil 函数值会 panic。判断函数是否已设置用 `if fn != nil`。

### 与 JS/Python 的 map/filter/reduce 对比

Go 没有内置的切片 map/filter；可以自己写泛型函数（第 9 章）：

```go
func Map[T, U any](s []T, f func(T) U) []U {
    out := make([]U, 0, len(s))
    for _, v := range s { out = append(out, f(v)) }
    return out
}
```

但在 Go 里直接写 `for` 循环往往更直白，且零额外闭包开销。高阶函数在 Go 里最常见的地方是：**排序比较函数、回调（如 HTTP handler）、中间件、选项函数、并发的任务函数**。

---

## 5.4 闭包

**闭包 = 函数 + 它引用的外部变量**。内部函数捕获的外部局部变量会“逃逸”到堆上，生命周期延长到闭包不再被引用为止。

```go
func newCounter(start int) func() int {
    count := start
    return func() int {
        count++
        return count
    }
}

c := newCounter(0)
c() // 1
c() // 2

c2 := newCounter(100) // 独立的 count 变量
c2() // 101
```

**每次调用外层函数都会创建新的变量和新的闭包**，不同闭包实例互不影响；同一个闭包多次调用共享捕获的变量。

### 闭包的典型用途

1. **状态封装**：计数器、累加器、余额账户——Go 没有 class 私有字段的轻量替代。
2. **回调与配置**：`slices.SortFunc`、`http.HandleFunc`、`defer` 中的清理逻辑。
3. **延迟/惰性计算**、**函数装饰器（middleware）**。
4. **goroutine 的任务函数**（第 11 章）。

### 循环中的闭包：Go 1.22 的变化

```go
var funcs []func() int
for i := 0; i < 3; i++ {
    funcs = append(funcs, func() int { return i })
}
```

- **Go 1.22+（本教程）**：每轮迭代的 `i` 是新变量，闭包分别捕获 0、1、2，输出 `0 1 2`。
- Go 1.21 及以前：整个循环共享同一个 `i`，循环结束时 `i==3`，三个闭包都返回 3。当时的标准修复是循环体内 `i := i`。

`go.mod` 里的 `go 1.25.0` 决定了编译器对循环变量的处理语义；维护老项目时注意此差异。`for ... range` 同样在 1.22 改为每轮新变量。

想在任何版本显式捕获“当轮快照”，就在循环体里 `v := i` 再让闭包用 `v`。

---

## 5.5 defer：延迟执行

`defer f(x)` 会把调用 `f(x)` 推迟到**当前函数返回之前**（包括正常 return 和 panic 时栈展开）。多个 defer 按后进先出（LIFO）顺序执行。

```go
func readFile() {
    f, err := os.Open("a.txt")
    if err != nil { return }
    defer f.Close() // 一定会在函数返回时关闭，哪怕下面 panic
    // ...
}
```

规则：

1. **参数立即求值**：`defer fmt.Println(x)` 中的 `x` 在 defer 语句执行时就被拷贝，后续修改不影响它的打印值。想在返回时读最新值，用闭包 `defer func() { fmt.Println(x) }()`。
2. **LIFO**：先 defer 的后执行。
3. **命名返回值可被 defer 修改**：`defer func() { result *= 2 }()` 会改变最终返回值。
4. **defer 在函数返回前执行**，不是块结束时。循环里 defer 会堆积到整个函数结束才执行，应该在循环体里抽出小函数，或显式关闭。
5. `os.Exit` 不会执行 defer。
6. defer 的性能开销很小（Go 1.14+ open-coded defer 几乎零开销），放心用于资源清理。
7. `recover()` 只能在被 defer 的直接函数里生效（第 8 章）。

常见用途：关闭文件/网络连接、释放锁 `mu.Lock(); defer mu.Unlock()`、`wg.Done()`、`cancel()`、耗时统计：

```go
start := time.Now()
defer func() { log.Printf("耗时 %s", time.Since(start)) }()
```

---

## 5.6 值传递总览

**Go 只有值传递。** 函数参数永远是实参的副本，理解副本里装的是什么就知道能不能修改调用方：

| 类型 | 副本包含 | 函数内修改的影响 |
| --- | --- | --- |
| `int` `string` `bool` `float64` | 值本身 | 不影响调用方 |
| 数组 `[N]T` | 全部元素 | 不影响 |
| 结构体 `struct` | 所有字段 | 不影响（除非字段是指针/引用） |
| 切片 `[]T` | 切片头 {ptr,len,cap} | 改已有元素影响；append 改不了调用方长度 |
| map `map[K]V` | 指向哈希表的指针 | 增删改都影响 |
| 指针 `*T` | 地址 | `*p = x` 影响 |
| channel | 指向通道的指针 | 发送接收影响 |
| 函数值 | 代码指针 | 无 |

要修改调用方的 `int`/结构体，传 `&v` 并在函数里用 `*p`；方法接收者也遵循类似规则（第 6 章）。

---

## 5.7 递归

```go
func fib(n int) int {
    if n < 2 { return n }
    return fib(n-1) + fib(n-2)
}
```

递归必须有**终止条件**并向它收敛。斐波那契朴素递归是指数时间，动态规划/迭代是 O(n)。Go 没有尾递归优化。递归适合树/图遍历、分治、文件目录遍历。

函数值赋给变量后再递归调用要注意：`fib := func(n int) int { ... fib(n-1) ... }` 这种写法必须先 `var fib func(int) int` 声明再赋值，否则编译报错。

---

## 5.8 常见陷阱

| 陷阱 | 说明 | 做法 |
| --- | --- | --- |
| 循环内 defer | 在循环里 defer 直到函数结束才执行 | 抽出小函数 |
| defer 参数 | 以为 defer f(x) 用的是 x 的最终值 | 用闭包捕获 |
| 返回值没命名 | defer 里改局部变量不影响返回值 | 命名返回值 |
| 调用 nil 函数值 | 未初始化的回调 panic | 先判断 nil |
| error 被同名变量遮蔽 | 函数内 `:=` 新变量 | 首行就检查 err |
| 闭包捕获循环变量（老版本） | go 1.21 前共享变量 | 升级或显式拷贝 |
| 忘记关闭资源 | 文件/连接泄漏 | 打开后立刻 `defer Close` |

---

## 5.9 本章速记

```go
func f(a, b int) (q, r int) { q = a/b; r = a%b; return }
nums ...int            可变参数，函数内是切片
type Op func(int, int) int   函数类型，零值 nil
闭包 = 函数 + 捕获的外部变量
Go 1.22+ 循环变量每轮新变量
defer：延迟到函数返回前，LIFO；参数立即求值
命名返回值可被 defer 修改
Go 只有值传递：切片/map 能改内容，不能改调用方变量本身
```

---

## 5.10 练习

1. 写函数 `minMax(nums ...int) (int, int, error)`：至少传一个数，返回最小和最大值，没传时返回错误。
2. 用闭包实现一个 `makeCounter(start int)`，再写一个 `reset()` 闭包与它共享计数，演示两个闭包访问同一个变量。
3. 下面代码输出什么？为什么？
   ```go
   func f() (x int) {
       defer func() { x += 10 }()
       return 5
   }
   ```
4. 下面代码的输出是什么？把 `defer` 改成闭包形式让它打印 `2`：
   ```go
   x := 1
   defer fmt.Println(x)
   x = 2
   ```
5. 解释为什么 `func addTo(s []int) { s = append(s, 1) }` 不会改变调用方切片的长度，而 `func setFirst(s []int) { s[0] = 9 }` 会改变调用方看到的内容。
6. 实现一个通用函数 `each(nums []int, f func(i, v int))`，再用它求切片元素的和与最大值。

<details>
<summary>参考答案</summary>

```go
// 1
func minMax(nums ...int) (min, max int, err error) {
    if len(nums) == 0 { return 0, 0, errors.New("至少需要一个数") }
    min, max = nums[0], nums[0]
    for _, n := range nums[1:] {
        if n < min { min = n }
        if n > max { max = n }
    }
    return min, max, nil
}

// 2
func makeCounter(start int) (inc func() int, reset func()) {
    count := start
    inc = func() int { count++; return count }
    reset = func() { count = start }
    return
}

// 3
// 输出 15：return 5 把 5 赋给命名返回值 x，接着 defer 执行 x += 10，返回最终值 15。

// 4
// 输出 1。defer 的参数在 defer 语句执行时就求值了（x=1）。
// 改法：defer func() { fmt.Println(x) }() → 输出 2。

// 5
// 切片按值传递：s 是切片头的副本。append 后副本的 len 可能改变、底层数组可能换新，
// 调用方手里的原切片头不受影响。但 s[0]=9 通过副本里的指针直接修改了共享底层数组，
// 调用方切片仍指向同一数组，所以看得到变化。

// 6
func each(nums []int, f func(i, v int)) {
    for i, v := range nums { f(i, v) }
}
sum, mx := 0, math.MinInt
each([]int{3, 1, 4}, func(i, v int) { sum += v; if v > mx { mx = v } })
```

</details>

---

**下一章** → [`06-结构体与方法.md`](../../02-Go进阶/06-结构体与方法/06-结构体与方法.md)
