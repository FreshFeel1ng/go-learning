# 第 18 章　项目实战一：待办清单 CLI（todo）

> 配套代码：本目录（[`main.go`](main.go)、[`internal/todo`](internal/todo/store.go)、[`internal/cli`](internal/cli/cli.go) 及测试文件）
> 在项目目录运行：`go run . -file demo.json add "学习 Go"`
> 在教程根目录运行：`go run ./05-项目实战/18-待办清单CLI -file demo.json list`
> 测试：`go test ./...`、`go vet ./...`

第 1~17 章的知识在这一章汇成一个真正能用的小工具。目标是**零第三方依赖**（只用标准库），代码量控制在约 600 行，但具备真实项目的结构：分包、封装、错误处理、持久化、表驱动测试。

---

## 18.1 项目目标与功能

一个命令行待办清单管理工具 `todo`：

| 命令 | 作用 | 选项 |
| --- | --- | --- |
| `todo add <标题>` | 新增待办 | `-priority high\|normal`（默认 normal） |
| `todo list` | 列出**未完成**的待办（高优先级排前） | `-all` 显示已完成的 |
| `todo done <id>` | 标记完成（重复标记幂等） | — |
| `todo delete <id>` | 删除指定待办 | — |
| `todo clear` | 清除所有已完成待办 | — |
| `todo help` / `todo -h` | 显示用法 | — |
| 全局 `-file <路径>` | 指定数据文件（默认当前目录 `todo.json`） | 必须写在命令之前 |

示例输出：

```text
$ go run . -file demo.json add "学习 Go 接口"
已添加 #1 学习 Go 接口
$ go run . -file demo.json add -priority high "周五前提交报告"
已添加 #2 周五前提交报告
$ go run . -file demo.json list
ID   状态     优先级    标题
----------------------------------------
2    [ ]    高      周五前提交报告
1    [ ]    普通     学习 Go 接口
$ go run . -file demo.json done 1
已完成 #1 学习 Go 接口
$ go run . -file demo.json list -all
ID   状态     优先级    标题
----------------------------------------
2    [ ]    高      周五前提交报告
1    [x]    普通     学习 Go 接口
$ go run . -file demo.json delete 2
已删除 #2
$ go run . -file demo.json clear
已清除 1 条已完成的待办
$ go run . -file demo.json done 99
错误: 没有 ID 为 99 的待办   （退出码 1）
```

> 建议用临时文件体验，避免把 `demo.json` 或 `todo.json` 留在仓库里：`-file "$env:TEMP\todo-demo.json"`。测试全部用 `t.TempDir()`，不会在项目目录生成数据文件。

---

## 18.2 最终目录结构

```
18-待办清单CLI/
├─ go.mod                      module golearning/todo，go 1.25.0，无 require
├─ main.go                     package main：只调用 cli.Run 并 os.Exit
├─ internal/
│  ├─ todo/
│  │  ├─ store.go              package todo：Task/Priority/Store，读写 JSON
│  │  └─ store_test.go         单元测试：Add/List/Done/Delete/Clear/持久化/损坏文件
│  └─ cli/
│     ├─ cli.go                package cli：参数解析、命令分发、输出格式
│     └─ cli_test.go           端到端测试：用临时文件走真实命令
├─ 18-待办清单CLI.md            本讲义
```

**为什么这样拆？**

- `main.go` 只负责入口，不含业务逻辑，换 CLI 框架/嵌入别的程序时不用改业务。
- `internal/todo` 是领域模型与存储，不依赖命令行、不打印任何东西，纯逻辑易测。
- `internal/cli` 负责把 `args []string` 变成对 Store 的调用，把结果写进 `io.Writer`。它依赖 todo 包，反向不依赖（单向依赖）。输出写到传入的 `out`/`errOut` 而不是直接 `fmt.Println`，这样测试可以捕获输出、比较精确字符串，也不污染真实终端。
- `internal/` 前缀强制这些包只能被本模块导入（第 10 章），防止外部代码依赖实现细节。

