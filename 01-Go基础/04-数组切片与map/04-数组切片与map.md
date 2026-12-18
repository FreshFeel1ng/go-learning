# 第 4 章　数组、切片与 map

> 配套代码：[`main.go`](main.go)
> 运行（在本目录）：`go run .`
> 运行（在项目根目录）：`go run ./01-Go基础/04-数组切片与map`

---

## 4.1 数组：长度固定的值类型

数组 `[N]T` 长度是类型的一部分，声明后长度不可变，**赋值和传参都会拷贝整个数组**。

```go
var a [3]int             // 零值 [0 0 0]
b := [3]int{1, 2, 3}     // 长度是类型的一部分
c := [...]int{1, 2, 3}   // 编译器推断长度，仍是 [3]int
sparse := [5]int{1: 10, 4: 20} // 指定下标初始化：[0 10 0 0 20]
```

要点：

- `[3]int` 和 `[4]int` 是**不同的类型**，不能相互赋值。
- 数组是值类型：`d := b` 拷贝全部元素；修改 `d` 不影响 `b`。
- 函数参数 `func f(a [3]int)` 收到的也是副本。
- 数组可以比较 `==` / `!=`（只要元素可比较），比较的是全部元素。
- 多维数组 `[2][3]int`。
- 因为拷贝成本高，业务代码里**很少直接传数组，几乎都用切片**。数组常用于：固定长度的小缓冲、哈希表的键 `map[[16]byte]bool`、编译期长度已知的矩阵。

---

## 4.2 切片：引用底层数组的“窗口”

切片 `[]T` 是 Go 最重要的数据结构。它本身是一个小结构体（切片头）：

```
切片 s = []int{1,2,3,4,5}
┌──────────┬─────┬─────┐
│  ptr ────┼─► [1, 2, 3, 4, 5] 底层数组
│  len = 5 │     ▲
│  cap = 5 │     └── 从 ptr 开始到底层数组末尾的元素个数
└──────────┴──────────┘
```

- `len(s)`：当前可用元素个数，`s[i]` 合法范围 `0 <= i < len`。
- `cap(s)`：从 `s[0]` 对应的底层数组位置开始，到底层数组末尾的容量。
- 对 `s[i]` 赋值会写入底层数组，因此**所有共享该底层数组的切片都能看到改动**。

### 创建切片的四种方式

```go
s1 := []int{1, 2, 3}          // 字面量：len=3 cap=3
s2 := make([]int, 3)          // len=3 cap=3，元素都是零值
s3 := make([]int, 2, 8)       // len=2 cap=8
s4 := s1[1:3]                 // 从已有数组/切片切出来
var s5 []int                  // nil 切片：len=0 cap=0
```

⚠️ `make([]int, 3)` 区分长度和容量：下面的代码是**经典越界错误**：

```go
s := make([]int, 3) // len=3 cap=3
s = append(s, 1)    // OK：len 变成 4，append 会自动处理容量
s[4] = 2            // ❌ panic: index out of range，下标检查看的是 len 不是 cap

s2 := make([]int, 0, 10) // ✅ 长度 0、容量 10：适合 append 场景，预分配避免反复扩容
s2 = append(s2, 1)       // len=1 cap=10
// s2[0] = 1             // ❌ 长度为 0 时不能直接下标访问，必须先 append
```

### 切分 `s[low:high]`

左闭右开 `[low, high)`，`low` 省略为 0，`high` 省略为 `len(s)`。切出来的新切片长度是 `high-low`，容量是 `cap(s)-low`。

```go
s := []int{1, 2, 3, 4, 5}
s[1:4]  // [2 3 4]，len=3，cap=4（底层从下标1开始到末尾共4个）
s[:2]   // [1 2]
s[3:]   // [4 5]
s[:]    // 与原切片共享底层数组
```

⚠️ `low` 和 `high` 都在 `[0, len]` 内且 `low <= high`，否则运行期 panic。可以用三索引切片限制新切片容量：`s[low:high:max]`，新切片的 `cap = max-low`（见 4.4）。

### nil 切片 vs 空切片

```go
var a []int      // nil：len=0 cap=0 a == nil
b := []int{}     // 非 nil：len=0 cap=0
c := make([]int, 0) // 非 nil
```

两者日常几乎通用：`len==0`、`range`、`append` 都安全。区别：

- `a == nil` 为 true，`b == nil` 为 false。
- JSON 序列化：nil 切片 → `null`，空切片 → `[]`（第 15 章）。
- 接口比较时 nil 切片和空切片不相等。

