package superagent

import "testing"

func TestInspectRouterPromptState(t *testing.T) {
	tests := []struct {
		name              string
		snap              string
		wantBusy          bool
		wantIdleEmpty     bool
		wantCompacted     bool
	}{
		{
			name: "agy busy with esc to cancel",
			snap: `
● Ran (ls -lh)
⣯ Evaluating structure... 5s
────────────────────────────────────────────
>
────────────────────────────────────────────
esc to cancel   accept-edits · Gemini 4 Neon · medium
`,
			wantBusy:      true,
			wantIdleEmpty: false,
		},
		{
			name: "agy idle with empty input",
			snap: `
好的，已经帮你派发完 2 位助手，稍后汇总结果。
────────────────────────────────────────────
> 
────────────────────────────────────────────
? for shortcuts   accept-edits · Gemini 4 Neon · medium
`,
			wantBusy:      false,
			wantIdleEmpty: true,
		},
		{
			name: "agy idle but user is typing",
			snap: `
好的，已经帮你派发完 2 位助手。
────────────────────────────────────────────
> 顺便把公众号头像也
────────────────────────────────────────────
? for shortcuts   accept-edits · Gemini 4 Neon · medium
`,
			wantBusy:      false,
			wantIdleEmpty: false,
		},
		{
			name: "agy waiting on permission prompt",
			snap: `
Allow once? (y/n)
────────────────────────────────────────────
>
────────────────────────────────────────────
? for shortcuts   accept-edits · Gemini 4 Neon · medium
`,
			wantBusy:      false,
			wantIdleEmpty: false,
		},
		{
			name: "codex idle empty input",
			snap: `
Done.
────────────────────────────────────────────
› 
────────────────────────────────────────────
68% context left · ? for shortcuts
`,
			wantBusy:      false,
			wantIdleEmpty: true,
		},
		{
			name: "recently compacted message",
			snap: `
Conversation compacted successfully.
────────────────────────────────────────────
>
────────────────────────────────────────────
? for shortcuts   accept-edits · Gemini 4 Neon · medium
`,
			wantBusy:      false,
			wantIdleEmpty: true,
			wantCompacted: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			busy, _, idleEmpty, compacted := inspectRouterPromptState(tc.snap)
			if busy != tc.wantBusy || idleEmpty != tc.wantIdleEmpty || compacted != tc.wantCompacted {
				t.Fatalf("got (busy=%v, idleEmpty=%v, compacted=%v), want (busy=%v, idleEmpty=%v, compacted=%v)",
					busy, idleEmpty, compacted, tc.wantBusy, tc.wantIdleEmpty, tc.wantCompacted)
			}
		})
	}
}

func TestIsOrphanPlaywrightChrome(t *testing.T) {
	pwCmd := "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome --headless --user-data-dir=/var/folders/T/playwright_chromiumdev_profile-abc --remote-debugging-pipe"
	userChrome := "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome --user-data-dir=/Users/dev/Library/Application Support/Google/Chrome"

	if isOrphanPlaywrightChrome(1, userChrome, 0) {
		t.Fatal("must NEVER match regular user Chrome")
	}
	if isOrphanPlaywrightChrome(12345, pwCmd, 1) {
		t.Fatal("must NOT kill active Playwright Chrome while a worker is still running")
	}
	if !isOrphanPlaywrightChrome(1, pwCmd, 1) {
		t.Fatal("should clean orphaned (ppid==1) Playwright headless Chrome")
	}
	if !isOrphanPlaywrightChrome(12345, pwCmd, 0) {
		t.Fatal("should clean leftover Playwright headless Chrome when 0 active workers remain")
	}
}

