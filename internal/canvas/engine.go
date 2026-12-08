package canvas

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/rexctl"
)

type Engine struct {
	mu          sync.RWMutex
	path        string
	rex         *rexctl.Controller
	state       CanvasState
	lastHash    map[string]string
	lastCapture map[string]string
}

func DefaultPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex", "canvas.json")
}

func NewEngine(rex *rexctl.Controller) *Engine {
	e := &Engine{
		path:        DefaultPath(),
		rex:         rex,
		lastHash:    map[string]string{},
		lastCapture: map[string]string{},
	}
	e.load()
	return e
}

func newID(prefix string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

func StageToIndex(stage string) int {
	s := strings.TrimSpace(stage)
	switch {
	case strings.Contains(s, "验证") || strings.Contains(s, "收尾") || strings.Contains(s, "完成") || strings.Contains(s, "验收") || strings.Contains(s, "done"):
		return 3
	case strings.Contains(s, "执行") || strings.Contains(s, "交付") || strings.Contains(s, "实现") || strings.Contains(s, "编码") || strings.Contains(s, "开发") || strings.Contains(s, "派发"):
		return 2
	case strings.Contains(s, "调研") || strings.Contains(s, "取证") || strings.Contains(s, "检索") || strings.Contains(s, "分析") || strings.Contains(s, "审查"):
		return 1
	default:
		return 0
	}
}

func DefaultAvatarFor(role NodeRole, codename, name, agent string) string {
	if role == RoleChief {
		return "chief"
	}
	comb := strings.ToLower(codename + " " + name)
	switch {
	case strings.Contains(comb, "scout") || strings.Contains(comb, "调研") || strings.Contains(comb, "侦察") || strings.Contains(comb, "情报"):
		return "scout"
	case strings.Contains(comb, "critic") || strings.Contains(comb, "质检") || strings.Contains(comb, "审查") || strings.Contains(comb, "验收"):
		return "critic"
	case strings.Contains(comb, "scribe") || strings.Contains(comb, "文档") || strings.Contains(comb, "写作") || strings.Contains(comb, "汇报"):
		return "scribe"
	case strings.Contains(comb, "ops") || strings.Contains(comb, "巡检") || strings.Contains(comb, "运维") || strings.Contains(comb, "监控"):
		return "ops"
	case agent == "grok":
		return "scout"
	case agent == "agy":
		return "forge"
	default:
		return "forge"
	}
}

func (e *Engine) load() {
	data, err := os.ReadFile(e.path)
	if err == nil {
		var st CanvasState
		if json.Unmarshal(data, &st) == nil && len(st.Nodes) > 0 {
			st.Title = "RexHarness 中控室"
			for i := range st.Nodes {
				if st.Nodes[i].Codename == "" {
					if st.Nodes[i].Role == RoleChief {
						st.Nodes[i].Codename = "CHIEF-01"
					} else {
						st.Nodes[i].Codename = fmt.Sprintf("UNIT-%02d", i+1)
					}
				}
				if st.Nodes[i].Avatar == "" {
					st.Nodes[i].Avatar = DefaultAvatarFor(st.Nodes[i].Role, st.Nodes[i].Codename, st.Nodes[i].Name, st.Nodes[i].Agent)
				}
				if st.Nodes[i].Stage == "" {
					st.Nodes[i].Stage = "接单规划"
				}
				st.Nodes[i].StageIndex = StageToIndex(st.Nodes[i].Stage)
			}
			e.state = st
			return
		}
	}
	e.state = CanvasState{
		Version: 2,
		Title:   "RexHarness 中控室",
		Nodes:   []BotNode{},
		Edges:   []FlowEdge{},
	}
	e.saveLocked()
}

func (e *Engine) saveLocked() {
	_ = os.MkdirAll(filepath.Dir(e.path), 0o755)
	e.state.Updated = time.Now()
	data, err := json.MarshalIndent(e.state, "", "  ")
	if err != nil {
		return
	}
	tmp := e.path + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, e.path)
	}
}

