package superagent

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	codexCompletionPrefix = "验收完成。"
	codexIdleGrace        = 2 * time.Minute
)

type codexStopInput struct {
	Event   string `json:"hook_event_name"`
	Active  bool   `json:"stop_hook_active"`
	Message string `json:"last_assistant_message"`
}

type codexCompletion struct {
	Block   string `json:"block"`
	Summary string `json:"summary"`
}

func (r *Runtime) codexCompletionPath(workerID string) string {
	return filepath.Join(filepath.Dir(r.path), "codex-completions", shortHash(workerID)+".json")
}

// RecordCodexStop leaves a receipt for the supervisor. Stop must not wait on
// Rex, Router availability, notifications, or queue processing.
func (r *Runtime) RecordCodexStop(block string, input io.Reader) error {
	if block == "" {
		return nil
	}
	var stop codexStopInput
	if err := json.NewDecoder(io.LimitReader(input, 1<<20)).Decode(&stop); err != nil {
		return err
	}
	message := strings.TrimSpace(stop.Message)
	if stop.Event != "Stop" || stop.Active || !strings.HasPrefix(message, codexCompletionPrefix) {
		return nil
	}
	summary := strings.Join(strings.Fields(strings.TrimPrefix(message, codexCompletionPrefix)), " ")
	if summary == "" {
		return nil
	}
	if runes := []rune(summary); len(runes) > 360 {
		summary = string(runes[:359]) + "…"
	}
	for _, w := range r.Snapshot().Workers {
		if w.Agent == "codex" && w.Status == WorkerRunning && w.RexBlock == block {
			return writeCodexCompletion(r.codexCompletionPath(w.ID), codexCompletion{Block: block, Summary: summary})
		}
	}
	return nil
}

func writeCodexCompletion(path string, completion codexCompletion) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".receipt-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(completion)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func (r *Runtime) processCodexCompletions() {
	if _, err := os.Stat(filepath.Join(filepath.Dir(r.path), "codex-completions")); err != nil {
		return
	}
	for _, w := range r.Snapshot().Workers {
		if w.Agent != "codex" {
			continue
		}
		path := r.codexCompletionPath(w.ID)
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		info, statErr := file.Stat()
		data, readErr := io.ReadAll(file)
		_ = file.Close()
		if statErr != nil || readErr != nil {
			continue
		}
		var receipt codexCompletion
		if json.Unmarshal(data, &receipt) == nil && receipt.Block != "" && receipt.Summary != "" {
			_, err := r.reportEvent(ReportRequest{
				WorkerID: w.ID,
				Kind:     EventCompleted,
				Summary:  receipt.Summary,
			}, receipt.Block)
			if err != nil {
				continue
			}
			// Keep a matching receipt if the state write could not be persisted.
			var persisted State
			if state, err := os.ReadFile(r.path); err != nil || json.Unmarshal(state, &persisted) != nil {
				continue
			}
			var stillRunning bool
			for _, current := range persisted.Workers {
				if current.ID == w.ID && current.RexBlock == receipt.Block && current.Status == WorkerRunning {
					stillRunning = true
					break
				}
			}
			if stillRunning {
				continue
			}
		}
		// A newer Stop may have replaced the file while the report was sent.
		if current, err := os.Stat(path); err == nil && os.SameFile(info, current) {
			_ = os.Remove(path)
		}
	}
}

type codexIdleTurn struct {
	block       string
	fingerprint string
	since       time.Time
}

var codexActiveTerminal = regexp.MustCompile(`(?i)(?:\besc to (?:interrupt|cancel)\b|\b[1-9][0-9]* background terminals?(?: running)?\b|\bwaiting for (?:a )?background terminal\b)`)

