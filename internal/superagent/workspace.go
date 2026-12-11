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

// ProjectMeta is stored inside <project-dir>/.rex/project.json to identify an isolated project workspace.
type ProjectMeta struct {
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Dir         string    `json:"dir"`
	Agent                string    `json:"agent"`  // agy | codex | grok
	Status               string    `json:"status"` // active | archived
	RouterConversationID string    `json:"router_conversation_id,omitempty"`
	Description          string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ProjectRegistry indexes all project folders under ~/.config/rex/projects.json.
type ProjectRegistry struct {
	Version  int           `json:"version"`
	Projects []ProjectMeta `json:"projects"`
}

var slugCleanRe = regexp.MustCompile(`[^a-z0-9\-_]+`)

// NormalizeProjectSlug turns a project name into a safe filesystem/session slug.
func NormalizeProjectSlug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, " ", "-")
	s = slugCleanRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if s == "" {
		s = "project"
	}
	return s
}

// GlobalConfigDir returns the user-level shared Rex config directory (~/.config/rex).
func GlobalConfigDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex")
}

// DefaultProjectsRoot returns the default parent folder for new project workspaces (~/RexProjects).
func DefaultProjectsRoot() string {
	if env := strings.TrimSpace(os.Getenv("REX_PROJECTS_ROOT")); env != "" {
		return env
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "RexProjects")
}

// ActiveWorkspaceDir resolves the active isolated project folder if REX_WORKSPACE is set
// or if the current working directory contains .rex/project.json. Returns "" in global mode.
func ActiveWorkspaceDir() string {
	if env := strings.TrimSpace(os.Getenv("REX_WORKSPACE")); env != "" {
		abs, err := filepath.Abs(env)
		if err == nil {
			env = abs
		}
		if filepath.Base(env) == ".rex" {
			return filepath.Dir(env)
		}
		return env
	}
	if cwd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(cwd, ".rex", "project.json")); err == nil {
			return cwd
		}
	}
	return ""
}

// ActiveStateDir returns <workspace>/.rex when inside a project workspace, or ~/.config/rex otherwise.
func ActiveStateDir() string {
	if ws := ActiveWorkspaceDir(); ws != "" {
		return filepath.Join(ws, ".rex")
	}
	return GlobalConfigDir()
}

// ActiveProjectMeta loads .rex/project.json for the active workspace, if any.
func ActiveProjectMeta() (ProjectMeta, bool) {
	ws := ActiveWorkspaceDir()
	if ws == "" {
		return ProjectMeta{}, false
	}
	return LoadProjectMeta(ws)
}

// LoadProjectMeta reads <dir>/.rex/project.json.
func LoadProjectMeta(dir string) (ProjectMeta, bool) {
	data, err := os.ReadFile(filepath.Join(dir, ".rex", "project.json"))
	if err != nil {
		return ProjectMeta{}, false
	}
	var meta ProjectMeta
	if json.Unmarshal(data, &meta) != nil || strings.TrimSpace(meta.Slug) == "" {
		return ProjectMeta{}, false
	}
	if meta.Dir == "" {
		meta.Dir = dir
	}
	return meta, true
}

// ActiveRouterSessionLabel returns "sa-<slug>" in project workspace mode, or "super-agent" in global mode.
func ActiveRouterSessionLabel() string {
	if meta, ok := ActiveProjectMeta(); ok {
		return "sa-" + meta.Slug
	}
	return "super-agent"
}

// ActiveWorkersSessionLabel returns the same "sa-<slug>" session in project workspace mode
// so Router, Control Room, and all background workers live under one single project folder in Rex.
func ActiveWorkersSessionLabel() string {
	if meta, ok := ActiveProjectMeta(); ok {
		return "sa-" + meta.Slug
	}
	return "superagent-workers"
}

func projectRegistryPath() string {
	return filepath.Join(GlobalConfigDir(), "projects.json")
}

