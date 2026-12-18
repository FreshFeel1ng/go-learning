// 第 14 章配套代码：字符串、正则与时间
// 运行（在本目录）：go run .
package main

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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

// 预编译正则：包级变量只编译一次，性能好
var (
	// 简单日期 YYYY-MM-DD
	dateRe = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	// 命名分组
	emailRe = regexp.MustCompile(`^(?P<user>[a-zA-Z0-9._%+-]+)@(?P<domain>[a-zA-Z0-9.-]+\.[a-zA-Z]{2,})$`)
	// 不区分大小写 (?i)
	caseInsensitive = regexp.MustCompile(`(?i)go(lang)?`)
)

func main() {
	fmt.Println("=== 第 14 章：字符串、正则与时间 ===")

	// ─────────────────────────────────────────────
	section("1. strings 常用函数")
	s := "Hello, Go World"
	check("Contains 子串", strings.Contains(s, "Go"), true)
	check("ContainsRune", strings.ContainsRune(s, 'W'), true)
	check("HasPrefix / HasSuffix", []bool{strings.HasPrefix(s, "Hello"), strings.HasSuffix(s, "World")}, []bool{true, true})
	check("Index 找不到返回 -1", []int{strings.Index(s, "Go"), strings.Index(s, "xyz")}, []int{7, -1})
	check("LastIndex", strings.LastIndex("go go go", "go"), 6)
	check("Count 不重叠计数", strings.Count("cheese", "e"), 3)
	check("Count 空串返回字符数+1", strings.Count("abc", ""), 4)
	check("ToLower / ToUpper", []string{strings.ToLower("Go"), strings.ToUpper("Go")}, []string{"go", "GO"})
	check("EqualFold 忽略大小写比较", []bool{strings.EqualFold("Go", "GO"), "Go" == "GO"}, []bool{true, false})

	// 切分与连接
	check("Split", strings.Split("a,b,c", ","), []string{"a", "b", "c"})
	check("Split 空分隔符按字符切", strings.Split("abc", ""), []string{"a", "b", "c"})
	check("SplitN 限制份数", strings.SplitN("a,b,c,d", ",", 3), []string{"a", "b", "c,d"})
	check("Fields 按空白分割（合并连续空白）", strings.Fields("  hello \t\n world  "), []string{"hello", "world"})
	check("Join 拼接", strings.Join([]string{"a", "b", "c"}, "-"), "a-b-c")

	// 裁剪与替换
	check("TrimSpace 去首尾空白", strings.TrimSpace("  \t hi \n"), "hi")
	check("Trim 去首尾指定字符集", strings.Trim("xxHelloxx", "x"), "Hello")
	check("TrimPrefix / TrimSuffix 只去指定前后缀（各去一个）", []string{strings.TrimPrefix("pre_x_pre", "pre_"), strings.TrimSuffix("a.go.go", ".go")}, []string{"x_pre", "a.go"})
	check("TrimLeft / TrimRight", []string{strings.TrimLeft("00123", "0"), strings.TrimRight("12300", "0")}, []string{"123", "123"})
	check("ReplaceAll 全部替换", strings.ReplaceAll("a-b-c", "-", "+"), "a+b+c")
	check("Replace 指定次数，n=-1 等价 ReplaceAll", []string{strings.Replace("aaa", "a", "b", 2), strings.Replace("aaa", "a", "b", -1)}, []string{"bba", "bbb"})
	check("Repeat", strings.Repeat("ab", 3), "ababab")
	check("Cut 按第一个分隔符切成两段（Go 1.18+）", func() []string {
		a, b, ok := strings.Cut("key=value=more", "=")
		return []string{a, b, strconv.FormatBool(ok)}
	}(), []string{"key", "value=more", "true"})
	check("CutPrefix 去掉前缀", func() []string {
		after, ok := strings.CutPrefix("v1.2.3", "v")
		return []string{after, strconv.FormatBool(ok)}
	}(), []string{"1.2.3", "true"})
	check("CutSuffix 去掉后缀", func() []string {
		before, ok := strings.CutSuffix("main.go", ".go")
		return []string{before, strconv.FormatBool(ok)}
	}(), []string{"main", "true"})
	check("Cut 没找到时返回原串和 false", func() []string { a, b, ok := strings.Cut("abc", ":"); return []string{a, b, strconv.FormatBool(ok)} }(), []string{"abc", "", "false"})

	// ─────────────────────────────────────────────
	section("2. strings.Builder：高效拼接")
	var sb strings.Builder
	sb.Grow(32) // 预估容量，避免多次扩容
	for i := 0; i < 5; i++ {
		fmt.Fprintf(&sb, "%d,", i) // Builder 实现了 io.Writer
	}
	sb.WriteString("end")
	check("Builder 拼接", sb.String(), "0,1,2,3,4,end")
	check("Builder Len 是字节数", sb.Len(), 13) // "0,1,2,3,4," 10 字节 + "end" 3 字节
	sb.Reset()
	check("Reset 清空可复用", sb.Len(), 0)
	// 为什么不用 += 循环？每次 += 都可能分配新字符串并复制全部已有内容，O(n^2)；Builder 内部是追加的字节切片，
	// 且 String() 几乎零拷贝（后续再写会另分配，不会影响已返回字符串）。
	// Builder 不可拷贝（go vet copylocks 会警告），用完一次；需要传指针。

	var bb bytes.Buffer
	bb.WriteString("buf ")
	bb.WriteString("works")
	check("bytes.Buffer 也能拼字节/字符串", bb.String(), "buf works")
	// Builder 和 Buffer 的选择：只需要拼接字符串用 Builder；需要读写、随时取字节切片用 Buffer。

	// ─────────────────────────────────────────────
	section("3. unicode 与 utf8")
	check("unicode.IsLetter", []bool{unicode.IsLetter('A'), unicode.IsLetter('中'), unicode.IsLetter('1')}, []bool{true, true, false})
	check("unicode.IsDigit", unicode.IsDigit('9'), true)
	check("unicode.ToUpper", string(unicode.ToUpper('a')), "A")
	check("utf8.RuneCountInString 返回字符数", utf8.RuneCountInString("Go语言"), 4)
	check("utf8.ValidString", []bool{utf8.ValidString("ok"), utf8.ValidString(string([]byte{0xff, 0xfe}))}, []bool{true, false})
	// 统计字符串中的字母、汉字、数字个数
	letters, digits, han := 0, 0, 0
	for _, r := range "Go语言2025!" {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.IsLetter(r):
			letters++
		case unicode.IsDigit(r):
			digits++
		}
	}
	check("按 Unicode 分类统计", []int{letters, digits, han}, []int{2, 4, 2})

	// strings.Title 自 Go 1.18 起已弃用；需要标题化用 golang.org/x/text/cases 或自己实现
	check("ToUpper 对中文无影响", strings.ToUpper("go语言"), "GO语言")

	// ─────────────────────────────────────────────
	section("4. strconv：字符串与基本类型互转")
	check("Itoa", strconv.Itoa(-42), "-42")
	n, err := strconv.Atoi("2025")
	check("Atoi", []any{n, err == nil}, []any{2025, true})
	_, err = strconv.Atoi("12.5")
	check("Atoi 不接受小数", err != nil, true)

	i64, err := strconv.ParseInt("-1a", 16, 64) // 允许负号，进制 16
	check("ParseInt 十六进制负数", i64, int64(-26))
	u64, _ := strconv.ParseUint("ff", 16, 64)
	check("ParseUint", u64, uint64(255))
	f64, _ := strconv.ParseFloat("1.5e3", 64)
	check("ParseFloat 科学计数法", f64, 1500.0)
	b, _ := strconv.ParseBool("1") // 接受 1,t,T,TRUE,true,True,0,f...
	check("ParseBool", b, true)

	check("FormatInt", strconv.FormatInt(255, 16), "ff")
	check("FormatFloat 'f' 定点两位", strconv.FormatFloat(3.14159, 'f', 2, 64), "3.14")
	check("FormatFloat 'e' 科学计数", strconv.FormatFloat(1234.5, 'e', 1, 64), "1.2e+03")
	check("Quote 加引号并转义", strconv.Quote("a\"b\n"), `"a\"b\n"`)
	check("Quote 中文默认不转义", strconv.Quote("中文"), `"中文"`)
	check("AppendInt 追加到字节切片", string(strconv.AppendInt([]byte("id="), 7, 10)), "id=7")

	// ─────────────────────────────────────────────
	section("5. regexp：正则表达式")
	// Go 的 regexp 基于 RE2：保证线性时间 O(n)，不支持回溯、环视 lookahead/lookbehind、反向引用 \1。
	// 编译一次，重复使用。
	check("MatchString", dateRe.MatchString("2025-01-31"), true)
	check("不匹配", dateRe.MatchString("2025-1-31"), false)
	check("匹配子串时不会自动锚定：Contains 语义", regexp.MustCompile(`go`).MatchString("golang"), true)

	// 分组提取
	m := dateRe.FindStringSubmatch("2025-01-31")
	check("FindStringSubmatch 第一个是整个匹配", m[0], "2025-01-31")
	check("后续是各分组", m[1:], []string{"2025", "01", "31"})

	// 命名分组
	groups := emailRe.FindStringSubmatch("alice@example.com")
	names := emailRe.SubexpNames()
	values := map[string]string{}
	for i, name := range names {
		if name != "" && i < len(groups) {
			values[name] = groups[i]
		}
	}
	check("命名分组提取用户名和域名", []string{values["user"], values["domain"]}, []string{"alice", "example.com"})

	// FindAllString：找出所有匹配
	nums := regexp.MustCompile(`\d+`).FindAllString("a1b22c333", -1)
	check("FindAllString n=-1 找全部", nums, []string{"1", "22", "333"})
	check("FindAllString n=2 限制个数", regexp.MustCompile(`\d+`).FindAllString("a1b22c333", 2), []string{"1", "22"})
	check("FindString 第一个匹配", regexp.MustCompile(`\d+`).FindString("a1b22"), "1")
	check("FindString 无匹配返回空串", regexp.MustCompile(`\d+`).FindString("abc"), "")

	// ReplaceAllString / ReplaceAllStringFunc
	spaces := regexp.MustCompile(`\s+`)
	check("ReplaceAllString 压缩空白", spaces.ReplaceAllString("a   b\t\tc\n", " "), "a b c ")
	upperFirst := regexp.MustCompile(`\b\w`).ReplaceAllStringFunc("hello world", func(m string) string { return strings.ToUpper(m) })
	check("ReplaceAllStringFunc 每个匹配置换", upperFirst, "Hello World")
	// 替换里的 $1 $2 引用分组
	swap := regexp.MustCompile(`(\w+) (\w+)`).ReplaceAllString("hello world", "$2 $1")
	check("替换引用分组 $1 $2", swap, "world hello")

	// Split
	check("regexp.Split", regexp.MustCompile(`[,;\s]+`).Split("a,b; c  d", -1), []string{"a", "b", "c", "d"})

	// 标志
	check("(?i) 忽略大小写", caseInsensitive.FindAllString("GO golang GoLang go", -1), []string{"GO", "golang", "GoLang", "go"})
	multiline := regexp.MustCompile(`(?m)^#.*$`) // 每行的 # 注释
	check("(?m) 多行模式 ^$ 匹配每行首尾", multiline.FindAllString("# c1\ncode\n# c2", -1), []string{"# c1", "# c2"})
	dotAll := regexp.MustCompile(`(?s)a.b`)
	check("(?s) 让点号匹配换行", dotAll.MatchString("a\nb"), true)
	check("默认点号不匹配换行", regexp.MustCompile(`a.b`).MatchString("a\nb"), false)

	// 常见字符类：\d [0-9] 数字，\w [0-9A-Za-z_] 单词字符，\s 空白，[^...] 取反，+ * ? {m,n} 量词
	// ^ $ 在默认模式下匹配文本开头结尾；\b 单词边界
	wordRe := regexp.MustCompile(`[[:alpha:]]+`) // POSIX 字符类
	check("POSIX 字符类", wordRe.FindAllString("go1py2", -1), []string{"go", "py"})
	check("非贪婪 .*? 示例", regexp.MustCompile(`<.*?>`).FindAllString("<a><b>", -1), []string{"<a>", "<b>"})
	check("贪婪 .* 示例", regexp.MustCompile(`<.*>`).FindAllString("<a><b>", -1), []string{"<a><b>"})

	// Compile 处理非法表达式错误
	_, err = regexp.Compile(`[a-z`) // 不合法的字符类
	check("Compile 返回错误而不是 panic", err != nil, true)
	// MustCompile 在编译失败时 panic：适合包级变量/常量正则（写错是开发期 bug）
	// ✅ 热门路径不要每次调用都 MustCompile，放包级变量；动态来自用户的正则用 Compile + 处理 err。

	// ─────────────────────────────────────────────
	section("6. time：时间点、时长、格式化")
	// time.Time 表示时间点；time.Duration 表示时长（int64 纳秒）
	check("Duration 的常用单位", []time.Duration{time.Second, time.Millisecond, time.Microsecond}, []time.Duration{1000 * time.Millisecond, 1000 * time.Microsecond, 1000 * time.Nanosecond})
	check("Duration 运算", (time.Minute + 30*time.Second).String(), "1m30s")
	check("Duration 转数值", []int64{int64(1500 * time.Millisecond / time.Second), int64(1500 * time.Millisecond / time.Millisecond)}, []int64{1, 1500})

	// 固定时间（用 time.Date 构造，便于断言，不受当前时区/时间影响）
	loc := time.UTC
	t1 := time.Date(2025, time.January, 31, 14, 30, 0, 0, loc) // 注意月份从 1 开始，和 JS 不同
	check("time.Date 月份从 1 开始", t1.Month(), time.January)
	check("年月日时分秒", []int{t1.Year(), int(t1.Month()), t1.Day(), t1.Hour(), t1.Minute(), t1.Second()}, []int{2025, 1, 31, 14, 30, 0})
	check("Weekday", t1.Weekday().String(), "Friday")
	check("YearDay", t1.YearDay(), 31)

	// 格式化：Go 不用 yyyy-MM-dd 而是用“参考时间” 2006-01-02 15:04:05
	check("参考时间布局格式化", t1.Format("2006-01-02 15:04:05"), "2025-01-31 14:30:00")
	check("自定义布局", t1.Format("2006年1月2日 下午3:04"), "2025年1月31日 下午2:30")
	check("RFC3339", t1.Format(time.RFC3339), "2025-01-31T14:30:00Z")
	check("只取时间或日期", []string{t1.Format("15:04"), t1.Format("2006/01/02")}, []string{"14:30", "2025/01/31"})
	// 记忆技巧：参考时间 Mon Jan 2 15:04:05 MST 2006 分别对应 1,2,3,4,5,6,7（月份是 01，日是 02，时 03(15)，分 04，秒 05，年 06）
	check("参考时间本身", time.Date(2006, time.January, 2, 15, 4, 5, 0, loc).Format(time.UnixDate), "Mon Jan  2 15:04:05 UTC 2006")

	// 解析
	parsed, err := time.Parse("2006-01-02 15:04:05", "2025-03-08 09:00:00")
	check("Parse 成功", []any{err == nil, parsed.UTC().Hour(), parsed.UTC().Day()}, []any{true, 9, 8})
	_, err = time.Parse("2006-01-02", "2025/03/08")
	check("Parse 布局不匹配返回错误", err != nil, true)
	rfc, err := time.Parse(time.RFC3339, "2025-01-31T14:30:00Z")
	check("解析 RFC3339 并比较时间点相等", []any{err == nil, rfc.Equal(t1)}, []any{true, true})
	berlin, _ := time.LoadLocation("Europe/Berlin") // 依赖系统时区数据库；找不到时 err != nil
	if berlin != nil {
		p, err := time.ParseInLocation("2006-01-02 15:04", "2025-01-31 15:30", berlin)
		check("ParseInLocation 按指定时区解析", []any{err == nil, p.UTC().Format("15:04")}, []any{true, "14:30"}) // 柏林冬令时 UTC+1
	} else {
		fmt.Println("  系统缺少时区数据，跳过 Europe/Berlin 测试")
	}

	// 时间运算：Add / Sub / Before / After
	t2 := t1.Add(2*time.Hour + 30*time.Minute)
	check("Add 得到新时间", t2.Format(time.RFC3339), "2025-01-31T17:00:00Z") // 14:30 + 2:30 = 17:00
	check("原时间不变（值类型）", t1.Hour(), 14)
	check("Sub 得到 Duration", t2.Sub(t1), 2*time.Hour+30*time.Minute)
	// AddDate(年, 月, 日) 会做日期规范化：2025-01-31 先加 1 个月得到“2 月 31 日”，规范化为 3 月 3 日，
	// 再加 1 天 → 2025-03-04。所以月末做“加一个月”要特别小心！
	check("AddDate 跨月按规范化计算", t1.AddDate(0, 1, 1).Format("2006-01-02"), "2025-03-04")
	// 注意：AddDate 的“加 n 个月”按日历字段直接相加后再规范化，不是“加 n*30 天”；
	// 31 号加一个月会溢出到下一月，做账单周期/月报日期时先截到月末或用 1 号作为基准。
	check("从一个月的 1 号加 1 个月就是正常的 2 月 1 日", time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0).Format("2006-01-02"), "2025-02-01")
	check("比较用 Before/After/Equal", []bool{t1.Before(t2), t2.After(t1), t1.Equal(t1), t1.Before(t1)}, []bool{true, true, true, false})

	// Unix 时间戳
	check("Unix 秒", t1.Unix(), int64(1738333800))
	check("UnixMilli 毫秒", t1.UnixMilli(), int64(1738333800000))
	check("UnixNano", t1.UnixNano(), int64(1738333800000000000))
	check("从时间戳还原", time.Unix(1738333800, 0).UTC().Format(time.RFC3339), "2025-01-31T14:30:00Z")
	check("UnixMicro 微秒", t1.UnixMicro(), int64(1738333800000000))

	// 当前时间、耗时
	now := time.Now()
	elapsed := time.Since(now)
	check("time.Since 耗时非负", elapsed >= 0, true)
	check("time.Until 到未来为正", time.Until(now.Add(time.Hour)) > 0, true)
	check("时区对象", t1.Location().String(), "UTC")
	local := now.Local()
	check("Local 返回一个有效时区名（因机器而异）", local.Location() != nil, true)
	fmt.Println("  当前时间（本机时区）：", now.Format("2006-01-02 15:04:05 MST"))

	// 零点与月份边界陷阱
	lastDay := time.Date(2024, time.February, 0, 0, 0, 0, 0, time.UTC) // day=0 表示上个月最后一天
	check("Date 规范化：day=0 得到上月末", lastDay.Format("2006-01-02"), "2024-01-31")
	check("2024 闰年 2 月有 29 天", time.Date(2024, time.March, 0, 0, 0, 0, 0, time.UTC).Day(), 29)

	// Timer / Ticker 简述（不强等，避免拖慢示例）
	timer := time.NewTimer(time.Millisecond)
	<-timer.C
	check("NewTimer 到期触发", true, true)
	// time.After(d) 是一次性、不能被 GC 回收的简化形式；循环中优先 NewTimer + Stop/Reset。
	// time.NewTicker 周期性触发，必须 defer ticker.Stop()（第 13 章限流用了它）。

	// 月份是 time.Month 类型，可以直接和 January 等常量比较；用 int 时记得从 1 开始

	fmt.Println("\n🎉 第 14 章配套示例全部通过")
}

// 保留 bytes 引用（上面已用于 buffer）
var _ = bytes.MinRead
