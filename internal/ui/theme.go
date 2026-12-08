package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

func init() {
	// Rex terminals use a dark charcoal canvas even when macOS system appearance is Light.
	// Default to Dark mode unless REX_HUB_THEME=light is explicitly requested.
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("REX_HUB_THEME"))); v == "light" {
		lipgloss.SetHasDarkBackground(false)
		return
	}
	lipgloss.SetHasDarkBackground(true)
}

// Liquid Glass palette tailored for Rex's native Glass Panes + Warm Paper Minimal / Obsidian Care.
// Leaves the outer canvas transparent so macOS Liquid Glass vibrancy shines through cleanly.
var (
	colText      = lipgloss.AdaptiveColor{Light: "#262930", Dark: "#EAE8E1"}
	colMuted     = lipgloss.AdaptiveColor{Light: "#7B8290", Dark: "#959FAE"}
	colGlassEdge = lipgloss.AdaptiveColor{Light: "#CDD5DF", Dark: "#3B4657"}
	colDivider   = lipgloss.AdaptiveColor{Light: "#DDD9CE", Dark: "#2C3442"}
	colAccent    = lipgloss.AdaptiveColor{Light: "#3B6EA5", Dark: "#7AB4F8"}
	colSelBg     = lipgloss.AdaptiveColor{Light: "#E5EEF8", Dark: "#22354D"}
	colPillBg    = lipgloss.AdaptiveColor{Light: "#EDEBE4", Dark: "#222935"}
	colModalBg   = lipgloss.AdaptiveColor{Light: "#F9F8F4", Dark: "#181E27"}
	colAgy       = lipgloss.AdaptiveColor{Light: "#4B6D91", Dark: "#7FB0DE"}
	colCodex     = lipgloss.AdaptiveColor{Light: "#3B7A5E", Dark: "#6BC29C"}
	colClaude    = lipgloss.AdaptiveColor{Light: "#9A6B2F", Dark: "#D8A45D"}
	colSched     = lipgloss.AdaptiveColor{Light: "#7C5E99", Dark: "#B392D6"}
	colLive      = lipgloss.AdaptiveColor{Light: "#37805E", Dark: "#63CC98"}
	colPin       = lipgloss.AdaptiveColor{Light: "#A87424", Dark: "#E0B25B"}
	colDanger    = lipgloss.AdaptiveColor{Light: "#B34B48", Dark: "#E07572"}

	stTitle     = lipgloss.NewStyle().Foreground(colText)
	stText      = lipgloss.NewStyle().Foreground(colText)
	stMuted     = lipgloss.NewStyle().Foreground(colMuted)
	stAccent    = lipgloss.NewStyle().Foreground(colAccent)
	stGlassEdge = lipgloss.NewStyle().Foreground(colGlassEdge)
	stBorder    = lipgloss.NewStyle().Foreground(colDivider)
	stLive      = lipgloss.NewStyle().Foreground(colLive)
	stPin       = lipgloss.NewStyle().Foreground(colPin)
	stSched     = lipgloss.NewStyle().Foreground(colSched)
	stDanger    = lipgloss.NewStyle().Foreground(colDanger)
	stSelRow    = lipgloss.NewStyle().Background(colSelBg).Foreground(colText)
	stTabActAgy = lipgloss.NewStyle().Background(colAgy).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 2)
	stTabActCdx = lipgloss.NewStyle().Background(colCodex).Foreground(lipgloss.Color("#FFFFFF")).Padding(0, 2)
	stTabIdle   = lipgloss.NewStyle().Background(colPillBg).Foreground(colMuted).Padding(0, 2)
	stBtn       = lipgloss.NewStyle().Foreground(colText).Background(colPillBg).Padding(0, 1)
	stBtnDanger = lipgloss.NewStyle().Foreground(colDanger).Background(colPillBg).Padding(0, 1)
	stModalBox  = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colAccent).
			Background(colModalBg).
			Padding(1, 2)
)

func agentBadge(kind model.AgentKind) string {
	switch kind {
	case model.AgentAgy:
		return lipgloss.NewStyle().Foreground(colAgy).Render("AGY")
	case model.AgentCodex:
		return lipgloss.NewStyle().Foreground(colCodex).Render("CDX")
	case model.AgentClaude:
		return lipgloss.NewStyle().Foreground(colClaude).Render("CLD")
	default:
		return stMuted.Render(kind.Badge())
	}
}

func truncate(s string, maxCols int) string {
	if maxCols <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxCols {
		return s
	}
	if maxCols == 1 {
		return "…"
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if w+rw > maxCols-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteRune('…')
	return b.String()
}

func padRight(s string, cols int) string {
	w := runewidth.StringWidth(s)
	if w >= cols {
		return truncate(s, cols)
	}
	return s + strings.Repeat(" ", cols-w)
}

func shortCwd(p string) string {
	if p == "" {
		return "~"
	}
	home, _ := os.UserHomeDir()
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+"/") {
		rel := strings.TrimPrefix(p, home+"/")
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) <= 1 {
			return "~/" + rel
		}
		return "~/" + parts[len(parts)-1]
	}
	return filepath.Base(p)
}

func fullCwdTilde(p string) string {
	if p == "" {
		return "~"
	}
	home, _ := os.UserHomeDir()
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+"/") {
		return "~/" + strings.TrimPrefix(p, home+"/")
	}
	return p
}

func relTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%dm前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh前", int(d.Hours()))
	case d < 48*time.Hour:
		return "昨天"
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%d天前", int(d.Hours()/24))
	default:
		return t.Format("01/02")
	}
}
