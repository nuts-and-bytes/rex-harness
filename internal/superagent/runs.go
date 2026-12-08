package superagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// RunMetrics aggregates architecture-level telemetry for post-run retro & iteration.
type RunMetrics struct {
	TotalWorkers     int      `json:"total_workers"`
	CompletedWorkers int      `json:"completed_workers"`
	FailedWorkers    int      `json:"failed_workers"`
	WaitingWorkers   int      `json:"waiting_workers"`
	AutoApprovedCnt  int      `json:"auto_approved_cnt"`
	HumanDecisionCnt int      `json:"human_decision_cnt"`
	PeerPairsCnt     int      `json:"peer_pairs_cnt"`
	PeerRoundsTotal  int      `json:"peer_rounds_total"`
	WatchdogAlertCnt int      `json:"watchdog_alert_cnt"`
	FrictionItems    []string `json:"friction_items,omitempty"`
}

// RunRecord is an isolated per-session archive for a `rex-super` run,
// completely separate from normal `❖ 会话管理` conversations.
type RunRecord struct {
	RunID      string       `json:"run_id"`
	StartedAt  time.Time    `json:"started_at"`
	UpdatedAt  time.Time    `json:"updated_at"`
	Router     RouterInfo   `json:"router"`
	Workers    []WorkerTask `json:"workers"`
	PeerLinks  []PeerLink   `json:"peer_links,omitempty"`
	Events     []BusEvent   `json:"events"`
	Metrics    RunMetrics   `json:"metrics"`
	ReportPath string       `json:"report_path"`
}

func DefaultRunsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex", "superagent-runs")
}

func (r *Runtime) runsDir() string {
	if r.runsDirOverride != "" {
		return r.runsDirOverride
	}
	return DefaultRunsDir()
}

func computeRunMetrics(st State) RunMetrics {
	m := RunMetrics{
		TotalWorkers: len(st.Workers),
		PeerPairsCnt: len(st.PeerLinks),
	}
	for _, w := range st.Workers {
		switch w.Status {
		case WorkerDone:
			m.CompletedWorkers++
		case WorkerFailed:
			m.FailedWorkers++
		case WorkerWaiting:
			m.WaitingWorkers++
		}
	}
	for _, pl := range st.PeerLinks {
		m.PeerRoundsTotal += pl.Rounds
	}
	for _, ev := range st.Events {
		switch ev.Kind {
		case EventProgress:
			if strings.Contains(ev.Summary, "已自动放行") {
				m.AutoApprovedCnt++
			}
		case EventDecisionNeeded:
			m.HumanDecisionCnt++
			m.FrictionItems = append(m.FrictionItems, fmt.Sprintf("[%s] %s：%s", ev.Time.Format("15:04:05"), ev.Codename, ev.Summary))
		case EventWatchdogAlert, EventFailed:
			m.WatchdogAlertCnt++
			m.FrictionItems = append(m.FrictionItems, fmt.Sprintf("[%s] %s（异常）：%s", ev.Time.Format("15:04:05"), ev.Codename, ev.Summary))
		}
	}
	return m
}

func (r *Runtime) buildRunRecordLocked() RunRecord {
	runID := r.state.RunID
	if runID == "" {
		ts := r.state.Router.StartedAt
		if ts.IsZero() {
			ts = time.Now()
		}
		runID = ts.Format("2006-01-02-150405")
		r.state.RunID = runID
	}
	started := r.state.Router.StartedAt
	if started.IsZero() {
		started = time.Now()
	}
	mdPath := filepath.Join(r.runsDir(), runID+".md")
	return RunRecord{
		RunID:      runID,
		StartedAt:  started,
		UpdatedAt:  time.Now(),
		Router:     r.state.Router,
		Workers:    append([]WorkerTask(nil), r.state.Workers...),
		PeerLinks:  append([]PeerLink(nil), r.state.PeerLinks...),
		Events:     append([]BusEvent(nil), r.state.Events...),
		Metrics:    computeRunMetrics(r.state),
		ReportPath: mdPath,
	}
}

// ProjectRunGroup groups multiple RunRecords belonging to the same project folder.
type ProjectRunGroup struct {
	Project      string
	Runs         []RunRecord
	Metrics      RunMetrics
	FirstAt      time.Time
	LatestAt     time.Time
	TotalActive  time.Duration
	RouterModels map[string]int
	WorkerModels map[string]int
	PrimaryCwd   string
	TotalWorkers int
}

