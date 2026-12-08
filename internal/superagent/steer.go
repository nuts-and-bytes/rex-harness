package superagent

import (
	"fmt"
	"strings"
	"time"
)

const steerEnterLimit = 3

type SteerResult struct {
	OK           bool   `json:"ok"`
	Status       string `json:"status"`
	EnterRetries int    `json:"enter_retries"`
	Message      string `json:"message"`
}

type paneInput struct {
	ready      bool
	text       string
	compacting bool
	blocked    bool
	history    []string
}

func (p paneInput) empty() bool {
	switch strings.ToLower(p.text) {
	case "", "ask codex to do anything", "type your message", "type a message", "ask anything":
		return p.ready
	}
	return false
}

func (p paneInput) receipt(marker string) string {
	for i := len(p.history) - 1; i >= 0; i-- {
		line := strings.TrimSpace(p.history[i])
		queued := strings.HasPrefix(line, "↳ ") || strings.HasPrefix(line, "▸ ")
		if _, prompt := panePromptText(line); !queued && !prompt {
			continue
		}
		// Agent TUIs wrap long prompts, sometimes through the marker itself.
		if containsPaneMarker(strings.Join(p.history[i:min(i+2, len(p.history))], ""), marker) {
			if queued {
				return "queued"
			}
			return "submitted"
		}
	}
	if p.ready && containsPaneMarker(p.text, marker) {
		return "draft"
	}
	return ""
}

func containsPaneMarker(text, marker string) bool {
	return marker != "" && strings.Contains(strings.Join(strings.Fields(text), ""), marker)
}

func panePromptText(raw string) (string, bool) {
	line := strings.Trim(raw, " \t\r│┃")
	for _, prompt := range []string{"›", "»", ">", "❯"} {
		if line == prompt || strings.HasPrefix(line, prompt+" ") {
			return strings.TrimSpace(strings.TrimPrefix(line, prompt)), true
		}
	}
	return "", false
}

func paneFooter(line string) bool {
	if _, prompt := panePromptText(line); prompt {
		return false
	}
	low := strings.ToLower(strings.TrimSpace(line))
	return strings.Contains(low, "? for shortcuts") || strings.Contains(low, "context left") ||
		strings.HasPrefix(low, "← for agents") || strings.HasPrefix(low, "gpt-") || strings.HasPrefix(low, "grok-") ||
		strings.HasPrefix(low, "tab to queue message") || strings.HasPrefix(low, "esc to interrupt") ||
		strings.HasPrefix(low, "esc to cancel") || strings.HasPrefix(low, "accept-edits ·") ||
		strings.HasPrefix(low, "auto ·") || strings.HasPrefix(low, "plan ·") ||
		strings.Contains(low, " · gemini ") || strings.Contains(low, " · grok ")
}

func isPaneInputBorder(line string) bool {
	line = strings.TrimSpace(line)
	return len(line) >= 10 && isChromeBorderLine(line)
}

// The prompt above the last composer border is the active input. A matching
// line higher up is a submitted or queued message, even if an old spinner or
// a previously completed compaction remains in the capture's scrollback.
func inspectPaneInput(screen string) paneInput {
	lines := strings.Split(strings.TrimRight(screen, " \t\r\n"), "\n")
	p := paneInput{blocked: detectWorkerApproval(screen).fingerprint != ""}
	end := len(lines)
	for end > 0 && (paneFooter(lines[end-1]) || strings.TrimSpace(lines[end-1]) == "") {
		end--
	}
	start := end - 1
	boxed := start >= 0 && isPaneInputBorder(lines[start])
	if boxed {
		start--
		for start > 0 && !isPaneInputBorder(lines[start-1]) {
			start--
		}
		if start == 0 {
			return p
		}
	} else if end == len(lines) {
		return p
	}
	if start < 0 {
		return p
	}
	if text, ok := panePromptText(lines[start]); ok {
		p.ready = true
		p.text = text
		if boxed {
			composer := []string{text}
			for _, line := range lines[start+1 : end-1] {
				composer = append(composer, strings.Trim(line, " \t\r│┃"))
			}
			p.text = strings.TrimSpace(strings.Join(composer, "\n"))
			start-- // Exclude the opening border from the transcript.
		}
		p.history = lines[:start]
		// Snapshot only the last active status. Encountering a completed turn
		// or another prompt means a preceding compaction is historical.
		for i := start - 1; i >= max(0, start-18); i-- {
			line := strings.ToLower(strings.TrimSpace(lines[i]))
			line = strings.TrimLeft(line, "•◦●⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⣾⣽⣻⢿⡿⣟⣯⣷⡇ ")
			if _, prompt := panePromptText(line); prompt || strings.Contains(line, "conversation compacted") ||
				strings.Contains(line, "context compacted") || strings.Contains(line, "compaction cancelled") ||
				strings.HasPrefix(strings.TrimLeft(line, "─ "), "worked for ") {
				break
			}
			if strings.HasPrefix(line, "compacting conversation") || strings.HasPrefix(line, "compacting context") ||
				strings.HasPrefix(line, "auto-compacting") || strings.HasPrefix(line, "context compaction in progress") {
				p.compacting = true
				break
			}
		}
	}
	return p
}

func (r *Runtime) paneInputLockPath(block string) string {
	return r.path + ".pane-input-" + shortHash(block) + ".lock"
}

