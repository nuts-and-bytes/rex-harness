package superagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AgentProfile is a reusable specialist role template (inspired by Multica's Agent × Runtime × Run model).
// Resolution priority: project `.rex/agents/<name>.json` > global `~/.config/rex/agents/<name>.json` > built-in defaults.
type AgentProfile struct {
	Name         string   `json:"name"`
	Role         string   `json:"role"`
	Agent        string   `json:"agent"` // codex | agy | grok | claude
	Worktree     bool     `json:"worktree,omitempty"`
	Skills       []string `json:"skills,omitempty"`
	SystemPrompt string   `json:"system_prompt,omitempty"`
	VerifyCmd    string   `json:"verify_cmd,omitempty"`
	Source       string   `json:"source,omitempty"` // "builtin" | "global" | "project"
}

func builtinProfiles() []AgentProfile {
	return []AgentProfile{
		{
			Name:         "backend-coder",
			Role:         "后端工程开发专员",
			Agent:        "codex",
			Worktree:     true,
			SystemPrompt: "专注最小闭环实现与针对性单测，不顺手重构无关模块；提交前确保编译和测试全绿。",
			Source:       "builtin",
		},
		{
			Name:         "frontend-polish",
			Role:         "前端视觉精修专员",
			Agent:        "agy",
			Worktree:     true,
			SystemPrompt: "严格对齐目标视觉规范与手机/桌面双端响应式；验货优先零浏览器快检，如需截图强制单实例浏览器串行。",
			Source:       "builtin",
		},
		{
			Name:         "verifier",
			Role:         "独立验收挑刺官",
			Agent:        "codex",
			Worktree:     false,
			SystemPrompt: "以真实用户视角只读复验与挑刺，用实跑命令/状态码/截图给证据，绝不口头放行，发现问题给精确复现步骤。",
			Source:       "builtin",
		},
		{
			Name:         "researcher",
			Role:         "深度调研侦察官",
			Agent:        "codex",
			Worktree:     false,
			SystemPrompt: "优先查阅一手原始源码与官方文档，区分已核实事实与推测，输出精简可执行结论。",
			Source:       "builtin",
		},
	}
}

func loadProfilesFromDir(dir, source string) []AgentProfile {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []AgentProfile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var p AgentProfile
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		if strings.TrimSpace(p.Name) == "" {
			p.Name = strings.TrimSuffix(e.Name(), ".json")
		}
		p.Source = source
		out = append(out, p)
	}
	return out
}

// ListAgentProfiles merges built-in, global (~/.config/rex/agents), and project (.rex/agents) profiles.
func ListAgentProfiles() []AgentProfile {
	merged := map[string]AgentProfile{}
	for _, p := range builtinProfiles() {
		merged[strings.ToLower(p.Name)] = p
	}
	for _, p := range loadProfilesFromDir(filepath.Join(GlobalConfigDir(), "agents"), "global") {
		merged[strings.ToLower(p.Name)] = p
	}
	if ws := ActiveWorkspaceDir(); ws != "" {
		for _, p := range loadProfilesFromDir(filepath.Join(ws, ".rex", "agents"), "project") {
			merged[strings.ToLower(p.Name)] = p
		}
	}
	out := make([]AgentProfile, 0, len(merged))
	for _, p := range merged {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ResolveAgentProfile finds a profile by name (case-insensitive).
func ResolveAgentProfile(name string) (AgentProfile, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return AgentProfile{}, false
	}
	for _, p := range ListAgentProfiles() {
		if strings.ToLower(p.Name) == key {
			return p, true
		}
	}
	return AgentProfile{}, false
}

// SaveAgentProfile writes a reusable profile into either global (~/.config/rex/agents) or project (.rex/agents).
func SaveAgentProfile(p AgentProfile, globalScope bool) (string, error) {
	p.Name = NormalizeProjectSlug(p.Name)
	if p.Name == "" || p.Role == "" {
		return "", fmt.Errorf("profile 需要提供 name 与 role")
	}
	if p.Agent == "" {
		p.Agent = "codex"
	}
	dir := filepath.Join(GlobalConfigDir(), "agents")
	p.Source = "global"
	if !globalScope && ActiveWorkspaceDir() != "" {
		dir = filepath.Join(ActiveWorkspaceDir(), ".rex", "agents")
		p.Source = "project"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(dir, p.Name+".json")
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", err
	}
	return target, atomicWriteFile(target, raw, 0o644)
}
