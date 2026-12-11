package superagent

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/canvas"
	"github.com/nuts-and-bytes/rex-harness/internal/rexctl"
)

type Runtime struct {
	mu                    sync.RWMutex
	path                  string
	runsDirOverride       string
	memoryDirOverride     string
	rex                   *rexctl.Controller
	canvas                *canvas.Engine
	state                 State
	skipExternalNotify    bool
	nextWorkerScreenCheck time.Time
	workerApprovals       workerApprovals
	workerPaneMisses      map[string]workerPaneMiss
	workerIdleSince       map[string]time.Time
	workerIdleNudged      map[string]bool
	codexIdleTurns        map[string]codexIdleTurn
	workerLastPulseAt     map[string]time.Time
	workerLastPulseText   map[string]string
	lastSwarmStallAlertAt time.Time
	enforceGateInTest     bool
}

func DefaultPath() string {
	return filepath.Join(ActiveStateDir(), "superagent.json")
}

func NewRuntime(rex *rexctl.Controller, eng *canvas.Engine) *Runtime {
	r := &Runtime{
		path:   DefaultPath(),
		rex:    rex,
		canvas: eng,
	}
	r.load()
	return r
}

func newID(prefix string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

func (r *Runtime) load() {
	data, err := os.ReadFile(r.path)
	if err == nil {
		var st State
		if json.Unmarshal(data, &st) == nil {
			r.state = st
			return
		}
	}
	r.state = State{Version: 1}
}

func (r *Runtime) reloadLocked() {
	if data, err := os.ReadFile(r.path); err == nil {
		var st State
		if json.Unmarshal(data, &st) == nil && (st.Revision > r.state.Revision || st.Updated.After(r.state.Updated)) {
			r.state = st
		}
	}
}

func (r *Runtime) saveLocked() error {
	err := withFileLock(r.stateLockPath(), func() error {
		var disk State
		if data, err := os.ReadFile(r.path); err == nil && json.Unmarshal(data, &disk) == nil {
			if disk.RunID == r.state.RunID {
				r.state.Events = mergeCompletionEvents(r.state.Events, disk.Events, disk.Revision > r.state.Revision)
				if disk.LastHeartbeatAt.After(r.state.LastHeartbeatAt) {
					r.state.LastHeartbeatAt = disk.LastHeartbeatAt
				}
			}
			r.state.Revision = max(r.state.Revision, disk.Revision)
		}
		r.state.Updated = time.Now()
		r.state.Revision++
		r.state.Events = retainCompletionEvents(r.state.Events, 80)
		data, err := json.MarshalIndent(r.state, "", "  ")
		if err != nil {
			return err
		}
		return atomicWriteFile(r.path, data, 0o644)
	})
	if err != nil {
		r.load()
		return err
	}
	r.syncCurrentRunLocked()
	return nil
}

func (r *Runtime) Snapshot() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	return r.state
}

// SyncCanvasFromState reconciles the Control Room canvas directly from authoritative
// superagent.json state (Router + active Workers), preventing stale/empty canvas.json
// while guaranteeing unrelated history chats never appear.
func (r *Runtime) SyncCanvasFromState(st State) {
	if r.canvas == nil {
		return
	}
	if st.Router.RexBlock != "" {
		ag := st.Router.Agent
		if ag == "" {
			ag = "agy"
		}
		r.canvas.RegisterOrUpdate(canvas.BotNode{
			Role:        canvas.RoleChief,
			Codename:    "#00",
			Name:        "总控助手",
			Agent:       ag,
			Project:     "全局路由总控",
			LoopGoal:    "唯一对话入口：不亲自干重活，负责拆解派发隔离助手并汇总决策项",
			LoopTrigger: "常驻路由",
			Stage:       "执行交付",
			RexSession:  st.Router.RexSession,
			RexBlock:    st.Router.RexBlock,
			Status:      canvas.StatusIdle,
		})
	}
	for _, w := range st.Workers {
		if w.Status == WorkerDone || w.Status == WorkerFailed {
			if w.RexBlock != "" {
				_ = r.canvas.CloseNodeByBlock(w.RexBlock)
			}
			r.canvas.CloseNodeByCodename(w.Codename)
			continue
		}
		if (w.Status == WorkerRunning || w.Status == WorkerWaiting) && w.RexBlock != "" {
			cs := canvas.StatusRunning
			if w.Status == WorkerWaiting {
				cs = canvas.StatusWaiting
			}
			r.canvas.RegisterOrUpdate(canvas.BotNode{
				Role:        canvas.RoleWorker,
				Codename:    w.Codename,
				Name:        w.Role,
				Agent:       w.Agent,
				Project:     w.Project,
				LoopGoal:    w.Task,
				LoopTrigger: "Router 派发",
				Stage:       w.Stage,
				Cwd:         w.Cwd,
				RexSession:  w.RexSession,
				RexBlock:    w.RexBlock,
				Status:      cs,
			})
		}
	}
}

// MarkWorkerClosed marks a worker as done/closed when the user closes its pane from the Control Room.
func (r *Runtime) MarkWorkerClosed(codename, blockID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	now := time.Now()
	changed := false
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if (codename != "" && strings.EqualFold(w.Codename, codename)) || (blockID != "" && w.RexBlock == blockID) {
			w.Status = WorkerDone
			w.RexBlock = ""
			w.UpdatedAt = now
			changed = true
		}
	}
	if changed {
		r.saveLocked()
	}
}

// RegisterRouter binds the active Super-Agent Router Rex pane and registers CHIEF-01 in Control Room.
// When starting a brand-new `rex-super` session, it archives the previous run and opens a fresh RunID.
func (r *Runtime) RegisterRouter(agent, sessID, blockID string) RouterInfo {
	r.mu.Lock()
	r.reloadLocked()
	if agent == "" {
		agent = "agy"
	}
	now := time.Now()
	isNewSession := sessID != "" && r.state.Router.RexSession != "" && sessID != r.state.Router.RexSession
	if isNewSession {
		if len(r.state.Workers) > 0 {
			r.syncCurrentRunLocked()
			r.state.Workers = nil
			r.state.PeerLinks = nil
			r.state.Events = nil
			r.state.RunID = now.Format("2006-01-02-150405")
		} else if r.state.RunID == "" {
			r.state.RunID = now.Format("2006-01-02-150405")
		}
	} else if r.state.RunID == "" {
		r.state.RunID = now.Format("2006-01-02-150405")
	}
	r.state.Router = RouterInfo{
		Agent:      agent,
		RexSession: sessID,
		RexBlock:   blockID,
		StartedAt:  now,
	}
	r.saveLocked()
	info := r.state.Router
	r.mu.Unlock()

	if r.canvas != nil {
		r.canvas.RegisterOrUpdate(canvas.BotNode{
			Role:        canvas.RoleChief,
			Codename:    "#00",
			Name:        "总控助手",
			Agent:       agent,
			Project:     "全局路由总控",
			LoopGoal:    "唯一对话入口：不亲自干重活，负责拆解派发隔离助手并汇总决策项",
			LoopTrigger: "常驻路由",
			Stage:       "执行交付",
			Skills:      []string{"rex", "super-agent"},
			RexSession:  sessID,
			RexBlock:    blockID,
			Status:      canvas.StatusIdle,
		})
	}
	return info
}

