package superagent

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSuperAgentStateAndEventFlow(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "superagent.json")
	rt := &Runtime{
		path:               tmp,
		runsDirOverride:    t.TempDir(),
		skipExternalNotify: true,
		state: State{
			Version: 1,
			Workers: []WorkerTask{
				{
					ID:        "wk-test1",
					Codename:  "SCOUT-02",
					Role:      "情报侦察",
					Agent:     "grok",
					Project:   "官网改版",
					Task:      "调研竞品",
					Status:    WorkerRunning,
					CreatedAt: time.Now(),
					UpdatedAt: time.Now(),
				},
			},
		},
	}
	rt.saveLocked()

	ev, err := rt.ReportEvent(ReportRequest{
		WorkerID: "wk-test1",
		Kind:     EventDecisionNeeded,
		Stage:    "调研取证",
		Summary:  "需要确认采用方案 A 还是方案 B",
	})
	if err != nil {
		t.Fatalf("report decision_needed failed: %v", err)
	}
	if ev.Kind != EventDecisionNeeded {
		t.Fatalf("expected decision_needed, got %v", ev.Kind)
	}
	snap := rt.Snapshot()
	if snap.Workers[0].Status != WorkerWaiting || snap.Workers[0].DecisionNeeded == "" {
		t.Fatalf("expected worker waiting with decision text, got %+v", snap.Workers[0])
	}

	_, err = rt.ReportEvent(ReportRequest{
		WorkerID: "SCOUT-02",
		Kind:     EventCompleted,
		Summary:  "调研报告已完成",
	})
	if err != nil {
		t.Fatalf("report completed failed: %v", err)
	}
	snap = rt.Snapshot()
	if snap.Workers[0].Status != WorkerDone || snap.Workers[0].DecisionNeeded != "" {
		t.Fatalf("expected worker done and decision cleared, got %+v", snap.Workers[0])
	}
}

func TestPeerCollaborationMaxRoundsEscalation(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "superagent.json")
	rt := &Runtime{
		path:               tmp,
		runsDirOverride:    t.TempDir(),
		skipExternalNotify: true,
		state: State{
			Version: 1,
			Workers: []WorkerTask{
				{ID: "wk-a", Codename: "FORGE-03", Role: "开发助手", Agent: "codex", Status: WorkerRunning},
				{ID: "wk-b", Codename: "CRITIC-04", Role: "挑刺审查", Agent: "agy", Status: WorkerRunning},
			},
		},
	}
	rt.saveLocked()

	for round := 1; round <= MaxPeerRounds; round++ {
		from, to := "FORGE-03", "CRITIC-04"
		if round%2 == 0 {
			from, to = "CRITIC-04", "FORGE-03"
		}
		link, escalated, err := rt.SendPeerMessage(from, to, "对齐接口字段")
		if err != nil {
			t.Fatalf("round %d failed: %v", round, err)
		}
		if escalated || link.Rounds != round {
			t.Fatalf("round %d unexpected: escalated=%v rounds=%d", round, escalated, link.Rounds)
		}
	}

	// 4th attempt must escalate to human decision instead of looping
	link, escalated, err := rt.SendPeerMessage("FORGE-03", "CRITIC-04", "还是有分歧")
	if err != nil {
		t.Fatalf("escalation round failed: %v", err)
	}
	if !escalated || !link.Escalated {
		t.Fatalf("expected auto-escalation after %d rounds", MaxPeerRounds)
	}
	snap := rt.Snapshot()
	if snap.Workers[0].Status != WorkerWaiting || snap.Workers[0].DecisionNeeded == "" {
		t.Fatalf("expected sender worker waiting for human decision, got %+v", snap.Workers[0])
	}
}

func TestSafeAutoApproveCommand(t *testing.T) {
	safe := []string{
		`ls -la "/Users/dev/workspace/field-opt" 2>/dev/null || echo "dir not exists yet"`,
		`rg -n "foo" /tmp/demo`,
		`git status`,
		`git pull origin main`,
		`gh repo list --limit 50`,
		`ls -la > /tmp/out.txt`,
		`go test ./...`,
		`rex-hub sa report --worker wk-1 --kind completed --summary "done"`,
		`lark-cli mail +messages-list --limit 10`,
		`gh api repos/cursor/plugins/contents/pstack/skills --jq '.[].name' 2>&1 | sort`,
	}
	for _, c := range safe {
		if !isSafeAutoApproveCommand(c) {
			t.Errorf("expected safe command to auto-approve: %s", c)
		}
	}

	unsafe := []string{
		`rm -rf /Users/dev/important`,
		`git push origin main`,
		`gh api -X POST repos/foo/bar/issues`,
		`lark-cli im +messages-send --user-id ou_xxx --text "hi"`,
		`echo "bad" > /etc/hosts`,
		`sudo xattr -dr com.apple.quarantine /Applications/Rex.app`,
		`curl -X POST https://example.com`,
		`echo $(rm -rf /tmp/x)`,
	}
	for _, c := range unsafe {
		if isSafeAutoApproveCommand(c) {
			t.Errorf("expected risky command to require human approval: %s", c)
		}
	}
}
