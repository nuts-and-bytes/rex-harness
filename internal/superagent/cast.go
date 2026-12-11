package superagent

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// DiscoveredCLI describes an AI coding CLI detected on the local machine.
type DiscoveredCLI struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Binary    string `json:"binary"`
	Path      string `json:"path,omitempty"`
	Installed bool   `json:"installed"`
	Protocol  string `json:"protocol"` // "native" | "acp"
}

var knownLocalCLIs = []DiscoveredCLI{
	{ID: "agy", Name: "Antigravity (Gemini)", Binary: "agy", Protocol: "native"},
	{ID: "codex", Name: "Codex (OpenAI GPT)", Binary: "codex", Protocol: "native"},
	{ID: "claude", Name: "Claude Code (Anthropic)", Binary: "claude", Protocol: "native"},
	{ID: "gemini", Name: "Gemini CLI", Binary: "gemini", Protocol: "acp"},
	{ID: "grok", Name: "Grok Build", Binary: "grok", Protocol: "acp"},
	{ID: "opencode", Name: "OpenCode", Binary: "opencode", Protocol: "acp"},
	{ID: "dsh", Name: "DeepSeek Harness", Binary: "dsh", Protocol: "acp"},
	{ID: "qwen", Name: "Qwen Code (通义千问)", Binary: "qwen", Protocol: "acp"},
	{ID: "kimi", Name: "Kimi Code (月之暗面)", Binary: "kimi", Protocol: "acp"},
	{ID: "minimax", Name: "MiniMax Code", Binary: "mcode", Protocol: "acp"},
	{ID: "codebuddy", Name: "CodeBuddy (腾讯)", Binary: "codebuddy", Protocol: "acp"},
}

// DiscoverLocalAgents scans PATH in milliseconds to report all installed AI coding CLIs.
func DiscoverLocalAgents() []DiscoveredCLI {
	out := make([]DiscoveredCLI, 0, len(knownLocalCLIs))
	for _, spec := range knownLocalCLIs {
		cp := spec
		if p, err := exec.LookPath(spec.Binary); err == nil {
			cp.Installed = true
			cp.Path = p
		}
		out = append(out, cp)
	}
	return out
}

// CastRequest invokes a lightweight synchronous second-opinion / review call without opening a Rex Tab.
type CastRequest struct {
	Scene   string        `json:"scene"` // review | plan | check | ask | custom
	To      string        `json:"to,omitempty"`
	Me      string        `json:"me,omitempty"`
	Cwd     string        `json:"cwd,omitempty"`
	Task    string        `json:"task"`
	Round   int           `json:"round,omitempty"`
	Timeout time.Duration `json:"timeout,omitempty"`
}

// CastResult returns the synchronous consultation output plus the scene's `after_hint` for Chief Bot.
type CastResult struct {
	Scene      string `json:"scene"`
	Engine     string `json:"engine"`
	Round      int    `json:"round"`
	MaxRounds  int    `json:"max_rounds"`
	Output     string `json:"output"`
	AfterHint  string `json:"after_hint,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// BuildCastPrompt assembles the exact prompt sent to the consulted model (exposed for unit tests).
func BuildCastPrompt(sc CollaborationScene, req CastRequest, diffText string) (string, error) {
	round := req.Round
	if round <= 0 {
		round = 1
	}
	if sc.MaxRounds > 0 && round > sc.MaxRounds {
		return "", fmt.Errorf("场景「%s」已达到最大轮次上限 (%d 轮)，为防止审查死循环已阻止继续发起第 %d 轮", sc.Name, sc.MaxRounds, round)
	}
	var b strings.Builder
	if round >= 2 && strings.TrimSpace(sc.FollowUp) != "" {
		b.WriteString(sc.FollowUp)
	} else {
		b.WriteString(sc.Prompt)
	}
	b.WriteString("\n\n【任务与背景】\n")
	b.WriteString(strings.TrimSpace(req.Task))
	if strings.TrimSpace(diffText) != "" {
		b.WriteString("\n\n【当前未提交改动 (git diff)】\n```diff\n")
		b.WriteString(diffText)
		b.WriteString("\n```")
	}
	return b.String(), nil
}

// pickCastEngine selects an explicit target or the first installed preferred engine != me.
func pickCastEngine(sc CollaborationScene, explicitTo, me string) (string, error) {
	meLow := strings.ToLower(strings.TrimSpace(me))
	if to := strings.ToLower(strings.TrimSpace(explicitTo)); to != "" {
		return to, nil
	}
	installed := map[string]bool{}
	for _, cli := range DiscoverLocalAgents() {
		if cli.Installed {
			installed[cli.ID] = true
		}
	}
	for _, pref := range sc.Prefer {
		p := strings.ToLower(strings.TrimSpace(pref))
		if p != "" && p != meLow && installed[p] {
			return p, nil
		}
	}
	for id := range installed {
		if id != meLow {
			return id, nil
		}
	}
	return "", fmt.Errorf("未检测到可用的其他本机 AI CLI（可用 `rex-hub sa discover` 查看）")
}

// RunFastCast executes a fast synchronous consultation (ask/plan/check/review) via direct CLI subprocess
// without allocating a Rex Tab or worker slot.
func RunFastCast(req CastRequest) (CastResult, error) {
	sc, ok := ResolveCollaborationScene(req.Scene)
	if !ok {
		return CastResult{}, fmt.Errorf("未找到协作场景「%s」（可用 `rex-hub sa scenes` 查看）", req.Scene)
	}
	round := req.Round
	if round <= 0 {
		round = 1
	}
	diffText := ""
	if sc.IncludeDiff && req.Cwd != "" {
		diffText = CollectGitDiff(req.Cwd, 24000)
	}
	prompt, err := BuildCastPrompt(sc, req, diffText)
	if err != nil {
		return CastResult{}, err
	}
	engine, err := pickCastEngine(sc, req.To, req.Me)
	if err != nil {
		return CastResult{}, err
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var cmd *exec.Cmd
	switch engine {
	case "codex":
		args := []string{"exec", "--skip-git-repo-check"}
		if sc.Access == "read" {
			args = append(args, "--sandbox", "read-only")
		}
		args = append(args, "-")
		cmd = exec.CommandContext(ctx, "codex", args...)
		cmd.Stdin = strings.NewReader(prompt)
	case "agy":
		args := []string{"--print", prompt}
		if sc.Access == "read" {
			args = append(args, "--mode", "plan")
		}
		cmd = exec.CommandContext(ctx, "agy", args...)
	case "claude":
		args := []string{"-p", prompt}
		cmd = exec.CommandContext(ctx, "claude", args...)
	default:
		cmd = exec.CommandContext(ctx, engine, "-p", prompt)
	}
	if strings.TrimSpace(req.Cwd) != "" {
		cmd.Dir = req.Cwd
	}

	start := time.Now()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	elapsed := time.Since(start).Milliseconds()

	outText := strings.TrimSpace(stdout.String())
	if outText == "" {
		outText = strings.TrimSpace(stderr.String())
	}
	if runErr != nil && outText == "" {
		return CastResult{}, fmt.Errorf("快速协同调用 %s 失败: %w", engine, runErr)
	}
	return CastResult{
		Scene:      sc.Name,
		Engine:     engine,
		Round:      round,
		MaxRounds:  sc.MaxRounds,
		Output:     outText,
		AfterHint:  sc.AfterHint,
		DurationMs: elapsed,
	}, nil
}
