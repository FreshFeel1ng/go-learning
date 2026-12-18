# 第 15 章　文件 I/O 与 JSON

> 配套代码：[`main.go`](main.go)（配套资源 [`assets/motd.txt`](assets/motd.txt)）
> 运行（在本目录）：`go run .`
> 运行（在项目根目录）：`go run ./04-标准库与工程/15-文件IO与JSON`

---

## 15.1 os 包：文件与目录

### 一步式读写（最常用）

```go
err := os.WriteFile("config.json", data, 0o644) // 创建/截断并写入整个 []byte
data, err := os.ReadFile("config.json")          // 一次读入整个文件的 []byte
```

`os.ReadFile`/`os.WriteFile`（Go 1.16+）适合配置文件、JSON、中小文件。会自动打开、读写、关闭；**不能追加**（总是截断重写），大文件/逐行处理/追加用 `os.OpenFile` 或 `os.Open`。

权限位：`0o644`（所有者读写、其他只读）普通文件，`0o755` 目录/可执行，`0o600` 仅所有者可读写（密钥、token）。用 `0o` 八进制字面量，可读性好。最终权限还受 umask 影响。

### 判断错误

```go
if _, err := os.Stat("x"); errors.Is(err, os.ErrNotExist) { // 或 os.IsNotExist(err)
    // 不存在
}
if errors.Is(err, os.ErrExist) { ... }          // 已存在
if errors.Is(err, os.ErrPermission) { ... }     // 权限不足
```

`os.Stat` 返回 `FileInfo`：`Name()`, `Size()`, `Mode()`, `ModTime()`, `IsDir()`。

### 目录操作

```go
os.MkdirAll("a/b/c", 0o755) // 递归创建，已存在不报错
os.Mkdir("a", 0o755)        // 只建一层，父不存在报错，已存在报错
os.Remove("file")           // 删除文件或空目录，不存在报错
os.RemoveAll("dir")         // 递归删除整个目录树，不存在不报错（⚠️ 危险，确认路径）
os.Rename("a", "b")         // 重命名/移动（同文件系统内原子）
entries, err := os.ReadDir("dir") // 读目录项，按文件名排序
```

`os.CreateTemp(dir, "prefix-*.txt")` 创建唯一临时文件（`*` 随机替换），用完记得 `os.Remove(name)`。测试里用 `t.TempDir()` 更省心。`os.MkdirTemp` 类似。本章示例在系统临时目录下工作并 `defer os.RemoveAll` 清理。

---

## 15.2 os.File：打开、读写、关闭

```go
// 只读
f, err := os.Open("data.txt") // = OpenFile(name, O_RDONLY, 0)
if err != nil { return err }
defer f.Close()

// 创建/截断（可写）
f, err := os.Create("out.txt") // = OpenFile(name, O_RDWR|O_CREATE|O_TRUNC, 0666)

// 追加
f, err := os.OpenFile("app.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
defer f.Close()
f.WriteString("一条日志\n")
```

常用 `OpenFile` 标志（按位或）：

| 标志 | 含义 |
| --- | --- |
| `os.O_RDONLY` / `O_WRONLY` / `O_RDWR` | 只读 / 只写 / 读写（三个互斥） |
| `os.O_CREATE` | 不存在则创建 |
| `os.O_TRUNC` | 已存在则截断为 0 |
| `os.O_APPEND` | 每次写入追加到末尾 |
| `os.O_EXCL` | 与 O_CREATE 共用，文件已存在则报错（原子创建锁文件） |

`*os.File` 的方法：`Read`、`ReadAt`、`Write`、`WriteAt`、`WriteString`、`Seek`、`Stat`、`Sync`（刷盘）、`Close`、`Truncate`。

**关闭**：打开成功后立刻 `defer f.Close()`。读文件时 Close 错误一般可忽略；**写文件时 Close 可能返回缓冲写错误，应当检查**（或在 defer 里记录）。`*os.File` 的读写方法是并发安全的（内部有 poll.FD 锁）。

---

## 15.3 io.Reader / io.Writer：流式处理

Go 的 I/O 围绕两个小接口设计：