// LoadProjectRegistry loads ~/.config/rex/projects.json.
func LoadProjectRegistry() ProjectRegistry {
	data, err := os.ReadFile(projectRegistryPath())
	if err != nil {
		return ProjectRegistry{Version: 1}
	}
	var reg ProjectRegistry
	if json.Unmarshal(data, &reg) != nil {
		return ProjectRegistry{Version: 1}
	}
	if reg.Version == 0 {
		reg.Version = 1
	}
	return reg
}

func saveProjectRegistry(fn func(reg *ProjectRegistry) error) (ProjectRegistry, error) {
	var out ProjectRegistry
	lockPath := projectRegistryPath() + ".lock"
	err := withFileLock(lockPath, func() error {
		reg := LoadProjectRegistry()
		if err := fn(&reg); err != nil {
			return err
		}
		reg.Version = 1
		sort.SliceStable(reg.Projects, func(i, j int) bool {
			return reg.Projects[i].UpdatedAt.After(reg.Projects[j].UpdatedAt)
		})
		raw, err := json.MarshalIndent(reg, "", "  ")
		if err != nil {
			return err
		}
		if err := atomicWriteFile(projectRegistryPath(), raw, 0o644); err != nil {
			return err
		}
		out = reg
		return nil
	})
	return out, err
}

// InitProjectWorkspace creates an isolated project folder with .rex/, .agents/skills/, and AGENTS.md,
// and registers it in ~/.config/rex/projects.json.
func InitProjectWorkspace(dir, name, agent, description string) (ProjectMeta, error) {
	name = strings.TrimSpace(name)
	dir = strings.TrimSpace(dir)
	if dir == "" && name == "" {
		return ProjectMeta{}, fmt.Errorf("需要提供项目名称或目录路径")
	}
	if dir == "" {
		slug := NormalizeProjectSlug(name)
		dir = filepath.Join(DefaultProjectsRoot(), slug)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return ProjectMeta{}, err
	}
	if name == "" {
		name = filepath.Base(absDir)
	}
	slug := NormalizeProjectSlug(name)
	agent = strings.ToLower(strings.TrimSpace(agent))
	if agent != "agy" && agent != "codex" && agent != "grok" {
		agent = "agy"
	}

	for _, sub := range []string{
		filepath.Join(absDir, ".rex"),
		filepath.Join(absDir, ".rex", "flywheel"),
		filepath.Join(absDir, ".rex", "flywheel", "checks"),
		filepath.Join(absDir, ".rex", "project-memory"),
		filepath.Join(absDir, ".agents", "skills"),
	} {
		if err := os.MkdirAll(sub, 0o755); err != nil {
			return ProjectMeta{}, err
		}
	}

	agentsMD := filepath.Join(absDir, "AGENTS.md")
	if _, err := os.Stat(agentsMD); os.IsNotExist(err) {
		_ = os.WriteFile(agentsMD, []byte(renderProjectAgentsMD(name, slug, absDir)), 0o644)
	}

	now := time.Now()
	meta, exists := LoadProjectMeta(absDir)
	if !exists {
		meta = ProjectMeta{
			Slug:        slug,
			Name:        name,
			Dir:         absDir,
			Agent:       agent,
			Status:      "active",
			Description: strings.TrimSpace(description),
			CreatedAt:   now,
			UpdatedAt:   now,
		}
	} else {
		meta.Dir = absDir
		if description != "" {
			meta.Description = strings.TrimSpace(description)
		}
		meta.Status = "active"
		meta.UpdatedAt = now
	}

	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return ProjectMeta{}, err
	}
	if err := atomicWriteFile(filepath.Join(absDir, ".rex", "project.json"), raw, 0o644); err != nil {
		return ProjectMeta{}, err
	}

	_, err = saveProjectRegistry(func(reg *ProjectRegistry) error {
		for i := range reg.Projects {
			if reg.Projects[i].Slug == meta.Slug || reg.Projects[i].Dir == meta.Dir {
				reg.Projects[i] = meta
				return nil
			}
		}
		reg.Projects = append(reg.Projects, meta)
		return nil
	})
	return meta, err
}

