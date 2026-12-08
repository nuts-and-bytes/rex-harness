package superagent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	reURL      = regexp.MustCompile(`(?:https?|open-artifacts)://[^\s\)\]\>"'，。；、》」】]+`)
	reAbsPath  = regexp.MustCompile(`(?:~|/Users|/tmp|/var|/Applications)/[^\s\)\]\>"'，。；、》」】]+`)
	reRelAsset = regexp.MustCompile(`[A-Za-z0-9_.\-/]+\.(?:html|htm|md|pdf|png|jpg|jpeg|svg|webp|mp4|docx|csv)`)
)

func trimArtifactPunct(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), ".,;:!?`\"'()[]{}，。；：！？）》」】")
}

// ExtractArtifacts extracts clickable URLs and file paths from a Worker's summary/report text.
func ExtractArtifacts(text, cwd string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	home, _ := os.UserHomeDir()
	seen := map[string]bool{}
	var out []string
	add := func(cand string) {
		cand = trimArtifactPunct(cand)
		if cand == "" {
			return
		}
		if strings.HasPrefix(cand, "~/") && home != "" {
			cand = filepath.Join(home, cand[2:])
		}
		key := strings.ToLower(cand)
		if !seen[key] {
			seen[key] = true
			out = append(out, cand)
		}
	}

	for _, u := range reURL.FindAllString(text, -1) {
		add(u)
	}
	for _, p := range reAbsPath.FindAllString(text, -1) {
		add(p)
	}
	// Resolve relative asset filenames (like `brand-kit-agy/index.html`) against cwd if present on disk
	if cwd != "" {
		resolvedCwd := cwd
		if strings.HasPrefix(resolvedCwd, "~/") && home != "" {
			resolvedCwd = filepath.Join(home, resolvedCwd[2:])
		}
		for _, rel := range reRelAsset.FindAllString(text, -1) {
			rel = trimArtifactPunct(rel)
			if rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "http") {
				continue
			}
			full := filepath.Join(resolvedCwd, rel)
			if _, err := os.Stat(full); err == nil {
				add(full)
			}
		}
	}
	return out
}

// WorkerArtifacts returns explicit + auto-extracted artifacts for a WorkerTask.
func WorkerArtifacts(w WorkerTask) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = trimArtifactPunct(s)
		if s == "" {
			return
		}
		k := strings.ToLower(s)
		if !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	for _, a := range w.Artifacts {
		add(a)
	}
	for _, a := range ExtractArtifacts(w.Summary, w.Cwd) {
		add(a)
	}
	return out
}

// isOpenArtifactDir checks if a local directory is an Open Artifacts folder (contains artifact.json).
func isOpenArtifactDir(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || !fi.IsDir() {
		return false
	}
	_, err = os.Stat(filepath.Join(path, "artifact.json"))
	return err == nil
}

// OpenArtifact opens an Open Artifacts URI/folder via its local daemon, opens a URL or HTML
// file in Dia (fallback to default `open`), or opens any local file/directory with macOS `open`.
func OpenArtifact(target string) error {
	target = trimArtifactPunct(target)
	if target == "" {
		return fmt.Errorf("产物路径为空")
	}
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(target, "~/") && home != "" {
		target = filepath.Join(home, target[2:])
	}
	low := strings.ToLower(target)
	if strings.HasPrefix(low, "open-artifacts://") || isOpenArtifactDir(target) {
		script := filepath.Join(home, ".agents", "skills", "open-artifacts", "scripts", "open-artifacts.mjs")
		if _, err := os.Stat(script); err == nil {
			if err := exec.Command("node", script, "open", target, "--browser").Start(); err == nil {
				return nil
			}
		}
	}
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") ||
		strings.HasSuffix(low, ".html") || strings.HasSuffix(low, ".htm") {
		if err := exec.Command("open", "-a", "Dia", target).Start(); err == nil {
			return nil
		}
	}
	return exec.Command("open", target).Start()
}

// ArtifactItem groups historical artifacts cleanly with human-readable Chinese titles.
type ArtifactItem struct {
	Category   string // "interactive" | "web" | "doc" | "other"
	Title      string // human-readable Chinese title (from worker role)
	Label      string // raw filename / URL
	Summary    string // concise Chinese excerpt of what this artifact contains
	Target     string
	Source     string // e.g. "#24·12-07"
	WorkerCode string
	WorkerRole string
	Project    string
}