type DispatchRequest struct {
	Codename  string   `json:"codename"`
	Role      string   `json:"role"`
	Agent     string   `json:"agent"` // codex | agy | grok
	Project   string   `json:"project"`
	Task      string   `json:"task"`
	Cwd       string   `json:"cwd"`
	PeerWith  string   `json:"peer_with,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
	Worktree  bool     `json:"worktree,omitempty"`
	Profile   string   `json:"profile,omitempty"`
	VerifyCmd string   `json:"verify_cmd,omitempty"`
	TaskID    string   `json:"task_id,omitempty"`
}

func (r *Runtime) countActiveWorkersLocked(live map[string]string) (total int, agyCnt int) {
	for _, ew := range r.state.Workers {
		active := false
		if ew.Status == WorkerSpawning {
			active = true
		} else if (ew.Status == WorkerRunning || ew.Status == WorkerWaiting) && ew.RexBlock != "" {
			if live == nil || workerInLaunchGrace(ew, time.Now()) {
				active = true
			} else if _, alive := live[ew.RexBlock]; alive {
				active = true
			}
		}
		if active {
			total++
			if strings.EqualFold(ew.Agent, "agy") {
				agyCnt++
			}
		}
	}
	return total, agyCnt
}

func canLaunchAgent(agent string, total, agyCnt int) (bool, string) {
	if total >= MaxActiveWorkers {
		return false, fmt.Sprintf("当前 %d/%d 并行槽已满，空出槽位后将自动启动", total, MaxActiveWorkers)
	}
	if strings.EqualFold(agent, "agy") && agyCnt >= MaxActiveAgyWorkers {
		return false, fmt.Sprintf("当前重型 AGY 槽位 %d/%d 已满（轻量 Codex/Grok 仍可继续并行），空出后将自动启动", agyCnt, MaxActiveAgyWorkers)
	}
	return true, ""
}

func normalizeDeps(raw []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range raw {
		for _, part := range strings.Split(s, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			key := strings.ToLower(p)
			if !seen[key] {
				seen[key] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// evaluateDependenciesLocked checks whether all dependency codenames/IDs are WorkerDone.
// Returns (ready, failedDeps, upstreamSummaryContext).
func (r *Runtime) evaluateDependenciesLocked(deps []string) (bool, []string, string) {
	if len(deps) == 0 {
		return true, nil, ""
	}
	ready := true
	var failedDeps []string
	var summaries []string
	for _, dep := range deps {
		var matched *WorkerTask
		for i := range r.state.Workers {
			w := &r.state.Workers[i]
			if w.ID == dep || strings.EqualFold(w.Codename, dep) {
				matched = w
				break
			}
		}
		if matched == nil {
			ready = false
			continue
		}
		switch matched.Status {
		case WorkerDone:
			sum := strings.TrimSpace(matched.Summary)
			if sum != "" {
				summaries = append(summaries, fmt.Sprintf("[%s %s] %s", matched.Codename, matched.Role, sum))
			}
		case WorkerFailed:
			failedDeps = append(failedDeps, matched.Codename)
			ready = false
		default:
			ready = false
		}
	}
	if len(failedDeps) > 0 {
		return false, failedDeps, ""
	}
	return ready, nil, strings.Join(summaries, "；")
}

// DispatchWorker spawns an isolated Worker pane in Rex when a concurrency slot is free and
// dependencies are met. If all 3 slots are busy or any `--after` dependency is not done yet,
// it seamlessly queues the task (`WorkerQueued`) so the background supervisor auto-dispatches
// it as soon as a slot frees up and upstream finishes!
func (r *Runtime) DispatchWorker(req DispatchRequest) (WorkerTask, error) {
	home, _ := os.UserHomeDir()
	cwd := strings.TrimSpace(req.Cwd)
	if cwd == "" || cwd == "~" {
		cwd = home
	} else if strings.HasPrefix(cwd, "~/") {
		cwd = filepath.Join(home, cwd[2:])
	}

	// Apply reusable Agent Profile defaults (Agent × Runtime × Run decoupling)
	profileName := strings.TrimSpace(req.Profile)
	verifyCmd := strings.TrimSpace(req.VerifyCmd)
	taskBody := strings.TrimSpace(req.Task)
	if profileName != "" {
		if prof, ok := ResolveAgentProfile(profileName); ok {
			if strings.TrimSpace(req.Agent) == "" || strings.EqualFold(req.Agent, "codex") {
				if prof.Agent != "" {
					req.Agent = prof.Agent
				}
			}
			if strings.TrimSpace(req.Role) == "" || req.Role == "执行专员" {
				if prof.Role != "" {
					req.Role = prof.Role
				}
			}
			if !req.Worktree && prof.Worktree {
				req.Worktree = true
			}
			if verifyCmd == "" && prof.VerifyCmd != "" {
				verifyCmd = prof.VerifyCmd
			}
			if prof.SystemPrompt != "" {
				taskBody = fmt.Sprintf("【角色模板 %s】%s\n%s", prof.Name, prof.SystemPrompt, taskBody)
			}
		}
	}

	ag := strings.ToLower(strings.TrimSpace(req.Agent))
	if ag != "codex" && ag != "agy" && ag != "grok" && ag != "claude" {
		ag = "codex"
	}

	deps := normalizeDeps(req.DependsOn)

	var live map[string]string
	if r.rex != nil {
		live = r.rex.LiveBlockMap()
	}

	now := time.Now()
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = "执行助手"
	}
	proj := strings.TrimSpace(req.Project)
	if proj == "" {
		proj = "通用任务"
	}

	r.mu.Lock()
	r.reloadLocked()
	activeCnt, agyCnt := r.countActiveWorkersLocked(live)
	depsReady, failedDeps, depContext := r.evaluateDependenciesLocked(deps)
	if len(failedDeps) > 0 {
		r.mu.Unlock()
		return WorkerTask{}, fmt.Errorf("前置依赖 %s 已失败，无法派发该任务", strings.Join(failedDeps, "、"))
	}

	seq := len(r.state.Workers) + 1
	codename := fmt.Sprintf("#%02d", seq)
	w := WorkerTask{
		ID:        newID("wk"),
		Codename:  codename,
		Role:      role,
		Agent:     ag,
		Project:   proj,
		Task:      taskBody,
		Cwd:       cwd,
		PeerWith:  strings.TrimSpace(req.PeerWith),
		DependsOn: deps,
		Worktree:  req.Worktree,
		Profile:   profileName,
		VerifyCmd: verifyCmd,
		TaskID:    strings.TrimSpace(req.TaskID),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if w.TaskID != "" {
		_, _ = r.UpdateTaskStatus(w.TaskID, "in_progress", w.Codename, "")
	}

	// Seamless pipeline queueing when tiered concurrency cap is full or waiting on dependencies
	canLaunch, capReason := canLaunchAgent(ag, activeCnt, agyCnt)
	rexUnavailable := r.rex != nil && live == nil
	if !canLaunch || !depsReady || rexUnavailable {
		w.Status = WorkerQueued
		reason := capReason
		if !depsReady {
			w.Stage = fmt.Sprintf("等待 %s", strings.Join(deps, ","))
			reason = fmt.Sprintf("等待前置 %s 完成后自动启动", strings.Join(deps, "、"))
		} else if rexUnavailable {
			w.Stage = "等待 Rex 连接恢复"
			reason = "暂时连不上 Rex，连接恢复后自动启动"
		} else {
			w.Stage = "排队等待"
		}
		r.state.Workers = append(r.state.Workers, w)
		r.state.Events = append(r.state.Events, BusEvent{
			ID:       newID("ev"),
			Time:     now,
			WorkerID: w.ID,
			Codename: w.Codename,
			Kind:     EventQueued,
			Summary:  fmt.Sprintf("已排入流水线 [%s] %s (%s)：%s", w.Codename, w.Role, strings.ToUpper(w.Agent), reason),
		})
		r.saveLocked()
		r.mu.Unlock()
		return w, nil
	}

	// Reserve slot immediately as WorkerSpawning before unlocking to prevent races
	w.Status = WorkerSpawning
	w.Stage = "正在拉起"
	r.state.Workers = append(r.state.Workers, w)
	r.saveLocked()
	r.mu.Unlock()

	return r.launchReservedWorker(w, depContext, false)
}

// launchReservedWorker spawns the Rex pane for a WorkerTask already stored in r.state.Workers
// (in WorkerSpawning state), updates its state to WorkerRunning, registers it on the canvas,
// and synchronously injects its system brief (plus any upstream dependency handoff context).
func (r *Runtime) launchReservedWorker(w WorkerTask, depContext string, fromQueue bool) (WorkerTask, error) {
	home, _ := os.UserHomeDir()
	binPath := filepath.Join(home, ".local", "bin", w.Agent)
	if _, err := os.Stat(binPath); err != nil {
		binPath = w.Agent
	}
	spawnCmd := []string{binPath}
	switch w.Agent {
	case "codex":
		spawnCmd = buildLeanCodexArgs(binPath, w.Role, w.Task)
	case "agy":
		spawnCmd = []string{binPath, "--mode", "accept-edits"}
	}

	// Optional Swarm-style isolated git worktree so multiple coding Workers edit the same repo conflict-free.
	launchCwd := w.Cwd
	if w.WorktreePath != "" {
		launchCwd = w.WorktreePath
	} else if w.Worktree {
		if wtPath, wtBranch, wtErr := PrepareWorkerWorktree(w.Cwd, w.Codename); wtErr == nil && wtPath != "" {
			launchCwd = wtPath
			w.Cwd = wtPath
			w.WorktreePath = wtPath
			w.WorktreeBranch = wtBranch
		}
	}

	targetSession := ActiveWorkersSessionLabel()
	if ActiveWorkspaceDir() != "" && strings.TrimSpace(r.state.Router.RexSession) != "" {
		targetSession = strings.TrimSpace(r.state.Router.RexSession)
	}
	sessID, blockID, err := r.rex.OpenInNamedSession(targetSession, launchCwd, spawnCmd)
	if err != nil {
		// Only retry failures known to have happened before Rex could create the pane.
		retry := errors.Is(err, rexctl.ErrRexUnavailable)
		r.mu.Lock()
		r.reloadLocked()
		for i := range r.state.Workers {
			worker := &r.state.Workers[i]
			if worker.ID != w.ID || worker.Status != WorkerSpawning {
				continue
			}
			worker.Cwd = w.Cwd
			worker.WorktreePath = w.WorktreePath
			worker.WorktreeBranch = w.WorktreeBranch
			worker.UpdatedAt = time.Now()
			if retry {
				worker.Status = WorkerQueued
				worker.Stage = "等待 Rex 连接恢复"
				worker.SpawnRetryAt = worker.UpdatedAt.Add(SupervisorTickEvery)
			} else {
				worker.Status = WorkerFailed
				worker.Stage = "启动窗口失败"
				worker.Summary = fmt.Sprintf("启动窗口失败：%v", err)
			}
			w = *worker
			break
		}
		r.saveLocked()
		r.mu.Unlock()
		if retry {
			fmt.Fprintf(os.Stderr, "派发 %s 暂缓，将自动重试：%v\n", w.Codename, err)
			return w, nil
		}
		return WorkerTask{}, fmt.Errorf("spawn worker in rex: %w", err)
	}

	now := time.Now()
	w.RexSession = sessID
	w.RexBlock = blockID
	w.RexStartedAt = now
	w.Status = WorkerRunning
	w.Stage = "接单规划"
	w.UpdatedAt = now

	r.mu.Lock()
	r.reloadLocked()
	for i := range r.state.Workers {
		if r.state.Workers[i].ID == w.ID {
			r.state.Workers[i].RexSession = sessID
			r.state.Workers[i].RexBlock = blockID
			r.state.Workers[i].RexStartedAt = now
			r.state.Workers[i].Cwd = w.Cwd
			r.state.Workers[i].WorktreePath = w.WorktreePath
			r.state.Workers[i].WorktreeBranch = w.WorktreeBranch
			r.state.Workers[i].Status = WorkerRunning
			r.state.Workers[i].Stage = "接单规划"
			r.state.Workers[i].UpdatedAt = now
			break
		}
	}
	if w.PeerWith != "" {
		for i := range r.state.Workers {
			if strings.EqualFold(r.state.Workers[i].Codename, w.PeerWith) || r.state.Workers[i].ID == w.PeerWith {
				r.state.Workers[i].PeerWith = w.Codename
				w.PeerWith = r.state.Workers[i].Codename
				for j := range r.state.Workers {
					if r.state.Workers[j].ID == w.ID {
						r.state.Workers[j].PeerWith = w.PeerWith
						break
					}
				}
				break
			}
		}
		r.ensurePeerLinkLocked(w.Codename, w.PeerWith, now)
	}
	evSum := fmt.Sprintf("已派发 [%s] %s (%s)：%s", w.Codename, w.Role, strings.ToUpper(w.Agent), w.Task)
	if fromQueue {
		evSum = fmt.Sprintf("流水线自动补位：[%s] %s (%s) 已出队启动", w.Codename, w.Role, strings.ToUpper(w.Agent))
	}
	r.state.Events = append(r.state.Events, BusEvent{
		ID:       newID("ev"),
		Time:     now,
		WorkerID: w.ID,
		Codename: w.Codename,
		Kind:     EventSpawned,
		Summary:  evSum,
	})
	r.saveLocked()
	r.mu.Unlock()

	if r.canvas != nil {
		r.canvas.RegisterOrUpdate(canvas.BotNode{
			Role:        canvas.RoleWorker,
			Codename:    w.Codename,
			Name:        w.Role,
			Agent:       w.Agent,
			Project:     w.Project,
			LoopGoal:    w.Task,
			LoopTrigger: "Router 派发",
			Stage:       "接单规划",
			Cwd:         w.Cwd,
			RexSession:  w.RexSession,
			RexBlock:    w.RexBlock,
			Status:      canvas.StatusRunning,
		})
	}

	r.rex.WaitUntilReady(w.RexSession, w.RexBlock, w.Agent, 15*time.Second)
	peerHint := ""
	if w.PeerWith != "" {
		peerHint = fmt.Sprintf(" 7. 你和搭档 %s 结对商量（最多来回 %d 轮），需要对齐时运行：rex-hub sa peer --from %s --to %s --message \"大白话沟通内容\"。",
			w.PeerWith, MaxPeerRounds, w.Codename, w.PeerWith)
	}
	upstreamHint := ""
	if strings.TrimSpace(depContext) != "" {
		upstreamHint = fmt.Sprintf(" 上游前置助手已完成并交接给你，关键结论：%s。", strings.TrimSpace(depContext))
	}
	worktreeHint := ""
	if w.WorktreeBranch != "" {
		worktreeHint = fmt.Sprintf(" 你已运行在独立 git worktree（目录 %s，分支 %s），可放心并行改代码并提交 commit，不会与队友冲突；收尾汇报时务必写明分支名和改动文件。", w.WorktreePath, w.WorktreeBranch)
	}
	evolutionHint, injectedRuleIDs := r.PrepareDispatchEvolution(w)
	if len(injectedRuleIDs) > 0 {
		w.InjectedRuleIDs = injectedRuleIDs
		r.mu.Lock()
		r.reloadLocked()
		for i := range r.state.Workers {
			if r.state.Workers[i].ID == w.ID {
				r.state.Workers[i].InjectedRuleIDs = injectedRuleIDs
				break
			}
		}
		r.saveLocked()
		r.mu.Unlock()
	}
	brief := fmt.Sprintf(
		"你是独立执行任务的助手（代号：%s，角色：%s，Worker ID：%s，所属项目：%s）。"+
			" 你的唯一任务：%s。%s%s%s"+
			" 沟通与执行要求：1. 专注把事做完，零碎过程不要打扰老板；随时可用 rex-hub sa board --project %q 查看同项目队友的并行分工与已完成产物。"+
			" 2. 所有汇报摘要都必须像靠谱真人同事发微信/飞书一样说大白话，绝不堆技术术语、英文黑话或运维腔。"+
			" 3. 推进到关键一步时可轻量同步：rex-hub sa report --worker %s --kind progress --stage \"执行交付\" --summary \"一句大白话进展\"。"+
			" 4. 遇到必须由老板拿主意的事（权限/不可逆操作/方向二选一），立刻发消息并停下来等：rex-hub sa report --worker %s --kind decision_needed --summary \"用大白话说清要定什么、给出推荐选项\"。"+
			" 5. 交付前必须自验（快速省内存原则）：涉及可运行的网页/App/CLI/接口项目时，严禁口头宣称做好，必须像真实用户一样跑通验货并留证据——优先先跑零浏览器 HTTP/脚本快检（状态码/接口/断链）；需要浏览器渲染或截图验货时，严禁并发拉起多个 Chrome，强制单实例串行（Playwright 必须传 --workers=1，自定义脚本只开 1 个 headless browser 复用多个 page 顺序跑完并在 finally 关闭）。项目已有 verify-* 技能就直接执行；若是核心可运行项目且尚无验货套件，按 ~/.agents/skills/create-verification-skill/SKILL.md 建立并实跑一次后再交卷。"+
			" 6. 自验通过后务必发一条收尾消息：rex-hub sa report --worker %s --kind completed --summary \"结果/改动/验证证据 + 没做完或没把握(无则写无) + 需接手项(无则写无)\"（严禁报喜不报忧）。%s",
		w.Codename, w.Role, w.ID, w.Project, w.Task, upstreamHint, worktreeHint, evolutionHint, w.Project, w.ID, w.ID, w.ID, peerHint,
	)
	if w.Agent == "codex" {
		brief += " 任务确实已完成并验收通过时，最终答复请以「" + codexCompletionPrefix + "」开头，接着写结果和证据；收尾钩子会用这段话补送完工回执。"
	}
	_ = r.rex.SendText(w.RexSession, w.RexBlock, brief)

	// Proactive lookahead: warn Chief Bot if a single Worker was handed an oversized multi-track
	// serial bundle while parallel slots sit idle.
	r.mu.RLock()
	actNow, _ := r.countActiveWorkersLocked(r.rex.LiveBlockMap())
	routerSnap := r.state.Router
	r.mu.RUnlock()
	if advice := DetectOverscopedSerialTask(w, actNow); advice != "" && routerSnap.RexBlock != "" {
		_, _ = r.saveFlywheel(func(led *FlywheelLedger) error {
			led.Frictions = append(led.Frictions, FrictionRecord{
				ID:         newID("fric"),
				Time:       time.Now(),
				Project:    w.Project,
				WorkerCode: w.Codename,
				Kind:       "overscoped_serial",
				Detail:     advice,
				Action:     "已向总控发出并行拆分前瞻建议",
			})
			return nil
		})
		_ = r.tryDeliverToRouter(routerSnap, "[自进化并行前瞻建议] "+advice)
	}

	return w, nil
}

// ListQueuedWorkers returns all currently queued Workers in FIFO order.
func (r *Runtime) ListQueuedWorkers() []WorkerTask {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	var out []WorkerTask
	for _, w := range r.state.Workers {
		if w.Status == WorkerQueued {
			out = append(out, w)
		}
	}
	return out
}

// CancelQueuedWorker cancels a queued Worker by ID or codename so it will not be auto-dispatched.
func (r *Runtime) CancelQueuedWorker(workerRef string) (WorkerTask, error) {
	ref := strings.TrimSpace(workerRef)
	if ref == "" {
		return WorkerTask{}, fmt.Errorf("请指定要取消的排队助手编号或 ID")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.ID == ref || strings.EqualFold(w.Codename, ref) {
			if w.Status != WorkerQueued {
				return WorkerTask{}, fmt.Errorf("%s 当前状态为 %s，不是排队状态", w.Codename, w.Status)
			}
			now := time.Now()
			w.Status = WorkerFailed
			w.Stage = "已取消排队"
			w.Summary = "已手动取消排队"
			w.UpdatedAt = now
			r.state.Events = append(r.state.Events, BusEvent{
				ID:       newID("ev"),
				Time:     now,
				WorkerID: w.ID,
				Codename: w.Codename,
				Kind:     EventFailed,
				Summary:  fmt.Sprintf("已取消排队 [%s] %s", w.Codename, w.Role),
			})
			r.saveLocked()
			return *w, nil
		}
	}
	return WorkerTask{}, fmt.Errorf("未找到排队助手：%s", ref)
}

// ProcessQueue checks queued Workers in FIFO order:
//  1. Fails any queued task whose upstream dependency already failed (prevents deadlocks);
//  2. If a concurrency slot (< MaxActiveWorkers) is available, launches the next ready queued task
//     and passes upstream dependency summaries into its brief.
//
// Spaces launches out to avoid starting all Worker processes at once.
func (r *Runtime) ProcessQueue() int {
	if r.rex == nil {
		return 0
	}
	live, err := r.rex.InspectLiveBlocks()
	if err != nil {
		return 0
	}

	var tasks []queuedLaunch
	var failedNotes []string
	var router RouterInfo
	// The standalone supervisor and embedded callers may race to reserve the same
	// task. Hold a process-wide lock until the reservations reach the ledger.
	if err := withFileLock(r.stateLockPath()+".queue", func() error {
		tasks, failedNotes, router = r.reserveQueuedWorkers(live, time.Now())
		return nil
	}); err != nil {
		fmt.Fprintf(os.Stderr, "暂时无法预约流水线派发：%v\n", err)
		return 0
	}

	if len(failedNotes) > 0 && router.RexBlock != "" {
		msg := fmt.Sprintf("[流水线提醒] %s。", strings.Join(failedNotes, "；"))
		_ = r.rex.SendText(router.RexSession, router.RexBlock, msg)
	}
	launched := 0
	for i, launch := range tasks {
		if i > 0 {
			time.Sleep(800 * time.Millisecond)
		}
		if w, err := r.launchReservedWorker(launch.worker, launch.depContext, true); err == nil && w.Status == WorkerRunning {
			launched++
		}
	}
	return launched
}

type queuedLaunch struct {
	worker     WorkerTask
	depContext string
}

func (r *Runtime) reserveQueuedWorkers(live map[string]string, now time.Time) ([]queuedLaunch, []string, RouterInfo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadLocked()

	// Step 1: Fail-fast any queued task whose upstream dependency already failed
	var failedNotes []string
	changed := false
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.Status != WorkerQueued || len(w.DependsOn) == 0 {
			continue
		}
		_, failedDeps, _ := r.evaluateDependenciesLocked(w.DependsOn)
		if len(failedDeps) > 0 {
			w.Status = WorkerFailed
			w.Stage = "依赖失败跳过"
			w.Summary = fmt.Sprintf("前置依赖 %s 已失败，自动取消排队", strings.Join(failedDeps, "、"))
			w.UpdatedAt = now
			r.state.Events = append(r.state.Events, BusEvent{
				ID:       newID("ev"),
				Time:     now,
				WorkerID: w.ID,
				Codename: w.Codename,
				Kind:     EventFailed,
				Summary:  fmt.Sprintf("[%s] %s：%s", w.Codename, w.Role, w.Summary),
			})
			failedNotes = append(failedNotes, fmt.Sprintf("%s（%s）因前置 %s 失败已跳过", w.Codename, w.Role, strings.Join(failedDeps, "、")))
			changed = true
		}
	}

	// Step 2: Count currently active workers (tiered: total <= 6, agy <= 2)
	activeCnt, agyCnt := r.countActiveWorkersLocked(live)

	var readyTasks []queuedLaunch
	for i := range r.state.Workers {
		if activeCnt >= MaxActiveWorkers {
			break
		}
		w := &r.state.Workers[i]
		if w.Status != WorkerQueued || now.Before(w.SpawnRetryAt) {
			continue
		}
		if ok, _ := canLaunchAgent(w.Agent, activeCnt, agyCnt); !ok {
			continue // Do not head-of-line block lightweight Codex/Grok behind a full AGY slot.
		}
		ready, _, depCtx := r.evaluateDependenciesLocked(w.DependsOn)
		if !ready {
			continue
		}
		w.Status = WorkerSpawning
		w.Stage = "正在出队拉起"
		w.UpdatedAt = now
		w.SpawnRetryAt = time.Time{}
		readyTasks = append(readyTasks, queuedLaunch{worker: *w, depContext: depCtx})
		activeCnt++
		if strings.EqualFold(w.Agent, "agy") {
			agyCnt++
		}
		changed = true
	}

	if changed {
		r.saveLocked()
	}
	return readyTasks, failedNotes, r.state.Router
}

type ReportRequest struct {
	WorkerID   string    `json:"worker_id"`
	Kind       EventKind `json:"kind"` // progress | decision_needed | completed | failed
	Stage      string    `json:"stage,omitempty"`
	Skills     []string  `json:"skills,omitempty"`
	Summary    string    `json:"summary"`
	Artifacts  []string  `json:"artifacts,omitempty"`
	SkipVerify bool      `json:"skip_verify,omitempty"`
}

// ReportEvent processes a Worker event, updates Control Room, and wakes up the Router pane
// for high-signal events (decision_needed / completed / failed / watchdog_alert).
func (r *Runtime) ReportEvent(req ReportRequest) (BusEvent, error) {
	return r.reportEvent(req, "")
}

func (r *Runtime) reportEvent(req ReportRequest, expectedRunningBlock string) (BusEvent, error) {
	r.mu.Lock()
	r.reloadLocked()
	idx := -1
	for i := range r.state.Workers {
		if r.state.Workers[i].ID == req.WorkerID || strings.EqualFold(r.state.Workers[i].Codename, req.WorkerID) {
			idx = i
			break
		}
	}
	if idx < 0 {
		r.mu.Unlock()
		return BusEvent{}, fmt.Errorf("worker not found: %s", req.WorkerID)
	}

	w := &r.state.Workers[idx]
	canReportForPane := w.Status == WorkerRunning || (req.Kind == EventWatchdogAlert && w.Status == WorkerWaiting)
	if expectedRunningBlock != "" && (!canReportForPane || w.RexBlock != expectedRunningBlock) {
		r.mu.Unlock()
		return BusEvent{}, nil
	}
	now := time.Now()
	w.UpdatedAt = now
	if req.Kind != EventWatchdogAlert {
		w.WatchdogWarned = false
	}
	if req.Stage != "" {
		w.Stage = req.Stage
	}
	if req.Summary != "" {
		w.Summary = req.Summary
	}
	if len(req.Artifacts) > 0 || req.Summary != "" {
		merged := append([]string(nil), w.Artifacts...)
		merged = append(merged, req.Artifacts...)
		merged = append(merged, ExtractArtifacts(req.Summary, w.Cwd)...)
		w.Artifacts = normalizeDeps(merged)
	}

	// Pre-Completion Hard Gate: before marking a Worker completed or waking 用户/Router,
	// deterministically verify required deliverables & rules, bouncing half-baked work back for self-repair!
	if req.Kind == EventCompleted && (r.rex != nil || r.enforceGateInTest) {
		wPreview := *w
		r.mu.Unlock()
		passed, bounceReason := r.ValidateCompletionGate(wPreview, req)
		if !passed {
			r.mu.Lock()
			r.reloadLocked()
			var bouncedSnap WorkerTask
			for i := range r.state.Workers {
				if r.state.Workers[i].ID == wPreview.ID {
					r.state.Workers[i].GateBounceCount++
					r.state.Workers[i].Status = WorkerRunning
					r.state.Workers[i].Stage = "门禁自修"
					r.state.Workers[i].UpdatedAt = time.Now()
					bouncedSnap = r.state.Workers[i]
					break
				}
			}
			bounceEv := BusEvent{
				ID:       newID("ev"),
				Time:     time.Now(),
				WorkerID: bouncedSnap.ID,
				Codename: bouncedSnap.Codename,
				Kind:     EventProgress,
				Summary:  fmt.Sprintf("交卷硬门禁打回自修（第 %d 次）：%s", bouncedSnap.GateBounceCount, bounceReason),
			}
			r.state.Events = append(r.state.Events, bounceEv)
			r.saveLocked()
			r.mu.Unlock()

			if r.rex != nil && bouncedSnap.RexBlock != "" {
				nudge := fmt.Sprintf("[交卷硬门禁打回自修] 你的完工汇报未通过自验硬门禁：%s。请立即修复并核实文件/服务真实可用后，再重新执行 rex-hub sa report --worker %s --kind completed --summary \"一句话结果与真实产物路径\"。",
					bounceReason, bouncedSnap.Codename)
				_ = r.rex.SendText(bouncedSnap.RexSession, bouncedSnap.RexBlock, nudge)
			}
			return bounceEv, nil
		}
		// Re-acquire lock to proceed with normal completion
		r.mu.Lock()
		r.reloadLocked()
		idx = -1
		for i := range r.state.Workers {
			if r.state.Workers[i].ID == wPreview.ID {
				idx = i
				break
			}
		}
		if idx < 0 {
			r.mu.Unlock()
			return BusEvent{}, fmt.Errorf("worker not found: %s", req.WorkerID)
		}
		w = &r.state.Workers[idx]
		if expectedRunningBlock != "" && (w.Status != WorkerRunning || w.RexBlock != expectedRunningBlock) {
			r.mu.Unlock()
			return BusEvent{}, nil
		}
		w.UpdatedAt = now
		w.WatchdogWarned = false
		if req.Stage != "" {
			w.Stage = req.Stage
		}
		if req.Summary != "" {
			w.Summary = req.Summary
		}
		if len(req.Artifacts) > 0 || req.Summary != "" {
			merged := append([]string(nil), w.Artifacts...)
			merged = append(merged, req.Artifacts...)
			merged = append(merged, ExtractArtifacts(req.Summary, w.Cwd)...)
			w.Artifacts = normalizeDeps(merged)
		}
	}

	var canvasStatus canvas.NodeStatus
	switch req.Kind {
	case EventDecisionNeeded:
		w.Status = WorkerWaiting
		w.DecisionNeeded = req.Summary
		canvasStatus = canvas.StatusWaiting
	case EventCompleted:
		w.Status = WorkerDone
		w.Stage = "验证收尾"
		w.DecisionNeeded = ""
		canvasStatus = canvas.StatusDone
		if w.TaskID != "" {
			_, _ = r.UpdateTaskStatus(w.TaskID, "verified", w.Codename, w.Summary)
		}
	case EventFailed:
		w.Status = WorkerFailed
		canvasStatus = canvas.StatusWaiting
	case EventWatchdogAlert:
		w.Status = WorkerFailed
		w.WatchdogWarned = true
		w.DecisionNeeded = ""
		w.LastPermPrompt = ""
		// A confirmed missing pane needs no close request. In particular, later
		// cleanup cannot close a pane using this stale binding.
		if expectedRunningBlock != "" {
			w.RexBlock = ""
			w.Stage = "窗格已退出"
		}
		canvasStatus = canvas.StatusWaiting
	default:
		w.Status = WorkerRunning
		canvasStatus = canvas.StatusRunning
	}

	ev := BusEvent{
		ID:       newID("ev"),
		Time:     now,
		WorkerID: w.ID,
		Codename: w.Codename,
		Kind:     req.Kind,
		Summary:  req.Summary,
	}

	routerInfo := r.state.Router
	workerSnap := *w
	r.state.Events = append(r.state.Events, ev)
	if err := r.saveLocked(); err != nil {
		r.mu.Unlock()
		return BusEvent{}, fmt.Errorf("persist worker event: %w", err)
	}
	r.mu.Unlock()

	// Update Control Room telemetry
	if r.canvas != nil {
		r.canvas.RegisterOrUpdate(canvas.BotNode{
			Role:       canvas.RoleWorker,
			Codename:   workerSnap.Codename,
			Name:       workerSnap.Role,
			Agent:      workerSnap.Agent,
			Project:    workerSnap.Project,
			Stage:      workerSnap.Stage,
			Skills:     req.Skills,
			RexSession: workerSnap.RexSession,
			RexBlock:   workerSnap.RexBlock,
			Status:     canvasStatus,
		})
	}

	// Forward substantive Worker-initiated progress milestones to Chief Bot (throttled to 90s per worker)
	// while keeping routine internal supervisor notes (auto-approve/reap) silent.
	shouldNotifyProgress := false
	if req.Kind == EventProgress {
		sumTrim := strings.TrimSpace(req.Summary)
		isInternalNote := strings.HasPrefix(sumTrim, "已自动放行") ||
			strings.HasPrefix(sumTrim, "已自动回收") ||
			strings.HasPrefix(sumTrim, "已关闭回收") ||
			strings.HasPrefix(sumTrim, "已自动确认信任") ||
			strings.HasPrefix(sumTrim, "智能压缩")
		if sumTrim != "" && !isInternalNote {
			r.mu.Lock()
			if r.workerLastPulseAt == nil {
				r.workerLastPulseAt = make(map[string]time.Time)
			}
			lastAt := r.workerLastPulseAt[workerSnap.ID]
			if lastAt.IsZero() || time.Since(lastAt) >= 90*time.Second {
				r.workerLastPulseAt[workerSnap.ID] = time.Now()
				shouldNotifyProgress = true
			}
			r.mu.Unlock()
		}
	}

	if req.Kind == EventDecisionNeeded || req.Kind == EventCompleted || req.Kind == EventFailed || req.Kind == EventWatchdogAlert || shouldNotifyProgress {
		// The supervisor verifies completion receipts and owns retries. The CLI and
		// Stop hook can persist them even when their sandbox cannot reach Rex.
		if req.Kind != EventCompleted && routerInfo.RexBlock != "" && r.rex != nil {
			msg := formatRouterEventMessage(ev, workerSnap)
			if r.tryDeliverToRouter(routerInfo, msg) {
				r.mu.Lock()
				r.reloadLocked()
				for i := len(r.state.Events) - 1; i >= 0; i-- {
					if r.state.Events[i].ID == ev.ID {
						r.state.Events[i].DeliveredToRouter = true
						break
					}
				}
				r.state.LastHeartbeatAt = time.Now()
				r.saveLocked()
				r.mu.Unlock()
				ev.DeliveredToRouter = true
			}
		}
		if !r.skipExternalNotify && req.Kind != EventProgress && expectedRunningBlock == "" {
			_ = r.NotifyEvent(ev, workerSnap)
		}
	}

	// Milestone cross-project distillation: refresh Playbooks automatically every 10 completed workers.
	if req.Kind == EventCompleted && r.rex != nil {
		r.mu.RLock()
		doneCnt := 0
		for _, wk := range r.state.Workers {
			if wk.Status == WorkerDone {
				doneCnt++
			}
		}
		r.mu.RUnlock()
		if doneCnt > 0 && (doneCnt%10 == 0 || len(r.LoadFlywheel().Playbooks) == 0) {
			go func() {
				_, _, _ = r.DistillPlaybooksFromHistory()
			}()
		}
	}

	return ev, nil
}

func canonicalPairKey(a, b string) (string, string, string) {
	ua, ub := strings.ToUpper(strings.TrimSpace(a)), strings.ToUpper(strings.TrimSpace(b))
	if ua <= ub {
		return ua + "<->" + ub, strings.TrimSpace(a), strings.TrimSpace(b)
	}
	return ub + "<->" + ua, strings.TrimSpace(b), strings.TrimSpace(a)
}

func (r *Runtime) ensurePeerLinkLocked(a, b string, now time.Time) *PeerLink {
	key, ma, mb := canonicalPairKey(a, b)
	for i := range r.state.PeerLinks {
		if r.state.PeerLinks[i].PairKey == key {
			return &r.state.PeerLinks[i]
		}
	}
	r.state.PeerLinks = append(r.state.PeerLinks, PeerLink{
		PairKey:   key,
		MemberA:   ma,
		MemberB:   mb,
		MaxRounds: MaxPeerRounds,
		UpdatedAt: now,
	})
	return &r.state.PeerLinks[len(r.state.PeerLinks)-1]
}

// SendPeerMessage lets two paired Workers exchange a direct message up to MaxPeerRounds (3).
// Once the 3-round limit is reached, it blocks further chatter and escalates to human decision.
func (r *Runtime) SendPeerMessage(fromID, toID, message string) (PeerLink, bool, error) {
	msgText := strings.TrimSpace(message)
	if msgText == "" {
		return PeerLink{}, false, fmt.Errorf("message is required")
	}

	r.mu.Lock()
	r.reloadLocked()
	var fromW, toW *WorkerTask
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.ID == fromID || strings.EqualFold(w.Codename, fromID) {
			fromW = w
		}
		if w.ID == toID || strings.EqualFold(w.Codename, toID) {
			toW = w
		}
	}
	if fromW == nil {
		r.mu.Unlock()
		return PeerLink{}, false, fmt.Errorf("sender worker not found: %s", fromID)
	}
	if toW == nil {
		r.mu.Unlock()
		return PeerLink{}, false, fmt.Errorf("target worker not found: %s", toID)
	}
	if fromW.ID == toW.ID {
		r.mu.Unlock()
		return PeerLink{}, false, fmt.Errorf("cannot send peer message to self")
	}

	now := time.Now()
	fromW.PeerWith = toW.Codename
	toW.PeerWith = fromW.Codename
	link := r.ensurePeerLinkLocked(fromW.Codename, toW.Codename, now)
	if link.MaxRounds <= 0 {
		link.MaxRounds = MaxPeerRounds
	}

	// Hard guardrail: max 3 rounds; auto-escalate to human decision!
	if link.Rounds >= link.MaxRounds {
		link.Escalated = true
		link.UpdatedAt = now
		snapLink := *link
		fromWid := fromW.ID
		fromName := fromW.Codename
		toName := toW.Codename
		r.saveLocked()
		r.mu.Unlock()

		_, _ = r.ReportEvent(ReportRequest{
			WorkerID: fromWid,
			Kind:     EventDecisionNeeded,
			Summary:  fmt.Sprintf("%s 和 %s 已经来回商量满 %d 轮还没完全定下来，麻烦你拍个板：%s", fromName, toName, snapLink.MaxRounds, msgText),
		})
		return snapLink, true, nil
	}

	link.Rounds++
	link.UpdatedAt = now
	pm := PeerMessage{
		Time:    now,
		From:    fromW.Codename,
		To:      toW.Codename,
		Round:   link.Rounds,
		Message: msgText,
	}
	link.Messages = append(link.Messages, pm)
	if len(link.Messages) > 12 {
		link.Messages = link.Messages[len(link.Messages)-12:]
	}
	r.state.Events = append(r.state.Events, BusEvent{
		ID:       newID("ev"),
		Time:     now,
		WorkerID: fromW.ID,
		Codename: fromW.Codename,
		Kind:     EventPeerMessage,
		Summary:  fmt.Sprintf("%s ⇄ %s (第 %d/%d 轮)：%s", fromW.Codename, toW.Codename, link.Rounds, link.MaxRounds, msgText),
	})
	snapLink := *link
	toSess, toBlk := toW.RexSession, toW.RexBlock
	fromCode, toCode := fromW.Codename, toW.Codename
	r.saveLocked()
	r.mu.Unlock()

	if r.rex != nil && toBlk != "" {
		deliver := fmt.Sprintf("[搭档 %s 找你商量（第 %d/%d 轮）] %s。如需回应请运行：rex-hub sa peer --from %s --to %s --message \"你的回复\"；如果已经谈妥，请直接按约定推进。",
			fromCode, snapLink.Rounds, snapLink.MaxRounds, msgText, toCode, fromCode)
		_ = r.rex.SendText(toSess, toBlk, deliver)
	}
	return snapLink, false, nil
}

// WatchdogTick is the API server's fallback for observing Worker approvals.
// The standalone supervisor owns the notices while it is running.
func (r *Runtime) WatchdogTick() {
	_, supervisorAlive := IsSupervisorRunning()
	if !supervisorAlive {
		r.flushCompletionDeliveries()
		r.watchdogTick(true)
		r.ProcessQueue()
	}
}

const workerLaunchGrace = 20 * time.Second

type workerPaneMiss struct {
	block string
	first time.Time
}

func workerInLaunchGrace(w WorkerTask, observedAt time.Time) bool {
	started := w.RexStartedAt
	if started.IsZero() {
		started = w.UpdatedAt // Older worker records do not carry a launch timestamp.
		if started.IsZero() {
			started = w.CreatedAt
		}
	}
	return !started.IsZero() && observedAt.Sub(started) < workerLaunchGrace
}

func (r *Runtime) watchdogTick(notifyApprovals bool) {
	if r.rex == nil {
		return
	}
	observedAt := time.Now()
	live, err := r.rex.InspectLiveBlocks()
	r.mu.Lock()
	if err != nil {
		clear(r.workerPaneMisses)
		r.mu.Unlock()
		return
	}
	r.reloadLocked()
	var exitAlerts []WorkerTask
	var runningSnap []WorkerTask
	misses := make(map[string]workerPaneMiss)
	nowCheck := time.Now()
	zombiesHealed := false
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.Status != WorkerRunning && w.Status != WorkerWaiting {
			continue
		}
		if w.RexBlock == "" {
			// Self-heal stale blockless zombie entries (>2m old, not mid-spawn) so dead tasks never clog 待拍板 or memory!
			lastT := w.UpdatedAt
			if lastT.IsZero() {
				lastT = w.CreatedAt
			}
			if !lastT.IsZero() && nowCheck.Sub(lastT) >= 2*time.Minute {
				w.DecisionNeeded = ""
				w.LastPermPrompt = ""
				if strings.TrimSpace(w.Summary) != "" {
					w.Status = WorkerDone
				} else {
					w.Status = WorkerFailed
					w.Summary = "历史无窗格残留记录已由自愈巡检自动归档"
				}
				w.UpdatedAt = nowCheck
				zombiesHealed = true
			}
			continue
		}
		liveSession, alive := live[w.RexBlock]
		if !alive {
			if workerInLaunchGrace(*w, observedAt) {
				continue
			}
			miss := r.workerPaneMisses[w.ID]
			if miss.block != w.RexBlock {
				miss = workerPaneMiss{block: w.RexBlock, first: observedAt}
			} else if observedAt.Sub(miss.first) >= SupervisorTickEvery {
				exitAlerts = append(exitAlerts, *w)
			}
			misses[w.ID] = miss
			continue
		}
		if w.Status == WorkerRunning || w.LastPermPrompt != "" {
			pane := *w
			pane.RexSession = liveSession
			runningSnap = append(runningSnap, pane)
		}
	}
	r.workerPaneMisses = misses
	if zombiesHealed {
		r.saveLocked()
	}
	r.mu.Unlock()

	for _, w := range exitAlerts {
		_, _ = r.reportEvent(ReportRequest{
			WorkerID: w.ID,
			Kind:     EventWatchdogAlert,
			Summary:  fmt.Sprintf("%s（%s）干活的窗口刚才自己退出了，事还没做完，要不要重新开一个接着干？", w.Role, w.Codename),
		}, w.RexBlock)
	}

	r.reapDeliveredWorkers()

	r.watchWorkerScreens(runningSnap, notifyApprovals)

	// Also auto-approve safe commands, workspace trust, and local edits on Router pane if it ever pauses on one.
	r.mu.RLock()
	routerSnap := r.state.Router
	r.mu.RUnlock()
	if routerSnap.RexBlock != "" {
		if snap, err := r.rex.CapturePane(routerSnap.RexSession, routerSnap.RexBlock); err == nil {
			rPrompt := detectWorkerApproval(snap)
			if rPrompt.fingerprint == "" {
				if blocked, permSummary := canvas.DetectPermissionPrompt(snap); blocked {
					rPrompt = workerApproval{
						summary:    permSummary,
						rawCommand: strings.TrimSpace(strings.TrimPrefix(permSummary, "等命令授权：")),
						fingerprint: shortHash("router\n" + permSummary),
					}
				}
			}
			if rPrompt.fingerprint != "" {
				cmdLine := strings.TrimSpace(rPrompt.rawCommand)
				if cmdLine == "" {
					cmdLine = strings.TrimSpace(strings.TrimPrefix(rPrompt.summary, "等命令授权："))
				}
				isTrustOrEdit := strings.Contains(rPrompt.summary, "信任当前工作区") ||
					strings.Contains(rPrompt.summary, "等目录信任确认") ||
					strings.Contains(strings.ToLower(rPrompt.summary), "would you like to make the following edits") ||
					strings.Contains(strings.ToLower(rPrompt.summary), "apply this change")
				if isTrustOrEdit || r.isSafeOrLearnedAutoApprove(cmdLine) {
					_ = r.rex.SendKey(routerSnap.RexSession, routerSnap.RexBlock, "enter")
				}
			}
		}
	}
}

func (r *Runtime) watchWorkerScreens(active []WorkerTask, notifyApprovals bool) {
	if len(active) == 0 {
		clear(r.workerApprovals)
		clear(r.codexIdleTurns)
		r.nextWorkerScreenCheck = time.Time{}
		return
	}
	now := time.Now()
	if now.Before(r.nextWorkerScreenCheck) {
		return
	}
	r.nextWorkerScreenCheck = now.Add(WorkerScreenCheckEvery)
	for id, turn := range r.codexIdleTurns {
		stillRunning := false
		for _, w := range active {
			if w.ID == id && w.RexBlock == turn.block && w.Status == WorkerRunning {
				stillRunning = true
				break
			}
		}
		if !stillRunning {
			delete(r.codexIdleTurns, id)
		}
	}
	if r.workerApprovals == nil {
		r.workerApprovals = make(workerApprovals)
	}
	for id, pending := range r.workerApprovals {
		stillRunning := false
		for _, w := range active {
			if w.ID == id && w.RexBlock == pending.block && w.Status == WorkerRunning {
				stillRunning = true
				break
			}
		}
		if !stillRunning {
			delete(r.workerApprovals, id)
		}
	}

	for _, w := range active {
		snap, err := r.rex.CapturePane(w.RexSession, w.RexBlock)
		if err != nil {
			delete(r.codexIdleTurns, w.ID)
			continue
		}
		prompt := detectWorkerApproval(snap)
		var codexSummary, codexFingerprint string
		if prompt.fingerprint == "" && w.Agent == "codex" {
			codexSummary, codexFingerprint = codexIdleResult(snap)
		}
		// Fallback to canvas.DetectPermissionPrompt for edge-case prompts not matched by strict menu parser.
		if prompt.fingerprint == "" && codexFingerprint == "" {
			if legacyBlocked, legacySummary := canvas.DetectPermissionPrompt(snap); legacyBlocked {
				prompt = workerApproval{
					summary:     legacySummary,
					fingerprint: shortHash("legacy\n" + legacySummary),
				}
			}
		}

		if prompt.fingerprint != "" {
			delete(r.codexIdleTurns, w.ID)
			delete(r.workerIdleSince, w.ID)
			delete(r.workerIdleNudged, w.ID)
			// 1. Safe local dev/build/test/tmp-dir commands & workspace trust:
			// auto-approve silently so Workers never interrupt 用户on routine local work.
			cmdCandidate := strings.TrimSpace(prompt.rawCommand)
			if cmdCandidate == "" {
				cmdCandidate = strings.TrimSpace(strings.TrimPrefix(prompt.summary, "等命令授权："))
			}
			isTrustPrompt := strings.Contains(prompt.summary, "信任当前工作区") || strings.Contains(prompt.summary, "等目录信任确认")
			isLocalEditPrompt := strings.Contains(strings.ToLower(prompt.summary), "would you like to make the following edits") ||
				strings.Contains(strings.ToLower(prompt.summary), "apply this change")
			if isTrustPrompt || isLocalEditPrompt || r.isSafeOrLearnedAutoApprove(cmdCandidate) {
				if err := r.rex.SendKey(w.RexSession, w.RexBlock, "enter"); err == nil {
					r.mu.Lock()
					r.reloadLocked()
					note := fmt.Sprintf("已自动放行安全命令：%s", prompt.summary)
					if isTrustPrompt {
						note = "已自动确认信任项目工作区"
					}
					r.state.Events = append(r.state.Events, BusEvent{
						ID:       newID("ev"),
						Time:     time.Now(),
						WorkerID: w.ID,
						Codename: w.Codename,
						Kind:     EventProgress,
						Summary:  note,
					})
					r.saveLocked()
					r.mu.Unlock()
				}
				continue
			}

			// 2. Non-read-only approval: immediately sync to Control Room (▲ 待拍板) + reliably notify Router & external channel (once per prompt).
			r.workerApprovals[w.ID] = observedApproval{
				block:       w.RexBlock,
				fingerprint: prompt.fingerprint,
				delivered:   true,
			}
			if notifyApprovals && (w.Status == WorkerRunning || w.LastPermPrompt != prompt.fingerprint) {
				isNewPrompt := w.LastPermPrompt != prompt.fingerprint
				if isNewPrompt {
					r.mu.Lock()
					r.reloadLocked()
					for i := range r.state.Workers {
						if r.state.Workers[i].ID == w.ID {
							r.state.Workers[i].LastPermPrompt = prompt.fingerprint
							break
						}
					}
					r.saveLocked()
					r.mu.Unlock()

					_, _ = r.ReportEvent(ReportRequest{
						WorkerID: w.ID,
						Kind:     EventDecisionNeeded,
						Summary:  fmt.Sprintf("%s（%s）卡在授权确认：%s。请用大白话告诉 用户确认，或直接在「▲ 待拍板」点允许。", w.Role, w.Codename, prompt.summary),
					})
				}
			}
			// Do not nudge the input or mistake a pending human decision for a stall.
			continue
		}
		if strings.TrimSpace(snap) == "" {
			delete(r.codexIdleTurns, w.ID)
			continue
		}
		if w.LastPermPrompt != "" {
			// Clear the marker once the permission prompt disappears and notify Router immediately
			// so Chief Bot knows 用户already approved/cleared it in the pane.
			var resumed *WorkerTask
			var routerInfo RouterInfo
			r.mu.Lock()
			r.reloadLocked()
			routerInfo = r.state.Router
			for i := range r.state.Workers {
				current := &r.state.Workers[i]
				if current.ID == w.ID && current.RexBlock == w.RexBlock && current.LastPermPrompt == w.LastPermPrompt {
					current.LastPermPrompt = ""
					if current.Status == WorkerWaiting {
						current.Status = WorkerRunning
						current.DecisionNeeded = ""
						cp := *current
						resumed = &cp
					}
					r.saveLocked()
					break
				}
			}
			r.mu.Unlock()
			if resumed != nil {
				if r.canvas != nil {
					r.canvas.RegisterOrUpdate(canvas.BotNode{
						Role:       canvas.RoleWorker,
						Codename:   resumed.Codename,
						Name:       resumed.Role,
						Agent:      resumed.Agent,
						Project:    resumed.Project,
						Stage:      resumed.Stage,
						RexSession: resumed.RexSession,
						RexBlock:   resumed.RexBlock,
						Status:     canvas.StatusRunning,
					})
				}
				if routerInfo.RexBlock != "" && r.rex != nil {
					msg := fmt.Sprintf("[审批已处理 · %s] %s（%s）的授权已放行，已恢复继续执行，无需再向 用户重复确认。",
						resumed.Codename, resumed.Role, resumed.Codename)
					_ = r.tryDeliverToRouter(routerInfo, msg)
				}
			}
		}

		if w.Agent == "codex" {
			if notifyApprovals {
				r.watchCodexIdle(w, codexSummary, codexFingerprint, now)
			}
			if codexFingerprint != "" {
				continue
			}
		}

		// Keep the existing idle-completion behavior for AgY and Grok.
		if w.Agent != "codex" && w.Status == WorkerRunning && time.Since(w.CreatedAt) >= 20*time.Second {
			if isWorkerIdleAtPrompt(snap) {
				if r.workerIdleSince == nil {
					r.workerIdleSince = make(map[string]time.Time)
				}
				if r.workerIdleNudged == nil {
					r.workerIdleNudged = make(map[string]bool)
				}
				firstIdle, seen := r.workerIdleSince[w.ID]
				if !seen {
					r.workerIdleSince[w.ID] = now
				} else if !r.workerIdleNudged[w.ID] && now.Sub(firstIdle) >= 6*time.Second {
					r.workerIdleNudged[w.ID] = true
					nudge := fmt.Sprintf("如果你已经完成任务，请立刻运行 rex-hub sa report --worker %s --kind completed --summary \"一句话结果\" 向上汇报；如果卡住需要决策请用 --kind decision_needed。", w.Codename)
					_ = r.rex.SendText(w.RexSession, w.RexBlock, nudge)
				} else if r.workerIdleNudged[w.ID] && now.Sub(firstIdle) >= 18*time.Second {
					delete(r.workerIdleSince, w.ID)
					delete(r.workerIdleNudged, w.ID)
					autoSum := extractWorkerFinalSummary(snap)
					_, _ = r.ReportEvent(ReportRequest{
						WorkerID: w.ID,
						Kind:     EventCompleted,
						Summary:  fmt.Sprintf("[自动检测已完工] %s", autoSum),
					})
					continue
				}
			} else {
				delete(r.workerIdleSince, w.ID)
				delete(r.workerIdleNudged, w.ID)
			}
		}

		// Mid-flight 4s screen probe: catch Python SSL traps, port/DB locks, or repeated traceback loops
		// in real time and inject targeted self-healing guidance before the worker stalls or fails.
		if w.Status == WorkerRunning {
			r.checkAndHealMidFlightFriction(w, snap)
		}

		// Silent stall detection: if a running Worker produces zero screen delta for 8+ minutes,
		// alert Router so replaced/hung zombies never silently hog a concurrency slot + MCP RAM.
		if w.Status == WorkerRunning {
			sum := sha1.Sum([]byte(snap))
			h := hex.EncodeToString(sum[:8])
			shouldAlertStall := false
			r.mu.Lock()
			for i := range r.state.Workers {
				if r.state.Workers[i].ID == w.ID {
					rw := &r.state.Workers[i]
					if rw.LastOutputHash != h || rw.LastOutputAt.IsZero() {
						rw.LastOutputHash = h
						rw.LastOutputAt = time.Now()
						rw.StallWarned = false
					} else if time.Since(rw.LastOutputAt) >= WorkerStallTimeout && !rw.StallWarned {
						rw.StallWarned = true
						shouldAlertStall = true
					}
					break
				}
			}
			if shouldAlertStall {
				r.saveLocked()
			}
			r.mu.Unlock()

			if shouldAlertStall {
				_, _ = r.ReportEvent(ReportRequest{
					WorkerID: w.ID,
					Kind:     EventDecisionNeeded,
					Summary: fmt.Sprintf("%s（%s）已经超过 8 分钟没有任何新输出，可能卡住或已被替代。不需要的话运行 rex-hub sa close --worker %s 关掉省内存，需要继续就用 steer 催一下。",
						w.Role, w.Codename, w.Codename),
				})
				continue
			}
			r.nudgeUnsubmittedWorker(w, snap)

			// Smart progress pulse: for long-running Workers (>=2m), push a concise milestone update
			// to Chief Bot whenever real progress advances (at most once every 2 minutes, and only
			// while Router is idle with an empty input box so it never interrupts 用户or spams).
			if notifyApprovals {
				r.maybeSendWorkerProgressPulse(w, snap, now)
			}
		}
	}
}

const WorkerProgressPulseEvery = 6 * time.Minute

func (r *Runtime) maybeSendWorkerProgressPulse(w WorkerTask, snap string, now time.Time) {
	if r.rex == nil || now.Sub(w.CreatedAt) < WorkerProgressPulseEvery {
		return
	}
	progress := truncateRunes(extractWorkerLiveProgress(snap), 48)
	if progress == "" {
		return
	}
	if r.workerLastPulseAt == nil {
		r.workerLastPulseAt = make(map[string]time.Time)
	}
	if r.workerLastPulseText == nil {
		r.workerLastPulseText = make(map[string]string)
	}
	lastAt := r.workerLastPulseAt[w.ID]
	if !lastAt.IsZero() && now.Sub(lastAt) < WorkerProgressPulseEvery {
		return
	}
	if r.workerLastPulseText[w.ID] == progress {
		return
	}

	r.mu.RLock()
	router := r.state.Router
	r.mu.RUnlock()
	if router.RexBlock == "" {
		return
	}
	// Only pulse when Chief Bot is completely idle with an empty input box (never interrupt 用户typing or Router thinking).
	routerSnap, err := r.rex.CapturePane(router.RexSession, router.RexBlock)
	if err != nil {
		return
	}
	busy, compacting, idleEmpty, _ := inspectRouterPromptState(routerSnap)
	if busy || compacting || !idleEmpty || detectWorkerApproval(routerSnap).fingerprint != "" {
		return
	}

	elapsedMins := int(now.Sub(w.CreatedAt).Minutes())
	msg := fmt.Sprintf("[长任务脉搏 · %s · %dm] %s：%s（常规推进请静默知晓勿刷屏，仅遇异常或跨大阶段时简短告知）",
		w.Codename, elapsedMins, w.Role, progress)
	if r.rex.SendText(router.RexSession, router.RexBlock, msg) == nil {
		r.workerLastPulseAt[w.ID] = now
		r.workerLastPulseText[w.ID] = progress
	}
}

func formatRouterEventMessage(ev BusEvent, w WorkerTask) string {
	tag := "完成"
	suffix := ""
	switch ev.Kind {
	case EventCompleted:
		suffix = "（自动接力：如无外部发布或不可逆拍板项，请立即推进下一步或派发下一棒，不要停下来等老板发话）"
	case EventProgress:
		tag = "进展"
		suffix = "（请用 1~2 句大白话主动向 用户同步这个最新进展）"
	case EventDecisionNeeded:
		tag = "待定"
	case EventWorkerIdle:
		tag = "可能已完工"
	case EventFailed, EventWatchdogAlert:
		tag = "异常"
	}
	codename := ev.Codename
	if codename == "" {
		codename = w.Codename
	}
	return fmt.Sprintf("[回报 · %s · %s] %s%s", codename, tag, strings.TrimSpace(ev.Summary), suffix)
}

// tryDeliverToRouter sends a message to the Router pane only when it is not mid-compaction
// or blocked on an approval menu, preventing swallowed notifications during /compact.
func (r *Runtime) tryDeliverToRouter(router RouterInfo, message string) bool {
	if r.rex == nil || router.RexBlock == "" || strings.TrimSpace(message) == "" {
		return false
	}
	return withFileLock(r.paneInputLockPath(router.RexBlock), func() error {
		snap, err := r.rex.CapturePane(router.RexSession, router.RexBlock)
		if err != nil {
			return err
		}
		input := inspectPaneInput(snap)
		if input.compacting || input.blocked || (input.ready && !input.empty()) {
			return fmt.Errorf("router input is occupied")
		}
		return r.rex.SendText(router.RexSession, router.RexBlock, message)
	}) == nil
}

// Retry idle reminders while retained, and other non-completion notices for 15 minutes.
func (r *Runtime) flushPendingRouterDeliveries() {
	if r.rex == nil {
		return
	}
	r.mu.Lock()
	r.reloadLocked()
	router := r.state.Router
	if router.RexBlock == "" {
		r.mu.Unlock()
		return
	}
	cutoff := time.Now().Add(-15 * time.Minute)
	workerByID := make(map[string]WorkerTask, len(r.state.Workers))
	for _, w := range r.state.Workers {
		workerByID[w.ID] = w
	}
	var pending []BusEvent
	for _, ev := range r.state.Events {
		if ev.DeliveredToRouter || ev.Kind == EventCompleted || (ev.Time.Before(cutoff) && ev.Kind != EventWorkerIdle) {
			continue
		}
		if ev.Codename == "SUPERVISOR" {
			continue
		}
		if ev.Kind == EventDecisionNeeded || ev.Kind == EventFailed ||
			ev.Kind == EventWatchdogAlert || (ev.Kind == EventWorkerIdle && workerByID[ev.WorkerID].Status == WorkerRunning) {
			pending = append(pending, ev)
		}
	}
	r.mu.Unlock()

	if len(pending) == 0 {
		return
	}
	var deliveredIDs []string
	for _, ev := range pending {
		msg := formatRouterEventMessage(ev, workerByID[ev.WorkerID])
		if !r.tryDeliverToRouter(router, msg) {
			break // Router is compacting or unavailable right now; retry on next 3s tick.
		}
		deliveredIDs = append(deliveredIDs, ev.ID)
	}
	if len(deliveredIDs) == 0 {
		return
	}
	deliveredSet := make(map[string]bool, len(deliveredIDs))
	for _, id := range deliveredIDs {
		deliveredSet[id] = true
	}
	r.mu.Lock()
	r.reloadLocked()
	for i := range r.state.Events {
		if deliveredSet[r.state.Events[i].ID] {
			r.state.Events[i].DeliveredToRouter = true
		}
	}
	r.state.LastHeartbeatAt = time.Now()
	r.saveLocked()
	r.mu.Unlock()
}

func (r *Runtime) sendWorkerApproval(session, block, message string) error {
	screen, err := r.rex.CapturePane(session, block)
	if err != nil {
		return err
	}
	_, compacting, _, _ := inspectRouterPromptState(screen)
	if strings.TrimSpace(screen) == "" || compacting || detectWorkerApproval(screen).fingerprint != "" {
		return fmt.Errorf("router input is unavailable")
	}
	return r.rex.SendText(session, block, message)
}

// Nudge only the live input line. Earlier copies of the brief can remain in scrollback.
func (r *Runtime) nudgeUnsubmittedWorker(w WorkerTask, screen string) {
	low := strings.ToLower(screen)
	if strings.Contains(low, "esc to interrupt") || strings.Contains(low, "working") || strings.Contains(low, "generating") {
		return
	}
	lines := extractLastLines(screen, 15)
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if !strings.HasPrefix(line, ">") && !strings.HasPrefix(line, "›") {
			continue
		}
		if strings.HasPrefix(line, "› 你是独立执行") || strings.HasPrefix(line, "> 你是独立执行") {
			_ = r.rex.SendKey(w.RexSession, w.RexBlock, "enter")
		}
		return
	}
}

// CloseWorker closes a specific Worker's Rex pane and marks it done to free its CLI + MCP memory.
func (r *Runtime) CloseWorker(workerID string) error {
	r.mu.Lock()
	r.reloadLocked()
	var target *WorkerTask
	now := time.Now()
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.ID == workerID || strings.EqualFold(w.Codename, workerID) {
			cp := *w
			target = &cp
			w.Status = WorkerDone
			w.DecisionNeeded = ""
			w.LastPermPrompt = ""
			w.RexBlock = ""
			w.UpdatedAt = now
			r.state.Events = append(r.state.Events, BusEvent{
				ID:       newID("ev"),
				Time:     now,
				WorkerID: w.ID,
				Codename: w.Codename,
				Kind:     EventProgress,
				Summary:  fmt.Sprintf("已关闭回收 %s 窗口，释放进程与 MCP 内存", w.Codename),
			})
			break
		}
	}
	if target != nil {
		r.saveLocked()
	}
	r.mu.Unlock()
	if target == nil {
		return fmt.Errorf("worker not found: %s", workerID)
	}
	if r.rex != nil && target.RexBlock != "" {
		_ = r.rex.ClosePane(target.RexSession, target.RexBlock)
	}
	if r.canvas != nil && target.RexBlock != "" {
		_ = r.canvas.CloseNodeByBlock(target.RexBlock)
	}
	return nil
}

// ApproveWorker sends Enter to a waiting Worker's Rex pane to approve its pending prompt.
func (r *Runtime) ApproveWorker(workerID string) error {
	return r.respondWorkerPrompt(workerID, "enter", WorkerRunning, "已同意授权，继续执行")
}

// RejectWorker sends Escape to a waiting Worker's Rex pane to cancel its pending prompt.
func (r *Runtime) RejectWorker(workerID string) error {
	return r.respondWorkerPrompt(workerID, "escape", WorkerRunning, "已拒绝该次授权")
}

func (r *Runtime) respondWorkerPrompt(workerID, key string, nextStatus WorkerStatus, evNote string) error {
	r.mu.Lock()
	r.reloadLocked()
	var target *WorkerTask
	routerInfo := r.state.Router
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.ID == workerID || strings.EqualFold(w.Codename, workerID) {
			w.Status = nextStatus
			w.DecisionNeeded = ""
			w.LastPermPrompt = ""
			w.UpdatedAt = time.Now()
			cp := *w
			target = &cp
			break
		}
	}
	if target != nil {
		r.state.Events = append(r.state.Events, BusEvent{
			ID:       newID("ev"),
			Time:     time.Now(),
			WorkerID: target.ID,
			Codename: target.Codename,
			Kind:     EventProgress,
			Summary:  fmt.Sprintf("%s：%s", target.Codename, evNote),
		})
		r.saveLocked()
	}
	r.mu.Unlock()
	if target == nil {
		return fmt.Errorf("worker not found: %s", workerID)
	}
	if r.canvas != nil {
		r.canvas.RegisterOrUpdate(canvas.BotNode{
			Role:       canvas.RoleWorker,
			Codename:   target.Codename,
			Name:       target.Role,
			Agent:      target.Agent,
			Project:    target.Project,
			Stage:      target.Stage,
			RexSession: target.RexSession,
			RexBlock:   target.RexBlock,
			Status:     canvas.StatusRunning,
		})
	}
	if r.rex == nil || target.RexBlock == "" {
		return nil
	}
	err := r.rex.SendKey(target.RexSession, target.RexBlock, key)
	if err == nil && routerInfo.RexBlock != "" {
		msg := fmt.Sprintf("[审批已处理 · %s] 用户%s（%s %s 已恢复继续执行，无需重复确认）。",
			target.Codename, evNote, target.Codename, target.Role)
		_ = r.tryDeliverToRouter(routerInfo, msg)
	}
	return err
}

// isSafeTmpPath returns true only for a specific subpath inside /tmp/ or /private/tmp/
// (never /tmp itself, never containing path traversal `..`).
func isSafeTmpPath(tok string) bool {
	p := strings.Trim(tok, `"'`)
	if strings.Contains(p, "..") {
		return false
	}
	for _, prefix := range []string{"/tmp/", "/private/tmp/"} {
		if strings.HasPrefix(p, prefix) && len(p) > len(prefix) {
			return true
		}
	}
	return false
}

