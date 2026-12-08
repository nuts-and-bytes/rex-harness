package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/nuts-and-bytes/rex-harness/internal/canvas"
	"github.com/nuts-and-bytes/rex-harness/internal/superagent"
)

type inboxItem struct {
	WorkerID   string
	Codename   string
	Role       string
	Project    string
	Agent      string
	Question   string
	IsPerm     bool
	NodeID     string
	RexBlock   string
	UpdatedStr string
}

func (m *App) pendingInboxItems() []inboxItem {
	seen := map[string]bool{}
	var out []inboxItem

	// 1. Workers explicitly waiting for human decision in superagent.json
	for _, w := range m.saState.Workers {
		if w.Status == superagent.WorkerWaiting || strings.TrimSpace(w.DecisionNeeded) != "" {
			if w.Status == superagent.WorkerDone || w.Status == superagent.WorkerFailed {
				continue
			}
			q := strings.TrimSpace(w.DecisionNeeded)
			if q == "" {
				q = strings.TrimSpace(w.Summary)
			}
			if q == "" {
				q = "助手已暂停，等待你的确认或指示"
			}
			tStr := w.UpdatedAt.Format("15:04")
			out = append(out, inboxItem{
				WorkerID:   w.ID,
				Codename:   w.Codename,
				Role:       w.Role,
				Project:    w.Project,
				Agent:      w.Agent,
				Question:   q,
				IsPerm:     strings.Contains(q, "权限") || strings.Contains(q, "确认"),
				RexBlock:   w.RexBlock,
				UpdatedStr: tStr,
			})
			seen[strings.ToLower(w.Codename)] = true
			if w.RexBlock != "" {
				seen[w.RexBlock] = true
			}
		}
	}

	// 2. Live canvas nodes blocked on a terminal permission prompt
	for _, n := range m.canvasState.Nodes {
		if n.Status != canvas.StatusWaiting {
			continue
		}
		if seen[strings.ToLower(n.Codename)] || (n.RexBlock != "" && seen[n.RexBlock]) {
			continue
		}
		q := strings.TrimSpace(n.LastLine)
		if q == "" {
			q = "终端正在等待你的权限确认"
		}
		out = append(out, inboxItem{
			WorkerID:   n.Codename,
			Codename:   n.Codename,
			Role:       n.Name,
			Project:    n.Project,
			Agent:      n.Agent,
			Question:   q,
			IsPerm:     true,
			NodeID:     n.ID,
			RexBlock:   n.RexBlock,
			UpdatedStr: "实时",
		})
	}
	return out
}

