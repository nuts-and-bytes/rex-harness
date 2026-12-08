package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

type modalKind int

const (
	modalNone modalKind = iota
	modalNewFolder
	modalRenameFolder
	modalRenameConv
	modalMoveConv
	modalNewChat
	modalDeleteConv
	modalDeleteFolder
	modalDispatchWorker
	modalSteerNode
)

func (m *App) renderModalOverlay(base string) string {
	m.hits = m.hits[:0]
	var body string
	modalW := minInt(58, maxInt(36, m.width-8))

	// Deferred hit-region registrations relative to (bodyX, bodyY)
	type relHit struct {
		dy     int
		xStart int
		xEnd   int
		action string
		arg    string
	}
	var pendingHits []relHit

	switch m.modal {
	case modalNewFolder:
		var lines []string
		lines = append(lines, stTitle.Render(fmt.Sprintf("在 %s 下新建文件夹", m.activeAgent.DisplayName())))
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("文件夹名称（可自由命名）："))
		lines = append(lines, m.inputA.View())
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("默认工作目录（可选，用于文件夹内一键新建对话）："))
		lines = append(lines, m.inputB.View())
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("Tab 切换输入框 · Enter 确认创建 · Esc 取消"))
		body = strings.Join(lines, "\n")

	case modalRenameFolder:
		var lines []string
		lines = append(lines, stTitle.Render("重命名文件夹"))
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("文件夹名称："))
		lines = append(lines, m.inputA.View())
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("默认工作目录（可选）："))
		lines = append(lines, m.inputB.View())
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("Tab 切换输入框 · Enter 保存 · Esc 取消"))
		body = strings.Join(lines, "\n")

	case modalRenameConv:
		var lines []string
		lines = append(lines, stTitle.Render("重命名对话"))
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("输入名称（留空则恢复 MMDD｜类型｜主题 自动命名）："))
		lines = append(lines, m.inputA.View())
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("Enter 保存 · Esc 取消"))
		body = strings.Join(lines, "\n")

	case modalMoveConv:
		var lines []string
		count := len(m.selectedKeys)
		if count == 0 {
			count = 1
		}
		lines = append(lines, stTitle.Render(fmt.Sprintf("移入 %s 文件夹（已选 %d 条）", m.activeAgent.DisplayName(), count)))
		lines = append(lines, "")
		opts := m.moveFolderOptions()
		for i, opt := range opts {
			prefix := "  "
			line := opt.label
			if i == m.modalIdx {
				prefix = "▎ "
				line = stSelRow.Render(padRight(prefix+line, modalW-6))
			} else {
				line = stText.Render(prefix + line)
			}
			lines = append(lines, line)
		}
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("↑↓ 选择 · Enter 移入 · F 新建文件夹 · Esc 取消"))
		body = strings.Join(lines, "\n")

	case modalNewChat:
		var lines []string
		folderName := m.activeAgent.DisplayName()
		if f := m.activeCustomFolder(); f != nil {
			folderName += " / 📂 " + f.Name
		}
		lines = append(lines, stTitle.Render("新建对话 · "+folderName))
		lines = append(lines, "")
		agents := []model.AgentKind{model.AgentAgy, model.AgentCodex}
		var pills []string
		for i, ag := range agents {
			label := fmt.Sprintf("%s (%s)", ag.DisplayName(), ag.Badge())
			if i == m.modalIdx {
				if ag == model.AgentAgy {
					pills = append(pills, stTabActAgy.Render(label))
				} else {
					pills = append(pills, stTabActCdx.Render(label))
				}
			} else {
				pills = append(pills, stTabIdle.Render(label))
			}
		}
		lines = append(lines, stMuted.Render("编程 Agent（←/→ 切换）："))
		lines = append(lines, strings.Join(pills, "  "))
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("工作目录："))
		lines = append(lines, m.inputA.View())
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("Enter 在 Rex 新建并打开 · Esc 取消"))
		body = strings.Join(lines, "\n")

	case modalDeleteConv:
		conv := m.selectedConv()
		title := ""
		archived := false
		if conv != nil {
			title = truncate(conv.DisplayTitle(), modalW-10)
			archived = conv.Archived
		}
		var lines []string
		lines = append(lines, stTitle.Render("整理会话："+title))
		lines = append(lines, "")
		archLabel := "1. 归档隐藏（随时可在「已归档」恢复）"
		if archived {
			archLabel = "1. 取消归档（恢复到正常列表）"
		}
		choices := []string{
			archLabel,
			"2. 永久删除（调用官方 CLI 彻底删除，不可恢复）",
			"3. 取消",
		}
		for i, ch := range choices {
			prefix := "  "
			if i == m.modalIdx {
				prefix = "▎ "
				if i == 1 {
					lines = append(lines, stDanger.Background(colSelBg).Render(padRight(prefix+ch, modalW-6)))
				} else {
					lines = append(lines, stSelRow.Render(padRight(prefix+ch, modalW-6)))
				}
			} else {
				if i == 1 {
					lines = append(lines, stDanger.Render(prefix+ch))
				} else {
					lines = append(lines, stText.Render(prefix+ch))
				}
			}
		}
		lines = append(lines, "")
		lines = append(lines, stMuted.Render("↑↓ 选择 · Enter 确认 · Esc 取消"))
		body = strings.Join(lines, "\n")

	case modalDeleteFolder:
		f := m.activeCustomFolder()
		name := ""
		if f != nil {
			name = f.Name
		}
		var lines []string
		lines = append(lines, stTitle.Render("删除文件夹："+name))
		lines = append(lines, "")
		lines = append(lines, stText.Render("仅解散分组，里面的对话会安全保留在「未归类」中。"))
		lines = append(lines, "")
		choices := []string{"确认删除文件夹", "取消"}
		for i, ch := range choices {
			prefix := "  "
			if i == m.modalIdx {
				prefix = "▎ "
				lines = append(lines, stSelRow.Render(padRight(prefix+ch, modalW-6)))
			} else {
				lines = append(lines, stText.Render(prefix+ch))
			}
		}
		body = strings.Join(lines, "\n")

	case modalDispatchWorker:
		modalW = minInt(74, maxInt(62, m.width-12))
		innerW := modalW - 6
		bNorm := lipgloss.NewStyle().Foreground(colCardBorder)
		bAct := lipgloss.NewStyle().Foreground(colAccent)
		surf := lipgloss.NewStyle().Background(colCardSurface)

		// 3 side-by-side Agent selector cards
		type agCard struct {
			name string
			sub  string
			col  lipgloss.AdaptiveColor
		}
		cards := []agCard{
			{"Codex", "工程 / 编码 / 审查", colCodex},
			{"Antigravity", "全栈 / 视觉 / 交付", colAgy},
			{"Grok", "调研 / 检索 / 情报", colSched},
		}
		cw := maxInt(16, (innerW-4)/3)
		cIn := cw - 2
		var cRows [4][]string
		for i, c := range cards {
			sel := i == m.modalIdx
			bs := bNorm
			bg := surf
			dot := stMuted.Render("○")
			if sel {
				bs = lipgloss.NewStyle().Foreground(c.col)
				bg = lipgloss.NewStyle().Background(colSelBg)
				dot = lipgloss.NewStyle().Foreground(c.col).Render("●")
			}
			cRows[0] = append(cRows[0], bs.Render("╭"+strings.Repeat("─", cIn)+"╮"))
			cRows[1] = append(cRows[1], bs.Render("│")+bg.Render(" "+dot+" ")+bg.Foreground(colText).Render(padRight(truncate(c.name, cIn-4), cIn-4)+" ")+bs.Render("│"))
			cRows[2] = append(cRows[2], bs.Render("│")+bg.Foreground(colMuted).Render(" "+padRight(truncate(c.sub, cIn-2), cIn-2)+" ")+bs.Render("│"))
			cRows[3] = append(cRows[3], bs.Render("╰"+strings.Repeat("─", cIn)+"╯"))
		}

		// Styled bordered input boxes (blue border on focused field)
		m.inputA.Width = innerW - 6
		m.inputB.Width = innerW - 6
		boxA := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colCardBorder).Background(colCardSurface).Padding(0, 1).Width(innerW - 2)
		boxB := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colCardBorder).Background(colCardSurface).Padding(0, 1).Width(innerW - 2)
		lblA := stMuted.Render("角色定位")
		lblB := stMuted.Render("最小 Loop 任务目标")
		if m.modalField == 0 {
			boxA = boxA.BorderForeground(colAccent)
			lblA = stAccent.Render("● 角色定位")
		} else {
			boxB = boxB.BorderForeground(colAccent)
			lblB = stAccent.Render("● 最小 Loop 任务目标")
		}

		// Clean GUI Footer Bar (left hints + right buttons, zero wrap)
		cancelBtn := stBtn.Render("Esc 取消")
		submitBtn := lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 2).Render("⏎ 立即派发")
		hint := stMuted.Render("点击或 ←/→ 切换 · Tab 切框")
		if m.modalErr != "" {
			hint = stDanger.Render("⚠ " + m.modalErr)
		}
		fGap := maxInt(2, innerW-lipgloss.Width(hint)-lipgloss.Width(cancelBtn)-lipgloss.Width(submitBtn)-2)
		footRow := hint + strings.Repeat(" ", fGap) + cancelBtn + " " + submitBtn

		lines := []string{
			stTitle.Render("✦ 派发后台隔离 Worker") + "  " + stMuted.Render("层 3 · superagent-workers"),
			stBorder.Render(strings.Repeat("─", innerW)),
			stMuted.Render("选择执行 Agent"),
			strings.Join(cRows[0], "  "),
			strings.Join(cRows[1], "  "),
			strings.Join(cRows[2], "  "),
			strings.Join(cRows[3], "  "),
			"",
			lblA,
			boxA.Render(m.inputA.View()),
			"",
			lblB,
			boxB.Render(m.inputB.View()),
			"",
			stBorder.Render(strings.Repeat("─", innerW)),
			footRow,
		}
		_ = bAct
		body = strings.Join(lines, "\n")

		// Register clickable regions relative to body origin
		for i := 0; i < 3; i++ {
			cx0 := i * (cw + 2)
			cx1 := cx0 + cw
			for dy := 3; dy <= 6; dy++ {
				pendingHits = append(pendingHits, relHit{dy: dy, xStart: cx0, xEnd: cx1, action: "modal_select_agent", arg: strconv.Itoa(i)})
			}
		}
		for dy := 8; dy <= 11; dy++ {
			pendingHits = append(pendingHits, relHit{dy: dy, xStart: 0, xEnd: innerW, action: "modal_focus_field", arg: "0"})
		}
		for dy := 13; dy <= 16; dy++ {
			pendingHits = append(pendingHits, relHit{dy: dy, xStart: 0, xEnd: innerW, action: "modal_focus_field", arg: "1"})
		}
		cancelX := lipgloss.Width(hint) + fGap
		cancelW := lipgloss.Width(cancelBtn)
		submitX := cancelX + cancelW + 1
		submitW := lipgloss.Width(submitBtn)
		pendingHits = append(pendingHits,
			relHit{dy: 19, xStart: cancelX, xEnd: cancelX + cancelW, action: "modal_cancel"},
			relHit{dy: 19, xStart: submitX, xEnd: submitX + submitW, action: "modal_submit"},
		)

	case modalSteerNode:
		modalW = minInt(68, maxInt(56, m.width-14))
		innerW := modalW - 6
		targetName := "当前节点"
		if m.ctrlIdx >= 0 && m.ctrlIdx < len(m.canvasState.Nodes) {
			n := m.canvasState.Nodes[m.ctrlIdx]
			targetName = n.Codename + " · " + n.Name
		}
		m.inputA.Width = innerW - 6
		boxA := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Background(colCardSurface).Padding(0, 1).Width(innerW - 2)
		cancelBtn := stBtn.Render("Esc 取消")
		sendBtn := lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 2).Render("⏎ 立即发送")
		hint := stMuted.Render("直接透传至目标 Rex 窗格")
		if m.modalErr != "" {
			hint = stDanger.Render("⚠ " + m.modalErr)
		}
		fGap := maxInt(2, innerW-lipgloss.Width(hint)-lipgloss.Width(cancelBtn)-lipgloss.Width(sendBtn)-2)
		lines := []string{
			stTitle.Render("✎ 发送指令 / 拍板") + "  " + stAccent.Render("→ "+targetName),
			stBorder.Render(strings.Repeat("─", innerW)),
			"",
			stAccent.Render("● 指令内容"),
			boxA.Render(m.inputA.View()),
			"",
			stBorder.Render(strings.Repeat("─", innerW)),
			hint + strings.Repeat(" ", fGap) + cancelBtn + " " + sendBtn,
		}
		body = strings.Join(lines, "\n")

		for dy := 3; dy <= 6; dy++ {
			pendingHits = append(pendingHits, relHit{dy: dy, xStart: 0, xEnd: innerW, action: "modal_focus_field", arg: "0"})
		}
		cancelX := lipgloss.Width(hint) + fGap
		cancelW := lipgloss.Width(cancelBtn)
		sendX := cancelX + cancelW + 1
		sendW := lipgloss.Width(sendBtn)
		pendingHits = append(pendingHits,
			relHit{dy: 9, xStart: cancelX, xEnd: cancelX + cancelW, action: "modal_cancel"},
			relHit{dy: 9, xStart: sendX, xEnd: sendX + sendW, action: "modal_submit"},
		)
	}

	box := stModalBox.Width(modalW).Render(body)
	placed := lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)

	// Measure exact placed origin so mouse hit-testing matches rendered cells 1:1
	boxW := lipgloss.Width(box)
	boxH := lipgloss.Height(box)
	boxX := maxInt(0, (m.width-boxW)/2)
	boxY := maxInt(0, (m.height-boxH)/2)
	for i, ln := range strings.Split(placed, "\n") {
		if strings.TrimSpace(ln) != "" {
			boxY = i
			lead := 0
			for lead < len(ln) && ln[lead] == ' ' {
				lead++
			}
			boxX = lead
			break
		}
	}
	m.modalBoxX = boxX
	m.modalBoxY = boxY
	m.modalBoxW = boxW
	m.modalBoxH = boxH

	// stModalBox has 1-cell border + Padding(1, 2) => body starts at (boxX+3, boxY+2)
	bodyX := boxX + 3
	bodyY := boxY + 2
	for _, rh := range pendingHits {
		m.hits = append(m.hits, hitRegion{
			y:      bodyY + rh.dy,
			xStart: bodyX + rh.xStart,
			xEnd:   bodyX + rh.xEnd,
			action: rh.action,
			arg:    rh.arg,
		})
	}
	return placed
}
