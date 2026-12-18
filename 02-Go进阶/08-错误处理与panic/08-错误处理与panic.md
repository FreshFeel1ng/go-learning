# 第 8 章　错误处理与 panic/recover

> 配套代码：[`main.go`](main.go)
> 运行（在本目录）：`go run .`
> 运行（在项目根目录）：`go run ./02-Go进阶/08-错误处理与panic`

---

## 8.1 Go 的错误哲学：error 是普通值

Go 没有 `try/catch/finally`，没有异常机制。**错误是函数的普通返回值**，调用方必须显式检查：

```go
f, err := os.Open("data.txt")
if err != nil {
    // 处理错误：返回、包装、记录、重试、降级……
    return err
}
defer f.Close()
```

```go
n, err := strconv.Atoi("abc")
fmt.Println(n, err) // 0 strconv.Atoi: parsing "abc": invalid syntax
```

`error` 是一个内置接口：

```go
type error interface {
    Error() string
}
```

任何实现了 `Error() string` 的类型都是 error。这带来一个优雅的特性：错误可以是简单的字符串，也可以是携带结构化信息的自定义类型。

**惯例**：错误变量放最后返回值；`err` 命名；错误字符串小写开头、不加结尾标点、不含“error”这种冗余词（`errors.New("user not found")` 而不是 `"Error: User not found."`）。

### 错误处理的三板斧

```go
// 1. 传播：自己处理不了，加上下文后交给上层
if err != nil {
    return fmt.Errorf("读取配置失败: %w", err)
}

// 2. 处理：自己可以应对（重试、降级、忽略可选步骤）
if errors.Is(err, os.ErrNotExist) {
    return defaultConfig() // 不存在就用默认值
}

// 3. 终止：记录日志并返回（或在 main 里退出）
log.Printf("启动失败: %v", err)
return err
```

⚠️ **不要写这种代码**：

```go
if err != nil {
    // 什么都不做，继续往下走
}
```

吞掉错误是线上事故的常见根源。也不要层层重复记录同一个错误（每层都 `log.Println(err)` 再返回，日志会重复 N 次）——**在哪一层处理就在哪一层记录一次**。

---

## 8.2 创建错误：errors.New 与 fmt.Errorf

```go
err := errors.New("连接超时")                       // 固定文本
err = fmt.Errorf("查询用户 %d 失败: code=%d", id, 500) // 带格式化内容
```

`fmt.Errorf` 和 `fmt.Sprintf` 一样用动词，但它返回一个 `error`。

**如果错误信息需要动态生成，又想让调用方能按类型判断，用自定义错误类型（8.5），不要只拼字符串。**

---

## 8.3 哨兵错误与 errors.Is

**哨兵错误（sentinel error）**是包级预定义的错误变量，表示特定的错误条件：

```go
var (
    ErrNotFound     = errors.New("资源不存在")
    ErrUnauthorized = errors.New("未授权")
)
```

调用方判断：

```go
// ❌ 直接比较：一旦错误被包装过就不相等了
if err == ErrNotFound { ... }

// ✅ errors.Is：沿着错误链查找，支持包装
if errors.Is(err, ErrNotFound) { ... }
```

### 为什么需要 errors.Is

**包装（wrapping）**是指在保留原始错误的同时添加上下文。标准库的错误通常已经被包装过，例如：

```go
_, err := os.Open("不存在.txt")
// err.Error(): open 不存在.txt: no such file or directory
errors.Is(err, os.ErrNotExist) // true
// os.ErrNotExist 与 fs.ErrNotExist 是同一个错误（syscall.ENOENT 的包装）
```

`errors.Is(err, target)` 的规则：

1. 如果 `err == target`，返回 true。
2. 如果 `err` 实现了 `Is(error) bool` 方法（自定义匹配语义），调用它。
3. 否则拆包：`Unwrap() error` 或 `Unwrap() []error`（多错误），递归检查链上每一个。

所以**永远用 `errors.Is` 而不是 `==`**（除非你 100% 确定错误没被包装且以后也不会）。

---

## 8.4 用 `%w` 包装错误

```go
func loadUser(id int) error {
    return ErrNotFound
}

func loadOrder(id int) error {
    if err := loadUser(id); err != nil {
        return fmt.Errorf("加载订单失败: %w", err) // 注意是 %w 不是 %v
    }
    return nil
}
```

