package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/nuts-and-bytes/rex-harness/internal/canvas"
	"github.com/nuts-and-bytes/rex-harness/internal/model"
	"github.com/nuts-and-bytes/rex-harness/internal/provider"
	"github.com/nuts-and-bytes/rex-harness/internal/rexctl"
	"github.com/nuts-and-bytes/rex-harness/internal/store"
	"github.com/nuts-and-bytes/rex-harness/internal/superagent"
)

type RunMode int

const (
	ModeFloating RunMode = iota
	ModeDock
	ModeTab
	ModeControlRoom
)

type focusArea int

const (
	focusConvs focusArea = iota
	focusFolders
)

type sidebarEntry struct {
	id        string
	icon      string
	name      string
	count     int
	isDivider bool
	isSystem  bool
}

type moveOption struct {
	folderID string
	label    string
}

type refreshDoneMsg struct {
	convs []model.Conversation
	live  map[string]string
	err   error
}

type actionDoneMsg struct {
	status string
	reload bool
	quit   bool
}

type controlTickMsg struct{}
type animTickMsg struct{}

type controlPollDoneMsg struct {
	state   canvas.CanvasState
	saState superagent.State
	capture string
}

type App struct {
	mode        RunMode
	topView     string // "control" | "hub"
	width       int
	height      int
	storePath   string
	state       *model.HubState
	registry    *provider.Registry
	rex         *rexctl.Controller
	canvasEng   *canvas.Engine
	saRuntime   *superagent.Runtime
	canvasState canvas.CanvasState
	saState     superagent.State
	ctrlIdx          int
	ctrlDetailOpen      bool
	ctrlRunsOpen        bool
	ctrlSupOpen         bool
	ctrlInboxOpen       bool
	ctrlInboxIdx        int
	ctrlInboxTyping     bool
	ctrlInboxInput      textinput.Model
	ctrlArchiveOpen     bool
	ctrlArchiveIdx      int
	ctrlArchiveListTop  int
	ctrlArchiveDetailSc int
	ctrlArchiveSplitX   int
	ctrlArchStatus      string // "" | "done" | "failed"
	ctrlArchProject     string // "" | project name
	ctrlArchSearch      bool
	ctrlArchInput       textinput.Model
	ctrlDoneExpanded    bool
	ctrlDoneWorker   *superagent.WorkerTask
	ctrlAnimFrame    int
	ctrlRunIdx       int
	ctrlRunDetailSc  int
	ctrlRunSplitX    int
	ctrlRunCollapsed map[string]bool
	ctrlArtOpen      bool
	ctrlArtCat       string // "" | "interactive" | "web" | "doc" | "other"
	ctrlArtIdx       int
	ctrlArtListTop   int
	ctrlArtTyping    bool
	ctrlArtInput     textinput.Model
	ctrlFlyOpen      bool
	ctrlFlyTab       string // "" | "playbooks" | "rules" | "frictions"
	ctrlFlyIdx       int
	ctrlFlyTop       int
	ctrlFlyTyping    bool
	ctrlFlyInput     textinput.Model
	saRuns           []superagent.RunRecord
	ctrlCapture      string
	ctrlLogOffset    int

	// Interactive 2D canvas drag-and-drop state
	canvasPos       map[string][2]int
	canvasCardRects map[string][4]int
	canvasBodyW     int
	canvasBodyH     int
	dragKey         string
	dragStartX      int
	dragStartY      int
	dragOrigX       int
	dragOrigY       int
	dragMoved       bool
	dragHitAction   string
	dragHitArg      string
	allConvs    []model.Conversation
	liveBlocks  map[string]string

	loading     bool
	statusMsg   string
	activeAgent model.AgentKind // Level 1: always segmented by Agent (agy / codex)
	focusPane   focusArea

	// Search
	searchActive bool
	searchInput  textinput.Model

	// Level 2 & 3 cursors
	folderIdx    int
	folderScroll int
	convIdx      int
	convScroll   int

	// Expanded scheduled-task groups (groupName -> true)
	expandedSched map[string]bool

	// Dock tree state
	dockIdx            int
	dockScroll         int
	dockUncatCollapsed bool
	dockSchedCollapsed bool
	dockArchCollapsed  bool

	// Multi-select
	selectedKeys map[string]bool

	// Double-click tracking
	lastClickKey  string
	lastClickTime time.Time

	// Hit-test regions rebuilt every render
	hits []hitRegion

	// Modal state
	modal      modalKind
	modalIdx   int
	modalField int
	modalErr   string
	modalBoxX  int
	modalBoxY  int
	modalBoxW  int
	modalBoxH  int
	inputA     textinput.Model
	inputB     textinput.Model
}

func NewApp(mode RunMode) *App {
	stPath := store.DefaultPath()
	st, _ := store.Load(stPath)

	si := textinput.New()
	si.Placeholder = "搜索当前 Agent 下的对话或目录... (按 / 输入)"
	si.Prompt = ""
	si.CharLimit = 80

	inA := textinput.New()
	inA.Prompt = "› "
	inA.CharLimit = 120
	inA.Width = 46

	inB := textinput.New()
	inB.Prompt = "› "
	inB.CharLimit = 200
	inB.Width = 46

	startAgent := st.LastAgent
	if startAgent != model.AgentAgy && startAgent != model.AgentCodex {
		startAgent = model.AgentAgy
	}

	rexCtrl := rexctl.New()
	cEng := canvas.NewEngine(rexCtrl)
	saRt := superagent.NewRuntime(rexCtrl, cEng)
	topV := "hub"
	if mode == ModeControlRoom {
		topV = "control"
	}

	inInbox := textinput.New()
	inInbox.Prompt = ""
	inInbox.Placeholder = "输入决策后回车直接发给助手..."
	inInbox.CharLimit = 280
	inInbox.Width = 52

	inArch := textinput.New()
	inArch.Prompt = ""
	inArch.Placeholder = "搜索角色/项目/摘要..."
	inArch.CharLimit = 80
	inArch.Width = 26

	inArt := textinput.New()
	inArt.Prompt = ""
	inArt.Placeholder = "输入修改意见（如：第2页数据换最新口径）..."
	inArt.CharLimit = 240
	inArt.Width = 48

	inFly := textinput.New()
	inFly.Prompt = ""
	inFly.Placeholder = "输入一句话新准则（如：所有前端必须先测390px防溢出）..."
	inFly.CharLimit = 240
	inFly.Width = 50

	a := &App{
		mode:               mode,
		topView:            topV,
		width:              104,
		height:             30,
		storePath:          stPath,
		state:              st,
		registry:           provider.DefaultRegistry(),
		rex:                rexCtrl,
		canvasEng:          cEng,
		saRuntime:          saRt,
		canvasState:        cEng.Snapshot(),
		saState:            saRt.Snapshot(),
		ctrlInboxInput:     inInbox,
		ctrlArchInput:      inArch,
		ctrlArtInput:       inArt,
		ctrlFlyInput:       inFly,
		liveBlocks:         map[string]string{},
		loading:            true,
		activeAgent:        startAgent,
		focusPane:          focusConvs,
		searchInput:        si,
		expandedSched:      map[string]bool{},
		selectedKeys:       map[string]bool{},
		dockSchedCollapsed: true,
		dockArchCollapsed:  true,
		inputA:             inA,
		inputB:             inB,
	}

	if len(st.Cache) > 0 {
		a.allConvs = a.applyOverlay(st.Cache, nil)
	}
	return a
}

func (m *App) isDockLayout() bool {
	return m.mode == ModeDock || m.width < 72
}

func (m *App) Init() tea.Cmd {
	return tea.Batch(m.refreshCmd(), m.pollControlCmd(), m.controlTickCmd(), m.animTickCmd())
}

func (m *App) animTickCmd() tea.Cmd {
	return tea.Tick(350*time.Millisecond, func(time.Time) tea.Msg {
		return animTickMsg{}
	})
}

func (m *App) controlTickCmd() tea.Cmd {
	return tea.Tick(2200*time.Millisecond, func(time.Time) tea.Msg {
		return controlTickMsg{}
	})
}

func (m *App) pollControlCmd() tea.Cmd {
	eng := m.canvasEng
	saRt := m.saRuntime
	selIdx := m.ctrlIdx
	return func() tea.Msg {
		saSnap := saRt.Snapshot()
		if saSnap.Router.RexBlock != "" {
			_, _, _ = superagent.StartSupervisorDaemon("")
		}
		saRt.SyncCanvasFromState(saSnap)
		st := eng.Poll()
		capOut := ""
		if len(st.Nodes) > 0 {
			if selIdx >= len(st.Nodes) {
				selIdx = 0
			}
			capOut, _ = eng.CaptureNodeOutput(st.Nodes[selIdx].ID)
		}
		return controlPollDoneMsg{state: st, saState: saSnap, capture: capOut}
	}
}

func (m *App) refreshCmd() tea.Cmd {
	reg := m.registry
	rex := m.rex
	return func() tea.Msg {
		convs, errs := reg.ListAll()
		live := rex.LiveBlockMap()
		var err error
		if len(errs) > 0 {
			err = errs[0]
		}
		return refreshDoneMsg{convs: convs, live: live, err: err}
	}
}

func (m *App) applyOverlay(raw []model.Conversation, live map[string]string) []model.Conversation {
	if live == nil {
		live = m.liveBlocks
	}
	validFolders := make(map[string]bool, len(m.state.Folders))
	for _, f := range m.state.Folders {
		validFolders[f.ID] = true
	}

	out := make([]model.Conversation, 0, len(raw))
	for _, c := range raw {
		// Ensure auto-naming & scheduled detection are always populated (even on cached items)
		if c.AutoTitle == "" {
			provider.EnrichNaming(&c)
		}
		if alias, ok := m.state.Aliases[c.Key]; ok && alias != "" {
			c.Alias = alias
		}
		if m.state.Pinned[c.Key] {
			c.Pinned = true
		}
		if m.state.Archived[c.Key] {
			c.Archived = true
		}
		if fid, ok := m.state.Assignments[c.Key]; ok && validFolders[fid] {
			c.FolderID = fid
		} else {
			c.FolderID = ""
		}
		if b, ok := m.state.Bindings[c.Key]; ok && b.BlockID != "" {
			if sessID, alive := live[b.BlockID]; alive {
				c.LiveBlock = b.BlockID
				c.LiveSess = sessID
			}
		}
		out = append(out, c)
	}
	sortConvs(out)
	return out
}

func sortConvs(convs []model.Conversation) {
	sort.SliceStable(convs, func(i, j int) bool {
		if convs[i].Pinned != convs[j].Pinned {
			return convs[i].Pinned
		}
		if convs[i].IsLive() != convs[j].IsLive() {
			return convs[i].IsLive()
		}
		return convs[i].UpdatedAt.After(convs[j].UpdatedAt)
	})
}

