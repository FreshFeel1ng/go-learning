// todo 是一个零依赖的待办清单命令行工具。
//
// 在项目目录运行：
//
//	go run . -file demo.json add "学习 Go"
//	go run . -file demo.json list
//	go run . -file demo.json done 1
//	go run . -file demo.json delete 1
package main

import (
	"os"

	"golearning/todo/internal/cli"
)

func main() {
	// main 只做一件事：把 os.Args 交给可测试的 cli.Run，并用退出码表达成败。
	code := cli.Run(os.Args[1:], os.Stdout, os.Stderr)
	os.Exit(code)
}