// ModelShare represents a model's usage count and percentage in a project or run.
type ModelShare struct {
	Model   string
	Count   int
	Percent int
}

// SortedModelShares returns sorted model distribution (highest count first).
func SortedModelShares(counts map[string]int) []ModelShare {
	total := 0
	for _, c := range counts {
		total += c
	}
	if total == 0 {
		return nil
	}
	out := make([]ModelShare, 0, len(counts))
	for m, c := range counts {
		if c <= 0 {
			continue
		}
		name := strings.ToUpper(strings.TrimSpace(m))
		if name == "" {
			name = "UNKNOWN"
		}
		out = append(out, ModelShare{
			Model:   name,
			Count:   c,
			Percent: (c*100 + total/2) / total,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Model < out[j].Model
	})
	return out
}

// RunWorkerModelCounts returns per-model worker counts for a single RunRecord.
func RunWorkerModelCounts(rec RunRecord) map[string]int {
	counts := make(map[string]int)
	for _, w := range rec.Workers {
		ag := strings.ToLower(strings.TrimSpace(w.Agent))
		if ag == "" {
			ag = "unknown"
		}
		counts[ag]++
	}
	return counts
}

// FormatDurationShort formats a duration concisely in Chinese (e.g. "1天23小时", "2小时15分", "18分").
func FormatDurationShort(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%d秒", int(d.Seconds()))
	}
	mins := int(d.Minutes())
	if mins < 60 {
		return fmt.Sprintf("%d分钟", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if hours < 24 {
		if remMins == 0 {
			return fmt.Sprintf("%d小时", hours)
		}
		return fmt.Sprintf("%d小时%d分", hours, remMins)
	}
	days := hours / 24
	remHours := hours % 24
	if remHours == 0 {
		return fmt.Sprintf("%d天", days)
	}
	return fmt.Sprintf("%d天%d小时", days, remHours)
}

// BuildProjectOverview synthesizes a concise, human-readable project summary from
// persistent ProjectMemory (if present) and actual worker execution history.
func BuildProjectOverview(g ProjectRunGroup, pm ProjectMemory) []string {
	var out []string
	if strings.TrimSpace(pm.Goal) != "" {
		out = append(out, "项目目标："+strings.TrimSpace(pm.Goal))
	}
	if strings.TrimSpace(pm.CurrentPhase) != "" {
		out = append(out, "当前阶段："+strings.TrimSpace(pm.CurrentPhase))
	}
	if g.PrimaryCwd != "" {
		out = append(out, "主工作目录："+g.PrimaryCwd)
	}

	// Summarize recent progress from workers across runs (newest run first).
	var recentDoneRoles []string
	var activeRoles []string
	var waitingRoles []string
	seenDone := make(map[string]bool)
	seenActive := make(map[string]bool)
	seenWait := make(map[string]bool)
	latestSummary := ""

	for _, rec := range g.Runs {
		for i := len(rec.Workers) - 1; i >= 0; i-- {
			w := rec.Workers[i]
			role := strings.TrimSpace(w.Role)
			if role == "" {
				role = w.Codename
			}
			switch w.Status {
			case WorkerDone:
				if !seenDone[role] && len(recentDoneRoles) < 5 {
					seenDone[role] = true
					recentDoneRoles = append(recentDoneRoles, role)
				}
				if latestSummary == "" && strings.TrimSpace(w.Summary) != "" {
					s := strings.Join(strings.Fields(strings.TrimSpace(w.Summary)), " ")
					if len([]rune(s)) > 110 {
						s = string([]rune(s)[:110]) + "…"
					}
					latestSummary = fmt.Sprintf("%s（%s）：%s", w.Codename, role, s)
				}
			case WorkerRunning:
				if !seenActive[role] && len(activeRoles) < 4 {
					seenActive[role] = true
					activeRoles = append(activeRoles, fmt.Sprintf("%s %s", w.Codename, role))
				}
			case WorkerWaiting:
				if !seenWait[role] && len(waitingRoles) < 4 {
					seenWait[role] = true
					waitingRoles = append(waitingRoles, fmt.Sprintf("%s %s", w.Codename, role))
				}
			}
		}
	}

	// Build a crisp auto-summary sentence.
	rate := 0
	if g.Metrics.TotalWorkers > 0 {
		rate = (g.Metrics.CompletedWorkers*100 + g.Metrics.TotalWorkers/2) / g.Metrics.TotalWorkers
	}
	progressLine := fmt.Sprintf("整体进展：累计经历 %d 次运行、派发 %d 位助手，已完成 %d 位（完成率 %d%%）",
		len(g.Runs), g.Metrics.TotalWorkers, g.Metrics.CompletedWorkers, rate)
	if len(activeRoles) > 0 {
		progressLine += "；当前推进中：" + strings.Join(activeRoles, "、")
	}
	if len(waitingRoles) > 0 {
		progressLine += "；待拍板/授权：" + strings.Join(waitingRoles, "、")
	}
	progressLine += "。"
	out = append(out, progressLine)

	if len(recentDoneRoles) > 0 {
		out = append(out, "已完成的核心分工："+strings.Join(recentDoneRoles, "、"))
	}
	if latestSummary != "" {
		out = append(out, "最新交付摘录："+latestSummary)
	}
	if len(pm.Artifacts) > 0 {
		lastArt := pm.Artifacts[len(pm.Artifacts)-1].Text
		out = append(out, fmt.Sprintf("沉淀产物（共 %d 项）：最近记录「%s」", len(pm.Artifacts), lastArt))
	}
	if len(pm.OpenTodos) > 0 {
		var todos []string
		for i := 0; i < len(pm.OpenTodos) && i < 2; i++ {
			todos = append(todos, pm.OpenTodos[i].Text)
		}
		out = append(out, "后续待办："+strings.Join(todos, "；"))
	}
	return out
}

// BuildRunOverview synthesizes a concise 2-line overview for a single RunRecord.
func BuildRunOverview(rec RunRecord) []string {
	var out []string
	var roles []string
	seen := make(map[string]bool)
	latestSummary := ""
	for i := len(rec.Workers) - 1; i >= 0; i-- {
		w := rec.Workers[i]
		role := strings.TrimSpace(w.Role)
		if role != "" && !seen[role] && len(roles) < 5 {
			seen[role] = true
			roles = append(roles, role)
		}
		if latestSummary == "" && w.Status == WorkerDone && strings.TrimSpace(w.Summary) != "" {
			s := strings.Join(strings.Fields(strings.TrimSpace(w.Summary)), " ")
			if len([]rune(s)) > 110 {
				s = string([]rune(s)[:110]) + "…"
			}
			latestSummary = fmt.Sprintf("%s（%s）：%s", w.Codename, role, s)
		}
	}
	if len(roles) > 0 {
		out = append(out, "本轮主要分工："+strings.Join(roles, "、"))
	}
	if latestSummary != "" {
		out = append(out, "最新交付摘录："+latestSummary)
	}
	if len(out) == 0 {
		out = append(out, "本轮尚无已完成的交付摘要。")
	}
	return out
}

// PrimaryProject infers the owning project name for a RunRecord from its workers'
// Project field (falling back to Cwd basename, or "未归类项目").
func (rec RunRecord) PrimaryProject() string {
	counts := make(map[string]int)
	firstIdx := make(map[string]int)
	for i, w := range rec.Workers {
		name := strings.TrimSpace(w.Project)
		if name == "" && strings.TrimSpace(w.Cwd) != "" {
			base := filepath.Base(filepath.Clean(strings.TrimSpace(w.Cwd)))
			if base != "" && base != "." && base != "/" {
				name = base
			}
		}
		if name == "" {
			continue
		}
		counts[name]++
		if _, ok := firstIdx[name]; !ok {
			firstIdx[name] = i
		}
	}
	best := ""
	bestCnt := 0
	for name, cnt := range counts {
		if cnt > bestCnt || (cnt == bestCnt && (best == "" || firstIdx[name] < firstIdx[best])) {
			best = name
			bestCnt = cnt
		}
	}
	if best == "" {
		return "未归类项目"
	}
	return best
}

// GroupRunsByProject groups run records under their owning project folder, sorted newest activity first.
func GroupRunsByProject(runs []RunRecord) []ProjectRunGroup {
	byProj := make(map[string]*ProjectRunGroup)
	cwdCounts := make(map[string]map[string]int)
	var order []string
	for _, rec := range runs {
		proj := rec.PrimaryProject()
		g, ok := byProj[proj]
		if !ok {
			g = &ProjectRunGroup{
				Project:      proj,
				RouterModels: make(map[string]int),
				WorkerModels: make(map[string]int),
			}
			byProj[proj] = g
			cwdCounts[proj] = make(map[string]int)
			order = append(order, proj)
		}
		g.Runs = append(g.Runs, rec)
		g.TotalWorkers += rec.Metrics.TotalWorkers
		g.Metrics.TotalWorkers += rec.Metrics.TotalWorkers
		g.Metrics.CompletedWorkers += rec.Metrics.CompletedWorkers
		g.Metrics.FailedWorkers += rec.Metrics.FailedWorkers
		g.Metrics.WaitingWorkers += rec.Metrics.WaitingWorkers
		g.Metrics.AutoApprovedCnt += rec.Metrics.AutoApprovedCnt
		g.Metrics.HumanDecisionCnt += rec.Metrics.HumanDecisionCnt
		g.Metrics.PeerPairsCnt += rec.Metrics.PeerPairsCnt
		g.Metrics.PeerRoundsTotal += rec.Metrics.PeerRoundsTotal
		g.Metrics.WatchdogAlertCnt += rec.Metrics.WatchdogAlertCnt

		if ag := strings.ToLower(strings.TrimSpace(rec.Router.Agent)); ag != "" {
			g.RouterModels[ag]++
		}
		for _, w := range rec.Workers {
			ag := strings.ToLower(strings.TrimSpace(w.Agent))
			if ag == "" {
				ag = "unknown"
			}
			g.WorkerModels[ag]++
			if c := strings.TrimSpace(w.Cwd); c != "" {
				cwdCounts[proj][filepath.Clean(c)]++
			}
		}

		for _, f := range rec.Metrics.FrictionItems {
			g.Metrics.FrictionItems = append(g.Metrics.FrictionItems, fmt.Sprintf("[%s] %s", rec.StartedAt.Format("01-02"), f))
		}
		if !rec.StartedAt.IsZero() && (g.FirstAt.IsZero() || rec.StartedAt.Before(g.FirstAt)) {
			g.FirstAt = rec.StartedAt
		}
		ts := rec.UpdatedAt
		if ts.IsZero() {
			ts = rec.StartedAt
		}
		if ts.After(g.LatestAt) {
			g.LatestAt = ts
		}
		if !rec.StartedAt.IsZero() && ts.After(rec.StartedAt) {
			g.TotalActive += ts.Sub(rec.StartedAt)
		}
	}
	out := make([]ProjectRunGroup, 0, len(order))
	for _, k := range order {
		g := byProj[k]
		bestCwd := ""
		bestCwdCnt := 0
		for c, cnt := range cwdCounts[k] {
			if cnt > bestCwdCnt || (cnt == bestCwdCnt && len(c) > len(bestCwd)) {
				bestCwd = c
				bestCwdCnt = cnt
			}
		}
		g.PrimaryCwd = bestCwd
		sort.Slice(g.Runs, func(i, j int) bool {
			return g.Runs[i].StartedAt.After(g.Runs[j].StartedAt)
		})
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].LatestAt.After(out[j].LatestAt)
	})
	return out
}