func (m *App) saveState() {
	m.state.LastAgent = m.activeAgent
	m.state.Cache = m.allConvs
	_ = store.Save(m.storePath, m.state)
}

func (m *App) foldersForAgent(ag model.AgentKind) []model.Folder {
	var out []model.Folder
	for _, f := range m.state.Folders {
		if f.Agent == "" || f.Agent == ag {
			out = append(out, f)
		}
	}
	return out
}

func (m *App) agentCounts() (agyCnt, cdxCnt int) {
	agySchedGroups := map[string]bool{}
	cdxSchedGroups := map[string]bool{}
	for _, c := range m.allConvs {
		if c.Archived {
			continue
		}
		if c.Agent == model.AgentAgy {
			if c.IsScheduled && c.FolderID == "" {
				if !agySchedGroups[c.ScheduleGroup] {
					agySchedGroups[c.ScheduleGroup] = true
					agyCnt++
				}
			} else {
				agyCnt++
			}
		} else if c.Agent == model.AgentCodex {
			if c.IsScheduled && c.FolderID == "" {
				if !cdxSchedGroups[c.ScheduleGroup] {
					cdxSchedGroups[c.ScheduleGroup] = true
					cdxCnt++
				}
			} else {
				cdxCnt++
			}
		}
	}
	return agyCnt, cdxCnt
}

func (m *App) matchesSearch(c model.Conversation) bool {
	q := strings.TrimSpace(strings.ToLower(m.searchInput.Value()))
	if q == "" {
		return true
	}
	hay := strings.ToLower(c.DisplayTitle() + " " + c.Title + " " + c.ScheduleGroup + " " + c.Cwd)
	for _, tok := range strings.Fields(q) {
		if !strings.Contains(hay, tok) {
			return false
		}
	}
	return true
}

// Level 2 sidebar entries strictly scoped to the active Agent.
func (m *App) sidebarEntries() []sidebarEntry {
	uncatCnt, archCnt := 0, 0
	schedGroups := map[string]bool{}
	folderCnts := make(map[string]int)

	for _, c := range m.allConvs {
		if c.Agent != m.activeAgent {
			continue
		}
		if c.Archived {
			archCnt++
			continue
		}
		if c.FolderID != "" {
			folderCnts[c.FolderID]++
		} else if c.IsScheduled {
			schedGroups[c.ScheduleGroup] = true
		} else {
			uncatCnt++
		}
	}

	var entries []sidebarEntry
	agentFolders := m.foldersForAgent(m.activeAgent)
	for _, f := range agentFolders {
		entries = append(entries, sidebarEntry{
			id:    f.ID,
			icon:  "📂",
			name:  f.Name,
			count: folderCnts[f.ID],
		})
	}
	if len(agentFolders) > 0 {
		entries = append(entries, sidebarEntry{isDivider: true})
	}
	entries = append(entries,
		sidebarEntry{id: "__uncat__", icon: "📥", name: "未归类", count: uncatCnt, isSystem: true},
	)
	if len(schedGroups) > 0 {
		entries = append(entries, sidebarEntry{id: "__sched__", icon: "⏱", name: "定时任务", count: len(schedGroups), isSystem: true})
	}
	entries = append(entries,
		sidebarEntry{id: "__archived__", icon: "🗄", name: "已归档", count: archCnt, isSystem: true},
	)
	return entries
}

func (m *App) activeFolderID() string {
	if m.isDockLayout() {
		rows := m.buildDockRows()
		if m.dockIdx >= 0 && m.dockIdx < len(rows) {
			r := rows[m.dockIdx]
			if r.isFolder && !strings.HasPrefix(r.folderID, "__") {
				return r.folderID
			}
			if !r.isFolder && r.folderID != "" && !strings.HasPrefix(r.folderID, "__") {
				return r.folderID
			}
		}
		return "__uncat__"
	}
	entries := m.sidebarEntries()
	if m.folderIdx >= 0 && m.folderIdx < len(entries) && !entries[m.folderIdx].isDivider {
		return entries[m.folderIdx].id
	}
	return "__uncat__"
}

func (m *App) activeCustomFolder() *model.Folder {
	fid := m.activeFolderID()
	for i := range m.state.Folders {
		if m.state.Folders[i].ID == fid {
			return &m.state.Folders[i]
		}
	}
	return nil
}

// buildListRows merges scheduled tasks by ScheduleGroup into collapsible group headers.
func (m *App) buildListRows(convs []model.Conversation, forceMergeSched bool) []listRow {
	sortConvs(convs)
	var rows []listRow
	schedMap := map[string][]model.Conversation{}
	var schedOrder []string

	for i := range convs {
		c := convs[i]
		if c.IsScheduled && (forceMergeSched || c.FolderID == "") {
			g := c.ScheduleGroup
			if g == "" {
				g = "定时任务"
			}
			if _, exists := schedMap[g]; !exists {
				schedOrder = append(schedOrder, g)
			}
			schedMap[g] = append(schedMap[g], c)
			continue
		}
		cc := c
		rows = append(rows, listRow{conv: &cc})
	}

	for _, g := range schedOrder {
		runs := schedMap[g]
		exp := m.expandedSched[g]
		rows = append(rows, listRow{
			isSchedGroup: true,
			groupName:    g,
			groupCount:   len(runs),
			groupRuns:    runs,
			expanded:     exp,
		})
		if exp {
			for i := range runs {
				rc := runs[i]
				rows = append(rows, listRow{isChildRun: true, conv: &rc})
			}
		}
	}
	return rows
}

func (m *App) visibleListRows() []listRow {
	fid := m.activeFolderID()
	var matched []model.Conversation
	for _, c := range m.allConvs {
		if c.Agent != m.activeAgent {
			continue
		}
		if !m.matchesSearch(c) {
			continue
		}
		switch fid {
		case "__uncat__":
			if c.Archived || c.FolderID != "" || c.IsScheduled {
				continue
			}
		case "__sched__":
			if c.Archived || !c.IsScheduled || c.FolderID != "" {
				continue
			}
		case "__archived__":
			if !c.Archived {
				continue
			}
		default:
			if c.Archived || c.FolderID != fid {
				continue
			}
		}
		matched = append(matched, c)
	}
	return m.buildListRows(matched, fid == "__sched__")
}

func (m *App) selectedListRow() *listRow {
	if m.isDockLayout() {
		rows := m.buildDockRows()
		if m.dockIdx >= 0 && m.dockIdx < len(rows) && rows[m.dockIdx].listItem != nil {
			cp := *rows[m.dockIdx].listItem
			return &cp
		}
		return nil
	}
	rows := m.visibleListRows()
	if m.convIdx >= 0 && m.convIdx < len(rows) {
		cp := rows[m.convIdx]
		return &cp
	}
	return nil
}

func (m *App) selectedConv() *model.Conversation {
	r := m.selectedListRow()
	if r == nil {
		return nil
	}
	if r.isSchedGroup && len(r.groupRuns) > 0 {
		cp := r.groupRuns[0]
		return &cp
	}
	if r.conv != nil {
		cp := *r.conv
		return &cp
	}
	return nil
}

func (m *App) moveFolderOptions() []moveOption {
	opts := []moveOption{{folderID: "", label: "📥 移出文件夹（回到未归类）"}}
	for _, f := range m.foldersForAgent(m.activeAgent) {
		opts = append(opts, moveOption{folderID: f.ID, label: "📂 " + f.Name})
	}
	return opts
}

func (m *App) switchAgent(ag model.AgentKind) {
	if m.activeAgent == ag {
		return
	}
	m.activeAgent = ag
	m.folderIdx = 0
	m.folderScroll = 0
	m.convIdx = 0
	m.convScroll = 0
	m.dockIdx = 0
	m.dockScroll = 0
	m.selectedKeys = map[string]bool{}
	m.saveState()
}

func (m *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case refreshDoneMsg:
		m.loading = false
		if msg.live != nil {
			m.liveBlocks = msg.live
		}
		if msg.convs != nil {
			m.allConvs = m.applyOverlay(msg.convs, m.liveBlocks)
			m.saveState()
		}
		if msg.err != nil {
			m.statusMsg = "部分刷新失败"
		}
		return m, nil

	case controlTickMsg:
		if m.topView == "control" {
			return m, tea.Batch(m.pollControlCmd(), m.controlTickCmd())
		}
		return m, m.controlTickCmd()

	case animTickMsg:
		if m.topView == "control" && !m.ctrlDetailOpen && !m.ctrlRunsOpen && !m.ctrlSupOpen && m.modal == modalNone {
			m.ctrlAnimFrame = (m.ctrlAnimFrame + 1) % 60
		}
		return m, m.animTickCmd()

	case controlPollDoneMsg:
		m.canvasState = msg.state
		m.saState = msg.saState
		m.ctrlCapture = msg.capture
		return m, nil

	case actionDoneMsg:
		m.statusMsg = msg.status
		if msg.quit {
			return m, tea.Quit
		}
		if msg.reload {
			m.loading = true
			return m, m.refreshCmd()
		}
		return m, nil

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		if m.modal != modalNone {
			return m.handleModalKey(msg)
		}
		if m.ctrlInboxTyping {
			return m.handleInboxInputKey(msg)
		}
		if m.ctrlArtTyping {
			return m.handleArtReviseKey(msg)
		}
		if m.ctrlFlyTyping {
			return m.handleFlyInputKey(msg)
		}
		if m.ctrlArchSearch {
			return m.handleArchSearchKey(msg)
		}
		if m.searchActive {
			return m.handleSearchKey(msg)
		}
		return m.handleMainKey(msg)
	}
	return m, nil
}

func (m *App) handleInboxInputKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.ctrlInboxTyping = false
		m.ctrlInboxInput.Blur()
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	case "enter":
		val := strings.TrimSpace(m.ctrlInboxInput.Value())
		m.ctrlInboxTyping = false
		m.ctrlInboxInput.Blur()
		if val == "" {
			return m, nil
		}
		items := m.pendingInboxItems()
		if len(items) == 0 {
			return m, nil
		}
		sel := items[clampInt(m.ctrlInboxIdx, 0, len(items)-1)]
		m.ctrlInboxInput.SetValue("")
		saRt := m.saRuntime
		m.statusMsg = fmt.Sprintf("正在向 %s 发送拍板结果...", sel.Codename)
		return m, func() tea.Msg {
			if err := saRt.ResolveDecision(sel.WorkerID, val); err != nil {
				return actionDoneMsg{status: "发送失败: " + err.Error()}
			}
			return actionDoneMsg{status: fmt.Sprintf("✓ 已将拍板结果发给 %s", sel.Codename), reload: true}
		}
	}
	var cmd tea.Cmd
	m.ctrlInboxInput, cmd = m.ctrlInboxInput.Update(msg)
	return m, cmd
}

