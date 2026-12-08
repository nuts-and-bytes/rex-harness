package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/nuts-and-bytes/rex-harness/internal/superagent"
)

func (m *App) filteredArtifacts() []superagent.ArtifactItem {
	runs := m.saRuns
	if len(runs) == 0 && m.saRuntime != nil {
		runs = m.saRuntime.ListRuns()
	}
	groups := superagent.CollectProjectArtifacts(runs)
	var out []superagent.ArtifactItem
	for _, g := range groups {
		if m.ctrlArtCat != "" && g.Category != m.ctrlArtCat {
			continue
		}
		out = append(out, g.Items...)
	}
	return out
}

func (m *App) artifactCatCounts() map[string]int {
	runs := m.saRuns
	if len(runs) == 0 && m.saRuntime != nil {
		runs = m.saRuntime.ListRuns()
	}
	counts := map[string]int{"all": 0}
	for _, g := range superagent.CollectProjectArtifacts(runs) {
		counts[g.Category] = len(g.Items)
		counts["all"] += len(g.Items)
	}
	return counts
}

func artifactCatBadge(cat string) (icon, name string, bg, fg lipgloss.AdaptiveColor) {
	switch cat {
	case "interactive":
		return "◇", "交互作品 · Open Artifacts（可编辑/评论/导出）", colPurplePillBg, colPurpleFg
	case "web":
		return "↗", "网页与预览画廊", colGreenPillBg, colLive
	case "doc":
		return "≡", "报告与文档", colBluePillBg, colAccent
	default:
		return "▫", "目录与其他产物", colAmberPillBg, colPin
	}
}