```go
type Reader interface { Read(p []byte) (n int, err error) }
type Writer interface { Write(p []byte) (n int, err error) }
```

实现了 `io.Reader` 的：`*os.File`、`strings.Reader`、`bytes.Buffer`、`bytes.Reader`、`net.Conn`、`http.Response.Body`、`bufio.Reader`、`gzip.Reader`……
实现了 `io.Writer` 的：`*os.File`、`bytes.Buffer`、`strings.Builder`、`bufio.Writer`、`http.ResponseWriter`、`hash.Hash`、`os.Stdout`……

**面向接口编程**让函数可以同时处理文件、网络、内存数据、压缩流。例如 `fmt.Fprintln(w, ...)` 可以写到任何 `io.Writer`。

### 常用工具函数

| 函数 | 作用 |
| --- | --- |
| `io.ReadAll(r)` | 读到 EOF，返回全部字节（大输入用 LimitReader 保护） |
| `io.Copy(dst, src)` | 流式复制直到 EOF，返回字节数；内部 32KB 缓冲，大文件不占内存 |
| `io.CopyN(dst, src, n)` | 最多复制 n 字节 |
| `io.LimitReader(r, n)` | 只暴露前 n 字节，防超大请求/文件撑爆内存 |
| `io.MultiReader(rs...)` | 串联多个 Reader 像一个 |
| `io.MultiWriter(ws...)` | 一次写入广播到多个 Writer |
| `io.TeeReader(r, w)` | 读 r 的同时把读到的写到 w（镜像/计算哈希） |
| `io.Discard` | 丢弃一切写入的 Writer（基准测试/忽略输出） |
| `io.EOF` | 读到结尾的哨兵错误，`errors.Is(err, io.EOF)` |

`io.ReadAll` 应配合限制：

```go
limited := io.LimitReader(resp.Body, 1<<20) // 最多读 1MB
body, err := io.ReadAll(limited)
```

### 写文件 / 读文件的几个封装

```go
// 把 Reader 保存成文件
src, _ := os.Open("a.bin"); defer src.Close()
dst, _ := os.Create("b.bin"); defer dst.Close()
_, err := io.Copy(dst, src)

// 用 Reader 提供字符串数据
r := strings.NewReader("hello")
```

---

## 15.4 bufio：带缓冲的读写

### 逐行读：bufio.Scanner

```go
f, _ := os.Open("access.log"); defer f.Close()
sc := bufio.NewScanner(f)
for sc.Scan() {               // 有下一“行”返回 true；到 EOF 或出错返回 false
    line := sc.Text()         // 不含行尾 \r\n / \n
    process(line)
}
if err := sc.Err(); err != nil { // 必须检查：可能是 IO 错误或行太长
    return err
}
```

- 默认分割函数 `bufio.ScanLines`（按行），还有 `ScanWords`、`ScanRunes`、`ScanBytes`；也可以传自定义 `SplitFunc`（示例按逗号分割）。
- **默认单行上限 64KB**，超长行 Scan 返回 false 且 `Err() == bufio.ErrTooLong`。调大：`sc.Buffer(make([]byte, 64*1024), 1<<20)`（初始、最大）；仍可能超长则改用 `bufio.Reader.ReadString('\n')`。
- Scanner 不是并发安全的，一次只在一个 goroutine 用。

### bufio.Reader：更灵活的读取

```go
r := bufio.NewReader(f)
line, err := r.ReadString('\n')   // 读到分隔符（含），最后一行可能无分隔符+io.EOF
line, err := r.ReadBytes('\n')    // []byte 版
isPrefix, err := r.ReadLine()     // 不含行尾，超长行时 isPrefix=true
peek, err := r.Peek(4)            // 预看但不消费
_, _ = r.Discard(4)               // 跳过字节
```

`ReadString` 在读到 EOF 且没有剩余数据时返回 `io.EOF`；循环里用 `for { line, err := r.ReadString('\n'); if err != nil { if err == io.EOF ... } }` 或简单地在有数据时先处理再判断 EOF。绑定编码时用 `r.ReadRune()`。

### bufio.Writer：批量写

