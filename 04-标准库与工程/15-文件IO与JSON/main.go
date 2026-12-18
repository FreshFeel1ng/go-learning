// 第 15 章配套代码：文件 I/O 与 JSON
// 运行（在本目录）：go run .
package main

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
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

// 嵌入静态文件：//go:embed 只能嵌入包目录内的文件；需要 import _ "embed" 才能使用字符串/字节变量。
//
//go:embed assets/motd.txt
var motd string

// 嵌入整个目录到 embed.FS
//
//go:embed assets
var assetsFS embed.FS

// ─────────────────────────────────────────────
// JSON 结构体

type Address struct {
	City string `json:"city"`
	Zip  string `json:"zip,omitempty"`
}

type User struct {
	ID        int            `json:"id"`
	Name      string         `json:"name"`
	Email     string         `json:"email,omitempty"` // 空字符串时省略
	Age       int            `json:"age"`
	Admin     bool           `json:"admin"`
	Tags      []string       `json:"tags"`
	Address   Address        `json:"address"`
	Meta      map[string]any `json:"meta,omitempty"`
	Password  string         `json:"-"`            // 永不序列化/反序列化
	Score     int            `json:"score,string"` // 编码成字符串 "95"
	CreatedAt time.Time      `json:"createdAt"`    // 默认 RFC3339 格式
	internal  string         // 未导出字段：encoding/json 直接忽略
}

// 自定义 MarshalJSON：把 Status 编码成 HTTP 状态描述而不是数字
type Status int

const (
	StatusActive Status = iota + 1
	StatusBanned
)

func (s Status) MarshalJSON() ([]byte, error) {
	switch s {
	case StatusActive:
		return json.Marshal("active")
	case StatusBanned:
		return json.Marshal("banned")
	}
	return nil, fmt.Errorf("未知状态 %d", int(s))
}

func (s *Status) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	switch text {
	case "active":
		*s = StatusActive
	case "banned":
		*s = StatusBanned
	default:
		return fmt.Errorf("无效状态 %q", text)
	}
	return nil
}

type Account struct {
	Username string `json:"username"`
	Status   Status `json:"status"`
}

// ─────────────────────────────────────────────
// 流式 JSON 编解码

type LogEntry struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

