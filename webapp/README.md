# GoLearn Web · 边读讲义，边写、调、跑 Go

一个**完全本地运行**的小型 Web 应用，把 `D:\xjh\golearning` 里的 19 章 Go 教程变成交互式学习台：

- **左半边**：排版好的讲义（标题层级、代码高亮、表格、折叠答案、大纲导航、章节跳转），代码块可一键复制；完整可运行的示例还能「运行看看」，在独立临时模块里直接跑出真实输出。
- **右半边**：基于 CodeMirror 6 的 Go 编辑器 + 终端 + 调试面板。改代码、格式化、运行、跑测试、`go vet`、下断点、单步、看变量、看调用栈，都不用离开浏览器。
- **只读原件，编辑副本**：你的修改写入私有工作区，教程原始文件永远不被改动，随时可一键重置。
- **学习进度**：每章可标记「已完成」，进度保存在本机，顶部显示完成比例。

## 启动

双击 `start.cmd`（或在本目录执行下面的命令）：

```powershell
cd D:\xjh\golearning\webapp
.\start.cmd                      # 自动打开浏览器：http://127.0.0.1:4780
.\bin\golearn-web.exe -open      # 等价写法；不带 -open 则只启动服务
```

- 你的 Go 安装在 `D:\xjh\go\go`，程序默认使用它（`-goroot` 可覆盖；`-goroot` 留空时会尝试 PATH 里的 `go`）。
- 服务只监听 `127.0.0.1`，需要本机已经安装 Go；Delve 调试器已随应用附带，无需额外安装（见「调试」一节的说明）。
- 启动后终端会打印实际地址、Go 版本、章节数量和工作区位置。`Ctrl+C` 停止服务（会一并终止仍在运行的程序和调试会话）。

常用参数：

| 参数 | 作用 |
| --- | --- |
| `-addr 127.0.0.1:4780` | 监听地址；默认端口被占用时自动尝试 4781–4785 |
| `-goroot D:\xjh\go\go` | Go 安装目录（含 `bin\go.exe`）；也可用环境变量 `GOLEARN_GOROOT` |
| `-root D:\xjh\golearning` | 教程根目录；默认从可执行文件位置向上查找 |
| `-data <目录>` | 数据目录；默认 `%LOCALAPPDATA%\GoLearn`，可用 `GOLEARN_DATA` 覆盖 |
| `-dlv <路径>` | Delve 调试器可执行文件；默认使用随附的 `tools\bin\dlv.exe` |
| `-open` | 启动后打开默认浏览器 |

## 怎么用

1. 从左侧目录选一章（共 5 个分组 19 章），讲义在左边阅读；「本节目录」可以先扫一遍大纲再跳转。
2. 右边是这一章代码的**私有副本**。`main.go` 默认打开，多文件章节（如第 10 章、18/19 的实战项目）可在文件标签间切换。
3. 直接改代码——停止输入约半秒后**自动保存**，文件名旁的圆点表示尚未保存；`Ctrl+S` 立即保存。
4. 点 **运行**（`go run .`）、**测试**（`go test -count=1 ./...`）、**vet**（`go vet ./...`），输出实时流式打印在下面终端；运行中再点一次「停止」会结束整个进程树。
5. 参数栏可填程序参数（如第 18 章待办 CLI：`-file C:\Temp\todo-demo.json add "学习 Go"`、`-file C:\Temp\todo-demo.json list`；`"..."` 和 `'...'` 都支持，按 `Enter` 运行）。
6. **格式化** 调用 `gofmt` 重写副本里所有 Go 文件；**重置** 丢弃副本修改、恢复为教程原始代码。
7. 讲义里的 304 个 Go 代码块中，凡是带 `package main` 和 `func main` 的完整程序都有「运行看看」按钮：它在一个用完即删的**独立临时模块**里编译运行，不会改动你的工作区副本；超过 10 秒自动终止，输出上限 128 KB。

### 调试（断点 · 单步 · 变量 · 调用栈）

- **下断点**：在编辑器行号左侧的窄栏点击可执行代码行（红点），再点一次取消。空行、注释行会给出提示而不会误设；断点按章节保存在浏览器 localStorage，刷新或切换章节后仍在。
- **启动**：点工具栏的 **调试**。应用先用 `go build -gcflags "all=-N -l"` 编译一份关闭内联与优化的调试版本，再由随附的 Delve（DAP 协议）启动。程序自动运行到第一个命中的断点，编辑器会跳转到该文件、高亮暂停行（黄色），并自动切到「变量与调用栈」面板。
- **暂停在断点时**：底部面板左侧是调用栈（`当前` 标记最内层用户代码帧），右侧是当前帧的局部变量。切片、结构体、map、指针等可展开（点 ▸）；变量值就是暂停那一刻的状态。
- **继续运行**：工具栏上的调试按钮此时变成 **继续**；或点调试控制条里的「继续」。
- **单步**：
  - `跳过`（F10）——执行当前行，不进入函数调用；循环里反复按可以看到计数器/累加器逐次变化。
  - `进入`（F11）——进入当前行调用的函数（例如从 `main` 进入泛型函数 `Sum[T]`）。
  - `跳出`（Shift+F11）——执行完当前函数回到调用者。
