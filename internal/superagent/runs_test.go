package superagent

import (
	"testing"
	"time"
)

func TestGroupRunsByProjectAndSkipEmpty(t *testing.T) {
	r := newTestRuntime(t)
	now := time.Now()

	// Empty session restart should NOT write a run file.
	r.RegisterRouter("agy", "sess-empty-1", "blk-1")
	r.RegisterRouter("agy", "sess-empty-2", "blk-2")
	if runs := r.ListRuns(); len(runs) != 0 {
		t.Fatalf("expected 0 runs for empty restarts, got %d", len(runs))
	}

	// Simulate 2 separate runs belonging to the same project + 1 run for another project via Cwd fallback.
	r.state.RunID = "2026-12-02-151515"
	r.state.Router.StartedAt = now.Add(-24 * time.Hour)
	r.state.Workers = []WorkerTask{
		{ID: "w1", Codename: "#01", Project: "bilingual-portal", Status: WorkerDone},
		{ID: "w2", Codename: "#02", Project: "bilingual-portal", Status: WorkerDone},
	}
	r.syncCurrentRunLocked()

	r.state.RunID = "2026-12-04-120130"
	r.state.Router.StartedAt = now.Add(-2 * time.Hour)
	r.state.Workers = []WorkerTask{
		{ID: "w3", Codename: "#01", Project: "bilingual-portal", Status: WorkerDone},
	}
	r.syncCurrentRunLocked()

	r.state.RunID = "2026-12-04-130000"
	r.state.Router.StartedAt = now.Add(-1 * time.Hour)
	r.state.Workers = []WorkerTask{
		{ID: "w4", Codename: "#01", Cwd: "/tmp/demo-app", Status: WorkerFailed},
	}
	r.syncCurrentRunLocked()

	runs := r.ListRuns()
	if len(runs) != 3 {
		t.Fatalf("expected 3 non-empty runs, got %d", len(runs))
	}

	groups := GroupRunsByProject(runs)
	if len(groups) != 2 {
		t.Fatalf("expected 2 project groups, got %d: %+v", len(groups), groups)
	}

	var hdc *ProjectRunGroup
	for i := range groups {
		if groups[i].Project == "bilingual-portal" {
			hdc = &groups[i]
		}
	}
	if hdc == nil {
		t.Fatalf("expected bilingual-portal group, got %+v", groups)
	}
	if len(hdc.Runs) != 2 || hdc.TotalWorkers != 3 || hdc.Metrics.CompletedWorkers != 3 {
		t.Fatalf("unexpected bilingual-portal aggregation: runs=%d total=%d completed=%d",
			len(hdc.Runs), hdc.TotalWorkers, hdc.Metrics.CompletedWorkers)
	}

	shares := SortedModelShares(map[string]int{"codex": 3, "agy": 1})
	if len(shares) != 2 || shares[0].Model != "CODEX" || shares[0].Percent != 75 {
		t.Fatalf("unexpected model shares: %+v", shares)
	}
	if got := FormatDurationShort(26*time.Hour + 10*time.Minute); got != "1天2小时" {
		t.Fatalf("unexpected FormatDurationShort: %s", got)
	}
	overview := BuildProjectOverview(*hdc, ProjectMemory{Goal: "上线个人工作台", CurrentPhase: "公网验收"})
	if len(overview) < 3 {
		t.Fatalf("expected >=3 overview lines, got %v", overview)
	}
}
