package superagent

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

const workerApprovalTailLines = 34

type workerApproval struct {
	summary     string
	rawCommand  string
	fingerprint string
}

// An approval must look like a live terminal menu: a heading, both choices,
// and a selection marker or keyboard hint. Plain output after the menu ends it.
func detectWorkerApproval(screen string) workerApproval {
	tail := strings.TrimRight(screen, " \t\r\n")
	start := len(tail)
	for range workerApprovalTailLines {
		start = strings.LastIndexByte(tail[:start], '\n')
		if start < 0 {
			break
		}
	}
	var lines []string
	for _, line := range strings.Split(tail[start+1:], "\n") {
		line = strings.TrimSpace(line)
		if !isChromeBorderLine(line) {
			lines = append(lines, strings.Trim(line, "│┃ \t"))
		}
	}

	var headings []int
	fenced := false
	for i, line := range lines {
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fenced = !fenced
		}
		if kind, _ := approvalHeading(line); kind != "" && !fenced {
			headings = append(headings, i)
		}
	}
	for j := len(headings) - 1; j >= 0; j-- {
		i := headings[j]
		kind, detail := approvalHeading(lines[i])
		if prompt := parseApprovalMenu(lines[i+1:], kind, detail); prompt.fingerprint != "" {
			return prompt
		}
	}
	return workerApproval{}
}

func approvalHeading(line string) (kind, detail string) {
	lower := strings.ToLower(line)
	const agyHeading = "requesting permission for:"
	switch {
	case strings.HasPrefix(lower, agyHeading):
		return "agy request", strings.TrimSpace(line[len(agyHeading):])
	case strings.HasPrefix(lower, "do you trust the contents"), lower == "trust this workspace?":
		return "workspace trust", ""
	case strings.HasPrefix(lower, "would you like to run ") && strings.HasSuffix(lower, "?"),
		strings.HasPrefix(lower, "do you want to run ") && strings.HasSuffix(lower, "?"),
		strings.HasPrefix(lower, "run command") && strings.HasSuffix(lower, "?"),
		lower == "run this command?", lower == "approve this command?", lower == "do you want to proceed?",
		lower == "permission required", lower == "confirm action?":
		return "command", ""
	case lower == "would you like to make the following edits?", lower == "would you like to grant these permissions?",
		lower == "approve this action?", strings.HasPrefix(lower, "apply this change"):
		return lower, ""
	case strings.HasPrefix(lower, "allow ") && strings.HasSuffix(lower, "?"):
		return lower, ""
	}
	return "", ""
}

var numberedApprovalChoice = regexp.MustCompile(`^[0-9]+[.)][ \t]+`)

