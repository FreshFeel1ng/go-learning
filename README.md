# 从零学 Go（Golang）语言

一个**完全本地、零依赖**的中文 Go 教程：**19 章讲义 + 19 个可运行的配套程序 + 2 个完整实战项目**，不需要打开任何外部网站。讲解风格对标 `D:\xjh\jsLearning` 和 `D:\xjh\pythonLearning`：先读讲义，立刻跑代码，用自动断言验证理解，最后不看讲义做练习。

每个示例都带 `check(...)` 断言——**跑通就说明你的理解是对的**，跑不通会打印具体哪一条、`got` 是什么、`want` 是什么。

- 适用版本：**Go 1.25+**（本教程在 Go 1.27.5 windows/amd64 上验证）
- 依赖：只用标准库，**无需 `go get`，无需联网**（国内仅需注意 `go env GOPROXY` 已设为 `https://goproxy.cn,direct`，本教程用不到）
- 运行方式：每个章节目录都是独立 Go 模块（`golearning/ch01`…），同时被根目录 `go.work` 的工作区包含

---

## 30 秒上手

在 `D:\xjh\golearning` 打开 PowerShell：

```powershell
go version                 # 确认 Go 已安装（本机 go1.27.5）
go run ./scripts           # 一键依次运行 01~04 章的 17 个示例（全部 ✅ 即环境正常）
go run ./scripts -mode test   # 对所有章节运行 go test
go run ./scripts -mode vet    # 全仓库 go vet 静态检查
```

然后从 **[第 1 章](01-Go基础/01-环境搭建与第一个程序/01-环境搭建与第一个程序.md)** 开始读，每读完一章就跑（并自己动手改一改）配套代码：

```powershell
go run ./01-Go基础/01-环境搭建与第一个程序
# 或者进入目录后
cd "01-Go基础/01-环境搭建与第一个程序"
go run .
go vet ./...
```

运行实战项目：

```powershell
# 待办清单 CLI（用临时文件，避免在仓库留下 todo.json）
go run ./05-项目实战/18-待办清单CLI -file "$env:TEMP\todo-demo.json" add "学习 Go"
go run ./05-项目实战/18-待办清单CLI -file "$env:TEMP\todo-demo.json" list

# 并发任务调度器演示
go run ./05-项目实战/19-并发任务调度器

# 测试两个项目
cd "05-项目实战/18-待办清单CLI"; go test ./...; cd ../..
cd "05-项目实战/19-并发任务调度器"; go test ./...; cd ../..
```

> 提示：终端中文乱码执行 `chcp 65001` 或使用 Windows Terminal；`run-all` 的输出里每个章节显示 ✅ 或 ❌。

---

## 目录结构

```
golearning/
├─ README.md                       ← 你正在看的这个文件
├─ go.mod                          ← 根模块（放 run-all 脚本），module golearning
├─ go.work                         ← 工作区：把根和 19 个章节模块组合在一起
├─ scripts/                        ← 一键运行/测试/vet 的脚本（Go 编写）
│  ├─ main.go
│  └─ runall/runall.go, vet.go
│
├─ 01-Go基础/
│  ├─ 01-环境搭建与第一个程序/       讲义.md + main.go + go.mod
│  ├─ 02-变量常量与基本类型/         .md + main.go
│  ├─ 03-运算符与流程控制/           .md + main.go
│  ├─ 04-数组切片与map/             .md + main.go
│  └─ 05-函数闭包与defer/           .md + main.go
│
├─ 02-Go进阶/
│  ├─ 06-结构体与方法/              .md + main.go
│  ├─ 07-接口与类型系统/            .md + main.go
│  ├─ 08-错误处理与panic/           .md + main.go
│  ├─ 09-泛型/                      .md + main.go
│  └─ 10-包模块与测试/              .md + main.go + info.go + main_test.go
│      └─ mathx/                    mathx.go + mathx_test.go（表驱动/基准/Example）
│
├─ 03-并发编程/
│  ├─ 11-Goroutine与Channel/       .md + main.go
│  ├─ 12-select锁与原子操作/        .md + main.go
│  └─ 13-Context与并发模式/         .md + main.go
│
├─ 04-标准库与工程/
│  ├─ 14-字符串正则与时间/          .md + main.go
│  ├─ 15-文件IO与JSON/             .md + main.go + assets/motd.txt（embed 演示）
│  ├─ 16-HTTP编程/                 .md + main.go（本地 httptest 服务端+客户端）
│  └─ 17-工程实践与性能优化/         .md + main.go + bench_test.go（基准测试）
│
└─ 05-项目实战/
   ├─ 18-待办清单CLI/              讲义.md + main.go + internal/todo + internal/cli + 测试
   └─ 19-并发任务调度器/            讲义.md + main.go + internal/runner + 测试
```