func (m *App) handleFlyInputKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.ctrlFlyTyping = false
		m.ctrlFlyInput.Blur()
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	case "enter":
		val := strings.TrimSpace(m.ctrlFlyInput.Value())
		m.ctrlFlyTyping = false
		m.ctrlFlyInput.Blur()
		if val == "" {
			return m, nil
		}
		m.ctrlFlyInput.SetValue("")
		saRt := m.saRuntime
		m.statusMsg = "正在写入自进化飞轮并热同步在跑助手..."
		return m, func() tea.Msg {
			_, synced, err := saRt.LearnRule(superagent.LearnRequest{
				Scope:    "global",
				Kind:     "guardrail",
				Source:   "user_explicit",
				RuleText: val,
				HotSync:  true,
			})
			if err != nil {
				return actionDoneMsg{status: "写入飞轮失败: " + err.Error()}
			}
			return actionDoneMsg{status: fmt.Sprintf("✓ 已生效并同步当前总控对话及在跑助手（共 %d 处）", synced)}
		}
	}
	var cmd tea.Cmd
	m.ctrlFlyInput, cmd = m.ctrlFlyInput.Update(msg)
	return m, cmd
}

func (m *App) handleArtReviseKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.ctrlArtTyping = false
		m.ctrlArtInput.Blur()
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	case "enter":
		val := strings.TrimSpace(m.ctrlArtInput.Value())
		m.ctrlArtTyping = false
		m.ctrlArtInput.Blur()
		if val == "" {
			return m, nil
		}
		items := m.filteredArtifacts()
		if len(items) == 0 {
			return m, nil
		}
		sel := items[clampInt(m.ctrlArtIdx, 0, len(items)-1)]
		m.ctrlArtInput.SetValue("")
		saRt := m.saRuntime
		m.statusMsg = "正在把改稿指令发给 Chief Bot..."
		return m, func() tea.Msg {
			if err := saRt.RequestArtifactRevision(sel, val); err != nil {
				return actionDoneMsg{status: "发送改稿指令失败: " + err.Error()}
			}
			return actionDoneMsg{status: "✓ 已发送改稿指令给 Chief Bot"}
		}
	}
	var cmd tea.Cmd
	m.ctrlArtInput, cmd = m.ctrlArtInput.Update(msg)
	return m, cmd
}

func (m *App) handleArchSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "enter":
		m.ctrlArchSearch = false
		m.ctrlArchInput.Blur()
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	}
	var cmd tea.Cmd
	m.ctrlArchInput, cmd = m.ctrlArchInput.Update(msg)
	m.ctrlArchiveIdx = 0
	m.ctrlArchiveListTop = 0
	m.ctrlArchiveDetailSc = 0
	return m, cmd
}

func (m *App) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.searchActive = false
		m.searchInput.Blur()
		return m, nil
	case "enter":
		m.searchActive = false
		m.searchInput.Blur()
		m.focusPane = focusConvs
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	}
	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(msg)
	m.convIdx = 0
	m.convScroll = 0
	return m, cmd
}