---

## 18.3 数据模型设计

```go
type Priority string

const (
    PriorityNormal Priority = "normal"
    PriorityHigh   Priority = "high"
)

type Task struct {
    ID        int        `json:"id"`
    Title     string     `json:"title"`
    Done      bool       `json:"done"`
    Priority  Priority   `json:"priority"`
    CreatedAt time.Time  `json:"created_at"`
    DoneAt    *time.Time `json:"done_at,omitempty"` // 未完成时为 nil，JSON 中省略
}
```

设计要点：

1. **Priority 是自定义字符串类型**而不是裸 string 或 int：类型安全（函数签名表达语义）、可扩展（`ParsePriority` 校验）、JSON 里可读（`"high"` 比 `1` 直观）。常量全大写的 `PriorityXxx` 前缀避免 `todo.High` 太泛。
2. **DoneAt 用 `*time.Time`**：完成时间是可选的，未完成就是 nil，`omitempty` 省略字段；若用值类型零值时间会序列化成 `"0001-01-01T00:00:00Z"` 很丑。
3. **ID 自增且永不复用**：删除后新任务不会拿到旧 ID，避免用户/脚本引用错乱。`NextID` 也持久化。
4. 时间用 `time.Time` 存，JSON 默认 RFC3339（UTC/本地带偏移）；测试里通过 `SetClock` 注入固定时钟使得 `CreatedAt`/`DoneAt` 可精确断言（依赖注入，第 17 章）。

**磁盘 JSON 格式**（`Store` 通过字段标签序列化为一个对象）：

```json
{
  "next_id": 3,
  "tasks": [
    {
      "id": 1,
      "title": "学习 Go 接口",
      "done": true,
      "priority": "normal",
      "created_at": "2025-03-01T09:00:00Z",
      "done_at": "2025-03-01T09:00:00Z"
    },
    { "id": 2, "title": "周五前提交报告", "done": false, "priority": "high", "created_at": "2025-03-01T09:00:00Z" }
  ]
}
```

`next_id` 放在文件里而不是每次取 max(ID)+1，可以在清空全部任务后仍保持单调递增（清空后再新增仍是更大的 ID）。加载时仍会做防御性修复：若 `next_id` 缺失/小于已有最大 ID，自动提升到 max+1。

---

## 18.4 分层设计

```
main.go ──► cli.Run(args, stdout, stderr) ──► cli 解析命令/选项 ──► todo.Store 方法 ──► JSON 文件
                  │                                                   │
                  └── 输出文本/错误消息、决定退出码                      └── 返回 Task 或 error（哨兵错误）
```

- 错误从下往上传递：`Store` 返回带哨兵错误的 error → `cli` 用 `errors.Is(err, todo.ErrNotFound)` 映射成友好提示和退出码。
- `Store` 不知道“退出码”“如何打印表格”，`cli` 不知道 JSON 如何保存，各司其职。

### 退出码约定

| 退出码 | 含义 | 例子 |
| --- | --- | --- |
| 0 | 成功（包括 `help`、幂等的 `done`） | 正常输出 |
| 1 | 运行时/业务错误 | 待办不存在、空标题、优先级无效、数据文件损坏 |
| 2 | 用法错误 | 未知命令、缺少参数、ID 不是正整数、不认识的 flag |

`cli.Run` 返回 int，`main.go` 直接 `os.Exit(code)`。在 shell 脚本/CI 中可以用 `$LASTEXITCODE`/`$?` 判断。

---

## 18.5 核心代码讲解

### 入口与可测试的 Run（internal/cli/cli.go）

```go
func Run(args []string, out, errOut io.Writer) int {
    code, err := run(args, out)
    if err != nil {
        fmt.Fprintln(errOut, "错误:", err)
        return code
    }
    return 0
}
```

- `args` 不含程序名（main 传 `os.Args[1:]`）；输出流向 `io.Writer` 注入。
- `run` 返回 `(退出码, error)`：错误消息打印到 stderr，正常输出到 stdout。这样管道重定向 stdout 时不会混入错误。

