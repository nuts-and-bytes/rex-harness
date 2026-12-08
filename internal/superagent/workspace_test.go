package superagent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceIsolationAndCrossProjectFlywheel(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("REX_PROJECTS_ROOT", filepath.Join(fakeHome, "RexProjects"))
	t.Setenv("REX_WORKSPACE", "")

	// 1. Initialize two separate project folders A and B
	metaA, err := InitProjectWorkspace("", "humandata-club", "agy", "HumanData bilingual site")
	if err != nil {
		t.Fatalf("init project A failed: %v", err)
	}
	metaB, err := InitProjectWorkspace("", "new-video-app", "codex", "New video app")
	if err != nil {
		t.Fatalf("init project B failed: %v", err)
	}
	for _, mustExist := range []string{
		filepath.Join(metaA.Dir, ".rex", "project.json"),
		filepath.Join(metaA.Dir, ".agents", "skills"),
		filepath.Join(metaA.Dir, "AGENTS.md"),
	} {
		if _, err := os.Stat(mustExist); err != nil {
			t.Fatalf("expected %s to exist: %v", mustExist, err)
		}
	}

	// 2. Work inside Project A: learn one project-only rule and one global rule
	t.Setenv("REX_WORKSPACE", metaA.Dir)
	if lbl := ActiveRouterSessionLabel(); lbl != "sa-humandata-club" {
		t.Fatalf("expected session label sa-humandata-club, got %q", lbl)
	}
	rtA := NewRuntime(nil, nil)
	projRule, _, err := rtA.LearnRule(LearnRequest{
		Scope:    "project",
		Project:  "humandata-club",
		RuleText: "仅限 humandata 官网使用暖纸色卡片配色",
	})
	if err != nil {
		t.Fatalf("learn project rule failed: %v", err)
	}
	globalRule, _, err := rtA.LearnRule(LearnRequest{
		Scope:    "global",
		RuleText: "所有项目交付前必须先跑自动化验货脚本并附实测证据",
	})
	if err != nil {
		t.Fatalf("learn global rule failed: %v", err)
	}

	// 3. Switch to Project B: must inherit globalRule, must NOT see Project A's projRule!
	t.Setenv("REX_WORKSPACE", metaB.Dir)
	if lbl := ActiveRouterSessionLabel(); lbl != "sa-new-video-app" {
		t.Fatalf("expected session label sa-new-video-app, got %q", lbl)
	}
	rtB := NewRuntime(nil, nil)
	ledB := rtB.LoadFlywheel()
	sawGlobal := false
	sawProjA := false
	for _, rl := range ledB.Rules {
		if rl.ID == globalRule.ID {
			sawGlobal = true
		}
		if rl.ID == projRule.ID {
			sawProjA = true
		}
	}
	if !sawGlobal {
		t.Fatalf("expected Project B to inherit global rule %s from shared mother library", globalRule.ID)
	}
	if sawProjA {
		t.Fatalf("Project A's project-scoped rule %s leaked into Project B!", projRule.ID)
	}

	// 4. Close/archive Project A and verify registry status updates
	archived, err := SetProjectStatus("humandata-club", "archived")
	if err != nil || archived.Status != "archived" {
		t.Fatalf("expected archived status, got %+v err=%v", archived, err)
	}

	// 5. Fuzzy matching by prefix ("human"), substring ("data"), and initials ("hc" / "nva")
	for _, q := range []string{"human", "data", "hc"} {
		got, err := ResolveProject(q)
		if err != nil || got.Slug != "humandata-club" {
			t.Fatalf("expected fuzzy query %q to resolve humandata-club, got %+v err=%v", q, got, err)
		}
	}
	if got, err := ResolveProject("nva"); err != nil || got.Slug != "new-video-app" {
		t.Fatalf("expected initials 'nva' to resolve new-video-app, got %+v err=%v", got, err)
	}

	// 6. Auto-rename draft project after first user requirement & preserve bound conversation ID
	draft, err := InitProjectWorkspace("", "draft-1208-1600", "agy", "")
	if err != nil {
		t.Fatalf("init draft failed: %v", err)
	}
	if _, err := BindProjectConversation(draft.Slug, "conv-xyz-123"); err != nil {
		t.Fatalf("bind draft conv failed: %v", err)
	}
	renamed, err := RenameProject(draft.Slug, "podcast-studio", "中文播客制作台")
	if err != nil || renamed.Slug != "podcast-studio" || renamed.RouterConversationID != "conv-xyz-123" {
		t.Fatalf("expected renamed project with preserved conv ID, got %+v err=%v", renamed, err)
	}
	if got, err := ResolveProject("pod"); err != nil || got.Slug != "podcast-studio" {
		t.Fatalf("expected prefix 'pod' to resolve renamed podcast-studio, got %+v err=%v", got, err)
	}
}