func (m *App) handleMainKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "g" {
		if m.topView == "control" {
			m.topView = "hub"
		} else {
			m.topView = "control"
			return m, m.pollControlCmd()
		}
		return m, nil
	}
	if m.topView == "control" {
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "q":
			if m.mode == ModeTab || m.mode == ModeControlRoom {
				return m, nil
			}
			return m, tea.Quit
		case "esc", "backspace":
			if m.ctrlSupOpen {
				m.ctrlSupOpen = false
				return m, nil
			}
			if m.ctrlInboxOpen {
				m.ctrlInboxOpen = false
				m.ctrlInboxTyping = false
				m.ctrlInboxInput.Blur()
				return m, nil
			}
			if m.ctrlArchiveOpen {
				m.ctrlArchiveOpen = false
				m.ctrlArchSearch = false
				m.ctrlArchInput.Blur()
				return m, nil
			}
			if m.ctrlRunsOpen {
				m.ctrlRunsOpen = false
				return m, nil
			}
			if m.ctrlArtOpen {
				m.ctrlArtOpen = false
				return m, nil
			}
			if m.ctrlFlyOpen {
				m.ctrlFlyOpen = false
				return m, nil
			}
			if m.ctrlDetailOpen {
				m.ctrlDetailOpen = false
				m.ctrlDoneWorker = nil
				return m, nil
			}
			if m.mode == ModeTab || m.mode == ModeControlRoom {
				return m, nil
			}
			return m, tea.Quit
		case "/":
			if m.ctrlArchiveOpen {
				m.ctrlArchSearch = true
				m.ctrlArchInput.Focus()
				return m, nil
			}
			return m, nil
		case "i":
			if m.ctrlInboxOpen {
				m.ctrlInboxTyping = true
				m.ctrlInboxInput.Focus()
				return m, nil
			}
			return m, nil
		case "d":
			if m.ctrlFlyOpen {
				saRt := m.saRuntime
				m.statusMsg = "正在从历史项目实战蒸馏跨项目配方..."
				return m, func() tea.Msg {
					led, samples, err := saRt.DistillPlaybooksFromHistory()
					if err != nil {
						return actionDoneMsg{status: "蒸馏失败: " + err.Error()}
					}
					return actionDoneMsg{status: fmt.Sprintf("✓ 已从 %d 位助手实战中蒸馏 %d 个跨项目配方", samples, len(led.Playbooks))}
				}
			}
			if m.ctrlArchiveOpen {
				m.ctrlArchiveOpen = false
			} else if !m.ctrlDetailOpen && !m.ctrlSupOpen && !m.ctrlInboxOpen && !m.ctrlArtOpen {
				m.ctrlRunsOpen = false
				m.ctrlArchiveOpen = true
				m.ctrlArchiveDetailSc = 0
			}
			return m, nil
		case "pgup", "[":
			if m.ctrlArchiveOpen {
				m.ctrlArchiveDetailSc = maxInt(0, m.ctrlArchiveDetailSc-6)
				return m, nil
			}
			if m.ctrlRunsOpen {
				m.ctrlRunDetailSc = maxInt(0, m.ctrlRunDetailSc-6)
				return m, nil
			}
			if m.ctrlArtOpen {
				items := m.filteredArtifacts()
				if len(items) > 0 {
					m.ctrlArtIdx = clampInt(m.ctrlArtIdx-6, 0, len(items)-1)
				}
				return m, nil
			}
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					m.ctrlFlyIdx = clampInt(m.ctrlFlyIdx-6, 0, len(rows)-1)
				}
				return m, nil
			}
			return m, nil
		case "pgdown", "]":
			if m.ctrlArchiveOpen {
				m.ctrlArchiveDetailSc += 6
				return m, nil
			}
			if m.ctrlRunsOpen {
				m.ctrlRunDetailSc += 6
				return m, nil
			}
			if m.ctrlArtOpen {
				items := m.filteredArtifacts()
				if len(items) > 0 {
					m.ctrlArtIdx = clampInt(m.ctrlArtIdx+6, 0, len(items)-1)
				}
				return m, nil
			}
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					m.ctrlFlyIdx = clampInt(m.ctrlFlyIdx+6, 0, len(rows)-1)
				}
				return m, nil
			}
			return m, nil
		case "0":
			if !m.ctrlDetailOpen && !m.ctrlRunsOpen && !m.ctrlSupOpen && !m.ctrlArchiveOpen {
				m.canvasPos = nil
				m.statusMsg = "已复位画布排版"
			}
			return m, nil
		case "up", "k", "left", "h":
			if m.ctrlInboxOpen {
				items := m.pendingInboxItems()
				if len(items) > 0 {
					m.ctrlInboxIdx = clampInt(m.ctrlInboxIdx-1, 0, len(items)-1)
				}
				return m, nil
			}
			if m.ctrlArchiveOpen {
				arch := m.archivedWorkers()
				if len(arch) > 0 {
					m.ctrlArchiveIdx = clampInt(m.ctrlArchiveIdx-1, 0, len(arch)-1)
					m.ctrlArchiveDetailSc = 0
				}
				return m, nil
			}
			if m.ctrlRunsOpen {
				rows := m.runTreeRows()
				if len(rows) > 0 {
					m.ctrlRunIdx = clampInt(m.ctrlRunIdx-1, 0, len(rows)-1)
					m.ctrlRunDetailSc = 0
				}
				return m, nil
			}
			if m.ctrlArtOpen {
				items := m.filteredArtifacts()
				if len(items) > 0 {
					m.ctrlArtIdx = clampInt(m.ctrlArtIdx-1, 0, len(items)-1)
				}
				return m, nil
			}
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					m.ctrlFlyIdx = clampInt(m.ctrlFlyIdx-1, 0, len(rows)-1)
				}
				return m, nil
			}
			if len(m.canvasState.Nodes) > 0 {
				m.ctrlIdx = clampInt(m.ctrlIdx-1, 0, len(m.canvasState.Nodes)-1)
				m.ctrlLogOffset = 0
				return m, m.pollControlCmd()
			}
			return m, nil
		case "down", "j", "right", "l":
			if m.ctrlInboxOpen {
				items := m.pendingInboxItems()
				if len(items) > 0 {
					m.ctrlInboxIdx = clampInt(m.ctrlInboxIdx+1, 0, len(items)-1)
				}
				return m, nil
			}
			if m.ctrlArchiveOpen {
				arch := m.archivedWorkers()
				if len(arch) > 0 {
					m.ctrlArchiveIdx = clampInt(m.ctrlArchiveIdx+1, 0, len(arch)-1)
					m.ctrlArchiveDetailSc = 0
				}
				return m, nil
			}
			if m.ctrlRunsOpen {
				rows := m.runTreeRows()
				if len(rows) > 0 {
					m.ctrlRunIdx = clampInt(m.ctrlRunIdx+1, 0, len(rows)-1)
					m.ctrlRunDetailSc = 0
				}
				return m, nil
			}
			if m.ctrlArtOpen {
				items := m.filteredArtifacts()
				if len(items) > 0 {
					m.ctrlArtIdx = clampInt(m.ctrlArtIdx+1, 0, len(items)-1)
				}
				return m, nil
			}
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					m.ctrlFlyIdx = clampInt(m.ctrlFlyIdx+1, 0, len(rows)-1)
				}
				return m, nil
			}
			if len(m.canvasState.Nodes) > 0 {
				m.ctrlIdx = clampInt(m.ctrlIdx+1, 0, len(m.canvasState.Nodes)-1)
				m.ctrlLogOffset = 0
				return m, m.pollControlCmd()
			}
			return m, nil
		case "e":
			if m.ctrlArtOpen {
				if len(m.filteredArtifacts()) > 0 {
					m.ctrlArtTyping = true
					m.ctrlArtInput.Focus()
				}
				return m, nil
			}
			if m.ctrlFlyOpen {
				m.ctrlFlyTyping = true
				m.ctrlFlyInput.Focus()
				return m, nil
			}
			return m, nil
		case "v":
			m.ctrlFlyOpen = !m.ctrlFlyOpen
			if m.ctrlFlyOpen {
				m.ctrlDetailOpen = false
				m.ctrlInboxOpen = false
				m.ctrlArchiveOpen = false
				m.ctrlRunsOpen = false
				m.ctrlArtOpen = false
				m.ctrlSupOpen = false
				m.ctrlFlyIdx = 0
				m.ctrlFlyTop = 0
			}
			return m, nil
		case "p":
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					sel := rows[clampInt(m.ctrlFlyIdx, 0, len(rows)-1)]
					if sel.kind == "rule" && sel.rule != nil && sel.rule.Scope == "project" {
						id := sel.rule.ID
						saRt := m.saRuntime
						return m, func() tea.Msg {
							if _, err := saRt.PromoteRuleToGlobal(id); err != nil {
								return actionDoneMsg{status: "晋升失败: " + err.Error()}
							}
							return actionDoneMsg{status: "✓ 已晋升为全局跨项目准则"}
						}
					}
				}
				return m, nil
			}
			return m, nil
		case " ":
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					sel := rows[clampInt(m.ctrlFlyIdx, 0, len(rows)-1)]
					if sel.kind == "rule" && sel.rule != nil {
						id := sel.rule.ID
						saRt := m.saRuntime
						return m, func() tea.Msg {
							if _, err := saRt.ToggleFlywheelRule(id); err != nil {
								return actionDoneMsg{status: "切换失败: " + err.Error()}
							}
							return actionDoneMsg{status: "✓ 已切换准则开关状态"}
						}
					}
				}
				return m, nil
			}
			return m, nil
		case "o":
			if m.ctrlFlyOpen {
				saRt := m.saRuntime
				m.statusMsg = "正在执行系统自迭代巡检与瘦身优化..."
				return m, func() tea.Msg {
					rep, err := saRt.RunAutonomousSelfOptimization(true)
					if err != nil {
						return actionDoneMsg{status: "自迭代巡检失败: " + err.Error()}
					}
					return actionDoneMsg{status: fmt.Sprintf("✓ 自迭代完成：清死账 %d · 去重 %d · 窗口瘦身至 %d 字", len(rep.ZombiesCleaned), rep.RulesDeduplicated, rep.CompactAnchorChars), reload: true}
				}
			}
			if m.ctrlArtOpen {
				items := m.filteredArtifacts()
				if len(items) > 0 {
					sel := items[clampInt(m.ctrlArtIdx, 0, len(items)-1)]
					saRt := m.saRuntime
					m.statusMsg = "正在发给 Chief Bot 转为 Open Artifacts..."
					return m, func() tea.Msg {
						if err := saRt.ConvertArtifactToOpenArtifacts(sel); err != nil {
							return actionDoneMsg{status: "转换指令发送失败: " + err.Error()}
						}
						return actionDoneMsg{status: "✓ 已派发转 Open Artifacts 交互作品"}
					}
				}
				return m, nil
			}
			return m, nil
		case "r":
			m.ctrlRunsOpen = !m.ctrlRunsOpen
			if m.ctrlRunsOpen {
				m.ctrlDetailOpen = false
				m.ctrlInboxOpen = false
				m.ctrlArchiveOpen = false
				m.ctrlArtOpen = false
				m.ctrlFlyOpen = false
				m.saRuns = m.saRuntime.ListRuns()
				m.ctrlRunIdx = 0
				m.ctrlRunDetailSc = 0
			}
			return m, nil
		case "a":
			m.ctrlArtOpen = !m.ctrlArtOpen
			if m.ctrlArtOpen {
				m.ctrlDetailOpen = false
				m.ctrlInboxOpen = false
				m.ctrlArchiveOpen = false
				m.ctrlRunsOpen = false
				m.ctrlSupOpen = false
				m.ctrlFlyOpen = false
				m.saRuns = m.saRuntime.ListRuns()
				m.ctrlArtIdx = 0
				m.ctrlArtListTop = 0
			}
			return m, nil
		case "enter":
			if m.ctrlFlyOpen {
				return m, nil
			}
			if m.ctrlArtOpen {
				items := m.filteredArtifacts()
				if len(items) > 0 {
					target := items[clampInt(m.ctrlArtIdx, 0, len(items)-1)].Target
					return m, func() tea.Msg {
						if err := superagent.OpenArtifact(target); err != nil {
							return actionDoneMsg{status: "打开产物失败: " + err.Error()}
						}
						return actionDoneMsg{status: "↗ 已打开产物"}
					}
				}
				return m, nil
			}
			if m.ctrlRunsOpen {
				rows := m.runTreeRows()
				if len(rows) > 0 {
					idx := clampInt(m.ctrlRunIdx, 0, len(rows)-1)
					if rows[idx].isFolder {
						if m.ctrlRunCollapsed == nil {
							m.ctrlRunCollapsed = make(map[string]bool)
						}
						m.ctrlRunCollapsed[rows[idx].project] = !m.ctrlRunCollapsed[rows[idx].project]
					}
				}
				return m, nil
			}
			if !m.ctrlDetailOpen {
				m.ctrlDetailOpen = true
				m.ctrlLogOffset = 0
				return m, m.pollControlCmd()
			}
			return m, m.focusControlNodeCmd()
		case "n":
			return m, m.openDispatchWorkerModal()
		case "s":
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					sel := rows[clampInt(m.ctrlFlyIdx, 0, len(rows)-1)]
					if sel.kind == "rule" && sel.rule != nil {
						id := sel.rule.ID
						saRt := m.saRuntime
						m.statusMsg = "正在推送到当前 #00 总控对话并索取领悟回执..."
						return m, func() tea.Msg {
							_, n, err := saRt.SyncRuleToConversation(id)
							if err != nil {
								return actionDoneMsg{status: "同步失败: " + err.Error()}
							}
							return actionDoneMsg{status: fmt.Sprintf("✓ 已送达当前对话与 %d 个节点，等待总控领悟回执", n)}
						}
					}
				}
				return m, nil
			}
			return m, m.openSteerNodeModal()
		case "x":
			return m, m.closeControlNodeCmd()
		case "y":
			return m, m.approveControlNodeCmd()
		case "R":
			m.statusMsg = "正在刷新..."
			return m, m.pollControlCmd()
		}
		return m, nil
	}
	switch msg.String() {
	case "ctrl+c", "q":
		if m.mode == ModeTab || m.mode == ModeControlRoom {
			return m, nil
		}
		return m, tea.Quit
	case "esc":
		if m.searchInput.Value() != "" {
			m.searchInput.SetValue("")
			m.convIdx = 0
			return m, nil
		}
		if len(m.selectedKeys) > 0 {
			m.selectedKeys = map[string]bool{}
			return m, nil
		}
		if m.mode == ModeFloating {
			return m, tea.Quit
		}
		return m, nil
	case "/":
		m.searchActive = true
		m.searchInput.Focus()
		return m, textinput.Blink
	case "1":
		m.switchAgent(model.AgentAgy)
		return m, nil
	case "2":
		m.switchAgent(model.AgentCodex)
		return m, nil
	case "tab":
		if m.activeAgent == model.AgentAgy {
			m.switchAgent(model.AgentCodex)
		} else {
			m.switchAgent(model.AgentAgy)
		}
		return m, nil
	case "R":
		m.loading = true
		m.statusMsg = "正在刷新..."
		return m, m.refreshCmd()
	case "up", "k":
		m.moveCursor(-1)
		return m, nil
	case "down", "j":
		m.moveCursor(1)
		return m, nil
	case "left", "h":
		if !m.isDockLayout() {
			m.focusPane = focusFolders
		}
		return m, nil
	case "right", "l":
		if !m.isDockLayout() {
			m.focusPane = focusConvs
		}
		return m, nil
	case "enter":
		if m.isDockLayout() {
			return m.activateDockRow()
		}
		if m.focusPane == focusFolders {
			m.focusPane = focusConvs
			return m, nil
		}
		return m.activateSelectedListRow()
	case " ":
		if r := m.selectedListRow(); r != nil && !r.isSchedGroup && r.conv != nil {
			if m.selectedKeys[r.conv.Key] {
				delete(m.selectedKeys, r.conv.Key)
			} else {
				m.selectedKeys[r.conv.Key] = true
			}
		}
		return m, nil
	case "F":
		return m, m.openNewFolderModal()
	case "n":
		return m, m.openNewChatModal()
	case "m":
		return m, m.openMoveModal()
	case "r":
		if !m.isDockLayout() && m.focusPane == focusFolders && m.activeCustomFolder() != nil {
			return m, m.openRenameFolderModal()
		}
		return m, m.openRenameConvModal()
	case "p":
		return m, m.togglePin()
	case "d":
		if !m.isDockLayout() && m.focusPane == focusFolders && m.activeCustomFolder() != nil {
			m.modal = modalDeleteFolder
			m.modalIdx = 0
			return m, nil
		}
		if m.selectedConv() != nil {
			m.modal = modalDeleteConv
			m.modalIdx = 0
		}
		return m, nil
	case "L":
		if m.mode == ModeFloating {
			return m, m.dockSidebarCmd()
		}
		return m, nil
	}
	return m, nil
}

func (m *App) activateSelectedListRow() (tea.Model, tea.Cmd) {
	r := m.selectedListRow()
	if r == nil {
		return m, nil
	}
	if r.isSchedGroup {
		m.expandedSched[r.groupName] = !m.expandedSched[r.groupName]
		return m, nil
	}
	return m, m.openSelectedConvCmd()
}

