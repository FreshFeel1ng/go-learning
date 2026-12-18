package main

import (
	"fmt"
	"strconv"
	"testing"
)

// ─────────────────────────────────────────────
// 基准测试：Go 1.24+ 推荐 b.Loop()
// 运行：go test ./... -bench . -benchmem
// 只快速验证：go test ./... -bench . -benchtime=50x

func BenchmarkJoinByConcat(b *testing.B) {
	parts := makeBenchParts()
	for b.Loop() {
		_ = joinByConcat(parts)
	}
}

func BenchmarkJoinByBuilder(b *testing.B) {
	parts := makeBenchParts()
	for b.Loop() {
		_ = joinByBuilder(parts)
	}
}

func BenchmarkAppendNoPrealloc(b *testing.B) {
	for b.Loop() {
		_ = appendNoPrealloc(1000)
	}
}

func BenchmarkAppendPrealloc(b *testing.B) {
	for b.Loop() {
		_ = appendPrealloc(1000)
	}
}

func BenchmarkFormatWithPool(b *testing.B) {
	for b.Loop() {
		_ = formatWithPool(50)
	}
}

func BenchmarkSprintf(b *testing.B) {
	// 对比 fmt.Sprintf vs strconv.AppendInt：拼 3 个整数
	for b.Loop() {
		_ = fmt.Sprintf("%d,%d,%d", 1, 2, 3)
	}
}

func BenchmarkAppendInt(b *testing.B) {
	for b.Loop() {
		var buf []byte
		buf = strconv.AppendInt(buf, 1, 10)
		buf = append(buf, ',')
		buf = strconv.AppendInt(buf, 2, 10)
		buf = append(buf, ',')
		buf = strconv.AppendInt(buf, 3, 10)
		_ = string(buf)
	}
}

func makeBenchParts() []string {
	parts := make([]string, 0, 500)
	for i := 0; i < 500; i++ {
		parts = append(parts, fmt.Sprintf("item-%d", i))
	}
	return parts
}

// 普通测试：保证优化前后的函数输出一致（防止“优化”改坏行为）
func TestJoinEquivalent(t *testing.T) {
	parts := makeBenchParts()
	if joinByConcat(parts) != joinByBuilder(parts) {
		t.Fatal("两种拼接结果不一致")
	}
}

func TestAppendEquivalent(t *testing.T) {
	a, b := appendNoPrealloc(200), appendPrealloc(200)
	if len(a) != len(b) {
		t.Fatalf("长度不一致: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("下标 %d 不一致: %d vs %d", i, a[i], b[i])
		}
	}
	if cap(b) != 200 {
		t.Fatalf("appendPrealloc 容量应为 200，实际 %d", cap(b))
	}
}

func TestParseFlags(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{"默认值", nil, false},
		{"指定端口", []string{"-addr", ":9000"}, false},
		{"非法 workers", []string{"-workers", "0"}, true},
		{"未知参数", []string{"-nope"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseFlags(tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseFlags(%v) err = %v, wantErr %v", tt.args, err, tt.wantErr)
			}
		})
	}
}