- **暂停 / 停止**：程序运行中可按 `暂停`（F6）；如果线程正停在标准库或运行时（例如 `time.Sleep` / `runtime.gopark`），应用会把栈帧定位到你自己的代码，并显示在调用栈里（标识为「你的代码」），变量也取自那一帧。`停止`（Shift+F5）结束调试会话并清理调试进程与临时二进制。
- **重新开始**：程序退出后断点仍然保留，再点一次「重新调试」即用最新代码重新编译启动。若代码有编译错误，调试构建失败时会在终端显示编译器原文，并在编辑器上方给出提示，不会进入半启动状态。

> 关于 Delve：`tools\bin\dlv.exe` 是用 `go install github.com/go-delve/delve/cmd/dlv@v1.27.2` 预先安装好的（仅调试功能需要它；不用调试时可以删掉，其余功能不受影响）。它在 Go 1.27.5 Windows 上工作正常。本应用把 Delve 当子进程管理，只监听 `127.0.0.1` 的随机端口，退出时清理。
>
> 调试计时类示例的提示：断点暂停时，程序的墙钟时间仍在流逝。像第 19 章那样带真实超时、并发断言的示例，单步太久可能让某个断言（例如「两次都超时」）因为超时阈值已过而得到不同结果——这是被调试程序自身的计时行为，不是调试器出错；界面会如实显示程序非零退出并保留输出。

### 恢复与安全边界

