package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"github.com/nuts-and-bytes/rex-harness/internal/canvas"
	"github.com/nuts-and-bytes/rex-harness/internal/superagent"
)

// Elevated GUI card colors layered softly over Rex's Warm Paper Minimal / Obsidian Care background.
var (
	colCardSurface  = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#1D222C"}
	colLogSurface   = lipgloss.AdaptiveColor{Light: "#FBF9F5", Dark: "#151921"}
	colCardBorder   = lipgloss.AdaptiveColor{Light: "#DDD9CE", Dark: "#313A4A"}
	colPrimaryBg    = lipgloss.AdaptiveColor{Light: "#4B6D91", Dark: "#3D6A9E"}
	colGreenPillBg  = lipgloss.AdaptiveColor{Light: "#E6F5EE", Dark: "#1B3B2E"}
	colAmberPillBg  = lipgloss.AdaptiveColor{Light: "#FEF3DC", Dark: "#3F2E14"}
	colBluePillBg   = lipgloss.AdaptiveColor{Light: "#E5EFFC", Dark: "#1D324D"}
	colPurplePillBg = lipgloss.AdaptiveColor{Light: "#F2EBFE", Dark: "#2E1F47"}
	colPurpleFg     = lipgloss.AdaptiveColor{Light: "#6D28D9", Dark: "#A78BFA"}
	colTealFg       = lipgloss.AdaptiveColor{Light: "#0F766E", Dark: "#2DD4BF"}
)

func (m *App) renderControlRoomView() string {
	m.hits = m.hits[:0]
	w := maxInt(78, m.width)
	h := maxInt(20, m.height)
	innerW := w - 2

	if len(m.canvasState.Nodes) > 0 {
		m.ctrlIdx = clampInt(m.ctrlIdx, 0, len(m.canvasState.Nodes)-1)
	} else {
		m.ctrlDetailOpen = false
	}

	topEdge := stGlassEdge.Render("╭" + strings.Repeat("─", innerW) + "╮")
	header := stGlassEdge.Render("│") + padStyled(m.renderControlHeader(innerW, 1, 1), innerW) + stGlassEdge.Render("│")
	divTop := stGlassEdge.Render("├") + stBorder.Render(strings.Repeat("─", innerW)) + stGlassEdge.Render("┤")

	bodyH := maxInt(10, h-6)
	bodyStartY := 3

	var bodyLines []string
	if m.ctrlSupOpen {
		bodyLines = m.renderControlSupervisor(innerW, bodyH, bodyStartY, 1)
	} else if m.ctrlInboxOpen {
		bodyLines = m.renderControlInbox(innerW, bodyH, bodyStartY, 1)
	} else if m.ctrlArchiveOpen {
		bodyLines = m.renderControlArchive(innerW, bodyH, bodyStartY, 1)
	} else if m.ctrlRunsOpen {
		bodyLines = m.renderControlRuns(innerW, bodyH, bodyStartY, 1)
	} else if m.ctrlArtOpen {
		bodyLines = m.renderControlArtifacts(innerW, bodyH, bodyStartY, 1)
	} else if m.ctrlFlyOpen {
		bodyLines = m.renderControlFlywheel(innerW, bodyH, bodyStartY, 1)
	} else if m.ctrlDetailOpen {
		bodyLines = m.renderControlDetail(innerW, bodyH, bodyStartY, 1)
	} else {
		bodyLines = m.renderControlCanvas(innerW, bodyH, bodyStartY, 1)
	}

	edge := stGlassEdge.Render("│")
	bodyRows := make([]string, 0, bodyH)
	for i := 0; i < bodyH; i++ {
		ln := ""
		if i < len(bodyLines) {
			ln = bodyLines[i]
		}
		bodyRows = append(bodyRows, edge+padStyled(ln, innerW)+edge)
	}

	divBot := stGlassEdge.Render("├") + stBorder.Render(strings.Repeat("─", innerW)) + stGlassEdge.Render("┤")
	footerY := bodyStartY + bodyH + 1
	footer := edge + padStyled(m.renderControlFooter(innerW, footerY, 1), innerW) + edge
	botEdge := stGlassEdge.Render("╰" + strings.Repeat("─", innerW) + "╯")

	all := make([]string, 0, h)
	all = append(all, topEdge, header, divTop)
	all = append(all, bodyRows...)
	all = append(all, divBot, footer, botEdge)
	return strings.Join(all, "\n")
}

func (m *App) renderControlHeader(w, y, offsetX int) string {
	inboxCnt := len(m.pendingInboxItems())
	inboxLabel := "待拍板"
	if inboxCnt > 0 {
		inboxLabel = fmt.Sprintf("待拍板 · %d", inboxCnt)
	}

	tabAct := lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 2)
	tabIdle := stTabIdle

	onCanvas := !m.ctrlInboxOpen && !m.ctrlArchiveOpen && !m.ctrlRunsOpen && !m.ctrlArtOpen && !m.ctrlFlyOpen
	ctrlTab := tabIdle.Render("中控画布")
	if onCanvas {
		ctrlTab = tabAct.Render("中控画布")
	}

	inboxTab := tabIdle.Render(inboxLabel)
	if m.ctrlInboxOpen {
		inboxTab = lipgloss.NewStyle().Background(colPin).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 2).Render(inboxLabel)
	} else if inboxCnt > 0 {
		inboxTab = lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 2).Render(inboxLabel)
	}

	artTab := tabIdle.Render("产物库")
	if m.ctrlArtOpen {
		artTab = tabAct.Render("产物库")
	}

	runsTab := tabIdle.Render("项目复盘")
	if m.ctrlRunsOpen || m.ctrlArchiveOpen {
		runsTab = tabAct.Render("项目复盘")
	}

	flyTab := tabIdle.Render("自进化")
	if m.ctrlFlyOpen {
		flyTab = tabAct.Render("自进化")
	}

	hubTab := tabIdle.Render("对话归类")

	nodes := m.canvasState.Nodes
	runCnt, stoppedCnt := 0, 0
	for _, n := range nodes {
		if n.Status == canvas.StatusRunning {
			runCnt++
		} else if n.Role == canvas.RoleWorker && (n.Status == canvas.StatusIdle || n.Status == canvas.StatusDetached || n.Status == canvas.StatusDone) {
			stoppedCnt++
		}
	}

	left := " " + ctrlTab + " " + inboxTab + " " + artTab + " " + runsTab + " " + flyTab + " " + hubTab
	cw := lipgloss.Width(ctrlTab)
	iw := lipgloss.Width(inboxTab)
	artw := lipgloss.Width(artTab)
	rsw := lipgloss.Width(runsTab)
	fw := lipgloss.Width(flyTab)
	hw := lipgloss.Width(hubTab)
	x0 := offsetX + 1
	m.hits = append(m.hits,
		hitRegion{y: y, xStart: x0, xEnd: x0 + cw, action: "back_canvas"},
		hitRegion{y: y, xStart: x0 + cw + 1, xEnd: x0 + cw + 1 + iw, action: "toggle_inbox"},
		hitRegion{y: y, xStart: x0 + cw + iw + 2, xEnd: x0 + cw + iw + 2 + artw, action: "toggle_artifacts"},
		hitRegion{y: y, xStart: x0 + cw + iw + artw + 3, xEnd: x0 + cw + iw + artw + 3 + rsw, action: "toggle_runs"},
		hitRegion{y: y, xStart: x0 + cw + iw + artw + rsw + 4, xEnd: x0 + cw + iw + artw + rsw + 4 + fw, action: "toggle_flywheel"},
		hitRegion{y: y, xStart: x0 + cw + iw + artw + rsw + fw + 5, xEnd: x0 + cw + iw + artw + rsw + fw + 5 + hw, action: "top_view", arg: "hub"},
	)

	pruneBtn := ""
	if stoppedCnt > 0 {
		pruneBtn = lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render(fmt.Sprintf("清理已停(%d)", stoppedCnt))
	}
	runBadge := stMuted.Render("待命中")
	if runCnt > 0 {
		runBadge = lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render(fmt.Sprintf("● %d 运行中", runCnt))
	}
	dispBtn := lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 1).Render("+ 派发")
	statusTxt := ""
	if m.statusMsg != "" {
		statusTxt = stAccent.Render(truncate(m.statusMsg, 22)) + "  "
	}
	rightStr := statusTxt
	if pruneBtn != "" {
		rightStr += pruneBtn + " "
	}
	rightStr += runBadge + " " + dispBtn
	rw := lipgloss.Width(rightStr)
	gap := maxInt(1, w-lipgloss.Width(left)-rw-1)

	curX := offsetX + lipgloss.Width(left) + gap + lipgloss.Width(statusTxt)
	if pruneBtn != "" {
		pw := lipgloss.Width(pruneBtn)
		m.hits = append(m.hits, hitRegion{y: y, xStart: curX, xEnd: curX + pw, action: "prune_stopped"})
		curX += pw + 1
	}
	curX += lipgloss.Width(runBadge) + 1
	dispW := lipgloss.Width(dispBtn)
	m.hits = append(m.hits,
		hitRegion{y: y, xStart: curX, xEnd: curX + dispW, action: "dispatch_worker"},
	)

	return left + strings.Repeat(" ", gap) + rightStr + " "
}

