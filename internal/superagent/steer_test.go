package superagent

import (
	"errors"
	"strings"
	"testing"
)

const steerTestMarker = "[st-12345678]"
const steerTestMessage = "检查隔离环境中的长指令"
const steerTestDraft = steerTestMarker + " " + steerTestMessage + " " + steerTestMarker

func steerScreen(history, composer string) string {
	return history + "\n────────────────────────────\n» " + composer +
		"\n────────────────────────────\n  GPT-6.2-Sol ultra · ~\n  ← for agents · ? for shortcuts\n"
}

type fakeSteerPane struct {
	screens                  []string
	captures, pastes, enters int
	enterErr                 error
}

func (p *fakeSteerPane) CapturePane(_, _ string) (string, error) {
	i := min(p.captures, len(p.screens)-1)
	p.captures++
	return p.screens[i], nil
}

func (p *fakeSteerPane) PasteText(_, _, _ string) error { p.pastes++; return nil }
func (p *fakeSteerPane) SendEnter(_, _ string) error    { p.enters++; return p.enterErr }

func TestSteerVerifiesRetryWhileIgnoringOldWorkingAndCompaction(t *testing.T) {
	history := "› Previous instruction\n• Working (4s • esc to interrupt)\n• Compacting conversation...\n• Conversation compacted\n• Done"
	draft := steerTestDraft
	p := &fakeSteerPane{screens: []string{
		steerScreen(history, "Ask Codex to do anything"),
		steerScreen(history, draft),
		steerScreen(history, draft),
		steerScreen(history+"\n› "+draft+"\n• Working (1s • esc to interrupt)", "Ask Codex to do anything"),
	}}
	result := sendPaneSteer(p, WorkerTask{RexBlock: "block:test"}, steerTestMessage, steerTestMarker, func() {})
	if result.Status != "submitted" || !result.OK || p.pastes != 1 || p.enters != 2 || result.EnterRetries != 1 {
		t.Fatalf("got result %+v, %d pastes and %d Enters", result, p.pastes, p.enters)
	}
}

func TestSteerChecksLongScrolledComposerAndReportsQueued(t *testing.T) {
	const divider = "────────────────────────────"
	tail := strings.Repeat("中段：继续验货\n", 23)
	message := "未显示在屏幕上的长开头\n尾部仍可读\n" + tail
	p := &fakeSteerPane{screens: []string{
		steerScreen("• Working (1s • esc to interrupt)", "Ask Codex to do anything"),
		"• Working (2s • esc to interrupt)\n" + divider + "\n› 尾部仍可读\n" + tail + "  " + steerTestMarker + "\n" + divider,
		steerScreen("• Working (3s • esc to interrupt)\n• Messages to be submitted after next tool call (press esc to interrupt and send\n  immediately)\n  ↳ "+steerTestMarker, "Ask Codex to do anything"),
	}}
	result := sendPaneSteer(p, WorkerTask{RexBlock: "block:test"}, message, steerTestMarker, func() {})
	if result.Status != "queued" || !result.OK || p.enters != 1 {
		t.Fatalf("got result %+v with %d Enters", result, p.enters)
	}
}

func TestSteerDoesNotConfirmApprovalOrSomeoneElsesDraft(t *testing.T) {
	draft := steerTestDraft
	for name, screen := range map[string]string{
		"approval":         steerScreen(codexCommandApproval, draft) + "\nPress Enter to confirm\n",
		"other draft":      steerScreen("• No response yet", "This belongs to someone else"),
		"edited draft":     steerScreen("• No response yet", draft+" 人手动追加的内容"),
		"fresh compaction": steerScreen("• Compacting conversation... (esc to interrupt)", draft),
	} {
		t.Run(name, func(t *testing.T) {
			p := &fakeSteerPane{screens: []string{steerScreen("", "Ask Codex to do anything"), steerScreen("", draft), screen}}
			result := sendPaneSteer(p, WorkerTask{RexBlock: "block:test"}, steerTestMessage, steerTestMarker, func() {})
			if result.OK || p.pastes != 1 || p.enters != 1 {
				t.Fatalf("got result %+v with %d pastes and %d Enters", result, p.pastes, p.enters)
			}
		})
	}
}

func TestSteerDoesNotPasteOverAnExistingDraft(t *testing.T) {
	p := &fakeSteerPane{screens: []string{steerScreen("", "Existing text (? for shortcuts)")}}
	result := sendPaneSteer(p, WorkerTask{RexBlock: "block:test"}, steerTestMessage, steerTestMarker, func() {})
	if result.Status != "blocked" || result.OK || p.pastes != 0 || p.enters != 0 {
		t.Fatalf("got result %+v, %d pastes and %d Enters", result, p.pastes, p.enters)
	}
}

func TestPaneReceiptMatchesWrappedMarkerButNotFooter(t *testing.T) {
	input := inspectPaneInput(steerScreen("» Old message\n» [st-1234\n  5678] 验收", "Ask Codex to do anything"))
	if got := input.receipt(steerTestMarker); got != "submitted" {
		t.Fatalf("wrapped marker receipt = %q, want submitted", got)
	}
	input = inspectPaneInput(steerScreen("» Old message", "Ask Codex to do anything") + "  ? for shortcuts · " + steerTestMarker)
	if got := input.receipt(steerTestMarker); got != "" {
		t.Fatalf("footer marker receipt = %q, want no receipt", got)
	}
}

func TestSteerBoundsRetriesAndPropagatesEnterFailure(t *testing.T) {
	draft := steerScreen("", steerTestDraft)
	for name, enterErr := range map[string]error{"retries exhausted": nil, "socket error": errors.New("operation not permitted")} {
		t.Run(name, func(t *testing.T) {
			p := &fakeSteerPane{screens: []string{steerScreen("", "Ask Codex to do anything"), draft}, enterErr: enterErr}
			result := sendPaneSteer(p, WorkerTask{RexBlock: "block:test"}, steerTestMessage, steerTestMarker, func() {})
			if result.OK || result.Status != "pending" || p.pastes != 1 || p.enters != 3 || result.EnterRetries != 2 {
				t.Fatalf("got result %+v with %d pastes and %d Enters", result, p.pastes, p.enters)
			}
			if enterErr != nil && !strings.Contains(result.Message, "operation not permitted") {
				t.Fatalf("lost terminal error: %+v", result)
			}
		})
	}
}