- 编辑只发生在 `%LOCALAPPDATA%\GoLearn\workspaces\<章节号>\`（可用 `-data` 改位置）；教程目录的 `main.go`、`go.mod` 等原件只读使用，复制时也把 `_test.go`、子包、`assets/` 一并带入，所以多文件章节和测试都能直接跑。讲义 Markdown 本身不会被复制进工作区。
- 每次保存先写临时文件再原子替换；运行/测试/调试前会自动先把未保存的修改落盘，保存失败时不会拿旧代码去跑。
- 修改的文件名限制在工作区内的 `.go` 文件；API 只接受固定的 `run/test/vet/format/reset/debug` 操作，不能执行任意命令；程序参数只作为被运行程序的参数传递。
- 标题栏下方「保存状态」会显示「保存中… / 已保存 / 保存失败」。

### 键盘快捷键

| 快捷键 | 作用 |
| --- | --- |
| `Ctrl+S` | 立即保存（平时自动保存） |
| `F5` / `Shift+F5` | 暂停时继续 / （Shift+F5）停止调试 |
| `F6` | 暂停正在运行的程序 |
| `F10` / `F11` / `Shift+F11` | 单步跳过 / 进入 / 跳出（仅当程序停在断点时生效） |
| `Esc` | 关闭本节目录浮层 |

## 界面速览

- **顶栏**：应用名、移动端「讲义/代码」切换、学习进度条（已完成/总数）、当前 Go 工具链版本（悬停显示完整路径）。
- **左侧目录**：5 个分组可折叠，每章前有编号，完成后显示 ✓；顶部复选框显示每组完成 n/m。窄屏（≤1240px）目录收进抽屉，由左上角按钮打开。
- **讲义区**：暖色纸张风格；节标题带彩色标识，折叠答案用 `<details>` 原生展开；页脚有「标记为已完成」卡片和上一章/下一章按钮。
- **工作台**：文件名标签（未保存圆点、测试文件橙色标识、子包紫色标识）、保存状态、格式化/重置、工具按钮组（运行/测试/vet/调试）、调试控制条（继续/暂停/跳过/进入/跳出/停止）、参数栏、编辑器、可拖拽分隔条（双击恢复默认）、底部终端/调试面板。
- **移动端**：≤920px 时顶栏出现「讲义 / 代码」切换，一次只看一块，两边都保持 DOM 在线（编辑器、终端状态不丢）；运行与调试同样可用。

## 自行构建

需要：Go 1.25+、Node.js 20+（仅构建前端时需要；运行时不需要 Node）。`node_modules` 已安装；改了前端源码后重新打包即可。

```powershell
cd D:\xjh\golearning\webapp
npm install                 # 还原前端依赖（已有 node_modules 可跳过）
npm run build               # esbuild 打包到 internal/server/web_dist（会被 Go 嵌入二进制）
$env:GOWORK = "off"         # webapp 是独立模块，同时也在根 go.work 里；关掉 GOWORK 更稳妥
go test ./...               # 后端单元 + 集成测试（会调用真实 Go 工具链与 Delve）
go build -o bin\golearn-web.exe .
```

- 实时开发：`npm run watch` 持续打包到 `internal/server/web_dist`，然后 `go run . -static internal/server/web_dist -data data\dev`（`-static` 从磁盘提供前端，不必每次重新编译 Go）。
- 类型检查：`npx tsc --noEmit -p tsconfig.json`。
- 调试器重新安装（可选）：`go install github.com/go-delve/delve/cmd/dlv@v1.27.2` 后把生成的 `dlv.exe` 放到 `tools\bin\`。

### 自动化验证

`tools\e2e\` 下是 Playwright 冒烟/边界测试（使用本机 Chrome，`GOLEARN_URL` 可指定被测地址）：

```powershell
# 先让服务跑在 127.0.0.1:4790 并带独立数据目录（避免污染默认数据）
.\bin\golearn-web.exe -addr 127.0.0.1:4790 -root D:\xjh\golearning -data data\dev
node tools\e2e\smoke.mjs      # 42+ 项：19 章逐章运行、编辑保存、测试/vet、片段运行、断点/单步/变量、编译错误、重置、目录等
node tools\e2e\edge.mjs       # 57 项：多文件编辑、变量展开、暂停/停止、切章后恢复调试、移动端布局与抽屉等
node tools\e2e\robust.mjs     # 19 项：连续多轮调试重启、跨文件断点（第 19 章）、退出清理
node tools\e2e\pause.mjs      # 暂停运行中的调试进程并定位到用户栈帧
```

后端测试不依赖浏览器：`go test ./...` 覆盖课程发现、工作区隔离与重置、参数解析、进度持久化、HTTP API、SSE 流式输出（含 UTF-8 边界、1 MB 截断、停止进程树）以及真实 Delve 会话。

## 目录结构

```
webapp/
├─ main.go                  入口：解析参数、装配各组件、启动 HTTP 服务、优雅退出
├─ start.cmd                双击启动并打开浏览器
├─ bin/golearn-web.exe      已构建好的可执行文件（内嵌前端）
├─ internal/
│  ├─ catalog/              扫描教程目录，生成分组/章节
│  ├─ workspace/            每章私有副本：首次播种、读写 .go 文件、gofmt、重置、防路径穿越
│  ├─ runner/               运行 go run / test / vet、流式输出、30 秒预算、停止进程树、片段运行
│  ├─ debugger/             Delve DAP 客户端与会话管理（构建、断点、单步、栈帧/变量、输出）
│  ├─ progress/             progress.json 读写
│  └─ server/               HTTP API + SSE + 内嵌静态资源（web_dist 由 esbuild 生成）
├─ web/                     前端源码：index.html、assets/app.css、src/*.ts（CodeMirror 6）
├─ tools/bin/dlv.exe        随附的 Delve 调试器
├─ tools/e2e/               Playwright 端到端测试脚本与截图
├─ data/                     仅开发/测试使用的数据目录（可整目录删除）
├─ go.mod / package.json / build.mjs / tsconfig.json
```

## HTTP API 一览（供二次开发）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | Go 版本、路径、调试器是否可用 |
| GET | `/api/course` | 分组与章节元数据 |
| GET | `/api/chapters/{id}/lecture` | 讲义 Markdown 原文 |
| GET/PUT | `/api/chapters/{id}/files[/{name}]` | 列出/读取/保存工作区 Go 文件（PUT 请求体 `{"content": "..."}`） |
| POST | `/api/chapters/{id}/format` | 对副本运行 gofmt，返回改动文件与最新内容 |
| POST | `/api/chapters/{id}/reset` | 停止本章任务并恢复原始代码 |
| POST | `/api/chapters/{id}/run` | `{"action":"run|test|vet","args":"..."}` 启动任务（run/test 可带参数） |
| POST | `/api/chapters/{id}/stop` | 停止当前运行与调试 |
| GET | `/api/chapters/{id}/run`、`/run/output` | 最新任务快照 / 文本输出 |
| GET | `/api/chapters/{id}/events` | SSE：`hello`、`run:started`、`run:output`、`run:done`、`debug:*` |
| POST | `/api/chapters/{id}/debug/start` | `{"file":"main.go","lines":[..],"breakpoints":{"main.go":[..]},"args":""}` |
| GET | `/api/chapters/{id}/debug` | 调试会话快照（状态、栈帧、变量、activeFrame 等） |
| PUT | `/api/chapters/{id}/debug/breakpoints` | 更新某文件的断点并返回验证结果 |
| POST | `/api/chapters/{id}/debug/command`、`/debug/variables`、`/debug/stop` | 继续/暂停/单步、展开子变量、结束会话 |
| POST | `/api/snippets/run` | `{"code":"..."}` 在独立临时模块运行完整 Go 程序 |
| GET/PUT | `/api/progress`、`/api/progress/{id}` | 读取 / 设置学习进度 |

## 已验证的环境

本机 Windows + Go 1.27.5 (`windows/amd64`) + Chrome（Playwright 无头模式）+ Delve 1.27.2。四套浏览器脚本（`smoke` 61 项、`edge` 57 项、`robust` 19 项、`pause` 8 项断言）与 `go test ./...` 均已通过；19 章配套程序全部可在界面中运行成功（第 18 章为真实 CLI，无参数时按设计打印用法并以退出码 2 结束，脚本用 `-file <临时文件> list` 运行它）。
