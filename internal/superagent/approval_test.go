package superagent

import (
	_ "embed"
	"errors"
	"strings"
	"testing"
)

//go:embed testdata/agy-command-approval.txt
var agyCommandApproval string

const agyApprovalCommand = "printf 'sample only' > /tmp/rex-approval-sample/approval-probe.txt"

const codexCommandApproval = `
  Would you like to run the following command?

  $ printf '%s\n' 'hello world'

› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with printf (p)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`

func TestDetectWorkerApproval(t *testing.T) {
	const agyTrust = `
Accessing workspace:

/tmp/rex-approval-sample

Do you trust the contents of this project?

Antigravity CLI requires permission to read, edit, and execute files here.

> Yes, I trust this folder
  No, exit

  ↑/↓ Navigate · enter Confirm
                                             accept-edits · Gemini 4 Neon · high
`
	tests := []struct {
		name, screen, summary string
	}{
		{"agy command capture", agyCommandApproval, agyApprovalCommand},
		{"agy workspace trust capture", agyTrust, "信任当前工作区"},
		{"codex command", codexCommandApproval, "printf '%s\\n' 'hello world'"},
		{"codex cancel selected", strings.Replace(codexCommandApproval, "› 1.", "  1.", 1), "printf '%s\\n' 'hello world'"},
		{"codex edits", `
Would you like to make the following edits?
  sample.txt (+1 -0)
› 1. Yes, proceed (y)
  2. No, and tell Codex what to do differently (esc)
Press enter to confirm or esc to cancel
`, "sample.txt (+1 -0)"},
		{"latest popup after earlier heading", "Requesting permission for:\nold text\n\n" + agyCommandApproval, agyApprovalCommand},
		{"grok allow once menu", `
╭───────────────────────────────────────────────╮
│ Do you want to proceed?                       │
│ Command: git status --short                   │
│ › Allow once                                  │
│   Always allow this command                   │
│   Reject                                      │
╰───────────────────────────────────────────────╯
`, "git status --short"},
		{"grok bash card", `
Allow Bash?
  git status --short
❯ Allow once
  Always allow this command
  Reject
`, "git status --short"},
		{"explicit approve buttons", `
Approve this command?
  $ git status --short
  [Approve] [Deny]
`, "git status --short"},
		{"grok trust hotkeys", `
Do you trust the contents of this directory?
  y Yes, proceed
  n No, quit
Enter or y to trust · n to quit
`, "信任当前工作区"},
		{"agy tool access", `
Requesting permission for:
  workspace_lookup
Allow calling this tool?
> Yes, allow access
  No, deny access
`, "workspace_lookup"},
		{"wrapped command", strings.Replace(agyCommandApproval, agyApprovalCommand, "printf 'sample only' >\n  /tmp/rex-approval-sample/approval-probe.txt", 1), agyApprovalCommand},
		{"code discussing the prompts", `
func approved(line string) bool {
    return strings.Contains(line, "Would you like to run") ||
        strings.Contains(line, "1. Yes, run command")
}
PASS
`, ""},
		{"fenced exact transcript", "\x60\x60\x60text\n" + agyCommandApproval + "\n\x60\x60\x60", ""},
		{"bare log lines", "Would you like to run the following command?\n1. Yes, proceed\n2. No, cancel", ""},
		{"partial prompt still rendering", "Requesting permission for:\nchmod 600 rex-hub-probe.txt\nRun this command?", ""},
		{"old prompt while worker works", agyCommandApproval + "\n● Running (chmod 600 rex-hub-probe.txt)\n⣟  Running command... 1s", ""},
		{"old prompt above empty composer", codexCommandApproval + "\n›\n  70% context left", ""},
		{"past the 34-line tail", agyCommandApproval + strings.Repeat("\n", 35) + "  70% context left", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectWorkerApproval(tt.screen)
			if got.summary != tt.summary || (got.fingerprint != "") != (tt.summary != "") {
				t.Fatalf("detectWorkerApproval = %+v, want summary %q", got, tt.summary)
			}
		})
	}
}

func TestWorkerApprovalFingerprintUsesFullCommand(t *testing.T) {
	longCommand := "printf " + strings.Repeat("同", 200)
	first := detectWorkerApproval(strings.Replace(agyCommandApproval, agyApprovalCommand, longCommand+"-a", 1))
	second := detectWorkerApproval(strings.Replace(agyCommandApproval, agyApprovalCommand, longCommand+"-b", 1))
	if first.fingerprint == "" || first.fingerprint == second.fingerprint ||
		first.summary != second.summary || len([]rune(first.summary)) > 160 {
		t.Fatalf("long commands need distinct fingerprints and bounded, equal summaries: %+v, %+v", first, second)
	}
}

func TestWorkerApprovalDeduplicatesUntilScreenRecovers(t *testing.T) {
	watch := make(workerApprovals)
	worker := WorkerTask{ID: "wk-a", Codename: "#07", Role: "验货助手", RexSession: "worker-session", RexBlock: "worker-block"}
	router := RouterInfo{RexSession: "router-session", RexBlock: "router-block"}
	var messages []string
	send := func(session, block, message string) error {
		if session != router.RexSession || block != router.RexBlock {
			t.Fatalf("message went to %q / %q, want the Router", session, block)
		}
		messages = append(messages, message)
		return nil
	}
	first := detectWorkerApproval(agyCommandApproval)
	watch.observe(worker, first, router, send)
	movedCursor := strings.NewReplacer("> 1.", "  1.", "  4.", "> 4.").Replace(agyCommandApproval)
	watch.observe(worker, detectWorkerApproval(movedCursor), router, send)
	if len(messages) != 1 || messages[0] != "[审批 · #07 · 等待授权] 验货助手 正在 worker-session 窗格等待你确认执行："+agyApprovalCommand+"。请切过去核对后回车确认。" {
		t.Fatalf("want one Router notice with the command, got %v", messages)
	}

	otherWorker := worker
	otherWorker.ID = "wk-b"
	otherWorker.Codename = "#08"
	watch.observe(otherWorker, first, router, send)
	watch.observe(worker, detectWorkerApproval("● Running command..."), router, send)
	watch.observe(worker, first, router, send)
	watch.observe(worker, detectWorkerApproval(codexCommandApproval), router, send)
	if len(messages) != 4 {
		t.Fatalf("want alerts for the other worker, reappearing popup and changed command, got %v", messages)
	}
	if !watch.blocked(worker.ID) {
		t.Fatal("worker should still be waiting on the new popup")
	}
}

func TestWorkerApprovalRetriesFailedDelivery(t *testing.T) {
	watch := make(workerApprovals)
	worker := WorkerTask{ID: "wk-a"}
	router := RouterInfo{RexBlock: "router-block"}
	prompt := detectWorkerApproval(agyCommandApproval)
	attempts := 0
	send := func(string, string, string) error {
		attempts++
		if attempts == 1 {
			return errors.New("router unavailable")
		}
		return nil
	}
	watch.observe(worker, prompt, router, send)
	if !watch.blocked(worker.ID) {
		t.Fatal("undelivered popup should still be treated as blocking")
	}
	watch.observe(worker, prompt, router, send)
	watch.observe(worker, prompt, router, send)
	if attempts != 2 {
		t.Fatalf("got %d attempts, want initial failure and one successful retry", attempts)
	}
}