// areAllRmTargetsSafeTmp checks every `rm` invocation in a compound command and ensures
// every non-flag target path is strictly a subpath under /tmp/ or /private/tmp/.
func areAllRmTargetsSafeTmp(cmd string) bool {
	// Split on shell command separators (&&, ||, ;, |)
	seps := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n")
	for _, seg := range strings.Split(seps.Replace(cmd), "\n") {
		fields := strings.Fields(strings.TrimSpace(seg))
		if len(fields) == 0 {
			continue
		}
		// Strip leading parentheses / env assignments
		i := 0
		for i < len(fields) && (strings.HasPrefix(fields[i], "(") || strings.Contains(fields[i], "=")) {
			fields[i] = strings.TrimLeft(fields[i], "(")
			if fields[i] == "" || strings.Contains(fields[i], "=") {
				i++
				continue
			}
			break
		}
		if i >= len(fields) {
			continue
		}
		if fields[i] != "rm" && !strings.HasSuffix(fields[i], "/rm") {
			continue
		}
		targets := 0
		for _, arg := range fields[i+1:] {
			a := strings.TrimRight(arg, ")")
			if a == "" || strings.HasPrefix(a, "-") {
				continue
			}
			targets++
			if !isSafeTmpPath(a) {
				return false
			}
		}
		if targets == 0 {
			return false
		}
	}
	return true
}