### 全局选项与子命令解析

```go
global := flag.NewFlagSet("todo", flag.ContinueOnError)
global.SetOutput(io.Discard)
file := global.String("file", "todo.json", "数据文件路径")
if err := global.Parse(args); err != nil { ... }
rest := global.Args()
if len(rest) == 0 { usage... }
cmd, cmdArgs := rest[0], rest[1:]
switch cmd {
case "add":
    fs := newFlagSet("add")
    prio := fs.String("priority", "normal", "...")
    fs.Parse(cmdArgs)
    if fs.NArg() != 1 { return 2, errors.New("用法: ...") }
    ...
}
```

要点：

- 标准库 `flag` 遇到第一个非选项参数（子命令名）就停止，所以**全局选项写在命令前面**，命令自己的选项写在命令后面。`todo -file x.json add -priority high "标题"`。
- 每个子命令用独立 `FlagSet`，使用 `ContinueOnError` 返回错误而不是 `os.Exit`；`SetOutput(io.Discard)` 禁用默认刷屏，由我们自己输出统一格式。
- `fs.NArg()`/`fs.Arg(0)` 校验位置参数个数：`add` 必须恰好一个标题（带空格的标题在 shell 里用引号括起来是一个参数）；`done/delete` 一个 ID；`list/clear` 不允许位置参数。
- `parseID` 用 `strconv.Atoi` 并检查 `<= 0`，失败返回用法错误（2）。
- `ParsePriority` 接受空串（默认）、normal、high，忽略大小写和首尾空白，其他返回业务错误（1）。

### Store 的持久化（internal/todo/store.go）

- `NewStore(path)` 创建 Store 并立即 `Load()`：文件不存在或内容为空 → 空仓库；不存在错误；JSON 损坏 → 包装成 `ErrCorrupted`（带文件路径和底层解析错误）。
- **原子保存** `Save()`：

```go
data, _ := json.MarshalIndent(s, "", "  ")
tmp, _ := os.CreateTemp(filepath.Dir(s.path), ".todo-*.tmp") // 同目录，保证 Rename 在同一文件系统内原子
tmp.Write(data); tmp.Close()
os.Rename(tmp.Name(), s.path)  // 覆盖旧文件是原子操作（Windows 上 Go 的 Rename 会替换已存在目标）
```

  如果直接 `os.WriteFile(path, ...)` 写到一半断电，原文件就会被截断损坏。先写临时文件再重命名，失败时清理临时文件，是工程上的标准做法。注意临时文件必须与目标**同目录**，跨文件系统 Rename 不原子甚至失败。

- **状态回滚**：`Add`/`Done`/`Delete`/`ClearDone` 都是先改内存再 `Save()`，如果保存失败则恢复内存修改，保证内存与磁盘一致。例如 Delete 保存失败时把被删的任务 `slices.Insert` 回原位置。

```go
func (s *Store) Done(id int) (Task, error) {
    for i := range s.Tasks {
        if s.Tasks[i].ID == id {
            if s.Tasks[i].Done { return s.Tasks[i], nil } // 幂等
            now := s.now()
            s.Tasks[i].Done = true
            s.Tasks[i].DoneAt = &now
            if err := s.Save(); err != nil {
                s.Tasks[i].Done = false // 回滚
                s.Tasks[i].DoneAt = nil
                return Task{}, err
            }
            return s.Tasks[i], nil
        }
    }
    return Task{}, fmt.Errorf("ID=%d: %w", id, ErrNotFound)
}
```

- `Save` 对 `*Store` 整体 `json.MarshalIndent`：导出字段 `NextID`/`Tasks` 被序列化，私有字段 `path`/`now` 被忽略。`s.now` 是没加 tag 的私有字段，安全。
- 写入时用 `CreateTemp` 生成隐藏临时文件，正常情况下 Rename 后不残留；测试验证目录里只有 `todo.json`。
- `List(all bool)` 返回**新的切片**快照并按优先级（高在前）再按 ID 升序稳定排序；不暴露内部切片，调用方修改结果不影响 Store。
- 错误包装用 `%w` 保留哨兵，CLI 层用 `errors.Is` 判断（第 8 章）。