// syncCurrentRunLocked persists the active `rex-super` run to ~/.config/rex/superagent-runs/<runID>.{json,md}.
// Empty runs with 0 dispatched workers are skipped so server restarts never pollute retro history.
func (r *Runtime) syncCurrentRunLocked() {
	if len(r.state.Workers) == 0 {
		return
	}
	dir := r.runsDir()
	_ = os.MkdirAll(dir, 0o755)
	rec := r.buildRunRecordLocked()

	jsonPath := filepath.Join(dir, rec.RunID+".json")
	if data, err := json.MarshalIndent(rec, "", "  "); err == nil {
		tmp := jsonPath + ".tmp"
		if os.WriteFile(tmp, data, 0o644) == nil {
			_ = os.Rename(tmp, jsonPath)
		}
	}

	mdContent := RenderRunMarkdown(rec)
	tmpMd := rec.ReportPath + ".tmp"
	if os.WriteFile(tmpMd, []byte(mdContent), 0o644) == nil {
		_ = os.Rename(tmpMd, rec.ReportPath)
	}
}

// ListRuns returns all archived & active `rex-super` runs sorted newest first.
func (r *Runtime) ListRuns() []RunRecord {
	r.mu.Lock()
	r.reloadLocked()
	if r.state.RunID != "" || len(r.state.Workers) > 0 {
		r.syncCurrentRunLocked()
	}
	dir := r.runsDir()
	r.mu.Unlock()

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []RunRecord
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var rec RunRecord
		if json.Unmarshal(data, &rec) == nil && rec.RunID != "" {
			if len(rec.Workers) == 0 && len(rec.Metrics.FrictionItems) == 0 {
				continue
			}
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt.After(out[j].StartedAt)
	})
	return out
}

