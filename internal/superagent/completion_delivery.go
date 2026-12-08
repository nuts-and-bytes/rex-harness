package superagent

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Keep completion events and their delivery evidence throughout the current run.
// Only routine event history is capped.
func retainCompletionEvents(events []BusEvent, recent int) []BusEvent {
	if len(events) <= recent {
		return events
	}
	cutoff := len(events) - recent
	kept := make([]BusEvent, 0, recent)
	for _, ev := range events[:cutoff] {
		if ev.Kind == EventCompleted {
			kept = append(kept, ev)
		}
	}
	return append(kept, events[cutoff:]...)
}

// saveLocked calls this under the file lock. Keep concurrently appended
// completions and never roll a recorded delivery back to pending.
func mergeCompletionEvents(local, disk []BusEvent, diskNewer bool) []BusEvent {
	indices := make(map[string]int)
	for i, ev := range local {
		if ev.Kind == EventCompleted {
			indices[ev.ID] = i
		}
	}
	added := false
	for _, ev := range disk {
		if ev.Kind != EventCompleted {
			continue
		}
		i, exists := indices[ev.ID]
		if !exists && diskNewer {
			local = append(local, ev)
			added = true
		} else if exists {
			if ev.RouterDelivery != nil || ev.DeliveredToRouter && !local[i].DeliveredToRouter {
				local[i] = ev
			} else if !local[i].DeliveredToRouter && ev.RouterPaste != nil &&
				(local[i].RouterPaste == nil || ev.RouterPaste.Time.After(local[i].RouterPaste.Time)) {
				local[i].RouterPaste = ev.RouterPaste
			}
		}
	}
	if added {
		sort.SliceStable(local, func(i, j int) bool { return local[i].Time.Before(local[j].Time) })
	}
	return local
}

type completionPane interface {
	CapturePane(session, block string) (string, error)
	PasteText(session, block, message string) error
	SendEnter(session, block string) error
}

const completionPasteGrace = 30 * time.Second

// Separate paste from Enter so a failed paste, compacting prompt, or unrelated
// draft cannot turn a retry into a stray Enter. The event ID is searchable in
// the submitted transcript after a crash between Enter and acknowledgement.
func deliverCompletion(pane completionPane, router RouterInfo, ev BusEvent, pause func(), armPaste func() (bool, error)) (bool, error) {
	pasted := false
	allowPaste := func() (bool, error) {
		if pasted {
			return false, nil
		}
		allowed, err := armPaste()
		pasted = allowed
		return allowed, err
	}
	for i := range 3 {
		delivered, acted, err := advanceCompletion(pane, router, ev, allowPaste)
		if delivered || !acted || err != nil {
			return delivered, err
		}
		if i < 2 {
			pause()
		}
	}
	return false, nil
}

func advanceCompletion(pane completionPane, router RouterInfo, ev BusEvent, allowPaste func() (bool, error)) (delivered, acted bool, err error) {
	snap, err := pane.CapturePane(router.RexSession, router.RexBlock)
	if err != nil {
		return false, false, err
	}
	input := inspectPaneInput(snap)
	marker := "[" + ev.ID + "]"
	message := fmt.Sprintf("[回报 · %s · 完成] %s %s %s", ev.Codename, marker, ev.Summary, marker)
	switch input.receipt(marker) {
	case "submitted":
		return true, false, nil
	case "queued":
		return false, false, nil
	case "draft":
		if input.blocked || input.compacting ||
			!strings.HasSuffix(strings.Join(strings.Fields(message), ""), strings.Join(strings.Fields(input.text), "")) {
			return false, false, nil
		}
		return false, true, pane.SendEnter(router.RexSession, router.RexBlock)
	}
	if input.blocked || input.compacting || !input.empty() {
		return false, false, nil
	}
	if allowed, err := allowPaste(); err != nil || !allowed {
		return false, false, err
	}
	return false, true, pane.PasteText(router.RexSession, router.RexBlock, message)
}