func TestDetectRouterRepetitionLoop(t *testing.T) {
	sysMsgLoop := `
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 priority=MESSAGE_PRIORITY_HIGH content=60 秒巡检 #37
  </SYSTEM_MESSAGE>
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 priority=MESSAGE_PRIORITY_HIGH content=60 秒巡检 #37
  </SYSTEM_MESSAGE>
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 priority=MESSAGE_PRIORITY_HIGH content=60 秒巡检 #37
  </SYSTEM_MESSAGE>
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 priority=MESSAGE_PRIORITY_HIGH content=60 秒巡检 #37
  </SYSTEM_MESSAGE>
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 priority=MESSAGE_PRIORITY_HIGH content=60 秒巡检 #37
⣾  Generating...
▸ [回报 · #37 · 完成] Human Data Club 新版已上线...
────────────────────────────────────────────
>
────────────────────────────────────────────
  Press up to edit queued messages   accept-edits · Gemini 4 Neon · high
`
	if hit, reason, fp := detectRouterRepetitionLoop(sysMsgLoop); !hit {
		t.Fatalf("expected SYSTEM_MESSAGE loop to trigger, got hit=false")
	} else if reason == "" || fp == "" {
		t.Fatalf("expected non-empty reason and fingerprint")
	}

	multiLineLoop := `
> 帮我检查节点
正在同步检查公网节点状态与首页缓存...
节点 A 返回 200，准备复核下一页内容
正在同步检查公网节点状态与首页缓存...
节点 A 返回 200，准备复核下一页内容
正在同步检查公网节点状态与首页缓存...
节点 A 返回 200，准备复核下一页内容
正在同步检查公网节点状态与首页缓存...
节点 A 返回 200，准备复核下一页内容
正在同步检查公网节点状态与首页缓存...
节点 A 返回 200，准备复核下一页内容
⣾  Generating...
────────────────────────────────────────────
>
`
	if hit, _, _ := detectRouterRepetitionLoop(multiLineLoop); !hit {
		t.Fatalf("expected 2-line repetition loop to trigger")
	}

	normalOutput := `
> 看下进展
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:57:00Z sender=b33df4f6/task-1209 content=check #37
  </SYSTEM_MESSAGE>
  收到，#37 正在跑生产备份，预计 2 分钟完成。
  • 已完成：公司源站备份
  • 进行中：香港节点备份
  • 待执行：全站发布与双端截图验证
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:58:00Z sender=b33df4f6/task-1210 content=check #37
  </SYSTEM_MESSAGE>
  复核通过，现在准备汇总结果。
⣾  Generating...
────────────────────────────────────────────
>
`
	if hit, reason, _ := detectRouterRepetitionLoop(normalOutput); hit {
		t.Fatalf("normal output must NOT trigger repetition loop, got reason=%q", reason)
	}

	// Regression test for 2026-12-04 self-oscillation bug:
	// Multiple historical `> /compact` lines + active `Compacting conversation...` MUST NEVER trigger Esc!
	compactingScreen := `
────────────────────────────────────────────
> /compact
────────────────────────────────────────────
> /compact
────────────────────────────────────────────
> /compact
────────────────────────────────────────────
> /compact
────────────────────────────────────────────
> /compact
────────────────────────────────────────────
> /compact
────────────────────────────────────────────
> /compact
⡇ Compacting conversation... (2s · esc to cancel)
`
	busy, compacting, idleEmpty, _ := inspectRouterPromptState(compactingScreen)
	if !busy || !compacting || idleEmpty {
		t.Fatalf("expected (busy=true, compacting=true, idleEmpty=false), got (%v, %v, %v)", busy, compacting, idleEmpty)
	}
	if hit, reason, _ := detectRouterRepetitionLoop(compactingScreen); hit {
		t.Fatalf("compacting screen MUST NEVER trigger repetition loop, got reason=%q", reason)
	}

	// Regression test: old loop in scrollback ABOVE the latest `> ` prompt must NEVER trigger on a new normal turn!
	oldScrollbackThenNewTurn := `
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 content=60 秒巡检 #37
  </SYSTEM_MESSAGE>
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 content=60 秒巡检 #37
  </SYSTEM_MESSAGE>
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 content=60 秒巡检 #37
  </SYSTEM_MESSAGE>
  <SYSTEM_MESSAGE>
  [Message] timestamp=2026-12-03T10:59:00Z sender=b33df4f6/task-1215 content=60 秒巡检 #37
  </SYSTEM_MESSAGE>
  ⎿  Interrupted · What should Antigravity CLI do instead?
────────────────────────────────────────────
> 都做完了吗？
  全部做完了，新版 Human Data Club 已经正式上线。
⣾  Generating...
────────────────────────────────────────────
>
`
	if hit, reason, _ := detectRouterRepetitionLoop(oldScrollbackThenNewTurn); hit {
		t.Fatalf("historical loop above latest prompt must NOT trigger on new normal turn, got reason=%q", reason)
	}
}
