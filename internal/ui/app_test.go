package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/nuts-and-bytes/rex-harness/internal/model"
	"github.com/nuts-and-bytes/rex-harness/internal/provider"
)

func TestThreeLevelHierarchyAutoNamingAndScheduleMerge(t *testing.T) {
	app := NewApp(ModeFloating)
	app.loading = false
	app.activeAgent = model.AgentCodex

	c1 := model.Conversation{
		Key:       "codex:1",
		Agent:     model.AgentCodex,
		ID:        "1",
		Title:     "Agent 自动化中台按规则「真实任务：服务健康巡检（每5分钟）」把这件活派给你。发生了：schedule.tick",
		Cwd:       "/Users/dev/workspace/talent-agent",
		CreatedAt: time.Now().Add(-10 * time.Minute),
		UpdatedAt: time.Now().Add(-2 * time.Minute),
	}
	c2 := model.Conversation{
		Key:       "codex:2",
		Agent:     model.AgentCodex,
		ID:        "2",
		Title:     "Agent 自动化中台按规则「真实任务：服务健康巡检（每5分钟）」把这件活派给你。发生了：schedule.tick",
		Cwd:       "/Users/dev/workspace/talent-agent",
		CreatedAt: time.Now().Add(-20 * time.Minute),
		UpdatedAt: time.Now().Add(-7 * time.Minute),
	}
	c3 := model.Conversation{
		Key:       "codex:3",
		Agent:     model.AgentCodex,
		ID:        "3",
		Title:     "修复登录态失效问题",
		Cwd:       "/Users/dev/workspace/company-web",
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local),
		UpdatedAt: time.Now().Add(-1 * time.Hour),
	}
	provider.EnrichNaming(&c1)
	provider.EnrichNaming(&c2)
	provider.EnrichNaming(&c3)

	if !c1.IsScheduled || c1.ScheduleGroup != "服务健康巡检（每5分钟）" {
		t.Fatalf("expected scheduled group '服务健康巡检（每5分钟）', got isSched=%v group=%q", c1.IsScheduled, c1.ScheduleGroup)
	}
	if c3.AutoTitle != "1201｜修复｜修复登录态失效问题" {
		t.Fatalf("expected local codex auto-title '1201｜修复｜修复登录态失效问题', got %q", c3.AutoTitle)
	}

	app.allConvs = []model.Conversation{c1, c2, c3}

	// Render Floating Liquid Glass view
	app.Update(tea.WindowSizeMsg{Width: 108, Height: 28})
	fv := app.View()
	if !strings.Contains(fv, "╭") || !strings.Contains(fv, "╰") {
		t.Fatalf("expected Liquid Glass rounded frame in view")
	}
	if !strings.Contains(fv, "Antigravity") || !strings.Contains(fv, "Codex") {
		t.Fatalf("expected Agent-first top tabs in view")
	}
	if !strings.Contains(fv, "1201｜修复｜修复登录态失效问题") {
		t.Fatalf("expected auto-named conversation in uncategorized view:\n%s", fv)
	}

	// Verify scheduled tasks are merged into 1 group row inside __sched__
	entries := app.sidebarEntries()
	schedIdx := -1
	for i, e := range entries {
		if e.id == "__sched__" {
			schedIdx = i
			break
		}
	}
	if schedIdx < 0 {
		t.Fatalf("expected __sched__ folder in sidebar entries: %+v", entries)
	}
	app.folderIdx = schedIdx
	rows := app.visibleListRows()
	if len(rows) != 1 || !rows[0].isSchedGroup || rows[0].groupCount != 2 {
		t.Fatalf("expected 1 merged scheduled task row with count=2, got %+v", rows)
	}

	// Dock view render check
	app.mode = ModeDock
	app.Update(tea.WindowSizeMsg{Width: 30, Height: 28})
	dv := app.View()
	if !strings.Contains(dv, "AGY") || !strings.Contains(dv, "CDX") {
		t.Fatalf("dock view missing Agent tabs:\n%s", dv)
	}
}
