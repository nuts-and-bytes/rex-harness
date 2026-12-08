package superagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	MaxMemoryDecisions   = 30
	MaxMemoryConstraints = 20
	MaxMemoryArtifacts   = 25
	MaxMemoryTodos       = 20
)

// MemoryEntry is a timestamped item stored in a project's persistent master memory.
type MemoryEntry struct {
	Text      string    `json:"text"`
	Source    string    `json:"source,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// ProjectMemory is the persistent, compaction-proof master memory ledger for a long-running project.
// Stored under ~/.config/rex/project-memory/<slug>.json alongside a readable .md file.
type ProjectMemory struct {
	Project      string        `json:"project"`
	Goal         string        `json:"goal,omitempty"`
	CurrentPhase string        `json:"current_phase,omitempty"`
	Decisions    []MemoryEntry `json:"decisions,omitempty"`
	Constraints  []MemoryEntry `json:"constraints,omitempty"`
	Artifacts    []MemoryEntry `json:"artifacts,omitempty"`
	OpenTodos    []MemoryEntry `json:"open_todos,omitempty"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

// MemoryUpdate describes incremental additions/updates to a ProjectMemory.
type MemoryUpdate struct {
	Project      string
	Goal         string
	CurrentPhase string
	Decisions    []string
	Constraints  []string
	Artifacts    []string
	AddTodos     []string
	DoneTodos    []string
	Source       string
}

var reSafeSlug = regexp.MustCompile(`[^a-zA-Z0-9\p{Han}_\-]+`)

func DefaultMemoryDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex", "project-memory")
}

func (r *Runtime) memoryDir() string {
	if r.memoryDirOverride != "" {
		return r.memoryDirOverride
	}
	return DefaultMemoryDir()
}

func projectMemorySlug(project string) string {
	p := strings.TrimSpace(project)
	if p == "" {
		return "default"
	}
	slug := strings.Trim(reSafeSlug.ReplaceAllString(p, "-"), "-")
	if slug == "" {
		return "default"
	}
	return strings.ToLower(slug)
}

func (r *Runtime) ProjectMemoryPaths(project string) (jsonPath, mdPath string) {
	slug := projectMemorySlug(project)
	dir := r.memoryDir()
	return filepath.Join(dir, slug+".json"), filepath.Join(dir, slug+".md")
}