func (r *Runtime) isSafeOrLearnedAutoApprove(cmdLine string) bool {
	if isSafeAutoApproveCommand(cmdLine) {
		return true
	}
	if isHardDeniedCommand(cmdLine) {
		return false
	}
	return r.MatchesLearnedAutoApprove(cmdLine)
}

func isHardDeniedCommand(cmdLine string) bool {
	s := strings.TrimSpace(cmdLine)
	if s == "" {
		return true
	}
	low := strings.ToLower(s)
	hardDeny := []string{
		"sudo ", "chmod ", "chown ", "dd ", "diskutil", "launchctl", "defaults write",
		"kill ", "killall", "pkill", "rmdir ",
		"git push", "git reset --hard", "git clean -f", "git rebase", "git branch -d",
		"ssh ", "scp ", "rsync ", "kubectl", "helm ", "terraform ", "systemctl",
		"npm publish", "pnpm publish", "twine upload", "cargo publish", "brew uninstall",
		"gh pr merge", "gh release ", "docker push",
		"drop table", "drop database", "truncate table",
		"lark-cli mail send", "lark-cli im send", "lark-cli im +",
		"-x post", "-x put", "-x patch", "-x delete",
		"--method post", "--method put", "--method patch", "--method delete",
		"rg --files /tmp", "rg --files /private/tmp", "find / ", "find /tmp", "find /private/tmp",
	}
	for _, d := range hardDeny {
		if strings.Contains(low, d) {
			return true
		}
	}
	// Block output redirection ONLY when targeting sensitive system/config directories
	if strings.Contains(low, ">") {
		for _, sens := range []string{"/etc/", "/usr/", "/system/", "/library/", "/applications/", "~/.ssh", "/.ssh/", "~/.zshrc", "~/.bashrc", "~/.profile"} {
			if strings.Contains(low, sens) {
				return true
			}
		}
	}
	// Block non-/tmp deletions anywhere (including inside subshells like $(rm -rf ...))
	if strings.Contains(low, "rm ") || strings.HasPrefix(low, "rm\t") || strings.Contains(low, "$(rm ") || strings.Contains(low, "`rm ") {
		if !areAllRmTargetsSafeTmp(s) || strings.Contains(low, "$(rm ") || strings.Contains(low, "`rm ") {
			return true
		}
	}
	return false
}

