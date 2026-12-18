// Package todo 提供待办的领域模型与仓储（文件持久化）。
package todo

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// 哨兵错误：CLI 层用 errors.Is 判断该返回什么退出码/提示。
var (
	ErrNotFound   = errors.New("待办不存在")
	ErrEmptyTitle = errors.New("标题不能为空")
	ErrCorrupted  = errors.New("数据文件已损坏")
)

// Priority 是任务优先级。
type Priority string

const (
	PriorityNormal Priority = "normal"
	PriorityHigh   Priority = "high"
)

// ParsePriority 校验并转换优先级字符串。
func ParsePriority(s string) (Priority, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "normal":
		return PriorityNormal, nil
	case "high":
		return PriorityHigh, nil
	}
	return "", fmt.Errorf("无效的优先级 %q（可选：normal、high）", s)
}

// Task 是一条待办。
type Task struct {
	ID        int        `json:"id"`
	Title     string     `json:"title"`
	Done      bool       `json:"done"`
	Priority  Priority   `json:"priority"`
	CreatedAt time.Time  `json:"created_at"`
	DoneAt    *time.Time `json:"done_at,omitempty"` // 指针：未完成时为 nil，序列化被省略
}

// Store 管理内存中的任务列表并负责读写 JSON 文件。
// 单进程 CLI 不需要并发锁；若改成常驻服务，应加 sync.Mutex（见第 12 章）。
type Store struct {
	path   string
	NextID int              `json:"next_id"`
	Tasks  []Task           `json:"tasks"`
	now    func() time.Time // 可注入时钟，测试时固定时间
}

// NewStore 创建关联到 path 的 Store。文件不存在时返回一个空仓库（不立即写盘）。
func NewStore(path string) (*Store, error) {
	s := &Store{path: path, NextID: 1, now: time.Now}
	if err := s.Load(); err != nil {
		return nil, err
	}
	return s, nil
}

// SetClock 用于测试注入固定时钟。
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// Load 从 JSON 文件读取数据；文件不存在视为空仓库；内容损坏返回包装后的 ErrCorrupted。
func (s *Store) Load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // 第一次使用：还没有数据文件
		}
		return fmt.Errorf("读取数据文件 %s: %w", s.path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil // 空文件也按空仓库处理
	}
	var disk struct {
		NextID int    `json:"next_id"`
		Tasks  []Task `json:"tasks"`
	}
	if err := json.Unmarshal(data, &disk); err != nil {
		return fmt.Errorf("%w: %s 不是合法的待办 JSON: %v", ErrCorrupted, s.path, err)
	}
	s.NextID = max(disk.NextID, 1)
	s.Tasks = disk.Tasks
	// 防御：如果 next_id 缺失或落后于现有最大 ID，保证不会生成重复 ID
	for _, t := range s.Tasks {
		if t.ID >= s.NextID {
			s.NextID = t.ID + 1
		}
	}
	return nil
}

// Save 原子写回：先写同目录临时文件，再 Rename 覆盖，避免写到一半程序退出导致文件损坏。
func (s *Store) Save() error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化待办: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".todo-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) } // 失败时清理
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return fmt.Errorf("写入临时文件: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("关闭临时文件: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		cleanup()
		return fmt.Errorf("保存数据文件: %w", err)
	}
	return nil
}

// Add 新增一条待办并持久化。
func (s *Store) Add(title string, priority Priority) (Task, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Task{}, ErrEmptyTitle
	}
	if priority == "" {
		priority = PriorityNormal
	}
	t := Task{ID: s.NextID, Title: title, Priority: priority, CreatedAt: s.now()}
	s.NextID++
	s.Tasks = append(s.Tasks, t)
	if err := s.Save(); err != nil {
		// 回滚内存状态，保持内存与磁盘一致
		s.Tasks = s.Tasks[:len(s.Tasks)-1]
		s.NextID--
		return Task{}, err
	}
	return t, nil
}

// List 返回任务快照。all=false 时只返回未完成的任务。
func (s *Store) List(all bool) []Task {
	out := make([]Task, 0, len(s.Tasks))
	for _, t := range s.Tasks {
		if !all && t.Done {
			continue
		}
		out = append(out, t)
	}
	// 高优先级排前面，其次按 ID 升序
	slices.SortStableFunc(out, func(a, b Task) int {
		if a.Priority != b.Priority {
			if a.Priority == PriorityHigh {
				return -1
			}
			return 1
		}
		return a.ID - b.ID
	})
	return out
}

// Get 按 ID 查找。
func (s *Store) Get(id int) (Task, error) {
	for _, t := range s.Tasks {
		if t.ID == id {
			return t, nil
		}
	}
	return Task{}, fmt.Errorf("ID=%d: %w", id, ErrNotFound)
}

// Done 标记完成；重复标记幂等（保持原 DoneAt 不变）。
func (s *Store) Done(id int) (Task, error) {
	for i := range s.Tasks {
		if s.Tasks[i].ID == id {
			if s.Tasks[i].Done {
				return s.Tasks[i], nil // 已完成：幂等返回
			}
			now := s.now()
			s.Tasks[i].Done = true
			s.Tasks[i].DoneAt = &now
			if err := s.Save(); err != nil {
				// 回滚
				s.Tasks[i].Done = false
				s.Tasks[i].DoneAt = nil
				return Task{}, err
			}
			return s.Tasks[i], nil
		}
	}
	return Task{}, fmt.Errorf("ID=%d: %w", id, ErrNotFound)
}

// Delete 删除指定 ID 的任务。
func (s *Store) Delete(id int) error {
	idx := slices.IndexFunc(s.Tasks, func(t Task) bool { return t.ID == id })
	if idx < 0 {
		return fmt.Errorf("ID=%d: %w", id, ErrNotFound)
	}
	removed := s.Tasks[idx]
	s.Tasks = slices.Delete(s.Tasks, idx, idx+1)
	if err := s.Save(); err != nil {
		// 回滚：插回原位置
		s.Tasks = slices.Insert(s.Tasks, idx, removed)
		return err
	}
	return nil
}

// ClearDone 删除全部已完成任务，返回删除的数量。
func (s *Store) ClearDone() (int, error) {
	kept := make([]Task, 0, len(s.Tasks))
	removed := 0
	for _, t := range s.Tasks {
		if t.Done {
			removed++
			continue
		}
		kept = append(kept, t)
	}
	if removed == 0 {
		return 0, nil
	}
	old := s.Tasks
	s.Tasks = kept
	if err := s.Save(); err != nil {
		s.Tasks = old
		return 0, err
	}
	return removed, nil
}