func (m *App) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.modal != modalNone {
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			for _, h := range m.hits {
				if msg.Y == h.y && msg.X >= h.xStart && msg.X < h.xEnd {
					return m.dispatchModalHit(h)
				}
			}
			// Click outside modal box dismisses it
			if m.modalBoxW > 0 && (msg.X < m.modalBoxX || msg.X >= m.modalBoxX+m.modalBoxW || msg.Y < m.modalBoxY || msg.Y >= m.modalBoxY+m.modalBoxH) {
				m.modal = modalNone
				m.modalErr = ""
			}
		}
		return m, nil
	}

	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if m.topView == "control" {
			if m.ctrlArchiveOpen {
				if msg.X < m.ctrlArchiveSplitX {
					arch := m.archivedWorkers()
					if len(arch) > 0 {
						m.ctrlArchiveListTop = maxInt(0, m.ctrlArchiveListTop-3)
						m.ctrlArchiveIdx = clampInt(m.ctrlArchiveIdx-3, 0, len(arch)-1)
						m.ctrlArchiveDetailSc = 0
					}
				} else {
					m.ctrlArchiveDetailSc = maxInt(0, m.ctrlArchiveDetailSc-3)
				}
				return m, nil
			}
			if m.ctrlRunsOpen {
				if msg.X < m.ctrlRunSplitX {
					rows := m.runTreeRows()
					if len(rows) > 0 {
						m.ctrlRunIdx = clampInt(m.ctrlRunIdx-1, 0, len(rows)-1)
						m.ctrlRunDetailSc = 0
					}
				} else {
					m.ctrlRunDetailSc = maxInt(0, m.ctrlRunDetailSc-3)
				}
				return m, nil
			}
			if m.ctrlArtOpen {
				items := m.filteredArtifacts()
				if len(items) > 0 {
					m.ctrlArtIdx = clampInt(m.ctrlArtIdx-3, 0, len(items)-1)
				}
				return m, nil
			}
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					m.ctrlFlyIdx = clampInt(m.ctrlFlyIdx-2, 0, len(rows)-1)
				}
				return m, nil
			}
			m.ctrlLogOffset += 3
			return m, nil
		}
		m.moveCursor(-2)
		return m, nil
	case tea.MouseButtonWheelDown:
		if m.topView == "control" {
			if m.ctrlArchiveOpen {
				if msg.X < m.ctrlArchiveSplitX {
					arch := m.archivedWorkers()
					if len(arch) > 0 {
						m.ctrlArchiveListTop = minInt(maxInt(0, len(arch)-1), m.ctrlArchiveListTop+3)
						m.ctrlArchiveIdx = clampInt(m.ctrlArchiveIdx+3, 0, len(arch)-1)
						m.ctrlArchiveDetailSc = 0
					}
				} else {
					m.ctrlArchiveDetailSc += 3
				}
				return m, nil
			}
			if m.ctrlRunsOpen {
				if msg.X < m.ctrlRunSplitX {
					rows := m.runTreeRows()
					if len(rows) > 0 {
						m.ctrlRunIdx = clampInt(m.ctrlRunIdx+1, 0, len(rows)-1)
						m.ctrlRunDetailSc = 0
					}
				} else {
					m.ctrlRunDetailSc += 3
				}
				return m, nil
			}
			if m.ctrlArtOpen {
				items := m.filteredArtifacts()
				if len(items) > 0 {
					m.ctrlArtIdx = clampInt(m.ctrlArtIdx+3, 0, len(items)-1)
				}
				return m, nil
			}
			if m.ctrlFlyOpen {
				_, rows := m.flywheelRows()
				if len(rows) > 0 {
					m.ctrlFlyIdx = clampInt(m.ctrlFlyIdx+2, 0, len(rows)-1)
				}
				return m, nil
			}
			m.ctrlLogOffset = maxInt(0, m.ctrlLogOffset-3)
			return m, nil
		}
		m.moveCursor(2)
		return m, nil
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	for _, h := range m.hits {
		if msg.Y == h.y && msg.X >= h.xStart && msg.X < h.xEnd {
			return m.dispatchHit(h)
		}
	}
	return m, nil
}