```go
f, _ := os.Create("out.txt"); defer f.Close()
bw := bufio.NewWriter(f)
fmt.Fprintf(bw, "id=%d\n", 1)
bw.WriteString("hello\n")
if err := bw.Flush(); err != nil { ... } // ⚠️ 不 Flush 数据还在内存里，可能丢失
```

- 默认 4KB 缓冲，攒满了才调用底层 `Write`，大幅减少系统调用。**忘记 Flush 是经典 bug**。
- `bw.Buffered()` 当前缓冲字节数；`bw.Available()` 剩余容量；`bw.Flush()` 把缓冲刷到底层。
- 包装了 `bufio.Writer` 时，写入错误**会保留到 Flush 时返回**；所以不仅要检查 Flush，而 defer 的关闭顺序也要让 Flush 在 Close 之前（或先 Flush 再 Close）。

---

## 15.5 path/filepath：路径操作

文件系统路径用 `path/filepath`（尊重操作系统的分隔符）；URL/import 路径用 `path`（永远是 `/`）。

```go
filepath.Join("dir", "sub", "a.txt") // 跨平台拼接并 Clean
filepath.Base("/a/b/c.txt")          // "c.txt"
filepath.Dir("/a/b/c.txt")           // "/a/b"
filepath.Ext("main.go")              // ".go"（含点；多个点只取最后一个）
filepath.Clean("a/b/../c/./d")       // "a/c/d"
filepath.IsAbs(p)                    // 是否绝对路径
filepath.Rel("/a/b", "/a/b/c/d")     // "c/d"
filepath.ToSlash(p) / FromSlash(p)   // 分隔符转换（展示统一用 /）
filepath.Split(p)                    // 目录(含尾分隔符) + 文件名
filepath.Match("*.go", "main.go")    // 单层通配符匹配
filepath.Glob(filepath.Join(dir, "*.go")) // 按通配符找文件
filepath.Abs(".")                    // 转绝对路径
```

注意 Windows 上 `/` 和 `\` 都能被系统接受，但比较/显示路径时建议 `filepath.ToSlash` 或直接用 `filepath.Clean` 后比较。用户输入的相对路径用 `filepath.Join` 拼接；处理网络/跨平台数据时别手写 `dir + "/" + name`（用 `filepath.Join`）。

### 遍历目录树：WalkDir

```go
err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
    if err != nil { return err }         // 访问 path 失败时 err 非 nil
    if d.IsDir() && d.Name() == ".git" { return fs.SkipDir } // 剪掉某个目录
    if !d.IsDir() && strings.HasSuffix(d.Name(), ".go") {
        fmt.Println(path)
    }
    return nil // 返回 nil 继续；返回 fs.SkipDir 跳过目录；返回其他 error 停止
})
```

老代码用 `filepath.Walk`（`FileInfo`）；`WalkDir` 更高效，不要求每项 lstat。需要 Go 1.23+ 的 `fs.WalkDir(os.DirFS(root), ...)` 可以限定根防止路径逃逸。

### ⚠️ 路径穿越风险

如果用户提供文件名拼接进路径（`filepath.Join(uploadDir, userFile)`），用户可能传 `../../etc/passwd`。防护：`clean := filepath.Clean(filepath.Join(base, name))` 然后检查 `strings.HasPrefix(clean, base+sep)`，或用 `os.Root`（Go 1.24+）限制文件访问在目录内。

---

## 15.6 embed：把静态资源编译进二进制

```go
import _ "embed"

//go:embed hello.txt
var hello string        // 也可以是 []byte

//go:embed templates/*.html
var templateFS embed.FS // 嵌入目录/通配符需要 embed.FS

data, err := templateFS.ReadFile("templates/index.html")
```

- `//go:embed` 是编译指令（注释形式），后面紧跟变量声明，**中间不能有空行**。字符串/字节变量需 `import "embed"`（用 `_` 或直接 import "embed" 后用于 FS）。
- 只能嵌入当前包目录及其子目录的文件，不能用 `..`；不能嵌入以 `.` 或 `_` 开头的文件（除非模式显式匹配如 `all:assets`）。
- 适合模板、前端静态资源、SQL 迁移脚本、默认配置。让程序成为真正的单文件可执行。
- 运行时资源修改不需要改代码的场景（用户上传）不适合 embed。