// ResolveProject finds a registered project by exact path/slug/name, or unambiguously by
// prefix, substring, or initials (e.g. "human", "data", "hdc" -> "humandata-club").
func ResolveProject(target string) (ProjectMeta, error) {
	t := strings.TrimSpace(target)
	if t == "" {
		if meta, ok := ActiveProjectMeta(); ok {
			return meta, nil
		}
		return ProjectMeta{}, fmt.Errorf("未指定项目名称或路径")
	}
	if abs, err := filepath.Abs(t); err == nil {
		if meta, ok := LoadProjectMeta(abs); ok {
			return meta, nil
		}
	}
	slug := NormalizeProjectSlug(t)
	low := strings.ToLower(t)
	reg := LoadProjectRegistry()

	// 1. Exact match (slug, name, dir)
	for _, p := range reg.Projects {
		if p.Slug == slug || strings.EqualFold(p.Name, t) || p.Dir == t {
			if fresh, ok := LoadProjectMeta(p.Dir); ok {
				return fresh, nil
			}
			return p, nil
		}
	}
	// Check DefaultProjectsRoot/<slug>
	cand := filepath.Join(DefaultProjectsRoot(), slug)
	if meta, ok := LoadProjectMeta(cand); ok {
		return meta, nil
	}

	// 2. Prefix match on slug/name
	var prefixHits []ProjectMeta
	for _, p := range reg.Projects {
		if strings.HasPrefix(strings.ToLower(p.Slug), low) || strings.HasPrefix(strings.ToLower(p.Name), low) {
			prefixHits = append(prefixHits, p)
		}
	}
	if len(prefixHits) == 1 {
		if fresh, ok := LoadProjectMeta(prefixHits[0].Dir); ok {
			return fresh, nil
		}
		return prefixHits[0], nil
	}
	if len(prefixHits) > 1 {
		return ProjectMeta{}, formatAmbiguousProjectErr(t, prefixHits)
	}

	// 3. Substring or acronym/initials match (e.g. "data" or "hdc" -> "humandata-club")
	var fuzzyHits []ProjectMeta
	for _, p := range reg.Projects {
		haySlug := strings.ToLower(p.Slug)
		hayName := strings.ToLower(p.Name)
		hayDesc := strings.ToLower(p.Description)
		if strings.Contains(haySlug, low) || strings.Contains(hayName, low) || strings.Contains(hayDesc, low) || matchesInitials(haySlug, low) {
			fuzzyHits = append(fuzzyHits, p)
		}
	}
	if len(fuzzyHits) == 1 {
		if fresh, ok := LoadProjectMeta(fuzzyHits[0].Dir); ok {
			return fresh, nil
		}
		return fuzzyHits[0], nil
	}
	if len(fuzzyHits) > 1 {
		return ProjectMeta{}, formatAmbiguousProjectErr(t, fuzzyHits)
	}

	return ProjectMeta{}, fmt.Errorf("未找到匹配「%s」的项目工作区（可用 `rex-project ls` 查看或 `rex-project new` 新建）", target)
}

func matchesInitials(slug, query string) bool {
	if len(query) < 2 {
		return false
	}
	parts := strings.FieldsFunc(slug, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	if len(parts) < 2 {
		return false
	}
	var initials strings.Builder
	for _, part := range parts {
		if len(part) > 0 {
			initials.WriteByte(part[0])
		}
	}
	return strings.HasPrefix(initials.String(), query)
}

func formatAmbiguousProjectErr(query string, hits []ProjectMeta) error {
	var items []string
	for _, h := range hits {
		items = append(items, h.Slug)
	}
	return fmt.Errorf("「%s」同时匹配到 %d 个项目：%s（请多输入几个字符以精准定位）", query, len(hits), strings.Join(items, "、"))
}

// RenameProject updates a project's slug/name/description in .rex/project.json and the global
// registry without moving an in-use directory out from under running shells.
func RenameProject(oldTarget, newName, newDesc string) (ProjectMeta, error) {
	meta, err := ResolveProject(oldTarget)
	if err != nil {
		return ProjectMeta{}, err
	}
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return ProjectMeta{}, fmt.Errorf("新项目名称不能为空")
	}
	oldSlug := meta.Slug
	meta.Name = newName
	meta.Slug = NormalizeProjectSlug(newName)
	if strings.TrimSpace(newDesc) != "" {
		meta.Description = strings.TrimSpace(newDesc)
	}
	meta.UpdatedAt = time.Now()
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return ProjectMeta{}, err
	}
	if err := atomicWriteFile(filepath.Join(meta.Dir, ".rex", "project.json"), raw, 0o644); err != nil {
		return ProjectMeta{}, err
	}
	_, err = saveProjectRegistry(func(reg *ProjectRegistry) error {
		for i := range reg.Projects {
			if reg.Projects[i].Dir == meta.Dir || reg.Projects[i].Slug == oldSlug {
				reg.Projects[i] = meta
				return nil
			}
		}
		reg.Projects = append(reg.Projects, meta)
		return nil
	})
	return meta, err
}