type ArtifactGroup struct {
	Category string
	Title    string
	Items    []ArtifactItem
}

func classifyArtifact(target string) string {
	low := strings.ToLower(strings.TrimSpace(target))
	if strings.HasPrefix(low, "open-artifacts://") || isOpenArtifactDir(target) {
		return "interactive"
	}
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") ||
		strings.HasSuffix(low, ".html") || strings.HasSuffix(low, ".htm") {
		return "web"
	}
	for _, ext := range []string{".md", ".pdf", ".docx", ".doc", ".pptx", ".xlsx", ".csv", ".txt"} {
		if strings.HasSuffix(low, ext) {
			return "doc"
		}
	}
	return "other"
}

func artifactDisplayLabel(target string) string {
	t := strings.TrimSpace(target)
	low := strings.ToLower(t)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "open-artifacts://") {
		return t
	}
	base := filepath.Base(t)
	if base != "" && base != "." && base != "/" {
		return base
	}
	return t
}

func humanArtifactTitle(role, label, cat string) string {
	r := strings.TrimSpace(role)
	for _, suf := range []string{"专员", "助手", "工程师", "设计师"} {
		if strings.HasSuffix(r, suf) && len([]rune(r)) > len([]rune(suf))+2 {
			r = strings.TrimSuffix(r, suf)
			break
		}
	}
	if r != "" {
		// Append a short type cue when the same worker produced multiple artifact types
		switch cat {
		case "interactive":
			return r + "（交互作品）"
		case "web":
			if strings.HasSuffix(strings.ToLower(label), ".html") {
				return r + "（预览页）"
			}
			if strings.HasPrefix(strings.ToLower(label), "http") {
				return r + "（线上地址）"
			}
		case "doc":
			if !strings.Contains(r, "报告") && !strings.Contains(r, "方案") && !strings.Contains(r, "文档") {
				return r + "（报告）"
			}
		}
		return r
	}
	return label
}

// CollectProjectArtifacts aggregates and deduplicates all historical artifacts across runs
// (newest first) into 4 lightweight categories for one-click opening in Control Room.
func CollectProjectArtifacts(runs []RunRecord) []ArtifactGroup {
	seen := make(map[string]bool)
	buckets := map[string][]ArtifactItem{}
	for _, rec := range runs {
		dateTag := rec.StartedAt.Format("01-02")
		for i := len(rec.Workers) - 1; i >= 0; i-- {
			w := rec.Workers[i]
			arts := WorkerArtifacts(w)
			sumClean := strings.Join(strings.Fields(strings.TrimSpace(w.Summary)), " ")
			if runes := []rune(sumClean); len(runes) > 90 {
				sumClean = string(runes[:89]) + "…"
			}
			for _, a := range arts {
				key := strings.ToLower(strings.TrimSpace(a))
				if key == "" || seen[key] {
					continue
				}
				cat := classifyArtifact(a)
				seen[key] = true
				src := w.Codename
				if dateTag != "" && dateTag != "01-01" {
					src = fmt.Sprintf("%s·%s", w.Codename, dateTag)
				}
				lbl := artifactDisplayLabel(a)
				buckets[cat] = append(buckets[cat], ArtifactItem{
					Category:   cat,
					Title:      humanArtifactTitle(w.Role, lbl, cat),
					Label:      lbl,
					Summary:    sumClean,
					Target:     a,
					Source:     src,
					WorkerCode: w.Codename,
					WorkerRole: w.Role,
					Project:    w.Project,
				})
			}
		}
	}

	order := []struct {
		cat   string
		title string
	}{
		{"interactive", "🎨 交互作品（Open Artifacts · 可编辑/评论）"},
		{"web", "🌐 预览页 / 画廊 / 链接（Dia 一键打开）"},
		{"doc", "📄 报告与文档（MD / PDF / DOCX）"},
		{"other", "📁 目录与其他产物"},
	}
	var out []ArtifactGroup
	for _, o := range order {
		if items := buckets[o.cat]; len(items) > 0 {
			out = append(out, ArtifactGroup{
				Category: o.cat,
				Title:    o.title,
				Items:    items,
			})
		}
	}
	return out
}

