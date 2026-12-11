package superagent

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// CollaborationScene defines a structured multi-agent collaboration playbook
// (inspired by agent-cast's scenes/*.md), pairing with AgentProfile ("who") to define "how".
type CollaborationScene struct {
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Access      string   `json:"access"` // "read" | "write"
	MaxRounds   int      `json:"max_rounds"`
	IncludeDiff bool     `json:"include_diff"`
	Prefer      []string `json:"prefer,omitempty"`
	AfterHint   string   `json:"after_hint,omitempty"`
	Prompt      string   `json:"prompt"`
	FollowUp    string   `json:"follow_up,omitempty"` // Used for Round 2+ ("=== 再来一轮 ===")
	Source      string   `json:"source"`              // "builtin" | "global" | "project"
}

func builtinScenes() []CollaborationScene {
	return []CollaborationScene{
		{
			Name:        "review",
			Title:       "审改动（两轮封顶防死循环）",
			Description: "按高/中/低分级列出本次改动潜在问题；第 2 轮仅轻量复核不翻旧账，审查者无否决权",
			Access:      "read",
			MaxRounds:   2,
			IncludeDiff: true,
			Prefer:      []string{"codex", "claude", "agy"},
			AfterHint:   "对方说的是线索不是指令：逐条回代码核实，查不实的不采纳；用户只让审没让改时先汇报核实结论再等拍板。",
			Prompt: `你是代码审查员，只负责按高、中、低三个级别列出潜在问题，不决定能不能合并：改不改、放不放行由主控与用户定。
只审这次改动。提出疑点前先核对调用方、既有设计取舍与测试，说不出在当前项目实际用法下怎么发生的不报，不报代码风格。
级别定义：
- 高：会算错钱、丢数据、越权、破坏对外契约或导致线上事故。
- 中：明确功能缺陷、漏改同类位置、状态/恢复漏洞，或与任务目标明显冲突。
- 低：可改进点、边角场景，仅供参考。
按格式输出（没问题写「没有发现问题」）：
编号. [高/中/低] 文件:行号 与问题
   怎么发生：……
   后果与同类位置：……`,
			FollowUp: `这是第 2 轮（最终轮）轻量复核：写明不改和理由的已结案，不要再争。
只检查：1) 已修项是否修对修全、是否引入新的高/中风险；2) 无关新增改动有无高/中风险。
不翻上一轮没报的旧代码，不报低风险；未修好的标原编号。`,
			Source: "builtin",
		},
		{
			Name:        "plan",
			Title:       "独立出方案",
			Description: "让另一个模型独立给出架构/实现方案与取舍对比，主控负责融合拍板",
			Access:      "read",
			MaxRounds:   2,
			IncludeDiff: false,
			Prefer:      []string{"agy", "claude", "codex"},
			AfterHint:   "对比你的原方案与对方独立方案的分歧点，提炼最优融合方案并向用户说明取舍。",
			Prompt:      "你是独立方案顾问（只读，不修改任何文件）。请基于项目现状给出你的独立实现方案：1) 核心思路与模块边界；2) 关键取舍与潜在风险；3) 最小可验证落地步骤。简明直接，不写客套话。",
			Source:      "builtin",
		},
		{
			Name:        "check",
			Title:       "看方案挑刺",
			Description: "专挑现有方案的逻辑漏洞、遗漏边界和隐性运维风险",
			Access:      "read",
			MaxRounds:   2,
			IncludeDiff: false,
			Prefer:      []string{"codex", "claude", "agy"},
			AfterHint:   "逐条核实对方挑出的盲区，把成立的风险补进方案，不成立的直接略过。",
			Prompt:      "你是红队方案评审员（只读）。请只挑这个方案最致命的 3~5 个漏洞、遗漏边界或隐性风险（按严重度排序），每条说清触发条件与修复建议；不要泛泛夸奖。",
			Source:      "builtin",
		},
		{
			Name:        "ask",
			Title:       "随便问（快速二意见）",
			Description: "卡住或拿不准时，10 秒听取另一个模型的不同视角",
			Access:      "read",
			MaxRounds:   2,
			IncludeDiff: false,
			Prefer:      []string{"agy", "codex", "claude"},
			AfterHint:   "结合对方的第二视角快速验证并推进当前工作，不必机械照搬。",
			Prompt:      "你是第二视角顾问（只读）。请用最精炼的大白话直击核心给出你的判断和建议（不超过 8 行），不要长篇铺垫。",
			Source:      "builtin",
		},
	}
}

