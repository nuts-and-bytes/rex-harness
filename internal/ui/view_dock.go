package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

type dockRow struct {
	isFolder  bool
	folderID  string
	label     string
	count     int
	collapsed bool
	listItem  *listRow
}

func (m *App) buildDockRows() []dockRow {
	var rows []dockRow

	collectFor := func(folderID string, schedOnly, archivedOnly bool) []listRow {
		var raw []model.Conversation
		for _, c := range m.allConvs {
			if c.Agent != m.activeAgent {
				continue
			}
			if !m.matchesSearch(c) {
				continue
			}
			if archivedOnly {
				if c.Archived {
					raw = append(raw, c)
				}
				continue
			}
			if c.Archived {
				continue
			}
			if schedOnly {
				if c.IsScheduled && c.FolderID == "" {
					raw = append(raw, c)
				}
				continue
			}
			if folderID == "" {
				if c.FolderID == "" && !c.IsScheduled {
					raw = append(raw, c)
				}
			} else if c.FolderID == folderID {
				raw = append(raw, c)
			}
		}
		return m.buildListRows(raw, schedOnly)
	}

	// 1. User folders under active Agent
	for _, f := range m.foldersForAgent(m.activeAgent) {
		items := collectFor(f.ID, false, false)
		rows = append(rows, dockRow{
			isFolder:  true,
			folderID:  f.ID,
			label:     f.Name,
			count:     len(items),
			collapsed: f.Collapsed,
		})
		if !f.Collapsed {
			for i := range items {
				it := items[i]
				rows = append(rows, dockRow{listItem: &it, folderID: f.ID})
			}
		}
	}

	// 2. Uncategorized
	uncat := collectFor("", false, false)
	rows = append(rows, dockRow{
		isFolder:  true,
		folderID:  "__uncat__",
		label:     "未归类",
		count:     len(uncat),
		collapsed: m.dockUncatCollapsed,
	})
	if !m.dockUncatCollapsed {
		for i := range uncat {
			it := uncat[i]
			rows = append(rows, dockRow{listItem: &it, folderID: ""})
		}
	}

	// 3. Scheduled tasks (merged by rule)
	sched := collectFor("", true, false)
	if len(sched) > 0 {
		rows = append(rows, dockRow{
			isFolder:  true,
			folderID:  "__sched__",
			label:     "定时任务",
			count:     len(sched),
			collapsed: m.dockSchedCollapsed,
		})
		if !m.dockSchedCollapsed {
			for i := range sched {
				it := sched[i]
				rows = append(rows, dockRow{listItem: &it, folderID: "__sched__"})
			}
		}
	}

	// 4. Archived
	arch := collectFor("", false, true)
	if len(arch) > 0 {
		rows = append(rows, dockRow{
			isFolder:  true,
			folderID:  "__archived__",
			label:     "已归档",
			count:     len(arch),
			collapsed: m.dockArchCollapsed,
		})
		if !m.dockArchCollapsed {
			for i := range arch {
				it := arch[i]
				rows = append(rows, dockRow{listItem: &it, folderID: "__archived__"})
			}
		}
	}

	return rows
}

