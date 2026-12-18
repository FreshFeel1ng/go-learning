package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"golearning/scripts/runall"
)

// 用法：在项目根目录执行
//
//	go run ./scripts              # 依次运行 01~04 章的所有 main.go
//	go run ./scripts -test        # 对 01~04 章运行 go test
//	go run ./scripts -vet         # 对全仓库运行 go vet
//	go run ./scripts -only 11     # 只运行名字包含 11 的章节
//	cd 05-项目实战/18-待办清单CLI && go run .   # 实战项目单独运行
func main() {
	mode := flag.String("mode", "run", "run | test | vet")
	only := flag.String("only", "", "只处理路径包含该字符串的章节")
	timeout := flag.Duration("timeout", 60*time.Second, "每个章节的超时时间")
	verbose := flag.Bool("v", true, "失败时打印输出")
	flag.Parse()

	root, err := os.Getwd()
	if err != nil {
		fmt.Println("获取当前目录失败：", err)
		os.Exit(1)
	}

	switch *mode {
	case "run", "test":
		chapters, err := runall.Discover(root, runall.DefaultDirs)
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		if *only != "" {
			filtered := chapters[:0]
			for _, c := range chapters {
				if strings.Contains(c.Name, *only) {
					filtered = append(filtered, c)
				}
			}
			chapters = filtered
		}
		fmt.Printf("共 %d 个章节，模式：%s\n\n", len(chapters), *mode)
		results := runall.RunChapter(root, runall.Mode(*mode), chapters, nil, *timeout)
		failed := runall.Summary(os.Stdout, results, *verbose)
		fmt.Println(strings.Repeat("─", 48))
		if failed == 0 {
			fmt.Printf("🎉 全部 %d 个章节通过\n", len(results))
			return
		}
		fmt.Printf("有 %d 个章节失败\n", failed)
		os.Exit(1)
	case "vet":
		results := runall.VetAll(root)
		failed := runall.Summary(os.Stdout, results, *verbose)
		fmt.Println(strings.Repeat("─", 48))
		if failed == 0 {
			fmt.Printf("🎉 go vet 全部通过（%d 个目录）\n", len(results))
			return
		}
		fmt.Printf("有 %d 个目录 vet 失败\n", failed)
		os.Exit(1)
	default:
		fmt.Println("未知 mode：", *mode)
		os.Exit(2)
	}
}