### 输出格式

`printList` 用 `fmt.Fprintf(out, "%-4d %-6s %-6s %s\n", ...)` 对齐列。中文宽度在终端里可能让等宽对齐略不完美（汉字占两列），这是纯文本 CLI 的常见取舍；更好可以用 `text/tabwriter`（`tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)`）自动按列对齐。空列表时给出友好提示（`list` 与 `list -all` 不同文案）。

---

## 18.6 测试策略（internal/.../*_test.go）

| 测试文件 | 类型 | 覆盖内容 |
| --- | --- | --- |
| `store_test.go` | 单元测试 | Add 去空白/空标题/不改状态/不创建文件、List 过滤与排序、持久化往返、重启后 ID 续接、Done 幂等与 Not Found、Delete 及不复用 ID、ClearDone、损坏文件→ErrCorrupted、空文件、过期 next_id 修复、ParsePriority 表驱动 |
| `cli_test.go` | 端到端（不启动子进程） | 用 `t.TempDir()` 文件走完整 add/list/done/delete/clear 流程、输出包含预期文案、默认 list 隐藏已完成、-all 显示 [x]、表驱动的 14 种错误场景与退出码、无参数/help/-h、损坏文件时所有命令报错 |

运行：

```powershell
cd D:\xjh\golearning\05-项目实战\18-待办清单CLI
go test ./... -v
go test ./... -cover
# 当前覆盖率：cli 约 92%，todo 约 80%；剩余未覆盖的主要是 Save 失败分支（磁盘错误难以在单测复现）
```

测试技巧：

- `newTestStore(t)` 用 `t.TempDir()` 创建独立数据文件并注入固定时钟，每个测试互不干扰、可并行。
- **不测试时间真实流逝**：`fixedNow` 让 `CreatedAt` 精确等于 `2025-03-01 09:00:00 UTC`，断言不 flaky。
- 测试文件名与方法：`TestAddAndList`、`TestPersistenceRoundTrip`、`TestCorruptedFile`、`TestExitCodesAndErrors` 等，名字说明行为。
- 端到端测试直接调用 `cli.Run(args, &out, &errOut)`，捕获两个输出流和退出码，比 `exec.Command("go", "run", ".")` 快得多且不依赖构建环境。真正验证二进制还可以手工运行上面的冒烟命令。

---

## 18.7 手动运行与构建

```powershell
# 在项目目录
go run . -file "$env:TEMP\todo-demo.json" add "学习 Go"
go run . -file "$env:TEMP\todo-demo.json" list
go run . -file "$env:TEMP\todo-demo.json" done 1
go run . -file "$env:TEMP\todo-demo.json" list -all
go run . -file "$env:TEMP\todo-demo.json" delete 1
go run . -file "$env:TEMP\todo-demo.json" clear

# 构建成单个可执行文件，可重命名为 todo.exe 放到 PATH
go build -o todo.exe .

# 从教程根目录直接运行（不用 cd）
go run ./05-项目实战/18-待办清单CLI -file "$env:TEMP\todo-demo.json" list
```

不带 `-file` 时数据存在当前目录的 `todo.json`。

---

## 18.8 常见错误与排查

| 现象 | 原因 | 解决 |
| --- | --- | --- |
| `flag provided but not defined: -file` | 把全局 `-file` 写在了子命令后面（如 `todo add -file x`） | 全局选项放命令前：`todo -file x add ...` |
| `"todo" 不是有效命令` 或提示未知命令 | 标题前忘了命令，或命令拼错 | `todo add <标题>` |
| `错误: 标题不能为空` | 传了空字符串或纯空白 | 传非空标题 |
| `错误: 无效的 ID "abc"` | ID 不是正整数 | 用 `todo list` 查看 ID |
| `错误: 数据文件已损坏` | 文件被手工改坏/非本工具生成的 JSON | 修复 JSON 或换 `-file` 新路径 |
| 找不到 `go.mod` | 不在项目目录且直接 `go run .` | `cd` 到项目目录，或在根目录用 `go run ./05-项目实战/18-待办清单CLI` |
| Windows 中文乱码 | 控制台代码页 | `chcp 65001` 或 Windows Terminal |