结论：**通常用 `var s []T` 表示“没有数据”，需要输出 [] 时用 `[]T{}`**。

---

## 4.3 append 与扩容机制

```go
s := []int{1, 2}
s = append(s, 3)                 // 追加一个
s = append(s, 4, 5)              // 追加多个
other := []int{6, 7}
s = append(s, other...)          // 追加另一个切片（... 展开）
```

**必须用返回值接收**：`append(s, x)` 可能返回新的切片头（长度变了，可能换了数组），不改原变量。

扩容规则（Go 1.18 之后的实现）：容量不够时分配新数组，新容量约为旧的 2 倍（Go 1.18+ 对较大元素、大容量有更平滑的增长公式，并最终按内存对齐向上取整）。**不要依赖具体的扩容倍数**，只依赖“容量不足就重新分配，之后与原数组断开共享”。

### 共享底层数组的陷阱

这是面试和实际 bug 的高发区。看配套代码的演示：

```go
base := make([]int, 2, 4)      // len=2 cap=4，底层数组 [0,0,0,0]
base[0], base[1] = 1, 2
shared := append(base, 3)      // cap 够用 → 不分配，直接写底层数组下标 2
// shared = [1 2 3]，base 仍是 len=2 的 [1 2]，但底层数组第三个位置已经是 3

overwritten := append(base, 99) // cap 仍够 → 又写到下标 2，覆盖为 99
// 现在 shared[2] 也变成了 99！shared 和 base 共享底层数组

grown := append(shared, 4, 5, 6, 7) // 超过 cap → 分配新数组，与 base 断开
```

**典型 bug：`append` 到共享切片后修改了另一个切片的“看不见的元素”。** 规避方式：

1. 想得到独立副本：`slices.Clone(s)` 或 `append([]int(nil), s...)`，不要用 `s[:]`。
2. 从大切片切出小切片还要 append 时：用三索引 `s[low:high:high]` 或 `slices.Clip` 限制容量，迫使 append 分配新数组。
3. 函数内 append 的结果要返回给调用方；如果希望调用方看到新长度，传 `*[]T` 或直接返回。

### 函数传切片的语义

```go
func doubleAll(nums []int) { for i := range nums { nums[i] *= 2 } } // ✅ 会修改调用方数据
func appendOne(nums []int) []int { return append(nums, 999) }       // ⚠️ 必须用返回值
func addNoGrow(nums []int) { nums[0] = 100 }                        // ✅ 修改已有下标
```

切片按值传递：**拷贝的是切片头（指针、len、cap）**。通过拷贝的指针能改底层数组已有元素；但函数内 `nums = append(nums, x)` 改变的是副本的 len（以及可能的新指针），调用方看不到。类比 Java：像把 `ArrayList` 的引用复制了一份，但 Go 的 len 是值。

---

## 4.4 三索引切片：限制容量

```go
s := []int{0, 1, 2, 3, 4, 5}
a := s[1:3]     // len=2 cap=5
b := s[1:3:3]   // len=2 cap=2（max-low = 3-1）
```

`b` 依然与原数组共享前两个元素（写入 `b[0]` 影响 `s[1]`），但 `append(b, x)` 必然超过 cap 而分配新数组，不会覆盖 `s[3]`。这是给函数传“只读前缀”时防止对方 append 污染原数组的惯用手法。

---

## 4.5 copy、删除与插入

```go
n := copy(dst, src) // 拷贝 min(len(dst), len(src)) 个元素，返回实际拷贝个数；不会扩容 dst
```

- 目标长度不够会被截断；想完整复制用 `dst := make([]T, len(src)); copy(dst, src)` 或 `slices.Clone(src)`。
- 源和目标重叠时 `copy` 也正确（像 memmove）。
- `copy(s[i:], s[i+1:])` 常用来删除元素。

**删除下标 i（保持顺序）**：

```go
s = append(s[:i], s[i+1:]...)
// 等价于：copy(s[i:], s[i+1:]); s = s[:len(s)-1]
```

⚠️ 更严谨的做法（避免大对象/指针残留导致 GC 不回收）：删除后把末尾位置置零，或直接用 `slices.Delete(s, i, i+1)`（Go 1.22 起 slices.Delete 会把尾部元素清零）。另外 `append(s[:i], s[i+1:]...)` 因为共享底层数组，**会修改原数组尾部**，如果还有别的切片引用它需小心。