func (e *Engine) rebuildEdgesLocked() {
	var chiefID string
	for _, n := range e.state.Nodes {
		if n.Role == RoleChief {
			chiefID = n.ID
			break
		}
	}
	if chiefID == "" && len(e.state.Nodes) > 0 {
		chiefID = e.state.Nodes[0].ID
	}
	edges := make([]FlowEdge, 0)
	now := time.Now()
	for _, n := range e.state.Nodes {
		if n.ID == chiefID {
			continue
		}
		dir := "idle"
		active := false
		if n.PulseDir != "" && now.Before(n.PulseUntil) {
			dir = n.PulseDir
			active = true
		} else if n.Status == StatusRunning {
			dir = "up"
			active = true
		}
		edges = append(edges, FlowEdge{
			ID:        chiefID + "->" + n.ID,
			From:      chiefID,
			To:        n.ID,
			Direction: dir,
			Active:    active,
			Label:     n.Stage,
		})
	}
	e.state.Edges = edges
}

// RegisterOrUpdate handles `rex-hub roster register` and `rex-hub roster update`
// called automatically by Chief Bot or Sub-Bots in Rex terminals.
func (e *Engine) RegisterOrUpdate(req BotNode) BotNode {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()

	// Match existing node by RexBlock, ID, Codename, or Chief role
	idx := -1
	for i := range e.state.Nodes {
		n := &e.state.Nodes[i]
		if req.RexBlock != "" && n.RexBlock == req.RexBlock {
			idx = i
			break
		}
		if req.ID != "" && n.ID == req.ID {
			idx = i
			break
		}
		if req.Codename != "" && strings.EqualFold(n.Codename, req.Codename) {
			idx = i
			break
		}
		if req.Role == RoleChief && n.Role == RoleChief {
			idx = i
			break
		}
	}

	if idx >= 0 {
		n := &e.state.Nodes[idx]
		if req.Name != "" {
			n.Name = req.Name
		}
		if req.Codename != "" {
			n.Codename = req.Codename
		}
		if req.Agent != "" {
			n.Agent = req.Agent
		}
		if req.Project != "" {
			n.Project = req.Project
		}
		if req.LoopGoal != "" {
			n.LoopGoal = req.LoopGoal
		}
		if req.LoopTrigger != "" {
			n.LoopTrigger = req.LoopTrigger
		}
		if req.Stage != "" {
			n.Stage = req.Stage
			n.StageIndex = StageToIndex(req.Stage)
		}
		if len(req.Skills) > 0 {
			n.Skills = mergeSkills(n.Skills, req.Skills)
		}
		if req.RexSession != "" {
			n.RexSession = req.RexSession
		}
		if req.RexBlock != "" {
			n.RexBlock = req.RexBlock
		}
		if req.Status != "" {
			n.Status = req.Status
		} else {
			n.Status = StatusRunning
		}
		n.Avatar = DefaultAvatarFor(n.Role, n.Codename, n.Name, n.Agent)
		n.LastDeltaAt = now
		if n.Role == RoleWorker {
			n.PulseDir = "down"
			n.PulseUntil = now.Add(8 * time.Second)
		}
		e.rebuildEdgesLocked()
		e.saveLocked()
		return *n
	}

	// Create new employee node automatically
	if req.ID == "" {
		req.ID = newID("emp")
	}
	if req.Role == "" {
		req.Role = RoleWorker
	}
	if req.Codename == "" {
		req.Codename = fmt.Sprintf("UNIT-%02d", len(e.state.Nodes)+1)
	}
	if req.Name == "" {
		req.Name = "协作员工"
	}
	if req.Agent == "" {
		req.Agent = "codex"
	}
	if req.Stage == "" {
		req.Stage = "接单规划"
	}
	req.StageIndex = StageToIndex(req.Stage)
	req.Avatar = DefaultAvatarFor(req.Role, req.Codename, req.Name, req.Agent)
	req.Status = StatusRunning
	req.AutoDetected = false
	req.LastDeltaAt = now
	req.PulseDir = "down"
	req.PulseUntil = now.Add(8 * time.Second)
	if req.X == 0 && req.Y == 0 {
		wCnt := 0
		for _, n := range e.state.Nodes {
			if n.Role == RoleWorker {
				wCnt++
			}
		}
		if wCnt == 0 {
			req.X = 425
			req.Y = 28
		} else {
			req.X = 425 + float64(wCnt/3)*310
			req.Y = 28 + float64(wCnt%3)*188
		}
	}
	e.state.Nodes = append(e.state.Nodes, req)
	e.rebuildEdgesLocked()
	e.saveLocked()
	return req
}