// renderControlCanvas renders the clean, spacious 3-Tier Horizontal Architecture Canvas:
// [① ROUTER] ──▸ [② 监督总线] ──▸ [③ WORKERS] + bottom collapsible "✓ 已完成归档" drawer.
func (m *App) renderControlCanvas(w, h, startY, offsetX int) []string {
	nodes := m.canvasState.Nodes
	chiefIdx := -1
	var rawWorkers []int
	liveBlocks := map[string]bool{}
	for i, n := range nodes {
		if n.RexBlock != "" {
			liveBlocks[n.RexBlock] = true
		}
		if n.Role == canvas.RoleChief && chiefIdx == -1 {
			chiefIdx = i
		} else {
			rawWorkers = append(rawWorkers, i)
		}
	}

	// Collect completed Workers from current run that have already been closed (0 MB RAM)
	// and queued Workers waiting in the pipeline.
	var doneWorkers []superagent.WorkerTask
	var queuedWorkers []superagent.WorkerTask
	for _, wk := range m.saState.Workers {
		if wk.Status == superagent.WorkerQueued {
			queuedWorkers = append(queuedWorkers, wk)
		} else if wk.Status == superagent.WorkerDone && (wk.RexBlock == "" || !liveBlocks[wk.RexBlock]) {
			doneWorkers = append(doneWorkers, wk)
		}
	}

	// Sort active workers: waiting first -> running -> idle -> done
	statusRank := func(s canvas.NodeStatus) int {
		switch s {
		case canvas.StatusWaiting:
			return 0
		case canvas.StatusRunning:
			return 1
		case canvas.StatusIdle:
			return 2
		case canvas.StatusDone:
			return 3
		default:
			return 4
		}
	}
	sort.SliceStable(rawWorkers, func(a, b int) bool {
		return statusRank(nodes[rawWorkers[a]].Status) < statusRank(nodes[rawWorkers[b]].Status)
	})

	// Keep paired workers adjacent
	var workerIdxs []int
	placed := map[int]bool{}
	for _, idx := range rawWorkers {
		if placed[idx] {
			continue
		}
		workerIdxs = append(workerIdxs, idx)
		placed[idx] = true
		if pl := m.findPeerLink(nodes[idx].Codename); pl != nil {
			partner := pl.MemberA
			if strings.EqualFold(partner, nodes[idx].Codename) {
				partner = pl.MemberB
			}
			for _, pidx := range rawWorkers {
				if !placed[pidx] && strings.EqualFold(nodes[pidx].Codename, partner) {
					workerIdxs = append(workerIdxs, pidx)
					placed[pidx] = true
					break
				}
			}
		}
	}

	// Reserve space at bottom for the optional pipeline queue strip + archive browser entry pill
	drawerH := 0
	if len(queuedWorkers) > 0 {
		drawerH += 2 + minInt(len(queuedWorkers), 3)
	}
	if len(doneWorkers) > 0 {
		drawerH += 2
	}

	// Generous breathing room between tiers:
	// [leftMargin] [Router] [conn1=6] [Bus] [conn2=7] [Worker Pool]
	routerW := clampInt(w*20/100, 28, 34)
	conn1W := 6
	busW := clampInt(w*15/100, 22, 26)
	conn2W := 7
	availPoolW := maxInt(34, w-routerW-conn1W-busW-conn2W-6)

	cols := 1
	if len(workerIdxs) >= 4 && availPoolW >= 78 {
		cols = 2
	}
	if len(workerIdxs) >= 9 && availPoolW >= 118 {
		cols = 3
	}
	colGap := 3
	poolChrome := 0
	if cols > 1 {
		poolChrome = 4
	}
	cardW := clampInt((availPoolW-poolChrome-(cols-1)*colGap)/cols, 32, 46)
	poolInnerW := cols*cardW + (cols-1)*colGap
	poolW := poolInnerW + poolChrome

	totalDiagramW := routerW + conn1W + busW + conn2W + poolW
	leftMargin := maxInt(2, (w-totalDiagramW)/2)
	busStartX := offsetX + leftMargin + routerW + conn1W
	poolStartX := busStartX + busW + conn2W
	cardsStartX := poolStartX + poolChrome/2

	hdr1 := padStyled(stMuted.Render("① 总控层 · ROUTER"), routerW)
	hdr2 := padStyled(stMuted.Render("② 调度总线 · BUS"), busW)
	poolTitle := fmt.Sprintf("③ 执行层 · WORKERS（活跃 %d", len(workerIdxs))
	if len(queuedWorkers) > 0 {
		poolTitle += fmt.Sprintf(" · 排队 %d", len(queuedWorkers))
	}
	if len(doneWorkers) > 0 {
		poolTitle += fmt.Sprintf(" · 已完成 %d", len(doneWorkers))
	}
	poolTitle += "）"
	hdr3 := stMuted.Render(poolTitle)
	layerHeaderRow := strings.Repeat(" ", leftMargin) + hdr1 + strings.Repeat(" ", conn1W) + hdr2 + strings.Repeat(" ", conn2W) + hdr3

	legendRow := strings.Repeat(" ", leftMargin) +
		stMuted.Render("点卡片看身份档案 · 点「监督员」看压力表   ") +
		stLive.Render("⠋") + stMuted.Render(" 运行  ") +
		stMuted.Render("○ 已停下  ") +
		stPin.Render("▲") + stMuted.Render(" 等确认  ") +
		stLive.Render("✓") + stMuted.Render(" 完成")

	canvasH := maxInt(8, h-3-drawerH)
	cardH := 5
	rowGap := 1
	if cols == 1 && len(workerIdxs) > 0 && len(workerIdxs)*(cardH+1) > canvasH {
		rowGap = 0
	}

	// Build Tier 3 (Worker Pool)
	var poolLines []string
	var rowCenters []int
	bSoft := lipgloss.NewStyle().Foreground(colCardBorder)

	if len(workerIdxs) == 0 {
		empW := minInt(46, poolW)
		empIn := empW - 2
		l1 := "当前没有后台助手运行"
		l2 := "跟总控说任务，或点右上角 + 派发"
		if len(doneWorkers) > 0 {
			l1 = "✓ 本轮活跃助手已全部收工"
			l2 = "已自动关窗释放内存 · 点下方展开查看已完成"
		}
		poolLines = append(poolLines,
			bSoft.Render("╭"+strings.Repeat("─", empIn)+"╮"),
			bSoft.Render("│")+padStyled(" "+stMuted.Render(l1), empIn)+bSoft.Render("│"),
			bSoft.Render("│")+padStyled(" "+stMuted.Render(l2), empIn)+bSoft.Render("│"),
			bSoft.Render("╰"+strings.Repeat("─", empIn)+"╯"),
		)
		rowCenters = append(rowCenters, 2)
	} else {
		if cols > 1 {
			poolLines = append(poolLines, bSoft.Render("╭"+strings.Repeat("─", poolW-2)+"╮"))
		}
		numRows := (len(workerIdxs) + cols - 1) / cols
		for r := 0; r < numRows; r++ {
			if len(poolLines)+cardH > canvasH {
				break
			}
			rowTop := len(poolLines)
			if cols == 1 {
				rowCenters = append(rowCenters, rowTop+2)
			}

			var rowCards [][]string
			for c := 0; c < cols; c++ {
				pos := r*cols + c
				if pos >= len(workerIdxs) {
					break
				}
				idx := workerIdxs[pos]
				cardX := cardsStartX + c*(cardW+colGap)
				card := m.renderCanvasNodeCard(idx, nodes[idx], cardW, startY+3+rowTop, cardX)
				rowCards = append(rowCards, card)
			}
			for lineIdx := 0; lineIdx < cardH; lineIdx++ {
				var segs []string
				for c, card := range rowCards {
					segs = append(segs, card[lineIdx])
					if c+1 < len(rowCards) {
						idxA := workerIdxs[r*cols+c]
						idxB := workerIdxs[r*cols+c+1]
						if lineIdx == 2 && m.findPeerLinkBetween(nodes[idxA].Codename, nodes[idxB].Codename) != nil {
							segs = append(segs, stAccent.Render("─⇄─"))
						} else {
							segs = append(segs, strings.Repeat(" ", colGap))
						}
					}
				}
				joined := strings.Join(segs, "")
				if cols > 1 {
					joined = bSoft.Render("│") + " " + padStyled(joined, poolInnerW) + " " + bSoft.Render("│")
				}
				poolLines = append(poolLines, joined)
			}
			if r < numRows-1 && rowGap > 0 {
				gapLine := ""
				if cols == 1 && r+1 < numRows {
					idxA := workerIdxs[r]
					idxB := workerIdxs[r+1]
					if pl := m.findPeerLinkBetween(nodes[idxA].Codename, nodes[idxB].Codename); pl != nil {
						if pl.Escalated {
							gapLine = "  " + stPin.Render(fmt.Sprintf("⇄ 商量满 %d 轮 · 等你拍板", pl.MaxRounds))
						} else {
							gapLine = "  " + stAccent.Render(fmt.Sprintf("⇄ 结对商量中（第 %d/%d 轮）", pl.Rounds, pl.MaxRounds))
						}
					}
				}
				if cols > 1 {
					gapLine = bSoft.Render("│") + strings.Repeat(" ", poolW-2) + bSoft.Render("│")
				}
				poolLines = append(poolLines, gapLine)
			}
		}
		if cols > 1 {
			poolLines = append(poolLines, bSoft.Render("╰"+strings.Repeat("─", poolW-2)+"╯"))
			rowCenters = append(rowCenters, len(poolLines)/2)
		}
	}

	// Vertically center all 3 tiers cleanly
	poolTopPad := maxInt(0, (canvasH-len(poolLines))/2)
	for i := range m.hits {
		if m.hits[i].action == "select_ctrl" && m.hits[i].xStart >= cardsStartX {
			m.hits[i].y += poolTopPad
		}
	}
	for i := range rowCenters {
		rowCenters[i] += poolTopPad
	}

	// Tier 1: Router card centered vertically
	routerTopPad := maxInt(0, (canvasH-5)/2)
	centerY := routerTopPad + 2
	var routerCard []string
	if chiefIdx >= 0 {
		routerCard = m.renderCanvasNodeCard(chiefIdx, nodes[chiefIdx], routerW, startY+3+routerTopPad, offsetX+leftMargin)
	} else {
		rIn := routerW - 2
		routerCard = []string{
			bSoft.Render("╭" + strings.Repeat("─", rIn) + "╮"),
			bSoft.Render("│") + padStyled(" "+stMuted.Render("○ 总控未启动"), rIn) + bSoft.Render("│"),
			bSoft.Render("│") + padStyled(" "+stMuted.Render("终端输入 rex-super 拉起"), rIn) + bSoft.Render("│"),
			bSoft.Render("│") + strings.Repeat(" ", rIn) + bSoft.Render("│"),
			bSoft.Render("╰" + strings.Repeat("─", rIn) + "╯"),
		}
	}

	// Tier 2: Clickable Supervisor Bus Card
	evCnt := len(m.saState.Events)
	decCnt := 0
	for _, wk := range m.saState.Workers {
		if wk.DecisionNeeded != "" {
			decCnt++
		}
	}
	busIn := busW - 2
	surf := lipgloss.NewStyle().Background(colCardSurface)
	bBus := lipgloss.NewStyle().Foreground(colCardBorder)
	if decCnt > 0 {
		bBus = lipgloss.NewStyle().Foreground(colPin)
	}
	supAlive := m.saState.Supervisor.Alive && time.Since(m.saState.Supervisor.LastTickAt) < 30*time.Second
	busTitle := "⚡ 监督总线"
	busTitleCol := colAccent
	memStr := "点此看压力表"
	memCol := colMuted
	if supAlive {
		busTitle = "● 监督员在线"
		busTitleCol = colLive
		if m.saState.Supervisor.TotalMemMB > 0 {
			memStr = fmt.Sprintf("内存 %.0f MB", m.saState.Supervisor.TotalMemMB)
			if m.saState.Supervisor.TotalMemMB >= superagent.MemoryWarnThresholdMB {
				memCol = colPin
			}
		}
	}
	busL1 := surf.Render(" ") + lipgloss.NewStyle().Background(colCardSurface).Foreground(busTitleCol).Render(truncate(busTitle, busIn-2))
	busL2 := surf.Render(" ") + lipgloss.NewStyle().Background(colCardSurface).Foreground(colMuted).Render(truncate(fmt.Sprintf("回流 %d · 待定 %d", evCnt, decCnt), busIn-2))
	busL3 := surf.Render(" ") + lipgloss.NewStyle().Background(colCardSurface).Foreground(memCol).Render(truncate(memStr, busIn-2))
	busCard := []string{
		bBus.Render("╭" + strings.Repeat("─", busIn) + "╮"),
		bBus.Render("│") + busL1 + surf.Render(strings.Repeat(" ", maxInt(0, busIn-lipgloss.Width(busL1)))) + bBus.Render("│"),
		bBus.Render("│") + busL2 + surf.Render(strings.Repeat(" ", maxInt(0, busIn-lipgloss.Width(busL2)))) + bBus.Render("│"),
		bBus.Render("│") + busL3 + surf.Render(strings.Repeat(" ", maxInt(0, busIn-lipgloss.Width(busL3)))) + bBus.Render("│"),
		bBus.Render("╰" + strings.Repeat("─", busIn) + "╯"),
	}
	busTopPad := routerTopPad
	for ry := 0; ry < 5; ry++ {
		m.hits = append(m.hits, hitRegion{
			y:      startY + 3 + busTopPad + ry,
			xStart: busStartX,
			xEnd:   busStartX + busW,
			action: "open_supervisor",
		})
	}

	anyRunning := false
	for _, n := range nodes {
		if n.Status == canvas.StatusRunning {
			anyRunning = true
			break
		}
	}
	pulseC1 := " " + bSoft.Render("───▸") + " "
	if anyRunning {
		c1Frames := []string{
			" " + stLive.Render("•") + bSoft.Render("──▸") + " ",
			" " + bSoft.Render("─") + stLive.Render("•") + bSoft.Render("─▸") + " ",
			" " + bSoft.Render("──") + stLive.Render("•") + bSoft.Render("▸") + " ",
			" " + bSoft.Render("───") + stLive.Render("▸") + " ",
		}
		pulseC1 = c1Frames[m.ctrlAnimFrame%len(c1Frames)]
	}

	minY, maxY := centerY, centerY
	rowCenterSet := map[int]bool{}
	for _, cy := range rowCenters {
		rowCenterSet[cy] = true
		if cy < minY {
			minY = cy
		}
		if cy > maxY {
			maxY = cy
		}
	}

	lines := make([]string, 0, h)
	lines = append(lines, "", layerHeaderRow, legendRow)
	padLeftStr := strings.Repeat(" ", leftMargin)

	for y := 0; y < canvasH; y++ {
		lSeg := strings.Repeat(" ", routerW)
		if y >= routerTopPad && y < routerTopPad+len(routerCard) {
			lSeg = routerCard[y-routerTopPad]
		}

		c1Seg := "      "
		if y == centerY {
			c1Seg = pulseC1
		}

		bSeg := strings.Repeat(" ", busW)
		if y >= busTopPad && y < busTopPad+len(busCard) {
			bSeg = busCard[y-busTopPad]
		}

		c2Seg := "       "
		if len(rowCenters) > 0 {
			isSrc := (y == centerY)
			isTgt := rowCenterSet[y]
			inSpan := (y >= minY && y <= maxY)
			switch {
			case isSrc && isTgt && minY == maxY:
				c2Seg = " " + bSoft.Render("────▸") + " "
			case isSrc && isTgt:
				if y == minY {
					c2Seg = " " + bSoft.Render("─┬──▸") + " "
				} else if y == maxY {
					c2Seg = " " + bSoft.Render("─┴──▸") + " "
				} else {
					c2Seg = " " + bSoft.Render("─┼──▸") + " "
				}
			case isSrc:
				if y == minY {
					c2Seg = " " + bSoft.Render("─╮   ") + " "
				} else if y == maxY {
					c2Seg = " " + bSoft.Render("─╯   ") + " "
				} else {
					c2Seg = " " + bSoft.Render("─┤   ") + " "
				}
			case isTgt:
				if y == minY {
					c2Seg = " " + bSoft.Render(" ╭──▸") + " "
				} else if y == maxY {
					c2Seg = " " + bSoft.Render(" ╰──▸") + " "
				} else {
					c2Seg = " " + bSoft.Render(" ├──▸") + " "
				}
			case inSpan:
				c2Seg = " " + bSoft.Render(" │   ") + " "
			}
		}

		rSeg := ""
		if y >= poolTopPad && y < poolTopPad+len(poolLines) {
			rSeg = poolLines[y-poolTopPad]
		}

		lines = append(lines, padLeftStr+padStyled(lSeg, routerW)+c1Seg+padStyled(bSeg, busW)+c2Seg+rSeg)
	}

	// Optional Pipeline Queue strip (only shown when tasks are queued)
	if len(queuedWorkers) > 0 {
		lines = append(lines, "")
		qHdr := padLeftStr + lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Render(fmt.Sprintf(" ⏳ 流水线排队中（%d 个 · 空出槽位自动顶上） ", len(queuedWorkers)))
		if len(queuedWorkers) > 3 {
			qHdr += "  " + stMuted.Render(fmt.Sprintf("还有 %d 个后续任务排队", len(queuedWorkers)-3))
		}
		lines = append(lines, qHdr)
		limit := minInt(len(queuedWorkers), 3)
		for i := 0; i < limit; i++ {
			qw := queuedWorkers[i]
			rowY := startY + len(lines)
			depTag := ""
			if len(qw.DependsOn) > 0 {
				depTag = "  " + lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render("等 "+strings.Join(qw.DependsOn, ","))
			}
			cancelBtn := stBtnDanger.Render("✕ 取消")
			leftPart := padLeftStr + "  " +
				lipgloss.NewStyle().Foreground(colPin).Render("◷ ") +
				lipgloss.NewStyle().Foreground(colAccent).Render(qw.Codename+" ") +
				stText.Render(truncate(qw.Role, 22)) +
				stMuted.Render(" · "+strings.ToUpper(qw.Agent)) +
				depTag + "  "
			cancelX := offsetX + lipgloss.Width(leftPart)
			cancelW := lipgloss.Width(cancelBtn)
			m.hits = append(m.hits, hitRegion{
				y:      rowY,
				xStart: cancelX,
				xEnd:   cancelX + cancelW,
				action: "cancel_queued",
				arg:    qw.ID,
			})
			lines = append(lines, leftPart+cancelBtn)
		}
	}

	// Clean bottom entry pill to open the full-screen scrollable Archive History Browser
	if len(doneWorkers) > 0 {
		lines = append(lines, "")
		drawerY := startY + len(lines)
		barTxt := fmt.Sprintf(" ✓ 已完成归档（%d 个 · 进程已关、0 内存占用）  ", len(doneWorkers))
		barStyled := padLeftStr + lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Render(barTxt) + "  " + stAccent.Render("点此打开可滚动历史浏览器 ↗") + stMuted.Render("（或按 d）")
		m.hits = append(m.hits, hitRegion{
			y:      drawerY,
			xStart: offsetX + leftMargin,
			xEnd:   offsetX + w - 2,
			action: "open_archive",
		})
		lines = append(lines, barStyled)
	}

	return lines
}

