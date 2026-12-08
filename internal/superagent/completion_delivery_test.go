package superagent

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const testComposerBorder = "────────────────────────────────────────────────"

type testCompletionPane struct {
	unavailable bool
	draft       string
	transcript  string
	pastes      int
	enters      int
	delayEcho   bool
	awaiting    string
}

func (p *testCompletionPane) CapturePane(_, _ string) (string, error) {
	if p.unavailable {
		return "", errors.New("dial unix server.sock: operation not permitted")
	}
	return p.transcript + "\n" + testComposerBorder + "\n> " + p.draft + "\n" +
		testComposerBorder + "\n? for shortcuts   auto · Gemini 4 Neon\n", nil
}

func (p *testCompletionPane) PasteText(_, _, text string) error {
	p.pastes++
	p.draft = text
	return nil
}

func (p *testCompletionPane) SendEnter(_, _ string) error {
	p.enters++
	if p.enters > 1 {
		if p.delayEcho {
			p.awaiting = p.draft
		} else {
			p.transcript += "\n> " + p.draft
		}
		p.draft = ""
	}
	return nil
}

func TestCompletionRetriesConnectivityAndSwallowedEnter(t *testing.T) {
	pane := &testCompletionPane{unavailable: true}
	router := RouterInfo{RexSession: "router-session", RexBlock: "router-block"}
	ev := BusEvent{ID: "ev-test", Codename: "#05", Kind: EventCompleted, Summary: "核对完毕"}
	try := func() (bool, error) {
		return deliverCompletion(pane, router, ev, func() {}, func() (bool, error) { return true, nil })
	}
	if delivered, err := try(); delivered || err == nil || pane.pastes != 0 || pane.enters != 0 {
		t.Fatalf("did not keep failed connection pending: delivered=%v err=%v pane=%+v", delivered, err, pane)
	}
	pane.unavailable = false
	pane.draft = "我的草稿"
	if delivered, err := try(); delivered || err != nil || pane.pastes != 0 || pane.enters != 0 {
		t.Fatalf("did not preserve the unrelated draft: delivered=%v err=%v pane=%+v", delivered, err, pane)
	}
	pane.draft = ""
	if delivered, err := try(); delivered || err != nil || pane.pastes != 1 || pane.enters != 2 {
		t.Fatalf("keypress alone was accepted as delivery: delivered=%v err=%v pane=%+v", delivered, err, pane)
	}
	if delivered, err := try(); !delivered || err != nil || pane.pastes != 1 || pane.enters != 2 ||
		!strings.Contains(pane.transcript, "[回报 · #05 · 完成] [ev-test]") {
		t.Fatalf("expected one observed transcript entry: delivered=%v err=%v pane=%+v", delivered, err, pane)
	}
}

func TestCompletionDoesNotRepasteDuringDelayedEchoOrAfterRestart(t *testing.T) {
	r := newTestRuntime(t)
	router := RouterInfo{RexSession: "session", RexBlock: "block"}
	ev := BusEvent{ID: "ev-delay", Codename: "#05", Kind: EventCompleted, Summary: "核对完毕"}
	r.state.Router = router
	r.state.Events = []BusEvent{ev}
	if err := r.saveLocked(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	pane := &testCompletionPane{delayEcho: true, enters: 1}
	try := func() (bool, error) {
		return deliverCompletion(pane, router, ev, func() {}, func() (bool, error) {
			return r.armCompletionPaste(router, ev.ID, now)
		})
	}
	if delivered, err := try(); delivered || err != nil || pane.draft != "" || pane.pastes != 1 {
		t.Fatalf("empty-screen transition pasted a duplicate: delivered=%v err=%v pane=%+v", delivered, err, pane)
	}
	r = &Runtime{path: r.path}
	r.load()
	now = now.Add(3 * time.Second)
	if delivered, err := try(); delivered || err != nil || pane.pastes != 1 {
		t.Fatalf("restart pasted a duplicate: delivered=%v err=%v pane=%+v", delivered, err, pane)
	}
	pane.transcript = "> " + pane.awaiting
	if delivered, err := try(); !delivered || err != nil || pane.pastes != 1 {
		t.Fatalf("delayed echo wasn't confirmed: delivered=%v err=%v pane=%+v", delivered, err, pane)
	}
}

func TestPendingCompletionAndReceiptSurviveRetentionAndStaleSave(t *testing.T) {
	r := newTestRuntime(t)
	r.state.RunID = "same-run"
	router := RouterInfo{RexBlock: "router-block"}
	r.state.Router = router
	ev := BusEvent{ID: "ev-pending", Kind: EventCompleted, Time: time.Now().Add(-time.Hour)}
	r.state.Events = append(r.state.Events, ev)
	for range 100 {
		r.state.Events = append(r.state.Events, BusEvent{ID: newID("ev"), Kind: EventProgress, Time: time.Now()})
	}
	if err := r.saveLocked(); err != nil {
		t.Fatal(err)
	}
	stale := &Runtime{path: r.path, runsDirOverride: r.runsDirOverride}
	stale.load()
	if n := len(stale.state.Events); n != 81 || stale.state.Events[0].ID != ev.ID {
		t.Fatalf("pending completion lost from persisted state (%d entries)", n)
	}
	if err := r.recordCompletionDelivery(router, ev.ID); err != nil {
		t.Fatal(err)
	}
	if err := stale.saveLocked(); err != nil {
		t.Fatal(err)
	}
	r.load()
	got := r.state.Events[0]
	if !got.DeliveredToRouter || got.RouterDelivery == nil || got.RouterDelivery.RexBlock != router.RexBlock ||
		got.RouterDelivery.Time.IsZero() || got.RouterDelivery.Evidence != "terminal_transcript" {
		t.Fatalf("receipt not persisted by event ID: %+v", got)
	}
}
