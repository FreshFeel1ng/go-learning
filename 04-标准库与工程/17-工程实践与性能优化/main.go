// 第 17 章配套代码：工程实践与性能优化
// 运行（在本目录）：go run .
// 基准测试：go test ./... -bench . -benchmem -benchtime=50x
package main

import (
	"bytes"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

// ─────────────────────────────────────────────
// 1. Functional Options 模式：可扩展、带默认值、向后兼容的构造函数

type ServerConfig struct {
	Host        string
	Port        int
	ReadTimeout time.Duration
	MaxConns    int
	TLS         bool
}

// Option 是修改配置的函数类型
type Option func(*ServerConfig)

// WithXxx 选项函数：每个只改一个字段
func WithHost(host string) Option            { return func(c *ServerConfig) { c.Host = host } }
func WithPort(port int) Option               { return func(c *ServerConfig) { c.Port = port } }
func WithReadTimeout(d time.Duration) Option { return func(c *ServerConfig) { c.ReadTimeout = d } }
func WithMaxConns(n int) Option              { return func(c *ServerConfig) { c.MaxConns = n } }
func WithTLS(enabled bool) Option            { return func(c *ServerConfig) { c.TLS = enabled } }

// Server 是一个带依赖的“服务”对象
type Server struct {
	cfg   ServerConfig
	start time.Time
}

// NewServer 应用默认值，再依次应用传入的选项
func NewServer(opts ...Option) *Server {
	// 默认配置
	cfg := ServerConfig{
		Host:        "localhost",
		Port:        8080,
		ReadTimeout: 5 * time.Second,
		MaxConns:    100,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return &Server{cfg: cfg}
}

func (s *Server) Addr() string { return fmt.Sprintf("%s:%d", s.cfg.Host, s.cfg.Port) }

// 选项也可以校验并返回 error（NewServerE 版本），这里保持简洁

// ─────────────────────────────────────────────
// 2. 配置：flag 包 + 环境变量

type AppConfig struct {
	Addr    string
	Debug   bool
	Workers int
}

// parseFlags 用独立的 FlagSet 解析，方便测试，不污染全局 flag.CommandLine
func parseFlags(args []string) (AppConfig, error) {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{}) // 测试时不要往 stderr 打 usage
	addr := fs.String("addr", "127.0.0.1:8080", "监听地址")
	debug := fs.Bool("debug", false, "调试模式")
	workers := fs.Int("workers", runtime.NumCPU(), "并发 worker 数")
	if err := fs.Parse(args); err != nil {
		return AppConfig{}, err
	}
	cfg := AppConfig{Addr: *addr, Debug: *debug, Workers: *workers}
	// 环境变量覆盖默认值（flag 显式传了的优先，这里简化为 env 只在 flag 未提供时生效——实际项目可用自定义 flag.Value）
	if env := os.Getenv("DEMO_ADDR"); env != "" && !flagProvided(fs, "addr") {
		cfg.Addr = env
	}
	if cfg.Workers <= 0 {
		return cfg, fmt.Errorf("workers 必须为正数，得到 %d", cfg.Workers)
	}
	return cfg, nil
}

func flagProvided(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// ─────────────────────────────────────────────
// 3. 结构化日志 log/slog（Go 1.21+）

func demoLogging() (text string, jsonLine string) {
	var tb bytes.Buffer
	textLogger := slog.New(slog.NewTextHandler(&tb, &slog.HandlerOptions{Level: slog.LevelInfo}))
	textLogger.Info("服务启动", "addr", "127.0.0.1:8080", "workers", 4)
	textLogger.Debug("调试信息不会输出，因为级别低于 Info")
	textLogger.Warn("磁盘空间不足", "percent", 91)

	var jb bytes.Buffer
	jsonLogger := slog.New(slog.NewJSONHandler(&jb, &slog.HandlerOptions{Level: slog.LevelDebug}))
	jsonLogger.Debug("调试信息会输出", "key", "value")
	jsonLogger.Error("请求失败", "err", "connection refused", "retry", 3)
	return tb.String(), jb.String()
}

// ─────────────────────────────────────────────
// 4. 策略模式（接口）：不同的折扣计算

type Discount interface {
	Apply(price int) int // price 单位：分
	Name() string
}

type NoDiscount struct{}

func (NoDiscount) Apply(price int) int { return price }
func (NoDiscount) Name() string        { return "无折扣" }

type PercentOff struct{ Percent int }    // 例如 20 表示八折
func (p PercentOff) Apply(price int) int { return price * (100 - p.Percent) / 100 }
func (p PercentOff) Name() string        { return fmt.Sprintf("立减 %d%%", p.Percent) }

type FullReduction struct{ Threshold, Reduce int }

func (f FullReduction) Apply(price int) int {
	if price >= f.Threshold {
		return price - f.Reduce
	}
	return price
}
func (f FullReduction) Name() string {
	return fmt.Sprintf("满 %d 减 %d", f.Threshold, f.Reduce)
}

func Checkout(price int, d Discount) int { return d.Apply(price) }

// ─────────────────────────────────────────────
// 5. 单例（sync.Once 回顾）+ 依赖注入

type Clock interface{ Now() time.Time }
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// OrderService 依赖注入：不自己 new 时钟，而是从外部传入，测试时可替换为假时钟
type OrderService struct {
	clock Clock
	seq   atomic.Int64
}

func NewOrderService(c Clock) *OrderService {
	if c == nil {
		c = realClock{}
	}
	return &OrderService{clock: c}
}

func (s *OrderService) CreateOrder(sku string) (string, time.Time) {
	id := fmt.Sprintf("ORD-%s-%03d", s.clock.Now().Format("20060102"), s.seq.Add(1))
	return id, s.clock.Now()
}

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

// ─────────────────────────────────────────────
// 6. 性能优化示例（代码可读性对比，不做时间断言）

// joinByConcat 反复 += ：每次都分配新字符串并复制，O(n^2)
func joinByConcat(parts []string) string {
	s := ""
	for _, p := range parts {
		s += p + ","
	}
	return s
}

// joinByBuilder 使用 strings.Builder，O(n) 并预分配容量
func joinByBuilder(parts []string) string {
	total := 0
	for _, p := range parts {
		total += len(p) + 1
	}
	var sb strings.Builder
	sb.Grow(total)
	for _, p := range parts {
		sb.WriteString(p)
		sb.WriteByte(',')
	}
	return sb.String()
}

// appendNoPrealloc 不预分配：多次扩容复制
func appendNoPrealloc(n int) []int {
	var s []int
	for i := 0; i < n; i++ {
		s = append(s, i)
	}
	return s
}

// appendPrealloc 预分配容量：通常只分配一次
func appendPrealloc(n int) []int {
	s := make([]int, 0, n)
	for i := 0; i < n; i++ {
		s = append(s, i)
	}
	return s
}

// sumByIndex vs range：现代编译器对两者通常优化等价；这个例子展示值 vs 指针接收者(此处 index 更不易误用)
func sumSlice(nums []int) int {
	total := 0
	for _, n := range nums {
		total += n
	}
	return total
}

// sync.Pool 复用 buffer 减少分配
var bufPool = sync.Pool{
	New: func() any { return new(bytes.Buffer) },
}

func formatWithPool(n int) string {
	b := bufPool.Get().(*bytes.Buffer)
	b.Reset() // 取出先重置
	defer func() {
		bufPool.Put(b) // 放回前不保留引用
	}()
	for i := 0; i < n; i++ {
		fmt.Fprintf(b, "%d,", i)
	}
	// 返回字符串会复制 buffer 内容，所以放回后返回的 string 不受影响
	return b.String()
}

func main() {
	fmt.Println("=== 第 17 章：工程实践与性能优化 ===")

	// ─────────────────────────────────────────────
	section("1. Functional Options 模式")
	defaults := NewServer()
	check("默认配置", defaults.Addr(), "localhost:8080")
	check("默认超时", defaults.cfg.ReadTimeout, 5*time.Second)

	prod := NewServer(WithHost("0.0.0.0"), WithPort(443), WithTLS(true))
	check("按需覆盖选项", []any{prod.Addr(), prod.cfg.TLS, prod.cfg.MaxConns}, []any{"0.0.0.0:443", true, 100})
	check("未指定的选项保持默认", prod.cfg.ReadTimeout, 5*time.Second)

	// 选项可以动态组合/存进切片/包装，也可以被库的使用者定义自己的选项（若 Option 类型和字段导出）
	custom := []Option{WithPort(9000), WithMaxConns(10), WithReadTimeout(30 * time.Second)}
	check("动态组合选项", NewServer(custom...).Addr(), "localhost:9000")
	// 为什么好？
	// - 新增选项不改 NewServer 签名，老调用方不受影响
	// - 默认值集中在一处
	// - 选项本质是函数，可以校验/记录/组合，传给多个 Server 复用配置
	// 替代方案：Config 结构体字面量（零值含义不清晰、新增字段不会自动带默认值）；多参数构造函数（参数一多可读性差）。

	// ─────────────────────────────────────────────
	section("2. 命令行参数 flag")
	cfg, err := parseFlags([]string{"-addr", ":9000", "-debug", "-workers", "8"})
	check("解析 flag 无错误", err == nil, true)
	check("flag 结果", cfg, AppConfig{Addr: ":9000", Debug: true, Workers: 8})

	cfg, err = parseFlags(nil)
	check("未传参数用默认值", []any{err == nil, cfg.Addr, cfg.Debug, cfg.Workers >= 1}, []any{true, "127.0.0.1:8080", false, true})

	_, err = parseFlags([]string{"-workers", "0"})
	check("非法配置返回错误", err != nil, true)

	_, err = parseFlags([]string{"-unknown"})
	check("未知 flag 返回错误", err != nil, true)

	// 位置参数（非 flag）可用 fs.Args() 获取：parseFlags("file.txt") → fs.Args() == ["file.txt"]
	// 生产 CLI 常组合 flag（标准库）或 cobra/pflag（第三方，子命令、长短选项）

	// ─────────────────────────────────────────────
	section("3. log/slog 结构化日志")
	textLog, jsonLog := demoLogging()
	fmt.Println("  TEXT 日志输出:")
	for _, line := range strings.Split(strings.TrimSpace(textLog), "\n") {
		fmt.Println("    ", line)
	}
	fmt.Println("  JSON 日志输出:")
	for _, line := range strings.Split(strings.TrimSpace(jsonLog), "\n") {
		fmt.Println("    ", line)
	}
	check("TextHandler 输出 key=value 格式并包含 msg", strings.Contains(textLog, `msg=服务启动`) && strings.Contains(textLog, `addr=127.0.0.1:8080`), true)
	check("Info 级别时不输出 Debug", strings.Contains(textLog, "调试信息不会输出"), false)
	check("JSONHandler 每行一个 JSON", strings.HasPrefix(jsonLog, "{") && strings.Count(jsonLog, "\n") == 2, true)
	check("JSON 日志包含 debug 与 error 两条", strings.Contains(jsonLog, `"level":"DEBUG"`) && strings.Contains(jsonLog, `"level":"ERROR"`), true)

	// 日志级别、输出位置、添加公共字段（With）：
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	child := logger.With("service", "order", "version", "1.2.0")
	child.Info("info 被过滤")
	child.Warn("库存不足", "sku", "A-001", "left", 2)
	line := strings.TrimSpace(buf.String())
	check("子 logger 继承公共字段", strings.Contains(line, `"service":"order"`) && strings.Contains(line, `"version":"1.2.0"`), true)
	check("高于阈值的级别正常输出", strings.Contains(line, `"sku":"A-001"`), true)

	// 默认 slog.Default() 输出到 stderr 的文本；可为全程序设置 slog.SetDefault(logger)
	// 常见实践：用 err 键记录错误：logger.Error("查询失败", "err", err, "userID", 7)
	// 不要用 fmt.Sprintf 拼日志字符串；不要把密码/token 写进日志。

	// ─────────────────────────────────────────────
	section("4. 策略模式：接口 + 多实现")
	price := 10000 // 100.00 元
	check("无折扣", Checkout(price, NoDiscount{}), 10000)
	check("八折", Checkout(price, PercentOff{Percent: 20}), 8000)
	check("满 100 减 15", Checkout(price, FullReduction{Threshold: 10000, Reduce: 1500}), 8500)
	check("未达满减门槛不打折", Checkout(9999, FullReduction{Threshold: 10000, Reduce: 1500}), 9999)

	// 不同折扣可以放进同一策略列表，运行时按需选择/叠加
	strategies := []Discount{NoDiscount{}, PercentOff{Percent: 10}, FullReduction{Threshold: 5000, Reduce: 500}}
	names := []string{}
	for _, d := range strategies {
		names = append(names, d.Name())
	}
	check("多态：统一调用 Name/Apply", names, []string{"无折扣", "立减 10%", "满 5000 减 500"})
	check("策略可替换：类型断言识别特定策略", func() bool { _, ok := strategies[1].(PercentOff); return ok }(), true)

	// ─────────────────────────────────────────────
	section("5. 依赖注入与可测试性")
	svc := NewOrderService(fixedClock{t: time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC)})
	id1, _ := svc.CreateOrder("book")
	id2, _ := svc.CreateOrder("pen")
	check("注入假时钟后输出可预测", []string{id1, id2}, []string{"ORD-20250301-001", "ORD-20250301-002"})
	check("真实时钟也能正常工作", func() bool { id, _ := NewOrderService(nil).CreateOrder("x"); return strings.HasPrefix(id, "ORD-") }(), true)
	// 依赖注入方式：
	// - 构造函数传入接口（推荐，依赖明确）
	// - 函数参数传入依赖
	// - 选项函数注入（WithClock）
	// 避免在业务代码里直接调用 time.Now()/全局单例/全局配置，否则测试难写且并发测试互相干扰。

	// ─────────────────────────────────────────────
	section("6. 性能优化示例：结果一致，写法不同")
	parts := make([]string, 0, 2000)
	for i := 0; i < 2000; i++ {
		parts = append(parts, fmt.Sprintf("item-%d", i))
	}
	a := joinByConcat(parts)
	b := joinByBuilder(parts)
	check("字符串拼接两种写法结果一致", a == b, true)
	check("拼接结果长度符合预期", len(b) > 15000, true) // 2000 个 "item-N," 约 1.6 万字节

	xs := appendNoPrealloc(100)
	ys := appendPrealloc(100)
	check("预分配和非预分配结果一致", xs, ys)
	check("预分配容量足够", cap(ys), 100)
	check("未预分配通常经过多次扩容", cap(xs) >= len(xs), true)

	check("泛型/内置 slices.Sum 风格求和", sumSlice([]int{1, 2, 3, 4}), 10)

	// sync.Pool 复用 buffer
	check("带池的格式化结果不变", formatWithPool(3), "0,1,2,")

	// 常用优化清单：
	// - 先测量再优化（基准测试 + pprof），不要凭直觉
	// - 预分配 slice/map 容量：make([]T, 0, n)、make(map[K]V, n)
	// - 字符串拼接用 strings.Builder 并 Grow
	// - 高频小对象/缓冲用 sync.Pool（但先确认它确实是热点）
	// - 减少循环内的重复计算、避免在热循环里 defer/闭包装配
	// - 值接收者/大结构体传指针避免拷贝
	// - 用 bufio 批量 IO，用 io.Copy 而不是整个读入
	// - 用 strconv.AppendX 替代 fmt.Sprintf 拼数字
	// - 减少接口装箱与反射（fmt.Sprintf 热路径用 strconv）
	// - 并发不等于更快：受 CPU 限制任务拆分有调度和通信成本，主 goroutine 本身也可参与工作

	// 基准测试见 bench_test.go（b.Loop() 写法，go test -bench . -benchmem）
	// 逃逸分析/内联信息：go build -gcflags="-m" .；pprof：import _ "net/http/pprof" 或用 runtime/pprof 写 profile

	// ─────────────────────────────────────────────
	section("7. 工程实践清单")
	// 项目布局（小型）：main.go + internal/ + go.mod + README
	// 项目布局（中大型）：cmd/<app>/main.go、internal/（私有业务）、pkg/（可选对外库）、api/、configs/、scripts/
	// 命名：包名短小；导出名字有文档注释；错误变量 ErrXxx；接口常用 -er 或小集合
	// 错误：返回 error 而非 panic、用 %w 包装、errors.Is/As 判断、不吞错、不重复记录
	// 并发：明确退出路径、context 传播、不要无界启动 goroutine、共享状态加锁/原子/通道
	// 测试：表驱动、httptest、t.TempDir；覆盖率只是参考；边界条件和错误路径同样重要
	// 质量门禁：gofmt -l . 应为空；go vet ./... 通过；go test ./... 通过；CI 中运行
	// 依赖：标准库优先；引入第三方时看维护状态、版本、安全公告；go mod tidy 保持整洁
	// 文档：每个导出包/函数写 Go doc 注释；README 写启动方式、配置项、架构概览
	// 安全：不硬编码密钥（用环境变量/密钥管理）、校验所有外部输入、限制请求大小、日志脱敏、SQL 用参数化占位符
	// 版本控制：提交 go.mod 与 go.sum；不提交编译产物/临时文件/.env；提供 .gitignore
	// 可观测性：结构化日志、请求 ID、指标、健康检查接口
	fmt.Println("  以上清单可在实际项目中对照检查")

	// 演示内置排序（与性能章节无关，仅为使用 slices 包验证导入）
	v := []int{3, 1, 2}
	slices.Sort(v)
	check("标准库 slices 已导入使用", v, []int{1, 2, 3})

	fmt.Println("\n🎉 第 17 章配套示例全部通过（也运行一下 go test ./... -bench . -benchmem -benchtime=50x）")
}
