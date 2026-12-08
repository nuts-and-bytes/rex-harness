package superagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExtractArtifactsAndAnchorSummary(t *testing.T) {
	dir := t.TempDir()
	htmlFile := filepath.Join(dir, "preview.html")
	if err := os.WriteFile(htmlFile, []byte("<html>ok</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	summary := "已生成预览页 preview.html，线上地址 https://example.com/demo，交互作品 open-artifacts://artifact/art_demo123，文档保存在 /tmp/report.md。"
	arts := ExtractArtifacts(summary, dir)
	if len(arts) != 4 {
		t.Fatalf("expected 4 artifacts, got %d: %v", len(arts), arts)
	}

	r := newTestRuntime(t)
	now := time.Now()
	r.state.Workers = []WorkerTask{
		{ID: "wk-1", Codename: "#01", Role: "品牌主创", Agent: "agy", Project: "网站 v4", Status: WorkerDone, Cwd: dir, Summary: summary, CreatedAt: now, UpdatedAt: now},
		{ID: "wk-2", Codename: "#02", Role: "邮箱专员", Agent: "codex", Project: "邮箱配置", Status: WorkerWaiting, DecisionNeeded: "确认转发到哪个公司邮箱", CreatedAt: now, UpdatedAt: now},
		{ID: "wk-3", Codename: "#03", Role: "上线验收", Agent: "codex", Project: "网站 v4", Status: WorkerQueued, CreatedAt: now, UpdatedAt: now},
	}
	r.saveLocked()

	anchor := r.BuildAnchorSummary()
	if !strings.Contains(anchor, "项目主记忆恢复") || !strings.Contains(anchor, "待拍板") || !strings.Contains(anchor, "流水线排队(1)") || !strings.Contains(anchor, "https://example.com/demo") {
		t.Fatalf("unexpected anchor summary: %s", anchor)
	}

	if err := r.ResolveDecision("#02", "转发到 ops@example.com"); err != nil {
		t.Fatalf("ResolveDecision failed: %v", err)
	}
	st := r.Snapshot()
	if st.Workers[1].DecisionNeeded != "" || st.Workers[1].Status != WorkerRunning {
		t.Fatalf("expected #02 decision cleared and running, got %+v", st.Workers[1])
	}

	groups := CollectProjectArtifacts([]RunRecord{{StartedAt: now, Workers: r.state.Workers}})
	if len(groups) < 3 {
		t.Fatalf("expected >=3 categorized artifact groups (interactive/web/doc), got %d: %+v", len(groups), groups)
	}
	if groups[0].Category != "interactive" {
		t.Fatalf("expected interactive Open Artifacts group first, got %s", groups[0].Category)
	}
}