- `%w`：把原始错误包装进新错误，`Unwrap()` 能取回，`errors.Is/As` 能穿透。一个格式化串里可以多个 `%w`（Go 1.20+）。
- `%v`：只把错误文本拼进字符串，**不保留链**，`errors.Is` 返回 false。
- 包装时添加“什么操作失败了”的有用上下文，而不是把每层都套上大量无意义前缀。

```go
err := loadOrder(0)
err.Error()                       // 加载订单失败: loadUser(0): 资源不存在
errors.Unwrap(err).Error()        // 加载订单失败: 资源不存在  （取决于层数）
errors.Is(err, ErrNotFound)       // true
```

实用经验：**错误信息组合出来应该像一句完整的句子，从最外层读到最内层能拼出完整故事**：

```
process order 0: 加载订单失败: loadUser(0): 资源不存在
```

---

## 8.5 自定义错误类型与 errors.As

需要携带结构化字段（哪个字段校验失败、HTTP 状态码、重试次数等）时定义自己的类型：

```go
type ValidationError struct {
    Field string
    Value any
    Msg   string
}
func (e *ValidationError) Error() string { ... }
```

调用方用 `errors.As` 把它取出来：

```go
var ve *ValidationError
if errors.As(err, &ve) {
    fmt.Println("字段", ve.Field, "有问题:", ve.Msg)
}
```

`errors.As(err, target)`：

- `target` 必须是**指向某类型的非 nil 指针**，例如 `&ve`（`ve` 是 `*ValidationError`，所以 `&ve` 是 `**ValidationError`）。
- 沿错误链查找第一个可以赋值给 `*target` 类型的错误，赋给 target 并返回 true。
- 找不到返回 false，target 不变。
- 也可以用 `%w` 包装后仍然找到。

⚠️ `errors.As(err, ve)`（传 `ve` 而不是 `&ve`）只有 `ve` 已是正确类型才碰巧失败/panic：`errors: target must be a non-nil pointer`。

**与直接类型断言的区别**：

```go
ve, ok := err.(*ValidationError)       // 只能看最外层，包装后失败
var ve2 *ValidationError
ok = errors.As(err, &ve2)              // 穿透包装链
```

> Go 1.26 新增了泛型版本 `errors.AsType`，返回目标错误值和是否找到的布尔值，调用时用方括号写明错误类型，写法更简洁（例如 `errors.AsType[*ValidationError]` 后跟要检查的 err）。本教程 go.mod 是 `go 1.25.0`，统一用 `errors.As`；你本机 Go 1.27 在新项目里可以用 `AsType`。

### 自定义错误类型用值还是指针实现 Error()？

- `func (e *ValidationError) Error() string` → 只有 `*ValidationError` 实现 error，必须 `errors.As(err, &ve)` 其中 `ve` 是 `*ValidationError`。
- `func (e ValidationError) Error() string` → 值和指针都实现 error。`errors.As` 时 target 可以是 `ValidationError` 或 `*ValidationError`。
- 实践：用**指针接收者**，`errors.As` 也用 `**T` 形式，保持一致。注意 nil 指针作为 error 的陷阱（第 7 章）。

---

## 8.6 自定义 Is 方法：让错误匹配语义

实现了 `Is(error) bool` 的错误可以自定义“我是否等同于目标错误”的判断：

```go
type PermissionError struct {
    Resource string
    Action   string
}
func (e *PermissionError) Error() string { ... }

// 让所有 PermissionError 都能被 errors.Is(err, ErrUnauthorized) 识别
func (e *PermissionError) Is(target error) bool {
    return target == ErrUnauthorized
}
```

这样调用方只需知道高层语义 `ErrUnauthorized`，不用依赖具体的 `PermissionError` 类型。常用于：把第三方库错误映射到自己的哨兵错误、错误分类（网络错误/认证错误/内部错误）。

注意 `Is` 的语义应与 `==` 类似（相等关系）：对称、自反、传递最好；不要在里面做昂贵操作或副作用。

---

## 8.7 panic：真正异常的情况