func (r *Runtime) flushCompletionDeliveries() {
	if r.rex == nil {
		return
	}
	st := r.Snapshot()
	router := st.Router
	if router.RexBlock == "" {
		return
	}
	for _, ev := range st.Events {
		if ev.Kind != EventCompleted || ev.DeliveredToRouter {
			continue
		}
		var delivered bool
		err := withFileLock(r.paneInputLockPath(router.RexBlock), func() error {
			// A fallback API watcher may have just delivered this same event.
			r.mu.Lock()
			r.reloadLocked()
			var pending bool
			for _, current := range r.state.Events {
				if current.ID == ev.ID && !current.DeliveredToRouter &&
					r.state.Router.RexBlock == router.RexBlock && r.state.Router.RexSession == router.RexSession {
					pending = true
					break
				}
			}
			r.mu.Unlock()
			if !pending {
				return nil
			}
			var err error
			delivered, err = deliverCompletion(r.rex, router, ev, func() {
				time.Sleep(450 * time.Millisecond)
			}, func() (bool, error) {
				return r.armCompletionPaste(router, ev.ID, time.Now())
			})
			if err != nil || !delivered {
				return err
			}
			return r.recordCompletionDelivery(router, ev.ID)
		})
		if err != nil {
			fmt.Printf("[%s] completion %s pending: %v\n", time.Now().Format(time.DateTime), ev.ID, err)
		}
		if err != nil || !delivered {
			return
		}
	}
}

// Record a paste attempt before sending it. Agent TUIs can clear the draft
// before rendering the submitted prompt, including across supervisor restarts.
func (r *Runtime) armCompletionPaste(router RouterInfo, id string, now time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	if r.state.Router.RexBlock != router.RexBlock || r.state.Router.RexSession != router.RexSession {
		return false, nil
	}
	for i := range r.state.Events {
		ev := &r.state.Events[i]
		if ev.ID != id || ev.DeliveredToRouter {
			continue
		}
		if ev.RouterPaste != nil && ev.RouterPaste.RexBlock == router.RexBlock && now.Sub(ev.RouterPaste.Time) < completionPasteGrace {
			return false, nil
		}
		ev.RouterPaste = &RouterPasteAttempt{Time: now, RexBlock: router.RexBlock}
		if err := r.saveLocked(); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (r *Runtime) recordCompletionDelivery(router RouterInfo, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	for i := range r.state.Events {
		event := &r.state.Events[i]
		if event.ID != id || event.DeliveredToRouter {
			continue
		}
		now := time.Now()
		event.DeliveredToRouter = true
		event.RouterDelivery = &RouterDeliveryReceipt{Time: now, RexBlock: router.RexBlock, Evidence: "terminal_transcript"}
		event.RouterPaste = nil
		r.state.LastHeartbeatAt = now
		return r.saveLocked()
	}
	return nil
}

func (r *Runtime) reapDeliveredWorkers() {
	state := r.Snapshot()
	deliveries := make(map[string]*RouterDeliveryReceipt)
	for _, ev := range state.Events {
		if ev.Kind == EventCompleted {
			deliveries[ev.WorkerID] = ev.RouterDelivery
		}
	}
	for _, w := range state.Workers {
		ack := deliveries[w.ID]
		if w.Status != WorkerDone || w.RexBlock == "" {
			continue
		}
		readyByAck := ack != nil && time.Since(ack.Time) >= 15*time.Second && time.Since(w.UpdatedAt) >= 15*time.Second
		readyByFallback := time.Since(w.UpdatedAt) >= 2*time.Minute
		if !readyByAck && !readyByFallback {
			continue
		}
		if err := r.reapIdleWorker(w); err != nil {
			fmt.Printf("[%s] unable to reclaim %s: %v\n", time.Now().Format(time.DateTime), w.Codename, err)
		}
	}
}

func (r *Runtime) reapIdleWorker(w WorkerTask) error {
	return withFileLock(r.paneInputLockPath(w.RexBlock), func() error {
		screen, err := r.rex.CapturePane(w.RexSession, w.RexBlock)
		if err != nil {
			return err
		}
		input := inspectPaneInput(screen)
		if input.blocked || input.compacting || !input.empty() || !isWorkerIdleAtPrompt(screen) {
			return nil
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.reloadLocked()
		for i := range r.state.Workers {
			current := &r.state.Workers[i]
			if current.ID != w.ID || current.Status != WorkerDone || current.RexBlock != w.RexBlock || !current.UpdatedAt.Equal(w.UpdatedAt) {
				continue
			}
			if err := r.rex.ClosePane(w.RexSession, w.RexBlock); err != nil {
				return err
			}
			current.RexBlock = ""
			current.UpdatedAt = time.Now()
			r.state.Events = append(r.state.Events, BusEvent{
				ID: newID("ev"), Time: current.UpdatedAt, WorkerID: w.ID, Codename: w.Codename,
				Kind: EventProgress, Summary: "已自动回收已完成窗口 " + w.Codename,
			})
			if r.canvas != nil {
				_ = r.canvas.CloseNodeByBlock(w.RexBlock)
			}
			return r.saveLocked()
		}
		return nil
	})
}