// RequestArtifactRevision forwards the user's revision instruction for a specific artifact directly
// to Chief Bot so it can steer the original worker or dispatch a focused revision immediately.
func (r *Runtime) RequestArtifactRevision(item ArtifactItem, instruction string) error {
	inst := strings.TrimSpace(instruction)
	if inst == "" {
		return fmt.Errorf("修改意见不能为空")
	}
	// Automatically learn reusable quality preferences from the user's revision feedback (RSI implicit learning)
	_ = r.ObserveImplicitFeedback("artifact_revision", item.Project, item.Source, inst)

	r.mu.RLock()
	r.reloadLocked()
	router := r.state.Router
	r.mu.RUnlock()
	if r.rex == nil || router.RexBlock == "" {
		return fmt.Errorf("未找到运行中的 Chief Bot 总控窗格")
	}
	msg := fmt.Sprintf("[产物库改稿指令] 用户在中控室产物库选中了「%s」（来源 %s，路径：%s），要求修改：%s。请立刻安排对应助手修改并在完成后回报最新打开链接。",
		item.Title, item.Source, item.Target, inst)
	return r.rex.SendText(router.RexSession, router.RexBlock, msg)
}

// ConvertArtifactToOpenArtifacts asks Chief Bot to convert an existing static report/HTML/data
// artifact into an editable, commentable Open Artifacts interactive piece.
func (r *Runtime) ConvertArtifactToOpenArtifacts(item ArtifactItem) error {
	r.mu.RLock()
	r.reloadLocked()
	router := r.state.Router
	r.mu.RUnlock()
	if r.rex == nil || router.RexBlock == "" {
		return fmt.Errorf("未找到运行中的 Chief Bot 总控窗格")
	}
	msg := fmt.Sprintf("[产物库升级 · Open Artifacts] 用户希望把历史产物「%s」（路径：%s，项目：%s）升级为可在线编辑、圈点评论并可导出的 Open Artifacts 交互作品（按内容选最合适的 slides/data/docs/design/whiteboard 类型）。请立刻派后台助手用 open-artifacts 技能生成并在汇报中附带 open-artifacts:// 打开地址。",
		item.Title, item.Target, item.Project)
	return r.rex.SendText(router.RexSession, router.RexBlock, msg)
}

// RetryWorker re-dispatches an archived/failed Worker with its original parameters
// (optionally overriding the CLI agent, e.g., switching from codex to agy).
func (r *Runtime) RetryWorker(workerRef, overrideAgent string) (WorkerTask, error) {
	ref := strings.TrimSpace(workerRef)
	r.mu.Lock()
	r.reloadLocked()
	var orig *WorkerTask
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.ID == ref || strings.EqualFold(w.Codename, ref) {
			cp := *w
			orig = &cp
			break
		}
	}
	r.mu.Unlock()
	if orig == nil {
		return WorkerTask{}, fmt.Errorf("未找到历史助手：%s", ref)
	}
	ag := strings.ToLower(strings.TrimSpace(overrideAgent))
	if ag == "" {
		ag = orig.Agent
	}
	return r.DispatchWorker(DispatchRequest{
		Role:    orig.Role,
		Agent:   ag,
		Project: orig.Project,
		Task:    orig.Task,
		Cwd:     orig.Cwd,
	})
}

// ResolveDecision sends the user's decision from the Control Room Decision Inbox
// directly to the waiting Worker, clears its pending flag, and notifies Router.
func (r *Runtime) ResolveDecision(workerRef, decisionText string) error {
	decisionText = strings.TrimSpace(decisionText)
	if decisionText == "" {
		return fmt.Errorf("决策内容不能为空")
	}
	r.mu.Lock()
	r.reloadLocked()
	idx := -1
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.ID == workerRef || strings.EqualFold(w.Codename, workerRef) {
			idx = i
			break
		}
	}
	if idx < 0 {
		r.mu.Unlock()
		return fmt.Errorf("未找到对应助手：%s", workerRef)
	}
	w := &r.state.Workers[idx]
	w.DecisionNeeded = ""
	if w.Status == WorkerWaiting {
		w.Status = WorkerRunning
	}
	w.UpdatedAt = time.Now()
	wkCopy := *w
	routerInfo := r.state.Router
	r.state.Events = append(r.state.Events, BusEvent{
		ID:       newID("ev"),
		Time:     time.Now(),
		WorkerID: w.ID,
		Codename: w.Codename,
		Kind:     EventProgress,
		Summary:  fmt.Sprintf("老板已在中控室拍板：%s", decisionText),
	})
	r.saveLocked()
	r.mu.Unlock()

	if wkCopy.Project != "" {
		_, _ = r.UpdateProjectMemory(MemoryUpdate{
			Project:   wkCopy.Project,
			Decisions: []string{fmt.Sprintf("[%s] %s", wkCopy.Codename, decisionText)},
			Source:    "control-room",
		})
	}
	// Automatically learn reusable policy/constraint signals from the user's decision text
	_ = r.ObserveImplicitFeedback("decision_resolution", wkCopy.Project, wkCopy.Codename, decisionText)

	if r.rex != nil && wkCopy.RexBlock != "" {
		_ = r.rex.SendText(wkCopy.RexSession, wkCopy.RexBlock, fmt.Sprintf("[老板拍板] %s。请直接按此继续执行。", decisionText))
	}
	if r.rex != nil && routerInfo.RexBlock != "" {
		_ = r.rex.SendText(routerInfo.RexSession, routerInfo.RexBlock, fmt.Sprintf("[中控室已拍板] 老板已直接答复 %s（%s）：%s（已自动转达给助手继续执行，你知晓即可无需重复转告）。", wkCopy.Codename, wkCopy.Role, decisionText))
	}
	return nil
}

