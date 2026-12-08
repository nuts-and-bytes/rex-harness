package superagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectMemoryPersistenceAndAnchor(t *testing.T) {
	tmp := t.TempDir()
	rt := &Runtime{
		path:              filepath.Join(tmp, "superagent.json"),
		runsDirOverride:   filepath.Join(tmp, "runs"),
		memoryDirOverride: filepath.Join(tmp, "memory"),
		state: State{
			Version: 1,
			Workers: []WorkerTask{
				{
					ID:       "wk-1",
					Codename: "#37",
					Role:     "v4全站公网上线专员",
					Project:  "bilingual-portal",
					Status:   WorkerDone,
					Summary:  "新版已上线 https://example.com/ 报告在 /tmp/report.md",
				},
			},
		},
	}

	pm, err := rt.UpdateProjectMemory(MemoryUpdate{
		Project:      "bilingual-portal",
		Goal:         "打造面向投资人与外部读者的双语 Bilingual Dev Portal 网站与早报体系",
		CurrentPhase: "v4 公网上线完成，准备下一阶段正式登录与订阅",
		Decisions: []string{
			"品牌定稿方案 B（信号脉冲标）",
			"品牌定稿方案 B（信号脉冲标）", // duplicate should be deduplicated
			"公众号简介定稿投资人视角版",
		},
		Constraints: []string{
			"核心生产知识库与自动出刊绝对不可中断",
		},
		AddTodos: []string{
			"清理 5 个 P1 边角体验问题",
			"接入正式邮箱订阅与读者登录",
		},
	})
	if err != nil {
		t.Fatalf("UpdateProjectMemory failed: %v", err)
	}
	if len(pm.Decisions) != 2 {
		t.Fatalf("expected 2 deduplicated decisions, got %d", len(pm.Decisions))
	}

	// Mark one todo as done
	pm, err = rt.UpdateProjectMemory(MemoryUpdate{
		Project:   "bilingual-portal",
		DoneTodos: []string{"5 个 P1 边角"},
	})
	if err != nil {
		t.Fatalf("DoneTodos update failed: %v", err)
	}
	if len(pm.OpenTodos) != 1 || !strings.Contains(pm.OpenTodos[0].Text, "正式邮箱订阅") {
		t.Fatalf("unexpected remaining todos: %+v", pm.OpenTodos)
	}

	// Sync should harvest worker artifacts and keep markdown on disk
	synced := rt.SyncProjectMemories()
	if len(synced) != 1 {
		t.Fatalf("expected 1 synced memory path, got %d", len(synced))
	}
	mdBytes, err := os.ReadFile(synced[0])
	if err != nil {
		t.Fatalf("read synced markdown failed: %v", err)
	}
	mdText := string(mdBytes)
	for _, want := range []string{"bilingual-portal", "品牌定稿方案 B", "核心生产知识库", "https://example.com/"} {
		if !strings.Contains(mdText, want) {
			t.Fatalf("expected markdown to contain %q, got:\n%s", want, mdText)
		}
	}

	anchor := rt.BuildAnchorSummary()
	for _, want := range []string{
		"[项目主记忆恢复]",
		"当前主项目：bilingual-portal",
		"品牌定稿方案 B",
		"核心生产知识库",
		"正式邮箱订阅",
		"完整主记忆文件：",
	} {
		if !strings.Contains(anchor, want) {
			t.Fatalf("expected anchor to contain %q, got:\n%s", want, anchor)
		}
	}
}

func TestEvaluateAutoCompactAndContextLeft(t *testing.T) {
	if pct := parseContextLeftPct("foo\n29% context left · ? for shortcuts\n"); pct != 29 {
		t.Fatalf("expected 29%% context left, got %d", pct)
	}
	if pct := parseContextLeftPct("accept-edits · Gemini 4 Neon · high\n"); pct != -1 {
		t.Fatalf("expected -1 when no context left indicator, got %d", pct)
	}

	now := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)

	// 1. Cooldown blocks regular triggers
	supCool := SupervisorStatus{
		LastAutoCompactAt:       now.Add(-5 * time.Minute),
		RouterTurnsSinceCompact: 15,
	}
	if ok, _ := evaluateAutoCompact(now, supCool, 20, 10, 0, 0); ok {
		t.Fatal("cooldown should prevent back-to-back regular compaction")
	}

	// 2. Post-loop-break overrides regular 10m cooldown (only needs 1m)
	supLoop := SupervisorStatus{
		LastAutoCompactAt: now.Add(-3 * time.Minute),
		LastLoopBreakAt:   now.Add(-10 * time.Second),
	}
	if ok, reason := evaluateAutoCompact(now, supLoop, -1, 5, 0, 0); !ok || !strings.Contains(reason, "熔断") {
		t.Fatalf("expected post-loop-break compact, got ok=%v reason=%q", ok, reason)
	}

	// 3. Milestone trigger: >=5 new completed workers and pipeline resting
	supMile := SupervisorStatus{
		LastAutoCompactAt:      now.Add(-20 * time.Minute),
		LastCompactDoneWorkers: 10,
	}
	if ok, reason := evaluateAutoCompact(now, supMile, -1, 15, 0, 0); !ok || !strings.Contains(reason, "阶段里程碑") {
		t.Fatalf("expected milestone trigger, got ok=%v reason=%q", ok, reason)
	}
	// Should NOT trigger milestone at 5 new done while another worker is still actively running
	if ok, _ := evaluateAutoCompact(now, supMile, -1, 15, 1, 0); ok {
		t.Fatal("should wait for active worker to finish before 5-worker milestone trigger")
	}

	// 4. Low context trigger
	supLow := SupervisorStatus{
		LastAutoCompactAt: now.Add(-20 * time.Minute),
	}
	if ok, reason := evaluateAutoCompact(now, supLow, 30, 1, 1, 0); !ok || !strings.Contains(reason, "30%") {
		t.Fatalf("expected low context trigger, got ok=%v reason=%q", ok, reason)
	}

	// 5. Long-run safety net (>90m with activity)
	supAge := SupervisorStatus{
		LastAutoCompactAt:       now.Add(-95 * time.Minute),
		RouterTurnsSinceCompact: 4,
	}
	if ok, reason := evaluateAutoCompact(now, supAge, -1, 1, 0, 0); !ok || !strings.Contains(reason, "长程运行") {
		t.Fatalf("expected long-run safety net trigger, got ok=%v reason=%q", ok, reason)
	}
}
