package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

type hitRegion struct {
	y      int
	xStart int
	xEnd   int
	action string
	arg    string
}

// listRow represents either a normal conversation OR a merged scheduled-task group header.
type listRow struct {
	isSchedGroup bool
	groupName    string
	groupCount   int
	groupRuns    []model.Conversation
	expanded     bool
	isChildRun   bool
	conv         *model.Conversation
}

func (m *App) renderFloatingView() string {
	m.hits = m.hits[:0]
	w := maxInt(64, m.width)
	h := maxInt(16, m.height)

	// Liquid Glass outer frame: crisp rounded hairline border (╭─╮ / ╰─╯) with transparent canvas
	innerW := w - 2
	leftW := clampInt(innerW/4, 22, 28)
	rightW := innerW - leftW - 1

	// Row 0: Top glass specular edge
	topEdge := stGlassEdge.Render("╭" + strings.Repeat("─", innerW) + "╮")

	// Row 1: Level-1 Agent Segmented Switcher (Antigravity | Codex) + Refresh
	header := stGlassEdge.Render("│") + padStyled(m.renderHeaderRow(innerW, 1, 1), innerW) + stGlassEdge.Render("│")

	// Row 2: Search bar
	searchRow := stGlassEdge.Render("│") + padStyled(m.renderSearchRow(innerW, 2, 1), innerW) + stGlassEdge.Render("│")

	// Row 3: Glass inner divider
	divTop := stGlassEdge.Render("├") + stBorder.Render(strings.Repeat("─", leftW)+"┬"+strings.Repeat("─", rightW)) + stGlassEdge.Render("┤")

	// Reserve: 4 top rows + 3 bottom rows (divBot + footer + botEdge) = 7 rows
	bodyH := maxInt(6, h-7)
	bodyStartY := 4

	leftLines := m.renderLeftPane(leftW, bodyH, bodyStartY, 1)
	rightLines := m.renderRightPane(rightW, bodyH, bodyStartY, 1+leftW+1)

	var bodyRows []string
	sep := stBorder.Render("│")
	edge := stGlassEdge.Render("│")
	for i := 0; i < bodyH; i++ {
		l := ""
		if i < len(leftLines) {
			l = leftLines[i]
		}
		r := ""
		if i < len(rightLines) {
			r = rightLines[i]
		}
		bodyRows = append(bodyRows, edge+padStyled(l, leftW)+sep+padStyled(r, rightW)+edge)
	}

	divBot := stGlassEdge.Render("├") + stBorder.Render(strings.Repeat("─", leftW)+"┴"+strings.Repeat("─", rightW)) + stGlassEdge.Render("┤")
	footerY := bodyStartY + bodyH + 1
	footer := edge + padStyled(m.renderFooterBar(innerW, footerY, 1), innerW) + edge
	botEdge := stGlassEdge.Render("╰" + strings.Repeat("─", innerW) + "╯")

	all := make([]string, 0, h)
	all = append(all, topEdge, header, searchRow, divTop)
	all = append(all, bodyRows...)
	all = append(all, divBot, footer, botEdge)
	return strings.Join(all, "\n")
}