---

## 15.7 encoding/json：序列化与反序列化

### Marshal / Unmarshal

```go
type User struct {
    ID    int    `json:"id"`
    Name  string `json:"name"`
    Email string `json:"email,omitempty"`
    Admin bool   `json:"admin"`
    Tags  []string `json:"tags"`
    Password string `json:"-"`
}
u := User{ID: 1, Name: "小明", Tags: []string{"go"}}
data, err := json.Marshal(u)          // struct → JSON 字节
err = json.Unmarshal(data, &u)         // JSON 字节 → struct（传指针！）
```

- **只有导出字段（大写开头）会被 JSON 读写**；小写字段被忽略。
- `Unmarshal` 第二个参数必须传指针，否则报 `json: Unmarshal(non-pointer User)`。
- `Marshal` 返回 `([]byte, error)`，只有不支持的类型（chan、func、循环引用）或自定义 Marshal 出错时才返回 error；`MarshalIndent(v, "", "  ")` 生成带缩进的美观 JSON。
- 反序列化时未知字段默认忽略（向前兼容）；`json.Decoder.DisallowUnknownFields()` 可以严格拒绝。
- 反序列化到已有结构体：只覆盖 JSON 中出现的字段，其他保留原值；`null` 对基本类型没效果（保留原值？对指针/slice/map 置 nil），数组/对象会清空重建。

### struct tag 选项

| tag | 含义 |
| --- | --- |
| `json:"name"` | 自定义键名 |
| `json:"-"` | 永远忽略该字段 |
| `json:"-"`  vs `json:"-,"` | 前者忽略；后者键名是 `-` |
| `json:"name,omitempty"` | 零值省略：false、0、""、nil slice/map/pointer、空数组/对象等 |
| `json:"score,string"` | 数字/布尔值编码为 JSON 字符串 `"95"`，解码也接受字符串形式的数字 |
| `json:",omitempty"` | 不重命名，只加选项 |
| 无 tag | 键名与字段名相同（区分大小写输出；解码大小写不敏感匹配） |

`omitempty` 不区分“没设置”和“设置为零值”，Go 1.24+ 提供了 `omitzero` 来按 `IsZero()` 判断（了解）。

### 数据类型映射

| Go | JSON |
| --- | --- |
| bool | true/false |
| int/uint 系列 | number |
| float32/64 | number（NaN/Inf 会 Marshal 错误） |
| string | string |
| []byte | base64 编码的字符串 |
| slice/array | array；nil slice → `null` |
| map[string]T | object（键必须字符串或 text.Marshaler） |
| struct | object |
| pointer | 指向的值，nil → `null` |
| interface any | 按动态类型 |
| `time.Time` | RFC3339 字符串（如 `"2025-01-02T03:04:05Z"`） |
| `time.Duration` | 默认是纳秒整数！通常用自定义类型转成 `"1h30m"` 字符串 |

### 数字精度：都知道的坑

JSON 数字解码到 `any`（`map[string]any`）时一律变成 **float64**。超过 2^53 的整数（雪花 ID、大金额、时间戳纳秒）会丢精度：

```go
var m map[string]any
json.Unmarshal([]byte(`{"id":9007199254740993}`), &m)
m["id"]                          // float64(9007199254740992) ← 丢了精度！

// 解决一：解码到有类型的结构体（ID int64）
// 解决二：Decoder.UseNumber() → 数字为 json.Number（string 底层），之后 .Int64()/.Float64()/.String()
dec := json.NewDecoder(r)
dec.UseNumber()
// 解决三：编码大整数为字符串（json:",string" 或 string 字段）
```

### 错误类型

- `*json.SyntaxError`：JSON 格式错误（缺引号括号、非法字面量），有 `Offset`。
- `*json.UnmarshalTypeError`：类型不匹配（把 `"abc"` 解码进 int），有 `Field`、`Type`、`Value`。
- `*json.InvalidUnmarshalError`：目标参数非法（nil 或非指针）。
- 用 `errors.As` 取出详细信息反馈给调用方。