**约定**：每章 `<编号>-<主题>.md` 是讲义，同目录的 `main.go` 是配套代码。文档里的代码片段都能在配套文件里找到可运行的完整版本（部分为演示编译错误而注释掉的代码除外）。每个章节目录有自己的 `go.mod`，因为章节目录名含中文，Go 的导入路径不允许非 ASCII；模块名 `golearning/chXX` 是合法的。

---

## 学习路线

### 路线 A：完全零基础（约 3 周，每天 1.5~2 小时）

| 天数 | 内容 | 目标 |
| --- | --- | --- |
| 第 1~2 天 | 第 1、2 章 | 会 `go run`、写变量、懂零值和类型 |
| 第 3~4 天 | 第 3、4 章 | 写分支/循环；熟练用切片、map、`slices`/`maps` 包 |
| 第 5~7 天 | 第 5、6 章 | 函数、闭包、defer、结构体与方法 |
| 第 8~10 天 | 第 7、8 章 | 接口、nil 接口陷阱、error 处理 |
| 第 11~12 天 | 第 9、10 章 | 泛型入门；会写包和测试 |
| 第 13~16 天 | 第 11、12、13 章（**最难最重要**） | goroutine/channel/select/锁/context |
| 第 17~19 天 | 第 14、15、16 章 | 处理字符串时间、读写文件和 JSON、写 HTTP API |
| 第 20~21 天 | 第 17 章 + 实战 18、19 | 工程规范、性能、完成两个项目 |

### 路线 B：会 JS / Python / Java，想快速上手 Go

第 1 → 2 → 3 章快速过一遍语法即可，重点看与熟悉语言不同的地方：

- 第 4 章：切片共享底层数组、nil 切片、`append` 必须接返回值
- 第 5 章：Go 只有值传递、defer LIFO、闭包；Go 1.22+ 循环变量新语义
- 第 6、7 章：没有继承、隐式接口、值/指针接收者决定方法集、nil 接口陷阱
- 第 8 章：error 是值，`%w`、`errors.Is/As`
- 第 11~13 章：并发模型
- 第 15、16 章：工程里最常用的标准库
- 然后直接做第 18、19 章项目

### 路线 C：只为接手/阅读现有 Go 项目

优先看第 6、7、8 章（读懂别人定义的类型和错误），第 10 章（包、测试、模块），第 11~13 章（并发），第 16 章（HTTP）。附录常见错误速查表可随时查。

### 每天的固定动作

1. 读一章讲义（20 分钟）。
2. 跑配套代码，对照输出理解每一条断言（10 分钟）。
3. **不看讲义，自己重写一遍讲义里的练习**（30~40 分钟）。
4. 改坏一处再修好它——故意把 `:=` 换成 `=`、把指针接收者改成值接收者、去掉 `defer wg.Done()`，看报错信息说了什么。

> 关键：**一定要自己敲。** 读代码产生的“我懂了”是错觉，不看资料能写出来、能解释为什么才是真的会。

---

## 章节索引（每章一句话）