func normalizeMemKey(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func appendUniqueEntries(dst []MemoryEntry, items []string, source string, now time.Time, maxKeep int) []MemoryEntry {
	seen := make(map[string]bool, len(dst))
	for _, e := range dst {
		seen[normalizeMemKey(e.Text)] = true
	}
	for _, raw := range items {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		k := normalizeMemKey(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		dst = append(dst, MemoryEntry{
			Text:      t,
			Source:    source,
			CreatedAt: now,
		})
	}
	if maxKeep > 0 && len(dst) > maxKeep {
		dst = dst[len(dst)-maxKeep:]
	}
	return dst
}

func removeMatchingTodos(todos []MemoryEntry, done []string) []MemoryEntry {
	if len(done) == 0 || len(todos) == 0 {
		return todos
	}
	needles := make([]string, 0, len(done))
	for _, d := range done {
		if k := normalizeMemKey(d); k != "" {
			needles = append(needles, k)
		}
	}
	if len(needles) == 0 {
		return todos
	}
	out := make([]MemoryEntry, 0, len(todos))
	for _, e := range todos {
		ek := normalizeMemKey(e.Text)
		matched := false
		for _, nd := range needles {
			if ek == nd || strings.Contains(ek, nd) {
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, e)
		}
	}
	return out
}

func (r *Runtime) loadProjectMemoryLocked(project string) ProjectMemory {
	jp, _ := r.ProjectMemoryPaths(project)
	if data, err := os.ReadFile(jp); err == nil {
		var pm ProjectMemory
		if json.Unmarshal(data, &pm) == nil && pm.Project != "" {
			return pm
		}
	}
	p := strings.TrimSpace(project)
	if p == "" {
		p = "default"
	}
	return ProjectMemory{Project: p}
}

func (r *Runtime) saveProjectMemoryLocked(pm ProjectMemory) error {
	dir := r.memoryDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	jp, mp := r.ProjectMemoryPaths(pm.Project)
	pm.UpdatedAt = time.Now()

	data, err := json.MarshalIndent(pm, "", "  ")
	if err != nil {
		return err
	}
	tmpJ := jp + ".tmp"
	if err := os.WriteFile(tmpJ, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpJ, jp); err != nil {
		return err
	}

	md := RenderProjectMemoryMarkdown(pm)
	tmpM := mp + ".tmp"
	if err := os.WriteFile(tmpM, []byte(md), 0o644); err != nil {
		return err
	}
	return os.Rename(tmpM, mp)
}

// GetProjectMemory returns the persisted ProjectMemory for a project (empty struct if not yet recorded).
func (r *Runtime) GetProjectMemory(project string) ProjectMemory {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.loadProjectMemoryLocked(project)
}

// ListProjectMemories returns all persisted project memories sorted by most recently updated.
func (r *Runtime) ListProjectMemories() []ProjectMemory {
	r.mu.RLock()
	dir := r.memoryDir()
	r.mu.RUnlock()

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []ProjectMemory
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var pm ProjectMemory
		if json.Unmarshal(data, &pm) == nil && pm.Project != "" {
			out = append(out, pm)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// UpdateProjectMemory merges updates into a project's persistent master memory and writes both .json and .md.
func (r *Runtime) UpdateProjectMemory(upd MemoryUpdate) (ProjectMemory, error) {
	proj := strings.TrimSpace(upd.Project)
	if proj == "" {
		proj = r.inferActiveProject()
	}
	if proj == "" {
		proj = "default"
	}
	src := strings.TrimSpace(upd.Source)
	if src == "" {
		src = "router"
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	pm := r.loadProjectMemoryLocked(proj)
	pm.Project = proj
	now := time.Now()
	if g := strings.TrimSpace(upd.Goal); g != "" {
		pm.Goal = g
	}
	if ph := strings.TrimSpace(upd.CurrentPhase); ph != "" {
		pm.CurrentPhase = ph
	}
	pm.Decisions = appendUniqueEntries(pm.Decisions, upd.Decisions, src, now, MaxMemoryDecisions)
	pm.Constraints = appendUniqueEntries(pm.Constraints, upd.Constraints, src, now, MaxMemoryConstraints)
	pm.Artifacts = appendUniqueEntries(pm.Artifacts, upd.Artifacts, src, now, MaxMemoryArtifacts)
	pm.OpenTodos = removeMatchingTodos(pm.OpenTodos, upd.DoneTodos)
	pm.OpenTodos = appendUniqueEntries(pm.OpenTodos, upd.AddTodos, src, now, MaxMemoryTodos)

	if err := r.saveProjectMemoryLocked(pm); err != nil {
		return pm, err
	}
	return pm, nil
}

// inferActiveProject determines the primary project from currently active or most recently updated workers.
func (r *Runtime) inferActiveProject() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return inferActiveProjectFromWorkers(r.state.Workers)
}

func inferActiveProjectFromWorkers(workers []WorkerTask) string {
	for i := len(workers) - 1; i >= 0; i-- {
		w := workers[i]
		if (w.Status == WorkerRunning || w.Status == WorkerWaiting || w.Status == WorkerSpawning || w.Status == WorkerQueued) && strings.TrimSpace(w.Project) != "" {
			return strings.TrimSpace(w.Project)
		}
	}
	for i := len(workers) - 1; i >= 0; i-- {
		if p := strings.TrimSpace(workers[i].Project); p != "" {
			return p
		}
	}
	return ""
}

// SyncProjectMemories harvests recent worker artifacts and resolved decisions from live runtime state
// into per-project persistent memory files, ensuring critical assets are never lost before /compact.
func (r *Runtime) SyncProjectMemories() []string {
	r.mu.Lock()
	r.reloadLocked()
	workers := append([]WorkerTask(nil), r.state.Workers...)
	events := append([]BusEvent(nil), r.state.Events...)
	r.mu.Unlock()

	if len(workers) == 0 {
		return nil
	}

	byProject := map[string][]WorkerTask{}
	var order []string
	for _, w := range workers {
		p := strings.TrimSpace(w.Project)
		if p == "" {
			continue
		}
		if _, exists := byProject[p]; !exists {
			order = append(order, p)
		}
		byProject[p] = append(byProject[p], w)
	}

	workerProj := map[string]string{}
	for _, w := range workers {
		if w.Codename != "" && w.Project != "" {
			workerProj[w.Codename] = w.Project
		}
	}

	decisionsByProj := map[string][]string{}
	for _, ev := range events {
		if strings.HasPrefix(ev.Summary, "老板已在中控室拍板：") {
			p := workerProj[ev.Codename]
			if p == "" {
				p = inferActiveProjectFromWorkers(workers)
			}
			if p != "" {
				dec := strings.TrimSpace(strings.TrimPrefix(ev.Summary, "老板已在中控室拍板："))
				if dec != "" {
					decisionsByProj[p] = append(decisionsByProj[p], fmt.Sprintf("[%s] %s", ev.Codename, dec))
				}
			}
		}
	}

	var syncedPaths []string
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, proj := range order {
		pm := r.loadProjectMemoryLocked(proj)
		pm.Project = proj
		if decs := decisionsByProj[proj]; len(decs) > 0 {
			pm.Decisions = appendUniqueEntries(pm.Decisions, decs, "control-room", now, MaxMemoryDecisions)
		}
		var newArts []string
		for _, w := range byProject[proj] {
			if w.Status != WorkerDone {
				continue
			}
			for _, a := range WorkerArtifacts(w) {
				// Keep concise milestone label -> artifact path
				newArts = append(newArts, fmt.Sprintf("%s %s: %s", w.Codename, w.Role, a))
			}
		}
		if len(newArts) > 0 {
			pm.Artifacts = appendUniqueEntries(pm.Artifacts, newArts, "auto-harvest", now, MaxMemoryArtifacts)
		}
		if err := r.saveProjectMemoryLocked(pm); err == nil {
			_, mp := r.ProjectMemoryPaths(proj)
			syncedPaths = append(syncedPaths, mp)
		}
	}
	return syncedPaths
}

// RenderProjectMemoryMarkdown renders a human- and agent-readable Markdown ledger of a project's master memory.
func RenderProjectMemoryMarkdown(pm ProjectMemory) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# 项目主记忆 · %s\n\n", pm.Project))
	if !pm.UpdatedAt.IsZero() {
		b.WriteString(fmt.Sprintf("- **最近更新**：%s\n", pm.UpdatedAt.Format("2006-01-02 15:04:05")))
	}
	if pm.Goal != "" {
		b.WriteString(fmt.Sprintf("- **项目总目标**：%s\n", pm.Goal))
	}
	if pm.CurrentPhase != "" {
		b.WriteString(fmt.Sprintf("- **当前阶段**：%s\n", pm.CurrentPhase))
	}
	b.WriteString("\n## 一、老板已拍板的关键决策（不可轻易推翻）\n\n")
	if len(pm.Decisions) == 0 {
		b.WriteString("（暂无手动登记决策；遇老板拍板请用 `rex-hub sa memory set --project \"" + pm.Project + "\" --decision \"...\"` 登记）\n\n")
	} else {
		for _, e := range pm.Decisions {
			b.WriteString(fmt.Sprintf("- [%s] %s\n", e.CreatedAt.Format("01-02 15:04"), e.Text))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 二、硬约束与红线\n\n")
	if len(pm.Constraints) == 0 {
		b.WriteString("（暂无）\n\n")
	} else {
		for _, e := range pm.Constraints {
			b.WriteString(fmt.Sprintf("- %s\n", e.Text))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 三、核心里程碑与关键资产\n\n")
	if len(pm.Artifacts) == 0 {
		b.WriteString("（暂无）\n\n")
	} else {
		for _, e := range pm.Artifacts {
			b.WriteString(fmt.Sprintf("- %s\n", e.Text))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 四、未决事项与下一阶段待办\n\n")
	if len(pm.OpenTodos) == 0 {
		b.WriteString("（暂无）\n\n")
	} else {
		for _, e := range pm.OpenTodos {
			b.WriteString(fmt.Sprintf("- [ ] %s\n", e.Text))
		}
		b.WriteString("\n")
	}
	return b.String()
}