// BuildAnchorSummary generates a concise, high-density live-state + persistent master-memory
// anchor injected into Router right after /compact so the Router never loses track of
// long-running project goals, user decisions, hard constraints, active threads, or artifacts.
func (r *Runtime) BuildAnchorSummary() string {
	r.mu.Lock()
	r.reloadLocked()
	workers := append([]WorkerTask(nil), r.state.Workers...)
	var active, waiting, queued, done []WorkerTask
	for _, w := range workers {
		switch w.Status {
		case WorkerRunning, WorkerSpawning:
			active = append(active, w)
		case WorkerWaiting:
			waiting = append(waiting, w)
		case WorkerQueued:
			queued = append(queued, w)
		case WorkerDone:
			done = append(done, w)
		}
	}
	activeProj := inferActiveProjectFromWorkers(workers)
	var pm ProjectMemory
	var mdPath string
	if activeProj != "" {
		pm = r.loadProjectMemoryLocked(activeProj)
		_, mdPath = r.ProjectMemoryPaths(activeProj)
	}
	r.mu.Unlock()

	hasMem := pm.Goal != "" || pm.CurrentPhase != "" || len(pm.Decisions) > 0 || len(pm.Constraints) > 0 || len(pm.OpenTodos) > 0
	if len(active) == 0 && len(waiting) == 0 && len(queued) == 0 && len(done) == 0 && !hasMem {
		return ""
	}

	var parts []string
	if activeProj != "" {
		hdr := "当前主项目：" + activeProj
		if pm.CurrentPhase != "" {
			hdr += "（阶段：" + pm.CurrentPhase + "）"
		}
		if pm.Goal != "" {
			hdr += "；总目标：" + pm.Goal
		}
		parts = append(parts, hdr)
	}
	if len(pm.Decisions) > 0 {
		start := len(pm.Decisions) - 6
		if start < 0 {
			start = 0
		}
		var ds []string
		for i := start; i < len(pm.Decisions); i++ {
			ds = append(ds, pm.Decisions[i].Text)
		}
		parts = append(parts, "已拍板核心决策："+strings.Join(ds, "；"))
	}
	if len(pm.Constraints) > 0 {
		start := len(pm.Constraints) - 5
		if start < 0 {
			start = 0
		}
		var cs []string
		for i := start; i < len(pm.Constraints); i++ {
			cs = append(cs, pm.Constraints[i].Text)
		}
		parts = append(parts, "硬约束红线："+strings.Join(cs, "；"))
	}
	led := r.LoadFlywheel()
	var activeRules []string
	for _, rl := range led.Rules {
		if !rl.Enabled || rl.AutoFolded || rl.Kind == "auto_approve" {
			continue
		}
		if rl.Scope == "global" || (activeProj != "" && strings.EqualFold(rl.Project, activeProj)) {
			activeRules = append(activeRules, rl.RuleText)
			if len(activeRules) >= 4 {
				break
			}
		}
	}
	if len(activeRules) > 0 {
		parts = append(parts, "自进化必守准则："+strings.Join(activeRules, "；"))
	}
	if len(active) > 0 {
		var ns []string
		for _, w := range active {
			ns = append(ns, fmt.Sprintf("%s %s(%s)", w.Codename, w.Role, w.Project))
		}
		parts = append(parts, "运行中："+strings.Join(ns, "、"))
	}
	if len(waiting) > 0 {
		var ns []string
		for _, w := range waiting {
			ns = append(ns, fmt.Sprintf("%s %s(%s)", w.Codename, w.Role, w.DecisionNeeded))
		}
		parts = append(parts, "待拍板："+strings.Join(ns, "；"))
	}
	if len(queued) > 0 {
		var ns []string
		for _, w := range queued {
			ns = append(ns, fmt.Sprintf("%s %s", w.Codename, w.Role))
		}
		parts = append(parts, fmt.Sprintf("流水线排队(%d)：%s", len(queued), strings.Join(ns, "、")))
	}
	if len(done) > 0 {
		start := len(done) - 3
		if start < 0 {
			start = 0
		}
		var ns []string
		for i := len(done) - 1; i >= start; i-- {
			w := done[i]
			arts := WorkerArtifacts(w)
			extra := ""
			if len(arts) > 0 {
				extra = " -> " + arts[0]
			}
			ns = append(ns, fmt.Sprintf("%s %s%s", w.Codename, w.Role, extra))
		}
		parts = append(parts, "最近完成："+strings.Join(ns, "；"))
	}
	if len(pm.OpenTodos) > 0 {
		start := len(pm.OpenTodos) - 4
		if start < 0 {
			start = 0
		}
		var ts []string
		for i := start; i < len(pm.OpenTodos); i++ {
			ts = append(ts, pm.OpenTodos[i].Text)
		}
		parts = append(parts, "未决待办："+strings.Join(ts, "；"))
	}
	if mdPath != "" {
		if _, err := os.Stat(mdPath); err == nil {
			parts = append(parts, "完整主记忆文件："+mdPath)
		}
	}
	return "[项目主记忆恢复] 刚刚已完成安全压缩，以下是持久化项目主记忆与实时账本（如需查完整历史决策与产出请直接读完整主记忆文件；无需回复，记住即可）：" + strings.Join(parts, " | ")
}

