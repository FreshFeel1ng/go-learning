// Package cli 解析命令行并驱动 todo.Store。
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golearning/todo/internal/todo"
)

const usage = `todo - 一个简单的待办清单工具

用法：
  todo [全局选项] <命令> [命令选项] [参数]

命令：
  add [-priority high|normal] <标题>   新增待办
  list [-all]                          列出未完成的待办（-all 显示全部）
  done <id>                            标记为已完成
  delete <id>                          删除待办
  clear                                清除所有已完成的待办

全局选项：
  -file string   数据文件路径（默认 "todo.json"）

示例：
  todo add "学习 Go 接口"
  todo add -priority high "周五前提交报告"
  todo list
  todo list -all
  todo done 1
  todo delete 1
`

// Run 是 CLI 的入口：args 不含程序名，输出写到 out，错误写到 errOut，返回进程退出码。
func Run(args []string, out, errOut io.Writer) int {
	code, err := run(args, out)
	if err != nil {
		fmt.Fprintln(errOut, "错误:", err)
		return code
	}
	return 0
}

// run 返回 (退出码, error)。用户输入/业务错误用退出码 1；用法错误用 2。成功为 0。
func run(args []string, out io.Writer) (int, error) {
	// 全局选项必须写在命令前面：todo -file x.json add "hi"
	global := flag.NewFlagSet("todo", flag.ContinueOnError)
	global.SetOutput(io.Discard) // 我们自己控制错误输出格式
	global.Usage = func() {}
	file := global.String("file", "todo.json", "数据文件路径")
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(out, usage)
			return 0, nil
		}
		return 2, fmt.Errorf("参数错误: %v\n运行 todo -h 查看用法", err)
	}
	rest := global.Args()
	if len(rest) == 0 {
		fmt.Fprint(out, usage)
		return 2, errors.New("缺少命令")
	}
	cmd, cmdArgs := rest[0], rest[1:]

	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return 0, nil
	case "add":
		fs := newFlagSet("add")
		prio := fs.String("priority", "normal", "优先级：normal 或 high")
		if err := fs.Parse(cmdArgs); err != nil {
			return 2, err
		}
		if fs.NArg() != 1 {
			return 2, errors.New(`用法: todo add [-priority high|normal] <标题>（标题含空格请用引号）`)
		}
		priority, err := todo.ParsePriority(*prio)
		if err != nil {
			return 1, err
		}
		store, err := todo.NewStore(*file)
		if err != nil {
			return 1, err
		}
		task, err := store.Add(fs.Arg(0), priority)
		if err != nil {
			if errors.Is(err, todo.ErrEmptyTitle) {
				return 1, errors.New("标题不能为空")
			}
			return 1, err
		}
		fmt.Fprintf(out, "已添加 #%d %s\n", task.ID, task.Title)
		return 0, nil
	case "list":
		fs := newFlagSet("list")
		all := fs.Bool("all", false, "显示已完成的待办")
		if err := fs.Parse(cmdArgs); err != nil {
			return 2, err
		}
		if fs.NArg() != 0 {
			return 2, errors.New("用法: todo list [-all]")
		}
		store, err := todo.NewStore(*file)
		if err != nil {
			return 1, err
		}
		printList(out, store.List(*all), *all)
		return 0, nil
	case "done":
		id, err := parseID("done", cmdArgs)
		if err != nil {
			return 2, err
		}
		store, err := todo.NewStore(*file)
		if err != nil {
			return 1, err
		}
		task, err := store.Done(id)
		if err != nil {
			if errors.Is(err, todo.ErrNotFound) {
				return 1, fmt.Errorf("没有 ID 为 %d 的待办", id)
			}
			return 1, err
		}
		fmt.Fprintf(out, "已完成 #%d %s\n", task.ID, task.Title)
		return 0, nil
	case "delete":
		id, err := parseID("delete", cmdArgs)
		if err != nil {
			return 2, err
		}
		store, err := todo.NewStore(*file)
		if err != nil {
			return 1, err
		}
		if err := store.Delete(id); err != nil {
			if errors.Is(err, todo.ErrNotFound) {
				return 1, fmt.Errorf("没有 ID 为 %d 的待办", id)
			}
			return 1, err
		}
		fmt.Fprintf(out, "已删除 #%d\n", id)
		return 0, nil
	case "clear":
		if len(cmdArgs) != 0 {
			return 2, errors.New("用法: todo clear")
		}
		store, err := todo.NewStore(*file)
		if err != nil {
			return 1, err
		}
		n, err := store.ClearDone()
		if err != nil {
			return 1, err
		}
		fmt.Fprintf(out, "已清除 %d 条已完成的待办\n", n)
		return 0, nil
	default:
		return 2, fmt.Errorf("未知命令 %q\n运行 todo -h 查看用法", cmd)
	}
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

func parseID(cmd string, args []string) (int, error) {
	if len(args) != 1 {
		return 0, fmt.Errorf("用法: todo %s <id>", cmd)
	}
	id, err := strconv.Atoi(args[0])
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("无效的 ID %q：必须为正整数", args[0])
	}
	return id, nil
}

func printList(out io.Writer, tasks []todo.Task, all bool) {
	if len(tasks) == 0 {
		if all {
			fmt.Fprintln(out, "还没有任何待办，使用 todo add <标题> 添加一条吧")
		} else {
			fmt.Fprintln(out, "没有未完成的待办 🎉")
		}
		return
	}
	fmt.Fprintf(out, "%-4s %-6s %-6s %s\n", "ID", "状态", "优先级", "标题")
	fmt.Fprintln(out, strings.Repeat("-", 40))
	for _, t := range tasks {
		status := "[ ]"
		if t.Done {
			status = "[x]"
		}
		prio := "普通"
		if t.Priority == todo.PriorityHigh {
			prio = "高"
		}
		fmt.Fprintf(out, "%-4d %-6s %-6s %s\n", t.ID, status, prio, t.Title)
	}
}
