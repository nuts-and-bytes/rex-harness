package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestDispatchModalMouseClicks(t *testing.T) {
	app := NewApp(ModeFloating)
	app.width = 120
	app.height = 36
	app.topView = "control"
	app.openDispatchWorkerModal()

	// Render to populate m.hits and modal bounds
	_ = app.View()
	if len(app.hits) == 0 {
		t.Fatalf("expected modal hits to be populated")
	}

	findHit := func(action, arg string) hitRegion {
		for _, h := range app.hits {
			if h.action == action && h.arg == arg {
				return h
			}
		}
		t.Fatalf("hit region %s(%s) not found", action, arg)
		return hitRegion{}
	}

	// 1. Click Antigravity card (index 1)
	hAgy := findHit("modal_select_agent", "1")
	app.handleMouse(tea.MouseMsg{X: hAgy.xStart + 2, Y: hAgy.y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if app.modalIdx != 1 {
		t.Fatalf("expected modalIdx=1 after clicking Antigravity card, got %d", app.modalIdx)
	}

	// 2. Click Grok card (index 2)
	_ = app.View()
	hGrok := findHit("modal_select_agent", "2")
	app.handleMouse(tea.MouseMsg{X: hGrok.xStart + 2, Y: hGrok.y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if app.modalIdx != 2 {
		t.Fatalf("expected modalIdx=2 after clicking Grok card, got %d", app.modalIdx)
	}

	// 3. Click Task input box (field 1)
	_ = app.View()
	hField1 := findHit("modal_focus_field", "1")
	app.handleMouse(tea.MouseMsg{X: hField1.xStart + 3, Y: hField1.y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if app.modalField != 1 {
		t.Fatalf("expected modalField=1 after clicking task box, got %d", app.modalField)
	}

	// 4. Click Submit button with empty task -> inline error + stays open
	_ = app.View()
	hSubmit := findHit("modal_submit", "")
	app.handleMouse(tea.MouseMsg{X: hSubmit.xStart + 2, Y: hSubmit.y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if app.modal != modalDispatchWorker || app.modalErr == "" {
		t.Fatalf("expected modal to stay open with validation error, modal=%v err=%q", app.modal, app.modalErr)
	}

	// 5. Click Cancel button -> closes modal
	_ = app.View()
	hCancel := findHit("modal_cancel", "")
	app.handleMouse(tea.MouseMsg{X: hCancel.xStart + 1, Y: hCancel.y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if app.modal != modalNone {
		t.Fatalf("expected modalNone after clicking cancel, got %v", app.modal)
	}

	// 6. Reopen and click outside modal box -> closes modal
	app.openDispatchWorkerModal()
	_ = app.View()
	app.handleMouse(tea.MouseMsg{X: 0, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if app.modal != modalNone {
		t.Fatalf("expected modalNone after clicking outside modal, got %v", app.modal)
	}
}
