package superagent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// PrepareWorkerWorktree creates an isolated git worktree under <repoRoot>/.worktrees/
// so multiple coding Workers can edit the same repository in parallel without conflicts.
// If repoDir is not a git repository, it returns empty strings and nil error (safe fallback).
func PrepareWorkerWorktree(repoDir, codename string) (wtPath, branch string, err error) {
	dir := strings.TrimSpace(repoDir)
	if dir == "" {
		return "", "", nil
	}
	topOut, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", "", nil // Not a git repo; run directly in cwd.
	}
	repoRoot := strings.TrimSpace(string(topOut))
	if repoRoot == "" {
		return "", "", nil
	}

	slug := strings.TrimLeft(strings.ToLower(strings.TrimSpace(codename)), "#")
	if slug == "" {
		slug = "worker"
	}
	slug = strings.NewReplacer(" ", "-", "/", "-", "\\", "-").Replace(slug)
	stamp := time.Now().Format("0102-150405")
	branch = fmt.Sprintf("sa/w%s-%s", slug, stamp)
	wtRoot := filepath.Join(repoRoot, ".worktrees")
	if err := os.MkdirAll(wtRoot, 0o755); err != nil {
		return "", "", fmt.Errorf("mkdir .worktrees: %w", err)
	}
	wtPath = filepath.Join(wtRoot, fmt.Sprintf("w%s-%s", slug, stamp))

	cmd := exec.Command("git", "-C", repoRoot, "worktree", "add", "-b", branch, wtPath, "HEAD")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", "", fmt.Errorf("git worktree add: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return wtPath, branch, nil
}

// BuildSharedBoard renders a concise shared delivery board (inspired by Swarm's shared board)
// so Workers in the same project can directly inspect teammates' active tasks, branches, and outputs.
func (r *Runtime) BuildSharedBoard(project string) string {
	st := r.Snapshot()
	projFilter := strings.TrimSpace(project)

	var running, done, queued []WorkerTask
	for _, w := range st.Workers {
		if projFilter != "" && !strings.EqualFold(strings.TrimSpace(w.Project), projFilter) {
			continue
		}
		switch w.Status {
		case WorkerRunning, WorkerWaiting, WorkerSpawning:
			running = append(running, w)
		case WorkerDone:
			done = append(done, w)
		case WorkerQueued:
			queued = append(queued, w)
		}
	}

	var b strings.Builder
	title := "全局共享任务板"
	if projFilter != "" {
		title = "项目共享任务板 · " + projFilter
	}
	b.WriteString(fmt.Sprintf("# %s（并行 %d · 已完成 %d · 排队 %d）\n\n", title, len(running), len(done), len(queued)))

	b.WriteString("## 正在并行推进\n")
	if len(running) == 0 {
		b.WriteString("- （当前无运行中助手）\n")
	} else {
		for _, w := range running {
			wt := ""
			if w.WorktreeBranch != "" {
				wt = fmt.Sprintf(" [分支 %s]", w.WorktreeBranch)
			}
			b.WriteString(fmt.Sprintf("- %s %s (%s)%s · %s\n", w.Codename, w.Role, strings.ToUpper(w.Agent), wt, w.Stage))
		}
	}

	b.WriteString("\n## 近期已完成交付（可直接复用）\n")
	if len(done) == 0 {
		b.WriteString("- （暂无已完成交付）\n")
	} else {
		start := 0
		if len(done) > 10 {
			start = len(done) - 10
		}
		for i := len(done) - 1; i >= start; i-- {
			w := done[i]
			wt := ""
			if w.WorktreeBranch != "" {
				wt = fmt.Sprintf(" [分支 %s]", w.WorktreeBranch)
			}
			sum := strings.Join(strings.Fields(strings.TrimSpace(w.Summary)), " ")
			if len([]rune(sum)) > 140 {
				sum = string([]rune(sum)[:139]) + "…"
			}
			if sum == "" {
				sum = "已完成"
			}
			b.WriteString(fmt.Sprintf("- %s %s%s：%s\n", w.Codename, w.Role, wt, sum))
			if len(w.Artifacts) > 0 {
				b.WriteString(fmt.Sprintf("  产物：%s\n", strings.Join(w.Artifacts, " | ")))
			}
		}
	}

	if len(queued) > 0 {
		b.WriteString("\n## 流水线排队中\n")
		for _, w := range queued {
			b.WriteString(fmt.Sprintf("- %s %s (%s) · %s\n", w.Codename, w.Role, strings.ToUpper(w.Agent), w.Stage))
		}
	}
	return b.String()
}
