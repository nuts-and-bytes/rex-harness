package superagent

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestWorkerIdleDetectionAndSummary(t *testing.T) {
	busyScreen := `
● Explored 1 file (wave2-home.schema.json)
⣻  0/7 steps · Building catalog 35s
────────────────────────────────────────────
>
────────────────────────────────────────────
esc to cancel           auto · Gemini 4 Neon · high
`
	if isWorkerIdleAtPrompt(busyScreen) {
		t.Fatalf("expected busy worker with spinner/esc to cancel NOT to be idle")
	}

	doneScreen := `
● Ran 2 commands (pytest)
全量论文与行业资讯索引已全部构建并验证通过。
产物已写入 field-opt/42-full-corpus-feed-index-prep.md。
────────────────────────────────────────────
>
────────────────────────────────────────────
? for shortcuts         auto · Gemini 4 Neon · high
`
	if !isWorkerIdleAtPrompt(doneScreen) {
		t.Fatalf("expected finished worker sitting at empty prompt to be detected as idle")
	}
	sum := extractWorkerFinalSummary(doneScreen)
	if !strings.Contains(sum, "全量论文与行业资讯索引") {
		t.Fatalf("unexpected extracted summary: %q", sum)
	}
}

const codexDoneScreen = `
» Validate the completion report.

• The checks passed. The record includes commands still running in the old version.

────────────────────────────────────────────────────────────────────────────────
» Ask Codex to do anything
────────────────────────────────────────────────────────────────────────────────
  GPT-6.2-Sol ultra ultrafast · ~ · Completion verification
  ← for agents · ? for shortcuts                       ⚠ 1 warning · f2 to view
`

func TestCodexIdlePlaceholder(t *testing.T) {
	if !isWorkerIdleAtPrompt(codexDoneScreen) {
		t.Fatal("expected Codex with a final response and its placeholder to be idle")
	}
}

func TestCodexIdleNeedsFinalResponseAndNoRunningCommand(t *testing.T) {
	for name, screen := range map[string]string{
		"busy":       strings.Replace(codexDoneScreen, "• The checks passed.", "• Working (18s • esc to interrupt)\n  The checks passed.", 1),
		"background": codexDoneScreen + "  1 background terminal running · /ps to view\n",
		"draft":      strings.Replace(codexDoneScreen, "» Ask Codex to do anything", "» Continue with the next step", 1),
		"tools only": strings.Replace(codexDoneScreen, "• The checks passed.", "• Ran go test ./...", 1),
		"initial":    codexDoneScreen[strings.Index(codexDoneScreen, "──"):],
	} {
		t.Run(name, func(t *testing.T) {
			if summary, _ := codexIdleResult(screen); summary != "" {
				t.Fatalf("unexpected final response %q", summary)
			}
		})
	}
}

func TestCodexIdleSummarySurvivesLegacyHookFailureAndLongOutput(t *testing.T) {
	screen := strings.Replace(codexDoneScreen, "\n──", "\n  Worked for <1s • 15:37\n  • Hook failed: hook exited with code 1\n──", 1)
	summary, _ := codexIdleResult(screen)
	if !strings.HasPrefix(summary, "The checks passed.") || strings.Contains(summary, "Hook failed") ||
		strings.Contains(summary, "Worked for") {
		t.Fatalf("want the final answer alone, got %q", summary)
	}
	screen = strings.Replace(screen, "\n  Worked for", strings.Repeat("\nMore result details", 65)+"\n  Worked for", 1)
	if summary, _ = codexIdleResult(screen); !strings.Contains(summary, "More result details") {
		t.Fatalf("long completed turn lost its result: %q", summary)
	}
}

func TestCodexIdleNoticeWaitsAndKeepsWorkerRunning(t *testing.T) {
	r := newTestRuntime(t)
	w := WorkerTask{ID: "wk-1", Codename: "#01", Agent: "codex", RexBlock: "blk-1", Status: WorkerRunning}
	r.state.Workers = []WorkerTask{w}
	r.saveLocked()
	now := time.Now()
	observe := func(screen string, seconds int) {
		summary, fingerprint := codexIdleResult(screen)
		r.watchCodexIdle(w, summary, fingerprint, now.Add(time.Duration(seconds)*time.Second))
	}
	observe(codexDoneScreen, 0)
	observe(codexDoneScreen, 119)
	if len(r.Snapshot().Events) != 0 {
		t.Fatal("sent a notice before two minutes of idle time")
	}
	observe(codexDoneScreen+"1 background terminal running\n", 120)
	observe(codexDoneScreen, 121)
	observe(codexDoneScreen, 240)
	if len(r.Snapshot().Events) != 0 {
		t.Fatal("a running command did not reset the idle timer")
	}
	observe(codexDoneScreen, 241)
	r.load() // Verify the notice was committed to disk.
	observe(codexDoneScreen, 250)
	st := r.Snapshot()
	if st.Workers[0].Status != WorkerRunning || len(st.Events) != 1 || st.Events[0].Kind != EventWorkerIdle ||
		!strings.Contains(st.Events[0].Summary, "The checks passed.") {
		t.Fatalf("want one summary notice, with worker still running, got %+v", st)
	}
}