func (m *App) renderHeaderRow(w, y, offsetX int) string {
	agyCnt, cdxCnt := m.agentCounts()

	agyLabel := fmt.Sprintf("◈ Antigravity (%d)", agyCnt)
	cdxLabel := fmt.Sprintf("◈ Codex (%d)", cdxCnt)

	var agyTab, cdxTab string
	if m.activeAgent == model.AgentAgy {
		agyTab = stTabActAgy.Render(agyLabel)
		cdxTab = stTabIdle.Render(cdxLabel)
	} else {
		agyTab = stTabIdle.Render(agyLabel)
		cdxTab = stTabActCdx.Render(cdxLabel)
	}

	backCtrl := lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 2).Render("← 中控画布")
	leftTabs := " " + backCtrl + " " + agyTab + " " + cdxTab
	backW := lipgloss.Width(backCtrl)
	agyW := lipgloss.Width(agyTab)
	cdxW := lipgloss.Width(cdxTab)

	m.hits = append(m.hits,
		hitRegion{y: y, xStart: offsetX + 1, xEnd: offsetX + 1 + backW, action: "top_view", arg: "control"},
		hitRegion{y: y, xStart: offsetX + 2 + backW, xEnd: offsetX + 2 + backW + agyW, action: "switch_agent", arg: string(model.AgentAgy)},
		hitRegion{y: y, xStart: offsetX + 3 + backW + agyW, xEnd: offsetX + 3 + backW + agyW + cdxW, action: "switch_agent", arg: string(model.AgentCodex)},
	)

	// Right side: status / refresh pill
	syncTxt := "⟳ 刷新"
	if m.loading {
		syncTxt = "⟳ 同步中"
	}
	refBtn := stBtn.Render(syncTxt)
	refW := lipgloss.Width(refBtn)
	leftW := lipgloss.Width(leftTabs)
	gap := maxInt(1, w-leftW-refW-1)

	m.hits = append(m.hits, hitRegion{
		y:      y,
		xStart: offsetX + leftW + gap,
		xEnd:   offsetX + leftW + gap + refW,
		action: "refresh",
	})

	return leftTabs + strings.Repeat(" ", gap) + refBtn + " "
}

func (m *App) renderSearchRow(w, y, offsetX int) string {
	m.hits = append(m.hits, hitRegion{
		y:      y,
		xStart: offsetX,
		xEnd:   offsetX + w,
		action: "focus_search",
	})
	prefix := stMuted.Render(" ⌕ ")
	if m.searchActive {
		prefix = stAccent.Render(" ⌕ ")
	}
	status := ""
	if m.statusMsg != "" {
		status = stAccent.Render(truncate(m.statusMsg, maxInt(10, w/3))) + " "
	} else if len(m.selectedKeys) > 0 {
		status = stAccent.Render(fmt.Sprintf("已多选 %d 条 (m 移入文件夹) ", len(m.selectedKeys)))
	}
	searchW := maxInt(12, w-lipgloss.Width(prefix)-lipgloss.Width(status)-2)
	m.searchInput.Width = searchW
	inView := m.searchInput.View()
	used := lipgloss.Width(prefix) + lipgloss.Width(inView) + lipgloss.Width(status)
	gap := maxInt(0, w-used)
	return prefix + inView + strings.Repeat(" ", gap) + status
}

func (m *App) renderLeftPane(w, h, startY, offsetX int) []string {
	entries := m.sidebarEntries()
	lines := make([]string, 0, h)

	listH := maxInt(1, h-1)
	if m.folderIdx >= len(entries) && len(entries) > 0 {
		m.folderIdx = len(entries) - 1
	}
	if m.folderScroll > m.folderIdx {
		m.folderScroll = m.folderIdx
	}
	if m.folderIdx >= m.folderScroll+listH {
		m.folderScroll = m.folderIdx - listH + 1
	}

	for row := 0; row < listH; row++ {
		idx := m.folderScroll + row
		y := startY + row
		if idx >= len(entries) {
			lines = append(lines, "")
			continue
		}
		e := entries[idx]
		if e.isDivider {
			lines = append(lines, stBorder.Render(" "+strings.Repeat("─", maxInt(1, w-2))+" "))
			continue
		}
		m.hits = append(m.hits, hitRegion{
			y:      y,
			xStart: offsetX,
			xEnd:   offsetX + w,
			action: "select_folder",
			arg:    fmt.Sprintf("%d", idx),
		})

		cntStr := fmt.Sprintf("%d", e.count)
		nameMax := maxInt(4, w-runewidth.StringWidth(cntStr)-5)
		label := truncate(e.icon+" "+e.name, nameMax)
		padCnt := maxInt(1, w-3-runewidth.StringWidth(label)-runewidth.StringWidth(cntStr))
		content := label + strings.Repeat(" ", padCnt) + cntStr

		if idx == m.folderIdx {
			bar := stAccent.Render("▎")
			if m.focusPane == focusFolders {
				lines = append(lines, bar+stSelRow.Render(" "+content+" "))
			} else {
				lines = append(lines, bar+stText.Render(" "+content+" "))
			}
		} else {
			lines = append(lines, " "+stText.Render(" "+label)+strings.Repeat(" ", padCnt)+stMuted.Render(cntStr)+" ")
		}
	}

	addY := startY + listH
	m.hits = append(m.hits, hitRegion{
		y:      addY,
		xStart: offsetX,
		xEnd:   offsetX + w,
		action: "new_folder",
	})
	lines = append(lines, stAccent.Render("  + 新建文件夹"))
	return lines
}