| 章 | 主题 | 一句话 |
| --- | --- | --- |
| [01](01-Go基础/01-环境搭建与第一个程序/01-环境搭建与第一个程序.md) | 环境搭建与第一个程序 | `package main` + `func main`；`go run`/`go build`/`gofmt`/`go vet`；首字母大写导出 |
| [02](01-Go基础/02-变量常量与基本类型/02-变量常量与基本类型.md) | 变量、常量与基本类型 | 零值、`:=` 遮蔽、无隐式转换、`iota`、`len` 是字节数、钱用整数分 |
| [03](01-Go基础/03-运算符与流程控制/03-运算符与流程控制.md) | 运算符与流程控制 | 只有 `for` 一种循环；`switch` 自动 break；Go 1.22+ 每轮循环变量是新的 |
| [04](01-Go基础/04-数组切片与map/04-数组切片与map.md) | 数组、切片与 map | 切片头 {ptr,len,cap}；`append` 扩容与共享底层数组陷阱；`slices`/`maps` 泛型包 |
| [05](01-Go基础/05-函数闭包与defer/05-函数闭包与defer.md) | 函数、闭包与 defer | 多返回值、可变参数、函数一等公民、闭包捕获、defer LIFO 与参数立即求值 |
| [06](02-Go进阶/06-结构体与方法/06-结构体与方法.md) | 结构体与方法 | 值/指针接收者、嵌入是转发不是继承、`String()`、struct tag |
| [07](02-Go进阶/07-接口与类型系统/07-接口与类型系统.md) | 接口与类型系统 | 隐式实现、小接口、类型断言/type switch、`T` vs `*T` 方法集、nil 接口陷阱 |
| [08](02-Go进阶/08-错误处理与panic/08-错误处理与panic.md) | 错误处理与 panic/recover | error 是返回值；`%w` 包装链；`errors.Is`/`As`；recover 只在 defer 中有效 |
| [09](02-Go进阶/09-泛型/09-泛型.md) | 泛型 | 类型参数与约束、`~` 底层类型、`any`/`comparable`/`cmp.Ordered`、泛型容器 |
| [10](02-Go进阶/10-包模块与测试/10-包模块与测试.md) | 包、模块与测试 | 导出规则、init、go.mod、表驱动测试、`t.Run/t.Parallel/t.TempDir`、`b.Loop()` 基准 |
| [11](03-并发编程/11-Goroutine与Channel/11-Goroutine与Channel.md) | Goroutine 与 Channel | WaitGroup、无缓冲同步、有缓冲队列、close/range 规则、worker pool、死锁与泄漏 |
| [12](03-并发编程/12-select锁与原子操作/12-select锁与原子操作.md) | select、锁与原子操作 | 多路等待、超时/取消、Mutex/RWMutex、Once、atomic、Pool、sync.Map、锁顺序防死锁 |
| [13](03-并发编程/13-Context与并发模式/13-Context与并发模式.md) | Context 与并发模式 | WithCancel/Timeout/Deadline/Value；pipeline、fan-in/out、重试退避、限流、errgroup |
| [14](04-标准库与工程/14-字符串正则与时间/14-字符串正则与时间.md) | 字符串、正则与时间 | strings.Builder、strconv、RE2 正则、参考时间 `2006-01-02 15:04:05`、AddDate 陷阱 |
| [15](04-标准库与工程/15-文件IO与JSON/15-文件IO与JSON.md) | 文件 I/O 与 JSON | ReadFile/WriteFile、OpenFile 标志、bufio、io.Copy、WalkDir、embed、JSON tag 与数字精度 |
| [16](04-标准库与工程/16-HTTP编程/16-HTTP编程.md) | 用 net/http 写 HTTP 服务与客户端 | Go 1.22 增强路由、JSON API、中间件、超时与错误处理、httptest |
| [17](04-标准库与工程/17-工程实践与性能优化/17-工程实践与性能优化.md) | 工程实践与性能优化 | Functional Options、flag/slog、依赖注入、基准与 pprof、先测量再优化 |
| [18](05-项目实战/18-待办清单CLI/18-待办清单CLI.md) | 项目实战一：待办清单 CLI | 分层 internal/todo + internal/cli、JSON 原子保存、退出码、表驱动测试 |
| [19](05-项目实战/19-并发任务调度器/19-并发任务调度器.md) | 项目实战二：并发任务调度器 | worker pool + 重试指数退避 + 单任务超时 + context 取消 + 优雅关闭 + 测试技巧 |

---

## 常用命令

```powershell
# 在根目录：一键运行/测试/检查（scripts 是一个 Go 程序）
go run ./scripts                 # 运行 01~04 章所有 main.go
go run ./scripts -only 11        # 只运行名字包含 11 的章节
go run ./scripts -mode test      # 对每章运行 go test
go run ./scripts -mode vet       # 全仓库 go vet
go run ./scripts -v=false         # 失败时不打印输出摘要

# 运行单个示例
go run ./01-Go基础/04-数组切片与map

# 进入章节目录
cd "02-Go进阶/10-包模块与测试"
go run .
go test ./... -v
go test ./... -cover
go test ./mathx -bench . -benchmem -benchtime=50x

cd "../17-工程实践与性能优化"
go test ./... -bench . -benchmem -benchtime=50x

# 工具链
go version
gofmt -l .          # 列出未格式化的文件（应为空）
gofmt -w .          # 格式化
go vet ./...
go doc strings.Cut  # 查标准库文档
go env GOPROXY
```