// Poll refreshes all live Rex panes, auto-discovers active Agent panes, extracts invoked Skills & stages,
// and drives real-time flow pulses.
func (e *Engine) Poll() CanvasState {
	// Reload canvas.json in case an external `rex-hub roster` CLI wrote to it
	if data, err := os.ReadFile(e.path); err == nil {
		var disk CanvasState
		if json.Unmarshal(data, &disk) == nil && disk.Updated.After(e.state.Updated) {
			e.mu.Lock()
			e.state = disk
			e.mu.Unlock()
		}
	}

	panes := e.rex.ListAllPanes()
	paneByBlock := make(map[string]rexctl.PaneInfo, len(panes))
	for _, p := range panes {
		paneByBlock[p.BlockID] = p
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	now := time.Now()
	// Prune any legacy AutoDetected nodes so random history chats opened from `❖ 会话管理`
	// NEVER pollute the Super-Agent Control Room canvas. Only explicitly registered
	// Router (`rex-hub sa register-router`) and Workers (`rex-hub sa dispatch` / `roster register`) appear!
	var keptNodes []BotNode
	pruned := false
	for _, n := range e.state.Nodes {
		if n.AutoDetected {
			pruned = true
			continue
		}
		keptNodes = append(keptNodes, n)
	}
	if pruned {
		e.state.Nodes = keptNodes
		e.saveLocked()
	}

	// Update telemetry for every explicitly registered node.
	// Auto-prune any Worker whose Rex pane no longer exists so closed/archived
	// Workers never linger on the live canvas as zombie "已停下" cards.
	liveNodes := make([]BotNode, 0, len(e.state.Nodes))
	prunedDetached := false
	for i := range e.state.Nodes {
		n := e.state.Nodes[i]
		if n.RexBlock == "" {
			if n.Role == RoleWorker {
				prunedDetached = true
				continue
			}
			n.Status = StatusDetached
			liveNodes = append(liveNodes, n)
			continue
		}
		p, alive := paneByBlock[n.RexBlock]
		if !alive {
			if n.Role == RoleWorker {
				prunedDetached = true
				continue
			}
			n.Status = StatusDetached
			liveNodes = append(liveNodes, n)
			continue
		}
		n.RexSession = p.SessionID
		out := p.Snippet
		e.lastCapture[n.ID] = out

		// Auto-detect skills & workflow stage from terminal output
		if detected := detectSkills(out); len(detected) > 0 {
			n.Skills = mergeSkills(n.Skills, detected)
		}
		if inferredStage, idx := inferStageFromOutput(out); inferredStage != "" {
			if idx >= n.StageIndex || n.Stage == "" {
				n.Stage = inferredStage
				n.StageIndex = idx
			}
		}

		sum := sha1.Sum([]byte(out))
		h := hex.EncodeToString(sum[:8])
		prevHash, hadPrev := e.lastHash[n.ID]
		e.lastHash[n.ID] = h

		lastLine := extractLastMeaningfulLine(out)
		n.LastLine = lastLine

		if permBlocked, permSummary := DetectPermissionPrompt(out); permBlocked {
			n.Status = StatusWaiting
			n.LastLine = "⚠ " + permSummary
		} else if hadPrev && prevHash != h {
			n.LastDeltaAt = now
			n.Status = StatusRunning
			if n.Role == RoleWorker {
				n.PulseDir = "up"
				n.PulseUntil = now.Add(6 * time.Second)
			}
		} else if !n.LastDeltaAt.IsZero() && now.Sub(n.LastDeltaAt) < 12*time.Second {
			n.Status = StatusRunning
		} else if looksWaiting(lastLine) {
			n.Status = StatusWaiting
		} else {
			n.Status = StatusIdle
		}
		liveNodes = append(liveNodes, n)
	}
	// If Chief was active, pulse downward to live workers
	for _, n := range liveNodes {
		if n.Role == RoleChief && n.Status == StatusRunning {
			for j := range liveNodes {
				if liveNodes[j].Role == RoleWorker && liveNodes[j].RexBlock != "" {
					liveNodes[j].PulseDir = "down"
					liveNodes[j].PulseUntil = now.Add(6 * time.Second)
				}
			}
			break
		}
	}
	e.state.Nodes = liveNodes
	e.rebuildEdgesLocked()
	if prunedDetached {
		e.saveLocked()
	}
	return e.state
}

func (e *Engine) Snapshot() CanvasState {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.state
}

func (e *Engine) CaptureNodeOutput(nodeID string) (string, error) {
	e.mu.RLock()
	var sess, blk string
	for _, n := range e.state.Nodes {
		if n.ID == nodeID {
			sess, blk = n.RexSession, n.RexBlock
			break
		}
	}
	cached := e.lastCapture[nodeID]
	e.mu.RUnlock()

	if blk == "" {
		return "（该员工尚未关联 Rex 窗格——当你在 Rex 里启动对应 Agent 或由 Chief Bot 派活时会自动接入，也可点上方「绑定窗格」手动关联）", nil
	}
	out, err := e.rex.CapturePane(sess, blk)
	if err != nil {
		if cached != "" {
			return cached, nil
		}
		return "", err
	}
	return out, nil
}

func (e *Engine) UpdateNode(id string, patch func(*BotNode)) (BotNode, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.state.Nodes {
		if e.state.Nodes[i].ID == id {
			patch(&e.state.Nodes[i])
			e.rebuildEdgesLocked()
			e.saveLocked()
			return e.state.Nodes[i], nil
		}
	}
	return BotNode{}, fmt.Errorf("node not found: %s", id)
}

func (e *Engine) BindNode(id, sessID, blockID string) (BotNode, error) {
	now := time.Now()
	return e.UpdateNode(id, func(n *BotNode) {
		n.RexSession = sessID
		n.RexBlock = blockID
		n.Status = StatusIdle
		n.LastDeltaAt = now
	})
}

func (e *Engine) FocusNode(id string) error {
	e.mu.RLock()
	var sess, blk string
	for _, n := range e.state.Nodes {
		if n.ID == id {
			sess, blk = n.RexSession, n.RexBlock
			break
		}
	}
	e.mu.RUnlock()
	if blk == "" {
		return fmt.Errorf("该员工尚未关联 Rex 窗格")
	}
	return e.rex.FocusPane(sess, blk)
}

// CloseNode closes a Worker's Rex block (releasing its process & memory) and removes it from the roster.
func (e *Engine) CloseNode(id string) error {
	e.mu.Lock()
	var target *BotNode
	idx := -1
	for i := range e.state.Nodes {
		if e.state.Nodes[i].ID == id {
			target = &e.state.Nodes[i]
			idx = i
			break
		}
	}
	if target == nil {
		e.mu.Unlock()
		return fmt.Errorf("未找到该节点")
	}
	if target.Role == RoleChief {
		e.mu.Unlock()
		return fmt.Errorf("Router 总控节点受保护，不支持一键关闭")
	}
	sess, blk := target.RexSession, target.RexBlock
	// Remove node & related edges
	e.state.Nodes = append(e.state.Nodes[:idx], e.state.Nodes[idx+1:]...)
	var keptEdges []FlowEdge
	for _, ed := range e.state.Edges {
		if ed.From != id && ed.To != id {
			keptEdges = append(keptEdges, ed)
		}
	}
	e.state.Edges = keptEdges
	e.saveLocked()
	e.mu.Unlock()

	if blk != "" {
		_ = e.rex.ClosePane(sess, blk)
	}
	return nil
}

// CloseNodeByBlock removes a Worker node matching rexBlock from the live canvas roster
// (used when Watchdog/GC auto-reaps a completed Worker pane).
func (e *Engine) CloseNodeByBlock(rexBlock string) error {
	if rexBlock == "" {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	idx := -1
	var nodeID string
	for i := range e.state.Nodes {
		if e.state.Nodes[i].RexBlock == rexBlock && e.state.Nodes[i].Role != RoleChief {
			idx = i
			nodeID = e.state.Nodes[i].ID
			break
		}
	}
	if idx < 0 {
		return nil
	}
	e.state.Nodes = append(e.state.Nodes[:idx], e.state.Nodes[idx+1:]...)
	var kept []FlowEdge
	for _, ed := range e.state.Edges {
		if ed.From != nodeID && ed.To != nodeID {
			kept = append(kept, ed)
		}
	}
	e.state.Edges = kept
	e.saveLocked()
	return nil
}

// CloseNodeByCodename removes a Worker node matching codename from the live canvas roster.
func (e *Engine) CloseNodeByCodename(codename string) {
	if codename == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := make([]BotNode, 0, len(e.state.Nodes))
	removed := false
	for _, n := range e.state.Nodes {
		if n.Role != RoleChief && strings.EqualFold(n.Codename, codename) {
			removed = true
			continue
		}
		kept = append(kept, n)
	}
	if removed {
		e.state.Nodes = kept
		e.rebuildEdgesLocked()
		e.saveLocked()
	}
}

// PruneStoppedWorkers removes all non-Chief Worker nodes that are idle, detached, or done,
// and closes their Rex panes if still open. Returns the number of pruned nodes.
func (e *Engine) PruneStoppedWorkers() int {
	e.mu.Lock()
	var toClose []BotNode
	kept := make([]BotNode, 0, len(e.state.Nodes))
	for _, n := range e.state.Nodes {
		if n.Role != RoleChief && (n.Status == StatusIdle || n.Status == StatusDetached || n.Status == StatusDone) {
			toClose = append(toClose, n)
			continue
		}
		kept = append(kept, n)
	}
	if len(toClose) > 0 {
		e.state.Nodes = kept
		e.rebuildEdgesLocked()
		e.saveLocked()
	}
	e.mu.Unlock()

	if e.rex != nil {
		for _, n := range toClose {
			if n.RexBlock != "" {
				_ = e.rex.ClosePane(n.RexSession, n.RexBlock)
			}
		}
	}
	return len(toClose)
}

func (e *Engine) ListLiveRexPanes() []LiveRexPane {
	e.mu.RLock()
	boundByBlock := map[string]string{}
	for _, n := range e.state.Nodes {
		if n.RexBlock != "" {
			boundByBlock[n.RexBlock] = n.ID
		}
	}
	e.mu.RUnlock()

	raw := e.rex.ListAllPanes()
	out := make([]LiveRexPane, 0, len(raw))
	for _, p := range raw {
		out = append(out, LiveRexPane{
			SessionID:    p.SessionID,
			SessionLabel: p.SessionLabel,
			BlockID:      p.BlockID,
			Label:        p.Label,
			Snippet:      extractLastMeaningfulLine(p.Snippet),
			BoundNodeID:  boundByBlock[p.BlockID],
		})
	}
	return out
}

// --- Auto-discovery & Skill/Stage parsers ---

func detectAgentFromPane(label, snippet string) string {
	l := strings.ToLower(label + "\n" + snippet)
	switch {
	case strings.Contains(l, "openai codex") || strings.Contains(l, "gpt-6") || strings.Contains(l, "ask codex"):
		return "codex"
	case strings.Contains(l, "antigravity cli") || strings.Contains(l, "gemini 4") || strings.Contains(l, "accept-edits"):
		return "agy"
	case strings.Contains(l, "grok build") || strings.Contains(l, "grok 4."):
		return "grok"
	default:
		return ""
	}
}

func looksLikeChief(snippet string) bool {
	l := strings.ToLower(snippet)
	return strings.Contains(l, "chief bot") || strings.Contains(l, "chief-01") || strings.Contains(snippet, "总控")
}

var skillPathRe = regexp.MustCompile(`skills/([a-zA-Z0-9_-]+)/SKILL\.md`)

var knownSkills = []string{
	"brainstorming", "writing-plans", "systematic-debugging", "verification-before-completion",
	"ui-design-guidelines", "dual-web-search", "agent-reach", "research", "argument-map-html",
	"lark-cli", "lark-doc", "lark-base", "lark-calendar", "lark-mail", "rex",
	"design-taste-frontend", "high-end-visual-design", "code-video", "tdd",
}

func detectSkills(out string) []string {
	found := map[string]bool{}
	var res []string
	for _, m := range skillPathRe.FindAllStringSubmatch(out, -1) {
		if !found[m[1]] {
			found[m[1]] = true
			res = append(res, m[1])
		}
	}
	lower := strings.ToLower(out)
	for _, sk := range knownSkills {
		if !found[sk] && strings.Contains(lower, sk) {
			found[sk] = true
			res = append(res, sk)
		}
	}
	return res
}

func mergeSkills(existing, incoming []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range existing {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range incoming {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) > 6 {
		out = out[len(out)-6:]
	}
	return out
}

func inferStageFromOutput(out string) (string, int) {
	tail := out
	if len(tail) > 1200 {
		tail = tail[len(tail)-1200:]
	}
	l := strings.ToLower(tail)
	switch {
	case strings.Contains(l, "pass") || strings.Contains(l, "go test") || strings.Contains(tail, "验证") || strings.Contains(tail, "已完成"):
		return "验证收尾", 3
	case strings.Contains(l, "write_file") || strings.Contains(l, "edit_file") || strings.Contains(tail, "编译") || strings.Contains(tail, "修改"):
		return "执行交付", 2
	case strings.Contains(l, "search_web") || strings.Contains(l, "read_file") || strings.Contains(tail, "调研") || strings.Contains(tail, "检索"):
		return "调研取证", 1
	default:
		return "", -1
	}
}

// DetectPermissionPrompt inspects the tail of a terminal capture to detect
// interactive CLI approval/trust prompts (agy, codex, grok) that block a Worker.
func DetectPermissionPrompt(raw string) (bool, string) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) > 26 {
		lines = lines[len(lines)-26:]
	}
	tail := strings.Join(lines, "\n")
	low := strings.ToLower(tail)

	// 1. agy / codex command execution approval prompt
	if strings.Contains(low, "requesting permission for:") || strings.Contains(low, "run this command?") || strings.Contains(low, "yes, run command") {
		cmdLine := ""
		for i, ln := range lines {
			if strings.Contains(strings.ToLower(ln), "requesting permission for:") {
				for j := i + 1; j < len(lines) && j <= i+3; j++ {
					cand := strings.TrimSpace(lines[j])
					if cand != "" && !strings.HasPrefix(strings.ToLower(cand), "run this command") {
						cmdLine = cand
						break
					}
				}
				break
			}
		}
		if cmdLine != "" {
			if len([]rune(cmdLine)) > 90 {
				cmdLine = string([]rune(cmdLine)[:87]) + "..."
			}
			return true, "等命令授权：" + cmdLine
		}
		return true, "等命令执行授权确认"
	}

	// 2. Workspace trust prompt
	if strings.Contains(low, "do you trust the contents") || strings.Contains(low, "yes, i trust this folder") {
		return true, "等目录信任确认（是否信任该工作区）"
	}

	// 3. Generic interactive approval prompt
	if strings.Contains(low, "would you like to run") || strings.Contains(low, "approve this command") || strings.Contains(low, "allow once") {
		return true, "等操作授权确认"
	}
	return false, ""
}

func extractLastMeaningfulLine(raw string) string {
	lines := strings.Split(raw, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if s == "" || s == "❯" || s == ">" || strings.HasPrefix(s, "───") || strings.HasPrefix(s, "━━━") {
			continue
		}
		l := strings.ToLower(s)
		// Skip CLI bottom footer / banner boilerplate
		if strings.Contains(l, "? for shortcuts") ||
			strings.Contains(l, "accept-edits") ||
			strings.Contains(l, "esc to dismiss") ||
			strings.Contains(l, "esc to cancel") ||
			strings.Contains(l, "↑/↓ navigate") ||
			strings.Contains(l, "ctrl+g edit/expand") ||
			strings.Contains(l, "ask codex to do anything") ||
			strings.Contains(l, "for agents") ||
			strings.Contains(l, "shift+tab") ||
			strings.HasPrefix(l, "minimal · /help") {
			continue
		}
		return s
	}
	return ""
}

func looksWaiting(line string) bool {
	l := strings.ToLower(line)
	return strings.Contains(l, "approve") ||
		strings.Contains(l, "confirm") ||
		strings.Contains(line, "确认") ||
		strings.Contains(line, "等待") ||
		strings.Contains(l, "[y/n]")
}