---

## 18.9 可能的扩展练习

1. **截止日期**：`Task` 加 `DueDate string`（`YYYY-MM-DD`），`add -due 2025-12-31`，`list` 显示逾期标记。用 `time.Parse("2006-01-02", ...)` 校验（第 14 章）。
2. **修改标题/优先级**：`todo edit <id> -title ... -priority ...`。
3. **搜索**：`todo search <关键词>` 按标题子串过滤。
4. **导入导出**：`todo export out.json` / `todo import in.json`，处理 ID 冲突。
5. **更整齐的表格**：用 `text/tabwriter` 重写 `printList`。
6. **SQLite 存储**：把 Store 抽象成接口 `type Repository interface{...}`，实现内存/JSON/SQLite 多个版本，通过依赖注入切换（第 7、17 章）。
7. **命令行更好用**：接入 `cobra`/`urfave/cli` 第三方库（需联网下载依赖，本教程默认不引入）。
8. **并发安全**：如果改成服务（多个 goroutine 同时操作），给 Store 加 `sync.Mutex` 并用基准/并发测试验证（第 12 章）。

---

## 18.10 本章验收清单

- [ ] `go run . -file "$env:TEMP\todo-demo.json" add/list/done/delete/clear` 各命令正常
- [ ] `go test ./...` 全部通过、`go vet ./...` 无警告
- [ ] 覆盖率为 cli 约 92%、todo 约 80%
- [ ] 数据在重启后保留，ID 不复用，next_id 持久化
- [ ] 空标题、不存在的 ID、非法优先级、损坏 JSON、未知命令都给出清晰错误与非零退出码
- [ ] 测试数据都用临时目录，项目目录无残留 `todo.json`

### 结课自检（参考答案折叠）

1. 为什么 `Run` 要接受 `out, errOut io.Writer` 而不是直接 `fmt.Println`？
2. `Add` 保存失败时为什么要回滚内存状态？
3. `Save` 为什么先写临时文件再 `os.Rename`，临时文件为什么必须和目标文件在同一目录？
4. `Done` 对已完成的待办再次调用会怎样？为什么这样设计？
5. 如果删除 ID=2 后再新增，新任务的 ID 是多少？为什么不是 2？

<details>
<summary>参考答案</summary>

1. 为了可测试和可复用：测试可以传入 `bytes.Buffer` 捕获输出来断言具体文案，不弹到真实终端；调用方也可以把输出重定向到文件/日志/网络。直接 `fmt.Println` 写死到标准输出，无法精确断言且不可重定向。
2. `Save` 失败意味着磁盘上没有新状态；如果内存已经改了而磁盘没改，后续 `list` 显示和文件内容就不一致，重启后修改丢失。回滚保证操作要么成功（内存+磁盘都变了），要么失败后状态保持原样。
3. 直接覆盖写可能在写到一半时崩溃/断电留下截断的文件，原数据也丢了；临时文件写完整后 `Rename` 替换是原子操作。同目录保证同一文件系统/卷，重命名才能真正原子并且不会因跨设备失败。
4. 幂等返回原任务，DoneAt 保持第一次完成的时间不变，退出码 0。幂等让重复执行（脚本重试、用户误操作）不会报错也不会篡改记录。
5. 新任务 ID 是 4（如果之前共有 3 个任务且 NextID=4）。ID 永不复用，删除只删任务不减小 NextID，避免旧引用（脚本、外部记录）误解新任务。

</details>

---

**下一章** → [`19-并发任务调度器.md`](../19-并发任务调度器/19-并发任务调度器.md)

**返回目录** → [`README.md`](../../README.md)