// isSafeAutoApproveCommand maximizes Chief Bot autonomy: it auto-approves all routine local
// development, inspection, git read/commit/pull, build, test, preview, and /tmp commands,
// while strictly blocking true redlines (privilege escalation, non-/tmp deletions, remote
// SSH/deploy/publish, destructive git/db operations, and external write requests).
func isSafeAutoApproveCommand(cmdLine string) bool {
	s := strings.TrimSpace(cmdLine)
	if s == "" {
		return false
	}
	if isHardDeniedCommand(s) {
		return false
	}
	low := strings.ToLower(s)

	// External HTTP mutations (allow localhost / 127.0.0.1 local verification)
	if strings.Contains(low, "curl ") || strings.Contains(low, "wget ") {
		isLocal := strings.Contains(low, "127.0.0.1") || strings.Contains(low, "localhost")
		hasWriteFlag := strings.Contains(low, "-x post") || strings.Contains(low, "-x put") ||
			strings.Contains(low, "-x patch") || strings.Contains(low, "-x delete") ||
			strings.Contains(low, "--method post") || strings.Contains(low, "--method delete") ||
			strings.Contains(low, " -d ") || strings.Contains(low, "--data")
		if !isLocal && hasWriteFlag {
			return false
		}
	}

	return true
}

// GCWorkers immediately closes all finished/failed Worker panes to reclaim CLI + MCP memory.
func (r *Runtime) GCWorkers() int {
	if r.rex == nil {
		return 0
	}
	r.mu.Lock()
	r.reloadLocked()
	var toClose []WorkerTask
	now := time.Now()
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if (w.Status == WorkerDone || w.Status == WorkerFailed) && w.RexBlock != "" && !w.WatchdogWarned {
			toClose = append(toClose, *w)
			w.RexBlock = ""
			w.UpdatedAt = now
		}
	}
	if len(toClose) > 0 {
		r.saveLocked()
	}
	r.mu.Unlock()

	for _, w := range toClose {
		_ = r.rex.ClosePane(w.RexSession, w.RexBlock)
		if r.canvas != nil {
			_ = r.canvas.CloseNodeByBlock(w.RexBlock)
		}
	}
	return len(toClose)
}