// SteerWorker verifies the target terminal accepted the instruction before
// changing the worker status or counting it as a rework request.
func (r *Runtime) SteerWorker(workerID, message string) SteerResult {
	message = strings.TrimSpace(message)
	if message == "" {
		return SteerResult{Status: "blocked", Message: "请输入要发给助手的指令。"}
	}
	target, found := r.steerTarget(workerID)
	if !found {
		return SteerResult{Status: "blocked", Message: "找不到助手 " + workerID}
	}
	if target.RexBlock == "" {
		return SteerResult{Status: "blocked", Message: target.Codename + " 当前没有可接收指令的窗格。"}
	}

	var result SteerResult
	var changed WorkerTask
	var router RouterInfo
	err := withFileLock(r.paneInputLockPath(target.RexBlock), func() error {
		current, found := r.steerTarget(target.ID)
		if !found || current.RexBlock != target.RexBlock || current.RexSession != target.RexSession {
			return fmt.Errorf("助手的窗格已变化")
		}
		started := time.Now()
		if r.rex == nil {
			result = SteerResult{OK: true, Status: "recorded"}
		} else {
			marker := "[" + newID("st") + "]"
			result = sendPaneSteer(r.rex, current, "[来自 Router 的新指令/用户决策] "+message,
				marker, func() { time.Sleep(500 * time.Millisecond) })
		}
		if result.OK {
			var err error
			changed, router, err = r.recordSteer(current, started)
			return err
		}
		return nil
	})
	if err != nil {
		if result.OK {
			result.Message += " 窗格已接收，但无法记账。" + err.Error()
		} else {
			result = SteerResult{Status: "blocked", Message: err.Error()}
		}
	}
	if changed.ID != "" {
		if rule := r.ObserveReworkFriction(changed, message); rule != nil && router.RexBlock != "" && r.rex != nil {
			note := fmt.Sprintf("[自进化飞轮 · 自动纠偏] %s 累计返工 %d 次，已记录项目准则「%s」。",
				changed.Codename, changed.SteerCount, rule.RuleText)
			_ = r.tryDeliverToRouter(router, note)
		}
	}
	return result
}

func (r *Runtime) steerTarget(workerID string) (WorkerTask, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	for _, worker := range r.state.Workers {
		if worker.ID == workerID || strings.EqualFold(worker.Codename, workerID) {
			return worker, true
		}
	}
	return WorkerTask{}, false
}

func (r *Runtime) recordSteer(target WorkerTask, started time.Time) (WorkerTask, RouterInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	for i := range r.state.Workers {
		worker := &r.state.Workers[i]
		if worker.ID != target.ID || worker.RexBlock != target.RexBlock || worker.RexSession != target.RexSession {
			continue
		}
		worker.SteerCount++
		// A very fast worker can report again before we observe the transcript.
		if !worker.UpdatedAt.After(started) || worker.Status == WorkerRunning {
			worker.Status = WorkerRunning
			worker.DecisionNeeded = ""
			worker.UpdatedAt = time.Now()
		}
		return *worker, r.state.Router, r.saveLocked()
	}
	return WorkerTask{}, RouterInfo{}, fmt.Errorf("助手的窗格已变化")
}

func sendPaneSteer(pane completionPane, target WorkerTask, message, marker string, wait func()) SteerResult {
	for range 12 {
		snap, err := pane.CapturePane(target.RexSession, target.RexBlock)
		if err != nil {
			return SteerResult{Status: "blocked", Message: fmt.Sprintf("无法读取窗格，指令尚未粘贴。%v", err)}
		}
		input := inspectPaneInput(snap)
		if input.blocked || !input.empty() {
			return SteerResult{Status: "blocked", Message: "当前输入框不可用或已有草稿，指令尚未粘贴。"}
		}
		if !input.compacting {
			payload := marker + " " + message + " " + marker
			probeErr := pane.PasteText(target.RexSession, target.RexBlock, payload)
			return verifyPaneSteer(pane, target, payload, marker, probeErr, wait)
		}
		wait()
	}
	return SteerResult{Status: "blocked", Message: "窗格仍在压缩上下文，指令尚未粘贴。"}
}

func verifyPaneSteer(pane completionPane, target WorkerTask, payload, marker string, lastErr error, wait func()) SteerResult {
	var enters int
	var draft bool
	compactPayload := strings.Join(strings.Fields(payload), "")
	deadline := time.Now().Add(10 * time.Second)
	for range 16 {
		if time.Now().After(deadline) {
			break
		}
		wait()
		snap, err := pane.CapturePane(target.RexSession, target.RexBlock)
		if err != nil {
			lastErr = err
			continue
		}
		input := inspectPaneInput(snap)
		receipt := input.receipt(marker)
		draft = receipt == "draft"
		switch receipt {
		case "submitted":
			return SteerResult{OK: true, Status: receipt, EnterRetries: max(0, enters-1), Message: "已在窗格对话中确认提交。"}
		case "queued":
			return SteerResult{OK: true, Status: receipt, EnterRetries: max(0, enters-1), Message: "指令已进入窗格队列，等待当前步骤结束。"}
		}
		// Codex can scroll off the beginning of a long draft. Every visible
		// character still has to match its end, including the closing marker.
		compactText := strings.Join(strings.Fields(input.text), "")
		ours := draft && strings.HasSuffix(compactText, marker) && strings.HasSuffix(compactPayload, compactText)
		if ours && !input.compacting && !input.blocked {
			if enters == steerEnterLimit {
				break
			}
			enters++
			if err := pane.SendEnter(target.RexSession, target.RexBlock); err != nil {
				lastErr = err
			}
		}
	}
	result := SteerResult{Status: "unverified", EnterRetries: max(0, enters-1), Message: "未能从窗格确认提交，请先核对目标窗格。"}
	if draft {
		result.Status = "pending"
		result.Message = "指令仍在输入框等待提交。"
	}
	if lastErr != nil {
		result.Message += " " + lastErr.Error()
	}
	return result
}