// renderControlInbox renders the dedicated "▲ 待拍板" Decision Inbox view.
func (m *App) renderControlInbox(w, h, startY, offsetX int) []string {
	lines := make([]string, 0, h)
	innerW := maxInt(64, w-4)
	bSt := lipgloss.NewStyle().Foreground(colCardBorder)
	surf := lipgloss.NewStyle().Background(colCardSurface)

	items := m.pendingInboxItems()
	subHdr := lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render(fmt.Sprintf("待定决策 (%d)", len(items))) +
		stMuted.Render("   直接点击批准/推荐方案，或按 i 输入一句话自定义拍板，结果自动转达对应助手")
	lines = append(lines, "", "  "+subHdr, "")

	if len(items) == 0 {
		cardW := minInt(66, innerW)
		cardIn := cardW - 2
		leftPad := strings.Repeat(" ", maxInt(2, (w-cardW)/2))
		row := func(s string) string {
			p := maxInt(0, cardIn-lipgloss.Width(s))
			return leftPad + bSt.Render("│") + s + surf.Render(strings.Repeat(" ", p)) + bSt.Render("│")
		}
		card := []string{
			leftPad + bSt.Render("╭"+strings.Repeat("─", cardIn)+"╮"),
			row(surf.Render("")),
			row(surf.Render("  ") + lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("✓ 当前没有卡在等你拍板的事项")),
			row(surf.Render("")),
			row(surf.Foreground(colMuted).Render("  所有助手都在自主推进或已收工；一旦有需要你选方案或授权的事，")),
			row(surf.Foreground(colMuted).Render("  顶栏会自动亮起 ▲ 待拍板(N)，点进来即可一键答复，不用翻聊天记录。")),
			row(surf.Render("")),
			leftPad + bSt.Render("╰"+strings.Repeat("─", cardIn)+"╯"),
		}
		remH := maxInt(0, h-len(lines)-1)
		topPad := maxInt(0, (remH-len(card))/2)
		for i := 0; i < topPad; i++ {
			lines = append(lines, "")
		}
		lines = append(lines, card...)
		return lines
	}

	m.ctrlInboxIdx = clampInt(m.ctrlInboxIdx, 0, len(items)-1)
	paneH := maxInt(10, h-len(lines)-1)
	leftW := clampInt(innerW*36/100, 32, 48)
	rightW := maxInt(36, innerW-leftW-2)

	// Left Pane: pending items list
	leftIn := leftW - 2
	listRows := maxInt(3, paneH-3)
	leftLines := make([]string, 0, paneH)
	leftLines = append(leftLines, bSt.Render("╭"+strings.Repeat("─", leftIn)+"╮"))
	lHdr := surf.Foreground(colMuted).Render(fmt.Sprintf(" 待定列表（共 %d 项）", len(items)))
	leftLines = append(leftLines, bSt.Render("│")+lHdr+surf.Render(strings.Repeat(" ", maxInt(0, leftIn-lipgloss.Width(lHdr))))+bSt.Render("│"))

	for i := 0; i < listRows; i++ {
		absY := startY + len(lines) + len(leftLines)
		if i >= len(items) {
			leftLines = append(leftLines, bSt.Render("│")+surf.Render(strings.Repeat(" ", leftIn))+bSt.Render("│"))
			continue
		}
		it := items[i]
		sel := i == m.ctrlInboxIdx
		rowBg := colCardSurface
		if sel {
			rowBg = colAmberPillBg
		}
		rSurf := lipgloss.NewStyle().Background(rowBg)
		prefix := rSurf.Render(" ") +
			lipgloss.NewStyle().Background(rowBg).Foreground(colPin).Render("▲ ") +
			lipgloss.NewStyle().Background(rowBg).Foreground(colAccent).Render(it.Codename+" ") +
			lipgloss.NewStyle().Background(rowBg).Foreground(colText).Render(truncate(it.Role, maxInt(8, leftIn-18)))
		suffix := lipgloss.NewStyle().Background(rowBg).Foreground(colMuted).Render(" " + it.UpdatedStr + " ")
		midPad := maxInt(1, leftIn-lipgloss.Width(prefix)-lipgloss.Width(suffix))
		rowStr := prefix + rSurf.Render(strings.Repeat(" ", midPad)) + suffix
		if lipgloss.Width(rowStr) > leftIn {
			rowStr = padStyled(rowStr, leftIn)
		}
		m.hits = append(m.hits, hitRegion{
			y:      absY,
			xStart: offsetX + 2,
			xEnd:   offsetX + 2 + leftW,
			action: "select_inbox",
			arg:    fmt.Sprintf("%d", i),
		})
		leftLines = append(leftLines, bSt.Render("│")+rowStr+bSt.Render("│"))
	}
	leftLines = append(leftLines, bSt.Render("╰"+strings.Repeat("─", leftIn)+"╯"))

	// Right Pane: selected decision card + quick actions + reply input
	sel := items[m.ctrlInboxIdx]
	rightIn := rightW - 2
	rightX := offsetX + 2 + leftW + 2
	rightLines := make([]string, 0, paneH)
	rightLines = append(rightLines, bSt.Render("╭"+strings.Repeat("─", rightIn)+"╮"))

	addRight := func(content string) int {
		absY := startY + len(lines) + len(rightLines)
		pad := maxInt(0, rightIn-lipgloss.Width(content))
		rightLines = append(rightLines, bSt.Render("│")+content+surf.Render(strings.Repeat(" ", pad))+bSt.Render("│"))
		return absY
	}

	badge := lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render("▲ 等待拍板")
	if sel.IsPerm {
		badge = lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render("⚠ 权限/操作确认")
	}
	addRight(" " + lipgloss.NewStyle().Background(colCardSurface).Foreground(colAccent).Render(sel.Codename+" ") +
		surf.Foreground(colText).Render(truncate(sel.Role, rightIn-26)) + "  " + badge)
	addRight(" " + surf.Foreground(colCardBorder).Render(strings.Repeat("─", maxInt(10, rightIn-2))))
	if sel.Project != "" {
		addRight(" " + surf.Foreground(colMuted).Render("所属项目  ") + surf.Foreground(colText).Render(truncate(sel.Project, rightIn-14)))
	}
	addRight("")
	addRight(" " + lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render("需要你定夺的内容"))
	for _, para := range strings.Split(sel.Question, "\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		for _, wl := range wrapDisplayWidth(para, maxInt(20, rightIn-4), 12) {
			addRight("  " + surf.Foreground(colText).Render(wl))
		}
	}
	addRight("")

	// Quick action buttons row
	btnY := startY + len(lines) + len(rightLines)
	curX := rightX + 2
	var btnRow strings.Builder
	btnRow.WriteString(" ")
	if sel.IsPerm {
		okBtn := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("✓ 允许继续 (y)")
		noBtn := stBtnDanger.Render("✕ 拒绝 (n)")
		m.hits = append(m.hits,
			hitRegion{y: btnY, xStart: curX, xEnd: curX + lipgloss.Width(okBtn), action: "inbox_approve", arg: sel.WorkerID},
		)
		curX += lipgloss.Width(okBtn) + 2
		m.hits = append(m.hits,
			hitRegion{y: btnY, xStart: curX, xEnd: curX + lipgloss.Width(noBtn), action: "inbox_reject", arg: sel.WorkerID},
		)
		btnRow.WriteString(okBtn + "  " + noBtn)
	} else {
		recBtn := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("✓ 按推荐方案执行")
		m.hits = append(m.hits,
			hitRegion{y: btnY, xStart: curX, xEnd: curX + lipgloss.Width(recBtn), action: "inbox_recommend", arg: sel.WorkerID},
		)
		btnRow.WriteString(recBtn)
	}
	addRight(btnRow.String())
	addRight("")

	// Custom reply input box
	inputHint := "直接输入你的决定（点此或按 i 开始输入，回车发送）："
	if m.ctrlInboxTyping {
		inputHint = "正在输入决策（回车发送给助手，Esc 退出输入）："
	}
	addRight(" " + surf.Foreground(colMuted).Render(inputHint))
	inpY := startY + len(lines) + len(rightLines)
	inpBoxBg := colLogSurface
	if m.ctrlInboxTyping {
		inpBoxBg = colBluePillBg
	}
	inpView := m.ctrlInboxInput.View()
	if !m.ctrlInboxTyping && strings.TrimSpace(m.ctrlInboxInput.Value()) == "" {
		inpView = lipgloss.NewStyle().Background(inpBoxBg).Foreground(colMuted).Render("点此输入一句话拍板，例如：选方案 B，直接继续…")
	}
	inpLine := " " + lipgloss.NewStyle().Background(inpBoxBg).Padding(0, 1).Render(truncate(inpView, rightIn-6))
	m.hits = append(m.hits, hitRegion{
		y:      inpY,
		xStart: rightX + 1,
		xEnd:   rightX + rightW - 1,
		action: "inbox_focus_input",
	})
	addRight(inpLine)

	for len(rightLines) < paneH-1 {
		rightLines = append(rightLines, bSt.Render("│")+surf.Render(strings.Repeat(" ", rightIn))+bSt.Render("│"))
	}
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