`panic(v)` 立即中断当前函数，开始执行它已注册的 defer；然后向调用方传播，每层调用都执行该层已注册的 defer，直到遇到 `recover` 或到达 goroutine 顶层导致整个程序崩溃并打印堆栈。

```go
panic("出错了")             // 字符串
panic(errors.New("坏掉了")) // error
panic(42)                  // 任意值，但不推荐
```

panic 的典型合理场景：

- 程序员违反了 API 使用约束：`regexp.MustCompile` 收到非法正则、`template.Must`。
- 不可能发生的错误（`switch` 穷尽分支后的 `default: panic("unreachable")`）。
- 程序初始化时的致命配置错误（main 包内或 init）。
- 运行时错误会自动 panic：切片越界、nil 解引用、除零、写 nil map、重复关闭 channel、类型断言失败（单值形式）。

**不应该用 panic**：

- 可预期的输入/业务/IO 错误 → 返回 error。
- 库函数遇到文件不存在、网络失败等 → 返回 error，让调用方决定。
- 普通控制流。

---

## 8.8 recover：在 defer 里接住 panic

```go
func safeDivide(a, b int) (result int, err error) {
    defer func() {
        if r := recover(); r != nil {
            err = fmt.Errorf("除零错误: %v", r)
        }
    }()
    return a / b, nil
}
```

要点：

1. **recover 只能在 defer 直接注册的函数的调用链里**生效——而且实际上必须在 defer 的闭包/函数体内直接调用。在普通函数里调用 recover 永远是 nil。`defer recover()` 无效，因为 recover 不是 defer 的直接函数调用目标。
2. 要修改返回值，函数返回值必须是**命名的**，recover 后设置 `err`，函数会正常返回（不会继续执行 panic 之后的代码）。
3. `recover()` 返回传给 panic 的值；没有被 panic 时返回 nil。
4. recover 之后函数的返回值是当时的返回值（可能是零值）。所以用命名返回值。
5. **在 goroutine 中发生的 panic 不能被其他 goroutine 的 recover 捕获**。goroutine 顶层函数必须自己写 `defer recover()`。
6. 如果 recover 里再 panic 或重新 `panic(r)`，则继续向上传播，由外层 recover。

### 重新抛出

```go
defer func() {
    if r := recover(); r != nil {
        log.Printf("panic: %v", r)
        panic(r) // 记录日志后继续传播
    }
}()
```

或者用 `runtime/debug.Stack()` 拿到堆栈写入日志，然后重新 panic。

### recover 的典型使用位置

- **HTTP 中间件的兜底**：每个请求一个 goroutine，未捕获 panic 会导致整个服务器进程退出，中间件 recover 后返回 500。
- **Worker/goroutine 顶层**：防止一个任务崩溃拖垮整个进程。
- **第三方库边界**：调用不受信任的代码时保护自己。
- **测试框架**：`t.Run` 内部已经会捕获 panic 报告为测试失败。

在很多业务函数里写 recover 反而会掩盖 bug、丢失堆栈，要谨慎。**没有 panic 就不要 recover**。

---

## 8.9 panic 和 error 怎么选

| 情况 | 选择 |
| --- | --- |
| 文件不存在、网络超时、解析失败、参数不合法 | `error` |
| 用户输入错误、业务校验失败 | `error` |
| 库函数对外接口 | 几乎总是 `error` |
| 程序内部逻辑不可能到达 | `panic` |
| 违反编程契约（必须满足的前置条件） | 可以 panic，或 Must 版本 |
| 启动初始化失败无法继续 | `log.Fatal` / `panic` |

**经验法则**：error 是给调用方处理的预期失败；panic 是给开发者看的 bug。

---

## 8.10 常见反模式

```go
// ❌ 吞错
f, _ := os.Open(...) // 忽略 err

// ❌ 丢失原始错误，无法 Is
return errors.New(err.Error()) // 应使用 %w

// ❌ 在不知道如何处理时 panic
func GetUser(id int) User { if notFound { panic("not found") } }

// ❌ defer 中 recover 但用普通返回值
func f() error {
    defer func() { if recover() != nil { err = ... } }()
    // 返回值没命名，err 修改无效
}

// ❌ 用 err.Error() 字符串比较
if err.Error() == "file not found" { ... } // 用 errors.Is(err, fs.ErrNotExist)

// ❌ 在循环里反复 wrap 同一错误
// ❌ 每层都 log 再 return（重复日志）

// ✅ 模板
if err != nil {
    return fmt.Errorf("doStep %d: %w", step, err)
}
```