func (m *App) renderControlArtifacts(w, h, startY, offsetX int) []string {
	lines := make([]string, 0, h)
	innerW := maxInt(64, w-4)
	bSt := lipgloss.NewStyle().Foreground(colCardBorder)
	surf := lipgloss.NewStyle().Background(colCardSurface)

	// Single-line clean category filter toolbar (no redundant back bar or emoji clutter)
	counts := m.artifactCatCounts()
	cats := []struct {
		key   string
		label string
	}{
		{"", fmt.Sprintf("全部 (%d)", counts["all"])},
		{"interactive", fmt.Sprintf("交互作品 (%d)", counts["interactive"])},
		{"web", fmt.Sprintf("网页与预览 (%d)", counts["web"])},
		{"doc", fmt.Sprintf("报告文档 (%d)", counts["doc"])},
		{"other", fmt.Sprintf("其他 (%d)", counts["other"])},
	}
	lines = append(lines, "")
	filterY := startY + len(lines)
	var filterParts []string
	curX := offsetX + 2
	for _, c := range cats {
		st := lipgloss.NewStyle().Background(colPillBg).Foreground(colMuted).Padding(0, 1)
		if m.ctrlArtCat == c.key {
			st = lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 1)
		}
		rendered := st.Render(c.label)
		rw := lipgloss.Width(rendered)
		m.hits = append(m.hits, hitRegion{y: filterY, xStart: curX, xEnd: curX + rw, action: "art_cat", arg: c.key})
		filterParts = append(filterParts, rendered)
		curX += rw + 1
	}
	hint := stMuted.Render("   中文归类 · 回车直接打开 · e 提改稿要求 · o 转为交互作品")
	lines = append(lines, "  "+strings.Join(filterParts, " ")+hint, "")

	paneH := maxInt(10, h-len(lines)-1)
	leftW := clampInt(innerW*48/100, 42, 72)
	rightW := maxInt(36, innerW-leftW-2)
	leftIn := leftW - 2
	rightIn := rightW - 2

	items := m.filteredArtifacts()
	if len(items) > 0 {
		m.ctrlArtIdx = clampInt(m.ctrlArtIdx, 0, len(items)-1)
	} else {
		m.ctrlArtIdx = 0
	}

	// Left Column: Scrollable 2-line Chinese Artifact List
	itemsPerPage := maxInt(2, (paneH-4)/2)
	if m.ctrlArtIdx < m.ctrlArtListTop {
		m.ctrlArtListTop = m.ctrlArtIdx
	}
	if m.ctrlArtIdx >= m.ctrlArtListTop+itemsPerPage {
		m.ctrlArtListTop = m.ctrlArtIdx - itemsPerPage + 1
	}
	maxTop := maxInt(0, len(items)-itemsPerPage)
	m.ctrlArtListTop = clampInt(m.ctrlArtListTop, 0, maxTop)

	var leftCol []string
	leftTitle := fmt.Sprintf("中文产物清单（共 %d 项 · ↑↓/滚轮翻页）", len(items))
	leftCol = append(leftCol,
		bSt.Render("╭"+strings.Repeat("─", leftIn)+"╮"),
		bSt.Render("│")+surf.Render(" ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colTealFg).Render(padRight(truncate(leftTitle, leftIn-2), leftIn-2))+surf.Render(" ")+bSt.Render("│"),
		bSt.Render("├"+strings.Repeat("─", leftIn)+"┤"),
	)
	if len(items) == 0 {
		leftCol = append(leftCol,
			bSt.Render("│")+surf.Foreground(colMuted).Render(" "+padRight("当前分类下暂无历史产物", leftIn-2)+" ")+bSt.Render("│"),
		)
	} else {
		for rowIdx := 0; rowIdx < itemsPerPage && m.ctrlArtListTop+rowIdx < len(items); rowIdx++ {
			idx := m.ctrlArtListTop + rowIdx
			it := items[idx]
			sel := idx == m.ctrlArtIdx
			bg := colCardSurface
			if sel {
				bg = colSelBg
			}
			s := lipgloss.NewStyle().Background(bg)
			lead := s.Foreground(colMuted).Render(" ")
			if sel {
				lead = s.Foreground(colAccent).Render("▎")
			}
			icon, _, _, _ := artifactCatBadge(it.Category)
			srcTag := " " + it.Source
			titleText := it.Title
			if titleText == "" {
				titleText = it.Label
			}
			titleW := maxInt(10, leftIn-lipgloss.Width(srcTag)-6)
			r1 := lead + s.Render(" "+icon+" ") + s.Foreground(colText).Render(truncate(titleText, titleW)) + s.Foreground(colMuted).Render(srcTag)
			r1Pad := maxInt(0, leftIn-lipgloss.Width(r1))

			sub := it.Label
			if it.Summary != "" {
				sub = it.Label + " · " + it.Summary
			}
			r2 := s.Foreground(colMuted).Render("    " + truncate(sub, leftIn-5))
			r2Pad := maxInt(0, leftIn-lipgloss.Width(r2))

			curY := startY + len(lines) + len(leftCol)
			for dy := 0; dy < 2; dy++ {
				m.hits = append(m.hits, hitRegion{y: curY + dy, xStart: offsetX + 2, xEnd: offsetX + 2 + leftW, action: "select_art", arg: fmt.Sprintf("%d", idx)})
			}
			leftCol = append(leftCol,
				bSt.Render("│")+r1+s.Render(strings.Repeat(" ", r1Pad))+bSt.Render("│"),
				bSt.Render("│")+r2+s.Render(strings.Repeat(" ", r2Pad))+bSt.Render("│"),
			)
		}
	}
	for len(leftCol) < paneH-1 {
		leftCol = append(leftCol, bSt.Render("│")+surf.Render(strings.Repeat(" ", leftIn))+bSt.Render("│"))
	}
	leftCol = append(leftCol, bSt.Render("╰"+strings.Repeat("─", leftIn)+"╯"))

	// Right Column: Selected Artifact Details & Action Buttons (Open / Revise / Upgrade to Open Artifacts)
	var rightCol []string
	rRow := func(styled string) string {
		pad := maxInt(0, rightIn-lipgloss.Width(styled))
		return bSt.Render("│") + styled + surf.Render(strings.Repeat(" ", pad)) + bSt.Render("│")
	}
	rBlank := func() string {
		return bSt.Render("│") + surf.Render(strings.Repeat(" ", rightIn)) + bSt.Render("│")
	}
	rightCol = append(rightCol, bSt.Render("╭"+strings.Repeat("─", rightIn)+"╮"))
	if len(items) == 0 {
		rightCol = append(rightCol,
			rBlank(),
			rRow(surf.Foreground(colMuted).Render("  派发助手产出交互作品、预览页、报告或线上链接后，会自动按中文标题归集到这里。")),
		)
	} else {
		sel := items[m.ctrlArtIdx]
		icon, catName, catBg, catFg := artifactCatBadge(sel.Category)
		badge := lipgloss.NewStyle().Background(catBg).Foreground(catFg).Padding(0, 1).Render(icon + " " + catName)

		rightCol = append(rightCol,
			rBlank(),
			rRow(surf.Render("  ")+badge),
			rRow(surf.Foreground(colMuted).Render(fmt.Sprintf("  来源：%s · 项目 %s", sel.Source, sel.Project))),
			rBlank(),
		)
		titleText := sel.Title
		if titleText == "" {
			titleText = sel.Label
		}
		for _, seg := range wrapDisplayWidth(titleText, maxInt(16, rightIn-4), 2) {
			rightCol = append(rightCol, rRow(surf.Foreground(colText).Render("  "+seg)))
		}
		if sel.Summary != "" {
			rightCol = append(rightCol, rBlank(), rRow(surf.Foreground(colMuted).Render("  内容说明：")))
			for _, seg := range wrapDisplayWidth(sel.Summary, maxInt(16, rightIn-4), 3) {
				rightCol = append(rightCol, rRow(surf.Foreground(colText).Render("  "+seg)))
			}
		}
		rightCol = append(rightCol, rBlank(), rRow(surf.Foreground(colMuted).Render("  原始路径 / 链接：")))
		for _, seg := range wrapDisplayWidth(sel.Target, maxInt(16, rightIn-4), 3) {
			rightCol = append(rightCol, rRow(surf.Foreground(colTealFg).Render("  "+seg)))
		}
		rightCol = append(rightCol, rBlank())

		// Action Row 1: Open + Folder
		openLbl := "↗ 打开产物 (Enter)"
		switch sel.Category {
		case "interactive":
			openLbl = "↗ 打开并编辑 (Enter)"
		case "web":
			openLbl = "↗ 用 Dia 打开 (Enter)"
		}
		openBtn := lipgloss.NewStyle().Background(colLive).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 2).Render(openLbl)
		btnY1 := startY + len(lines) + len(rightCol)
		rightX0 := offsetX + 2 + leftW + 2 + 1 + 2
		openW := lipgloss.Width(openBtn)
		m.hits = append(m.hits, hitRegion{y: btnY1, xStart: rightX0, xEnd: rightX0 + openW, action: "open_artifact", arg: sel.Target})

		actLine1 := surf.Render("  ") + openBtn
		lowT := strings.ToLower(sel.Target)
		if !strings.HasPrefix(lowT, "http://") && !strings.HasPrefix(lowT, "https://") && !strings.HasPrefix(lowT, "open-artifacts://") {
			dirPath := filepath.Dir(sel.Target)
			dirBtn := lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render("所在目录")
			dirW := lipgloss.Width(dirBtn)
			m.hits = append(m.hits, hitRegion{y: btnY1, xStart: rightX0 + openW + 2, xEnd: rightX0 + openW + 2 + dirW, action: "open_artifact", arg: dirPath})
			actLine1 += surf.Render("  ") + dirBtn
		}
		rightCol = append(rightCol, rRow(actLine1), rBlank())

		// Action Row 2: Revise via Chief Bot + Upgrade to Open Artifacts
		revBtn := lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render("✎ 让助手改稿 (e)")
		btnY2 := startY + len(lines) + len(rightCol)
		revW := lipgloss.Width(revBtn)
		m.hits = append(m.hits, hitRegion{y: btnY2, xStart: rightX0, xEnd: rightX0 + revW, action: "art_revise"})
		actLine2 := surf.Render("  ") + revBtn
		if sel.Category != "interactive" {
			oaBtn := lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render("◇ 转为可编辑交互作品 (o)")
			oaW := lipgloss.Width(oaBtn)
			m.hits = append(m.hits, hitRegion{y: btnY2, xStart: rightX0 + revW + 2, xEnd: rightX0 + revW + 2 + oaW, action: "art_to_open_artifacts"})
			actLine2 += surf.Render("  ") + oaBtn
		}
		rightCol = append(rightCol, rRow(actLine2))

		// Inline revision input box when active
		if m.ctrlArtTyping {
			rightCol = append(rightCol,
				rBlank(),
				rRow(surf.Foreground(colPin).Render("  输入修改要求（Enter 直接发给 Chief Bot 改稿 · Esc 取消）：")),
				rRow(surf.Render("  ")+m.ctrlArtInput.View()),
			)
		} else {
			rightCol = append(rightCol, rBlank(), rRow(surf.Foreground(colMuted).Render("  快捷键：Enter 打开 · e 发改稿指令 · o 转 Open Artifacts 交互作品")))
		}
	}
	for len(rightCol) < paneH-1 {
		rightCol = append(rightCol, rBlank())
	}
	if len(rightCol) > paneH-1 {
		rightCol = rightCol[:paneH-1]
	}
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