// SetProjectStatus updates a project's status ("active" | "archived") in both its .rex/project.json and global registry.
func SetProjectStatus(target, status string) (ProjectMeta, error) {
	meta, err := ResolveProject(target)
	if err != nil {
		return ProjectMeta{}, err
	}
	meta.Status = status
	meta.UpdatedAt = time.Now()
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return ProjectMeta{}, err
	}
	if err := atomicWriteFile(filepath.Join(meta.Dir, ".rex", "project.json"), raw, 0o644); err != nil {
		return ProjectMeta{}, err
	}
	_, err = saveProjectRegistry(func(reg *ProjectRegistry) error {
		for i := range reg.Projects {
			if reg.Projects[i].Slug == meta.Slug || reg.Projects[i].Dir == meta.Dir {
				reg.Projects[i] = meta
				return nil
			}
		}
		reg.Projects = append(reg.Projects, meta)
		return nil
	})
	return meta, err
}

// BindProjectConversation persists an agy/codex conversation ID onto a project workspace
// so `rex-project open` resumes the exact same conversation history next time.
func BindProjectConversation(target, convID string) (ProjectMeta, error) {
	meta, err := ResolveProject(target)
	if err != nil {
		return ProjectMeta{}, err
	}
	meta.RouterConversationID = strings.TrimSpace(convID)
	meta.UpdatedAt = time.Now()
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return ProjectMeta{}, err
	}
	if err := atomicWriteFile(filepath.Join(meta.Dir, ".rex", "project.json"), raw, 0o644); err != nil {
		return ProjectMeta{}, err
	}
	_, err = saveProjectRegistry(func(reg *ProjectRegistry) error {
		for i := range reg.Projects {
			if reg.Projects[i].Slug == meta.Slug || reg.Projects[i].Dir == meta.Dir {
				reg.Projects[i] = meta
				return nil
			}
		}
		reg.Projects = append(reg.Projects, meta)
		return nil
	})
	return meta, err
}