func parseApprovalMenu(lines []string, kind, firstDetail string) workerApproval {
	var details []string
	if firstDetail != "" {
		details = append(details, firstDetail)
	}
	var positive, negative, controls, wrappedChoice bool
	for _, line := range lines {
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "```") || strings.HasPrefix(lower, "~~~") {
			return workerApproval{}
		}
		if lower == "[approve] [deny]" || lower == "[approve] [reject]" || lower == "[approve] [cancel]" {
			positive, negative, controls = true, true, true
			continue
		}
		choice := strings.TrimSpace(strings.TrimLeft(lower, ">›❯➤▸"))
		selected := choice != lower
		choice = numberedApprovalChoice.ReplaceAllString(choice, "")
		if strings.HasPrefix(choice, "y yes,") || strings.HasPrefix(choice, "n no,") {
			choice = choice[2:]
		}
		switch {
		case strings.HasPrefix(choice, "yes,"), strings.HasPrefix(choice, "yes "),
			choice == "yes", strings.HasPrefix(choice, "allow once"), choice == "approve",
			strings.HasPrefix(choice, "always allow"), strings.HasPrefix(choice, "允许"), strings.HasPrefix(choice, "同意"):
			positive = true
			controls = controls || selected
			wrappedChoice = strings.Contains(choice, "commands that start with")
		case strings.HasPrefix(choice, "no,"), strings.HasPrefix(choice, "no "),
			choice == "no", strings.HasPrefix(choice, "deny"), strings.HasPrefix(choice, "reject"), choice == "cancel",
			strings.HasPrefix(choice, "拒绝"), strings.HasPrefix(choice, "取消"):
			negative = true
			controls = controls || selected
			wrappedChoice = false
		case strings.HasPrefix(lower, "↑/↓ navigate"), strings.HasPrefix(lower, "press enter to confirm"),
			strings.HasPrefix(lower, "enter to confirm"), strings.HasPrefix(lower, "enter confirm"),
			strings.HasPrefix(lower, "enter or y to trust"), strings.Contains(lower, "to confirm"),
			strings.Contains(lower, "回车确认"):
			controls = true
		case positive && negative && approvalFooter(lower):
			// Agent status line below the choice menu.
		case positive && !negative && wrappedChoice:
			// AgY wraps the command prefix in its "always allow" options.
		case positive || negative || selected:
			return workerApproval{}
		case kind == "agy request" && strings.HasSuffix(lower, "?") && approvalOperationHeading(line):
			// AgY displays the command or tool name before its confirmation question.
		default:
			detail := strings.TrimSpace(strings.TrimPrefix(line, "$ "))
			if strings.HasPrefix(lower, "command:") {
				detail = strings.TrimSpace(line[len("command:"):])
			}
			if detail != "" {
				details = append(details, detail)
			}
		}
	}
	if !positive || !negative || !controls {
		return workerApproval{}
	}

	summary := strings.Join(details, " ")
	if kind == "workspace trust" {
		summary = "信任当前工作区"
	}
	if summary == "" {
		return workerApproval{}
	}
	rawCmd := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, summary)
	fingerprint := shortHash(kind + "\n" + rawCmd)
	display := rawCmd
	const maxSummaryRunes = 160
	if runes := []rune(display); len(runes) > maxSummaryRunes {
		display = string(runes[:maxSummaryRunes-1]) + "…"
	}
	return workerApproval{summary: display, rawCommand: rawCmd, fingerprint: fingerprint}
}

func approvalOperationHeading(line string) bool {
	kind, _ := approvalHeading(line)
	return kind != ""
}

func approvalFooter(lower string) bool {
	return strings.HasPrefix(lower, "esc to cancel") ||
		strings.HasPrefix(lower, "esc to interrupt") ||
		strings.HasPrefix(lower, "esc to dismiss") ||
		strings.HasPrefix(lower, "? for shortcuts") ||
		strings.HasPrefix(lower, "accept-edits ·") ||
		strings.HasPrefix(lower, "auto ·") ||
		strings.HasPrefix(lower, "plan ·") ||
		strings.HasPrefix(lower, "ctrl+") ||
		strings.HasPrefix(lower, "shift+") ||
		strings.Contains(lower, "context left") ||
		strings.Contains(lower, "for shortcuts") ||
		strings.Contains(lower, "gemini ") ||
		strings.Contains(lower, "gpt-") ||
		strings.Contains(lower, "claude ")
}

// isWorkerIdleAtPrompt detects when a Worker CLI (agy/codex/grok) has finished its turn
// and is sitting quietly at an empty prompt line (`>` or `›`), without active spinners.
func isWorkerIdleAtPrompt(screen string) bool {
	if _, fingerprint := codexIdleResult(screen); fingerprint != "" {
		return true
	}
	if strings.TrimSpace(screen) == "" {
		return false
	}
	lines := extractLastLines(screen, 16)
	if len(lines) == 0 {
		return false
	}
	joinedLow := strings.ToLower(strings.Join(lines, "\n"))
	// Active busy indicators mean the worker is still running.
	for _, busyTok := range []string{
		"esc to interrupt",
		"esc to cancel",
		"working",
		"generating",
		"thinking",
		"compacting",
		"running ",
	} {
		if strings.Contains(joinedLow, busyTok) {
			return false
		}
	}
	for _, ln := range lines {
		for _, sp := range []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏", "⣻", "⣽", "⣾", "⣷"} {
			if strings.Contains(ln, sp) {
				return false
			}
		}
	}
	// Look for an empty prompt line in the bottom 8 non-empty lines.
	tail := lines
	if len(tail) > 8 {
		tail = tail[len(tail)-8:]
	}
	hasEmptyPrompt := false
	for _, ln := range tail {
		t := strings.TrimSpace(ln)
		if t == ">" || t == "›" || t == "❯" {
			hasEmptyPrompt = true
			break
		}
	}
	if !hasEmptyPrompt {
		return false
	}
	// Make sure it actually produced meaningful output (not a brand-new blank welcome screen).
	if len(lines) < 4 {
		return false
	}
	return true
}

