package todo

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fixedNow() time.Time { return time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC) }

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(filepath.Join(t.TempDir(), "todo.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	s.SetClock(fixedNow)
	return s
}

func TestAddAndList(t *testing.T) {
	s := newTestStore(t)

	first, err := s.Add("  学习 Go  ", PriorityNormal)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if first.ID != 1 || first.Title != "学习 Go" {
		t.Errorf("first = %+v, want ID=1 Title=学习 Go (标题应去除首尾空白)", first)
	}
	if !first.CreatedAt.Equal(fixedNow()) {
		t.Errorf("CreatedAt = %v, want %v", first.CreatedAt, fixedNow())
	}
	if first.Done || first.DoneAt != nil {
		t.Errorf("新任务不应是已完成: %+v", first)
	}

	second, err := s.Add("写报告", PriorityHigh)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if second.ID != 2 {
		t.Errorf("second.ID = %d, want 2", second.ID)
	}

	list := s.List(false)
	if len(list) != 2 {
		t.Fatalf("List 长度 = %d, want 2", len(list))
	}
	// 高优先级排前面，其次按 ID
	if list[0].ID != 2 || list[1].ID != 1 {
		t.Errorf("排序结果 = [%d %d], want [2 1]（高优先级在前）", list[0].ID, list[1].ID)
	}
}

func TestAddEmptyTitle(t *testing.T) {
	s := newTestStore(t)
	for _, title := range []string{"", "   ", "\t\n"} {
		if _, err := s.Add(title, PriorityNormal); !errors.Is(err, ErrEmptyTitle) {
			t.Errorf("Add(%q) err = %v, want ErrEmptyTitle", title, err)
		}
	}
	if len(s.Tasks) != 0 || s.NextID != 1 {
		t.Errorf("失败的 Add 不应改变状态: tasks=%d next=%d", len(s.Tasks), s.NextID)
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Errorf("失败的 Add 不应创建数据文件: err=%v", err)
	}
}

func TestPersistenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "todo.json")
	s, _ := NewStore(path)
	s.SetClock(fixedNow)
	if _, err := s.Add("任务一", PriorityNormal); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("任务二", PriorityHigh); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Done(1); err != nil {
		t.Fatal(err)
	}

	// 模拟程序重启：重新打开同一个文件
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatalf("重新打开失败: %v", err)
	}
	if reopened.NextID != 3 {
		t.Errorf("NextID = %d, want 3", reopened.NextID)
	}
	if len(reopened.Tasks) != 2 {
		t.Fatalf("Tasks 数量 = %d, want 2", len(reopened.Tasks))
	}
	done, err := reopened.Get(1)
	if err != nil {
		t.Fatal(err)
	}
	if !done.Done || done.DoneAt == nil || !done.DoneAt.Equal(fixedNow()) {
		t.Errorf("任务一的完成状态未持久化: %+v", done)
	}
	// 继续添加不应复用旧 ID
	next, err := reopened.Add("任务三", "")
	if err != nil {
		t.Fatal(err)
	}
	if next.ID != 3 {
		t.Errorf("重启后 NextID 应接着 3，得到 %d", next.ID)
	}
	if next.Priority != PriorityNormal {
		t.Errorf("空优先级应默认为 normal，得到 %q", next.Priority)
	}

	// 文件必须是合法 JSON 且没有残留临时文件
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || data[0] != '{' {
		t.Errorf("数据文件内容异常: %q", data)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "todo.json" {
		t.Errorf("目录里不应残留临时文件: %v", entries)
	}
}

func TestListFiltersDone(t *testing.T) {
	s := newTestStore(t)
	s.Add("a", PriorityNormal)
	s.Add("b", PriorityNormal)
	s.Done(1)

	if got := s.List(false); len(got) != 1 || got[0].ID != 2 {
		t.Errorf("List(false) = %+v, want 只有 #2", got)
	}
	if got := s.List(true); len(got) != 2 {
		t.Errorf("List(true) 长度 = %d, want 2", len(got))
	}
}