// renderProjectAgentsMD generates the project-level AGENTS.md that natively instructs agy/codex
// to act as Eric's Super-Agent Router (Chief Bot) from Turn 1, immune to terminal paste timing.
func renderProjectAgentsMD(name, slug, dir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s — RexHarness 独立项目工作区（Chief Bot 总控协议）\n\n", name)
	fmt.Fprintf(&b, "> 本目录（`%s`）是 RexHarness 独立隔离项目工作区（`.rex/` 存本项目运行态、主记忆与专属规则；`.agents/skills/` 存本项目专属技能，不污染其他项目；同时自动共享全局母库 `~/.config/rex/flywheel/` 的通用铁律与跨项目 Playbooks）。\n\n", dir)
	b.WriteString("## 你的身份：Eric 的专属总控助手（Chief Bot · Super-Agent Router）\n\n")
	b.WriteString("1. **总控铁律（绝不亲自包揽重活）**：你是唯一和 Eric 对话的入口，**严禁自己直接埋头查大仓库、写大段代码或跑长耗时命令**；保持秒回，所有调研、编码、发布、排查全部拆解后通过 `rex-hub sa dispatch` 派给后台隔离助手并行完成。\n")
	b.WriteString("2. **默认并行扇出 + 复用优先**：\n")
	b.WriteString("   - 接到多个子项目/多模块需求（如同时维护多个仓库）时，**默认拆成 2~5 条独立并行线一次性全部派发起飞**（并发上限 6：轻量瘦身版 `codex` 优先，仅需前端审美/生图/特定技能才派 `agy`，联网情报派 `grok`）。\n")
	b.WriteString("   - 同仓库并发写代码加 `--worktree`；有先后依赖加 `--after \"#01\"`；同一产出的返工/细化优先用 `rex-hub sa steer --worker <#编号> --message \"...\"` 在原上下文闭环。\n")
	fmt.Fprintf(&b, "   - 重活并行派单：`rex-hub sa dispatch --profile <backend-coder|frontend-polish|verifier|researcher> --project \"%s\" --cwd \"<目录>\" [--verify \"<验货命令>\"] [--task-id \"T-01\"] --task \"<具体任务>\"`。\n", slug)
	b.WriteString("   - 轻量同步会诊（问意见/看方案/审改动，不开 Rex 窗口，10 秒拿结果）：`rex-hub sa cast <review|plan|check|ask> --cwd \"<目录>\" --task \"<问题或背景>\"`（`review` 自动附带 `git diff` 且两轮封顶防死循环；可用 `rex-hub sa discover` 看本机已装 CLI、`rex-hub sa scenes` 看剧本）。\n")
	b.WriteString("   - 派完立刻在同一条回复用大白话亮明清单（派了几个、各自编号与中文角色、用什么工具、负责哪件事），然后结束本轮等待事件推送，**严禁挂定时轮询**。\n")
	fmt.Fprintf(&b, "3. **主记忆与防失忆**：确立目标、拍板决策、划定红线、阶段收尾时顺手执行 `rex-hub sa memory set --project \"%s\" ...`。\n", slug)
	b.WriteString("4. **RSI 自进化闭环**：\n")
	fmt.Fprintf(&b, "   - 只要 Eric 指出不满、习惯或新标准，立刻执行 `rex-hub sa learn --rule \"...\" [--scope global|project --project \"%s\"]`（项目专属写 `project`，跨项目通用铁律写 `global` 反哺母库）。\n", slug)
	b.WriteString("   - 收到 `[自进化准则同步]` 时立刻运行 `rex-hub sa flywheel ack --id <id> --plan \"...\"`；收到 `[自进化前瞻巡检 · 人机双向复盘]` 时严格按 4 路分流给出编号落地项（`[脚本门禁]` 写进 `.rex/flywheel/checks/` 不写文字规则、`[全局准则]` 升全局、`[项目准则]` 留本项目、`[个人协同]` 用 `rex-hub sa flywheel co-evolve` 写入 `~/.config/rex/CO_EVOLUTION.md`）。\n")
	b.WriteString("   - 接到新的大改/新建需求前，先快速看一眼 `~/.config/rex/CO_EVOLUTION.md`，用一句话主动提醒 Eric 对齐关键基准与红线，减少返工。\n")
	b.WriteString("   - 涉及网页/App/CLI 交付时，要求子助手按 `create-verification-skill` 跑通真实验货并附证据，绝不接受口头完成。\n")
	if strings.HasPrefix(slug, "draft-") {
		fmt.Fprintf(&b, "\n## 免起名自动建档规则（当前为草稿项目 %s）\n", slug)
		b.WriteString("- 收到 Eric 的第一条具体需求后，**立刻**为本项目起一个简短好记的英文代号（如 `podcast-sync`）和一句中文简介，顺手执行：`rex-project rename <英文代号> --desc \"<中文简介>\"`\n")
		b.WriteString("- 在首轮回复末尾用一句话告诉 Eric：「已自动建档为 `<英文代号>`，以后输 `rex-project open <前几个字母>` 就能精准回来接着干」。\n")
	}
	return b.String()
}
