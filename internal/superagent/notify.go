package superagent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// NotifyConfig controls external notifications for high-signal Super-Agent events
// (decision_needed / completed / failed / watchdog_alert).
type NotifyConfig struct {
	MacOSEnabled  bool        `json:"macos_enabled"`
	FeishuEnabled bool        `json:"feishu_enabled"`
	FeishuUserID  string      `json:"feishu_user_id"`
	FeishuBin     string      `json:"feishu_bin"`
	NotifyOn      []EventKind `json:"notify_on"`
}

// NotifyResult records the delivery outcome per external channel.
type NotifyResult struct {
	MacOS  string `json:"macos"`
	Feishu string `json:"feishu"`
}

func DefaultNotifyConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex", "notify.json")
}

func defaultNotifyConfig() NotifyConfig {
	home, _ := os.UserHomeDir()
	larkBin := filepath.Join(home, ".npm-global", "bin", "lark-cli")
	if _, err := os.Stat(larkBin); err != nil {
		if p, err2 := exec.LookPath("lark-cli"); err2 == nil {
			larkBin = p
		}
	}
	return NotifyConfig{
		MacOSEnabled:  true,
		FeishuEnabled: os.Getenv("REX_FEISHU_USER_ID") != "",
		FeishuUserID:  strings.TrimSpace(os.Getenv("REX_FEISHU_USER_ID")),
		FeishuBin:     larkBin,
		NotifyOn: []EventKind{
			EventDecisionNeeded,
			EventCompleted,
			EventFailed,
			EventWatchdogAlert,
		},
	}
}

func LoadNotifyConfig(path string) NotifyConfig {
	if path == "" {
		path = DefaultNotifyConfigPath()
	}
	data, err := os.ReadFile(path)
	if err == nil {
		var cfg NotifyConfig
		if json.Unmarshal(data, &cfg) == nil {
			if cfg.FeishuBin == "" {
				cfg.FeishuBin = defaultNotifyConfig().FeishuBin
			}
			if len(cfg.NotifyOn) == 0 {
				cfg.NotifyOn = defaultNotifyConfig().NotifyOn
			}
			return cfg
		}
	}
	cfg := defaultNotifyConfig()
	_ = SaveNotifyConfig(path, cfg)
	return cfg
}

func SaveNotifyConfig(path string, cfg NotifyConfig) error {
	if path == "" {
		path = DefaultNotifyConfigPath()
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c NotifyConfig) shouldNotify(kind EventKind) bool {
	for _, k := range c.NotifyOn {
		if k == kind {
			return true
		}
	}
	return false
}

// NotifyEvent dispatches external notifications (macOS + Feishu Bot DM) in parallel
// with a bounded timeout so short-lived CLI calls (`rex-hub sa report`) never drop deliveries.
func (r *Runtime) NotifyEvent(ev BusEvent, w WorkerTask) NotifyResult {
	cfg := LoadNotifyConfig(DefaultNotifyConfigPath())
	if !cfg.shouldNotify(ev.Kind) {
		return NotifyResult{MacOS: "skipped", Feishu: "skipped"}
	}
	return dispatchExternalNotifications(cfg, ev, w)
}

// TestNotifications sends a synthetic test notification to all enabled channels.
// kind may be "completed", "decision_needed", "failed", "watchdog_alert", or "all".
func (r *Runtime) TestNotifications(kind string) NotifyResult {
	cfg := LoadNotifyConfig(DefaultNotifyConfigPath())
	samples := map[EventKind]struct {
		codename string
		role     string
		agent    string
		project  string
		stage    string
		summary  string
	}{
		EventDecisionNeeded: {
			codename: "SCOUT-02",
			role:     "调研助手",
			agent:    "grok",
			project:  "官网改版",
			stage:    "调研取证",
			summary:  "首屏整理出两个方向，你看看选哪个更合适：\n- **方案 A（推荐）**：清爽留白风格，打开速度最快\n- **方案 B**：带动态背景，视觉更抓人，但手机上会稍微费电\n\n定下来我这边马上往下做。",
		},
		EventCompleted: {
			codename: "FORGE-03",
			role:     "开发助手",
			agent:    "codex",
			project:  "rex-hub",
			stage:    "验证收尾",
			summary:  "派发弹窗的鼠标点击已经改好了，也顺手测了一遍没发现问题，新版已经直接替上去了。",
		},
		EventFailed: {
			codename: "CRITIC-04",
			role:     "测试助手",
			agent:    "agy",
			project:  "支付重构",
			stage:    "执行交付",
			summary:  "跑支付回调测试时卡住了，电脑里没配 `STRIPE_WEBHOOK_SECRET` 这把密钥，我先停在这里等你补一下。",
		},
		EventWatchdogAlert: {
			codename: "FORGE-05",
			role:     "开发助手",
			agent:    "codex",
			project:  "Super-Agent",
			stage:    "执行交付",
			summary:  "干活的窗口刚才突然自己退出了，任务还没做完。要不要重新开一个接着干？",
		},
	}

	if kind == "all" {
		order := []EventKind{EventDecisionNeeded, EventCompleted, EventFailed, EventWatchdogAlert}
		var last NotifyResult
		for _, k := range order {
			s := samples[k]
			ev := BusEvent{ID: newID("ev"), Time: time.Now(), WorkerID: "wk-test", Codename: s.codename, Kind: k, Summary: s.summary}
			w := WorkerTask{Codename: s.codename, Role: s.role, Agent: s.agent, Project: s.project, Stage: s.stage}
			// For "all" preview, avoid 4 consecutive macOS banners; only send Feishu cards + 1 macOS banner on the last
			subCfg := cfg
			if k != EventWatchdogAlert {
				subCfg.MacOSEnabled = false
			}
			last = dispatchExternalNotifications(subCfg, ev, w)
			time.Sleep(350 * time.Millisecond)
		}
		return last
	}

	ek := EventKind(kind)
	s, ok := samples[ek]
	if !ok {
		ek = EventCompleted
		s = samples[ek]
	}
	ev := BusEvent{
		ID:       newID("ev"),
		Time:     time.Now(),
		WorkerID: "wk-test",
		Codename: s.codename,
		Kind:     ek,
		Summary:  s.summary,
	}
	w := WorkerTask{
		Codename: s.codename,
		Role:     s.role,
		Agent:    s.agent,
		Project:  s.project,
		Stage:    s.stage,
	}
	return dispatchExternalNotifications(cfg, ev, w)
}

func dispatchExternalNotifications(cfg NotifyConfig, ev BusEvent, w WorkerTask) NotifyResult {
	title := "有条新进展"
	sound := "Glass"
	switch ev.Kind {
	case EventDecisionNeeded:
		title = "有件事等你定一下"
		sound = "Submarine"
	case EventCompleted:
		title = "这件事办完了"
		sound = "Glass"
	case EventFailed:
		title = "这边卡住了，得看一眼"
		sound = "Basso"
	case EventWatchdogAlert:
		title = "干活的窗口自己退出了"
		sound = "Basso"
	}

	proj := strings.TrimSpace(w.Project)
	if proj == "" {
		proj = "手头任务"
	}
	role := strings.TrimSpace(w.Role)
	if role == "" {
		role = "助手"
	}
	subtitle := fmt.Sprintf("%s · %s", proj, role)
	body := strings.TrimSpace(ev.Summary)
	if body == "" {
		body = "方便的时候回 Rex 看一眼就行。"
	}

	res := NotifyResult{MacOS: "disabled", Feishu: "disabled"}
	var wg sync.WaitGroup
	var mu sync.Mutex

	if cfg.MacOSEnabled {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			err := sendMacOSNotification(ctx, title, subtitle, body, sound)
			mu.Lock()
			if err != nil {
				res.MacOS = "error: " + err.Error()
			} else {
				res.MacOS = "ok"
			}
			mu.Unlock()
		}()
	}

	if cfg.FeishuEnabled && strings.TrimSpace(cfg.FeishuUserID) != "" && strings.TrimSpace(cfg.FeishuBin) != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cardJSON := buildFeishuCardJSON(ev, w, body)
			err := sendFeishuBotCard(ctx, cfg.FeishuBin, cfg.FeishuUserID, cardJSON)
			mu.Lock()
			if err != nil {
				res.Feishu = "error: " + err.Error()
			} else {
				res.Feishu = "ok"
			}
			mu.Unlock()
		}()
	}

	wg.Wait()
	return res
}