---

## 8.11 本章速记

```go
error 是接口：Error() string
errors.New("msg") / fmt.Errorf("带参数 %d", x)
哨兵错误 ErrXxx：用 errors.Is(err, target) 判断，不用 ==
包装：fmt.Errorf("上下文: %w", err)，%v 不保留链
自定义类型：errors.As(err, &target) 取出字段
自定义 Is(target) bool 映射错误语义
panic 用于 bug/启动失败；recover 只在 defer 中生效
recover 修改返回值需要命名返回值
goroutine 内 panic 必须自己 recover，否则进程崩溃
```

---

## 8.12 练习

1. 定义一个哨兵错误 `ErrInsufficientBalance`，写函数 `Withdraw(balance, amount int) (int, error)`：余额不足返回包装后的该错误，金额 <= 0 返回另一个错误。
2. 定义 `RateLimitError{RetryAfter int}` 实现 error。调用 `save()` 返回被包装的该错误，用 `errors.As` 取出 `RetryAfter`。
3. 解释为什么 `errors.Is(os.Open("nope"), os.ErrNotExist)` 是 true，而 `err == os.ErrNotExist` 可能是 false。
4. 写一个 `safeCall(fn func()) (panicked bool, msg string)`，调用 fn 并捕获任何 panic，返回是否 panic 以及 panic 内容。
5. 下面的 `mustParse` 想要把 `strconv.Atoi` 的错误包装后 panic 成 error 类型，然后由调用方 recover 成 error。补全代码并解释结果：
   ```go
   func main() {
       err := catch(func() { mustPositive(-1) })
       fmt.Println(err)
   }
   ```
6. 判断哪些应该返回 error、哪些适合 panic：a) 用户提交的表单手机号格式错误；b) 数据库连接失败；c) 正则表达式常量写错了；d) 程序里 switch 枚举的 default 分支。

<details>
<summary>参考答案</summary>

```go
// 1
var ErrInsufficientBalance = errors.New("余额不足")
func Withdraw(balance, amount int) (int, error) {
    if amount <= 0 {
        return balance, errors.New("取款金额必须大于 0")
    }
    if amount > balance {
        return balance, fmt.Errorf("取款 %d 元失败: %w", amount, ErrInsufficientBalance)
    }
    return balance - amount, nil
}
// errors.Is(err, ErrInsufficientBalance) == true

// 2
type RateLimitError struct{ RetryAfter int }
func (e *RateLimitError) Error() string { return fmt.Sprintf("请求过于频繁，请 %d 秒后重试", e.RetryAfter) }
var rle *RateLimitError
if errors.As(err, &rle) { fmt.Println(rle.RetryAfter) }

// 3
// os.Open 用 *fs.PathError 包装底层的 syscall.ENOENT（即 fs.ErrNotExist）。
// errors.Is 沿 Unwrap 链找到了 ErrNotExist；而 == 比较接口值要求类型和值完全相同，包装后的外层错误不相等。

// 4
func safeCall(fn func()) (panicked bool, msg string) {
    defer func() {
        if r := recover(); r != nil {
            panicked = true
            msg = fmt.Sprint(r)
        }
    }()
    fn()
    return false, ""
}

// 5
func catch(fn func()) (err error) {
    defer func() {
        if r := recover(); r != nil {
            if e, ok := r.(error); ok { err = e } else { err = fmt.Errorf("%v", r) }
        }
    }()
    fn()
    return nil
}
func main() {
    err := catch(func() { mustPositive(-1) }) // mustPositive 内部 panic("n 必须为正数")
    fmt.Println(err) // n 必须为正数
}

// 6
// a) error（用户输入可预期）
// b) error（网络/IO 可预期，调用方可重试或降级）
// c) panic（MustCompile 语义，常量写错是开发期 bug）
// d) panic("unreachable")（不可能到达，或返回错误也可以，视设计）
```

</details>

---

**下一章** → [`09-泛型.md`](../09-泛型/09-泛型.md)