func (m *App) renderRightPane(w, h, startY, offsetX int) []string {
	rows := m.visibleListRows()
	previewH := 3
	if h < 8 {
		previewH = 0
	}
	listH := maxInt(1, h-previewH)

	if m.convIdx >= len(rows) && len(rows) > 0 {
		m.convIdx = len(rows) - 1
	}
	if m.convIdx < 0 {
		m.convIdx = 0
	}
	if m.convScroll > m.convIdx {
		m.convScroll = m.convIdx
	}
	if m.convIdx >= m.convScroll+listH {
		m.convScroll = m.convIdx - listH + 1
	}

	lines := make([]string, 0, h)
	if len(rows) == 0 {
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("   当前文件夹暂无对话 · 按 n 新建对话，或按 m 从未归类移入"))
		for len(lines) < listH {
			lines = append(lines, "")
		}
	} else {
		for row := 0; row < listH; row++ {
			idx := m.convScroll + row
			y := startY + row
			if idx >= len(rows) {
				lines = append(lines, "")
				continue
			}
			r := rows[idx]
			m.hits = append(m.hits, hitRegion{
				y:      y,
				xStart: offsetX,
				xEnd:   offsetX + w,
				action: "select_conv",
				arg:    fmt.Sprintf("%d", idx),
			})
			lines = append(lines, m.renderListRow(r, w, idx == m.convIdx))
		}
	}

	if previewH > 0 {
		lines = append(lines, stBorder.Render(strings.Repeat("─", w)))
		selRow := m.selectedListRow()
		if selRow == nil {
			lines = append(lines, stMuted.Render(" 选中对话后在此显示路径与摘要"), "")
		} else if selRow.isSchedGroup {
			l1 := fmt.Sprintf(" ⏱ 定时任务组：%s  ·  共 %d 次运行", selRow.groupName, selRow.groupCount)
			l2 := " 提示：回车/双击展开或收起各次执行记录"
			lines = append(lines, stMuted.Render(truncate(l1, w-1)), stMuted.Render(truncate(l2, w-1)))
		} else if selRow.conv != nil {
			sel := selRow.conv
			cwdInfo := " 目录：" + fullCwdTilde(sel.Cwd)
			if sel.Model != "" {
				cwdInfo += "  ·  " + sel.Model
			}
			if sel.Size != "" {
				cwdInfo += "  ·  " + sel.Size
			}
			if sel.IsLive() {
				cwdInfo += "  ·  ● Rex 窗格运行中"
			}
			prevText := sel.Preview
			if prevText == "" {
				prevText = sel.Title
			}
			prevInfo := " 摘要：" + prevText
			lines = append(lines,
				stMuted.Render(truncate(cwdInfo, w-1)),
				stMuted.Render(truncate(prevInfo, w-1)),
			)
		}
	}
	return lines
}