func main() {
	fmt.Println("=== 第 15 章：文件 I/O 与 JSON ===")

	// 用临时目录做所有文件操作，结束时清理干净；不在项目目录留下垃圾文件
	tmpDir, err := os.MkdirTemp("", "golearning-ch15-*")
	if err != nil {
		fmt.Println("创建临时目录失败:", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmpDir)
	defer fmt.Println("  临时目录已清理")

	// ─────────────────────────────────────────────
	section("1. os.ReadFile / os.WriteFile：最常用的一步式读写")
	textPath := filepath.Join(tmpDir, "hello.txt")
	err = os.WriteFile(textPath, []byte("你好，Go\n第二行\n"), 0o644)
	check("WriteFile 成功", err == nil, true)
	data, err := os.ReadFile(textPath)
	check("ReadFile 读回内容", err == nil && string(data) == "你好，Go\n第二行\n", true)

	info, err := os.Stat(textPath)
	check("os.Stat 文件信息", []any{err == nil, info.IsDir(), info.Name(), info.Size() > 0}, []any{true, false, "hello.txt", true})
	_, err = os.ReadFile(filepath.Join(tmpDir, "不存在.txt"))
	check("读取不存在的文件返回错误", err != nil, true)
	check("可以用 errors.Is(err, os.ErrNotExist) 或 os.IsNotExist 判断", os.IsNotExist(err) || errors.Is(err, os.ErrNotExist), true)

	// 权限：目录 0755，普通文件 0644；0o 前缀是 Go 1.13+ 的八进制字面量
	subDir := filepath.Join(tmpDir, "data")
	check("MkdirAll 递归创建目录", os.MkdirAll(subDir, 0o755), nil)
	check("目录存在且 IsDir", func() bool { i, e := os.Stat(subDir); return e == nil && i.IsDir() }(), true)
	check("path/filepath.Join 跨平台拼接", filepath.Join(subDir, "a", "b.txt") == subDir+string(os.PathSeparator)+"a"+string(os.PathSeparator)+"b.txt", true)

	// ─────────────────────────────────────────────
	section("2. os.Open / os.Create / os.OpenFile 与 defer Close")
	filePath := filepath.Join(tmpDir, "manual.txt")
	f, err := os.Create(filePath) // 创建或截断，写权限
	check("os.Create 成功", err == nil, true)
	_, err = f.WriteString("通过 *os.File 写入\n")
	check("WriteString 无错误", err == nil, true)
	_, err = f.WriteString("第二行\n")
	check("继续写入", err == nil, true)
	err = f.Close() // 写文件时 Close 错误也要检查（数据可能还在缓冲）
	check("Close 无错误", err == nil, true)

	// os.Open 只读打开；文件权限不足等会返回错误
	rf, err := os.Open(filePath)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	defer rf.Close() // 错误处理的返回可以忽略 Close 读文件的错误，但写文件建议显式检查

	// 读取小块：io.ReadAll 一次读完
	all, err := io.ReadAll(rf)
	check("io.ReadAll 读取整个文件", string(all), "通过 *os.File 写入\n第二行\n")

	// OpenFile 精细控制标志与权限：O_CREATE 不存在才创建，O_APPEND 追加，O_WRONLY 只写，O_TRUNC 截断
	appendPath := filepath.Join(tmpDir, "log.txt")
	af, err := os.OpenFile(appendPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		panic(err)
	}
	for i := 1; i <= 3; i++ {
		fmt.Fprintf(af, "第 %d 条日志\n", i)
	}
	af.Close()
	again, _ := os.OpenFile(appendPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	fmt.Fprintln(again, "追加的一条")
	again.Close()
	content, _ := os.ReadFile(appendPath)
	check("O_APPEND 多次写入累积", strings.Count(string(content), "\n"), 4)

	// ─────────────────────────────────────────────
	section("3. bufio.Scanner 逐行读取 与 bufio.Writer")
	// Scanner 按行分割（默认 ScanLines），适合日志/CSV/大文件逐行处理
	sc := bufio.NewScanner(strings.NewReader("第一行\n第二行\n第三行"))
	lines := []string{}
	for sc.Scan() { // 每次调用推进到下一行，返回是否还有
		lines = append(lines, sc.Text()) // Text 不含换行符
	}
	check("Scanner 逐行读取", lines, []string{"第一行", "第二行", "第三行"})
	check("Scan 结束后检查 Err()", sc.Err() == nil, true)

	// 默认单行最大 64KB；超长行需要调大 Buffer 或用 bufio.Reader
	big := strings.Repeat("x", 70*1024)
	scBig := bufio.NewScanner(strings.NewReader(big))
	scBig.Buffer(make([]byte, 0, 1024), 128*1024) // 最大 128KB
	count := 0
	for scBig.Scan() {
		count++
	}
	check("调整 Scanner 缓冲区后可读超长行", []any{scBig.Err() == nil, count}, []any{true, 1})

	// 自定义分割函数：按逗号分
	scWords := bufio.NewScanner(strings.NewReader("a,b,c"))
	scWords.Split(func(data []byte, atEOF bool) (advance int, token []byte, err error) {
		if i := bytes.IndexByte(data, ','); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	words := []string{}
	for scWords.Scan() {
		words = append(words, scWords.Text())
	}
	check("Scanner 自定义分割函数", words, []string{"a", "b", "c"})

	// bufio.Writer：攒够缓冲再一次性写出，减少系统调用；必须 Flush
	bufPath := filepath.Join(tmpDir, "buffered.txt")
	bf, _ := os.Create(bufPath)
	bw := bufio.NewWriter(bf)
	for i := 0; i < 3; i++ {
		fmt.Fprintf(bw, "line %d\n", i)
	}
	// 此时数据还在 bufio 的缓冲区里，文件可能还是空的
	check("Flush 之前 Buffered 记录了缓冲字节", bw.Buffered() > 0, true)
	err = bw.Flush()
	check("Flush 无错误", err == nil, true)
	bf.Close()
	written, _ := os.ReadFile(bufPath)
	check("Flush 之后内容才完整落到文件", string(written), "line 0\nline 1\nline 2\n")

	// bufio.Reader 读取（ReadString / ReadBytes / ReadLine / Peek）
	br := bufio.NewReader(strings.NewReader("hello\nworld\n"))
	line1, err := br.ReadString('\n')
	check("bufio.Reader.ReadString", []any{line1, err == nil}, []any{"hello\n", true})
	peek, _ := br.Peek(3)
	check("Peek 偷看接下来的字节但不消费", string(peek), "wor")
	rest, _ := io.ReadAll(br)
	check("剩余内容", string(rest), "world\n")
	// 连续 ReadString 到最后一行没有 \n 之外的内容时会返回 io.EOF，需处理

	// ─────────────────────────────────────────────
	section("4. io.Reader / io.Writer 与 io.Copy")
	// strings.Reader 实现了 io.Reader；bytes.Buffer 同时实现 Reader 和 Writer；os.File 也实现
	var buf bytes.Buffer
	src := strings.NewReader("从 Reader 拷贝到 Writer")
	n, err := io.Copy(&buf, src) // 读尽 src 写到 buf，流式复制不整块加载到内存
	check("io.Copy 返回拷贝字节数", []any{n, err == nil, buf.String()}, []any{int64(len("从 Reader 拷贝到 Writer")), true, "从 Reader 拷贝到 Writer"})

	// io.LimitReader：只读前 n 字节，防止超大输入撑爆内存
	limited, _ := io.ReadAll(io.LimitReader(strings.NewReader("0123456789"), 4))
	check("io.LimitReader 截断读取", string(limited), "0123")

	// io.MultiWriter：同时写到多个目的地（Tee）
	var w1, w2 bytes.Buffer
	tee := io.MultiWriter(&w1, &w2)
	tee.Write([]byte("广播"))
	check("MultiWriter 一处写入多处输出", []string{w1.String(), w2.String()}, []string{"广播", "广播"})
	// io.TeeReader：读源的同时把读到的内容复制到第二个 Writer
	var mirror bytes.Buffer
	read, _ := io.ReadAll(io.TeeReader(strings.NewReader("tee"), &mirror))
	check("TeeReader 读的同时镜像一份", []any{string(read), mirror.String()}, []any{"tee", "tee"})

	// 复制文件：io.Copy 到创建的目标文件
	dstPath := filepath.Join(tmpDir, "copy.txt")
	dst, _ := os.Create(dstPath)
	srcFile, _ := os.Open(filePath)
	_, err = io.Copy(dst, srcFile) // 也可以 io.Copy 后 srcFile 读到了 EOF
	dst.Close()
	srcFile.Close()
	copied, _ := os.ReadFile(dstPath)
	check("io.Copy 复制文件", string(copied), "通过 *os.File 写入\n第二行\n")

	// ─────────────────────────────────────────────
	section("5. filepath 路径处理与遍历")
	sep := string(filepath.Separator) // Windows 是 \，Linux/macOS 是 /
	check("Base", filepath.Base("/a/b/c.txt"), "c.txt")
	check("Dir", filepath.Dir("/a/b/c.txt"), sep+"a"+sep+"b")
	check("Ext 带点", []string{filepath.Ext("main.go"), filepath.Ext("archive.tar.gz"), filepath.Ext("README")}, []string{".go", ".gz", ""})
	check("Clean 规范化", filepath.Clean("a/b/../c/./d"), "a"+sep+"c"+sep+"d")
	check("IsAbs", filepath.IsAbs(filepath.Join(tmpDir, "x")) || filepath.IsAbs("/a"), true)
	check("Split 文件名与扩展名前", func() []string { d, f := filepath.Split("/a/b/c.txt"); return []string{d, f} }(), []string{"/a/b/", "c.txt"})

	// filepath.WalkDir 遍历目录树
	walkRoot := filepath.Join(tmpDir, "tree")
	os.MkdirAll(filepath.Join(walkRoot, "sub", "deep"), 0o755)
	os.WriteFile(filepath.Join(walkRoot, "a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(walkRoot, "sub", "b.go"), []byte("b"), 0o644)
	os.WriteFile(filepath.Join(walkRoot, "sub", "deep", "c.txt"), []byte("c"), 0o644)
	found := []string{}
	filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(walkRoot, path)
			found = append(found, filepath.ToSlash(rel)) // 统一成正斜杠方便比较
		}
		return nil
	})
	check("WalkDir 递归列出所有文件", found, []string{"a.txt", "sub/b.go", "sub/deep/c.txt"})

	// 只匹配某扩展名：filepath.Glob 或 WalkDir 内过滤
	txts := []string{}
	filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".txt") {
			rel, _ := filepath.Rel(walkRoot, path)
			txts = append(txts, filepath.ToSlash(rel))
		}
		return nil
	})
	check("WalkDir 过滤扩展名", txts, []string{"a.txt", "sub/deep/c.txt"})
	matches, _ := filepath.Glob(filepath.Join(walkRoot, "sub", "*.go"))
	check("Glob 匹配通配符", len(matches), 1)

	// os.DirFS + fs.WalkDir 也能遍历，临时文件用 os.CreateTemp
	tmpFile, _ := os.CreateTemp("", "golearning-*.txt") // 模式中 * 会被随机替换
	tmpName := tmpFile.Name()
	_, _ = tmpFile.WriteString("temp")
	tmpFile.Close()
	_, statErr := os.Stat(tmpName)
	os.Remove(tmpName) // 自己创建的临时文件自己清理
	check("CreateTemp 后 Remove", []any{statErr == nil, fileExists(tmpName)}, []any{true, false})

	// ─────────────────────────────────────────────
	section("6. embed 嵌入静态资源")
	check("嵌入单个文本文件", strings.TrimSpace(motd), "欢迎学习 Go 标准库")
	embedded, err := assetsFS.ReadFile("assets/motd.txt")
	check("embed.FS 读取", []any{err == nil, strings.Contains(string(embedded), "Go")}, []any{true, true})
	entries, _ := assetsFS.ReadDir("assets")
	check("embed.FS 列目录", len(entries) >= 1, true)
	// embed 让静态资源编译进二进制，部署时单个可执行文件即可，不需要带着资源目录。

	// ─────────────────────────────────────────────
	section("7. JSON 序列化")
	user := User{
		ID: 1, Name: "小明", Age: 18, Admin: false, Score: 95,
		Tags:      []string{"go", "backend"},
		Address:   Address{City: "北京"}, // Zip 空被 omitempty 省略
		Meta:      map[string]any{"level": 3, "vip": true},
		Password:  "secret", // json:"-" 不输出
		CreatedAt: time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
		internal:  "不可见",
	}
	raw, err := json.Marshal(user)
	check("Marshal 无错误", err == nil, true)
	fmt.Println("  JSON:", string(raw))
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		panic(err)
	}
	check("基本字段编码", []any{obj["id"], obj["name"], obj["age"], obj["admin"]}, []any{float64(1), "小明", float64(18), false})
	check("omitempty 空 Email 不出现", func() bool { _, ok := obj["email"]; return ok }(), false)
	_, hasPassword := obj["password"]
	check("json:\"-\" 字段不出现（键名小写也不存在）", hasPassword, false)
	_, hasPasswordUpper := obj["Password"]
	check("json:\"-\" 也不会出现原始字段名", hasPasswordUpper, false)
	_, hasInternal := obj["internal"]
	check("未导出字段不出现", hasInternal, false)
	check("score,string 编码为字符串", obj["score"], "95")
	check("time.Time 默认 RFC3339 字符串", obj["createdAt"], "2025-01-02T03:04:05Z")
	addr := obj["address"].(map[string]any)
	_, hasZip := addr["zip"]
	check("嵌套结构体 + omitempty", []any{addr["city"], hasZip}, []any{"北京", false})

	// MarshalIndent：带缩进的易读 JSON（用于输出给人看/调试，传输通常用紧凑型）
	pretty, _ := json.MarshalIndent(user, "", "  ")
	check("MarshalIndent 含换行缩进", strings.Contains(string(pretty), "\n  \"id\":"), true)

	// ─────────────────────────────────────────────
	section("8. JSON 反序列化")
	input := `{"id":2,"name":"小红","age":20,"admin":true,"tags":["go","sql"],"address":{"city":"上海","zip":"200000"},"unknownField":"会被忽略"}`
	var u2 User
	err = json.Unmarshal([]byte(input), &u2)
	check("Unmarshal 无错误", err == nil, true)
	fmt.Printf("  反序列化结果: %+v\n", u2)
	check("字段还原", []any{u2.ID, u2.Name, u2.Age, u2.Admin}, []any{2, "小红", 20, true})
	check("切片字段还原", u2.Tags, []string{"go", "sql"})
	check("嵌套结构体还原", u2.Address, Address{City: "上海", Zip: "200000"})
	check("未知字段默认被忽略", err == nil, true)

	// 反序列化进 map[string]any：数字默认是 float64！大整数会丢精度
	var generic map[string]any
	json.Unmarshal([]byte(`{"id":9007199254740993}`), &generic)
	bigID, isFloat := generic["id"].(float64)
	fmt.Println("  大整数默认解码:", bigID, isFloat)
	_ = bigID

	// 用 Decoder.UseNumber 保留数字原文为 json.Number
	dec := json.NewDecoder(strings.NewReader(`{"id":9007199254740993}`))
	dec.UseNumber()
	var withNumber map[string]any
	dec.Decode(&withNumber)
	check("UseNumber 保留大整数为 json.Number", withNumber["id"].(json.Number).String(), "9007199254740993")
	// 或直接解码到有类型的结构体 int64 字段，避免 float64

	// DisallowUnknownFields 拒绝未知字段，适合严格 API
	strict := json.NewDecoder(strings.NewReader(`{"id":1,"name":"a","unknown":true}`))
	strict.DisallowUnknownFields()
	var strictUser User
	err = strict.Decode(&strictUser)
	check("DisallowUnknownFields 未知字段报错", err != nil && strings.Contains(err.Error(), "unknown"), true)
	fmt.Println("  严格模式错误:", err)

	// 解析错误：类型不匹配 / 语法错误
	err = json.Unmarshal([]byte(`{"id":"not-a-number"}`), &u2)
	check("类型不匹配返回 *json.UnmarshalTypeError", err != nil, true)
	var typeErr *json.UnmarshalTypeError
	check("可用 errors.As 取出具体错误类型", errors.As(err, &typeErr), true)
	if typeErr != nil {
		fmt.Println("  类型错误字段:", typeErr.Field, "期望:", typeErr.Type)
	}
	err = json.Unmarshal([]byte(`{"id":1`), &u2)
	check("语法错误返回 *json.SyntaxError", err != nil, true)

	// JSON null → 零值；null 字段不会报错
	var u3 User
	json.Unmarshal([]byte(`{"name":"x","tags":null}`), &u3)
	check("null 解码为 nil 切片", []any{u3.Name, u3.Tags == nil}, []any{"x", true})

	// ─────────────────────────────────────────────
	section("9. 自定义 MarshalJSON / UnmarshalJSON")
	acc := Account{Username: "alice", Status: StatusBanned}
	b, err := json.Marshal(acc)
	check("自定义序列化 Status 为字符串", []any{err == nil, string(b)}, []any{true, `{"username":"alice","status":"banned"}`})
	var back Account
	err = json.Unmarshal([]byte(`{"username":"bob","status":"active"}`), &back)
	check("自定义反序列化", []any{err == nil, back.Username, back.Status}, []any{true, "bob", StatusActive})
	err = json.Unmarshal([]byte(`{"username":"bob","status":"hacker"}`), &back)
	check("自定义校验拒绝非法值", err != nil, true)

	// ─────────────────────────────────────────────
	section("10. 流式编解码：Encoder / Decoder")
	// json.NewEncoder(w).Encode(v)：编码到 io.Writer 并自动加换行
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetIndent("", "  ")
	enc.Encode(LogEntry{Level: "info", Message: "启动"})
	check("Encoder.Encode 输出带换行", strings.HasSuffix(out.String(), "}\n"), true)

	// NDJSON（每行一个 JSON 对象）：连续 Encode 多个值，用 Decoder 循环解码
	var stream bytes.Buffer
	se := json.NewEncoder(&stream)
	se.Encode(LogEntry{Level: "info", Message: "hello"})
	se.Encode(LogEntry{Level: "warn", Message: "careful"})
	se.Encode(LogEntry{Level: "error", Message: "boom"})
	check("NDJSON 三行", strings.Count(stream.String(), "\n"), 3)

	decoder := json.NewDecoder(&stream)
	logEntries := []LogEntry{}
	for {
		var e LogEntry
		err := decoder.Decode(&e)
		if errors.Is(err, io.EOF) {
			break // 正常结束
		}
		if err != nil {
			fmt.Println("解码失败:", err)
			os.Exit(1)
		}
		logEntries = append(logEntries, e)
	}
	check("流式解码所有条目", len(logEntries), 3)
	check("第一条内容", logEntries[0], LogEntry{Level: "info", Message: "hello"})
	check("最后一条内容", logEntries[2].Level, "error")

	// Marshal 会返回错误的情况：chan/func 或循环引用无法编码为 JSON
	_, err = json.Marshal(map[string]any{"ch": make(chan int)})
	check("Marshal 不支持的 chan 类型返回错误", err != nil, true)

	// 写 JSON 文件：json.Marshal 后 WriteFile，或 os.Create + Encoder
	jsonPath := filepath.Join(tmpDir, "settings.json")
	settings := map[string]any{"theme": "dark", "fontSize": 14, "features": []string{"a", "b"}}
	prettyJ, _ := json.MarshalIndent(settings, "", "  ")
	os.WriteFile(jsonPath, append(prettyJ, '\n'), 0o644)
	loadedRaw, _ := os.ReadFile(jsonPath)
	var loaded map[string]any
	check("JSON 文件往返", func() []any {
		if err := json.Unmarshal(loadedRaw, &loaded); err != nil {
			return []any{err.Error()}
		}
		return []any{loaded["theme"], loaded["fontSize"]}
	}(), []any{"dark", float64(14)})

	fmt.Println("\n🎉 第 15 章配套示例全部通过")
}

func fileExists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}