func (m *App) dispatchHit(h hitRegion) (tea.Model, tea.Cmd) {
	if h.action != "focus_search" && m.searchActive {
		m.searchActive = false
		m.searchInput.Blur()
	}

	switch h.action {
	case "top_view":
		m.topView = h.arg
		if m.topView == "control" {
			return m, m.pollControlCmd()
		}
		return m, nil
	case "toggle_top_view":
		if m.topView == "control" {
			m.topView = "hub"
			return m, nil
		}
		m.topView = "control"
		return m, m.pollControlCmd()
	case "select_ctrl":
		idx, _ := strconv.Atoi(h.arg)
		m.ctrlIdx = idx
		m.ctrlDoneWorker = nil
		m.ctrlDetailOpen = true
		m.ctrlArchiveOpen = false
		m.ctrlLogOffset = 0
		return m, m.pollControlCmd()
	case "back_canvas":
		m.ctrlDetailOpen = false
		m.ctrlRunsOpen = false
		m.ctrlArtOpen = false
		m.ctrlFlyOpen = false
		m.ctrlSupOpen = false
		m.ctrlArchiveOpen = false
		m.ctrlInboxOpen = false
		m.ctrlInboxTyping = false
		m.ctrlArchSearch = false
		m.ctrlInboxInput.Blur()
		m.ctrlArchInput.Blur()
		m.ctrlDoneWorker = nil
		return m, nil
	case "toggle_inbox":
		m.ctrlInboxOpen = !m.ctrlInboxOpen
		if m.ctrlInboxOpen {
			m.ctrlDetailOpen = false
			m.ctrlRunsOpen = false
			m.ctrlArtOpen = false
			m.ctrlFlyOpen = false
			m.ctrlSupOpen = false
			m.ctrlArchiveOpen = false
			m.ctrlArchSearch = false
			m.ctrlArchInput.Blur()
		}
		return m, nil
	case "select_inbox":
		idx, _ := strconv.Atoi(h.arg)
		m.ctrlInboxIdx = idx
		m.ctrlInboxTyping = false
		m.ctrlInboxInput.Blur()
		return m, nil
	case "inbox_focus_input":
		m.ctrlInboxTyping = true
		m.ctrlInboxInput.Focus()
		return m, nil
	case "inbox_approve":
		saRt := m.saRuntime
		wid := h.arg
		m.statusMsg = "正在批准权限..."
		return m, func() tea.Msg {
			if err := saRt.ApproveWorker(wid); err != nil {
				return actionDoneMsg{status: "批准失败: " + err.Error()}
			}
			return actionDoneMsg{status: "✓ 已允许继续执行", reload: true}
		}
	case "inbox_reject":
		saRt := m.saRuntime
		wid := h.arg
		m.statusMsg = "正在拒绝操作..."
		return m, func() tea.Msg {
			if err := saRt.RejectWorker(wid); err != nil {
				return actionDoneMsg{status: "拒绝失败: " + err.Error()}
			}
			return actionDoneMsg{status: "✕ 已拒绝该操作", reload: true}
		}
	case "inbox_recommend":
		saRt := m.saRuntime
		wid := h.arg
		m.statusMsg = "正在按推荐方案放行..."
		return m, func() tea.Msg {
			if err := saRt.ResolveDecision(wid, "同意按你的推荐方案直接执行"); err != nil {
				return actionDoneMsg{status: "发送失败: " + err.Error()}
			}
			return actionDoneMsg{status: "✓ 已按推荐方案放行继续执行", reload: true}
		}
	case "toggle_archive":
		m.ctrlArchiveOpen = !m.ctrlArchiveOpen
		if m.ctrlArchiveOpen {
			m.ctrlDetailOpen = false
			m.ctrlRunsOpen = false
			m.ctrlArtOpen = false
			m.ctrlFlyOpen = false
			m.ctrlSupOpen = false
			m.ctrlInboxOpen = false
			m.ctrlArchiveDetailSc = 0
		}
		return m, nil
	case "open_archive", "toggle_done_drawer":
		m.ctrlArchiveOpen = true
		m.ctrlDetailOpen = false
		m.ctrlRunsOpen = false
		m.ctrlArtOpen = false
		m.ctrlFlyOpen = false
		m.ctrlSupOpen = false
		m.ctrlInboxOpen = false
		m.ctrlArchiveDetailSc = 0
		return m, nil
	case "arch_status":
		m.ctrlArchStatus = h.arg
		m.ctrlArchiveIdx = 0
		m.ctrlArchiveListTop = 0
		m.ctrlArchiveDetailSc = 0
		return m, nil
	case "arch_project":
		if m.ctrlArchProject == h.arg {
			m.ctrlArchProject = ""
		} else {
			m.ctrlArchProject = h.arg
		}
		m.ctrlArchiveIdx = 0
		m.ctrlArchiveListTop = 0
		m.ctrlArchiveDetailSc = 0
		return m, nil
	case "arch_focus_search":
		m.ctrlArchSearch = true
		m.ctrlArchInput.Focus()
		return m, nil
	case "arch_clear_search":
		m.ctrlArchInput.SetValue("")
		m.ctrlArchSearch = false
		m.ctrlArchInput.Blur()
		m.ctrlArchiveIdx = 0
		m.ctrlArchiveListTop = 0
		m.ctrlArchiveDetailSc = 0
		return m, nil
	case "open_artifact":
		target := h.arg
		return m, func() tea.Msg {
			if err := superagent.OpenArtifact(target); err != nil {
				return actionDoneMsg{status: "打开失败: " + err.Error()}
			}
			return actionDoneMsg{status: "↗ 已打开产物"}
		}
	case "retry_worker", "retry_worker_agy", "retry_worker_codex":
		saRt := m.saRuntime
		wid := h.arg
		overrideAg := ""
		if h.action == "retry_worker_agy" {
			overrideAg = "agy"
		} else if h.action == "retry_worker_codex" {
			overrideAg = "codex"
		}
		m.statusMsg = "正在重新派发..."
		return m, func() tea.Msg {
			w, err := saRt.RetryWorker(wid, overrideAg)
			if err != nil {
				return actionDoneMsg{status: "重试失败: " + err.Error()}
			}
			if w.Status == superagent.WorkerQueued {
				return actionDoneMsg{status: fmt.Sprintf("⏳ 已重新排入队列 %s %s (%s)", w.Codename, w.Role, strings.ToUpper(w.Agent)), reload: true}
			}
			return actionDoneMsg{status: fmt.Sprintf("✓ 已重新启动 %s %s (%s)", w.Codename, w.Role, strings.ToUpper(w.Agent)), reload: true}
		}
	case "select_archive":
		idx, _ := strconv.Atoi(h.arg)
		arch := m.archivedWorkers()
		if idx >= 0 && idx < len(arch) {
			m.ctrlArchiveIdx = idx
			m.ctrlArchiveDetailSc = 0
		}
		return m, nil
	case "cancel_queued":
		saRt := m.saRuntime
		wid := h.arg
		m.statusMsg = "正在取消排队任务..."
		return m, func() tea.Msg {
			w, err := saRt.CancelQueuedWorker(wid)
			if err != nil {
				return actionDoneMsg{status: "取消失败: " + err.Error()}
			}
			return actionDoneMsg{status: fmt.Sprintf("✓ 已取消排队 %s %s", w.Codename, w.Role), reload: true}
		}
	case "prune_stopped":
		eng := m.canvasEng
		saRt := m.saRuntime
		m.statusMsg = "正在清理已停下节点..."
		return m, func() tea.Msg {
			pruned := 0
			if eng != nil {
				pruned += eng.PruneStoppedWorkers()
			}
			reclaimed := 0
			if saRt != nil {
				reclaimed = saRt.AutoRelieveMemory()
			}
			total := pruned
			if reclaimed > total {
				total = reclaimed
			}
			return actionDoneMsg{status: fmt.Sprintf("✓ 已清理 %d 个已停下节点", total), reload: true}
		}
	case "reset_canvas_layout":
		m.canvasPos = nil
		m.statusMsg = "已复位画布排版"
		return m, nil
	case "inspect_done_worker":
		for i := range m.saState.Workers {
			if m.saState.Workers[i].ID == h.arg {
				cp := m.saState.Workers[i]
				m.ctrlDoneWorker = &cp
				m.ctrlDetailOpen = true
				m.ctrlSupOpen = false
				m.ctrlRunsOpen = false
				m.ctrlArchiveOpen = false
				return m, nil
			}
		}
		return m, nil
	case "open_supervisor":
		m.ctrlSupOpen = true
		m.ctrlDetailOpen = false
		m.ctrlRunsOpen = false
		m.ctrlArchiveOpen = false
		return m, m.pollControlCmd()
	case "gc_workers":
		saRt := m.saRuntime
		m.statusMsg = "正在执行自动减压..."
		return m, func() tea.Msg {
			n := saRt.AutoRelieveMemory()
			return actionDoneMsg{status: fmt.Sprintf("✓ 已自动停掉 %d 个不必要窗格释放内存", n), reload: true}
		}
	case "toggle_runs":
		if m.ctrlRunsOpen || m.ctrlArchiveOpen {
			m.ctrlRunsOpen = false
			m.ctrlArchiveOpen = false
			return m, nil
		}
		m.ctrlRunsOpen = true
		m.ctrlDetailOpen = false
		m.ctrlSupOpen = false
		m.ctrlInboxOpen = false
		m.ctrlArchiveOpen = false
		m.ctrlArtOpen = false
		m.ctrlFlyOpen = false
		m.saRuns = m.saRuntime.ListRuns()
		m.ctrlRunIdx = 0
		m.ctrlRunDetailSc = 0
		return m, nil
	case "show_runs_overview":
		m.ctrlRunsOpen = true
		m.ctrlArchiveOpen = false
		m.ctrlDetailOpen = false
		m.ctrlSupOpen = false
		m.ctrlInboxOpen = false
		m.ctrlArtOpen = false
		m.ctrlFlyOpen = false
		m.saRuns = m.saRuntime.ListRuns()
		return m, nil
	case "show_runs_workers":
		m.ctrlArchiveOpen = true
		m.ctrlRunsOpen = false
		m.ctrlDetailOpen = false
		m.ctrlSupOpen = false
		m.ctrlInboxOpen = false
		m.ctrlArtOpen = false
		m.ctrlFlyOpen = false
		m.ctrlArchiveDetailSc = 0
		return m, nil
	case "toggle_artifacts":
		m.ctrlArtOpen = !m.ctrlArtOpen
		if m.ctrlArtOpen {
			m.ctrlDetailOpen = false
			m.ctrlSupOpen = false
			m.ctrlInboxOpen = false
			m.ctrlArchiveOpen = false
			m.ctrlRunsOpen = false
			m.ctrlFlyOpen = false
			m.saRuns = m.saRuntime.ListRuns()
			m.ctrlArtIdx = 0
			m.ctrlArtListTop = 0
		}
		return m, nil
	case "toggle_flywheel":
		m.ctrlFlyOpen = !m.ctrlFlyOpen
		if m.ctrlFlyOpen {
			m.ctrlDetailOpen = false
			m.ctrlSupOpen = false
			m.ctrlInboxOpen = false
			m.ctrlArchiveOpen = false
			m.ctrlRunsOpen = false
			m.ctrlArtOpen = false
			m.ctrlFlyIdx = 0
			m.ctrlFlyTop = 0
		}
		return m, nil
	case "fly_tab":
		m.ctrlFlyTab = h.arg
		m.ctrlFlyIdx = 0
		m.ctrlFlyTop = 0
		return m, nil
	case "select_fly":
		idx, _ := strconv.Atoi(h.arg)
		_, rows := m.flywheelRows()
		if idx >= 0 && idx < len(rows) {
			m.ctrlFlyIdx = idx
		}
		return m, nil
	case "fly_new_rule":
		m.ctrlFlyTyping = true
		m.ctrlFlyInput.Focus()
		return m, nil
	case "fly_distill":
		saRt := m.saRuntime
		m.statusMsg = "正在从历史项目蒸馏跨项目配方..."
		return m, func() tea.Msg {
			led, samples, err := saRt.DistillPlaybooksFromHistory()
			if err != nil {
				return actionDoneMsg{status: "蒸馏失败: " + err.Error()}
			}
			return actionDoneMsg{status: fmt.Sprintf("✓ 已从 %d 位历史助手蒸馏 %d 套配方", samples, len(led.Playbooks))}
		}
	case "fly_toggle":
		saRt := m.saRuntime
		id := h.arg
		return m, func() tea.Msg {
			if _, err := saRt.ToggleFlywheelRule(id); err != nil {
				return actionDoneMsg{status: "切换失败: " + err.Error()}
			}
			return actionDoneMsg{status: "✓ 已切换准则开关"}
		}
	case "fly_promote":
		saRt := m.saRuntime
		id := h.arg
		return m, func() tea.Msg {
			if _, err := saRt.PromoteRuleToGlobal(id); err != nil {
				return actionDoneMsg{status: "晋升失败: " + err.Error()}
			}
			return actionDoneMsg{status: "✓ 已晋升为全局跨项目准则"}
		}
	case "fly_sync_rule":
		saRt := m.saRuntime
		id := h.arg
		m.statusMsg = "正在推送到当前 #00 总控对话并索取领悟回执..."
		return m, func() tea.Msg {
			_, n, err := saRt.SyncRuleToConversation(id)
			if err != nil {
				return actionDoneMsg{status: "同步失败: " + err.Error()}
			}
			return actionDoneMsg{status: fmt.Sprintf("✓ 已送达当前对话与 %d 个节点，等待总控领悟回执", n)}
		}
	case "fly_self_evolve":
		saRt := m.saRuntime
		m.statusMsg = "正在执行系统自迭代巡检与瘦身优化..."
		return m, func() tea.Msg {
			rep, err := saRt.RunAutonomousSelfOptimization(true)
			if err != nil {
				return actionDoneMsg{status: "自迭代巡检失败: " + err.Error()}
			}
			return actionDoneMsg{status: fmt.Sprintf("✓ 自迭代完成：清死账 %d · 去重 %d · 窗口瘦身至 %d 字", len(rep.ZombiesCleaned), rep.RulesDeduplicated, rep.CompactAnchorChars), reload: true}
		}
	case "art_cat":
		m.ctrlArtCat = h.arg
		m.ctrlArtIdx = 0
		m.ctrlArtListTop = 0
		return m, nil
	case "select_art":
		idx, _ := strconv.Atoi(h.arg)
		items := m.filteredArtifacts()
		if idx >= 0 && idx < len(items) {
			m.ctrlArtIdx = idx
		}
		return m, nil
	case "art_revise":
		if len(m.filteredArtifacts()) > 0 {
			m.ctrlArtTyping = true
			m.ctrlArtInput.Focus()
		}
		return m, nil
	case "art_to_open_artifacts":
		items := m.filteredArtifacts()
		if len(items) > 0 {
			sel := items[clampInt(m.ctrlArtIdx, 0, len(items)-1)]
			saRt := m.saRuntime
			m.statusMsg = "正在发给 Chief Bot 转为 Open Artifacts..."
			return m, func() tea.Msg {
				if err := saRt.ConvertArtifactToOpenArtifacts(sel); err != nil {
					return actionDoneMsg{status: "转换指令发送失败: " + err.Error()}
				}
				return actionDoneMsg{status: "✓ 已派发转 Open Artifacts 交互作品"}
			}
		}
		return m, nil
	case "select_run":
		idx, _ := strconv.Atoi(h.arg)
		rows := m.runTreeRows()
		if idx >= 0 && idx < len(rows) {
			if rows[idx].isFolder && m.ctrlRunIdx == idx {
				if m.ctrlRunCollapsed == nil {
					m.ctrlRunCollapsed = make(map[string]bool)
				}
				m.ctrlRunCollapsed[rows[idx].project] = !m.ctrlRunCollapsed[rows[idx].project]
			}
			m.ctrlRunIdx = idx
			m.ctrlRunDetailSc = 0
		}
		return m, nil
	case "prev_ctrl":
		if len(m.canvasState.Nodes) > 0 {
			m.ctrlIdx = (m.ctrlIdx - 1 + len(m.canvasState.Nodes)) % len(m.canvasState.Nodes)
			m.ctrlLogOffset = 0
			return m, m.pollControlCmd()
		}
		return m, nil
	case "next_ctrl":
		if len(m.canvasState.Nodes) > 0 {
			m.ctrlIdx = (m.ctrlIdx + 1) % len(m.canvasState.Nodes)
			m.ctrlLogOffset = 0
			return m, m.pollControlCmd()
		}
		return m, nil
	case "focus_ctrl":
		return m, m.focusControlNodeCmd()
	case "close_ctrl":
		return m, m.closeControlNodeCmd()
	case "approve_ctrl":
		return m, m.approveControlNodeCmd()
	case "dispatch_worker":
		return m, m.openDispatchWorkerModal()
	case "steer_node":
		return m, m.openSteerNodeModal()
	case "refresh":
		if m.topView == "control" {
			m.statusMsg = "✓ 已同步"
			return m, m.pollControlCmd()
		}
		m.loading = true
		return m, m.refreshCmd()
	case "focus_search":
		m.searchActive = true
		m.searchInput.Focus()
		return m, textinput.Blink
	case "switch_agent":
		m.switchAgent(model.AgentKind(h.arg))
		return m, nil
	case "select_folder":
		idx, _ := strconv.Atoi(h.arg)
		m.folderIdx = idx
		m.focusPane = focusFolders
		m.convIdx = 0
		m.convScroll = 0
		return m, nil
	case "select_conv":
		idx, _ := strconv.Atoi(h.arg)
		m.convIdx = idx
		m.focusPane = focusConvs
		now := time.Now()
		key := "conv:" + h.arg
		if m.lastClickKey == key && now.Sub(m.lastClickTime) < 420*time.Millisecond {
			m.lastClickKey = ""
			return m.activateSelectedListRow()
		}
		m.lastClickKey = key
		m.lastClickTime = now
		return m, nil
	case "dock_click":
		idx, _ := strconv.Atoi(h.arg)
		m.dockIdx = idx
		rows := m.buildDockRows()
		if idx >= 0 && idx < len(rows) {
			if rows[idx].isFolder || (rows[idx].listItem != nil && rows[idx].listItem.isSchedGroup) {
				return m.activateDockRow()
			}
			now := time.Now()
			key := "dock:" + h.arg
			if m.lastClickKey == key && now.Sub(m.lastClickTime) < 420*time.Millisecond {
				m.lastClickKey = ""
				return m, m.openSelectedConvCmd()
			}
			m.lastClickKey = key
			m.lastClickTime = now
		}
		return m, nil
	case "open":
		return m.activateSelectedListRow()
	case "new_folder":
		return m, m.openNewFolderModal()
	case "new_chat":
		return m, m.openNewChatModal()
	case "move":
		return m, m.openMoveModal()
	case "rename":
		if !m.isDockLayout() && m.focusPane == focusFolders && m.activeCustomFolder() != nil {
			return m, m.openRenameFolderModal()
		}
		return m, m.openRenameConvModal()
	case "pin":
		return m, m.togglePin()
	case "delete":
		if !m.isDockLayout() && m.focusPane == focusFolders && m.activeCustomFolder() != nil {
			m.modal = modalDeleteFolder
			m.modalIdx = 0
			return m, nil
		}
		if m.selectedConv() != nil {
			m.modal = modalDeleteConv
			m.modalIdx = 0
		}
		return m, nil
	case "dock":
		return m, m.dockSidebarCmd()
	}
	return m, nil
}