// extractWorkerFinalSummary extracts the last concise meaningful output snippet from a finished Worker screen.
func extractWorkerFinalSummary(screen string) string {
	lines := extractLastLines(screen, 40)
	var kept []string
	for i := len(lines) - 1; i >= 0 && len(kept) < 4; i-- {
		s := strings.TrimSpace(lines[i])
		if s == "" || s == ">" || s == "›" || s == "❯" || isChromeBorderLine(s) {
			continue
		}
		l := strings.ToLower(s)
		if approvalFooter(l) || strings.HasPrefix(l, "thought for") || strings.HasPrefix(l, "ran ") || strings.HasPrefix(l, "explored ") || strings.HasPrefix(l, "● ") || strings.HasPrefix(l, "▸ ") {
			continue
		}
		kept = append(kept, s)
	}
	if len(kept) == 0 {
		return "子助手已回到空闲提示符，请检查其输出或交接文档。"
	}
	// Reverse to restore natural reading order.
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	joined := strings.Join(kept, " ")
	runes := []rune(joined)
	if len(runes) > 200 {
		return string(runes[:199]) + "…"
	}
	return joined
}

var (
	reStepProgress    = regexp.MustCompile(`\b([0-9]+/[0-9]+)\s+steps?\b.*`)
	reTrailingElapsed = regexp.MustCompile(`\s+(?:[0-9]+m\s*)?[0-9]+s$`)
)

// extractWorkerLiveProgress extracts a concise live progress headline from a running Worker's screen:
// prefers explicit step counters (e.g. "3/7 steps · Build lazy-loaded catalogs"), falling back to the
// latest meaningful action/narrative line.
func extractWorkerLiveProgress(screen string) string {
	lines := extractLastLines(screen, 28)
	// 1. Prefer explicit "X/Y steps · ..." line (Agy / structured checklist)
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if m := reStepProgress.FindString(s); m != "" {
			clean := strings.TrimSpace(reTrailingElapsed.ReplaceAllString(strings.TrimSpace(m), ""))
			if runes := []rune(clean); len(runes) > 90 {
				clean = string(runes[:89]) + "…"
			}
			return clean
		}
	}
	// 2. Fall back to latest meaningful status/narrative line
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if s == "" || s == ">" || s == "›" || s == "❯" || isChromeBorderLine(s) {
			continue
		}
		l := strings.ToLower(s)
		if approvalFooter(l) || strings.HasPrefix(l, "thought for") || strings.HasPrefix(l, "● ") || strings.HasPrefix(l, "▸ ") || strings.HasPrefix(l, "⎿") {
			continue
		}
		if len([]rune(s)) < 6 {
			continue
		}
		if runes := []rune(s); len(runes) > 90 {
			s = string(runes[:89]) + "…"
		}
		return s
	}
	return ""
}

type observedApproval struct {
	block       string
	fingerprint string
	delivered   bool
}

type workerApprovals map[string]observedApproval

func (pending workerApprovals) blocked(workerID string) bool {
	_, ok := pending[workerID]
	return ok
}

func (pending workerApprovals) observe(w WorkerTask, prompt workerApproval, router RouterInfo, send func(string, string, string) error) {
	if prompt.fingerprint == "" {
		delete(pending, w.ID)
		return
	}
	previous := pending[w.ID]
	if previous.block == w.RexBlock && previous.fingerprint == prompt.fingerprint && previous.delivered {
		return
	}
	current := observedApproval{block: w.RexBlock, fingerprint: prompt.fingerprint}
	if router.RexBlock != "" && router.RexBlock != w.RexBlock {
		message := fmt.Sprintf("[审批 · %s · 等待授权] %s 正在 %s 窗格等待你确认执行：%s。请切过去核对后回车确认。",
			w.Codename, w.Role, w.RexSession, prompt.summary)
		current.delivered = send(router.RexSession, router.RexBlock, message) == nil
	}
	pending[w.ID] = current
}