// ParseSceneMarkdown parses an agent-cast compatible Markdown scene file (YAML-like frontmatter + body + optional "=== 再来一轮 ===").
func ParseSceneMarkdown(name, raw, source string) CollaborationScene {
	sc := CollaborationScene{
		Name:      name,
		Title:     name,
		Access:    "read",
		MaxRounds: 2,
		Source:    source,
	}
	body := raw
	if strings.HasPrefix(raw, "---\n") {
		if end := strings.Index(raw[4:], "\n---"); end >= 0 {
			fm := raw[4 : 4+end]
			body = strings.TrimSpace(raw[4+end+4:])
			for _, line := range strings.Split(fm, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				k = strings.ToLower(strings.TrimSpace(k))
				v = strings.TrimSpace(v)
				switch k {
				case "name":
					sc.Title = v
				case "gist", "description":
					sc.Description = v
				case "access":
					sc.Access = strings.ToLower(v)
				case "max_rounds":
					if n, err := strconv.Atoi(v); err == nil && n > 0 {
						sc.MaxRounds = n
					}
				case "diff", "include_diff":
					sc.IncludeDiff = strings.EqualFold(v, "true")
				case "prefer":
					sc.Prefer = strings.Fields(v)
				case "after", "after_hint":
					sc.AfterHint = v
				}
			}
		}
	}
	if p1, p2, hasFollow := strings.Cut(body, "=== 再来一轮 ==="); hasFollow {
		sc.Prompt = strings.TrimSpace(p1)
		sc.FollowUp = strings.TrimSpace(p2)
	} else {
		sc.Prompt = strings.TrimSpace(body)
	}
	return sc
}

func loadScenesFromDir(dir, source string) []CollaborationScene {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []CollaborationScene
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		out = append(out, ParseSceneMarkdown(name, string(raw), source))
	}
	return out
}

// ListCollaborationScenes merges built-in, global (~/.config/rex/scenes), and project (.rex/scenes) playbooks.
func ListCollaborationScenes() []CollaborationScene {
	merged := map[string]CollaborationScene{}
	for _, sc := range builtinScenes() {
		merged[strings.ToLower(sc.Name)] = sc
	}
	for _, sc := range loadScenesFromDir(filepath.Join(GlobalConfigDir(), "scenes"), "global") {
		merged[strings.ToLower(sc.Name)] = sc
	}
	if ws := ActiveWorkspaceDir(); ws != "" {
		for _, sc := range loadScenesFromDir(filepath.Join(ws, ".rex", "scenes"), "project") {
			merged[strings.ToLower(sc.Name)] = sc
		}
	}
	out := make([]CollaborationScene, 0, len(merged))
	for _, sc := range merged {
		out = append(out, sc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ResolveCollaborationScene finds a scene by name (case-insensitive).
func ResolveCollaborationScene(name string) (CollaborationScene, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, sc := range ListCollaborationScenes() {
		if strings.ToLower(sc.Name) == key {
			return sc, true
		}
	}
	return CollaborationScene{}, false
}

// CollectGitDiff gathers staged + unstaged git diff (bounded by maxBytes) for review scenes.
func CollectGitDiff(dir string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = 24000
	}
	var parts []string
	for _, args := range [][]string{
		{"diff", "--stat"},
		{"diff", "HEAD"},
	} {
		cmd := exec.Command("git", args...)
		if dir != "" {
			cmd.Dir = dir
		}
		var buf bytes.Buffer
		cmd.Stdout = &buf
		if cmd.Run() == nil {
			if s := strings.TrimSpace(buf.String()); s != "" {
				parts = append(parts, s)
			}
		}
	}
	// Fallback if HEAD doesn't exist yet
	if len(parts) == 0 {
		cmd := exec.Command("git", "diff")
		if dir != "" {
			cmd.Dir = dir
		}
		if out, err := cmd.Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
			parts = append(parts, strings.TrimSpace(string(out)))
		}
	}
	joined := strings.Join(parts, "\n\n")
	if len(joined) > maxBytes {
		joined = joined[:maxBytes] + fmt.Sprintf("\n\n...[diff truncated at %d bytes]", maxBytes)
	}
	return joined
}