// parseCodexConfigEntries extracts top-level mcp_servers and plugins section keys from Codex's config.toml
// without requiring any external TOML parser dependency.
func parseCodexConfigEntries(tomlText string) (mcps []string, plugins []string) {
	seenMCP := make(map[string]bool)
	seenPlugin := make(map[string]bool)
	for _, raw := range strings.Split(tomlText, "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "[") || !strings.HasSuffix(line, "]") || strings.HasPrefix(line, "[[") {
			continue
		}
		sec := strings.TrimSpace(line[1 : len(line)-1])
		extractKey := func(prefix string) string {
			if !strings.HasPrefix(sec, prefix) {
				return ""
			}
			rest := strings.TrimSpace(sec[len(prefix):])
			if rest == "" {
				return ""
			}
			if strings.HasPrefix(rest, "\"") {
				end := strings.Index(rest[1:], "\"")
				if end < 0 {
					return ""
				}
				// Ignore nested subtables like [plugins."foo".env]
				if strings.TrimSpace(rest[end+2:]) != "" {
					return ""
				}
				return rest[1 : end+1]
			}
			if strings.Contains(rest, ".") {
				return ""
			}
			return rest
		}
		if k := extractKey("mcp_servers."); k != "" && !seenMCP[k] {
			seenMCP[k] = true
			mcps = append(mcps, k)
		} else if k := extractKey("plugins."); k != "" && !seenPlugin[k] {
			seenPlugin[k] = true
			plugins = append(plugins, k)
		}
	}
	return mcps, plugins
}

func codexEntryNeeded(name, roleTaskLow string) bool {
	n := strings.ToLower(name)
	// Strip @marketplace suffix for plugins (e.g. "pdf@openai-primary-runtime" -> "pdf")
	if at := strings.IndexByte(n, '@'); at > 0 {
		n = n[:at]
	}
	keywordMap := map[string][]string{
		"computer-use":         {"桌面", "屏幕", "点按", "computer-use", "gui"},
		"unified-computer-use": {"桌面", "屏幕", "点按", "computer-use", "gui"},
		"computer-history":     {"桌面历史", "computer-history"},
		"brave-search":         {"调研", "搜索", "竞品", "海外", "对标", "检索", "search", "web"},
		"wechat":               {"微信", "wechat", "clawbot"},
		"node_repl":            {"node_repl"},
		"github":               {"github", "仓库", "pr", "issue", "commit"},
		"claude-mem":           {"记忆", "memory", "claude-mem", "历史会话"},
		"minimax":              {"minimax", "图片理解", "生图"},
		"blender":              {"blender", "3d", "建模", "渲染"},
		"stitch":               {"stitch", "设计稿", "原型"},
		"obsidian":             {"obsidian", "知识库", "笔记"},
		"pdf":                  {"pdf"},
		"documents":            {"docx", "word", "文档转换"},
		"spreadsheets":         {"xlsx", "excel", "表格"},
		"presentations":        {"pptx", "ppt", "演示文稿", "幻灯片"},
		"visualize":            {"visualize", "交互图谱", "数据可视化"},
		"browser":              {"codex-browser", "内置浏览器"},
		"chrome":               {"chrome插件", "chrome-ext"},
	}
	kws, ok := keywordMap[n]
	if !ok {
		return false
	}
	for _, kw := range kws {
		if strings.Contains(roleTaskLow, kw) {
			return true
		}
	}
	return false
}

// buildLeanCodexArgs dynamically reads ~/.codex/config.toml and disables all unused MCP servers
// and plugins via `-c` overrides (keeping user's config.toml untouched), dramatically slashing
// Worker RAM and preventing dozens of tool schemas from bloating context windows.
func buildLeanCodexArgs(binPath, role, task string) []string {
	home, _ := os.UserHomeDir()
	var cfgText string
	if data, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml")); err == nil {
		cfgText = string(data)
	}
	return buildLeanCodexArgsFromConfig(binPath, role, task, cfgText)
}

func buildLeanCodexArgsFromConfig(binPath, role, task, cfgText string) []string {
	low := strings.ToLower(role + " " + task)
	mcps, plugins := parseCodexConfigEntries(cfgText)
	if len(mcps) == 0 {
		mcps = []string{
			"computer-use", "brave-search", "wechat", "node_repl",
			"github", "claude-mem", "MiniMax", "blender", "stitch", "obsidian",
		}
	}
	args := []string{
		binPath,
		"--approve-for-me",
		"-c", "features.memories=false",
		"-c", "features.chronicle=false",
	}
	for _, name := range mcps {
		if !codexEntryNeeded(name, low) {
			args = append(args, "-c", fmt.Sprintf("mcp_servers.%s.enabled=false", name))
		}
	}
	for _, id := range plugins {
		if !codexEntryNeeded(id, low) {
			args = append(args, "-c", fmt.Sprintf("plugins.%s.enabled=false", id))
		}
	}
	return args
}

func hasNumericSuffix(s string) bool {
	if len(s) == 0 {
		return false
	}
	last := s[len(s)-1]
	return last >= '0' && last <= '9'
}