// renderCanvasNodeCard renders a spacious, crisp 5-row node card.
func (m *App) renderCanvasNodeCard(idx int, n canvas.BotNode, cardW, absY, absX int) []string {
	sel := idx == m.ctrlIdx
	spinFrames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	dotChar, dotStyle := "○", stMuted
	bColor := colCardBorder
	statusText := "已停下"
	switch n.Status {
	case canvas.StatusRunning:
		dotChar = spinFrames[(m.ctrlAnimFrame+idx*2)%len(spinFrames)]
		dotStyle = stLive
		bColor = colLive
		statusText = "运行中"
	case canvas.StatusWaiting:
		if m.ctrlAnimFrame%2 == 0 {
			dotChar = "▲"
		} else {
			dotChar = "△"
		}
		dotStyle = stPin
		bColor = colPin
		statusText = "等确认"
	case canvas.StatusIdle:
		dotChar, dotStyle = "○", stMuted
		statusText = "已停下"
	case canvas.StatusDone:
		dotChar, dotStyle = "✓", stLive
		statusText = "已完成"
	}
	if sel {
		bColor = colAccent
	}

	inW := maxInt(20, cardW-2)
	bSt := lipgloss.NewStyle().Foreground(bColor)
	bg := colCardSurface
	if sel {
		bg = colSelBg
	}
	surf := lipgloss.NewStyle().Background(bg)

	// Row 1: "⠋ #01 角色名"
	numTag, roleTitle := formatNodeDisplay(n, idx)
	roleMax := maxInt(6, inW-runewidth.StringWidth(numTag)-6)
	roleStr := truncate(roleTitle, roleMax)
	row1Content := surf.Render(" ") +
		lipgloss.NewStyle().Background(bg).Foreground(dotStyle.GetForeground()).Render(dotChar) +
		surf.Render(" ") +
		lipgloss.NewStyle().Background(bg).Foreground(colAccent).Render(numTag) +
		surf.Render(" ") +
		lipgloss.NewStyle().Background(bg).Foreground(colText).Render(roleStr)
	row1Pad := maxInt(0, inW-lipgloss.Width(row1Content))
	row1 := row1Content + surf.Render(strings.Repeat(" ", row1Pad))

	// Row 2: slim progress + status on left, rel + model right-aligned
	agentTag := strings.ToUpper(n.Agent)
	if agentTag == "" {
		agentTag = "AGENT"
	}
	modelColor := colMuted
	switch strings.ToLower(n.Agent) {
	case "agy":
		modelColor = colAgy
	case "codex":
		modelColor = colCodex
	case "grok":
		modelColor = colSched
	}
	if localLbl := m.nodeLocalModelLabel(n); localLbl != "" {
		agentTag = localLbl
		modelColor = colTealFg
	}
	relTag := lipgloss.NewStyle().Background(bg).Foreground(colMuted).Render("独立 · ")
	if n.Role == canvas.RoleChief {
		relTag = lipgloss.NewStyle().Background(bg).Foreground(colMuted).Render("总控 · ")
	} else if pl := m.findPeerLink(n.Codename); pl != nil {
		relTag = lipgloss.NewStyle().Background(bg).Foreground(colAccent).Render(fmt.Sprintf("⇄%d/%d · ", pl.Rounds, pl.MaxRounds))
	}
	rightMeta := relTag + lipgloss.NewStyle().Background(bg).Foreground(modelColor).Render(agentTag)
	rightMetaW := lipgloss.Width(rightMeta)

	stageLbl := statusText
	if n.Stage != "" && n.Status == canvas.StatusRunning {
		stageLbl = "运行 · " + n.Stage
	}
	prog := renderSlimProg(n.StageIndex, bg)
	stMax := maxInt(4, inW-rightMetaW-lipgloss.Width(prog)-4)
	leftMeta := surf.Render(" ") + prog + surf.Render(" ") + lipgloss.NewStyle().Background(bg).Foreground(colMuted).Render(truncate(stageLbl, stMax))
	midGap := maxInt(1, inW-lipgloss.Width(leftMeta)-rightMetaW-1)
	row2 := leftMeta + surf.Render(strings.Repeat(" ", midGap)) + rightMeta + surf.Render(" ")

	// Row 3: live 1-line status
	spot := n.LastLine
	if spot == "" {
		spot = "点击查看身份档案与终端…"
	}
	spotCol := colMuted
	if n.Status == canvas.StatusWaiting {
		spotCol = colPin
	}
	spotContent := surf.Render(" ") + lipgloss.NewStyle().Background(bg).Foreground(spotCol).Render(truncate(spot, inW-2))
	spotPad := maxInt(0, inW-lipgloss.Width(spotContent))
	row3 := spotContent + surf.Render(strings.Repeat(" ", spotPad))

	r0 := bSt.Render("╭" + strings.Repeat("─", inW) + "╮")
	r1 := bSt.Render("│") + row1 + bSt.Render("│")
	r2 := bSt.Render("│") + row2 + bSt.Render("│")
	r3 := bSt.Render("│") + row3 + bSt.Render("│")
	r4 := bSt.Render("╰" + strings.Repeat("─", inW) + "╯")

	for ry := 0; ry < 5; ry++ {
		m.hits = append(m.hits, hitRegion{
			y:      absY + ry,
			xStart: absX,
			xEnd:   absX + cardW,
			action: "select_ctrl",
			arg:    fmt.Sprintf("%d", idx),
		})
	}
	return []string{r0, r1, r2, r3, r4}
}

