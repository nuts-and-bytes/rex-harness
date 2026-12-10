package superagent

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func shortHash(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:8])
}

const (
	MemoryWarnThresholdMB         = 2200.0
	SlowWorkerThreshold           = 10 * time.Minute
	SupervisorTickEvery           = 3 * time.Second
	WorkerScreenCheckEvery        = 4 * time.Second
	SupervisorIdleExit            = 15 * time.Minute
	RouterAutoCompactTurns        = 28
	RouterCompactMilestoneWorkers = 5
	RouterCompactHardWorkers      = 10
	RouterCompactLowCtxPct        = 35
	RouterCompactMaxAge           = 90 * time.Minute
	RouterCompactIdleGrace        = 20 * time.Second
	RouterCompactMinCooldown      = 18 * time.Minute
	RouterRepetitionCooldown      = 45 * time.Second
)

var reContextLeftPct = regexp.MustCompile(`(?i)(\d{1,3})%\s*context\s+left`)

// SupervisorStatus is updated by the standalone `rex-hub sa supervisor` daemon
// and displayed on the Control Room's Layer 2 Bus card.
type SupervisorStatus struct {
	PID                     int       `json:"pid"`
	Alive                   bool      `json:"alive"`
	TotalMemMB              float64   `json:"total_mem_mb"`
	AgentProcs              int       `json:"agent_procs"`
	MCPProcs                int       `json:"mcp_procs"`
	LastTickAt              time.Time `json:"last_tick_at"`
	LastMemWarnAt           time.Time `json:"last_mem_warn_at,omitempty"`
	RouterTurnsSinceCompact int       `json:"router_turns_since_compact,omitempty"`
	RouterWasBusy           bool      `json:"router_was_busy,omitempty"`
	RouterIdleSince         time.Time `json:"router_idle_since,omitempty"`
	LastAutoCompactAt       time.Time `json:"last_auto_compact_at,omitempty"`
	LastCompactDoneWorkers  int       `json:"last_compact_done_workers,omitempty"`
	LastCompactReason       string    `json:"last_compact_reason,omitempty"`
	LastLoopBreakAt         time.Time `json:"last_loop_break_at,omitempty"`
	LastLoopFingerprint     string    `json:"last_loop_fingerprint,omitempty"`
	LoopBreakCount          int       `json:"loop_break_count,omitempty"`
}

func DefaultSupervisorPIDPath() string {
	return filepath.Join(ActiveStateDir(), "supervisor.pid")
}

// MeasureMemoryUsage samples live RSS memory (MB) strictly inside the Rex process tree
// (Rex.app, RexServer, rex-hub, and their descendant Agent + MCP child processes),
// excluding unrelated Mac apps like Antigravity IDE or ChatGPT.app.
func MeasureMemoryUsage() (totalMB float64, agentProcs int, mcpProcs int) {
	out, err := exec.Command("ps", "-axo", "pid,ppid,rss,comm").Output()
	if err != nil {
		return 0, 0, 0
	}
	type procInfo struct {
		ppid int
		mb   float64
		comm string
	}
	procs := map[int]procInfo{}
	children := map[int][]int{}
	var roots []int

	for i, ln := range strings.Split(string(out), "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(ln)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		rssKB, err3 := strconv.ParseFloat(fields[2], 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		comm := strings.Join(fields[3:], " ")
		procs[pid] = procInfo{ppid: ppid, mb: rssKB / 1024.0, comm: comm}
		children[ppid] = append(children[ppid], pid)

		low := strings.ToLower(comm)
		if strings.Contains(low, "rex.app") || strings.Contains(low, "rexserver") || strings.Contains(low, "rex-hub") {
			roots = append(roots, pid)
		}
	}

	visited := map[int]bool{}
	stack := append([]int(nil), roots...)
	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[p] {
			continue
		}
		visited[p] = true
		info := procs[p]
		totalMB += info.mb
		low := strings.ToLower(info.comm)
		switch {
		case strings.Contains(low, "node") || strings.Contains(low, "python"):
			mcpProcs++
		case strings.Contains(low, "codex-code-mode-host"):
			// internal helper of codex, don't double-count as a separate Agent
		case strings.HasSuffix(low, "/agy") || low == "agy" ||
			strings.Contains(low, "codex") || strings.HasSuffix(low, "/grok") || low == "grok":
			agentProcs++
		}
		stack = append(stack, children[p]...)
	}
	return totalMB, agentProcs, mcpProcs
}