func TestDoneIdempotent(t *testing.T) {
	s := newTestStore(t)
	s.Add("a", PriorityNormal)
	calls := 0
	clock := func() time.Time { calls++; return fixedNow().Add(time.Duration(calls) * time.Hour) }
	s.SetClock(clock)

	task, err := s.Done(1)
	if err != nil {
		t.Fatal(err)
	}
	firstDoneAt := *task.DoneAt
	// 第二次 done：幂等，完成时间不变
	task2, err := s.Done(1)
	if err != nil {
		t.Fatal(err)
	}
	if !task2.DoneAt.Equal(firstDoneAt) {
		t.Errorf("重复标记不应修改 DoneAt: %v → %v", firstDoneAt, *task2.DoneAt)
	}
}

func TestDoneNotFound(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Done(42); !errors.Is(err, ErrNotFound) {
		t.Errorf("Done(42) err = %v, want ErrNotFound", err)
	}
}

func TestDelete(t *testing.T) {
	s := newTestStore(t)
	for _, title := range []string{"a", "b", "c"} {
		s.Add(title, PriorityNormal)
	}
	if err := s.Delete(2); err != nil {
		t.Fatal(err)
	}
	list := s.List(true)
	if len(list) != 2 || list[0].Title != "a" || list[1].Title != "c" {
		t.Errorf("删除后剩余 = %+v", list)
	}
	if err := s.Delete(999); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete 不存在 ID err = %v, want ErrNotFound", err)
	}
	// 已删除的 ID 不复用
	next, _ := s.Add("d", PriorityNormal)
	if next.ID != 4 {
		t.Errorf("删除后新任务 ID = %d, want 4（不复用已删除 ID）", next.ID)
	}
	// 内存与磁盘一致
	reopened, _ := NewStore(s.path)
	if got := reopened.List(true); len(got) != 3 || got[1].Title != "c" || got[2].Title != "d" {
		t.Errorf("重新加载结果 = %+v", got)
	}
}

func TestClearDone(t *testing.T) {
	s := newTestStore(t)
	for _, title := range []string{"a", "b", "c", "d"} {
		s.Add(title, PriorityNormal)
	}
	s.Done(1)
	s.Done(3)
	n, err := s.ClearDone()
	if err != nil || n != 2 {
		t.Fatalf("ClearDone = %d, %v; want 2, nil", n, err)
	}
	left := s.List(true)
	if len(left) != 2 || left[0].ID != 2 || left[1].ID != 4 {
		t.Errorf("清除后剩余 = %+v", left)
	}
	// 没有已完成任务时返回 0 不报错
	n, err = s.ClearDone()
	if err != nil || n != 0 {
		t.Errorf("第二次 ClearDone = %d, %v; want 0, nil", n, err)
	}
}

func TestCorruptedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	os.WriteFile(path, []byte(`{"tasks": [ this is not json`), 0o644)
	_, err := NewStore(path)
	if !errors.Is(err, ErrCorrupted) {
		t.Errorf("NewStore 对损坏文件 err = %v, want ErrCorrupted", err)
	}
}

func TestEmptyFileTreatedAsEmptyStore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.json")
	os.WriteFile(path, []byte("  \n"), 0o644)
	s, err := NewStore(path)
	if err != nil {
		t.Fatalf("空文件不应报错: %v", err)
	}
	if len(s.Tasks) != 0 || s.NextID != 1 {
		t.Errorf("空文件应得到空仓库: %+v", s)
	}
}

func TestStaleNextIDIsRepaired(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stale.json")
	os.WriteFile(path, []byte(`{"next_id": 1, "tasks": [{"id": 5, "title": "x"}]}`), 0o644)
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.NextID != 6 {
		t.Errorf("NextID 应被修正为 6，避免 ID 冲突，得到 %d", s.NextID)
	}
}

func TestParsePriority(t *testing.T) {
	tests := []struct {
		in      string
		want    Priority
		wantErr bool
	}{
		{"", PriorityNormal, false},
		{"normal", PriorityNormal, false},
		{"HIGH", PriorityHigh, false},
		{" high ", PriorityHigh, false},
		{"urgent", "", true},
	}
	for _, tt := range tests {
		got, err := ParsePriority(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ParsePriority(%q) = %q, %v; want %q, wantErr=%v", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}