func (m *App) activateDockRow() (tea.Model, tea.Cmd) {
	rows := m.buildDockRows()
	if m.dockIdx < 0 || m.dockIdx >= len(rows) {
		return m, nil
	}
	r := rows[m.dockIdx]
	if r.isFolder {
		switch r.folderID {
		case "__uncat__":
			m.dockUncatCollapsed = !m.dockUncatCollapsed
		case "__sched__":
			m.dockSchedCollapsed = !m.dockSchedCollapsed
		case "__archived__":
			m.dockArchCollapsed = !m.dockArchCollapsed
		default:
			for i := range m.state.Folders {
				if m.state.Folders[i].ID == r.folderID {
					m.state.Folders[i].Collapsed = !m.state.Folders[i].Collapsed
					m.saveState()
					break
				}
			}
		}
		return m, nil
	}
	if r.listItem != nil && r.listItem.isSchedGroup {
		m.expandedSched[r.listItem.groupName] = !m.expandedSched[r.listItem.groupName]
		return m, nil
	}
	return m, m.openSelectedConvCmd()
}

func (m *App) moveCursor(delta int) {
	if m.isDockLayout() {
		rows := m.buildDockRows()
		if len(rows) == 0 {
			return
		}
		m.dockIdx = clampInt(m.dockIdx+delta, 0, len(rows)-1)
		return
	}
	if m.focusPane == focusFolders {
		entries := m.sidebarEntries()
		if len(entries) == 0 {
			return
		}
		next := clampInt(m.folderIdx+delta, 0, len(entries)-1)
		if entries[next].isDivider {
			if delta > 0 && next+1 < len(entries) {
				next++
			} else if delta < 0 && next-1 >= 0 {
				next--
			}
		}
		m.folderIdx = next
		m.convIdx = 0
		m.convScroll = 0
		return
	}
	rows := m.visibleListRows()
	if len(rows) == 0 {
		return
	}
	m.convIdx = clampInt(m.convIdx+delta, 0, len(rows)-1)
}

func (m *App) openNewFolderModal() tea.Cmd {
	m.modal = modalNewFolder
	m.modalField = 0
	m.inputA.SetValue("")
	m.inputA.Placeholder = "例如：Web SaaS 平台 / 官网改版"
	m.inputB.SetValue("")
	m.inputB.Placeholder = "例如：~/workspace/my-project"
	m.inputA.Focus()
	m.inputB.Blur()
	return textinput.Blink
}

func (m *App) openRenameFolderModal() tea.Cmd {
	f := m.activeCustomFolder()
	if f == nil {
		return nil
	}
	m.modal = modalRenameFolder
	m.modalField = 0
	m.inputA.SetValue(f.Name)
	m.inputB.SetValue(f.DefaultCwd)
	m.inputA.Focus()
	m.inputB.Blur()
	return textinput.Blink
}

func (m *App) openRenameConvModal() tea.Cmd {
	c := m.selectedConv()
	if c == nil {
		return nil
	}
	m.modal = modalRenameConv
	m.inputA.SetValue(c.DisplayTitle())
	m.inputA.Focus()
	return textinput.Blink
}

func (m *App) openMoveModal() tea.Cmd {
	if m.selectedConv() == nil && len(m.selectedKeys) == 0 {
		return nil
	}
	m.modal = modalMoveConv
	m.modalIdx = 0
	if len(m.foldersForAgent(m.activeAgent)) > 0 {
		m.modalIdx = 1
	}
	return nil
}

func (m *App) openNewChatModal() tea.Cmd {
	m.modal = modalNewChat
	m.modalIdx = 0
	if m.activeAgent == model.AgentCodex {
		m.modalIdx = 1
	}
	cwd := "~"
	if f := m.activeCustomFolder(); f != nil && f.DefaultCwd != "" {
		cwd = f.DefaultCwd
	} else if c := m.selectedConv(); c != nil && c.Cwd != "" {
		cwd = fullCwdTilde(c.Cwd)
	}
	m.inputA.SetValue(cwd)
	m.inputA.Focus()
	return textinput.Blink
}

func (m *App) handleModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "esc" {
		m.modal = modalNone
		m.inputA.Blur()
		m.inputB.Blur()
		return m, nil
	}

	switch m.modal {
	case modalNewFolder, modalRenameFolder:
		if k == "tab" || k == "shift+tab" {
			if m.modalField == 0 {
				m.modalField = 1
				m.inputA.Blur()
				m.inputB.Focus()
			} else {
				m.modalField = 0
				m.inputB.Blur()
				m.inputA.Focus()
			}
			return m, textinput.Blink
		}
		if k == "enter" {
			name := strings.TrimSpace(m.inputA.Value())
			cwd := strings.TrimSpace(m.inputB.Value())
			if name == "" {
				m.modal = modalNone
				return m, nil
			}
			if m.modal == modalNewFolder {
				m.state.Folders = append(m.state.Folders, model.Folder{
					ID:         store.NewFolderID(),
					Agent:      m.activeAgent,
					Name:       name,
					DefaultCwd: cwd,
				})
				m.statusMsg = "已新建文件夹：" + name
			} else if f := m.activeCustomFolder(); f != nil {
				f.Name = name
				f.DefaultCwd = cwd
				m.statusMsg = "已更新文件夹：" + name
			}
			m.saveState()
			m.modal = modalNone
			return m, nil
		}
		var cmd tea.Cmd
		if m.modalField == 0 {
			m.inputA, cmd = m.inputA.Update(msg)
		} else {
			m.inputB, cmd = m.inputB.Update(msg)
		}
		return m, cmd

	case modalRenameConv:
		if k == "enter" {
			if c := m.selectedConv(); c != nil {
				val := strings.TrimSpace(m.inputA.Value())
				if val == "" || val == c.AutoTitle {
					delete(m.state.Aliases, c.Key)
				} else {
					m.state.Aliases[c.Key] = val
				}
				m.allConvs = m.applyOverlay(m.allConvs, m.liveBlocks)
				m.saveState()
				m.statusMsg = "已更新对话标题"
			}
			m.modal = modalNone
			return m, nil
		}
		var cmd tea.Cmd
		m.inputA, cmd = m.inputA.Update(msg)
		return m, cmd

	case modalMoveConv:
		opts := m.moveFolderOptions()
		switch k {
		case "up", "k":
			m.modalIdx = clampInt(m.modalIdx-1, 0, len(opts)-1)
		case "down", "j":
			m.modalIdx = clampInt(m.modalIdx+1, 0, len(opts)-1)
		case "F":
			return m, m.openNewFolderModal()
		case "enter":
			target := opts[m.modalIdx]
			keys := make([]string, 0)
			if len(m.selectedKeys) > 0 {
				for ck := range m.selectedKeys {
					keys = append(keys, ck)
				}
				m.selectedKeys = map[string]bool{}
			} else if c := m.selectedConv(); c != nil {
				keys = append(keys, c.Key)
			}
			for _, ck := range keys {
				if target.folderID == "" {
					delete(m.state.Assignments, ck)
				} else {
					m.state.Assignments[ck] = target.folderID
				}
			}
			m.allConvs = m.applyOverlay(m.allConvs, m.liveBlocks)
			m.saveState()
			m.statusMsg = fmt.Sprintf("已移入 %d 条对话", len(keys))
			m.modal = modalNone
		}
		return m, nil

	case modalNewChat:
		switch k {
		case "left", "right", "tab":
			m.modalIdx = (m.modalIdx + 1) % 2
			return m, nil
		case "enter":
			ag := model.AgentAgy
			if m.modalIdx == 1 {
				ag = model.AgentCodex
			}
			cwd := strings.TrimSpace(m.inputA.Value())
			m.modal = modalNone
			return m, m.createNewChatCmd(ag, cwd)
		}
		var cmd tea.Cmd
		m.inputA, cmd = m.inputA.Update(msg)
		return m, cmd

	case modalDeleteConv:
		switch k {
		case "up", "k":
			m.modalIdx = clampInt(m.modalIdx-1, 0, 2)
		case "down", "j":
			m.modalIdx = clampInt(m.modalIdx+1, 0, 2)
		case "1":
			m.modalIdx = 0
			return m.executeDeleteChoice()
		case "2":
			m.modalIdx = 1
			return m.executeDeleteChoice()
		case "3":
			m.modal = modalNone
		case "enter":
			return m.executeDeleteChoice()
		}
		return m, nil

	case modalDeleteFolder:
		switch k {
		case "up", "k", "down", "j":
			m.modalIdx = (m.modalIdx + 1) % 2
		case "enter":
			if m.modalIdx == 0 {
				if f := m.activeCustomFolder(); f != nil {
					fid := f.ID
					next := make([]model.Folder, 0, len(m.state.Folders))
					for _, item := range m.state.Folders {
						if item.ID != fid {
							next = append(next, item)
						}
					}
					m.state.Folders = next
					for ck, assigned := range m.state.Assignments {
						if assigned == fid {
							delete(m.state.Assignments, ck)
						}
					}
					m.folderIdx = 0
					m.allConvs = m.applyOverlay(m.allConvs, m.liveBlocks)
					m.saveState()
					m.statusMsg = "已删除文件夹（对话已安全保留在未归类）"
				}
			}
			m.modal = modalNone
		}
		return m, nil

	case modalDispatchWorker:
		if k == "left" || k == "right" {
			if k == "left" {
				m.modalIdx = (m.modalIdx + 2) % 3
			} else {
				m.modalIdx = (m.modalIdx + 1) % 3
			}
			m.modalErr = ""
			return m, nil
		}
		if k == "tab" || k == "shift+tab" {
			if m.modalField == 0 {
				m.modalField = 1
				m.inputA.Blur()
				m.inputB.Focus()
			} else {
				m.modalField = 0
				m.inputB.Blur()
				m.inputA.Focus()
			}
			m.modalErr = ""
			return m, textinput.Blink
		}
		if k == "enter" {
			return m.submitDispatchWorkerModal()
		}
		m.modalErr = ""
		var cmd tea.Cmd
		if m.modalField == 0 {
			m.inputA, cmd = m.inputA.Update(msg)
		} else {
			m.inputB, cmd = m.inputB.Update(msg)
		}
		return m, cmd

	case modalSteerNode:
		if k == "enter" {
			return m.submitSteerNodeModal()
		}
		m.modalErr = ""
		var cmd tea.Cmd
		m.inputA, cmd = m.inputA.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *App) dispatchModalHit(h hitRegion) (tea.Model, tea.Cmd) {
	switch h.action {
	case "modal_select_agent":
		idx, _ := strconv.Atoi(h.arg)
		if idx >= 0 && idx < 3 {
			m.modalIdx = idx
		}
		m.modalErr = ""
		return m, nil
	case "modal_focus_field":
		idx, _ := strconv.Atoi(h.arg)
		m.modalErr = ""
		if idx == 1 {
			m.modalField = 1
			m.inputA.Blur()
			m.inputB.Focus()
		} else {
			m.modalField = 0
			m.inputB.Blur()
			m.inputA.Focus()
		}
		return m, textinput.Blink
	case "modal_cancel":
		m.modal = modalNone
		m.modalErr = ""
		return m, nil
	case "modal_submit":
		if m.modal == modalDispatchWorker {
			return m.submitDispatchWorkerModal()
		}
		if m.modal == modalSteerNode {
			return m.submitSteerNodeModal()
		}
	}
	return m, nil
}