**删除且不保持顺序（O(1)）**：

```go
s[i] = s[len(s)-1]
s = s[:len(s)-1]
```

**插入下标 i**：

```go
s = append(s, 0)          // 扩容一格
copy(s[i+1:], s[i:])      // i 及之后整体后移
s[i] = v
// 或 s = slices.Insert(s, i, v)
```

**在末尾追加**是最常见的操作，`append` 平摊 O(1)。中间插入删除是 O(n)。

---

## 4.6 slices 包：Go 1.21+ 的泛型工具

以前要自己写循环或 `sort.Slice`（用反射、慢）；现在标准库 `slices` 提供了类型安全的泛型函数，**推荐优先使用**：

| 函数 | 作用 |
| --- | --- |
| `slices.Sort(s)` | 升序原地排序（`cmp.Ordered`：int/float/string） |
| `slices.SortFunc(s, less)` | 按自定义比较函数排序；比较函数返回 <0、0、>0 |
| `slices.IsSorted(s)` | 是否已排序 |
| `slices.Contains(s, v)` / `Index(s, v)` | 查找，Index 找不到返回 -1 |
| `slices.Max(s)` / `Min(s)` | 最值 |
| `slices.Clone(s)` | 浅拷贝一个新切片 |
| `slices.Equal(a, b)` | 逐元素比较 |
| `slices.Reverse(s)` | 原地反转 |
| `slices.Delete(s, i, j)` / `Insert` / `Replace` | 删除/插入/替换（返回新切片） |
| `slices.Compact(s)` | 去除**相邻**重复 |
| `slices.Sorted(iter)` | 从迭代器收集并排序（第 10 章迭代器） |
| `slices.Concat(...)` | 拼接多个切片 |

```go
nums := []int{3, 1, 4, 1, 5}
slices.Sort(nums) // [1 1 3 4 5]

type Person struct { Name string; Age int }
people := []Person{{"张三", 30}, {"李四", 25}}
slices.SortFunc(people, func(a, b Person) int {
    return cmp.Compare(a.Age, b.Age) // 或 a.Age - b.Age
})
```

多关键字排序：在比较函数里先比主键，相等时再比次键。

老代码里的 `sort.Ints`、`sort.Strings`、`sort.Slice(s, func(i, j int) bool)` 很常见，认识它们即可（`sort.Slice` 用反射，性能不如 `slices.SortFunc`）。稳定排序：`slices.SortStableFunc`。

⚠️ 比较函数必须满足全序（自反、反对称、传递），否则排序结果未定义。减法 `a.Age - b.Age` 对大整数可能溢出，用 `cmp.Compare(a.Age, b.Age)` 更安全。

---

## 4.7 map：哈希表

```go
m := map[string]int{"数学": 95} // 字面量
m["英语"] = 76                  // 新增或覆盖
v := m["数学"]                  // 读取，不存在返回零值
v, ok := m["物理"]              // comma-ok：第二个返回值表示键是否存在
delete(m, "语文")               // 删除，键不存在也不报错
len(m)                         // 键值对数量
```

- 键的类型必须可比较（`comparable`）：数字、字符串、指针、结构体/数组（其字段/元素可比较）。**slice、map、函数不能做键**。
- 值可以是任意类型。
- 遍历顺序**随机**（Go 故意随机化防止依赖顺序）。需要有序就先取 key 排序。
- map 是引用类型语义：赋值给其他变量、传参共享同一个哈希表，修改互相可见。
- `make(map[K]V)`、`make(map[K]V, n)`（预分配 bucket 数量，性能提示）。

### nil map

```go
var m map[string]int // nil
v := m["a"]          // ✅ 读安全，返回零值
len(m)               // ✅ 0
for k := range m {}  // ✅ 不循环
delete(m, "a")       // ✅ 空操作
m["a"] = 1           // ❌ panic: assignment to entry in nil map
```

读不存在的键和 map 为 nil 读取都安全，**只有写入需要非 nil**。所以用 `make` 初始化，或者声明 `map[K]V{}` 字面量。

### 不能取址 / 元素不可寻址

```go
type User struct{ Name string; Age int }
users := map[string]User{"a": {"小明", 18}}
// users["a"].Age++   // ❌ cannot assign to struct field users["a"].Age in map
u := users["a"]       // 取出副本
u.Age++
users["a"] = u        // 整体写回
```

