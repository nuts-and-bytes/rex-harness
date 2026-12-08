package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/nuts-and-bytes/rex-harness/internal/superagent"
)

type flywheelRow struct {
	kind     string // "playbook" | "rule" | "friction" | "self_iter"
	playbook *superagent.ProjectPlaybook
	rule     *superagent.LearnedRule
	friction *superagent.FrictionRecord
	selfIter *superagent.SelfIterationRecord
}

func (m *App) flywheelRows() (superagent.FlywheelLedger, []flywheelRow) {
	var led superagent.FlywheelLedger
	if m.saRuntime != nil {
		led = m.saRuntime.LoadFlywheel()
	}
	var rows []flywheelRow
	tab := m.ctrlFlyTab // "" (all: playbooks + rules) | "playbooks" | "rules" | "frictions"
	if tab == "" || tab == "playbooks" {
		for i := range led.Playbooks {
			pb := led.Playbooks[i]
			rows = append(rows, flywheelRow{kind: "playbook", playbook: &pb})
		}
	}
	if tab == "" || tab == "rules" {
		for i := range led.Rules {
			rl := led.Rules[i]
			rows = append(rows, flywheelRow{kind: "rule", rule: &rl})
		}
	}
	if tab == "frictions" {
		for i := len(led.SelfIterations) - 1; i >= 0; i-- {
			si := led.SelfIterations[i]
			rows = append(rows, flywheelRow{kind: "self_iter", selfIter: &si})
		}
		for i := len(led.Frictions) - 1; i >= 0; i-- {
			fr := led.Frictions[i]
			rows = append(rows, flywheelRow{kind: "friction", friction: &fr})
		}
	}
	return led, rows
}