func (m *App) submitDispatchWorkerModal() (tea.Model, tea.Cmd) {
	role := strings.TrimSpace(m.inputA.Value())
	task := strings.TrimSpace(m.inputB.Value())
	if task == "" {
		m.modalErr = "请先填写最小 Loop 任务目标"
		m.modalField = 1
		m.inputA.Blur()
		m.inputB.Focus()
		return m, textinput.Blink
	}
	agents := []string{"codex", "agy", "grok"}
	ag := agents[m.modalIdx%3]
	m.modal = modalNone
	m.modalErr = ""
	m.statusMsg = "正在后台派发 Worker..."
	saRt := m.saRuntime
	return m, func() tea.Msg {
		wt, err := saRt.DispatchWorker(superagent.DispatchRequest{
			Role:    role,
			Agent:   ag,
			Project: "Super-Agent",
			Task:    task,
			Cwd:     "~",
		})
		if err != nil {
			return actionDoneMsg{status: "派发失败：" + err.Error()}
		}
		return actionDoneMsg{status: "已派发 " + wt.Codename + " (" + strings.ToUpper(ag) + ")", reload: true}
	}
}

func (m *App) submitSteerNodeModal() (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(m.inputA.Value())
	if text == "" {
		m.modalErr = "请先输入指令内容"
		m.inputA.Focus()
		return m, textinput.Blink
	}
	m.modal = modalNone
	m.modalErr = ""
	if m.ctrlIdx < 0 || m.ctrlIdx >= len(m.canvasState.Nodes) {
		return m, nil
	}
	n := m.canvasState.Nodes[m.ctrlIdx]
	rexCtrl := m.rex
	return m, func() tea.Msg {
		if err := rexCtrl.SendText(n.RexSession, n.RexBlock, text); err != nil {
			return actionDoneMsg{status: "发送失败：" + err.Error()}
		}
		return actionDoneMsg{status: "✓ 已发送到 " + n.Codename}
	}
}

func (m *App) executeDeleteChoice() (tea.Model, tea.Cmd) {
	c := m.selectedConv()
	choice := m.modalIdx
	m.modal = modalNone
	if c == nil || choice == 2 {
		return m, nil
	}
	prov, ok := m.registry.Get(c.Agent)
	if !ok {
		return m, nil
	}
	if choice == 0 {
		wasArchived := c.Archived
		return m, func() tea.Msg {
			var err error
			if wasArchived {
				err = prov.Unarchive(*c)
				delete(m.state.Archived, c.Key)
			} else {
				err = prov.Archive(*c)
				if c.Agent == model.AgentAgy {
					m.state.Archived[c.Key] = true
				}
			}
			if err != nil {
				return actionDoneMsg{status: "操作失败：" + err.Error()}
			}
			m.saveState()
			if wasArchived {
				return actionDoneMsg{status: "已恢复会话", reload: true}
			}
			return actionDoneMsg{status: "已归档会话", reload: true}
		}
	}
	return m, func() tea.Msg {
		if err := prov.Delete(*c); err != nil {
			return actionDoneMsg{status: "删除失败：" + err.Error()}
		}
		delete(m.state.Assignments, c.Key)
		delete(m.state.Aliases, c.Key)
		delete(m.state.Pinned, c.Key)
		delete(m.state.Archived, c.Key)
		delete(m.state.Bindings, c.Key)
		m.saveState()
		return actionDoneMsg{status: "已永久删除会话", reload: true}
	}
}

func (m *App) togglePin() tea.Cmd {
	c := m.selectedConv()
	if c == nil {
		return nil
	}
	if m.state.Pinned[c.Key] {
		delete(m.state.Pinned, c.Key)
		m.statusMsg = "已取消置顶"
	} else {
		m.state.Pinned[c.Key] = true
		m.statusMsg = "已置顶"
	}
	m.allConvs = m.applyOverlay(m.allConvs, m.liveBlocks)
	m.saveState()
	return nil
}

func (m *App) openSelectedConvCmd() tea.Cmd {
	c := m.selectedConv()
	if c == nil {
		return nil
	}
	prov, ok := m.registry.Get(c.Agent)
	if !ok {
		return nil
	}
	fallbackCwd := ""
	if f := m.activeCustomFolder(); f != nil && f.DefaultCwd != "" {
		fallbackCwd = f.DefaultCwd
	}
	cwd, cmdArgs := prov.ResumeCommand(*c, fallbackCwd)
	shouldQuit := m.mode == ModeFloating
	return func() tea.Msg {
		_, _, reused, err := m.rex.SmartOpenConversation(m.state, *c, cwd, cmdArgs)
		if err != nil {
			return actionDoneMsg{status: "打开失败：" + err.Error()}
		}
		m.saveState()
		msg := "已在 Rex 新标签恢复对话"
		if reused {
			msg = "已切回运行中的窗格"
		}
		return actionDoneMsg{status: msg, quit: shouldQuit}
	}
}

func (m *App) createNewChatCmd(ag model.AgentKind, cwdInput string) tea.Cmd {
	prov, ok := m.registry.Get(ag)
	if !ok {
		return nil
	}
	cwd := cwdInput
	if cwd == "" || cwd == "~" {
		cwd, _ = os.UserHomeDir()
	} else if strings.HasPrefix(cwd, "~/") {
		home, _ := os.UserHomeDir()
		cwd = filepath.Join(home, cwd[2:])
	}
	cmdArgs := prov.NewCommand(cwd, "")
	shouldQuit := m.mode == ModeFloating
	return func() tea.Msg {
		if _, _, err := m.rex.OpenInNewTab(cwd, cmdArgs); err != nil {
			return actionDoneMsg{status: "新建失败：" + err.Error()}
		}
		return actionDoneMsg{status: "已新建 " + ag.DisplayName() + " 对话", quit: shouldQuit}
	}
}

func (m *App) dockSidebarCmd() tea.Cmd {
	if m.mode != ModeFloating {
		return nil
	}
	exe, _ := os.Executable()
	if exe == "" {
		home, _ := os.UserHomeDir()
		exe = filepath.Join(home, ".local", "bin", "rex-hub")
	}
	return func() tea.Msg {
		if err := m.rex.DockLeft(exe); err != nil {
			return actionDoneMsg{status: "停靠失败：" + err.Error()}
		}
		return actionDoneMsg{status: "已停靠到左侧栏", quit: true}
	}
}

func (m *App) openDispatchWorkerModal() tea.Cmd {
	m.modal = modalDispatchWorker
	m.modalIdx = 0
	m.modalField = 0
	m.modalErr = ""
	m.inputA.SetValue("执行专员")
	m.inputA.Placeholder = "角色名，如：调研专员 / 工程交付"
	m.inputB.SetValue("")
	m.inputB.Placeholder = "输入要交给后台 Worker 的单一任务..."
	m.inputA.Focus()
	m.inputB.Blur()
	return textinput.Blink
}

func (m *App) openSteerNodeModal() tea.Cmd {
	if m.ctrlIdx < 0 || m.ctrlIdx >= len(m.canvasState.Nodes) {
		return nil
	}
	m.modal = modalSteerNode
	m.modalErr = ""
	m.inputA.SetValue("")
	m.inputA.Placeholder = "输入指令或拍板决策..."
	m.inputA.Focus()
	return textinput.Blink
}

func (m *App) focusControlNodeCmd() tea.Cmd {
	if m.ctrlIdx < 0 || m.ctrlIdx >= len(m.canvasState.Nodes) {
		return nil
	}
	n := m.canvasState.Nodes[m.ctrlIdx]
	eng := m.canvasEng
	return func() tea.Msg {
		if err := eng.FocusNode(n.ID); err != nil {
			return actionDoneMsg{status: err.Error()}
		}
		return actionDoneMsg{status: "已切回 " + n.Codename + " 窗格"}
	}
}

func (m *App) approveControlNodeCmd() tea.Cmd {
	if m.ctrlIdx < 0 || m.ctrlIdx >= len(m.canvasState.Nodes) {
		return nil
	}
	n := m.canvasState.Nodes[m.ctrlIdx]
	if n.RexBlock == "" {
		return nil
	}
	rexCtrl := m.rex
	m.statusMsg = "已向 " + n.Codename + " 发送确认回车..."
	return func() tea.Msg {
		if err := rexCtrl.SendEnter(n.RexSession, n.RexBlock); err != nil {
			return actionDoneMsg{status: "发送确认失败：" + err.Error()}
		}
		return actionDoneMsg{status: "✓ 已允许 " + n.Codename + " 继续执行", reload: true}
	}
}

func (m *App) closeControlNodeCmd() tea.Cmd {
	if m.ctrlIdx < 0 || m.ctrlIdx >= len(m.canvasState.Nodes) {
		return nil
	}
	n := m.canvasState.Nodes[m.ctrlIdx]
	if n.Role == "chief" {
		m.statusMsg = "Router 总控节点受保护，不支持一键关闭"
		return nil
	}
	eng := m.canvasEng
	saRt := m.saRuntime
	m.statusMsg = "正在关闭 " + n.Codename + " 并释放内存..."
	return func() tea.Msg {
		if err := eng.CloseNode(n.ID); err != nil {
			return actionDoneMsg{status: "关闭失败：" + err.Error()}
		}
		if saRt != nil {
			saRt.MarkWorkerClosed(n.Codename, n.RexBlock)
		}
		return actionDoneMsg{status: "✓ 已关闭 " + n.Codename + " 并释放内存", reload: true}
	}
}

func (m *App) View() string {
	var base string
	if m.topView == "control" {
		base = m.renderControlRoomView()
	} else if m.isDockLayout() {
		base = m.renderDockView()
	} else {
		base = m.renderFloatingView()
	}
	if m.modal != modalNone {
		return m.renderModalOverlay(base)
	}
	return base
}