> 注意区分：`go run ./scripts` 用 `go.work` 工作区；`cd 某章 && go run .` 只作用于该章的 `go.mod`。如果 `go run .` 报找不到 `go.mod`，说明当前目录不在任何模块里，`cd` 到章节目录或用根目录相对路径。若你在设置里关闭了工作区（`GOWORK=off`），根目录的相对运行会找不到子模块——保持默认即可。

---

## 速查表

### 基础语法

```go
package main
import ("fmt"; "strings"; "strconv")

var x int = 1          // 零值 0
y := "hello"            // 短变量声明（仅函数内）
const Pi = 3.14159      // 常量
const (A = iota; B; C)  // 枚举 0 1 2

if v, err := f(); err == nil { }   // 初始化语句
for i := 0; i < n; i++ { }          // 经典 for
for cond { }                         // while
for { break }                        // 无限循环
for i, v := range slice { }          // 下标、副本
for k, v := range m { }              // map 键、值（随机序）
for i := range 10 { }                // 0..9（Go 1.22+）
switch x { case 1, 2: ...; default: ... }   // 自动 break
goto / label: / break label / continue label
```

### 类型与零值

```go
bool=false  string=""  数值=0  指针/slice/map/chan/func/interface=nil
int int8..int64 uint.. byte(=uint8) rune(=int32) float32 float64 complex128 uintptr
var p *int = &x         // 指针；*p 解引用
type UserID int          // 定义新类型（不是别名）
type MyAlias = int       // 别名（完全相同）
```

### 函数与方法

```go
func add(a, b int) int
func div(a, b int) (q, r int)             // 命名返回值
func sum(nums ...int) int                 // 可变参数
type Fn func(int) int                     // 函数类型
defer mu.Unlock() / defer file.Close()    // 延迟到返回前，LIFO
func (u *User) SetName(n string)          // 指针接收者（可修改）
func (u User) Name() string               // 值接收者（只读）
```

### 结构体、接口、错误

```go
type User struct { Name string `json:"name"`; Age int `json:"age,omitempty"` }
u := User{Name: "小明"}
u.Name / u.Age
type Shape interface { Area() float64 }      // 隐式实现
var s Shape = Circle{R: 1}
v, ok := s.(Circle)                           // 类型断言
switch x := v.(type) { case int: ... }
if err != nil { return fmt.Errorf("上下文: %w", err) }
errors.Is(err, os.ErrNotExist) / var pe *MyErr; errors.As(err, &pe)
panic("bug"); defer func(){ if r := recover(); r != nil { ... } }()
```

### 泛型

```go
func Sum[T ~int | ~int64 | ~float64](xs []T) T
func Contains[T comparable](xs []T, target T) bool
func Max[T cmp.Ordered](xs []T) (T, error)
type Stack[T any] struct { items []T }
var zero T                         // 泛型零值
```

### 并发

```go
go func() { ... }()
var wg sync.WaitGroup; wg.Add(1); go func(){ defer wg.Done(); ... }(); wg.Wait()
wg.Go(func(){ ... })               // Go 1.25+
ch := make(chan int)               // 无缓冲；make(chan int, n) 有缓冲
ch <- v; v := <-ch; v, ok := <-ch; close(ch)
for v := range ch { }
select { case v := <-ch: ...; case <-ctx.Done(): return; default: ... }
var mu sync.Mutex; mu.Lock(); defer mu.Unlock()
var rw sync.RWMutex; rw.RLock()/RUnlock()/Lock()/Unlock()
var n atomic.Int64; n.Add(1); n.Load(); n.CompareAndSwap(old, new)
once.Do(func(){ ... }); pool.Get()/Put(); sync.Map
ctx, cancel := context.WithTimeout(ctx, time.Second); defer cancel()
select { case <-ctx.Done(): return ctx.Err(); case <-work: ... }
```

### 切片与 map（最常用的内置操作）