const codexStopPayload = `{"hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"验收完成。测试已通过。"}`

func TestCodexStopRecordsAndConsumesCompletion(t *testing.T) {
	r := newTestRuntime(t)
	w := WorkerTask{ID: "wk-1", Codename: "#01", Agent: "codex", RexBlock: "blk-1", Status: WorkerRunning}
	r.state.Workers = []WorkerTask{w}
	r.saveLocked()
	path := r.codexCompletionPath(w.ID)
	for _, msg := range []string{
		strings.Replace(codexStopPayload, codexCompletionPrefix, "还在继续。", 1),
		strings.Replace(codexStopPayload, "false", "true", 1),
		strings.Replace(codexStopPayload, "Stop", "SubagentStop", 1),
	} {
		if err := r.RecordCodexStop(w.RexBlock, strings.NewReader(msg)); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.RecordCodexStop("router-pane", strings.NewReader(codexStopPayload)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("non-completion or unrelated block left a receipt: %v", err)
	}
	if err := r.RecordCodexStop(w.RexBlock, strings.NewReader(codexStopPayload)); err != nil {
		t.Fatal(err)
	}
	if st := r.Snapshot(); st.Workers[0].Status != WorkerRunning || len(st.Events) != 0 {
		t.Fatal("the hook should leave state changes to the supervisor")
	}
	r.processCodexCompletions()
	r.processCodexCompletions()
	st := r.Snapshot()
	if st.Workers[0].Status != WorkerDone || len(st.Events) != 1 || st.Events[0].Kind != EventCompleted ||
		st.Events[0].Summary != "测试已通过。" {
		t.Fatalf("want exactly one real completion, got %+v", st)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("processed receipt should be removed: %v", err)
	}
}

func TestCodexStopCannotOverwriteManualCompletionOrReplacement(t *testing.T) {
	for _, status := range []WorkerStatus{WorkerDone, WorkerRunning} {
		t.Run(string(status), func(t *testing.T) {
			r := newTestRuntime(t)
			w := WorkerTask{ID: "wk-1", Agent: "codex", RexBlock: "blk-1", Status: WorkerRunning}
			r.state.Workers = []WorkerTask{w}
			r.saveLocked()
			if err := r.RecordCodexStop(w.RexBlock, strings.NewReader(codexStopPayload)); err != nil {
				t.Fatal(err)
			}
			if status == WorkerDone {
				if _, err := r.ReportEvent(ReportRequest{WorkerID: w.ID, Kind: EventCompleted, Summary: "已手动上报"}); err != nil {
					t.Fatal(err)
				}
			} else {
				r.state.Workers[0].RexBlock = "replacement-pane"
				r.saveLocked()
			}
			count := len(r.Snapshot().Events)
			r.processCodexCompletions()
			st := r.Snapshot()
			if len(st.Events) != count || st.Workers[0].Status != status {
				t.Fatalf("stale receipt changed worker state: %+v", st)
			}
		})
	}
}

func TestWatchdogAlertDoesNotResetWatchdogWarned(t *testing.T) {
	r := newTestRuntime(t)
	now := time.Now()
	r.state.Workers = []WorkerTask{
		{
			ID:             "wk-18",
			Codename:       "#18",
			Role:           "索引专员",
			Status:         WorkerFailed,
			WatchdogWarned: true,
			CreatedAt:      now,
			UpdatedAt:      now,
		},
	}
	r.saveLocked()

	if _, err := r.ReportEvent(ReportRequest{
		WorkerID: "wk-18",
		Kind:     EventWatchdogAlert,
		Summary:  "窗口退出告警",
	}); err != nil {
		t.Fatalf("ReportEvent failed: %v", err)
	}
	st := r.Snapshot()
	if !st.Workers[0].WatchdogWarned {
		t.Fatalf("expected WatchdogWarned to stay true after EventWatchdogAlert so alerts never spam")
	}
}

func TestApprovalDetectionWithCodexFooter(t *testing.T) {
	screen := `
Would you like to run the following command?
$ ssh hk-prod "systemctl restart hdc"
› 1. Yes, proceed
  2. No, and tell Codex what to do differently
Press enter to confirm or esc to cancel
gpt-5.4 high · 64% context left
`
	p := detectWorkerApproval(screen)
	if p.fingerprint == "" {
		t.Fatalf("expected Codex approval prompt with context-left footer to be detected")
	}
	if !strings.Contains(p.summary, "ssh hk-prod") {
		t.Fatalf("unexpected approval summary: %q", p.summary)
	}
}

func TestAutopilotFlagsAndSafeAllowlist(t *testing.T) {
	args := buildLeanCodexArgs("/usr/local/bin/codex", "后端开发", "修复索引构建")
	foundApprove := false
	for _, a := range args {
		if a == "--approve-for-me" {
			foundApprove = true
			break
		}
	}
	if !foundApprove {
		t.Fatalf("expected --approve-for-me in codex args: %v", args)
	}

	for _, safe := range []string{
		"pytest tests/",
		"go build ./...",
		"npm run build",
		"rex-hub sa queue",
		"rm -rf /tmp/hdc-full-corpus-preview-next && uv run --with brotli --with zopfli python scripts/field_public_sync/builder/enhance_mirror.py --out /tmp/hdc-full-corpus-preview-next && cp /tmp/hdc-full-corpus-preview/hdc-preview-server /tmp/hdc-full-corpus-preview-next/hdc-preview-server && rm -rf /tmp/hdc-full-corpus-preview && mv /tmp/hdc-full-corpus-preview-next /tmp/hdc-full-corpus-preview && node --test tests/hdc_catalog_feed.test.cjs && (cd scripts/field_public_sync/server && GO111MODULE=off go test -v .)",
		"curl -s http://127.0.0.1:8080/health",
	} {
		if !isSafeAutoApproveCommand(safe) {
			t.Fatalf("expected %q to be auto-approved", safe)
		}
	}
	for _, risky := range []string{
		"rm -rf /Users/dev/workspace/core-service",
		"rm -rf /tmp",
		"rm -rf /tmp/",
		"rm -rf /tmp/../Users/dev",
		"rm -rf /tmp/ok && rm -rf src/",
		"git push origin main",
		"git reset --hard HEAD~1",
		"ssh hk-prod ls",
		"npm publish",
		"curl -X POST https://api.example.com/deploy -d '{}'",
		"sudo ls",
	} {
		if isSafeAutoApproveCommand(risky) {
			t.Fatalf("expected risky command %q NOT to be auto-approved", risky)
		}
	}

	msg := formatRouterEventMessage(BusEvent{Codename: "#20", Kind: EventCompleted, Summary: "前端接入完成"}, WorkerTask{})
	if !strings.Contains(msg, "自动接力") {
		t.Fatalf("expected auto-relay hint in completed message: %q", msg)
	}
}

func TestDynamicCodexMCPAndPluginTrimming(t *testing.T) {
	sampleCfg := `
[mcp_servers.wechat]
command = "python3"

[mcp_servers.node_repl]
command = "node"

[mcp_servers.node_repl.env]
FOO = "bar"

[plugins."browser@openai-bundled"]
enabled = true

[plugins."pdf@openai-primary-runtime"]
enabled = true

[plugins."chrome@openai-bundled"]
enabled = true
`
	args := buildLeanCodexArgsFromConfig("/usr/local/bin/codex", "后端开发", "修复 PDF 解析模块", sampleCfg)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, `mcp_servers.wechat.enabled=false`) ||
		!strings.Contains(joined, `mcp_servers.node_repl.enabled=false`) ||
		!strings.Contains(joined, `plugins.browser@openai-bundled.enabled=false`) ||
		!strings.Contains(joined, `plugins.chrome@openai-bundled.enabled=false`) ||
		!strings.Contains(joined, `features.memories=false`) {
		t.Fatalf("expected unused MCPs/plugins disabled, got: %s", joined)
	}
	if strings.Contains(joined, `plugins.pdf@openai-primary-runtime.enabled=false`) {
		t.Fatalf("expected pdf plugin to stay enabled for PDF task, got: %s", joined)
	}
	if strings.Contains(joined, `node_repl.env`) {
		t.Fatalf("nested subtable should not be parsed as MCP key: %s", joined)
	}
}

func TestExtractWorkerLiveProgressStripsTimer(t *testing.T) {
	s1 := "⣻  3/7 steps · Build lazy-loaded papers and industry catalogs 35s\n>\nesc to cancel"
	s2 := "⣻  3/7 steps · Build lazy-loaded papers and industry catalogs 1m 42s\n>\nesc to cancel"
	s3 := "⣻  4/7 steps · Run Python, JS, Go tests and size gates 12s\n>\nesc to cancel"
	p1 := extractWorkerLiveProgress(s1)
	p2 := extractWorkerLiveProgress(s2)
	p3 := extractWorkerLiveProgress(s3)
	if p1 == "" || p1 != p2 {
		t.Fatalf("expected same step with different timer to dedupe: p1=%q p2=%q", p1, p2)
	}
	if p3 == p1 || !strings.Contains(p3, "4/7 steps") {
		t.Fatalf("expected step advance to be detected: p3=%q", p3)
	}
}