// RenderRunMarkdown renders a clean, human-readable post-run architecture retro Markdown report.
func RenderRunMarkdown(rec RunRecord) string {
	var b strings.Builder
	dur := rec.UpdatedAt.Sub(rec.StartedAt).Round(time.Second)
	if dur < 0 {
		dur = 0
	}
	b.WriteString(fmt.Sprintf("# Super-Agent 运行复盘 · %s\n\n", rec.RunID))
	b.WriteString(fmt.Sprintf("- **启动时间**：%s\n", rec.StartedAt.Format("2006-01-02 15:04:05")))
	b.WriteString(fmt.Sprintf("- **持续时长**：%s\n", dur))
	b.WriteString(fmt.Sprintf("- **总控 Router**：`%s`\n\n", strings.ToUpper(rec.Router.Agent)))

	b.WriteString("## 一、本轮架构指标\n\n")
	b.WriteString("| 指标 | 数值 |\n| --- | ---: |\n")
	b.WriteString(fmt.Sprintf("| 派发子 Agent 数 | %d |\n", rec.Metrics.TotalWorkers))
	b.WriteString(fmt.Sprintf("| 已完成 / 进行中或待定 / 失败 | %d / %d / %d |\n",
		rec.Metrics.CompletedWorkers, rec.Metrics.TotalWorkers-rec.Metrics.CompletedWorkers-rec.Metrics.FailedWorkers, rec.Metrics.FailedWorkers))
	b.WriteString(fmt.Sprintf("| 安全只读自动放行次数 | %d |\n", rec.Metrics.AutoApprovedCnt))
	b.WriteString(fmt.Sprintf("| 触发人工拍板 / 授权次数 | %d |\n", rec.Metrics.HumanDecisionCnt))
	b.WriteString(fmt.Sprintf("| 结对商量组数 / 总轮次 | %d 组 / %d 轮 |\n", rec.Metrics.PeerPairsCnt, rec.Metrics.PeerRoundsTotal))
	b.WriteString(fmt.Sprintf("| 异常退出 / 看门狗告警 | %d |\n\n", rec.Metrics.WatchdogAlertCnt))

	b.WriteString("## 二、子 Agent 分工明细\n\n")
	if len(rec.Workers) == 0 {
		b.WriteString("（本轮尚未派发子 Agent）\n\n")
	} else {
		b.WriteString("| 代号 | 角色 | 模型 | 关系 | 状态 | 核心职责 |\n| --- | --- | --- | --- | --- | --- |\n")
		for _, w := range rec.Workers {
			rel := "独立"
			if w.PeerWith != "" {
				rel = "⇄ " + w.PeerWith
			}
			taskClean := strings.ReplaceAll(strings.ReplaceAll(w.Task, "\n", " "), "|", "/")
			b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s |\n",
				w.Codename, w.Role, strings.ToUpper(w.Agent), rel, w.Status, taskClean))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 三、本轮卡点与人工介入记录\n\n")
	if len(rec.Metrics.FrictionItems) == 0 {
		b.WriteString("本轮未发生人工卡点或异常告警，运行顺畅。\n\n")
	} else {
		for _, item := range rec.Metrics.FrictionItems {
			b.WriteString("- " + item + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## 四、事件时间线\n\n")
	if len(rec.Events) == 0 {
		b.WriteString("（无事件记录）\n\n")
	} else {
		for _, ev := range rec.Events {
			b.WriteString(fmt.Sprintf("- `%s` **[%s · %s]** %s\n",
				ev.Time.Format("15:04:05"), ev.Codename, ev.Kind, strings.ReplaceAll(ev.Summary, "\n", " ")))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 五、架构反思与下一轮迭代点\n\n")
	b.WriteString("- 任务拆解粒度是否合适？有没有过大或过碎？\n")
	b.WriteString("- 自动放行白名单是否需要补充或收紧？\n")
	b.WriteString("- Router 播报频率、飞书通知和结对商量体验如何？\n")
	return b.String()
}