func (m *App) renderDockView() string {
	m.hits = m.hits[:0]
	w := maxInt(24, m.width)
	h := maxInt(12, m.height)

	// Header row: Agent switcher pills (AGY | CDX)
	var agyP, cdxP string
	if m.activeAgent == model.AgentAgy {
		agyP = stTabActAgy.Padding(0, 1).Render("AGY")
		cdxP = stTabIdle.Padding(0, 1).Render("CDX")
	} else {
		agyP = stTabIdle.Padding(0, 1).Render("AGY")
		cdxP = stTabActCdx.Padding(0, 1).Render("CDX")
	}
	backP := lipgloss.NewStyle().Background(colPrimaryBg).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 1).Render("← 中控")
	ref := stBtn.Render("⟳")
	left := " " + backP + " " + agyP + " " + cdxP
	gap := maxInt(1, w-lipgloss.Width(left)-lipgloss.Width(ref)-1)
	header := left + strings.Repeat(" ", gap) + ref

	bw := lipgloss.Width(backP)
	aw := lipgloss.Width(agyP)
	cw := lipgloss.Width(cdxP)
	m.hits = append(m.hits,
		hitRegion{y: 0, xStart: 1, xEnd: 1 + bw, action: "top_view", arg: "control"},
		hitRegion{y: 0, xStart: 2 + bw, xEnd: 2 + bw + aw, action: "switch_agent", arg: string(model.AgentAgy)},
		hitRegion{y: 0, xStart: 3 + bw + aw, xEnd: 3 + bw + aw + cw, action: "switch_agent", arg: string(model.AgentCodex)},
		hitRegion{y: 0, xStart: w - lipgloss.Width(ref) - 1, xEnd: w, action: "refresh"},
	)

	// Search row (y=1)
	m.hits = append(m.hits, hitRegion{y: 1, xStart: 0, xEnd: w, action: "focus_search"})
	m.searchInput.Width = maxInt(8, w-5)
	searchRow := stMuted.Render(" ⌕ ") + m.searchInput.View()

	divTop := stBorder.Render(strings.Repeat("─", w))

	rows := m.buildDockRows()
	if m.dockIdx >= len(rows) && len(rows) > 0 {
		m.dockIdx = len(rows) - 1
	}
	if m.dockIdx < 0 {
		m.dockIdx = 0
	}

	bodyH := maxInt(4, h-5)
	if m.dockScroll > m.dockIdx {
		m.dockScroll = m.dockIdx
	}
	if m.dockIdx >= m.dockScroll+bodyH {
		m.dockScroll = m.dockIdx - bodyH + 1
	}

	var body []string
	for i := 0; i < bodyH; i++ {
		idx := m.dockScroll + i
		y := 3 + i
		if idx >= len(rows) {
			body = append(body, "")
			continue
		}
		r := rows[idx]
		m.hits = append(m.hits, hitRegion{
			y:      y,
			xStart: 0,
			xEnd:   w,
			action: "dock_click",
			arg:    fmt.Sprintf("%d", idx),
		})
		sel := idx == m.dockIdx
		if r.isFolder {
			arrow := "▾"
			if r.collapsed {
				arrow = "▸"
			}
			icon := "📂"
			switch r.folderID {
			case "__uncat__":
				icon = "📥"
			case "__sched__":
				icon = "⏱"
			case "__archived__":
				icon = "🗄"
			}
			txt := truncate(fmt.Sprintf("%s %s %s (%d)", arrow, icon, r.label, r.count), w-2)
			if sel {
				body = append(body, stAccent.Render("▎")+stSelRow.Render(padRight(" "+txt, w-1)))
			} else {
				body = append(body, " "+stText.Render(txt))
			}
		} else if r.listItem != nil {
			li := r.listItem
			if li.isSchedGroup {
				arr := "▸"
				if li.expanded {
					arr = "▾"
				}
				txt := truncate(fmt.Sprintf("%s ⏱ %s (%d)", arr, li.groupName, li.groupCount), w-4)
				if sel {
					body = append(body, stAccent.Render("▎")+stSelRow.Render(padRight("  "+txt, w-1)))
				} else {
					body = append(body, "   "+stSched.Render(txt))
				}
			} else if li.conv != nil {
				dot := " "
				if li.conv.IsLive() {
					dot = stLive.Render("●")
				}
				pin := ""
				if li.conv.Pinned {
					pin = "★"
				}
				titleMax := maxInt(6, w-6)
				t := truncate(li.conv.DisplayTitle(), titleMax)
				if sel {
					bg := lipgloss.NewStyle().Background(colSelBg)
					body = append(body, stAccent.Render("▎")+bg.Render(" "+dot+" ")+stSelRow.Render(padRight(t, titleMax))+bg.Foreground(colPin).Render(pin))
				} else {
					body = append(body, "  "+dot+" "+stText.Render(t)+stPin.Render(pin))
				}
			}
		}
	}

	divBot := stBorder.Render(strings.Repeat("─", w))
	fy := 3 + bodyH + 1

	type fbtn struct {
		label  string
		action string
	}
	fbtns := []fbtn{
		{"+目录", "new_folder"},
		{"+对话", "new_chat"},
		{"移入", "move"},
		{"改名", "rename"},
		{"删", "delete"},
	}
	var fparts []string
	cx := 1
	for _, b := range fbtns {
		rb := stBtn.Render(b.label)
		rw := lipgloss.Width(rb)
		if cx+rw > w-1 {
			break
		}
		m.hits = append(m.hits, hitRegion{y: fy, xStart: cx, xEnd: cx + rw, action: b.action})
		fparts = append(fparts, rb)
		cx += rw + 1
	}
	footer := " " + strings.Join(fparts, " ")

	out := make([]string, 0, h)
	out = append(out, header, searchRow, divTop)
	out = append(out, body...)
	out = append(out, divBot, footer)
	return strings.Join(out, "\n")
}