map 元素在内存中可能随扩容移动，所以不能取地址。结构体值类型必须“取出→修改→放回”。如果值本身是指针 `map[string]*User`，可以 `users["a"].Age++`。整数等基本类型可以 `m[k]++`（语法糖，相当于读改写）。

### map 的迭代与删除

```go
for k, v := range m { ... }   // 顺序随机
for k := range m { ... }
```

遍历时 `delete(m, k)` 是安全的；但不要在遍历时新增键期待一定被遍历到（新键可能会也可能不会被访问）。并发读写 map 会触发致命错误（fatal error: concurrent map read and map write），并发场景用 `sync.Mutex` 或 `sync.Map`（第 12 章）。

---

## 4.8 maps 包：Go 1.21+ 泛型工具

| 函数 | 作用 |
| --- | --- |
| `maps.Keys(m)` / `maps.Values(m)` | 返回迭代器 `iter.Seq[K]`（Go 1.23 前返回切片） |
| `slices.Sorted(maps.Keys(m))` | 得到排序后的键切片（最常用） |
| `slices.Collect(maps.Keys(m))` | 把迭代器收集为切片（无序） |
| `maps.Clone(m)` | 浅拷贝 |
| `maps.Copy(dst, src)` | 把 src 合并进 dst |
| `maps.Equal(a, b)` | 比较键值对是否完全相同 |
| `maps.DeleteFunc(m, f)` | 删除 f 返回 true 的项 |
| `maps.Clear(m)` | 清空（Go 1.21，等价于内置 `clear(m)`） |

Go 1.23+ 中 `maps.Keys` 返回迭代器而不是切片，所以老代码里的 `keys := maps.Keys(m)` 需要写成 `slices.Collect(maps.Keys(m))`。这也是版本迁移常遇到的点。

---

## 4.9 用 map 实现 set 与计数

Go 没有内置 Set，用 map 模拟：

```go
set := map[string]struct{}{}       // 值用空结构体，零内存
set["go"] = struct{}{}
if _, ok := set["go"]; ok { ... } // 是否存在
delete(set, "go")
```

计数：

```go
counts := map[rune]int{}
for _, r := range "hello" { counts[r]++ }
```

**按值排序输出**：因为 map 无序，词频统计要先收集 key 到切片再排序：

```go
keys := slices.Collect(maps.Keys(freq))
slices.SortFunc(keys, func(a, b string) int {
    if freq[a] != freq[b] { return freq[b] - freq[a] } // 次数多的在前
    return strings.Compare(a, b)                       // 次数相同按字典序
})
```

---

## 4.10 二维切片

```go
m := make([][]int, 3)          // 只分配了 3 个 nil 行
for i := range m {
    m[i] = make([]int, 4)      // 每行单独分配
    for j := range m[i] { m[i][j] = i*4 + j }
}
```

⚠️ `make([][]int, 3)` 后直接 `m[0][0] = 1` 会 panic（nil 切片下标越界），必须逐行 `make`。二维切片每行是独立切片，行长可以不同（锯齿数组）。

---

## 4.11 字符串与字节/字符切片

```go
s := "Go语言"
bs := []byte(s)   // [71 111 232 175 173 232 168 128]，长度 8
rs := []rune(s)   // [71 111 35821 35328]，长度 4
string(bs)        // "Go语言"
string(rs)        // "Go语言"
```

- `string` 不可变且只读；转成 `[]byte`/`[]rune` 会**复制**数据。
- 频繁拼接大量文本用 `strings.Builder`（第 14 章），不要用 `+=` 循环。
- 常见需求“反转字符串”：先转 `[]rune` 再反转，直接对字节反转会把多字节汉字弄坏。
- 只读场景优先 `for _, r := range s` 而不是先转 `[]rune` 再遍历，省一次分配。

---

## 4.12 易错点清单

| 场景 | 错误 | 正确 |
| --- | --- | --- |
| 预分配 | `make([]int, 3)` 后当空切片 append | `make([]int, 0, 3)` |
| 复制 | `b := a` 以为独立 | `b := slices.Clone(a)` |
| append | 不接返回值 | `s = append(s, x)` |
| 共享数组 | 子切片 append 覆盖原数组 | 三索引 `a[1:2:2]` 或 Clone |
| 函数内 append | 调用方长度不变 | 返回新切片 |
| 删除残留 | 尾部仍引用被删元素 | `slices.Delete` 或手动置零 |
| nil map | 直接写入 panic | `make(map[K]V)` |
| map 无序 | 依赖遍历顺序输出 | 排序 keys |
| map struct | 直接改字段编译不过 | 取出改再放回 |
| nil 切片 JSON | 输出 null | 需要 [] 时初始化空切片 |
| `len` 字符串 | 以为是字符数 | `utf8.RuneCountInString` |

