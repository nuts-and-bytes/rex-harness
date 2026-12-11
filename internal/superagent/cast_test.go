package superagent

import (
	"strings"
	"testing"
)

func TestCollaborationScenesAndRoundCap(t *testing.T) {
	sc, ok := ResolveCollaborationScene("review")
	if !ok || sc.Access != "read" || sc.MaxRounds != 2 || !sc.IncludeDiff {
		t.Fatalf("expected built-in review scene with read/max_rounds=2/diff=true, got %+v ok=%v", sc, ok)
	}

	// Round 1 includes main review prompt + git diff
	p1, err := BuildCastPrompt(sc, CastRequest{Scene: "review", Task: "修复超时逻辑", Round: 1}, "+timeout := 60s")
	if err != nil || !strings.Contains(p1, "高、中、低") || !strings.Contains(p1, "+timeout := 60s") {
		t.Fatalf("unexpected round 1 review prompt: err=%v p1=%q", err, p1)
	}

	// Round 2 switches to FollowUp ("再来一轮") prompt
	p2, err := BuildCastPrompt(sc, CastRequest{Scene: "review", Task: "已修复高风险项", Round: 2}, "")
	if err != nil || !strings.Contains(p2, "第 2 轮") || !strings.Contains(p2, "不翻上一轮没报的旧代码") {
		t.Fatalf("expected round 2 follow-up prompt, got err=%v p2=%q", err, p2)
	}

	// Round 3 MUST be rejected by max_rounds=2 guard against infinite review loops
	if _, err := BuildCastPrompt(sc, CastRequest{Scene: "review", Task: "再审一遍", Round: 3}, ""); err == nil {
		t.Fatalf("expected round 3 to be blocked by max_rounds=2 cap")
	}

	// Custom agent-cast style Markdown scene parsing
	customMD := "---\nname: 文案顾问\ngist: 精修界面文案\naccess: read\nmax_rounds: 3\ndiff: false\nprefer: agy claude\nafter: 挑选最自然的表述落地\n---\n只挑晦涩表达并给大白话替代。\n=== 再来一轮 ===\n只复核改完后的顺口度。"
	parsed := ParseSceneMarkdown("copy", customMD, "project")
	if parsed.Title != "文案顾问" || parsed.MaxRounds != 3 || len(parsed.Prefer) != 2 || !strings.Contains(parsed.FollowUp, "顺口度") {
		t.Fatalf("unexpected parsed custom scene: %+v", parsed)
	}
}

func TestDiscoverLocalAgents(t *testing.T) {
	clis := DiscoverLocalAgents()
	if len(clis) < 5 {
		t.Fatalf("expected known CLI catalog to contain >=5 entries, got %d", len(clis))
	}
}