func (m *App) renderListRow(r listRow, w int, selected bool) string {
	if r.isSchedGroup {
		lead := " "
		if selected {
			lead = stAccent.Render("▎")
		}
		arrow := "▸"
		if r.expanded {
			arrow = "▾"
		}
		latest := ""
		if len(r.groupRuns) > 0 {
			latest = relTime(r.groupRuns[0].UpdatedAt)
		}
		meta := fmt.Sprintf("  %d次运行  %s ", r.groupCount, padRight(latest, 5))
		titleMax := maxInt(10, w-runewidth.StringWidth(meta)-7)
		title := padRight(truncate(r.groupName, titleMax), titleMax)
		if selected && m.focusPane == focusConvs {
			bg := lipgloss.NewStyle().Background(colSelBg)
			return lead + bg.Render(" "+arrow+" ") + bg.Foreground(colSched).Render("⏱ ") + stSelRow.Render(title) + bg.Foreground(colMuted).Render(meta)
		}
		return lead + " " + arrow + " " + stSched.Render("⏱ ") + stText.Render(title) + stMuted.Render(meta)
	}

	c := *r.conv
	checked := m.selectedKeys[c.Key]
	lead := " "
	if selected {
		lead = stAccent.Render("▎")
	}
	if checked {
		lead = stAccent.Render("✓")
	}

	indent := ""
	if r.isChildRun {
		indent = "   └ "
	}

	liveDot := " "
	if c.IsLive() {
		liveDot = stLive.Render("●")
	}

	timeStr := relTime(c.UpdatedAt)
	cwdStr := shortCwd(c.Cwd)
	pinMark := "  "
	if c.Pinned {
		pinMark = " " + stPin.Render("★")
	}

	cwdMax := 14
	if w < 64 || r.isChildRun {
		cwdMax = 0
	}
	metaRight := ""
	metaWidth := 0
	if cwdMax > 0 {
		cwdT := truncate(cwdStr, cwdMax)
		metaRight = "  " + cwdT + "  " + padRight(timeStr, 5)
		metaWidth = runewidth.StringWidth(metaRight) + 2
	} else {
		metaRight = "  " + padRight(timeStr, 5)
		metaWidth = runewidth.StringWidth(metaRight) + 2
	}

	prefixW := 3 + runewidth.StringWidth(indent)
	titleMax := maxInt(8, w-prefixW-metaWidth-1)
	titleStr := padRight(truncate(c.DisplayTitle(), titleMax), titleMax)

	if selected && m.focusPane == focusConvs {
		bg := lipgloss.NewStyle().Background(colSelBg)
		return lead +
			bg.Foreground(colMuted).Render(indent) +
			bg.Render(liveDot) +
			bg.Render(" ") +
			stSelRow.Render(titleStr) +
			bg.Foreground(colMuted).Render(metaRight) +
			bg.Render(pinMark)
	}

	return lead + stMuted.Render(indent) + liveDot + " " + stText.Render(titleStr) + stMuted.Render(metaRight) + pinMark
}

func (m *App) renderFooterBar(w, y, offsetX int) string {
	type btn struct {
		key    string
		label  string
		action string
		danger bool
	}
	btns := []btn{
		{"⏎", "打开", "open", false},
		{"n", "新建对话", "new_chat", false},
		{"m", "移入文件夹", "move", false},
		{"r", "改名", "rename", false},
		{"p", "置顶", "pin", false},
		{"d", "归档/删", "delete", true},
		{"F", "建文件夹", "new_folder", false},
		{"g", "RexHarness 中控室", "toggle_top_view", false},
	}
	if m.mode == ModeFloating {
		btns = append(btns, btn{"L", "停靠左栏", "dock", false})
	}

	var parts []string
	curX := offsetX + 1
	for _, b := range btns {
		txt := b.key + " " + b.label
		var rendered string
		if b.danger {
			rendered = stBtnDanger.Render(txt)
		} else {
			rendered = stBtn.Render(txt)
		}
		rw := lipgloss.Width(rendered)
		if curX+rw > offsetX+w-1 {
			break
		}
		m.hits = append(m.hits, hitRegion{
			y:      y,
			xStart: curX,
			xEnd:   curX + rw,
			action: b.action,
		})
		parts = append(parts, rendered)
		curX += rw + 1
	}
	return " " + strings.Join(parts, " ")
}

func padStyled(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