### Encoder / Decoder：流式

```go
enc := json.NewEncoder(w)        // 写到 io.Writer，Encode 自动追加换行
enc.SetIndent("", "  ")          // 可选
enc.SetEscapeHTML(false)         // 可选：默认 < > & 会被转义成 \u003c 等
err := enc.Encode(v)

dec := json.NewDecoder(r)        // 从 io.Reader 读，可连续 Decode 多个 JSON 值
err := dec.Decode(&v)            // 读完返回 io.EOF
dec.DisallowUnknownFields()
dec.UseNumber()
```

**HTTP API 里推荐 `json.NewEncoder(w).Encode(v)`**（直接流式写响应，不用先分配整块字节）；解码请求体用 `json.NewDecoder(r.Body).Decode(&req)`。连续 `Encode` 出来的就是 NDJSON（每行一个 JSON 对象），日志管道、大数据交换常用，`for { Decode; if EOF break }` 读取。

### 自定义序列化

实现两个接口即可控制某个类型的 JSON 表现：

```go
func (s Status) MarshalJSON() ([]byte, error)       // 编码
func (s *Status) UnmarshalJSON(data []byte) error   // 解码
```

必须返回**合法的 JSON**（通常在里面 `json.Marshal` 一个替代值）；`UnmarshalJSON` 的接收者通常是指针以修改值。`UnmarshalJSON` 里不要直接递归调用 `json.Unmarshal(data, s)` 否则无限递归（应该用别名类型 `type alias Status` 或先转成 `string` 等）。用于枚举输出成字符串、时间格式自定义、敏感字段加密、兼容老格式。

---

## 15.8 JSON 实战建议

| 场景 | 建议 |
| --- | --- |
| 写 HTTP JSON 响应 | 先设 `Content-Type: application/json`，再 `json.NewEncoder(w).Encode(v)` |
| 读请求体 | `json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req)`，限制大小 |
| 敏感字段 | `json:"-"` 不输出；但注意前端传回的字段也可能被解码进来，需单独 DTO |
| nil 切片序列化 | 输出 `null`；要输出 `[]` 初始化空切片或自定义 |
| 数字精度 | 大整数用 int64/string，不要经 `any` 变成 float64 |
| 字段命名 | JSON 习惯 lowerCamelCase 或 snake_case，用 tag 映射 |
| 未知字段 | 一般忽略以向后兼容；严格 API 用 DisallowUnknownFields |
| 空对象 | `json.Marshal(struct{}{})` → `{}` |

---

## 15.9 常见坑

| 坑 | 说明 |
| --- | --- |
| `json.Unmarshal(data, u)` 传值 | 报错 non-pointer；必须 `&u` |
| 字段小写 | JSON 里看不到该字段；导出+tag |
| 数字变成 float64 | 精度丢失；UseNumber 或结构体 int64 |
| bufio.Writer 忘 Flush | 数据丢失 |
| Scanner 默认 64KB 行限制 | 超长行报 ErrTooLong，调 Buffer |
| 忘 `defer f.Close()` 或 Close 不检查 | 句柄泄漏/写丢失 |
| `os.RemoveAll("")` 或错误路径 | 可能删错目录，先校验绝对路径 |
| 把用户路径直接 Join | 路径穿越 `../`；校验前缀/用 os.Root |
| `[]byte` 转 string 后再当二进制 | base64 是 JSON 默认，不要双重编码 |
| time.Duration 直接 JSON | 是纳秒整数，定义自定义类型或转字符串 |

---

## 15.10 本章速记

```go
os.ReadFile / os.WriteFile(name, data, 0o644)
os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
errors.Is(err, os.ErrNotExist)；os.IsNotExist(err)
io.ReadAll / io.Copy / io.LimitReader / io.MultiWriter / io.TeeReader
bufio.NewScanner：Scan/Text/Err；默认 64KB 行长；Buffer 调大
bufio.NewWriter：写完必须 Flush；bw.Buffered()
filepath.Join/Base/Dir/Ext/Clean/Rel/Glob/WalkDir/ToSlash
//go:embed + embed.FS：把静态资源打进二进制
json.Marshal/Unmarshal(&v)；tag：json:"name,omitempty"、"-"、,string
只导出字段；数字到 any 变 float64 → UseNumber
Decoder/Encoder 流式；DisallowUnknownFields；自定义 MarshalJSON
```