func (m *App) renderControlFlywheel(w, h, startY, offsetX int) []string {
	lines := make([]string, 0, h)
	innerW := maxInt(64, w-4)
	bSt := lipgloss.NewStyle().Foreground(colCardBorder)
	surf := lipgloss.NewStyle().Background(colCardSurface)

	led, rows := m.flywheelRows()

	// Single-line clean category filter + action toolbar (no redundant back bar or emoji clutter)
	tabs := []struct {
		key   string
		label string
	}{
		{"", fmt.Sprintf("全部 (%d)", len(led.Playbooks)+len(led.Rules))},
		{"playbooks", fmt.Sprintf("跨项目配方 (%d)", len(led.Playbooks))},
		{"rules", fmt.Sprintf("进化准则 (%d)", len(led.Rules))},
		{"frictions", fmt.Sprintf("自纠与自迭代 (%d)", len(led.Frictions)+len(led.SelfIterations))},
	}
	lines = append(lines, "")
	filterY := startY + len(lines)
	var barParts []string
	curX := offsetX + 2
	for _, t := range tabs {
		st := lipgloss.NewStyle().Background(colPillBg).Foreground(colMuted).Padding(0, 1)
		if m.ctrlFlyTab == t.key {
			st = lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 1)
		}
		rendered := st.Render(t.label)
		rw := lipgloss.Width(rendered)
		m.hits = append(m.hits, hitRegion{y: filterY, xStart: curX, xEnd: curX + rw, action: "fly_tab", arg: t.key})
		barParts = append(barParts, rendered)
		curX += rw + 1
	}

	addRuleBtn := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("+ 新增准则 (e)")
	addW := lipgloss.Width(addRuleBtn)
	m.hits = append(m.hits, hitRegion{y: filterY, xStart: curX + 1, xEnd: curX + 1 + addW, action: "fly_new_rule"})
	curX += 1 + addW

	distillBtn := lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render("↻ 蒸馏 (d)")
	distW := lipgloss.Width(distillBtn)
	m.hits = append(m.hits, hitRegion{y: filterY, xStart: curX + 1, xEnd: curX + 1 + distW, action: "fly_distill"})
	curX += 1 + distW

	evolveBtn := lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render("⟳ 系统自迭代 (o)")
	evW := lipgloss.Width(evolveBtn)
	m.hits = append(m.hits, hitRegion{y: filterY, xStart: curX + 1, xEnd: curX + 1 + evW, action: "fly_self_evolve"})

	kpiTail := stMuted.Render(fmt.Sprintf("   护航 %d · 自优化 %d · 拦半成品 %d", led.TotalGuardsApplied, led.TotalSelfOptimized, led.TotalGateBounces))
	lines = append(lines, "  "+strings.Join(barParts, " ")+"  "+addRuleBtn+" "+distillBtn+" "+evolveBtn+kpiTail, "")

	paneH := maxInt(10, h-len(lines)-1)
	leftW := clampInt(innerW*46/100, 40, 70)
	rightW := maxInt(36, innerW-leftW-2)
	leftIn := leftW - 2
	rightIn := rightW - 2

	if len(rows) > 0 {
		m.ctrlFlyIdx = clampInt(m.ctrlFlyIdx, 0, len(rows)-1)
	} else {
		m.ctrlFlyIdx = 0
	}

	itemsPerPage := maxInt(2, (paneH-4)/2)
	if m.ctrlFlyIdx < m.ctrlFlyTop {
		m.ctrlFlyTop = m.ctrlFlyIdx
	}
	if m.ctrlFlyIdx >= m.ctrlFlyTop+itemsPerPage {
		m.ctrlFlyTop = m.ctrlFlyIdx - itemsPerPage + 1
	}
	m.ctrlFlyTop = clampInt(m.ctrlFlyTop, 0, maxInt(0, len(rows)-itemsPerPage))

	// Left Column: Playbooks / Rules / Frictions List
	var leftCol []string
	leftTitle := fmt.Sprintf("飞轮资产清单（共 %d 项 · ↑↓/滚轮选择）", len(rows))
	leftCol = append(leftCol,
		bSt.Render("╭"+strings.Repeat("─", leftIn)+"╮"),
		bSt.Render("│")+surf.Render(" ")+lipgloss.NewStyle().Background(colCardSurface).Foreground(colPurpleFg).Render(padRight(truncate(leftTitle, leftIn-2), leftIn-2))+surf.Render(" ")+bSt.Render("│"),
		bSt.Render("├"+strings.Repeat("─", leftIn)+"┤"),
	)
	if len(rows) == 0 {
		emptyHint := "点上方「↻ 蒸馏历史配方 (d)」立即从历史项目提炼跨项目配方"
		if m.ctrlFlyTab == "rules" {
			emptyHint = "点上方「+ 新增热规 (e)」或直接对总控说新要求即可秒级沉淀"
		} else if m.ctrlFlyTab == "frictions" {
			emptyHint = "暂无返工循环或过重串行摩擦记录"
		}
		leftCol = append(leftCol,
			bSt.Render("│")+surf.Foreground(colMuted).Render(" "+padRight(truncate(emptyHint, leftIn-2), leftIn-2)+" ")+bSt.Render("│"),
		)
	} else {
		for rIdx := 0; rIdx < itemsPerPage && m.ctrlFlyTop+rIdx < len(rows); rIdx++ {
			idx := m.ctrlFlyTop + rIdx
			row := rows[idx]
			sel := idx == m.ctrlFlyIdx
			bg := colCardSurface
			if sel {
				bg = colSelBg
			}
			s := lipgloss.NewStyle().Background(bg)
			lead := s.Foreground(colMuted).Render(" ")
			if sel {
				lead = s.Foreground(colAccent).Render("▎")
			}

			var r1, r2 string
			switch row.kind {
			case "playbook":
				pb := row.playbook
				meta := fmt.Sprintf(" %d样本·%d%%一次过", pb.SampleWorkers, pb.ZeroReworkRate)
				tW := maxInt(10, leftIn-lipgloss.Width(meta)-5)
				r1 = lead + s.Foreground(colAccent).Render(" ◈ ") + s.Foreground(colText).Render(truncate(pb.Name, tW)) + s.Foreground(colTealFg).Render(meta)
				sub := fmt.Sprintf("来源 %s · 已护航 %d 次 · %s", strings.Join(pb.TrainedFromProjects, "/"), pb.AppliedCount, pb.PreferredEngine)
				r2 = s.Foreground(colMuted).Render("    " + truncate(sub, leftIn-5))
			case "rule":
				rl := row.rule
				icon := "▸"
				if rl.Source == "auto_friction" {
					icon = "▪"
				} else if rl.Source == "implicit_feedback" {
					icon = "◇"
				}
				statusTag := " [全局]"
				tagFg := colPurpleFg
				if rl.Scope == "project" && rl.Project != "" {
					statusTag = " [" + rl.Project + "]"
				}
				if rl.AutoFolded {
					statusTag = " [低效已折叠]"
					tagFg = colMuted
				} else if !rl.Enabled {
					statusTag = " [已停用]"
					tagFg = colMuted
				} else if rl.RouterAckPlan != "" {
					statusTag = " [✓总控已领悟]"
					tagFg = colLive
				} else if !rl.RouterSyncedAt.IsZero() {
					statusTag = " [●待总控回执]"
					tagFg = colPin
				}
				tW := maxInt(10, leftIn-lipgloss.Width(statusTag)-5)
				r1 = lead + s.Foreground(colPurpleFg).Render(" "+icon+" ") + s.Foreground(colText).Render(truncate(rl.RuleText, tW)) + s.Foreground(tagFg).Render(statusTag)
				srcName := "手写进化准则"
				if rl.Source == "auto_friction" {
					srcName = "返工摩擦自纠"
				} else if rl.Source == "implicit_feedback" {
					srcName = "隐式偏好提炼"
				}
				sub := fmt.Sprintf("%s · 有效分 %d · 护航 %d 次 · 门禁过 %d/拦 %d", srcName, superagent.RuleFitnessScore(*rl), rl.AppliedCount, rl.GatePassCount, rl.GateBlockCount)
				r2 = s.Foreground(colMuted).Render("    " + truncate(sub, leftIn-5))
			case "friction":
				fr := row.friction
				meta := " " + fr.Time.Format("01-02 15:04")
				tW := maxInt(10, leftIn-lipgloss.Width(meta)-5)
				r1 = lead + s.Foreground(colPin).Render(" ▪ ") + s.Foreground(colText).Render(truncate(fr.Detail, tW)) + s.Foreground(colMuted).Render(meta)
				r2 = s.Foreground(colTealFg).Render("    ↳ " + truncate(fr.Action, leftIn-7))
			case "self_iter":
				si := row.selfIter
				meta := " " + si.Time.Format("01-02 15:04")
				tW := maxInt(10, leftIn-lipgloss.Width(meta)-5)
				r1 = lead + s.Foreground(colLive).Render(" ⟳ ") + s.Foreground(colText).Render(truncate(si.Finding, tW)) + s.Foreground(colMuted).Render(meta)
				r2 = s.Foreground(colLive).Render("    ✓ " + truncate(si.ActionTaken, leftIn-7))
			}

			r1Pad := maxInt(0, leftIn-lipgloss.Width(r1))
			r2Pad := maxInt(0, leftIn-lipgloss.Width(r2))
			curY := startY + len(lines) + len(leftCol)
			for dy := 0; dy < 2; dy++ {
				m.hits = append(m.hits, hitRegion{y: curY + dy, xStart: offsetX + 2, xEnd: offsetX + 2 + leftW, action: "select_fly", arg: fmt.Sprintf("%d", idx)})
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

	// Right Column: Selected Playbook / Rule Detail + Inline Hot-Rule Input
	var rightCol []string
	rRow := func(styled string) string {
		pad := maxInt(0, rightIn-lipgloss.Width(styled))
		return bSt.Render("│") + styled + surf.Render(strings.Repeat(" ", pad)) + bSt.Render("│")
	}
	rBlank := func() string {
		return bSt.Render("│") + surf.Render(strings.Repeat(" ", rightIn)) + bSt.Render("│")
	}
	addRightWrap := func(prefix, text string, fg lipgloss.TerminalColor, maxL int) {
		avail := maxInt(16, rightIn-lipgloss.Width(prefix)-2)
		segs := wrapDisplayWidth(text, avail, maxL)
		indent := strings.Repeat(" ", lipgloss.Width(prefix))
		for i, seg := range segs {
			p := prefix
			if i > 0 {
				p = indent
			}
			rightCol = append(rightCol, rRow(surf.Foreground(fg).Render(p+seg)))
		}
	}

	rightCol = append(rightCol, bSt.Render("╭"+strings.Repeat("─", rightIn)+"╮"))
	if m.ctrlFlyTyping {
		rightCol = append(rightCol,
			rBlank(),
			rRow(surf.Render("  ")+lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("新增全局进化准则（在跑助手与后续所有项目立即生效）")),
			rBlank(),
			rRow(surf.Foreground(colMuted).Render("  直接输入你的优化要求（Enter 立即热生效 · Esc 取消）：")),
			rRow(surf.Render("  ")+m.ctrlFlyInput.View()),
			rBlank(),
			rRow(surf.Foreground(colMuted).Render("  示例：所有前端预览页必须先跑 390px 手机端防溢出检查再汇报")),
			rRow(surf.Foreground(colMuted).Render("  示例：凡多模块改造任务一律拆成 --worktree 并行，禁止单人串行包揽")),
		)
	} else if len(rows) == 0 {
		rightCol = append(rightCol,
			rBlank(),
			rRow(surf.Foreground(colMuted).Render("  点击上方「↻ 蒸馏配方 (d)」立即用历史项目训练跨项目飞轮。")),
		)
	} else {
		sel := rows[m.ctrlFlyIdx]
		switch sel.kind {
		case "playbook":
			pb := sel.playbook
			badge := lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render("◈ 跨项目实战配方 · 新项目启动自动匹配预装")
			rightCol = append(rightCol, rBlank(), rRow(surf.Render("  ")+badge), rBlank())
			addRightWrap("  ", pb.Name, colText, 2)
			projs := strings.Join(pb.TrainedFromProjects, "、")
			if projs == "" {
				projs = "本机历史运行"
			}
			addRightWrap("  训练来源：", fmt.Sprintf("%s（共 %d 位实战助手样本 · 一次通过率 %d%% · 已跨项目护航 %d 次）", projs, pb.SampleWorkers, pb.ZeroReworkRate, pb.AppliedCount), colTealFg, 2)
			rightCol = append(rightCol, rBlank())
			addRightWrap("  推荐模型：", pb.PreferredEngine, colText, 2)
			addRightWrap("  并行拆法：", pb.ParallelPattern, colText, 2)
			rightCol = append(rightCol, rBlank(), rRow(surf.Foreground(colAccent).Render("  ▸ 自动注入新项目的防坑门禁：")))
			for _, ck := range pb.Checklist {
				addRightWrap("    • ", ck, colText, 2)
			}
		case "rule":
			rl := sel.rule
			tag := "▸ 手写进化准则"
			if rl.Source == "auto_friction" {
				tag = "▪ 返工摩擦自纠门禁"
			} else if rl.Source == "implicit_feedback" {
				tag = "◇ 隐式偏好自动提炼"
			}
			scopeTxt := "全局跨项目生效"
			if rl.Scope == "project" && rl.Project != "" {
				scopeTxt = "当前仅对项目「" + rl.Project + "」生效"
			}
			if rl.AutoFolded {
				scopeTxt += "（因多次返工已自动折叠淘汰）"
			}
			badge := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render(tag)
			rightCol = append(rightCol,
				rBlank(),
				rRow(surf.Render("  ")+badge+surf.Foreground(colMuted).Render(fmt.Sprintf("   %s · 有效分 %d/99", scopeTxt, superagent.RuleFitnessScore(*rl)))),
				rBlank(),
			)
			addRightWrap("  准则内容：", rl.RuleText, colText, 3)
			if rl.AutoApprovePrefix != "" {
				addRightWrap("  自动放行前缀：", rl.AutoApprovePrefix, colTealFg, 2)
			}

			// Comprehension & Execution Verification Section
			rightCol = append(rightCol, rBlank(), rRow(surf.Foreground(colAccent).Render("  ▸ 当前对话领悟与真执行证明：")))
			if rl.RouterAckPlan != "" {
				ackTime := rl.RouterAckAt.Format("15:04")
				addRightWrap("    ✓ #00 总控已领悟 ("+ackTime+")：", rl.RouterAckPlan, colLive, 3)
			} else if !rl.RouterSyncedAt.IsZero() {
				addRightWrap("    ● #00 总控对话：", fmt.Sprintf("已于 %s 投递至当前对话，等待总控写回领悟计划（按 s 可重推）", rl.RouterSyncedAt.Format("15:04:05")), colPin, 2)
			} else {
				addRightWrap("    ○ #00 总控对话：", "尚未推送至当前会话（按 s 键或点下方「↻ 同步当前对话」立即送达并索取回执）", colMuted, 2)
			}

			syncedWk := "暂无"
			if len(rl.SyncedWorkers) > 0 {
				syncedWk = strings.Join(rl.SyncedWorkers, "、")
			}
			addRightWrap("    • 装入与硬门禁：", fmt.Sprintf("在跑热装 [%s] · 新单预装 %d 次 · 一次零返工 %d 次 · 硬门禁过 %d / 拦截半成品 %d 次",
				syncedWk, rl.AppliedCount, rl.EffectivePassCount, rl.GatePassCount, rl.GateBlockCount), colTealFg, 2)
			if rl.LastReceipt != "" {
				addRightWrap("    • 最新执行轨迹：", rl.LastReceipt, colMuted, 2)
			}
			rightCol = append(rightCol, rBlank())

			// Action buttons: Sync to Active Conversation + Toggle + Promote to Global
			rightX0 := offsetX + 2 + leftW + 2 + 1 + 2
			btnY := startY + len(lines) + len(rightCol)
			syncBtn := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("↻ 同步当前对话 (s)")
			syncW := lipgloss.Width(syncBtn)
			m.hits = append(m.hits, hitRegion{y: btnY, xStart: rightX0, xEnd: rightX0 + syncW, action: "fly_sync_rule", arg: rl.ID})

			togLbl := "暂停 (Space)"
			if !rl.Enabled {
				togLbl = "启用 (Space)"
			}
			togBtn := lipgloss.NewStyle().Background(colBluePillBg).Foreground(colAccent).Padding(0, 1).Render(togLbl)
			togW := lipgloss.Width(togBtn)
			m.hits = append(m.hits, hitRegion{y: btnY, xStart: rightX0 + syncW + 2, xEnd: rightX0 + syncW + 2 + togW, action: "fly_toggle", arg: rl.ID})
			actLine := surf.Render("  ") + syncBtn + surf.Render("  ") + togBtn
			if rl.Scope == "project" {
				promBtn := lipgloss.NewStyle().Background(colPurplePillBg).Foreground(colPurpleFg).Padding(0, 1).Render("↑ 晋升全局 (p)")
				promW := lipgloss.Width(promBtn)
				m.hits = append(m.hits, hitRegion{y: btnY, xStart: rightX0 + syncW + togW + 4, xEnd: rightX0 + syncW + togW + 4 + promW, action: "fly_promote", arg: rl.ID})
				actLine += surf.Render("  ") + promBtn
			}
			rightCol = append(rightCol, rRow(actLine))
		case "friction":
			fr := sel.friction
			badge := lipgloss.NewStyle().Background(colAmberPillBg).Foreground(colPin).Padding(0, 1).Render("▪ 系统主动捕获的摩擦与自纠记录")
			rightCol = append(rightCol,
				rBlank(),
				rRow(surf.Render("  ")+badge+surf.Foreground(colMuted).Render(fmt.Sprintf("   项目 %s · %s", fr.Project, fr.Time.Format("2006-01-02 15:04:05")))),
				rBlank(),
			)
			addRightWrap("  捕获现象：", fr.Detail, colText, 4)
			rightCol = append(rightCol, rBlank())
			addRightWrap("  自纠动作：", fr.Action, colLive, 3)
		case "self_iter":
			si := sel.selfIter
			badge := lipgloss.NewStyle().Background(colGreenPillBg).Foreground(colLive).Padding(0, 1).Render("⟳ 系统自主巡检与自迭代记录")
			rightCol = append(rightCol,
				rBlank(),
				rRow(surf.Render("  ")+badge+surf.Foreground(colMuted).Render(fmt.Sprintf("   层级 %s · %s", si.Layer, si.Time.Format("2006-01-02 15:04:05")))),
				rBlank(),
			)
			addRightWrap("  诊断发现：", si.Finding, colText, 4)
			rightCol = append(rightCol, rBlank())
			addRightWrap("  自主执行：", si.ActionTaken, colLive, 3)
			rightCol = append(rightCol, rBlank())
			addRightWrap("  验证结果：", si.VerifiedResult, colTealFg, 3)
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