// renderControlDetail renders a Side-by-Side Detail View:
// Left (~36%): Structured, color-coded Agent Identification Card (角色 / 职责 / 权限 / 状态 / 关系).
// Right (~64%): Full-height semantic-colored Live Terminal Stream.
func (m *App) renderControlDetail(w, h, startY, offsetX int) []string {
	lines := make([]string, 0, h)
	nodes := m.canvasState.Nodes
	var n canvas.BotNode
	isArchived := false
	if m.ctrlDoneWorker != nil {
		wk := m.ctrlDoneWorker
		isArchived = true
		n = canvas.BotNode{
			ID:         wk.ID,
			Role:       canvas.RoleWorker,
			Codename:   wk.Codename,
			Name:       wk.Role,
			Agent:      wk.Agent,
			Project:    wk.Project,
			LoopGoal:   wk.Task,
			Stage:      "已完成 · 已释放内存",
			StageIndex: 3,
			Cwd:        wk.Cwd,
			Status:     canvas.StatusDone,
			LastLine:   wk.Summary,
		}
	} else {
		if len(nodes) == 0 || m.ctrlIdx < 0 || m.ctrlIdx >= len(nodes) {
			lines = append(lines, "", "  "+stMuted.Render("当前暂无节点"))
			return lines
		}
		n = nodes[m.ctrlIdx]
	}

	innerW := maxInt(64, w-4)
	bSt := lipgloss.NewStyle().Foreground(colCardBorder)
	surf := lipgloss.NewStyle().Background(colCardSurface)

	// 0. Top Navigation & Action Bar (clean, zero clutter)
	numTag, roleTitle := formatNodeDisplay(n, m.ctrlIdx)
	backBtn := stBtn.Render("← 返回画布 (Esc)")
	crumb := stMuted.Render("  身份档案 / ") + lipgloss.NewStyle().Foreground(colAccent).Render(numTag) + stText.Render(" "+truncate(roleTitle, 24))
	prevBtn := stBtn.Render("◀ 上一个")
	nextBtn := stBtn.Render("下一个 ▶")
	jumpBtn := lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 1).Render("↗ 跳到窗格")
	steerBtn := lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render("✎ 发指令")

	var navRightParts []string
	var navRightActions []struct {
		w      int
		action string
	}
	if n.Status == canvas.StatusWaiting {
		approveBtn := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("✓ 允许继续")
		navRightParts = append(navRightParts, approveBtn)
		navRightActions = append(navRightActions, struct {
			w      int
			action string
		}{lipgloss.Width(approveBtn), "approve_ctrl"})
	}
	navRightParts = append(navRightParts, steerBtn)
	navRightActions = append(navRightActions, struct {
		w      int
		action string
	}{lipgloss.Width(steerBtn), "steer_node"})
	if n.Role != canvas.RoleChief {
		closeBtn := stBtnDanger.Render("✕ 关闭释放")
		navRightParts = append(navRightParts, closeBtn)
		navRightActions = append(navRightActions, struct {
			w      int
			action string
		}{lipgloss.Width(closeBtn), "close_ctrl"})
	}
	navRightParts = append(navRightParts, jumpBtn, prevBtn, nextBtn)
	navRightActions = append(navRightActions,
		struct {
			w      int
			action string
		}{lipgloss.Width(jumpBtn), "focus_ctrl"},
		struct {
			w      int
			action string
		}{lipgloss.Width(prevBtn), "prev_ctrl"},
		struct {
			w      int
			action string
		}{lipgloss.Width(nextBtn), "next_ctrl"},
	)

	navRight := strings.Join(navRightParts, " ")
	navLeft := backBtn + crumb
	navGap := maxInt(2, innerW-lipgloss.Width(navLeft)-lipgloss.Width(navRight))

	navY := startY + 1
	m.hits = append(m.hits, hitRegion{y: navY, xStart: offsetX + 2, xEnd: offsetX + 2 + lipgloss.Width(backBtn), action: "back_canvas"})
	curRX := offsetX + 2 + lipgloss.Width(navLeft) + navGap
	for _, act := range navRightActions {
		m.hits = append(m.hits, hitRegion{y: navY, xStart: curRX, xEnd: curRX + act.w, action: act.action})
		curRX += act.w + 1
	}
	lines = append(lines, "", "  "+navLeft+strings.Repeat(" ", navGap)+navRight, "")

	// Split remaining height into Left ID Card (36%) + Gap (2) + Right Live Terminal (64%)
	paneH := maxInt(12, h-len(lines)-1)
	leftW := clampInt(innerW*37/100, 38, 56)
	rightW := maxInt(32, innerW-leftW-2)
	leftIn := leftW - 2
	rightIn := rightW - 2

	// --- Resolve semantic ID fields ---
	statusLabel := "○ 离线未接入"
	statusCol := colMuted
	pillBg := colPillBg
	pct := 0
	switch n.Status {
	case canvas.StatusRunning:
		statusLabel = "● 运行中"
		statusCol = colLive
		pillBg = colGreenPillBg
		pct = minInt(95, (n.StageIndex+1)*25)
	case canvas.StatusWaiting:
		statusLabel = "▲ 需你确认"
		statusCol = colPin
		pillBg = colAmberPillBg
		pct = minInt(90, (n.StageIndex+1)*25-5)
	case canvas.StatusIdle:
		statusLabel = "● 在线待命"
		statusCol = colAccent
		pillBg = colBluePillBg
		pct = minInt(85, (n.StageIndex+1)*25)
	case canvas.StatusDone:
		statusLabel = "✓ 已完成"
		statusCol = colLive
		pillBg = colGreenPillBg
		pct = 100
	}

	modelPillBg := colBluePillBg
	modelPillFg := colAgy
	switch strings.ToLower(n.Agent) {
	case "codex":
		modelPillBg = colGreenPillBg
		modelPillFg = colTealFg
	case "grok":
		modelPillBg = colAmberPillBg
		modelPillFg = colPin
	case "agy":
		modelPillBg = colPurplePillBg
		modelPillFg = colPurpleFg
	}
	agentUpper := strings.ToUpper(n.Agent)
	if agentUpper == "" {
		agentUpper = "AGENT"
	}
	if localLbl := m.nodeLocalModelLabel(n); localLbl != "" {
		agentUpper = agentUpper + " · " + localLbl
		modelPillBg = colGreenPillBg
		modelPillFg = colTealFg
	}

	duty := strings.TrimSpace(n.LoopGoal)
	for _, wk := range m.saState.Workers {
		if strings.EqualFold(wk.Codename, n.Codename) || (n.RexBlock != "" && wk.RexBlock == n.RexBlock) {
			if strings.TrimSpace(wk.Task) != "" {
				duty = strings.TrimSpace(wk.Task)
			}
			break
		}
	}
	if duty == "" {
		if n.Role == canvas.RoleChief {
			duty = "唯一面向你的对话总控入口：拆解任务、派发后台子 Agent、汇总结果与转达拍板。"
		} else {
			duty = "负责当前单一具体子任务，完成后自动回传总控。"
		}
	}

	permAuto := "安全只读命令（ls / rg / 查资料 / 汇报）"
	permHuman := "写入 / 删除 / 推送 / 外发邮件与消息"
	switch {
	case n.Role == canvas.RoleChief:
		permAuto = "统筹拆解任务、查询台账、派发子 Agent"
		permHuman = "超 3 个并行 / 不可逆或外部发布操作"
	case strings.EqualFold(n.Agent, "codex"):
		permAuto = "工作区内代码读写、构建与本地测试"
		permHuman = "删除文件 / git push / 外部发布"
	case strings.EqualFold(n.Agent, "grok"):
		permAuto = "公开联网调研与资料整理（只读）"
		permHuman = "禁止修改本地代码与执行写操作"
	}

	relBadgeBg := colBluePillBg
	relBadgeFg := colAccent
	relTitle := "独立负责"
	relSub := "直属 CHIEF-01 总控管理"
	if n.Role == canvas.RoleChief {
		relBadgeBg = colPurplePillBg
		relBadgeFg = colPurpleFg
		relTitle = "顶层总控"
		relSub = fmt.Sprintf("统筹调度 %d 个后台子 Agent", maxInt(0, len(nodes)-1))
	} else if pl := m.findPeerLink(n.Codename); pl != nil {
		partner := pl.MemberA
		if strings.EqualFold(partner, n.Codename) {
			partner = pl.MemberB
		}
		relTitle = fmt.Sprintf("⇄ 结对 %d/%d 轮", pl.Rounds, pl.MaxRounds)
		relSub = "与 " + partner + " 互相商量对齐"
		if pl.Escalated {
			relBadgeBg = colAmberPillBg
			relBadgeFg = colPin
			relSub = "与 " + partner + " 商量满 3 轮 · 等你拍板"
		}
	}

	// Helper to emit padded rows inside the Left ID Card
	idRow := func(styled string) string {
		pad := maxInt(0, leftIn-lipgloss.Width(styled))
		return bSt.Render("│") + styled + surf.Render(strings.Repeat(" ", pad)) + bSt.Render("│")
	}
	idBlank := func() string {
		return bSt.Render("│") + surf.Render(strings.Repeat(" ", leftIn)) + bSt.Render("│")
	}
	idDiv := func() string {
		return bSt.Render("├" + strings.Repeat("─", leftIn) + "┤")
	}
	idSectionTag := func(tag string, fg, bg lipgloss.AdaptiveColor) string {
		return surf.Render(" ") + lipgloss.NewStyle().Background(bg).Foreground(fg).Render(" "+tag+" ")
	}

	// Build Left Column: Structured, color-coded Agent Identification Card
	statusPill := lipgloss.NewStyle().Background(pillBg).Foreground(statusCol).Padding(0, 1).Render(statusLabel)
	modelPill := lipgloss.NewStyle().Background(modelPillBg).Foreground(modelPillFg).Padding(0, 1).Render(agentUpper)
	topLeft := surf.Render(" ") + statusPill + surf.Render(" ") + modelPill
	topRight := lipgloss.NewStyle().Background(colCardSurface).Foreground(colAccent).Render(numTag + " ")
	topGap := maxInt(1, leftIn-lipgloss.Width(topLeft)-lipgloss.Width(topRight))

	progBar := renderSlimProg(n.StageIndex, colCardSurface)
	cwdShort := n.Cwd
	if cwdShort == "" {
		cwdShort = "~"
	}
	spot := n.LastLine
	if spot == "" {
		spot = "等待指令输入…"
	}
	spotCol := colText
	if n.Status == canvas.StatusWaiting {
		spotCol = colPin
	}

	var leftCol []string
	leftCol = append(leftCol,
		bSt.Render("╭"+strings.Repeat("─", leftIn)+"╮"),
		idBlank(),
		idRow(topLeft+surf.Render(strings.Repeat(" ", topGap))+topRight),
		idRow(surf.Render("  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colText).Render(truncate(roleTitle, leftIn-3))),
		idRow(surf.Render("  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colMuted).Render(truncate(cwdShort, leftIn-3))),
		idBlank(),
		idDiv(),
		idBlank(),
		idRow(idSectionTag("状态", statusCol, pillBg)+surf.Render("  ")+progBar+surf.Render(" ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(statusCol).Render(fmt.Sprintf("%s · %d%%", n.Stage, pct))),
		idRow(idSectionTag("关系", relBadgeFg, relBadgeBg)+surf.Render("  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(relBadgeFg).Render(relTitle)+surf.Render("  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colMuted).Render(truncate(relSub, maxInt(6, leftIn-lipgloss.Width(relTitle)-13)))),
		idBlank(),
		idRow(idSectionTag("核心职责", colPurpleFg, colPurplePillBg)),
	)
	for _, dl := range wrapDisplayWidth(duty, leftIn-4, 4) {
		leftCol = append(leftCol, idRow(surf.Render("  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colText).Render(dl)))
	}
	leftCol = append(leftCol,
		idBlank(),
		idRow(idSectionTag("权限边界", colTealFg, colGreenPillBg)),
		idRow(surf.Render("  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colLive).Render("✓ 自放行  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colMuted).Render(truncate(permAuto, maxInt(6, leftIn-13)))),
		idRow(surf.Render("  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colPin).Render("▲ 转审批  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colMuted).Render(truncate(permHuman, maxInt(6, leftIn-13)))),
		idBlank(),
		idRow(idSectionTag("此刻动态", colAccent, colBluePillBg)),
	)
	for _, sl := range wrapDisplayWidth(spot, leftIn-4, 2) {
		leftCol = append(leftCol, idRow(surf.Render("  ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(spotCol).Render(sl)))
	}
	if n.Status == canvas.StatusWaiting && !isArchived {
		leftCol = append(leftCol, idBlank())
		btnInline := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 2).Render("✓ 点击允许继续 (y)")
		btnAbsY := startY + 3 + len(leftCol)
		m.hits = append(m.hits, hitRegion{
			y:      btnAbsY,
			xStart: offsetX + 5,
			xEnd:   offsetX + 5 + lipgloss.Width(btnInline),
			action: "approve_ctrl",
		})
		leftCol = append(leftCol, idRow(surf.Render("  ")+btnInline))
	}
	for len(leftCol) < paneH-1 {
		leftCol = append(leftCol, idBlank())
	}
	if len(leftCol) > paneH-1 {
		leftCol = leftCol[:paneH-1]
	}
	leftCol = append(leftCol, bSt.Render("╰"+strings.Repeat("─", leftIn)+"╯"))

	// Build Right Column: Full-height Semantic-Colored Live Terminal Stream
	logSurf := lipgloss.NewStyle().Background(colLogSurface)
	termHdrLeft := surf.Render(" ") + lipgloss.NewStyle().Background(colCardSurface).Foreground(colAccent).Render("▸ REX 实时终端流")
	termHdrRight := lipgloss.NewStyle().Background(colCardSurface).Foreground(colMuted).Render("每 2 秒同步 · 滚轮翻页 ")
	termHdrGap := maxInt(1, rightIn-lipgloss.Width(termHdrLeft)-lipgloss.Width(termHdrRight))

	var rightCol []string
	rightCol = append(rightCol,
		bSt.Render("╭"+strings.Repeat("─", rightIn)+"╮"),
		bSt.Render("│")+termHdrLeft+surf.Render(strings.Repeat(" ", termHdrGap))+termHdrRight+bSt.Render("│"),
		bSt.Render("├"+strings.Repeat("─", rightIn)+"┤"),
	)

	termRows := maxInt(4, paneH-4)
	raw := strings.TrimSpace(m.ctrlCapture)
	var outLines []string
	if isArchived {
		outLines = []string{
			"✓ 该助手已完成任务，进程与 MCP 已自动关闭释放内存（0 MB 占用）。",
			"",
			"最终交付摘要：",
		}
		sum := strings.TrimSpace(n.LastLine)
		if sum == "" {
			sum = "（无文字摘要）"
		}
		outLines = append(outLines, wrapDisplayWidth(sum, rightIn-4, 8)...)
		outLines = append(outLines, "", "如需基于这份成果继续修改，直接在「#00 总控助手」里说就行。")
	} else if raw == "" {
		outLines = []string{"（暂无终端输出，等待该 Agent 产生新动态…）"}
	} else {
		outLines = strings.Split(raw, "\n")
		maxOff := maxInt(0, len(outLines)-termRows)
		if m.ctrlLogOffset > maxOff {
			m.ctrlLogOffset = maxOff
		}
		if m.ctrlLogOffset < 0 {
			m.ctrlLogOffset = 0
		}
		endIdx := len(outLines) - m.ctrlLogOffset
		startIdx := maxInt(0, endIdx-termRows)
		outLines = outLines[startIdx:endIdx]
	}

	for i := 0; i < termRows; i++ {
		txt := ""
		if i < len(outLines) {
			txt = outLines[i]
		}
		trimmed := padRight(truncate(txt, rightIn-2), rightIn-2)
		lineColor := colText
		low := strings.ToLower(txt)
		trimS := strings.TrimSpace(txt)
		switch {
		case strings.Contains(low, "error") || strings.Contains(low, "fail") || strings.Contains(low, "panic"):
			lineColor = colDanger
		case strings.Contains(low, "requesting permission") || strings.Contains(low, "run this command") || strings.Contains(low, "warning"):
			lineColor = colPin
		case strings.Contains(txt, "✓") || strings.Contains(low, "pass") || strings.Contains(txt, "就位") || strings.Contains(txt, "完成"):
			lineColor = colLive
		case strings.HasPrefix(trimS, "•") || strings.HasPrefix(trimS, "Ran ") || strings.HasPrefix(trimS, "Opened ") || strings.HasPrefix(trimS, "Explored "):
			lineColor = colAccent
		case strings.Contains(low, "http://") || strings.Contains(low, "https://") || strings.Contains(txt, "/Users/"):
			lineColor = colTealFg
		case strings.HasPrefix(trimS, "└") || strings.HasPrefix(trimS, "Tip:") || strings.HasPrefix(trimS, "? ") || strings.HasPrefix(trimS, "› "):
			lineColor = colMuted
		}
		rightCol = append(rightCol, bSt.Render("│")+logSurf.Foreground(lineColor).Render(" "+trimmed+" ")+bSt.Render("│"))
	}
	rightCol = append(rightCol, bSt.Render("╰"+strings.Repeat("─", rightIn)+"╯"))

	// Merge Left ID Card + Right Live Terminal row by row
	for i := 0; i < paneH; i++ {
		l := strings.Repeat(" ", leftW)
		if i < len(leftCol) {
			l = leftCol[i]
		}
		r := ""
		if i < len(rightCol) {
			r = rightCol[i]
		}
		lines = append(lines, "  "+padStyled(l, leftW)+"  "+r)
	}
	return lines
}

// wrapDisplayWidth wraps CJK/ASCII text cleanly to maxCols display width, capped at maxLines.
func wrapDisplayWidth(s string, maxCols, maxLines int) []string {
	if maxCols <= 4 || maxLines <= 0 {
		return nil
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " ")
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	curW := 0
	runes := []rune(s)
	for i, r := range runes {
		rw := runewidth.RuneWidth(r)
		if curW+rw > maxCols {
			if len(out)+1 >= maxLines {
				out = append(out, truncate(cur.String(), maxInt(2, maxCols-1))+"…")
				return out
			}
			out = append(out, cur.String())
			cur.Reset()
			curW = 0
		}
		cur.WriteRune(r)
		curW += rw
		if i == len(runes)-1 && cur.Len() > 0 {
			out = append(out, cur.String())
		}
	}
	return out
}

func (m *App) renderControlSupervisor(w, h, startY, offsetX int) []string {
	lines := make([]string, 0, h)
	innerW := maxInt(60, w-4)
	bSt := lipgloss.NewStyle().Foreground(colCardBorder)
	surf := lipgloss.NewStyle().Background(colCardSurface)

	backBtn := stBtn.Render("← 返回画布 (Esc)")
	gcBtn := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("🧹 立刻减压")
	navLeft := backBtn + stMuted.Render("  系统压力仪表盘")
	navGap := maxInt(2, innerW-lipgloss.Width(navLeft)-lipgloss.Width(gcBtn))
	navY := startY + 1
	m.hits = append(m.hits,
		hitRegion{y: navY, xStart: offsetX + 2, xEnd: offsetX + 2 + lipgloss.Width(backBtn), action: "back_canvas"},
		hitRegion{y: navY, xStart: offsetX + 2 + lipgloss.Width(navLeft) + navGap, xEnd: offsetX + 2 + innerW, action: "gc_workers"},
	)
	lines = append(lines, "", "  "+navLeft+strings.Repeat(" ", navGap)+gcBtn, "")

	sup := m.saState.Supervisor
	totalMB := sup.TotalMemMB
	if totalMB <= 0 || !sup.Alive || time.Since(sup.LastTickAt) > 30*time.Second {
		totalMB, sup.AgentProcs, sup.MCPProcs = superagent.MeasureMemoryUsage()
	}

	// Count live active agents (Router + active Workers)
	activeWorkers := 0
	var activeNames []string
	for idx, wk := range m.saState.Workers {
		if (wk.Status == superagent.WorkerRunning || wk.Status == superagent.WorkerWaiting) && wk.RexBlock != "" {
			activeWorkers++
			numTag := extractNumTag(wk.Codename, idx+1)
			activeNames = append(activeNames, fmt.Sprintf("%s %s（%s）", numTag, wk.Role, strings.ToUpper(wk.Agent)))
		}
	}
	totalAgents := activeWorkers
	if m.saState.Router.RexBlock != "" {
		totalAgents++
	}

	// Intuitive pressure level
	levelLabel := "舒适"
	levelFg := colLive
	levelBg := colGreenPillBg
	if totalMB >= superagent.MemoryWarnThresholdMB {
		levelLabel = "紧张 · 自动减压中"
		levelFg = colDanger
		levelBg = lipgloss.AdaptiveColor{Light: "#FDECEC", Dark: "#3B1D1D"}
	} else if totalMB >= superagent.MemoryWarnThresholdMB*0.75 {
		levelLabel = "偏高 · 留意内存"
		levelFg = colPin
		levelBg = colAmberPillBg
	}

	// Centered, spacious minimal Gauge Card (max 74 cols wide — zero clutter!)
	cardW := minInt(74, innerW)
	cardIn := cardW - 2
	leftPad := strings.Repeat(" ", maxInt(2, (w-cardW)/2))

	row := func(styled string) string {
		pad := maxInt(0, cardIn-lipgloss.Width(styled))
		return leftPad + bSt.Render("│") + styled + surf.Render(strings.Repeat(" ", pad)) + bSt.Render("│")
	}
	blank := func() string {
		return leftPad + bSt.Render("│") + surf.Render(strings.Repeat(" ", cardIn)) + bSt.Render("│")
	}
	div := func() string {
		return leftPad + bSt.Render("├"+strings.Repeat("─", cardIn)+"┤")
	}

	// Memory gauge bar
	ratio := totalMB / superagent.MemoryWarnThresholdMB
	if ratio > 1.0 {
		ratio = 1.0
	}
	if ratio < 0 {
		ratio = 0
	}
	barW := maxInt(16, cardIn-26)
	filled := int(float64(barW) * ratio)
	gaugeBar := lipgloss.NewStyle().Background(colCardSurface).Foreground(levelFg).Render(strings.Repeat("━", filled)) +
		lipgloss.NewStyle().Background(colCardSurface).Foreground(colCardBorder).Render(strings.Repeat("─", maxInt(0, barW-filled)))

	// Agent slot bar (e.g. ■ □ □)
	var slotStr strings.Builder
	for i := 0; i < superagent.MaxActiveWorkers; i++ {
		if i < activeWorkers {
			slotStr.WriteString(lipgloss.NewStyle().Background(colCardSurface).Foreground(colAccent).Render("● "))
		} else {
			slotStr.WriteString(lipgloss.NewStyle().Background(colCardSurface).Foreground(colCardBorder).Render("○ "))
		}
	}

	// Recent 3 auto-relief / cleanup actions only
	var recentActions []string
	for i := len(m.saState.Events) - 1; i >= 0 && len(recentActions) < 3; i-- {
		ev := m.saState.Events[i]
		if strings.Contains(ev.Summary, "回收") || strings.Contains(ev.Summary, "减压") || strings.Contains(ev.Summary, "关闭") || ev.Codename == "SUPERVISOR" {
			recentActions = append(recentActions, fmt.Sprintf("%s  %s", ev.Time.Format("15:04"), ev.Summary))
		}
	}

	var card []string
	card = append(card,
		leftPad+bSt.Render("╭"+strings.Repeat("─", cardIn)+"╮"),
		blank(),
		row(surf.Render("  ")+lipgloss.NewStyle().Background(levelBg).Foreground(levelFg).Padding(0, 1).Render("压力："+levelLabel)+surf.Foreground(colMuted).Render(fmt.Sprintf("   超 %.0f MB 自动停掉不必要进程", superagent.MemoryWarnThresholdMB))),
		blank(),
		row(surf.Foreground(colMuted).Render("  内存占用   ")+gaugeBar+surf.Foreground(levelFg).Render(fmt.Sprintf("  %.0f MB", totalMB))),
		row(surf.Foreground(colMuted).Render(fmt.Sprintf("             含 Agent %d 进程 · MCP/脚本 %d 进程", sup.AgentProcs, sup.MCPProcs))),
		blank(),
		div(),
		blank(),
		row(surf.Foreground(colMuted).Render("  当前开着   ")+lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render(fmt.Sprintf("%d 个 Agent", totalAgents))+surf.Foreground(colMuted).Render(fmt.Sprintf("（总控 1 + 后台 %d/%d）  ", activeWorkers, superagent.MaxActiveWorkers))+slotStr.String()),
	)
	if len(activeNames) == 0 {
		card = append(card, row(surf.Foreground(colMuted).Render("             目前没有后台助手在跑，很轻松")))
	} else {
		for _, nm := range activeNames {
			card = append(card, row(surf.Foreground(colText).Render("             · "+truncate(nm, cardIn-17))))
		}
	}
	compactHint := fmt.Sprintf("已聊 %d / %d 轮（满 %d 轮且空闲 30 秒自动 /compact）", sup.RouterTurnsSinceCompact, superagent.RouterAutoCompactTurns, superagent.RouterAutoCompactTurns)
	card = append(card,
		blank(),
		div(),
		blank(),
		row(surf.Foreground(colMuted).Render("  自动压缩   ")+surf.Foreground(colText).Render(truncate(compactHint, cardIn-14))),
		row(surf.Foreground(colMuted).Render("  最近自动减压")),
	)
	if len(recentActions) == 0 {
		card = append(card, row(surf.Foreground(colMuted).Render("  暂无自动清理记录（做完 15 秒自动关窗，超线自动清理孤立/卡死窗格）")))
	} else {
		for _, a := range recentActions {
			card = append(card, row(surf.Foreground(colTealFg).Render("  ✓ "+truncate(a, cardIn-6))))
		}
	}
	card = append(card, blank(), leftPad+bSt.Render("╰"+strings.Repeat("─", cardIn)+"╯"))

	// Vertically center the minimal gauge card
	remH := maxInt(0, h-len(lines)-1)
	topPad := maxInt(0, (remH-len(card))/2)
	for i := 0; i < topPad; i++ {
		lines = append(lines, "")
	}
	lines = append(lines, card...)
	return lines
}

type runTreeRow struct {
	isFolder bool
	project  string
	group    superagent.ProjectRunGroup
	run      *superagent.RunRecord
}

func (m *App) runTreeRows() []runTreeRow {
	groups := superagent.GroupRunsByProject(m.saRuns)
	var rows []runTreeRow
	for _, g := range groups {
		rows = append(rows, runTreeRow{
			isFolder: true,
			project:  g.Project,
			group:    g,
		})
		if !m.ctrlRunCollapsed[g.Project] {
			for i := range g.Runs {
				rec := g.Runs[i]
				rows = append(rows, runTreeRow{
					isFolder: false,
					project:  g.Project,
					group:    g,
					run:      &rec,
				})
			}
		}
	}
	return rows
}

func (m *App) renderControlRuns(w, h, startY, offsetX int) []string {
	lines := make([]string, 0, h)
	innerW := maxInt(64, w-4)
	bSt := lipgloss.NewStyle().Foreground(colCardBorder)
	surf := lipgloss.NewStyle().Background(colCardSurface)

	groups := superagent.GroupRunsByProject(m.saRuns)
	archCnt := len(m.allArchivedWorkers())
	ovPill := lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 1).Render(fmt.Sprintf("项目总览 (%d)", len(groups)))
	wkPill := lipgloss.NewStyle().Background(colPillBg).Foreground(colMuted).Padding(0, 1).Render(fmt.Sprintf("助手明细检索 (%d)", archCnt))
	hint := stMuted.Render("   右侧滚轮 / PgUp·PgDn 浏览完整复盘 · 按 d 切到助手检索")
	navY := startY + 1
	ovW := lipgloss.Width(ovPill)
	wkW := lipgloss.Width(wkPill)
	m.hits = append(m.hits,
		hitRegion{y: navY, xStart: offsetX + 2, xEnd: offsetX + 2 + ovW, action: "show_runs_overview"},
		hitRegion{y: navY, xStart: offsetX + 2 + ovW + 1, xEnd: offsetX + 2 + ovW + 1 + wkW, action: "show_runs_workers"},
	)
	lines = append(lines, "", "  "+ovPill+" "+wkPill+hint, "")

	paneH := maxInt(12, h-len(lines)-1)
	leftW := clampInt(innerW*28/100, 32, 42)
	rightW := maxInt(40, innerW-leftW-2)
	leftIn := leftW - 2
	rightIn := rightW - 2
	m.ctrlRunSplitX = offsetX + 2 + leftW + 1

	rows := m.runTreeRows()
	if len(rows) > 0 {
		m.ctrlRunIdx = clampInt(m.ctrlRunIdx, 0, len(rows)-1)
	}

	// Left Column: Project Folder -> Run Sessions Tree
	var leftCol []string
	leftTitle := fmt.Sprintf("项目复盘（%d 项目 · %d 次）", len(groups), len(m.saRuns))
	leftCol = append(leftCol,
		bSt.Render("╭"+strings.Repeat("─", leftIn)+"╮"),
		bSt.Render("│")+surf.Render(" ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colPurpleFg).Render(padRight(truncate(leftTitle, leftIn-2), leftIn-2))+surf.Render(" ")+bSt.Render("│"),
		bSt.Render("├"+strings.Repeat("─", leftIn)+"┤"),
	)
	if len(rows) == 0 {
		leftCol = append(leftCol,
			bSt.Render("│")+surf.Foreground(colMuted).Render(" "+padRight("暂无归档记录", leftIn-2)+" ")+bSt.Render("│"),
		)
	} else {
		for i, row := range rows {
			if len(leftCol) >= paneH-2 {
				break
			}
			sel := i == m.ctrlRunIdx
			bg := colCardSurface
			if sel {
				bg = colSelBg
			}
			s := lipgloss.NewStyle().Background(bg)
			lead := s.Foreground(colMuted).Render(" ")
			if sel {
				lead = s.Foreground(colAccent).Render("▎")
			}
			curY := startY + 3 + len(leftCol)
			if row.isFolder {
				arrow := "▾"
				if m.ctrlRunCollapsed[row.project] {
					arrow = "▸"
				}
				meta := fmt.Sprintf(" %d次·%d助", len(row.group.Runs), row.group.TotalWorkers)
				nameW := maxInt(8, leftIn-lipgloss.Width(meta)-7)
				r1 := lead + s.Foreground(colPurpleFg).Render(" "+arrow+" 📁 ") + s.Foreground(colText).Render(truncate(row.project, nameW)) + s.Foreground(colMuted).Render(meta)
				r1Pad := maxInt(0, leftIn-lipgloss.Width(r1))
				m.hits = append(m.hits, hitRegion{y: curY, xStart: offsetX + 2, xEnd: offsetX + 2 + leftW, action: "select_run", arg: fmt.Sprintf("%d", i)})
				leftCol = append(leftCol, bSt.Render("│")+r1+s.Render(strings.Repeat(" ", r1Pad))+bSt.Render("│"))
			} else if row.run != nil {
				rec := *row.run
				if len(leftCol)+2 > paneH-1 {
					break
				}
				tsLabel := rec.StartedAt.Format("01-02 15:04")
				r1 := lead + s.Foreground(colMuted).Render("   ") + s.Foreground(colText).Render(truncate(tsLabel, leftIn-14)) + s.Foreground(colAccent).Render(fmt.Sprintf("  %d助手", rec.Metrics.TotalWorkers))
				r1Pad := maxInt(0, leftIn-lipgloss.Width(r1))
				r2 := s.Foreground(colMuted).Render("    " + truncate(fmt.Sprintf("完%d · 放行%d · 拍板%d", rec.Metrics.CompletedWorkers, rec.Metrics.AutoApprovedCnt, rec.Metrics.HumanDecisionCnt), leftIn-5))
				r2Pad := maxInt(0, leftIn-lipgloss.Width(r2))
				for dy := 0; dy < 2; dy++ {
					m.hits = append(m.hits, hitRegion{y: curY + dy, xStart: offsetX + 2, xEnd: offsetX + 2 + leftW, action: "select_run", arg: fmt.Sprintf("%d", i)})
				}
				leftCol = append(leftCol,
					bSt.Render("│")+r1+s.Render(strings.Repeat(" ", r1Pad))+bSt.Render("│"),
					bSt.Render("│")+r2+s.Render(strings.Repeat(" ", r2Pad))+bSt.Render("│"),
				)
			}
		}
	}
	for len(leftCol) < paneH-1 {
		leftCol = append(leftCol, bSt.Render("│")+surf.Render(strings.Repeat(" ", leftIn))+bSt.Render("│"))
	}
	leftCol = append(leftCol, bSt.Render("╰"+strings.Repeat("─", leftIn)+"╯"))

	// Right Column: Scrollable 4-Section View (1. Dashboard -> 2. Overview -> 3. Clickable Artifact Library -> 4. Details)
	var detailLines []string
	detailOpenHits := make(map[int]string) // detailLines index -> target path/URL to open on click
	addLine := func(styled string) {
		detailLines = append(detailLines, styled)
	}
	addClickableLine := func(styled, openTarget string) {
		idx := len(detailLines)
		detailLines = append(detailLines, styled)
		if openTarget != "" {
			detailOpenHits[idx] = openTarget
		}
	}
	addBlank := func() {
		detailLines = append(detailLines, "")
	}
	renderArtifactLibrary := func(targetRuns []superagent.RunRecord) {
		groups := superagent.CollectProjectArtifacts(targetRuns)
		totalArts := 0
		for _, ag := range groups {
			totalArts += len(ag.Items)
		}
		if totalArts == 0 {
			addLine(surf.Foreground(colMuted).Render("  （暂未提取到可点击的历史产物）"))
			return
		}
		for _, ag := range groups {
			addLine(surf.Foreground(colAccent).Render(fmt.Sprintf("  ▸ %s（%d）", ag.Title, len(ag.Items))))
			limit := 8
			for idx, it := range ag.Items {
				if idx >= limit {
					addLine(surf.Foreground(colMuted).Render(fmt.Sprintf("    … 其余 %d 项已折叠，可在归档历史搜索", len(ag.Items)-limit)))
					break
				}
				btn := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("↗ 打开")
				srcTag := surf.Foreground(colMuted).Render("  [" + it.Source + "]")
				avail := maxInt(16, rightIn-lipgloss.Width(btn)-lipgloss.Width(srcTag)-8)
				dispTitle := it.Title
				if dispTitle == "" {
					dispTitle = it.Label
				}
				line := surf.Render("    ") + btn + surf.Render(" ") + surf.Foreground(colText).Render(truncate(dispTitle, avail)) + srcTag
				addClickableLine(line, it.Target)
			}
		}
	}
	addWrapped := func(prefix, text string, fg lipgloss.TerminalColor, maxLines int) {
		avail := maxInt(16, rightIn-lipgloss.Width(prefix)-2)
		wrapped := wrapDisplayWidth(text, avail, maxLines)
		indent := strings.Repeat(" ", lipgloss.Width(prefix))
		for idx, seg := range wrapped {
			lead := prefix
			if idx > 0 {
				lead = indent
			}
			addLine(surf.Foreground(fg).Render(lead + seg))
		}
	}
	addSection := func(badge, hint string) {
		badgeStyled := lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render(badge)
		if hint == "" {
			addLine(surf.Render("  ") + badgeStyled)
			return
		}
		if lipgloss.Width(badgeStyled)+lipgloss.Width(hint)+6 <= rightIn {
			addLine(surf.Render("  ") + badgeStyled + surf.Foreground(colMuted).Render("  "+hint))
		} else {
			addLine(surf.Render("  ") + badgeStyled)
			addWrapped("  ", hint, colMuted, 2)
		}
	}
	addPillWrap := func(pills []string) {
		if len(pills) == 0 {
			return
		}
		maxW := maxInt(20, rightIn-2)
		cur := surf.Render("  ")
		curW := 2
		for _, p := range pills {
			pw := lipgloss.Width(p)
			sepW := 0
			if curW > 2 {
				sepW = 1
			}
			if curW > 2 && curW+sepW+pw > maxW {
				addLine(cur)
				cur = surf.Render("  ") + p
				curW = 2 + pw
			} else {
				if sepW == 1 {
					cur += surf.Render(" ")
					curW++
				}
				cur += p
				curW += pw
			}
		}
		if curW > 2 {
			addLine(cur)
		}
	}
	renderModelPills := func(routerModels, workerModels map[string]int) {
		var parts []string
		rShares := superagent.SortedModelShares(routerModels)
		if len(rShares) > 0 {
			var rNames []string
			for _, rs := range rShares {
				rNames = append(rNames, rs.Model)
			}
			parts = append(parts, lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render("总控 "+strings.Join(rNames, "/")))
		}
		wShares := superagent.SortedModelShares(workerModels)
		for _, ws := range wShares {
			bg := colBluePillBg
			fg := colAccent
			switch ws.Model {
			case "CODEX":
				bg = colGreenPillBg
				fg = colTealFg
			case "AGY":
				bg = colBluePillBg
				fg = colAccent
			case "GROK":
				bg = colAmberPillBg
				fg = colPin
			}
			parts = append(parts, lipgloss.NewStyle().Background(bg).Foreground(fg).Padding(0, 1).Render(fmt.Sprintf("%s %d (%d%%)", ws.Model, ws.Count, ws.Percent)))
		}
		if len(parts) == 0 {
			addLine(surf.Foreground(colMuted).Render("  模型分布：暂无记录"))
			return
		}
		addPillWrap(parts)
	}
	renderWorkerBlock := func(wk superagent.WorkerTask) {
		stText, stBg, stFg := "进行中", colBluePillBg, colAccent
		switch wk.Status {
		case superagent.WorkerDone:
			stText, stBg, stFg = "✓ 完成", colGreenPillBg, colLive
		case superagent.WorkerFailed:
			stText, stBg, stFg = "✕ 失败", colPillBg, colDanger
		case superagent.WorkerWaiting:
			stText, stBg, stFg = "▲ 待拍板", colAmberPillBg, colPin
		case superagent.WorkerQueued:
			stText, stBg, stFg = "⏳ 排队", colAmberPillBg, colPin
		}
		roleName := strings.TrimSpace(wk.Role)
		if roleName == "" {
			roleName = "未命名角色"
		}
		rel := ""
		if wk.PeerWith != "" {
			rel = "  ⇄ " + wk.PeerWith
		}
		agLabel := strings.ToUpper(wk.Agent)
		if localLbl := detectLocalModelLabel(wk.Role, wk.Task); localLbl != "" {
			agLabel = agLabel + " · " + localLbl
		}
		headMeta := fmt.Sprintf("  [%s]%s", agLabel, rel)
		headAvail := maxInt(20, rightIn-lipgloss.Width(headMeta)-lipgloss.Width(stText)-14)
		titleText := fmt.Sprintf("%s · %s", wk.Codename, roleName)
		titleLines := wrapDisplayWidth(titleText, headAvail, 2)
		firstTitle := titleText
		if len(titleLines) > 0 {
			firstTitle = titleLines[0]
		}
		hLine := surf.Render("  ") +
			lipgloss.NewStyle().Background(stBg).Foreground(stFg).Padding(0, 1).Render(stText) +
			surf.Render(" ") +
			lipgloss.NewStyle().Background(colCardSurface).Foreground(colText).Render(firstTitle) +
			surf.Foreground(colTealFg).Render(headMeta)
		addLine(hLine)
		for extra := 1; extra < len(titleLines); extra++ {
			addLine(surf.Foreground(colText).Render("           " + titleLines[extra]))
		}
		body := strings.TrimSpace(wk.Summary)
		if body == "" {
			body = strings.TrimSpace(wk.Task)
		}
		if body != "" {
			addWrapped("     ", strings.Join(strings.Fields(body), " "), colMuted, 3)
		}
	}

	if len(rows) == 0 {
		addBlank()
		addLine(surf.Foreground(colMuted).Render("  派发过助手的运行会自动按项目归档复盘，空重启不再生成碎片记录。"))
	} else {
		selRow := rows[m.ctrlRunIdx]
		if selRow.isFolder {
			g := selRow.group
			// ── Section 1: Dashboard ──
			addBlank()
			addSection("01 · 项目仪表盘", "📁 "+g.Project)
			spanStr := "—"
			if !g.FirstAt.IsZero() && !g.LatestAt.IsZero() {
				spanStr = fmt.Sprintf("%s → %s（跨度 %s · 累计活跃 %s）",
					g.FirstAt.Format("2006-01-02 15:04"),
					g.LatestAt.Format("01-02 15:04"),
					superagent.FormatDurationShort(g.LatestAt.Sub(g.FirstAt)),
					superagent.FormatDurationShort(g.TotalActive))
			}
			addWrapped("  时间  ", spanStr, colText, 2)
			renderModelPills(g.RouterModels, g.WorkerModels)
			rate := 0
			if g.Metrics.TotalWorkers > 0 {
				rate = (g.Metrics.CompletedWorkers*100 + g.Metrics.TotalWorkers/2) / g.Metrics.TotalWorkers
			}
			addPillWrap([]string{
				lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render(fmt.Sprintf("运行 %d 次", len(g.Runs))),
				lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render(fmt.Sprintf("总派发 %d", g.Metrics.TotalWorkers)),
				lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render(fmt.Sprintf("完成 %d (%d%%)", g.Metrics.CompletedWorkers, rate)),
				lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colTealFg).Padding(0, 1).Render(fmt.Sprintf("自放行 %d", g.Metrics.AutoApprovedCnt)),
				lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render(fmt.Sprintf("人工拍板 %d", g.Metrics.HumanDecisionCnt)),
				lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render(fmt.Sprintf("结对 %d组/%d轮", g.Metrics.PeerPairsCnt, g.Metrics.PeerRoundsTotal)),
			})

			// ── Section 2: Auto Project Overview ──
			addBlank()
			addSection("02 · 项目简介", "Rex 根据项目进展自动生成")
			var pm superagent.ProjectMemory
			if m.saRuntime != nil {
				pm = m.saRuntime.GetProjectMemory(g.Project)
			}
			for _, para := range superagent.BuildProjectOverview(g, pm) {
				addWrapped("  • ", para, colText, 4)
			}

			// ── Section 3: Categorized Clickable Artifact Library ──
			addBlank()
			addSection("03 · 历史产物库", "按类型归类 · 直接点击任意一条用 Dia / Open Artifacts 打开")
			renderArtifactLibrary(g.Runs)

			// ── Section 4: Detailed Breakdown ──
			addBlank()
			addSection("04 · 详细记录", "旗下运行 Session · 近期分工 · 累计卡点")
			addLine(surf.Foreground(colAccent).Render("  ▸ 旗下运行 Session（点击左侧任意一条可看该次全量分工）"))
			for _, rec := range g.Runs {
				dur := rec.UpdatedAt.Sub(rec.StartedAt)
				wShares := superagent.SortedModelShares(superagent.RunWorkerModelCounts(rec))
				var mParts []string
				for _, ms := range wShares {
					mParts = append(mParts, fmt.Sprintf("%s×%d", ms.Model, ms.Count))
				}
				modelStr := strings.Join(mParts, " ")
				if modelStr == "" {
					modelStr = "—"
				}
				rowTxt := fmt.Sprintf("%s（持续 %s） · %d 助手（完 %d） · 模型 %s · 自放行 %d · 拍板 %d",
					rec.StartedAt.Format("2006-01-02 15:04"),
					superagent.FormatDurationShort(dur),
					rec.Metrics.TotalWorkers, rec.Metrics.CompletedWorkers,
					modelStr, rec.Metrics.AutoApprovedCnt, rec.Metrics.HumanDecisionCnt)
				addWrapped("    · ", rowTxt, colText, 2)
			}

			addBlank()
			addLine(surf.Foreground(colAccent).Render("  ▸ 最近助手分工（倒序展示最新 12 条，完整不截断）"))
			shown := 0
			for _, rec := range g.Runs {
				for i := len(rec.Workers) - 1; i >= 0 && shown < 12; i-- {
					renderWorkerBlock(rec.Workers[i])
					shown++
				}
				if shown >= 12 {
					break
				}
			}

			addBlank()
			addLine(surf.Foreground(colPin).Render("  ▸ 项目累计卡点与人工介入"))
			if len(g.Metrics.FrictionItems) == 0 {
				addLine(surf.Foreground(colLive).Render("    ✓ 该项目历次运行均无人工卡点或异常退出"))
			} else {
				for _, f := range g.Metrics.FrictionItems {
					addWrapped("    • ", f, colPin, 3)
				}
			}
		} else if selRow.run != nil {
			rec := *selRow.run
			// ── Section 1: Run Dashboard ──
			addBlank()
			addSection("01 · 本次运行仪表盘", "📁 "+selRow.project+" / "+rec.RunID)
			dur := rec.UpdatedAt.Sub(rec.StartedAt)
			addWrapped("  时间  ", fmt.Sprintf("启动 %s → 更新 %s（持续 %s）",
				rec.StartedAt.Format("2006-01-02 15:04:05"),
				rec.UpdatedAt.Format("15:04:05"),
				superagent.FormatDurationShort(dur)), colText, 2)
			routerMap := map[string]int{}
			if strings.TrimSpace(rec.Router.Agent) != "" {
				routerMap[strings.ToLower(rec.Router.Agent)] = 1
			}
			renderModelPills(routerMap, superagent.RunWorkerModelCounts(rec))
			rate := 0
			if rec.Metrics.TotalWorkers > 0 {
				rate = (rec.Metrics.CompletedWorkers*100 + rec.Metrics.TotalWorkers/2) / rec.Metrics.TotalWorkers
			}
			addPillWrap([]string{
				lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render(fmt.Sprintf("派发 %d", rec.Metrics.TotalWorkers)),
				lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render(fmt.Sprintf("完成 %d (%d%%)", rec.Metrics.CompletedWorkers, rate)),
				lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colTealFg).Padding(0, 1).Render(fmt.Sprintf("自放行 %d", rec.Metrics.AutoApprovedCnt)),
				lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render(fmt.Sprintf("人工拍板 %d", rec.Metrics.HumanDecisionCnt)),
				lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render(fmt.Sprintf("结对 %d组/%d轮", rec.Metrics.PeerPairsCnt, rec.Metrics.PeerRoundsTotal)),
			})

			// ── Section 2: Run Overview ──
			addBlank()
			addSection("02 · 本轮进展简介", "Rex 自动归纳")
			for _, para := range superagent.BuildRunOverview(rec) {
				addWrapped("  • ", para, colText, 4)
			}

			// ── Section 3: Run Artifact Library ──
			addBlank()
			addSection("03 · 本轮产物", "点击任意一条直接打开")
			renderArtifactLibrary([]superagent.RunRecord{rec})

			// ── Section 4: Full Details ──
			addBlank()
			addSection("04 · 详细记录", fmt.Sprintf("全量 %d 位子 Agent 分工与卡点", len(rec.Workers)))
			if len(rec.Workers) == 0 {
				addLine(surf.Foreground(colMuted).Render("  （本轮尚未派发子 Agent）"))
			} else {
				for _, wk := range rec.Workers {
					renderWorkerBlock(wk)
				}
			}

			addBlank()
			addLine(surf.Foreground(colPin).Render("  ▸ 本轮卡点与人工介入"))
			if len(rec.Metrics.FrictionItems) == 0 {
				addLine(surf.Foreground(colLive).Render("    ✓ 本轮无人工卡点或异常退出"))
			} else {
				for _, f := range rec.Metrics.FrictionItems {
					addWrapped("    • ", f, colPin, 3)
				}
			}

			addBlank()
			addWrapped("  复盘报告：", rec.ReportPath, colTealFg, 2)
		}
	}

	// Render right pane viewport with scrolling
	var rightCol []string
	rRow := func(styled string) string {
		pad := maxInt(0, rightIn-lipgloss.Width(styled))
		return bSt.Render("│") + styled + surf.Render(strings.Repeat(" ", pad)) + bSt.Render("│")
	}
	rightCol = append(rightCol, bSt.Render("╭"+strings.Repeat("─", rightIn)+"╮"))

	viewH := maxInt(4, paneH-3) // reserve top border, footer bar, bottom border
	maxScroll := maxInt(0, len(detailLines)-viewH)
	m.ctrlRunDetailSc = clampInt(m.ctrlRunDetailSc, 0, maxScroll)

	rightXStart := offsetX + 2 + leftW + 2
	for i := 0; i < viewH; i++ {
		srcIdx := m.ctrlRunDetailSc + i
		if srcIdx < len(detailLines) {
			if target, ok := detailOpenHits[srcIdx]; ok {
				curY := startY + 3 + 1 + i
				m.hits = append(m.hits, hitRegion{
					y:      curY,
					xStart: rightXStart,
					xEnd:   rightXStart + rightW,
					action: "open_artifact",
					arg:    target,
				})
			}
			rightCol = append(rightCol, rRow(detailLines[srcIdx]))
		} else {
			rightCol = append(rightCol, rRow(""))
		}
	}
	// Scroll indicator footer inside right card
	scrollHint := fmt.Sprintf("  共 %d 行", len(detailLines))
	if maxScroll > 0 {
		scrollHint = fmt.Sprintf("  ↕ 右侧滚轮 / PgUp·PgDn 滚动浏览（第 %d-%d / 共 %d 行）",
			minInt(len(detailLines), m.ctrlRunDetailSc+1),
			minInt(len(detailLines), m.ctrlRunDetailSc+viewH),
			len(detailLines))
	}
	rightCol = append(rightCol, rRow(surf.Foreground(colMuted).Render(truncate(scrollHint, rightIn-2))))
	rightCol = append(rightCol, bSt.Render("╰"+strings.Repeat("─", rightIn)+"╯"))

	for i := 0; i < paneH; i++ {
		l := strings.Repeat(" ", leftW)
		if i < len(leftCol) {
			l = leftCol[i]
		}
		r := ""
		if i < len(rightCol) {
			r = rightCol[i]
		}
		lines = append(lines, "  "+padStyled(l, leftW)+"  "+r)
	}
	return lines
}

// formatNodeDisplay converts any node (including legacy ALL-CAPS codenames like FIELD-BENCH-2)
// into a clean "#00 总控助手" or "#02 海外对标调研专员" display pair.
// detectLocalModelLabel identifies when a Worker is primarily executing on a local Spark/vLLM model
// so Control Room cards clearly distinguish local-model runs from cloud-only runs.
func detectLocalModelLabel(role, task string) string {
	low := strings.ToLower(role + " " + task)
	switch {
	case strings.Contains(low, "qwen4") || strings.Contains(low, "千问4") || strings.Contains(low, "千问 4"):
		return "本地模型·千问4"
	case strings.Contains(low, "qwen3") || strings.Contains(low, "千问3") || strings.Contains(low, "qwen-coder"):
		return "本地模型·Qwen3"
	case strings.Contains(low, "gpt-oss"):
		return "本地模型·GPT-OSS"
	case strings.Contains(low, "spark") || strings.Contains(low, "本地模型") || strings.Contains(low, "vllm") || strings.Contains(low, "ollama"):
		return "本地模型·Spark"
	default:
		return ""
	}
}

func (m *App) nodeLocalModelLabel(n canvas.BotNode) string {
	task := n.LoopGoal
	for _, wk := range m.saState.Workers {
		if strings.EqualFold(wk.Codename, n.Codename) || (n.RexBlock != "" && wk.RexBlock == n.RexBlock) {
			if strings.TrimSpace(wk.Task) != "" {
				task = wk.Task
			}
			break
		}
	}
	return detectLocalModelLabel(n.Name, task)
}

func formatNodeDisplay(n canvas.BotNode, fallbackIdx int) (string, string) {
	if n.Role == canvas.RoleChief {
		name := strings.TrimSpace(n.Name)
		if name == "" || strings.EqualFold(name, "Super-Agent Router") {
			name = "总控助手"
		}
		return "#00", name
	}
	numTag := extractNumTag(n.Codename, fallbackIdx+1)
	role := strings.TrimSpace(n.Name)
	if role == "" {
		role = "执行助手"
	}
	return numTag, role
}

func extractNumTag(codename string, fallback int) string {
	s := strings.TrimSpace(codename)
	if strings.HasPrefix(s, "#") && len(s) >= 2 {
		return s
	}
	// Extract trailing digits from legacy codenames like "DAILY-UI-13" -> "#13"
	end := len(s)
	start := end
	for start > 0 && s[start-1] >= '0' && s[start-1] <= '9' {
		start--
	}
	if start < end {
		digits := s[start:end]
		if len(digits) == 1 {
			return "#0" + digits
		}
		return "#" + digits
	}
	return fmt.Sprintf("#%02d", fallback)
}

func (m *App) findPeerLink(codename string) *superagent.PeerLink {
	for i := range m.saState.PeerLinks {
		pl := &m.saState.PeerLinks[i]
		if strings.EqualFold(pl.MemberA, codename) || strings.EqualFold(pl.MemberB, codename) {
			return pl
		}
	}
	return nil
}

func (m *App) findPeerLinkBetween(a, b string) *superagent.PeerLink {
	for i := range m.saState.PeerLinks {
		pl := &m.saState.PeerLinks[i]
		if (strings.EqualFold(pl.MemberA, a) && strings.EqualFold(pl.MemberB, b)) ||
			(strings.EqualFold(pl.MemberA, b) && strings.EqualFold(pl.MemberB, a)) {
			return pl
		}
	}
	return nil
}

func (m *App) renderControlFooter(w, y, offsetX int) string {
	type btn struct {
		key    string
		label  string
		action string
	}
	var btns []btn
	if m.ctrlDetailOpen {
		btns = append(btns, btn{"Esc", "返回画布", "back_canvas"})
		if m.ctrlIdx >= 0 && m.ctrlIdx < len(m.canvasState.Nodes) && m.canvasState.Nodes[m.ctrlIdx].Status == canvas.StatusWaiting {
			btns = append(btns, btn{"y", "允许继续", "approve_ctrl"})
		}
		btns = append(btns,
			btn{"⏎", "跳到窗格", "focus_ctrl"},
			btn{"s", "发指令/拍板", "steer_node"},
		)
		if m.ctrlIdx >= 0 && m.ctrlIdx < len(m.canvasState.Nodes) && m.canvasState.Nodes[m.ctrlIdx].Role != canvas.RoleChief {
			btns = append(btns, btn{"x", "关闭释放", "close_ctrl"})
		}
	} else if m.ctrlArtOpen {
		btns = append(btns,
			btn{"Esc", "返回画布", "back_canvas"},
			btn{"⏎", "打开产物", "refresh"},
			btn{"e", "让助手改稿", "art_revise"},
			btn{"o", "转交互作品", "art_to_open_artifacts"},
			btn{"g", "对话归类", "toggle_top_view"},
		)
	} else if m.ctrlFlyOpen {
		btns = append(btns,
			btn{"Esc", "返回画布", "back_canvas"},
			btn{"e", "新增准则", "fly_new_rule"},
			btn{"s", "同步当前对话", "refresh"},
			btn{"d", "蒸馏配方", "fly_distill"},
			btn{"Space", "启停", "refresh"},
			btn{"g", "对话归类", "toggle_top_view"},
		)
	} else if m.ctrlRunsOpen || m.ctrlArchiveOpen {
		btns = append(btns,
			btn{"Esc", "返回画布", "back_canvas"},
			btn{"r", "项目总览", "show_runs_overview"},
			btn{"d", "助手检索", "show_runs_workers"},
			btn{"g", "对话归类", "toggle_top_view"},
		)
	} else if m.ctrlInboxOpen {
		btns = append(btns,
			btn{"Esc", "返回画布", "back_canvas"},
			btn{"i", "输入自定义决策", "refresh"},
			btn{"g", "对话归类", "toggle_top_view"},
		)
	} else {
		btns = append(btns,
			btn{"点击/⏎", "查看档案卡", "select_ctrl"},
			btn{"a", "产物库", "toggle_artifacts"},
			btn{"r", "项目复盘", "toggle_runs"},
			btn{"v", "自进化", "toggle_flywheel"},
			btn{"g", "对话归类", "toggle_top_view"},
			btn{"R", "刷新", "refresh"},
		)
	}
	var parts []string
	curX := offsetX + 1
	for _, b := range btns {
		style := stBtn
		if b.action == "close_ctrl" {
			style = stBtnDanger
		} else if b.action == "approve_ctrl" {
			style = lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1)
		}
		rendered := style.Render(b.key + " " + b.label)
		rw := lipgloss.Width(rendered)
		arg := ""
		if b.action == "select_ctrl" {
			arg = fmt.Sprintf("%d", m.ctrlIdx)
		}
		m.hits = append(m.hits, hitRegion{y: y, xStart: curX, xEnd: curX + rw, action: b.action, arg: arg})
		parts = append(parts, rendered)
		curX += rw + 1
	}
	return " " + strings.Join(parts, " ")
}

func renderSlimProg(idx int, bg lipgloss.AdaptiveColor) string {
	var b strings.Builder
	for i := 0; i < 4; i++ {
		if i < idx {
			b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(colLive).Render("─"))
		} else if i == idx {
			b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(colAccent).Render("─"))
		} else {
			b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(colCardBorder).Render("·"))
		}
	}
	return b.String()
}

// allArchivedWorkers returns all completed/failed Workers sorted newest-first.
func (m *App) allArchivedWorkers() []superagent.WorkerTask {
	out := make([]superagent.WorkerTask, 0, len(m.saState.Workers))
	for _, w := range m.saState.Workers {
		if w.Status == superagent.WorkerDone || w.Status == superagent.WorkerFailed {
			out = append(out, w)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti := out[i].UpdatedAt
		if ti.IsZero() {
			ti = out[i].CreatedAt
		}
		tj := out[j].UpdatedAt
		if tj.IsZero() {
			tj = out[j].CreatedAt
		}
		return ti.After(tj)
	})
	return out
}

// archivedWorkers returns archived Workers filtered by status, project, and search query.
func (m *App) archivedWorkers() []superagent.WorkerTask {
	all := m.allArchivedWorkers()
	q := strings.ToLower(strings.TrimSpace(m.ctrlArchInput.Value()))
	if m.ctrlArchStatus == "" && m.ctrlArchProject == "" && q == "" {
		return all
	}
	out := make([]superagent.WorkerTask, 0, len(all))
	for _, w := range all {
		if m.ctrlArchStatus == "done" && w.Status != superagent.WorkerDone {
			continue
		}
		if m.ctrlArchStatus == "failed" && w.Status != superagent.WorkerFailed {
			continue
		}
		if m.ctrlArchProject != "" && !strings.EqualFold(strings.TrimSpace(w.Project), m.ctrlArchProject) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(w.Codename + " " + w.Role + " " + w.Project + " " + w.Summary + " " + w.Task + " " + w.Agent)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, w)
	}
	return out
}

// renderControlArchive renders a full-screen 2-column scrollable Archive History Browser:
// Top filter bar: status pills, project pills, and live `/` keyword search.
// Left column: scrollable list of archived Workers (wheel / ↑↓ / click).
// Right column: action bar (Open Artifact in Dia, Open Dir, One-click Retry) + scrollable detail.
func (m *App) renderControlArchive(w, h, startY, offsetX int) []string {
	lines := make([]string, 0, h)
	innerW := maxInt(64, w-4)
	bSt := lipgloss.NewStyle().Foreground(colCardBorder)
	surf := lipgloss.NewStyle().Background(colCardSurface)

	allArch := m.allArchivedWorkers()
	arch := m.archivedWorkers()
	groups := superagent.GroupRunsByProject(m.saRuns)
	lines = append(lines, "")

	// Unified single-line Toolbar: [项目总览] [助手明细检索] │ 状态筛选 │ / 搜索...
	filterY := startY + len(lines)
	curX := offsetX + 2
	var filterRow strings.Builder
	filterRow.WriteString("  ")

	addPill := func(label string, active bool, activeBg lipgloss.TerminalColor, activeFg lipgloss.TerminalColor, action, arg string) {
		st := lipgloss.NewStyle().Background(colPillBg).Foreground(colMuted).Padding(0, 1)
		if active {
			st = lipgloss.NewStyle().Background(activeBg).Foreground(activeFg).Padding(0, 1)
		}
		r := st.Render(label)
		rw := lipgloss.Width(r)
		m.hits = append(m.hits, hitRegion{y: filterY, xStart: curX, xEnd: curX + rw, action: action, arg: arg})
		filterRow.WriteString(r + " ")
		curX += rw + 1
	}

	addPill(fmt.Sprintf("项目总览 (%d)", len(groups)), false, colPrimaryBg, lipgloss.Color("#FFFFFF"), "show_runs_overview", "")
	addPill(fmt.Sprintf("助手明细检索 (%d)", len(allArch)), true, colPrimaryBg, lipgloss.Color("#FFFFFF"), "show_runs_workers", "")
	filterRow.WriteString(stMuted.Render("│ "))
	curX += 2

	addPill("全部", m.ctrlArchStatus == "", colBluePillBg, colAccent, "arch_status", "")
	addPill("已完成", m.ctrlArchStatus == "done", colGreenPillBg, colLive, "arch_status", "done")
	addPill("失败", m.ctrlArchStatus == "failed", colAmberPillBg, colPin, "arch_status", "failed")

	// Collect up to 2 most recent distinct project names for quick project grouping
	seenProj := map[string]bool{}
	var projs []string
	for _, w := range allArch {
		p := strings.TrimSpace(w.Project)
		if p != "" && p != "通用任务" && !seenProj[strings.ToLower(p)] {
			seenProj[strings.ToLower(p)] = true
			projs = append(projs, p)
			if len(projs) >= 2 {
				break
			}
		}
	}
	if len(projs) > 0 {
		filterRow.WriteString(stMuted.Render("│ "))
		curX += 2
		for _, p := range projs {
			addPill(truncate(p, 12), strings.EqualFold(m.ctrlArchProject, p), colPurplePillBg, colPurpleFg, "arch_project", p)
		}
	}

	// Search input pill
	sBg := colLogSurface
	if m.ctrlArchSearch {
		sBg = colBluePillBg
	}
	sTxt := "/ 搜索助手..."
	if m.ctrlArchSearch {
		sTxt = "/ " + m.ctrlArchInput.View()
	} else if q := strings.TrimSpace(m.ctrlArchInput.Value()); q != "" {
		sTxt = "/ " + truncate(q, 18)
	}
	sPill := lipgloss.NewStyle().Background(sBg).Foreground(colText).Padding(0, 1).Render(sTxt)
	sw := lipgloss.Width(sPill)
	m.hits = append(m.hits, hitRegion{y: filterY, xStart: curX, xEnd: curX + sw, action: "arch_focus_search"})
	filterRow.WriteString(sPill)
	curX += sw
	if strings.TrimSpace(m.ctrlArchInput.Value()) != "" {
		clr := stBtn.Render("✕")
		cw := lipgloss.Width(clr)
		m.hits = append(m.hits, hitRegion{y: filterY, xStart: curX + 1, xEnd: curX + 1 + cw, action: "arch_clear_search"})
		filterRow.WriteString(" " + clr)
	}
	lines = append(lines, filterRow.String(), "")

	paneH := maxInt(10, h-len(lines)-1)
	leftW := clampInt(innerW*38/100, 34, 52)
	rightW := maxInt(34, innerW-leftW-2)
	m.ctrlArchiveSplitX = offsetX + 2 + leftW + 1

	if len(arch) == 0 {
		m.ctrlArchiveIdx = 0
		m.ctrlArchiveListTop = 0
	} else {
		m.ctrlArchiveIdx = clampInt(m.ctrlArchiveIdx, 0, len(arch)-1)
	}

	// Build Left Pane (scrollable list)
	leftIn := leftW - 2
	listRows := maxInt(3, paneH-4) // border top/bot + header + scroll footer
	if len(arch) > 0 {
		if m.ctrlArchiveIdx < m.ctrlArchiveListTop {
			m.ctrlArchiveListTop = m.ctrlArchiveIdx
		}
		if m.ctrlArchiveIdx >= m.ctrlArchiveListTop+listRows {
			m.ctrlArchiveListTop = m.ctrlArchiveIdx - listRows + 1
		}
		maxTop := maxInt(0, len(arch)-listRows)
		m.ctrlArchiveListTop = clampInt(m.ctrlArchiveListTop, 0, maxTop)
	}

	leftLines := make([]string, 0, paneH)
	leftLines = append(leftLines, bSt.Render("╭"+strings.Repeat("─", leftIn)+"╮"))
	hdrRange := "无匹配归档"
	if len(arch) > 0 {
		endIdx := minInt(len(arch), m.ctrlArchiveListTop+listRows)
		hdrRange = fmt.Sprintf("归档列表  第 %d-%d / 共 %d", m.ctrlArchiveListTop+1, endIdx, len(arch))
	}
	lHdr := surf.Foreground(colMuted).Render(" " + truncate(hdrRange, leftIn-2))
	leftLines = append(leftLines, bSt.Render("│")+lHdr+surf.Render(strings.Repeat(" ", maxInt(0, leftIn-lipgloss.Width(lHdr))))+bSt.Render("│"))

	for row := 0; row < listRows; row++ {
		idx := m.ctrlArchiveListTop + row
		absY := startY + len(lines) + len(leftLines)
		if idx >= len(arch) {
			leftLines = append(leftLines, bSt.Render("│")+surf.Render(strings.Repeat(" ", leftIn))+bSt.Render("│"))
			continue
		}
		wk := arch[idx]
		sel := idx == m.ctrlArchiveIdx
		rowBg := colCardSurface
		if sel {
			rowBg = colBluePillBg
		}
		rSurf := lipgloss.NewStyle().Background(rowBg)
		icon := "✓"
		iconCol := colLive
		if wk.Status == superagent.WorkerFailed {
			icon = "✕"
			iconCol = colPin
		}
		numTag := extractNumTag(wk.Codename, len(arch)-idx)
		tStamp := wk.UpdatedAt
		if tStamp.IsZero() {
			tStamp = wk.CreatedAt
		}
		timeStr := tStamp.Format("15:04")
		agStr := strings.ToUpper(wk.Agent)
		if agStr == "" {
			agStr = "CODEX"
		}
		metaSuffix := fmt.Sprintf(" %s %s", agStr, timeStr)
		roleMax := maxInt(8, leftIn-lipgloss.Width(numTag)-lipgloss.Width(metaSuffix)-5)
		roleTxt := truncate(wk.Role, roleMax)

		prefix := rSurf.Render(" ") +
			lipgloss.NewStyle().Background(rowBg).Foreground(iconCol).Render(icon+" ") +
			lipgloss.NewStyle().Background(rowBg).Foreground(colAccent).Render(numTag+" ") +
			lipgloss.NewStyle().Background(rowBg).Foreground(colText).Render(roleTxt)
		suffix := lipgloss.NewStyle().Background(rowBg).Foreground(colMuted).Render(metaSuffix + " ")
		midPad := maxInt(1, leftIn-lipgloss.Width(prefix)-lipgloss.Width(suffix))
		rowStr := prefix + rSurf.Render(strings.Repeat(" ", midPad)) + suffix
		if lipgloss.Width(rowStr) > leftIn {
			rowStr = padStyled(rowStr, leftIn)
		}
		m.hits = append(m.hits, hitRegion{
			y:      absY,
			xStart: offsetX + 2,
			xEnd:   offsetX + 2 + leftW,
			action: "select_archive",
			arg:    fmt.Sprintf("%d", idx),
		})
		leftLines = append(leftLines, bSt.Render("│")+rowStr+bSt.Render("│"))
	}

	lFootTxt := " 滚轮 / ↑↓ 翻阅 · 点左侧选条目"
	lFoot := surf.Foreground(colMuted).Render(truncate(lFootTxt, leftIn-1))
	leftLines = append(leftLines, bSt.Render("│")+lFoot+surf.Render(strings.Repeat(" ", maxInt(0, leftIn-lipgloss.Width(lFoot))))+bSt.Render("│"))
	leftLines = append(leftLines, bSt.Render("╰"+strings.Repeat("─", leftIn)+"╯"))

	// Build Right Pane: Fixed Action Strip + Scrollable Detail Body
	rightIn := rightW - 2
	rightX := offsetX + 2 + leftW + 2
	actionBarH := 0
	var actionBarLine string
	if len(arch) > 0 {
		wk := arch[m.ctrlArchiveIdx]
		actionBarH = 2 // 1 action row + 1 divider
		actY := startY + len(lines) + 1
		ax := rightX + 2
		var ab strings.Builder
		ab.WriteString(" ")
		addAct := func(lbl string, bg, fg lipgloss.AdaptiveColor, action, arg string) {
			r := lipgloss.NewStyle().Background(bg).Foreground(fg).Padding(0, 1).Render(lbl)
			rw := lipgloss.Width(r)
			if ax+rw <= rightX+rightW-1 {
				m.hits = append(m.hits, hitRegion{y: actY, xStart: ax, xEnd: ax + rw, action: action, arg: arg})
				ab.WriteString(r + " ")
				ax += rw + 1
			}
		}
		arts := superagent.WorkerArtifacts(wk)
		if len(arts) > 0 {
			lbl := "↗ 打开产物 (Dia)"
			low := strings.ToLower(arts[0])
			if !strings.HasPrefix(low, "http") && !strings.HasSuffix(low, ".html") && !strings.HasSuffix(low, ".htm") {
				lbl = "↗ 打开产物"
			}
			addAct(lbl, colGreenPillBg, colLive, "open_artifact", arts[0])
		}
		if wk.Cwd != "" {
			addAct("📂 目录", colBluePillBg, colAccent, "open_artifact", wk.Cwd)
		}
		addAct("↻ 重试", colAmberPillBg, colPin, "retry_worker", wk.ID)
		if strings.ToLower(wk.Agent) != "agy" {
			addAct("↻ 切 AGY 重试", colPurplePillBg, colPurpleFg, "retry_worker_agy", wk.ID)
		} else {
			addAct("↻ 切 CODEX 重试", colPurplePillBg, colPurpleFg, "retry_worker_codex", wk.ID)
		}
		actionBarLine = ab.String()
	}

	detailBodyH := maxInt(3, paneH-3-actionBarH)
	var detailLines []string
	if len(arch) == 0 {
		detailLines = append(detailLines, "", "  当前筛选条件下没有匹配的归档记录。")
	} else {
		wk := arch[m.ctrlArchiveIdx]
		numTag := extractNumTag(wk.Codename, len(arch)-m.ctrlArchiveIdx)
		statusBadge := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("✓ 已完成归档")
		if wk.Status == superagent.WorkerFailed {
			statusBadge = lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render("✕ 已结束/失败")
		}
		agBadge := lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render(strings.ToUpper(wk.Agent))

		detailLines = append(detailLines,
			" "+lipgloss.NewStyle().Background(colCardSurface).Foreground(colAccent).Render(numTag+" ")+
				lipgloss.NewStyle().Background(colCardSurface).Foreground(colText).Render(truncate(wk.Role, rightIn-26))+"  "+statusBadge+" "+agBadge,
		)

		tStart := wk.CreatedAt.Format("01-02 15:04")
		tEnd := wk.UpdatedAt.Format("15:04")
		durStr := ""
		if !wk.CreatedAt.IsZero() && !wk.UpdatedAt.IsZero() && wk.UpdatedAt.After(wk.CreatedAt) {
			d := wk.UpdatedAt.Sub(wk.CreatedAt).Round(time.Second)
			durStr = fmt.Sprintf("（耗时 %s）", d)
		}
		if wk.Project != "" {
			detailLines = append(detailLines, " "+surf.Foreground(colMuted).Render("项目  ")+surf.Foreground(colText).Render(truncate(wk.Project, rightIn-10)))
		}
		if wk.Cwd != "" {
			detailLines = append(detailLines, " "+surf.Foreground(colMuted).Render("目录  ")+surf.Foreground(colText).Render(truncate(wk.Cwd, rightIn-10)))
		}
		detailLines = append(detailLines, " "+surf.Foreground(colMuted).Render("时间  ")+surf.Foreground(colText).Render(fmt.Sprintf("%s → %s %s", tStart, tEnd, durStr)))

		arts := superagent.WorkerArtifacts(wk)
		if len(arts) > 0 {
			detailLines = append(detailLines, " "+surf.Foreground(colMuted).Render("产物  ")+surf.Foreground(colTealFg).Render(truncate(strings.Join(arts, " · "), rightIn-10)))
		}

		detailLines = append(detailLines, "", " "+lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("交付结果 / 汇报摘要"))
		sumText := strings.TrimSpace(wk.Summary)
		if sumText == "" {
			sumText = "（该助手未填写单独汇报摘要，可查看下方任务指令与流转日志）"
		}
		for _, para := range strings.Split(sumText, "\n") {
			para = strings.TrimSpace(para)
			if para == "" {
				continue
			}
			for _, wl := range wrapDisplayWidth(para, maxInt(20, rightIn-4), 40) {
				detailLines = append(detailLines, "  "+surf.Foreground(colText).Render(wl))
			}
		}

		detailLines = append(detailLines, "", " "+lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render("原始任务指令"))
		taskText := strings.TrimSpace(wk.Task)
		if taskText == "" {
			taskText = "（无记录）"
		}
		for _, para := range strings.Split(taskText, "\n") {
			para = strings.TrimSpace(para)
			if para == "" {
				continue
			}
			for _, wl := range wrapDisplayWidth(para, maxInt(20, rightIn-4), 40) {
				detailLines = append(detailLines, "  "+surf.Foreground(colMuted).Render(wl))
			}
		}

		// Matching event timeline from BusEvents
		var evs []superagent.BusEvent
		for _, ev := range m.saState.Events {
			if (wk.ID != "" && ev.WorkerID == wk.ID) || (wk.Codename != "" && strings.EqualFold(ev.Codename, wk.Codename)) {
				evs = append(evs, ev)
			}
		}
		if len(evs) > 0 {
			detailLines = append(detailLines, "", " "+lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render(fmt.Sprintf("流转日志 (%d)", len(evs))))
			for _, ev := range evs {
				prefix := fmt.Sprintf("  %s [%s] ", ev.Time.Format("15:04:05"), ev.Kind)
				body := strings.ReplaceAll(strings.TrimSpace(ev.Summary), "\n", " ")
				for i, wl := range wrapDisplayWidth(body, maxInt(16, rightIn-len(prefix)-2), 6) {
					if i == 0 {
						detailLines = append(detailLines, surf.Foreground(colMuted).Render(prefix)+surf.Foreground(colText).Render(wl))
					} else {
						detailLines = append(detailLines, surf.Foreground(colText).Render("            "+wl))
					}
				}
			}
		}
	}

	maxScroll := maxInt(0, len(detailLines)-detailBodyH)
	m.ctrlArchiveDetailSc = clampInt(m.ctrlArchiveDetailSc, 0, maxScroll)

	rightLines := make([]string, 0, paneH)
	rightLines = append(rightLines, bSt.Render("╭"+strings.Repeat("─", rightIn)+"╮"))
	if actionBarH > 0 {
		padA := maxInt(0, rightIn-lipgloss.Width(actionBarLine))
		rightLines = append(rightLines, bSt.Render("│")+actionBarLine+surf.Render(strings.Repeat(" ", padA))+bSt.Render("│"))
		rightLines = append(rightLines, bSt.Render("├")+bSt.Render(strings.Repeat("─", rightIn))+bSt.Render("┤"))
	}
	for i := 0; i < detailBodyH; i++ {
		srcIdx := m.ctrlArchiveDetailSc + i
		ln := ""
		if srcIdx < len(detailLines) {
			ln = detailLines[srcIdx]
		}
		pad := maxInt(0, rightIn-lipgloss.Width(ln))
		rightLines = append(rightLines, bSt.Render("│")+ln+surf.Render(strings.Repeat(" ", pad))+bSt.Render("│"))
	}
	rFootTxt := fmt.Sprintf(" 右栏滚动：第 %d-%d / 共 %d 行（鼠标移至右栏滚轮或按 PgUp/PgDn）",
		minInt(len(detailLines), m.ctrlArchiveDetailSc+1),
		minInt(len(detailLines), m.ctrlArchiveDetailSc+detailBodyH),
		len(detailLines))
	if maxScroll == 0 {
		rFootTxt = " 已显示全部内容"
	}
	rFoot := surf.Foreground(colMuted).Render(truncate(rFootTxt, rightIn-1))
	rightLines = append(rightLines, bSt.Render("│")+rFoot+surf.Render(strings.Repeat(" ", maxInt(0, rightIn-lipgloss.Width(rFoot))))+bSt.Render("│"))
	rightLines = append(rightLines, bSt.Render("╰"+strings.Repeat("─", rightIn)+"╯"))

	for i := 0; i < paneH; i++ {
		lSeg := strings.Repeat(" ", leftW)
		if i < len(leftLines) {
			lSeg = leftLines[i]
		}
		rSeg := strings.Repeat(" ", rightW)
		if i < len(rightLines) {
			rSeg = rightLines[i]
		}
		lines = append(lines, "  "+lSeg+"  "+rSeg)
	}
	return lines
}