func buildFeishuCardJSON(ev BusEvent, w WorkerTask, body string) string {
	template := "blue"
	headerTitle := "给你同步下进展"
	footerTip := "回 Rex 看一眼就能看到完整过程"

	switch ev.Kind {
	case EventDecisionNeeded:
		template = "orange"
		headerTitle = "有件事等你定一下"
		footerTip = "回 Rex 直接跟总控说你的选择，我这边马上接着办"
	case EventCompleted:
		template = "green"
		headerTitle = "这件事办完了"
		footerTip = "不用再改的话，回中控室按 x 关掉它省点内存就行"
	case EventFailed:
		template = "red"
		headerTitle = "这边卡住了，得看一眼"
		footerTip = "回中控室按回车就能直接切过去看现场"
	case EventWatchdogAlert:
		template = "carmine"
		headerTitle = "干活的窗口自己退出了"
		footerTip = "回中控室按 n 可以重新开一个接着干"
	}

	project := strings.TrimSpace(w.Project)
	if project == "" {
		project = "手头任务"
	}
	role := strings.TrimSpace(w.Role)
	if role == "" {
		role = "助手"
	}
	ts := ev.Time
	if ts.IsZero() {
		ts = time.Now()
	}
	timeStr := ts.Format("15:04")

	card := map[string]any{
		"config": map[string]any{
			"wide_screen_mode": true,
			"enable_forward":   true,
		},
		"header": map[string]any{
			"template": template,
			"title": map[string]any{
				"tag":     "plain_text",
				"content": headerTitle,
			},
			"subtitle": map[string]any{
				"tag":     "plain_text",
				"content": fmt.Sprintf("%s · %s", project, role),
			},
		},
		"elements": []any{
			map[string]any{
				"tag": "div",
				"text": map[string]any{
					"tag":     "lark_md",
					"content": body,
				},
			},
			map[string]any{"tag": "hr"},
			map[string]any{
				"tag": "note",
				"elements": []any{
					map[string]any{
						"tag":     "plain_text",
						"content": fmt.Sprintf("%s · %s", footerTip, timeStr),
					},
				},
			},
		},
	}

	raw, _ := json.Marshal(card)
	return string(raw)
}

func escapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func sendMacOSNotification(ctx context.Context, title, subtitle, body, sound string) error {
	script := fmt.Sprintf(`display notification "%s" with title "%s" subtitle "%s" sound name "%s"`,
		escapeAppleScript(body), escapeAppleScript(title), escapeAppleScript(subtitle), escapeAppleScript(sound))
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func sendFeishuBotCard(ctx context.Context, larkBin, userID, cardJSON string) error {
	cmd := exec.CommandContext(ctx, larkBin, "im", "+messages-send",
		"--as", "bot",
		"--user-id", userID,
		"--msg-type", "interactive",
		"--content", cardJSON,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
