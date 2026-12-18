package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runCLI 是测试辅助：用临时数据文件执行一次命令，返回退出码、stdout、stderr。
func runCLI(t *testing.T, file string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	full := append([]string{"-file", file}, args...)
	code := Run(full, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestEndToEndFlow(t *testing.T) {
	file := filepath.Join(t.TempDir(), "todo.json")

	if code, out, errOut := runCLI(t, file, "add", "学习 Go"); code != 0 || !strings.Contains(out, "已添加 #1 学习 Go") || errOut != "" {
		t.Fatalf("add 失败: code=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, _ := runCLI(t, file, "add", "-priority", "high", "写报告"); code != 0 || !strings.Contains(out, "已添加 #2 写报告") {
		t.Fatalf("add high 失败: code=%d out=%q", code, out)
	}

	// 默认 list 只显示未完成，高优先级在前
	code, out, _ := runCLI(t, file, "list")
	if code != 0 {
		t.Fatalf("list code = %d", code)
	}
	if !strings.Contains(out, "写报告") || !strings.Contains(out, "学习 Go") {
		t.Errorf("list 输出缺少任务:\n%s", out)
	}
	if strings.Index(out, "写报告") > strings.Index(out, "学习 Go") {
		t.Errorf("高优先级应排在前面:\n%s", out)
	}

	// 标记完成
	if code, out, _ := runCLI(t, file, "done", "1"); code != 0 || !strings.Contains(out, "已完成 #1 学习 Go") {
		t.Fatalf("done 失败: code=%d out=%q", code, out)
	}
	// 默认列表不再显示已完成
	_, out, _ = runCLI(t, file, "list")
	if strings.Contains(out, "学习 Go") || !strings.Contains(out, "写报告") {
		t.Errorf("默认 list 应隐藏已完成任务:\n%s", out)
	}
	// -all 显示且带 [x]
	_, out, _ = runCLI(t, file, "list", "-all")
	if !strings.Contains(out, "[x]") || !strings.Contains(out, "学习 Go") {
		t.Errorf("list -all 应包含已完成标记:\n%s", out)
	}

	// 删除
	if code, out, _ := runCLI(t, file, "delete", "2"); code != 0 || !strings.Contains(out, "已删除 #2") {
		t.Fatalf("delete 失败: code=%d out=%q", code, out)
	}
	code, out, _ = runCLI(t, file, "list", "-all")
	if strings.Contains(out, "写报告") || !strings.Contains(out, "学习 Go") {
		t.Errorf("删除后列表不对:\n%s", out)
	}

	// 清除已完成
	if code, out, _ := runCLI(t, file, "clear"); code != 0 || !strings.Contains(out, "已清除 1 条") {
		t.Fatalf("clear 失败: code=%d out=%q", code, out)
	}
	_, out, _ = runCLI(t, file, "list", "-all")
	if !strings.Contains(out, "还没有任何待办") {
		t.Errorf("清空后应提示没有待办:\n%s", out)
	}
}

func TestEmptyListMessages(t *testing.T) {
	file := filepath.Join(t.TempDir(), "todo.json")
	code, out, _ := runCLI(t, file, "list")
	if code != 0 || !strings.Contains(out, "没有未完成的待办") {
		t.Errorf("空列表提示: code=%d out=%q", code, out)
	}
	code, out, _ = runCLI(t, file, "list", "-all")
	if code != 0 || !strings.Contains(out, "还没有任何待办") {
		t.Errorf("空 -all 提示: code=%d out=%q", code, out)
	}
}

func TestExitCodesAndErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "todo.json")
	runCLI(t, file, "add", "existing")

	tests := []struct {
		name      string
		args      []string
		wantCode  int
		wantInErr string
	}{
		{"done 不存在的 ID", []string{"done", "99"}, 1, "没有 ID 为 99 的待办"},
		{"done 非数字", []string{"done", "abc"}, 2, "无效的 ID"},
		{"done 零", []string{"done", "0"}, 2, "无效的 ID"},
		{"done 缺参数", []string{"done"}, 2, "用法"},
		{"delete 不存在", []string{"delete", "77"}, 1, "没有 ID 为 77 的待办"},
		{"add 空标题", []string{"add", "   "}, 1, "标题不能为空"},
		{"add 标题带引号", []string{"add", "学习 Go 接口"}, 0, ""},
		{"add 缺标题", []string{"add"}, 2, "用法"},
		{"add 多参数", []string{"add", "a", "b"}, 2, "用法"},
		{"未知命令", []string{"frobnicate"}, 2, "未知命令"},
		{"未知 flag", []string{"list", "-bogus"}, 2, ""},
		{"list 多余参数", []string{"list", "extra"}, 2, "用法"},
		{"非法优先级", []string{"add", "-priority", "urgent", "x"}, 1, "无效的优先级"},
		{"clear 带参数", []string{"clear", "now"}, 2, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, errOut := runCLI(t, file, tt.args...)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d (stderr=%q)", code, tt.wantCode, errOut)
			}
			if tt.wantInErr != "" && !strings.Contains(errOut, tt.wantInErr) {
				t.Errorf("stderr = %q, want 包含 %q", errOut, tt.wantInErr)
			}
		})
	}
}

func TestNoArgsAndHelp(t *testing.T) {
	file := filepath.Join(t.TempDir(), "todo.json")
	// 无命令：显示用法并返回 2
	var out, errOut bytes.Buffer
	if code := Run(nil, &out, &errOut); code != 2 || !strings.Contains(out.String(), "用法") {
		t.Errorf("无参数: code=%d out=%q", code, out.String())
	}
	// help 子命令：返回 0
	out.Reset()
	if code := Run([]string{"help"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "add") {
		t.Errorf("help: code=%d", code)
	}
	// -h 全局：flag 的 ErrHelp，也显示用法并返回 0
	out.Reset()
	if code := runCLIQuiet(&out, "-h"); code != 0 {
		t.Errorf("-h: code=%d", code)
	}
	_ = file
}

func runCLIQuiet(out *bytes.Buffer, args ...string) int {
	var errOut bytes.Buffer
	return Run(args, out, &errOut)
}

func TestCorruptedDataFileReportsError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bad.json")
	if err := writeFile(file, "not json at all"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"list"}, {"add", "x"}, {"done", "1"}} {
		code, out, errOut := runCLI(t, file, args...)
		if code != 1 || out != "" || !strings.Contains(errOut, "损坏") {
			t.Errorf("%v: code=%d out=%q err=%q", args, code, out, errOut)
		}
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}
