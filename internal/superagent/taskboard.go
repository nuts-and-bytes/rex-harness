package superagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TaskItem is a machine-readable work unit (inspired by Multica issues & Anthropic feature_list.json),
// stored locally in <stateDir>/tasks.json with a human-readable TASKS.md mirror. Zero external DB required.
type TaskItem struct {
	ID         string    `json:"id"`
	Project    string    `json:"project"`
	Title      string    `json:"title"`
	Acceptance string    `json:"acceptance,omitempty"`
	Profile    string    `json:"profile,omitempty"`
	VerifyCmd  string    `json:"verify_cmd,omitempty"`
	DependsOn  []string  `json:"depends_on,omitempty"`
	Status     string    `json:"status"` // todo | in_progress | verified | blocked
	WorkerID   string    `json:"worker_id,omitempty"`
	Evidence   string    `json:"evidence,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type TaskBoard struct {
	Version   int        `json:"version"`
	Tasks     []TaskItem `json:"tasks"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (r *Runtime) taskBoardPath() string {
	base := ActiveStateDir()
	if r.path != "" && r.path != DefaultPath() {
		base = filepath.Dir(r.path)
	}
	return filepath.Join(base, "tasks.json")
}

// LoadTaskBoard reads <stateDir>/tasks.json.
func (r *Runtime) LoadTaskBoard() TaskBoard {
	data, err := os.ReadFile(r.taskBoardPath())
	if err != nil {
		return TaskBoard{Version: 1}
	}
	var tb TaskBoard
	if json.Unmarshal(data, &tb) != nil {
		return TaskBoard{Version: 1}
	}
	if tb.Version == 0 {
		tb.Version = 1
	}
	return tb
}

func (r *Runtime) saveTaskBoard(fn func(tb *TaskBoard) error) (TaskBoard, error) {
	var out TaskBoard
	path := r.taskBoardPath()
	err := withFileLock(path+".lock", func() error {
		tb := r.LoadTaskBoard()
		if err := fn(&tb); err != nil {
			return err
		}
		tb.Version = 1
		tb.UpdatedAt = time.Now()
		raw, err := json.MarshalIndent(tb, "", "  ")
		if err != nil {
			return err
		}
		if err := atomicWriteFile(path, raw, 0o644); err != nil {
			return err
		}
		mdPath := filepath.Join(filepath.Dir(path), "TASKS.md")
		_ = atomicWriteFile(mdPath, []byte(renderTaskBoardMarkdown(tb)), 0o644)
		out = tb
		return nil
	})
	return out, err
}

// AddTask creates a new machine-readable task item on the project's TaskBoard.
func (r *Runtime) AddTask(item TaskItem) (TaskItem, error) {
	item.Title = strings.TrimSpace(item.Title)
	if item.Title == "" {
		return TaskItem{}, fmt.Errorf("任务标题不能为空")
	}
	now := time.Now()
	var created TaskItem
	_, err := r.saveTaskBoard(func(tb *TaskBoard) error {
		if item.ID == "" {
			item.ID = fmt.Sprintf("T-%02d", len(tb.Tasks)+1)
		}
		if item.Status == "" {
			item.Status = "todo"
		}
		item.CreatedAt = now
		item.UpdatedAt = now
		tb.Tasks = append(tb.Tasks, item)
		created = item
		return nil
	})
	return created, err
}

// UpdateTaskStatus transitions a task's status (todo|in_progress|verified|blocked) and records evidence/worker link.
func (r *Runtime) UpdateTaskStatus(taskID, status, workerID, evidence string) (TaskItem, error) {
	var updated TaskItem
	found := false
	_, err := r.saveTaskBoard(func(tb *TaskBoard) error {
		for i := range tb.Tasks {
			if strings.EqualFold(tb.Tasks[i].ID, strings.TrimSpace(taskID)) {
				if status != "" {
					tb.Tasks[i].Status = status
				}
				if workerID != "" {
					tb.Tasks[i].WorkerID = workerID
				}
				if evidence != "" {
					tb.Tasks[i].Evidence = evidence
				}
				tb.Tasks[i].UpdatedAt = time.Now()
				updated = tb.Tasks[i]
				found = true
				return nil
			}
		}
		return fmt.Errorf("未找到任务单：%s", taskID)
	})
	if !found && err == nil {
		err = fmt.Errorf("未找到任务单：%s", taskID)
	}
	return updated, err
}

func renderTaskBoardMarkdown(tb TaskBoard) string {
	var b strings.Builder
	b.WriteString("# Project TaskBoard\n\n")
	if len(tb.Tasks) == 0 {
		b.WriteString("_暂无任务单。_\n")
		return b.String()
	}
	for _, t := range tb.Tasks {
		box := "[ ]"
		switch t.Status {
		case "verified":
			box = "[x]"
		case "in_progress":
			box = "[~]"
		case "blocked":
			box = "[!]"
		}
		fmt.Fprintf(&b, "- %s **%s** %s", box, t.ID, t.Title)
		if t.Profile != "" {
			fmt.Fprintf(&b, " (`profile:%s`)", t.Profile)
		}
		if t.WorkerID != "" {
			fmt.Fprintf(&b, " · `%s`", t.WorkerID)
		}
		b.WriteString("\n")
		if t.Acceptance != "" {
			fmt.Fprintf(&b, "  - 验收标准：%s\n", t.Acceptance)
		}
		if t.VerifyCmd != "" {
			fmt.Fprintf(&b, "  - Verifier：`%s`\n", t.VerifyCmd)
		}
		if t.Evidence != "" {
			fmt.Fprintf(&b, "  - 验收证据：%s\n", t.Evidence)
		}
	}
	return b.String()
}