// RunSupervisorLoop services only a Rex server it has successfully queried.
func (r *Runtime) RunSupervisorLoop() error {
	cleanup, err := claimSupervisor()
	if err != nil {
		return err
	}
	defer cleanup()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	ticker := time.NewTicker(SupervisorTickEvery)
	defer ticker.Stop()

	lastActiveSessionAt := time.Now()
	memTick := 0
	lastHealthError := ""
	safeRun := func(name string, fn func()) {
		defer func() {
			if rec := recover(); rec != nil {
				fmt.Printf("[%s] supervisor step %s panic: %v\n", time.Now().Format(time.DateTime), name, rec)
			}
		}()
		fn()
	}

	for first := true; ; first = false {
		routerSessID := strings.TrimSpace(r.Snapshot().Router.RexSession)
		found, probeErr := r.rex.SessionLabelExists(ActiveRouterSessionLabel(), ActiveWorkersSessionLabel(), routerSessID)
		healthError := ""
		if probeErr != nil {
			healthError = probeErr.Error()
		}
		if first || healthError != lastHealthError {
			if err := writeSupervisorConnection(healthError); err != nil {
				return err
			}
			if healthError != "" {
				fmt.Printf("[%s] supervisor pid=%d Rex unavailable: %s\n", time.Now().Format(time.DateTime), os.Getpid(), healthError)
			} else {
				fmt.Printf("[%s] supervisor pid=%d Rex connection verified\n", time.Now().Format(time.DateTime), os.Getpid())
			}
			lastHealthError = healthError
		}

		// Stop receipts & structured result files can be committed to disk even when Rex is temporarily unreachable.
		safeRun("processCodexCompletions", r.processCodexCompletions)
		safeRun("processStructuredResults", r.processStructuredResults)
		if probeErr != nil {
			r.mu.Lock()
			clear(r.workerPaneMisses)
			r.mu.Unlock()
			lastActiveSessionAt = time.Now()
		} else if found {
			lastActiveSessionAt = time.Now()
			safeRun("flushCompletionDeliveries", r.flushCompletionDeliveries)
			safeRun("watchdogTick", func() { r.watchdogTick(true) })
			safeRun("flushPendingRouterDeliveries", r.flushPendingRouterDeliveries)
			safeRun("ProcessQueue", func() { r.ProcessQueue() })
			safeRun("checkSwarmStallAndWakeRouter", r.checkSwarmStallAndWakeRouter)
			safeRun("checkRouterAutoCompact", r.checkRouterAutoCompact)
			if memTick%5 == 0 {
				safeRun("checkMemoryAndBottlenecks", r.checkMemoryAndBottlenecks)
			}
			if memTick%20 == 0 {
				safeRun("checkRecurringFaultEscalation", r.checkRecurringFaultEscalation)
				safeRun("checkProactiveDiscoveryPulse", r.checkProactiveDiscoveryPulse)
			}
			if memTick%120 == 0 {
				safeRun("autonomousSelfOptimize", func() { _, _ = r.RunAutonomousSelfOptimization(false) })
			}
			memTick++
		} else if time.Since(lastActiveSessionAt) >= SupervisorIdleExit {
			return nil
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// checkSwarmStallAndWakeRouter implements a 0-token Go equivalent of Swarm's stall monitor:
// if 0 Workers are actively running, yet a Worker recently completed (within 20m) and the project's
// master memory still has OpenTodos (or queued items are stuck), and Router has been idle for >=45s,
// wake Router once (at most every 3 minutes) so the autopilot loop never silently stalls.
func (r *Runtime) checkSwarmStallAndWakeRouter() {
	if r.rex == nil {
		return
	}
	live, err := r.rex.InspectLiveBlocks()
	if err != nil {
		return
	}
	now := time.Now()
	r.mu.Lock()
	r.reloadLocked()
	router := r.state.Router
	if router.RexBlock == "" {
		r.mu.Unlock()
		return
	}
	activeCnt, _ := r.countActiveWorkersLocked(live)
	if activeCnt > 0 {
		r.mu.Unlock()
		return
	}
	var latestDone *WorkerTask
	var stuckQueued []string
	inRecovery := false
	for i := range r.state.Workers {
		w := r.state.Workers[i]
		if w.Status == WorkerDone && (latestDone == nil || w.UpdatedAt.After(latestDone.UpdatedAt)) {
			cp := w
			latestDone = &cp
		}
		if w.Status == WorkerQueued {
			if !w.SpawnRetryAt.IsZero() {
				inRecovery = true
				continue
			}
			stuckQueued = append(stuckQueued, fmt.Sprintf("%s %s（%s）", w.Codename, w.Role, w.Stage))
		}
	}
	lastAlert := r.lastSwarmStallAlertAt
	r.mu.Unlock()

	if inRecovery || (!lastAlert.IsZero() && now.Sub(lastAlert) < 3*time.Minute) {
		return
	}
	// Only check when there was recent project activity (within 20m) or queued work.
	if len(stuckQueued) == 0 && (latestDone == nil || now.Sub(latestDone.UpdatedAt) < 45*time.Second || now.Sub(latestDone.UpdatedAt) > 20*time.Minute) {
		return
	}

	var reason string
	if len(stuckQueued) > 0 {
		reason = fmt.Sprintf("当前 0 个助手在跑，但仍有排队任务未启动：%s", strings.Join(stuckQueued, "、"))
	} else if latestDone != nil && strings.TrimSpace(latestDone.Project) != "" {
		pm := r.GetProjectMemory(latestDone.Project)
		if len(pm.OpenTodos) == 0 {
			return
		}
		var todos []string
		for i := 0; i < len(pm.OpenTodos) && i < 3; i++ {
			todos = append(todos, pm.OpenTodos[i].Text)
		}
		reason = fmt.Sprintf("项目「%s」刚完成 %s（%s），当前 0 个助手在跑，但主记忆里还有未完成待办：%s",
			latestDone.Project, latestDone.Codename, latestDone.Role, strings.Join(todos, "；"))
	}
	if reason == "" {
		return
	}

	routerSnap, err := r.rex.CapturePane(router.RexSession, router.RexBlock)
	if err != nil {
		return
	}
	busy, compacting, idleEmpty, _ := inspectRouterPromptState(routerSnap)
	if busy || compacting || !idleEmpty || detectWorkerApproval(routerSnap).fingerprint != "" {
		return
	}

	msg := fmt.Sprintf("[监督破冰 · 全员空闲] %s。如果无需老板拍板，请立刻并行派发下一批助手推进，不要停在空闲状态。", reason)
	if r.tryDeliverToRouter(router, msg) {
		r.mu.Lock()
		r.lastSwarmStallAlertAt = now
		r.mu.Unlock()
	}
}

// checkMemoryAndBottlenecks enforces RAM guardrails and flags single slow Workers
// that are holding up a batch where siblings already finished.
func (r *Runtime) checkMemoryAndBottlenecks() {
	totalMB, agProcs, mcpProcs := MeasureMemoryUsage()
	now := time.Now()

	r.mu.Lock()
	r.reloadLocked()
	r.state.Supervisor.PID = os.Getpid()
	r.state.Supervisor.Alive = true
	r.state.Supervisor.TotalMemMB = totalMB
	r.state.Supervisor.AgentProcs = agProcs
	r.state.Supervisor.MCPProcs = mcpProcs
	r.state.Supervisor.LastTickAt = now

	// 1. Check for slow bottleneck Worker (>10m while at least 1 other worker in this run already finished)
	doneCnt := 0
	for _, w := range r.state.Workers {
		if w.Status == WorkerDone {
			doneCnt++
		}
	}
	var slowAlerts []WorkerTask
	if doneCnt > 0 {
		for i := range r.state.Workers {
			w := &r.state.Workers[i]
			if w.Status == WorkerRunning && w.RexBlock != "" && !w.SlowWarned && time.Since(w.CreatedAt) >= SlowWorkerThreshold {
				w.SlowWarned = true
				slowAlerts = append(slowAlerts, *w)
			}
		}
	}

	needMemWarn := totalMB >= MemoryWarnThresholdMB && (r.state.Supervisor.LastMemWarnAt.IsZero() || time.Since(r.state.Supervisor.LastMemWarnAt) >= 10*time.Minute)
	if needMemWarn {
		r.state.Supervisor.LastMemWarnAt = now
	}
	routerInfo := r.state.Router
	r.saveLocked()
	r.mu.Unlock()

	// Always reap any leaked orphan Playwright headless Chrome (ppid==1 or 0 active workers)
	// so verification runs never leave background Chrome zombies eating RAM.
	r.CleanupOrphanHeadlessChrome()

	// Memory pressure is a signal to defer new work. Ledger status and screen
	// inactivity cannot establish that a live pane is safe to close.
	activeWk := 0
	r.mu.RLock()
	for _, w := range r.state.Workers {
		if (w.Status == WorkerRunning || w.Status == WorkerWaiting) && w.RexBlock != "" {
			activeWk++
		}
	}
	r.mu.RUnlock()
	if needMemWarn && activeWk >= 2 && routerInfo.RexBlock != "" && r.rex != nil {
		msg := fmt.Sprintf("[监督减压] 当前 Rex 内存 %.0f MB。建议暂缓新派发，等现有助手收尾。", totalMB)
		_ = r.tryDeliverToRouter(routerInfo, msg)
	}

	// Bottleneck alert: nudge Router so one slow Worker never silently stalls the whole project
	for _, w := range slowAlerts {
		mins := int(time.Since(w.CreatedAt).Minutes())
		if routerInfo.RexBlock != "" && r.rex != nil {
			msg := fmt.Sprintf("[监督提醒 · 进度瓶颈] %s（%s）已连续跑了 %d 分钟，其他 %d 个助手已交卷。建议先拿已完成产出推进下一步，或检查它是否卡住。", w.Role, w.Codename, mins, doneCnt)
			_ = r.rex.SendText(routerInfo.RexSession, routerInfo.RexBlock, msg)
		}
	}
}

// AutoRelieveMemory is invoked by Control Room for tracked terminal tasks.
func (r *Runtime) AutoRelieveMemory() int {
	return r.GCWorkers() + r.CleanupOrphanHeadlessChrome()
}

// isOrphanPlaywrightChrome strictly identifies leaked Playwright headless Chrome processes.
// Never matches a user's regular Chrome or Dia browser.
func isOrphanPlaywrightChrome(ppid int, cmdLine string, activeWorkers int) bool {
	low := strings.ToLower(cmdLine)
	if !strings.Contains(low, "playwright_chromiumdev_profile") {
		return false
	}
	if !strings.Contains(low, "--headless") && !strings.Contains(low, "--remote-debugging-pipe") {
		return false
	}
	// Clean if orphaned (ppid == 1) OR if no active Super-Agent workers are running at all
	return ppid == 1 || activeWorkers == 0
}

// CleanupOrphanHeadlessChrome terminates leaked Playwright headless Chrome processes
// that outlived their Worker or became orphaned (ppid == 1).
func (r *Runtime) CleanupOrphanHeadlessChrome() int {
	r.mu.RLock()
	activeWk := 0
	for _, w := range r.state.Workers {
		if w.Status == WorkerRunning || w.Status == WorkerWaiting || w.Status == WorkerSpawning {
			activeWk++
		}
	}
	r.mu.RUnlock()

	out, err := exec.Command("ps", "-axo", "pid,ppid,command").Output()
	if err != nil {
		return 0
	}
	cleaned := 0
	for i, ln := range strings.Split(string(out), "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(ln)
		if len(fields) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil || pid <= 1 {
			continue
		}
		cmdLine := strings.Join(fields[2:], " ")
		if isOrphanPlaywrightChrome(ppid, cmdLine, activeWk) {
			if syscall.Kill(pid, syscall.SIGTERM) == nil {
				cleaned++
			}
		}
	}
	return cleaned
}

// inspectRouterPromptState inspects the tail of the Router terminal capture to determine:
//   - busy: whether the Router is currently thinking/running tools/compacting
//   - compacting: whether the Router is specifically running /compact right now (NEVER interrupt with Esc!)
//   - idleEmptyInput: whether the Router is completely idle, CLI mounted, not waiting on a
//     permission prompt, and has an empty input box (user is not typing)
//   - recentlyCompacted: whether a /compact just completed
func inspectRouterPromptState(snap string) (busy bool, compacting bool, idleEmptyInput bool, recentlyCompacted bool) {
	rawLines := strings.Split(snap, "\n")
	lines := make([]string, 0, 18)
	for _, ln := range rawLines {
		t := strings.TrimSpace(ln)
		if t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) == 0 {
		return false, false, false, false
	}
	if len(lines) > 18 {
		lines = lines[len(lines)-18:]
	}

	const brailleSpinners = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⣾⣽⣻⢿⡿⣟⣯⣷⡇"
	for _, ln := range lines {
		low := strings.ToLower(ln)
		if strings.Contains(low, "compacting") {
			compacting = true
			busy = true
		}
		if strings.Contains(low, "esc to cancel") || strings.Contains(low, "generating...") {
			busy = true
		}
		for _, r := range ln {
			if strings.ContainsRune(brailleSpinners, r) {
				busy = true
			}
			break
		}
	}
	if busy {
		return true, compacting, false, false
	}

	tail8 := lines
	if len(tail8) > 8 {
		tail8 = tail8[len(tail8)-8:]
	}
	for _, ln := range tail8 {
		low := strings.ToLower(ln)
		if strings.Contains(low, "conversation compacted") || strings.Contains(low, "context compacted") || strings.Contains(low, "compacted context") {
			recentlyCompacted = true
			break
		}
	}

	tail12 := lines
	if len(tail12) > 12 {
		tail12 = tail12[len(tail12)-12:]
	}
	for _, ln := range tail12 {
		low := strings.ToLower(ln)
		if strings.Contains(low, "allow once") || strings.Contains(low, "yes, allow") ||
			strings.Contains(low, "do you trust") || strings.Contains(low, "press enter to confirm") ||
			strings.Contains(low, "(y/n)") || strings.Contains(low, "[y/n]") {
			return false, false, false, recentlyCompacted
		}
	}

	tail10 := lines
	if len(tail10) > 10 {
		tail10 = tail10[len(tail10)-10:]
	}
	cliMounted := false
	foundPrompt := false
	inputEmpty := false
	for _, ln := range tail10 {
		low := strings.ToLower(ln)
		if strings.Contains(low, "? for shortcuts") || strings.Contains(low, "context left") ||
			strings.Contains(low, "accept-edits") || strings.Contains(low, "gemini") ||
			strings.Contains(low, "codex") || strings.Contains(low, "claude") || strings.Contains(low, "grok") {
			cliMounted = true
		}
		if strings.HasPrefix(ln, ">") {
			foundPrompt = true
			rest := strings.Trim(strings.TrimPrefix(ln, ">"), " \t\r\u00a0")
			inputEmpty = (rest == "")
		} else if strings.HasPrefix(ln, "›") {
			foundPrompt = true
			rest := strings.Trim(strings.TrimPrefix(ln, "›"), " \t\r\u00a0")
			inputEmpty = (rest == "")
		}
	}

	return false, false, cliMounted && foundPrompt && inputEmpty, recentlyCompacted
}

// isChromeBorderLine reports whether a trimmed line is purely box-drawing/divider characters.
func isChromeBorderLine(s string) bool {
	if s == "" {
		return true
	}
	for _, r := range s {
		switch r {
		case '─', '━', '═', '-', '_', '│', '┃', '|', '╭', '╮', '╰', '╯', '├', '┤', '┌', '┐', '└', '┘', '+', ' ', '\t':
			continue
		default:
			return false
		}
	}
	return true
}

// extractRouterOutputTail strips the bottom CLI input/status chrome AND everything at or above
// the most recent user/command prompt line (`> ...` or `› ...`), returning ONLY the active
// in-flight turn's output lines so historical scrollback (e.g. past `/compact` commands or
// previously interrupted loops) can NEVER trigger a false positive.
func extractRouterOutputTail(snap string, maxLines int) []string {
	rawLines := strings.Split(snap, "\n")
	end := len(rawLines)

	const brailleSpinners = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⣾⣽⣻⢿⡿⣟⣯⣷⡇"
	// Trim trailing CLI status bar, input box, queued-message preview, and spinner line.
	scanStart := len(rawLines) - 18
	if scanStart < 0 {
		scanStart = 0
	}
	for i := len(rawLines) - 1; i >= scanStart; i-- {
		t := strings.TrimSpace(rawLines[i])
		if t == "" {
			continue
		}
		low := strings.ToLower(t)
		isSpinner := false
		for _, r := range t {
			if strings.ContainsRune(brailleSpinners, r) {
				isSpinner = true
			}
			break
		}
		if isSpinner ||
			strings.Contains(low, "generating...") ||
			strings.Contains(low, "compacting") ||
			strings.Contains(low, "esc to cancel") ||
			strings.Contains(low, "press up to edit queued") ||
			strings.Contains(low, "? for shortcuts") ||
			strings.Contains(low, "accept-edits") ||
			strings.HasPrefix(t, ">") ||
			strings.HasPrefix(t, "›") ||
			strings.HasPrefix(t, "▸ ") ||
			isChromeBorderLine(t) {
			end = i
			continue
		}
		break
	}

	// Slice strictly after the most recent user prompt (`> ...` / `› ...`) or interruption marker
	// so old history in scrollback is never re-scanned as an active generation loop.
	start := 0
	for i := end - 1; i >= 0; i-- {
		t := strings.TrimSpace(rawLines[i])
		low := strings.ToLower(t)
		if strings.HasPrefix(t, "> ") || t == ">" || strings.HasPrefix(t, "› ") || t == "›" ||
			strings.Contains(low, "interrupted · what should") ||
			strings.Contains(low, "compaction cancelled") {
			start = i + 1
			break
		}
	}

	out := make([]string, 0, maxLines)
	for _, ln := range rawLines[start:end] {
		t := strings.TrimSpace(ln)
		if t != "" {
			out = append(out, t)
		}
	}
	if len(out) > maxLines {
		out = out[len(out)-maxLines:]
	}
	return out
}

// detectRouterRepetitionLoop inspects the active in-flight output tail of a busy Router pane
// and returns (true, reason, fingerprint) when the model is trapped in a severe repetition loop.
// Never triggers during /compact or on historical scrollback above the latest prompt.
func detectRouterRepetitionLoop(snap string) (bool, string, string) {
	// Hard safety guard: never break while /compact is running.
	_, compacting, _, _ := inspectRouterPromptState(snap)
	if compacting {
		return false, "", ""
	}

	tail := extractRouterOutputTail(snap, 120)
	if len(tail) < 6 {
		return false, "", ""
	}

	// Rule 1: Identical <SYSTEM_MESSAGE>...</SYSTEM_MESSAGE> blocks echoed >= 4 times in a row.
	joined := strings.Join(tail, "\n")
	var sysBlocks []string
	search := joined
	for {
		start := strings.Index(search, "<SYSTEM_MESSAGE>")
		if start < 0 {
			break
		}
		rest := search[start+len("<SYSTEM_MESSAGE>"):]
		end := strings.Index(rest, "</SYSTEM_MESSAGE>")
		if end < 0 {
			break
		}
		block := strings.Join(strings.Fields(rest[:end]), " ")
		if block != "" {
			sysBlocks = append(sysBlocks, block)
		}
		search = rest[end+len("</SYSTEM_MESSAGE>"):]
	}
	if len(sysBlocks) >= 4 {
		n := len(sysBlocks)
		last := sysBlocks[n-1]
		same := 1
		for i := n - 2; i >= 0 && sysBlocks[i] == last; i-- {
			same++
		}
		if same >= 4 {
			return true, fmt.Sprintf("检测到连续重复吐出相同 <SYSTEM_MESSAGE>（已重复 %d 次）", same), shortHash("sys:" + last)
		}
	}

	// Rule 2: Generic contiguous block repetition at the tail (tolerating up to 3 trailing
	// partial lines still being streamed).
	clean := make([]string, 0, len(tail))
	for _, ln := range tail {
		low := strings.ToLower(ln)
		if isChromeBorderLine(ln) || strings.HasPrefix(low, "> /compact") || strings.Contains(low, "compaction cancelled") {
			continue
		}
		clean = append(clean, ln)
	}
	if len(clean) < 8 {
		return false, "", ""
	}

	for drop := 0; drop <= 3 && drop < len(clean); drop++ {
		sub := clean[:len(clean)-drop]
		n := len(sub)
		for k := 1; k <= 8; k++ {
			minRepeats := 5
			minRunes := 40
			if k == 1 {
				minRepeats = 8
				minRunes = 28
			}
			if n < k*minRepeats {
				continue
			}
			unit := sub[n-k:]
			totalRunes := 0
			for _, u := range unit {
				totalRunes += len([]rune(u))
			}
			if totalRunes < minRunes {
				continue
			}
			repeats := 1
			for pos := n - 2*k; pos >= 0; pos -= k {
				match := true
				for j := 0; j < k; j++ {
					if sub[pos+j] != unit[j] {
						match = false
						break
					}
				}
				if !match {
					break
				}
				repeats++
			}
			if repeats >= minRepeats {
				fp := shortHash("blk:" + strings.Join(unit, "\n"))
				if k == 1 {
					return true, fmt.Sprintf("检测到单行文本连续复读 %d 次", repeats), fp
				}
				return true, fmt.Sprintf("检测到 %d 行文本块连续复读 %d 次", k, repeats), fp
			}
		}
	}

	return false, "", ""
}

// parseContextLeftPct extracts "XX% context left" from the bottom status bar if present (-1 if absent).
func parseContextLeftPct(snap string) int {
	rawLines := strings.Split(snap, "\n")
	start := len(rawLines) - 12
	if start < 0 {
		start = 0
	}
	for i := len(rawLines) - 1; i >= start; i-- {
		if m := reContextLeftPct.FindStringSubmatch(rawLines[i]); len(m) == 2 {
			if pct, err := strconv.Atoi(m[1]); err == nil && pct >= 0 && pct <= 100 {
				return pct
			}
		}
	}
	return -1
}

// evaluateAutoCompact decides whether an idle, empty-input Router should run a safe
// memory-preserving /compact based on project milestones, context pressure, turns, or loop recovery.
func evaluateAutoCompact(now time.Time, sup SupervisorStatus, ctxLeftPct, doneCount, activeCount, queuedCount int) (bool, string) {
	// 1. Post-loop-break recovery: compact as soon as Router is idle & empty (1m cooldown).
	if !sup.LastLoopBreakAt.IsZero() && (sup.LastAutoCompactAt.IsZero() || sup.LastLoopBreakAt.After(sup.LastAutoCompactAt)) {
		if sup.LastAutoCompactAt.IsZero() || now.Sub(sup.LastAutoCompactAt) >= time.Minute {
			return true, "复读熔断后自动清理上下文"
		}
		return false, ""
	}

	// Regular cooldown protects against back-to-back compactions.
	if !sup.LastAutoCompactAt.IsZero() && now.Sub(sup.LastAutoCompactAt) < RouterCompactMinCooldown {
		return false, ""
	}

	// 2. Context window pressure reported directly by CLI (e.g. "28% context left").
	if ctxLeftPct > 0 && ctxLeftPct <= RouterCompactLowCtxPct {
		return true, fmt.Sprintf("剩余上下文仅 %d%%（≤ %d%%）", ctxLeftPct, RouterCompactLowCtxPct)
	}

	newDone := doneCount - sup.LastCompactDoneWorkers
	if newDone < 0 {
		newDone = doneCount
	}

	// 3. Project milestone boundary: a batch of >=5 workers just finished and the pipeline is resting,
	//    or >=8 workers finished since last compact with no worker currently running.
	if newDone >= RouterCompactMilestoneWorkers && activeCount == 0 && queuedCount == 0 {
		return true, fmt.Sprintf("阶段里程碑（本阶段已完成 %d 个助手且队列已清空）", newDone)
	}
	if newDone >= RouterCompactHardWorkers && activeCount == 0 {
		return true, fmt.Sprintf("累计新完成 %d 个助手且当前无运行中任务", newDone)
	}

	// 4. Turn-count threshold.
	if sup.RouterTurnsSinceCompact >= RouterAutoCompactTurns {
		return true, fmt.Sprintf("总控对话满 %d 轮", sup.RouterTurnsSinceCompact)
	}

	// 5. Long-running session safety net (>90m since last compact with real activity).
	if !sup.LastAutoCompactAt.IsZero() && now.Sub(sup.LastAutoCompactAt) >= RouterCompactMaxAge &&
		(sup.RouterTurnsSinceCompact >= 4 || newDone >= 3) {
		return true, fmt.Sprintf("长程运行超 %d 分钟（新增 %d 轮/%d 产出）", int(RouterCompactMaxAge.Minutes()), sup.RouterTurnsSinceCompact, newDone)
	}

	return false, ""
}

// runSafeCompactAndReinject flushes persistent project memory to disk, sends /compact,
// waits for compaction to actually complete (never racing a fixed sleep), and then reinjects
// the high-density persistent master memory anchor once the prompt is idle and empty.
func (r *Runtime) runSafeCompactAndReinject(sess, blk string) {
	if r.rex == nil || blk == "" {
		return
	}
	r.SyncProjectMemories()
	_ = r.rex.SendText(sess, blk, "/compact")

	// Poll up to 90s for compaction to finish cleanly.
	deadline := time.Now().Add(90 * time.Second)
	sawBusy := false
	time.Sleep(4 * time.Second)

	for time.Now().Before(deadline) {
		snap, err := r.rex.CapturePane(sess, blk)
		if err == nil && strings.TrimSpace(snap) != "" {
			lowTail := strings.ToLower(strings.Join(extractLastLines(snap, 10), "\n"))
			if strings.Contains(lowTail, "compaction cancelled") || strings.Contains(lowTail, "was not compacted") {
				return
			}
			busy, _, idleEmpty, recentlyCompacted := inspectRouterPromptState(snap)
			if busy {
				sawBusy = true
			} else if recentlyCompacted || (sawBusy && idleEmpty) {
				if idleEmpty {
					if anchor := r.BuildCompactRouterAnchor(); anchor != "" {
						_ = r.rex.SendText(sess, blk, anchor)
					}
					return
				}
			}
		}
		time.Sleep(2 * time.Second)
	}
}

func extractLastLines(snap string, n int) []string {
	raw := strings.Split(snap, "\n")
	out := make([]string, 0, n)
	for _, ln := range raw {
		t := strings.TrimSpace(ln)
		if t != "" {
			out = append(out, t)
		}
	}
	if len(out) > n {
		return out[len(out)-n:]
	}
	return out
}

// TriggerSafeRouterCompact manually triggers a memory-preserving /compact on the active Router.
// Refuses to run if the Router is currently busy or the user has unsent text in the input box.
func (r *Runtime) TriggerSafeRouterCompact(reason string, wait bool) error {
	if r.rex == nil {
		return fmt.Errorf("Rex 控制器不可用")
	}
	r.mu.Lock()
	r.reloadLocked()
	routerInfo := r.state.Router
	doneCnt := 0
	for _, w := range r.state.Workers {
		if w.Status == WorkerDone {
			doneCnt++
		}
	}
	r.mu.Unlock()

	if routerInfo.RexBlock == "" {
		return fmt.Errorf("未找到已注册的 Super-Agent Router 窗格")
	}
	snap, err := r.rex.CapturePane(routerInfo.RexSession, routerInfo.RexBlock)
	if err != nil {
		return fmt.Errorf("读取总控窗格失败：%w", err)
	}
	busy, _, idleEmpty, _ := inspectRouterPromptState(snap)
	if busy {
		return fmt.Errorf("总控正在执行中，请等当前回复完成后再压缩")
	}
	if !idleEmpty {
		return fmt.Errorf("总控输入框非空或有待确认弹窗，为避免覆盖内容已跳过压缩")
	}

	now := time.Now()
	if strings.TrimSpace(reason) == "" {
		reason = "手动安全压缩"
	}
	r.mu.Lock()
	r.reloadLocked()
	sup := &r.state.Supervisor
	sup.RouterTurnsSinceCompact = 0
	sup.RouterIdleSince = time.Time{}
	sup.LastAutoCompactAt = now
	sup.LastCompactDoneWorkers = doneCnt
	sup.LastCompactReason = reason
	r.state.Events = append(r.state.Events, BusEvent{
		ID:       newID("ev"),
		Time:     now,
		Codename: "SUPERVISOR",
		Kind:     EventProgress,
		Summary:  fmt.Sprintf("安全压缩（%s）：已刷盘项目主记忆并执行 /compact，完成后自动回灌主记忆", reason),
	})
	r.saveLocked()
	r.mu.Unlock()

	if wait {
		r.runSafeCompactAndReinject(routerInfo.RexSession, routerInfo.RexBlock)
	} else {
		go r.runSafeCompactAndReinject(routerInfo.RexSession, routerInfo.RexBlock)
	}
	return nil
}

// checkRouterAutoCompact counts completed Router turns, breaks repetition loops if detected,
// and silently triggers a memory-preserving `/compact` based on project milestones, context pressure,
// turn count, or post-loop recovery — ONLY when Router is idle and its input box is empty.
func (r *Runtime) checkRouterAutoCompact() {
	if r.rex == nil {
		return
	}
	r.mu.RLock()
	routerInfo := r.state.Router
	r.mu.RUnlock()

	if routerInfo.RexBlock == "" || (routerInfo.Agent != "agy" && routerInfo.Agent != "codex") {
		return
	}
	snap, err := r.rex.CapturePane(routerInfo.RexSession, routerInfo.RexBlock)
	if err != nil || strings.TrimSpace(snap) == "" {
		return
	}

	busy, compacting, idleEmpty, recentlyCompacted := inspectRouterPromptState(snap)
	ctxLeftPct := parseContextLeftPct(snap)
	now := time.Now()
	triggerCompact := false
	compactReason := ""
	breakLoop := false
	loopReason := ""
	loopFP := ""

	// Never run repetition detection while /compact is running!
	if busy && !compacting {
		breakLoop, loopReason, loopFP = detectRouterRepetitionLoop(snap)
	}

	r.mu.Lock()
	r.reloadLocked()
	sup := &r.state.Supervisor
	changed := false

	doneCnt, activeCnt, queuedCnt := 0, 0, 0
	for _, w := range r.state.Workers {
		switch w.Status {
		case WorkerDone:
			doneCnt++
		case WorkerRunning, WorkerSpawning, WorkerWaiting:
			activeCnt++
		case WorkerQueued:
			queuedCnt++
		}
	}

	if breakLoop {
		cooldownOK := sup.LastLoopBreakAt.IsZero() || now.Sub(sup.LastLoopBreakAt) >= RouterRepetitionCooldown
		isDuplicate := loopFP != "" && loopFP == sup.LastLoopFingerprint && !sup.LastLoopBreakAt.IsZero() && now.Sub(sup.LastLoopBreakAt) < 10*time.Minute
		if cooldownOK && !isDuplicate {
			sup.LastLoopBreakAt = now
			sup.LastLoopFingerprint = loopFP
			sup.LoopBreakCount++
			sup.RouterWasBusy = false
			sup.RouterIdleSince = time.Time{}
			r.state.Events = append(r.state.Events, BusEvent{
				ID:       newID("ev"),
				Time:     now,
				Codename: "SUPERVISOR",
				Kind:     EventWatchdogAlert,
				Summary:  fmt.Sprintf("自动熔断：%s，已自动向总控发送 Esc 打断；待输入框空闲后将自动刷盘主记忆并执行 /compact", loopReason),
			})
			changed = true
		} else {
			breakLoop = false
		}
	} else if busy {
		if !sup.RouterWasBusy || !sup.RouterIdleSince.IsZero() {
			sup.RouterWasBusy = true
			sup.RouterIdleSince = time.Time{}
			changed = true
		}
	} else {
		if sup.RouterWasBusy {
			sup.RouterWasBusy = false
			sup.RouterTurnsSinceCompact++
			changed = true
		}
		if recentlyCompacted && (sup.RouterTurnsSinceCompact > 0 || sup.LastCompactDoneWorkers != doneCnt) {
			sup.RouterTurnsSinceCompact = 0
			sup.LastAutoCompactAt = now
			sup.LastCompactDoneWorkers = doneCnt
			sup.RouterIdleSince = time.Time{}
			changed = true
		}
		if idleEmpty {
			if sup.RouterIdleSince.IsZero() {
				sup.RouterIdleSince = now
				changed = true
			}
			if now.Sub(sup.RouterIdleSince) >= RouterCompactIdleGrace {
				if should, reason := evaluateAutoCompact(now, *sup, ctxLeftPct, doneCnt, activeCnt, queuedCnt); should {
					triggerCompact = true
					compactReason = reason
					sup.RouterTurnsSinceCompact = 0
					sup.RouterIdleSince = time.Time{}
					sup.LastAutoCompactAt = now
					sup.LastCompactDoneWorkers = doneCnt
					sup.LastCompactReason = reason
					r.state.Events = append(r.state.Events, BusEvent{
						ID:       newID("ev"),
						Time:     now,
						Codename: "SUPERVISOR",
						Kind:     EventProgress,
						Summary:  fmt.Sprintf("智能压缩（%s）：已刷盘项目主记忆并静默执行 /compact，完成后自动回灌主记忆", reason),
					})
					changed = true
				}
			}
		} else if !sup.RouterIdleSince.IsZero() {
			sup.RouterIdleSince = time.Time{}
			changed = true
		}
	}

	if changed {
		r.saveLocked()
	}
	r.mu.Unlock()

	if breakLoop {
		_ = r.rex.SendKey(routerInfo.RexSession, routerInfo.RexBlock, "escape")
		return
	}

	if triggerCompact {
		_ = compactReason
		go r.runSafeCompactAndReinject(routerInfo.RexSession, routerInfo.RexBlock)
	}
}
