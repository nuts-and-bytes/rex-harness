package provider

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

// Matches the local Codex auto-title format: MMDD｜类型｜主题
// Valid types from ~/.codex/hooks/auto-title/auto_title.py:
// 功能、设计、修复、优化、发布、探索、文档、研究
var (
	formattedTitleRe = regexp.MustCompile(`^\d{4}｜(功能|设计|修复|优化|发布|探索|文档|研究)｜.+$`)
	scheduleRuleRe   = regexp.MustCompile(`按规则「([^」]+)」`)
	slashPrefixRe    = regexp.MustCompile(`^/[a-zA-Z0-9_-]+\s+`)
)

var shanghaiLoc = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Local
	}
	return loc
}()

// EnrichNaming detects scheduled/cron tasks and applies the local Codex auto-title rule:
// MMDD｜类型｜主题 (date from CreatedAt in Asia/Shanghai).
func EnrichNaming(c *model.Conversation) {
	raw := strings.TrimSpace(c.Title)
	if raw == "" {
		raw = strings.TrimSpace(c.Preview)
	}

	// 1. Detect scheduled / automated tasks and extract unified group name
	if isScheduledTask(raw) {
		c.IsScheduled = true
		c.ScheduleGroup = extractScheduleGroup(raw)
	}

	// 2. If already formatted in local MMDD｜类型｜主题 convention, preserve verbatim
	if formattedTitleRe.MatchString(raw) {
		c.AutoTitle = raw
		return
	}

	refTime := c.CreatedAt
	if refTime.IsZero() {
		refTime = c.UpdatedAt
	}
	if refTime.IsZero() {
		refTime = time.Now()
	}
	mmdd := refTime.In(shanghaiLoc).Format("0102")

	// For scheduled tasks, format with clean rule name
	if c.IsScheduled && c.ScheduleGroup != "" {
		c.AutoTitle = fmt.Sprintf("%s｜功能｜%s", mmdd, c.ScheduleGroup)
		return
	}

	kind := classifyTitleType(raw)
	topic := cleanTopic(raw)
	if topic == "" {
		topic = "未命名对话"
	}
	c.AutoTitle = fmt.Sprintf("%s｜%s｜%s", mmdd, kind, topic)
}

func isScheduledTask(s string) bool {
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	return strings.Contains(s, "Agent 自动化中台按规则") ||
		strings.Contains(lower, "schedule.tick") ||
		strings.Contains(s, "定时巡检") ||
		strings.Contains(s, "定时任务") ||
		strings.Contains(lower, "cron ")
}

func extractScheduleGroup(s string) string {
	if m := scheduleRuleRe.FindStringSubmatch(s); m != nil {
		name := strings.TrimSpace(m[1])
		name = strings.TrimPrefix(name, "真实任务：")
		name = strings.TrimPrefix(name, "真实任务:")
		return strings.TrimSpace(name)
	}
	if strings.Contains(s, "服务健康巡检") {
		return "服务健康巡检"
	}
	if strings.Contains(s, "定时巡检") {
		return "定时巡检与告警"
	}
	return "定时任务"
}

func classifyTitleType(s string) string {
	lower := strings.ToLower(s)
	switch {
	case containsAny(s, lower, "修复", "报错", "故障", "排错", "排查", "失败", "不能", "bug", "fix", "error", "debug", "crash"):
		return "修复"
	case containsAny(s, lower, "设计", "改版", "视觉", "界面", "配色", "排版", "前端", "ui", "ux", "design", "mockup", "layout", "theme", "art director"):
		return "设计"
	case containsAny(s, lower, "优化", "性能", "清理", "重构", "压缩", "迁移", "upgrade", "optimize", "refactor", "clean", "migrate"):
		return "优化"
	case containsAny(s, lower, "发布", "部署", "上线", "安装", "打包", "install", "deploy", "release", "publish", "setup"):
		return "发布"
	case containsAny(s, lower, "文档", "说明", "总结", "纪要", "报告", "readme", "doc", "spec", "guide", "overview"):
		return "文档"
	case containsAny(s, lower, "研究", "调研", "分析", "对比", "评估", "analy", "research", "review", "investigat", "audit"):
		return "研究"
	case containsAny(s, lower, "探索", "看看", "查看", "查找", "了解", "试", "explore", "check", "find", "list"):
		return "探索"
	default:
		return "功能"
	}
}

func containsAny(orig, lower string, keys ...string) bool {
	for _, k := range keys {
		if strings.Contains(orig, k) || strings.Contains(lower, k) {
			return true
		}
	}
	return false
}

func cleanTopic(s string) string {
	s = strings.TrimSpace(s)
	s = slashPrefixRe.ReplaceAllString(s, "")
	// Trim common noisy filler openings
	for _, prefix := range []string{
		"请直接输出正文，不调用工具、不读文件、不说明过程。",
		"接手这个隔离副本的",
		"帮我",
		"请帮我",
		"请你",
	} {
		s = strings.TrimPrefix(s, prefix)
	}
	// Cut at first sentence break if very long
	for _, sep := range []string{"。", "\n", "？", "！"} {
		if idx := strings.Index(s, sep); idx > 6 && idx < 48 {
			s = s[:idx]
			break
		}
	}
	s = strings.TrimSpace(s)
	// Keep topic concise (~24 display cols)
	if runewidth.StringWidth(s) > 28 {
		var b strings.Builder
		w := 0
		for _, r := range s {
			rw := runewidth.RuneWidth(r)
			if w+rw > 27 {
				break
			}
			b.WriteRune(r)
			w += rw
		}
		s = strings.TrimSpace(b.String()) + "…"
	}
	return s
}
