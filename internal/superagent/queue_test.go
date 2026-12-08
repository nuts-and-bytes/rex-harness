package superagent

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestRuntime(t *testing.T) *Runtime {
	t.Helper()
	dir := t.TempDir()
	r := &Runtime{
		path:               filepath.Join(dir, "superagent.json"),
		runsDirOverride:    filepath.Join(dir, "runs"),
		memoryDirOverride:  filepath.Join(dir, "memory"),
		skipExternalNotify: true,
		state: State{
			Version: 1,
			Updated: time.Now(),
		},
	}
	r.saveLocked()
	return r
}

func TestDispatchAutoQueuesWhenAtCapAndWithDependencies(t *testing.T) {
	r := newTestRuntime(t)

	// Seed 6 active running workers (4 codex + 2 agy) to fill all tiered concurrency slots
	now := time.Now()
	r.state.Workers = []WorkerTask{
		{ID: "wk-1", Codename: "#01", Role: "摸底专员", Agent: "codex", Status: WorkerRunning, RexBlock: "blk-1", CreatedAt: now, UpdatedAt: now},
		{ID: "wk-2", Codename: "#02", Role: "对标调研", Agent: "codex", Status: WorkerRunning, RexBlock: "blk-2", CreatedAt: now, UpdatedAt: now},
		{ID: "wk-3", Codename: "#03", Role: "方案架构", Agent: "codex", Status: WorkerRunning, RexBlock: "blk-3", CreatedAt: now, UpdatedAt: now},
		{ID: "wk-4", Codename: "#04", Role: "后端索引", Agent: "codex", Status: WorkerRunning, RexBlock: "blk-4", CreatedAt: now, UpdatedAt: now},
		{ID: "wk-5", Codename: "#05", Role: "视觉设计", Agent: "agy", Status: WorkerRunning, RexBlock: "blk-5", CreatedAt: now, UpdatedAt: now},
		{ID: "wk-6", Codename: "#06", Role: "动效精修", Agent: "agy", Status: WorkerRunning, RexBlock: "blk-6", CreatedAt: now, UpdatedAt: now},
	}
	r.saveLocked()

	// 7th dispatch must seamlessly queue instead of returning an error
	w7, err := r.DispatchWorker(DispatchRequest{
		Role:    "首页改版主创",
		Agent:   "agy",
		Project: "网站 v4",
		Task:    "基于调研方案重写首页",
	})
	if err != nil {
		t.Fatalf("expected seamless queue, got error: %v", err)
	}
	if w7.Status != WorkerQueued {
		t.Fatalf("expected WorkerQueued, got %s", w7.Status)
	}
	if w7.Codename != "#07" {
		t.Fatalf("expected codename #07, got %s", w7.Codename)
	}

	// 8th dispatch with --after #01 must queue with DependsOn preserved
	w8, err := r.DispatchWorker(DispatchRequest{
		Role:      "上线验收专员",
		Agent:     "codex",
		Project:   "网站 v4",
		Task:      "等 #01 和 #07 完成后跑通验收",
		DependsOn: []string{"#01", "#07"},
	})
	if err != nil {
		t.Fatalf("expected queued dependent worker, got error: %v", err)
	}
	if w8.Status != WorkerQueued || len(w8.DependsOn) != 2 {
		t.Fatalf("unexpected queued dependent worker: %+v", w8)
	}

	// ListQueuedWorkers should return both in FIFO order
	q := r.ListQueuedWorkers()
	if len(q) != 2 || q[0].Codename != "#07" || q[1].Codename != "#08" {
		t.Fatalf("unexpected queue list: %+v", q)
	}

	// Dependency evaluation before completion -> not ready
	ready, failed, _ := r.evaluateDependenciesLocked([]string{"#01"})
	if ready || len(failed) != 0 {
		t.Fatalf("expected #01 not ready yet, got ready=%v failed=%v", ready, failed)
	}

	// Mark #01 done with summary -> dependency ready + summary carried forward
	r.state.Workers[0].Status = WorkerDone
	r.state.Workers[0].Summary = "老站代码已盘点完毕，产出在 audit.md"
	ready, failed, depCtx := r.evaluateDependenciesLocked([]string{"#01"})
	if !ready || len(failed) != 0 || !strings.Contains(depCtx, "audit.md") {
		t.Fatalf("expected #01 ready with summary, got ready=%v failed=%v ctx=%q", ready, failed, depCtx)
	}

	// Mark #02 failed -> dependent task detects failure immediately
	r.state.Workers[1].Status = WorkerFailed
	ready, failed, _ = r.evaluateDependenciesLocked([]string{"#01", "#02"})
	if ready || len(failed) != 1 || failed[0] != "#02" {
		t.Fatalf("expected #02 failed detection, got ready=%v failed=%v", ready, failed)
	}

	// CancelQueuedWorker cancels #08 cleanly
	canceled, err := r.CancelQueuedWorker("#08")
	if err != nil {
		t.Fatalf("cancel queued failed: %v", err)
	}
	if canceled.Status != WorkerFailed {
		t.Fatalf("expected canceled worker status failed, got %s", canceled.Status)
	}
	if len(r.ListQueuedWorkers()) != 1 {
		t.Fatalf("expected 1 remaining queued worker, got %d", len(r.ListQueuedWorkers()))
	}

	// Tiered cap check: 2 active AGY blocks 3rd AGY, but still allows lightweight Codex
	if ok, _ := canLaunchAgent("agy", 3, 2); ok {
		t.Fatalf("expected 3rd AGY to be queued when 2 AGY already running")
	}
	if ok, _ := canLaunchAgent("codex", 3, 2); !ok {
		t.Fatalf("expected lightweight Codex to launch even when AGY slots are full")
	}

	// Shared board renders active + completed + queued sections cleanly
	board := r.BuildSharedBoard("")
	if !strings.Contains(board, "全局共享任务板") || !strings.Contains(board, "audit.md") {
		t.Fatalf("unexpected shared board output:\n%s", board)
	}
}