// BuildCompactRouterAnchor returns a single-line (<130 chars) non-intrusive pointer for post-/compact
// terminal injection so the user's chat window is NEVER flooded by a 35-line wall of project recap text.
// All full decisions, active flywheel rules, and worker history are already persisted on disk in mdPath.
func (r *Runtime) BuildCompactRouterAnchor() string {
	r.SyncProjectMemories()
	r.mu.RLock()
	r.reloadLocked()
	workers := append([]WorkerTask(nil), r.state.Workers...)
	r.mu.RUnlock()

	var activeNames []string
	waitCnt, queueCnt := 0, 0
	for _, w := range workers {
		switch w.Status {
		case WorkerRunning, WorkerSpawning:
			if w.RexBlock != "" {
				activeNames = append(activeNames, w.Codename)
			}
		case WorkerWaiting:
			if w.RexBlock != "" {
				waitCnt++
			}
		case WorkerQueued:
			queueCnt++
		}
	}
	proj := inferActiveProjectFromWorkers(workers)
	if proj == "" && len(activeNames) == 0 && waitCnt == 0 && queueCnt == 0 {
		return ""
	}
	var mdPath string
	if proj != "" {
		_, mdPath = r.ProjectMemoryPaths(proj)
	}
	runTxt := "空闲"
	if len(activeNames) > 0 {
		runTxt = "在跑 " + strings.Join(activeNames, "/")
	}
	extra := ""
	if waitCnt > 0 {
		extra += fmt.Sprintf(" · 待定 %d", waitCnt)
	}
	if queueCnt > 0 {
		extra += fmt.Sprintf(" · 排队 %d", queueCnt)
	}
	led := r.LoadFlywheel()
	enabledRules := 0
	for _, rl := range led.Rules {
		if rl.Enabled && !rl.AutoFolded {
			enabledRules++
		}
	}
	if mdPath != "" {
		dispPath := mdPath
		if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(dispPath, home) {
			dispPath = "~" + strings.TrimPrefix(dispPath, home)
		} else if len(dispPath) > 56 {
			dispPath = "…/" + filepath.Base(dispPath)
		}
		return fmt.Sprintf("[记忆已就绪 · %s] %s%s · %d 条准则与主记忆见 %s（按需查阅，勿长篇回复）",
			proj, runTxt, extra, enabledRules, dispPath)
	}
	return fmt.Sprintf("[记忆已就绪] %s%s · %d 条自进化准则生效中（本条勿长篇回复）", runTxt, extra, enabledRules)
}