```go
make([]T, 0, n) / make([]T, n) / []T{...} / var s []T
append(s, x) / append(s, other...) / copy(dst, src) / len / cap / delete(m, k)
slices.Sort / SortFunc / Contains / Index / Clone / Equal / Reverse / Delete / Compact / Max / Min
maps.Keys / Values (+ slices.Sorted / slices.Collect) / Clone / Copy / Equal / DeleteFunc
clear(m) / clear(slice)             // Go 1.21+
min(a,b) / max(a,b)                 // Go 1.21+
```

### 标准库常用

```go
fmt.Println / Sprintf / Printf       os.ReadFile / WriteFile / OpenFile / Exit
strings.Contains/Split/Join/TrimSpace/Cut/ReplaceAll/Builder
strconv.Atoi/Itoa/ParseInt/FormatFloat/Quote
regexp.MustCompile / MatchString / FindStringSubmatch / ReplaceAllString
time.Now / Duration / time.Date / Format("2006-01-02 15:04:05") / Parse / Since
encoding/json: Marshal/Unmarshal/NewEncoder/NewDecoder/tag
net/http: NewServeMux / HandleFunc("GET /x/{id}") / PathValue / http.Client / httptest
log/slog: NewJSONHandler / Info("msg", "k", v)
flag.String/Int/Bool/Parse/NewFlagSet
```

---

## 常见问题（FAQ）

**Q：终端里中文显示成乱码？**
PowerShell 代码页问题。执行 `chcp 65001` 切 UTF-8，或使用 Windows Terminal。

**Q：`go run .` 报 `go.mod file not found`？**
当前目录不是模块目录。`cd` 到章节目录（每章有 `go.mod`），或在根目录用 `go run ./01-Go基础/...`。

**Q：`go run ./01-Go基础/...` 报 `malformed import path ... invalid char`？**
Go 的导入路径不允许中文。本教程让每章成为独立模块（`golearning/chXX`），通过 `go.work` 在根目录用相对路径运行。你自己写项目时目录名请用英文。

**Q：`go vet` 报了 `copylocks`？**
你按值复制了包含 `sync.Mutex`/`WaitGroup`/`strings.Builder` 的结构体。改成指针传递/指针接收者。

**Q：断言输出 ❌ 了怎么办？**
看输出里的 `got` 和 `want` 以及章节名，对照讲义对应小节。输出行会标出是第几节。改坏再修好也是学习。

**Q：`go run -race .` 报 `gcc not found` / `cgo`？**
`-race` 需要 C 编译器。本机没有 gcc，所以本教程的示例/测试不依赖 `-race`。需要的话安装 MinGW-w64（Windows 上 TDM-GCC 或 w64devkit），设置好 PATH 后 `go test -race ./...` 即可。

**Q：`go test` 结果被缓存了？**
加 `-count=1` 强制重新运行。修改代码后缓存会自动失效。

**Q：想看某章讲了什么但不想全读？**
每章末尾都有「本章速记」；先看它，再回到相应小节细读。

**Q：想改示例做实验但改坏了？**
直接改 `main.go` 随便实验；改坏了对照讲义代码块恢复。**故意改坏再修好，是学得最快的方式。**

---

## 学习建议（读完这一节再开始）

1. **不要试图背下来。** 记住“有这个东西、大概叫什么”，具体签名交给编辑器补全、`go doc` 和速查表。
2. **每章至少写一遍练习。** 讲义末尾都有 `<details>` 折叠参考答案，先自己写再看；代码里也有 `main.go` 对照。
3. **报错是最好的老师。** Go 的编译器错误信息通常很直接：`declared and not used`、`cannot use x (variable of type int) as string value`、`invalid memory address or nil pointer dereference`。先读第一行和行号。
4. **第 7、8、11、12、13 章值得读两遍。** 接口与 nil 接口陷阱、错误的包装与判断、channel 关闭规则与 context 取消，是区分“能写 Go”和“写得好 Go”的地方。
5. **先跑，再读，再改，再写。** 每个示例的断言都是可执行的验收标准。
6. **学完就去写自己的小工具。** 命令行记账、文件批量改名、目录大小统计、简单的 HTTP JSON 服务、并发下载器——任何一个完整做完都比再读一遍教程有用。

祝学习顺利 🚀