---

## 15.11 练习

1. 写函数 `countLines(path string) (int, error)` 用 `bufio.Scanner` 统计文件行数，正确处理空文件和末尾无换行的文件。
2. 写函数 `copyFile(src, dst string) (int64, error)` 用 `io.Copy` 复制文件，保留基本错误处理与关闭顺序。
3. 定义 `type Order struct { ID string `json:"id"`; Items []Item `json:"items"`; Total int64 `json:"totalCents"` }`，写出编码/解码示例，并说明 `totalCents` 用整数分的原因。
4. 一个大整数 ID `"id": 1234567890123456789` 解码进 `map[string]any` 会出现什么问题？如何避免？
5. 解释下面的代码为什么可能导致数据丢失：
   ```go
   w := bufio.NewWriter(f)
   defer f.Close()
   w.WriteString("data")
   ```
6. 写一个 `safeJoin(base, userPath string) (string, error)` 防止路径穿越，当结果不在 base 内时返回错误。

<details>
<summary>参考答案</summary>

```go
// 1
func countLines(path string) (int, error) {
    f, err := os.Open(path)
    if err != nil { return 0, err }
    defer f.Close()
    sc := bufio.NewScanner(f)
    n := 0
    for sc.Scan() { n++ }
    if err := sc.Err(); err != nil { return n, err }
    return n, nil
}
// 空文件 0 行；"a\nb\n" 2 行；"a\nb"（末尾无换行）也是 2 行（ScanLines 会返回最后一段）。

// 2
func copyFile(src, dst string) (int64, error) {
    in, err := os.Open(src)
    if err != nil { return 0, err }
    defer in.Close()
    out, err := os.Create(dst)
    if err != nil { return 0, err }
    n, err := io.Copy(out, in)
    if cerr := out.Close(); err == nil { err = cerr } // 写文件 Close 错误要检查
    return n, err
}

// 3
type Item struct { SKU string `json:"sku"`; Qty int `json:"qty"` }
type Order struct {
    ID    string `json:"id"`
    Items []Item `json:"items"`
    Total int64  `json:"totalCents"`
}
o := Order{ID: "A1", Items: []Item{{SKU: "pen", Qty: 2}}, Total: 500}
raw, err := json.Marshal(o)          // {"id":"A1","items":[{"sku":"pen","qty":2}],"totalCents":500}
var back Order
err = json.Unmarshal(raw, &back)
// 金额用整数“分”：float64 无法精确表示 0.1 等小数，累加有误差；整数计算精确。
// JSON 数字对 int64 的编解码是精确的（只要 Go 侧用 int64 而非 any）。

// 4
// float64 只有 53 位有效整数精度，1234567890123456789 会被舍入成 ~1.2345678901234568e18，失真。
// 方法：结构体字段用 int64/string；map 解码用 Decoder.UseNumber() 再 Int64()；或 API 层面 ID 就用字符串。

// 5
// defer f.Close() 在函数返回时先于 w 的 Flush（w 是 bufio.Writer，没有 defer Flush），
// "data" 还在缓冲里，文件被关闭时没有写入。（Close 底层 *os.File 不会替你刷 bufio.Writer 的缓冲。）
// 正确：defer 中先 w.Flush() 再 f.Close()，或 defer func(){ w.Flush(); f.Close() }()，并检查 Flush 的 error。

// 6
func safeJoin(base, userPath string) (string, error) {
    absBase, err := filepath.Abs(base)
    if err != nil { return "", err }
    clean := filepath.Clean(filepath.Join(absBase, userPath))
    if clean != absBase && !strings.HasPrefix(clean, absBase+string(filepath.Separator)) {
        return "", errors.New("非法路径")
    }
    return clean, nil
}
```

</details>

---

**下一章** → [`16-HTTP编程.md`](../16-HTTP编程/16-HTTP编程.md)