// Read the last live Codex composer and the current response. Historical prompts
// and a composer shown while a tool is running must not start the idle timer.
func codexIdleResult(screen string) (summary, fingerprint string) {
	lines := extractLastLines(screen, 60)
	prompt := -1
	for i := len(lines) - 1; i >= max(0, len(lines)-8); i-- {
		if lines[i] == "» Ask Codex to do anything" || lines[i] == "› Ask Codex to do anything" {
			prompt = i
			break
		}
		if strings.HasPrefix(lines[i], "»") || strings.HasPrefix(lines[i], "›") {
			return "", ""
		}
	}
	if prompt < 2 {
		return "", ""
	}
	footer := strings.ToLower(strings.Join(lines[prompt+1:], "\n"))
	if !strings.Contains(footer, "? for shortcuts") && !strings.Contains(footer, "gpt-") && !strings.Contains(footer, "context left") {
		return "", ""
	}
	if codexActiveTerminal.MatchString(footer) {
		return "", ""
	}

	var response []string
	foundResponse := false
	worked := false
	for i := prompt - 1; i >= 0; i-- {
		line := lines[i]
		if strings.HasPrefix(line, "»") || strings.HasPrefix(line, "›") {
			break
		}
		if isChromeBorderLine(line) {
			continue
		}
		if strings.HasPrefix(strings.TrimPrefix(line, "• "), "Hook failed:") || strings.HasPrefix(line, "⚠") {
			continue
		}
		if strings.HasPrefix(strings.TrimLeft(line, "─ "), "Worked for ") {
			worked = true
			continue
		}
		if strings.HasPrefix(line, "• ") {
			switch {
			case strings.HasPrefix(line, "• Ran "), strings.HasPrefix(line, "• Explored "), strings.HasPrefix(line, "• Running "):
				return "", ""
			}
			body := strings.TrimPrefix(line, "• ")
			if codexActiveTerminal.MatchString(body) && !worked ||
				strings.ContainsAny(body, "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⣻⣽⣾⣷") {
				return "", ""
			}
			response = append(response, body)
			foundResponse = true
			break
		}
		if codexActiveTerminal.MatchString(line) && !worked {
			return "", ""
		}
		response = append(response, line)
	}
	if !foundResponse && (!worked || len(response) == 0) {
		return "", ""
	}
	if !foundResponse && len(response) > 4 {
		response = response[:4]
	}
	for i, j := 0, len(response)-1; i < j; i, j = i+1, j-1 {
		response[i], response[j] = response[j], response[i]
	}
	summary = strings.Join(response, " ")
	fingerprint = shortHash(summary)
	if runes := []rune(summary); len(runes) > 200 {
		summary = string(runes[:199]) + "…"
	}
	return summary, fingerprint
}

func (r *Runtime) watchCodexIdle(w WorkerTask, summary, fingerprint string, now time.Time) {
	if w.Status != WorkerRunning || fingerprint == "" {
		delete(r.codexIdleTurns, w.ID)
		return
	}
	if r.codexIdleTurns == nil {
		r.codexIdleTurns = make(map[string]codexIdleTurn)
	}
	turn := r.codexIdleTurns[w.ID]
	if turn.block != w.RexBlock || turn.fingerprint != fingerprint {
		r.codexIdleTurns[w.ID] = codexIdleTurn{block: w.RexBlock, fingerprint: fingerprint, since: now}
		return
	}
	if now.Sub(turn.since) < codexIdleGrace {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	for i := range r.state.Workers {
		current := &r.state.Workers[i]
		if current.ID != w.ID || current.RexBlock != turn.block || current.Status != WorkerRunning ||
			current.LastCodexIdleNotice == fingerprint {
			continue
		}
		current.LastCodexIdleNotice = fingerprint
		r.state.Events = append(r.state.Events, BusEvent{
			ID:       newID("ev"),
			Time:     now,
			WorkerID: w.ID,
			Codename: w.Codename,
			Kind:     EventWorkerIdle,
			Summary:  "Codex 已空闲两分钟，还没收到完工回执。请核对窗格结果：" + summary,
		})
		r.saveLocked()
		break
	}
}
