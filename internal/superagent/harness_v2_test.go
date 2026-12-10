package superagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStructuredAdapterAndResultIngestion(t *testing.T) {
	r := newTestRuntime(t)
	now := time.Now()
	r.state.Workers = []WorkerTask{
		{
			ID: "wk-struct-1", Codename: "#01", Role: "后端工程开发专员", Agent: "codex",
			Project: "demo", Status: WorkerRunning, CreatedAt: now, UpdatedAt: now,
		},
	}
	r.saveLocked()

	ad := GetAgentAdapter("codex")
	if ad.CompletionChannel() != "structured_stop_hook" || !ad.SupportsWorktree() {
		t.Fatalf("unexpected codex adapter capabilities: %+v", ad)
	}

	resPath := ad.ResultFilePath(filepath.Dir(r.path), "wk-struct-1")
	if err := WriteStructuredResult(resPath, StructuredRunResult{
		WorkerID: "wk-struct-1",
		Status:   "completed",
		Summary:  "单测全部通过，接口改造完成",
		ExitCode: 0,
	}); err != nil {
		t.Fatalf("WriteStructuredResult failed: %v", err)
	}

	r.processStructuredResults()

	snap := r.Snapshot()
	if snap.Workers[0].Status != WorkerDone || !strings.Contains(snap.Workers[0].Summary, "单测全部通过") {
		t.Fatalf("expected structured result ingestion to mark worker done without screen capture, got %+v", snap.Workers[0])
	}
	if _, err := os.Stat(resPath); !os.IsNotExist(err) {
		t.Fatalf("expected consumed structured result file to be removed")
	}
}

func TestDeterministicVerifierGateAndTaskBoardLifecycle(t *testing.T) {
	r := newTestRuntime(t)
	r.enforceGateInTest = true
	workDir := t.TempDir()
	flagFile := filepath.Join(workDir, "ready.ok")

	// 1. Create a machine-readable TaskBoard item
	taskItem, err := r.AddTask(TaskItem{
		Project:    "demo-app",
		Title:      "实现核心校验逻辑",
		Acceptance: "ready.ok 存在且验货脚本返回 0",
		Profile:    "backend-coder",
		VerifyCmd:  "test -f ready.ok || (echo 'missing ready.ok' >&2; exit 2)",
	})
	if err != nil || taskItem.ID != "T-01" {
		t.Fatalf("AddTask failed: %+v err=%v", taskItem, err)
	}

	// 2. Dispatch worker using reusable AgentProfile + linked TaskID + deterministic VerifyCmd
	w, err := r.DispatchWorker(DispatchRequest{
		Profile:   "backend-coder",
		Project:   "demo-app",
		Cwd:       workDir,
		Task:      "创建 ready.ok 并自验",
		VerifyCmd: taskItem.VerifyCmd,
		TaskID:    taskItem.ID,
		DependsOn: []string{"#99"}, // queue cleanly in unit test without live Rex
	})
	if err != nil {
		t.Fatalf("DispatchWorker with profile failed: %v", err)
	}
	if w.Role != "后端工程开发专员" || !w.Worktree || w.Profile != "backend-coder" {
		t.Fatalf("expected profile defaults applied, got %+v", w)
	}
	// Mark worker running (no real rex in unit test)
	r.mu.Lock()
	r.state.Workers[0].Status = WorkerRunning
	r.saveLocked()
	r.mu.Unlock()

	// 3. Worker tries to declare victory BEFORE ready.ok exists -> Verifier MUST bounce with raw stderr!
	bounceEv, err := r.ReportEvent(ReportRequest{
		WorkerID: w.ID,
		Kind:     EventCompleted,
		Summary:  "我已经做完了",
	})
	if err != nil {
		t.Fatalf("ReportEvent bounce returned error: %v", err)
	}
	if !strings.Contains(bounceEv.Summary, "missing ready.ok") {
		t.Fatalf("expected bounce event to include raw verifier stderr, got %q", bounceEv.Summary)
	}
	snap := r.Snapshot()
	if snap.Workers[0].Status != WorkerRunning || snap.Workers[0].GateBounceCount != 1 {
		t.Fatalf("expected worker bounced back to running with GateBounceCount=1, got %+v", snap.Workers[0])
	}

	// 4. Worker fixes the issue (creates ready.ok) and re-reports -> Verifier passes, WorkerDone + Task verified!
	if err := os.WriteFile(flagFile, []byte("ok\n"), 0o644); err != nil {
		t.Fatalf("write flagFile failed: %v", err)
	}
	_, err = r.ReportEvent(ReportRequest{
		WorkerID: w.ID,
		Kind:     EventCompleted,
		Summary:  "已补齐 ready.ok 并通过验货",
	})
	if err != nil {
		t.Fatalf("second ReportEvent failed: %v", err)
	}
	snap = r.Snapshot()
	if snap.Workers[0].Status != WorkerDone {
		t.Fatalf("expected worker done after verifier passed, got %+v", snap.Workers[0])
	}
	tb := r.LoadTaskBoard()
	if len(tb.Tasks) != 1 || tb.Tasks[0].Status != "verified" || !strings.Contains(tb.Tasks[0].Evidence, "ready.ok") {
		t.Fatalf("expected linked TaskBoard item marked verified with evidence, got %+v", tb.Tasks)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(r.path), "TASKS.md")); err != nil {
		t.Fatalf("expected TASKS.md mirror to be generated: %v", err)
	}
}