---

## 4.13 本章速记

```go
[3]int        值类型，拷贝，长度是类型一部分
[]int         切片头{ptr,len,cap}，共享底层数组
make([]T, 0, n)  空切片预分配容量，最常用
append 必接返回值；cap 不足才分配新数组
slices.Clone 独立副本；三索引 a[lo:hi:hi] 限容量
slices.Sort / SortFunc / Contains / Reverse / Delete
map[K]V       无序，引用语义，键必须 comparable
v, ok := m[k] 判断键是否存在
nil map 可读不可写；map[K]struct{} 做 set
slices.Sorted(maps.Keys(m)) 得到有序键
for 的循环变量是副本，修改元素要 s[i]
```

---

## 4.14 练习

1. `a := []int{1, 2, 3}` 和 `b := a`，`b[0] = 9` 后 `a` 是什么？如果 `b := slices.Clone(a)` 呢？
2. 用 `make([]int, 0, 10)` 和 `make([]int, 10)` 追加 5 个元素，二者结果的长度与内容有什么区别？为什么第二个通常不是你想要的结果？
3. 实现 `removeEven(nums []int) []int`：原地删除所有偶数并返回结果，尽量不分配新切片，说明删除后尾部应该怎么处理。
4. 给定 `[]int{5, 2, 8, 2, 9, 1}`：用 `slices` 包完成升序排序、去重（注意 Compact 只能去相邻重复）、求最大值与总和、反转、判断是否包含 8。
5. 给定一段文本，统计每个单词出现的次数，并按次数降序、次数相同按字典序升序输出前 3 个。
6. 解释为什么下面代码会 panic，并给出两种修复方式：
   ```go
   var m map[string]int
   delete(m, "a")
   m["a"] = 1
   ```

<details>
<summary>参考答案</summary>

```go
// 1
// b := a：a 和 b 共享底层数组，b[0]=9 后 a 也变成 [9 2 3]。
// b := slices.Clone(a)：a 仍是 [1 2 3]。

// 2
s := make([]int, 0, 10)
for i := 1; i <= 5; i++ { s = append(s, i) } // len=5 [1 2 3 4 5]
t := make([]int, 10)
for i := 1; i <= 5; i++ { t = append(t, i) } // len=15 [0 0 0 0 0 0 0 0 0 0 1 2 3 4 5]
// 第二个的 len=10 已经占用了 10 个零值元素，append 接在后面。

// 3
func removeEven(nums []int) []int {
    out := nums[:0]           // 复用底层数组，len=0
    for _, n := range nums {
        if n%2 != 0 { out = append(out, n) }
    }
    // 把尾部残留的旧元素清零，防止引用泄漏
    oldLen := len(nums)
    for i := len(out); i < oldLen; i++ { nums[i] = 0 }
    return out
}
// 注意：range nums 读取的是底层数组，out 覆盖写入的是前面的位置，由于 out 的长度始终 <= 当前读取下标，
// 不会覆盖还没读到的元素，这个原地过滤写法是安全的。

// 4
nums := []int{5, 2, 8, 2, 9, 1}
slices.Sort(nums)                       // [1 2 2 5 8 9]
nums = slices.Compact(nums)             // 去相邻重复：[1 2 5 8 9]
maxV := slices.Max(nums)                // 9
sum := reduceInts(nums, 0, func(a, b int) int { return a + b }) // 25
slices.Reverse(nums)                    // [9 8 5 2 1]
has8 := slices.Contains(nums, 8)        // true

// 5
words := strings.Fields("go is great and go is simple and go is fast")
freq := map[string]int{}
for _, w := range words { freq[w]++ }
keys := slices.Collect(maps.Keys(freq))
slices.SortFunc(keys, func(a, b string) int {
    if freq[a] != freq[b] { return freq[b] - freq[a] }
    return strings.Compare(a, b)
})
for _, k := range keys[:3] { fmt.Println(k, freq[k]) } // go 3 / and 2 / is 2

// 6
// m 是 nil map：读取、delete、len 安全，但写入 m["a"]=1 会 panic。
// 修复一：m := make(map[string]int)
// 修复二：m := map[string]int{}
```

</details>

---

**下一章** → [`05-函数闭包与defer.md`](../05-函数闭包与defer/05-函数闭包与defer.md)
