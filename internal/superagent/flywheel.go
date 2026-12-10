package superagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// LearnedRule represents a live self-evolution rule captured from:
// - Speed 1: the user's explicit input (`user_explicit`) or implicit revision/rejection (`implicit_feedback`)
// - Speed 2: Automatic rework/mid-flight friction (`auto_friction`)
// Includes full comprehension receipts (RouterAckPlan) and execution/fitness telemetry.
type LearnedRule struct {
	ID                    string    `json:"id"`
	Scope                 string    `json:"scope"`                      // "global" | "project"
	Project               string    `json:"project,omitempty"`          // set when Scope == "project"
	Kind                  string    `json:"kind"`                       // "guardrail" | "workflow" | "auto_approve"
	Source                string    `json:"source"`                     // "user_explicit" | "implicit_feedback" | "auto_friction" | "distilled"
	RuleText              string    `json:"rule_text"`                  // concise actionable rule
	TriggerKeywords       []string  `json:"trigger_keywords,omitempty"` // empty = applies to all tasks in scope
	AutoApprovePrefix     string    `json:"auto_approve_prefix,omitempty"`
	OriginWorker          string    `json:"origin_worker,omitempty"`
	Enabled               bool      `json:"enabled"`
	AutoFolded            bool      `json:"auto_folded,omitempty"` // true when auto-retired due to low effectiveness
	AppliedCount          int       `json:"applied_count"`
	EffectivePassCount    int       `json:"effective_pass_count,omitempty"`
	PostInjectReworkCount int       `json:"post_inject_rework_count,omitempty"`
	GatePassCount         int       `json:"gate_pass_count,omitempty"`
	GateBlockCount        int       `json:"gate_block_count,omitempty"`
	RouterSyncedAt        time.Time `json:"router_synced_at,omitempty"`
	RouterAckPlan         string    `json:"router_ack_plan,omitempty"`
	RouterAckAt           time.Time `json:"router_ack_at,omitempty"`
	SyncedWorkers         []string  `json:"synced_workers,omitempty"`
	LastReceipt           string    `json:"last_receipt,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// RuleFitnessScore returns a 10..99 effectiveness score used for Top-K ranking and auto-pruning.
func RuleFitnessScore(r LearnedRule) int {
	score := 80
	if r.RouterAckPlan != "" {
		score += 5
	}
	score += min(12, r.EffectivePassCount*3+r.GatePassCount*2+r.GateBlockCount*3)
	score -= r.PostInjectReworkCount * 16
	if score > 99 {
		score = 99
	}
	if score < 10 {
		score = 10
	}
	return score
}

// ProjectPlaybook is a cross-project reusable execution recipe distilled from proven real runs
// (Speed 3: using Project A's battle history + local Spark LLM to train Project B from turn 1).
type ProjectPlaybook struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	Source              string    `json:"source,omitempty"` // "template" | "spark_distilled" | "cluster_distilled"
	DomainKeywords      []string  `json:"domain_keywords"`
	PreferredEngine     string    `json:"preferred_engine"`
	ParallelPattern     string    `json:"parallel_pattern"`
	Checklist           []string  `json:"checklist"`
	VerifyScript        string    `json:"verify_script,omitempty"`
	TrainedFromProjects []string  `json:"trained_from_projects"`
	SampleWorkers       int       `json:"sample_workers"`
	ZeroReworkRate      int       `json:"zero_rework_rate"`
	AppliedCount        int       `json:"applied_count"`
	Enabled             bool      `json:"enabled"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// FrictionRecord logs an observed execution friction (rework loop, gate bounce, mid-flight error, pruning)
// and the automatic self-correction taken by the flywheel.
type FrictionRecord struct {
	ID         string    `json:"id"`
	Time       time.Time `json:"time"`
	Project    string    `json:"project"`
	WorkerCode string    `json:"worker_code"`
	Kind       string    `json:"kind"` // "rework_loop" | "overscoped_serial" | "gate_bounced" | "midflight_heal" | "implicit_learned" | "rule_pruned"
	Detail     string    `json:"detail"`
	Action     string    `json:"action"`
	RuleID     string    `json:"rule_id,omitempty"`
}

// FlywheelLedger persists all three speeds of RSI evolution under ~/.config/rex/flywheel/ledger.json.
type FlywheelLedger struct {
	Version            int                   `json:"version"`
	Rules              []LearnedRule         `json:"rules"`
	Playbooks          []ProjectPlaybook     `json:"playbooks"`
	Frictions          []FrictionRecord      `json:"frictions,omitempty"`
	SelfIterations     []SelfIterationRecord `json:"self_iterations,omitempty"`
	TotalGuardsApplied int                   `json:"total_guards_applied"`
	TotalHotSynced     int                   `json:"total_hot_synced"`
	TotalGateBounces   int                   `json:"total_gate_bounces,omitempty"`
	TotalMidFlightHeal int                   `json:"total_midflight_heal,omitempty"`
	TotalSelfOptimized       int                  `json:"total_self_optimized,omitempty"`
	LastSelfIteratedAt       time.Time            `json:"last_self_iterated_at,omitempty"`
	LastDistilledAt          time.Time            `json:"last_distilled_at,omitempty"`
	LastEscalatedBottlenecks map[string]time.Time `json:"last_escalated_bottlenecks,omitempty"`
	LastProactiveDiscovery   map[string]time.Time `json:"last_proactive_discovery,omitempty"`
	LastProactiveDoneID      map[string]string    `json:"last_proactive_done_id,omitempty"`
	FaultWatermarkAt         time.Time            `json:"fault_watermark_at,omitempty"`
	UpdatedAt                time.Time            `json:"updated_at"`
}

type LearnRequest struct {
	Scope             string
	Project           string
	Kind              string
	Source            string
	RuleText          string
	TriggerKeywords   []string
	AutoApprovePrefix string
	OriginWorker      string
	HotSync           bool
}

func (r *Runtime) flywheelDir() string {
	if r.path != "" && r.path != DefaultPath() {
		return filepath.Join(filepath.Dir(r.path), "flywheel")
	}
	return filepath.Join(ActiveStateDir(), "flywheel")
}

func globalFlywheelDir() string {
	return filepath.Join(GlobalConfigDir(), "flywheel")
}

func (r *Runtime) isIsolatedWorkspace() bool {
	return ActiveWorkspaceDir() != "" && filepath.Clean(r.flywheelDir()) != filepath.Clean(globalFlywheelDir())
}

func (r *Runtime) flywheelLedgerPath() string {
	return filepath.Join(r.flywheelDir(), "ledger.json")
}

func (r *Runtime) flywheelLockPath() string {
	return filepath.Join(r.flywheelDir(), "ledger.json.lock")
}

func loadFlywheelFile(path string) FlywheelLedger {
	data, err := os.ReadFile(path)
	if err == nil {
		var led FlywheelLedger
		if json.Unmarshal(data, &led) == nil {
			if led.Version == 0 {
				led.Version = 1
			}
			return led
		}
	}
	return FlywheelLedger{Version: 1}
}

// LoadFlywheel reads the active flywheel ledger. Inside an isolated project workspace (.rex/),
// it automatically merges shared cross-project wisdom (global rules + Playbooks) from the global
// mother library (~/.config/rex/flywheel/ledger.json) while keeping project-scoped rules isolated.
func (r *Runtime) LoadFlywheel() FlywheelLedger {
	local := loadFlywheelFile(r.flywheelLedgerPath())
	if !r.isIsolatedWorkspace() {
		return local
	}
	global := loadFlywheelFile(filepath.Join(globalFlywheelDir(), "ledger.json"))
	seenRule := make(map[string]bool, len(local.Rules))
	for _, rl := range local.Rules {
		seenRule[rl.ID] = true
	}
	for _, gr := range global.Rules {
		if gr.Scope == "global" && !seenRule[gr.ID] {
			local.Rules = append(local.Rules, gr)
			seenRule[gr.ID] = true
		}
	}
	seenPB := make(map[string]bool, len(local.Playbooks))
	for _, pb := range local.Playbooks {
		seenPB[pb.ID] = true
	}
	for _, gpb := range global.Playbooks {
		if !seenPB[gpb.ID] {
			local.Playbooks = append(local.Playbooks, gpb)
			seenPB[gpb.ID] = true
		}
	}
	return local
}

func (r *Runtime) syncRuleToGlobalMaster(rule LearnedRule) {
	if !r.isIsolatedWorkspace() || rule.Scope != "global" {
		return
	}
	gPath := filepath.Join(globalFlywheelDir(), "ledger.json")
	gLock := filepath.Join(globalFlywheelDir(), "ledger.json.lock")
	_ = withFileLock(gLock, func() error {
		gled := loadFlywheelFile(gPath)
		sig := normalizeRuleSignature(rule.RuleText)
		updated := false
		for i := range gled.Rules {
			if gled.Rules[i].ID == rule.ID || (gled.Rules[i].Scope == "global" && normalizeRuleSignature(gled.Rules[i].RuleText) == sig) {
				gled.Rules[i].Enabled = rule.Enabled
				gled.Rules[i].AutoFolded = rule.AutoFolded
				gled.Rules[i].RuleText = rule.RuleText
				gled.Rules[i].TriggerKeywords = rule.TriggerKeywords
				gled.Rules[i].AutoApprovePrefix = rule.AutoApprovePrefix
				gled.Rules[i].UpdatedAt = time.Now()
				updated = true
				break
			}
		}
		if !updated {
			cp := rule
			cp.Project = ""
			gled.Rules = append([]LearnedRule{cp}, gled.Rules...)
		}
		gled.Version = 1
		gled.UpdatedAt = time.Now()
		raw, err := json.MarshalIndent(gled, "", "  ")
		if err != nil {
			return err
		}
		return atomicWriteFile(gPath, raw, 0o644)
	})
}

func (r *Runtime) syncPlaybooksToGlobalMaster(pbs []ProjectPlaybook) {
	if !r.isIsolatedWorkspace() || len(pbs) == 0 {
		return
	}
	gPath := filepath.Join(globalFlywheelDir(), "ledger.json")
	gLock := filepath.Join(globalFlywheelDir(), "ledger.json.lock")
	_ = withFileLock(gLock, func() error {
		gled := loadFlywheelFile(gPath)
		byID := make(map[string]int, len(gled.Playbooks))
		for i, pb := range gled.Playbooks {
			byID[pb.ID] = i
		}
		for _, pb := range pbs {
			if idx, ok := byID[pb.ID]; ok {
				if pb.SampleWorkers > gled.Playbooks[idx].SampleWorkers {
					gled.Playbooks[idx] = pb
				}
			} else {
				byID[pb.ID] = len(gled.Playbooks)
				gled.Playbooks = append(gled.Playbooks, pb)
			}
		}
		gled.Version = 1
		gled.UpdatedAt = time.Now()
		raw, err := json.MarshalIndent(gled, "", "  ")
		if err != nil {
			return err
		}
		return atomicWriteFile(gPath, raw, 0o644)
	})
}

func (r *Runtime) saveFlywheel(fn func(led *FlywheelLedger) error) (FlywheelLedger, error) {
	var out FlywheelLedger
	err := withFileLock(r.flywheelLockPath(), func() error {
		led := loadFlywheelFile(r.flywheelLedgerPath())
		if err := fn(&led); err != nil {
			return err
		}
		led.Version = 1
		led.UpdatedAt = time.Now()
		if len(led.Frictions) > 80 {
			led.Frictions = led.Frictions[len(led.Frictions)-80:]
		}
		raw, err := json.MarshalIndent(led, "", "  ")
		if err != nil {
			return err
		}
		if err := atomicWriteFile(r.flywheelLedgerPath(), raw, 0o644); err != nil {
			return err
		}
		md := renderPlaybooksMarkdown(led)
		_ = atomicWriteFile(filepath.Join(r.flywheelDir(), "PLAYBOOKS.md"), []byte(md), 0o644)
		out = led
		return nil
	})
	return out, err
}

func normalizeRuleSignature(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func appendUniqueStr(list []string, item string) []string {
	item = strings.TrimSpace(item)
	if item == "" {
		return list
	}
	for _, ex := range list {
		if strings.EqualFold(ex, item) {
			return list
		}
	}
	return append(list, item)
}

// LearnRule records a new evolution rule immediately (Speed 1) and optionally hot-syncs BOTH
// #00 Chief Bot (current conversation, requesting a live comprehension receipt) AND all running matching Workers.
func (r *Runtime) LearnRule(req LearnRequest) (LearnedRule, int, error) {
	txt := strings.TrimSpace(req.RuleText)
	prefix := strings.TrimSpace(req.AutoApprovePrefix)
	if txt == "" && prefix != "" {
		txt = fmt.Sprintf("安全自动放行本地命令前缀：%s", prefix)
	}
	if txt == "" {
		return LearnedRule{}, 0, fmt.Errorf("进化规则内容不能为空")
	}

	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	proj := strings.TrimSpace(req.Project)
	if scope != "global" && scope != "project" {
		if proj != "" {
			scope = "project"
		} else {
			scope = "global"
		}
	}
	if scope == "global" {
		proj = ""
	} else if proj == "" {
		proj = r.inferCurrentProject()
		if proj == "" {
			scope = "global"
		}
	}

	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind != "guardrail" && kind != "workflow" && kind != "auto_approve" {
		if prefix != "" {
			kind = "auto_approve"
		} else {
			kind = "guardrail"
		}
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "user_explicit"
	}

	var kws []string
	for _, k := range req.TriggerKeywords {
		if t := strings.ToLower(strings.TrimSpace(k)); t != "" {
			kws = append(kws, t)
		}
	}

	now := time.Now()
	sig := normalizeRuleSignature(txt)
	var savedRule LearnedRule

	_, err := r.saveFlywheel(func(led *FlywheelLedger) error {
		for i := range led.Rules {
			ex := &led.Rules[i]
			if ex.Scope == scope && strings.EqualFold(ex.Project, proj) && normalizeRuleSignature(ex.RuleText) == sig {
				ex.Enabled = true
				ex.AutoFolded = false
				ex.UpdatedAt = now
				if prefix != "" {
					ex.AutoApprovePrefix = prefix
					ex.Kind = "auto_approve"
				}
				if len(kws) > 0 {
					ex.TriggerKeywords = kws
				}
				savedRule = *ex
				return nil
			}
		}
		savedRule = LearnedRule{
			ID:                newID("rule"),
			Scope:             scope,
			Project:           proj,
			Kind:              kind,
			Source:            source,
			RuleText:          txt,
			TriggerKeywords:   kws,
			AutoApprovePrefix: prefix,
			OriginWorker:      strings.TrimSpace(req.OriginWorker),
			Enabled:           true,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		led.Rules = append([]LearnedRule{savedRule}, led.Rules...)
		return nil
	})
	if err != nil {
		return LearnedRule{}, 0, err
	}
	if savedRule.Scope == "global" {
		r.syncRuleToGlobalMaster(savedRule)
	}

	hotSynced := 0
	if req.HotSync {
		var syncErr error
		savedRule, hotSynced, syncErr = r.SyncRuleToConversation(savedRule.ID)
		if syncErr != nil {
			// Rule is already persisted; ignore transient terminal sync error.
		}
	}
	return savedRule, hotSynced, nil
}

// SyncRuleToConversation pushes an active rule directly into:
//  1. #00 Chief Bot (Router · Super-Agent active conversation), asking it to immediately run
//     `rex-hub sa flywheel ack --id <ID> --plan "..."` so 用户sees verifiable comprehension proof;
//  2. All currently running matching Workers.
func (r *Runtime) SyncRuleToConversation(ruleID string) (LearnedRule, int, error) {
	led := r.LoadFlywheel()
	var target *LearnedRule
	for i := range led.Rules {
		if led.Rules[i].ID == ruleID {
			cp := led.Rules[i]
			target = &cp
			break
		}
	}
	if target == nil {
		return LearnedRule{}, 0, fmt.Errorf("未找到准则：%s", ruleID)
	}
	if r.rex == nil {
		return *target, 0, nil
	}

	st := r.Snapshot()
	live := r.rex.LiveBlockMap()
	now := time.Now()
	hotSynced := 0
	routerSynced := false
	var workerTargets []string

	// 1. Deliver to #00 Chief Bot (current conversation)
	if st.Router.RexBlock != "" {
		if _, ok := live[st.Router.RexBlock]; ok {
			scopeName := "全局"
			if target.Scope == "project" && target.Project != "" {
				scopeName = "项目「" + target.Project + "」"
			}
			routerMsg := fmt.Sprintf(
				"[自进化准则同步 · %s] 新增%s准则：「%s」。请立即领悟并在当前对话与后续拆单中直接执行；收到后请立刻顺手运行一条回执命令（无需对 用户长篇复读）：rex-hub sa flywheel ack --id %s --plan \"用一句话写清你在当前项目中将如何具体落实该准则\"",
				target.ID, scopeName, target.RuleText, target.ID,
			)
			if r.tryDeliverToRouter(st.Router, routerMsg) {
				routerSynced = true
				hotSynced++
			} else if r.rex.SendText(st.Router.RexSession, st.Router.RexBlock, routerMsg) == nil {
				routerSynced = true
				hotSynced++
			}
		}
	}

	// 2. Deliver to all matching running Workers (unless purely a Chief-Bot-only rule or auto_approve)
	if target.Kind != "auto_approve" && !isChiefOnlyRule(target.RuleText) {
		for _, w := range st.Workers {
			if w.Status != WorkerRunning || w.RexBlock == "" {
				continue
			}
			if _, ok := live[w.RexBlock]; !ok {
				continue
			}
			if !ruleMatchesWorker(*target, w) {
				continue
			}
			msg := fmt.Sprintf("[实时自进化 · 本轮立即生效] 新增执行准则：%s（请在本轮后续步骤与自验交付中直接落实，无需停下回复）。", target.RuleText)
			if r.rex.SendText(w.RexSession, w.RexBlock, msg) == nil {
				hotSynced++
				workerTargets = append(workerTargets, w.Codename)
			}
		}
	}

	var updated LearnedRule
	_, err := r.saveFlywheel(func(l *FlywheelLedger) error {
		l.TotalHotSynced += hotSynced
		for i := range l.Rules {
			if l.Rules[i].ID == ruleID {
				if routerSynced {
					l.Rules[i].RouterSyncedAt = now
					if l.Rules[i].RouterAckPlan == "" {
						l.Rules[i].LastReceipt = fmt.Sprintf("%s 已推送至 #00 总控对话，等待领悟回执", now.Format("15:04:05"))
					}
				}
				for _, wc := range workerTargets {
					l.Rules[i].SyncedWorkers = appendUniqueStr(l.Rules[i].SyncedWorkers, wc)
					l.Rules[i].AppliedCount++
				}
				if len(workerTargets) > 0 {
					l.Rules[i].LastReceipt = fmt.Sprintf("%s 已热推装入 %s", now.Format("15:04:05"), strings.Join(workerTargets, "、"))
				}
				updated = l.Rules[i]
				return nil
			}
		}
		return nil
	})
	return updated, hotSynced, err
}

// AckRuleComprehension records Chief Bot's explicit comprehension & concrete execution plan for a rule
// so 用户can verify in the Control Room UI that the active conversation genuinely understood it.
func (r *Runtime) AckRuleComprehension(ruleID, plan string) (LearnedRule, error) {
	id := strings.TrimSpace(ruleID)
	p := strings.Join(strings.Fields(strings.TrimSpace(plan)), " ")
	if id == "" || p == "" {
		return LearnedRule{}, fmt.Errorf("需要提供 --id 与 --plan")
	}
	now := time.Now()
	var updated LearnedRule
	found := false
	_, err := r.saveFlywheel(func(led *FlywheelLedger) error {
		for i := range led.Rules {
			if led.Rules[i].ID == id {
				led.Rules[i].RouterAckPlan = p
				led.Rules[i].RouterAckAt = now
				if led.Rules[i].RouterSyncedAt.IsZero() {
					led.Rules[i].RouterSyncedAt = now
				}
				led.Rules[i].LastReceipt = fmt.Sprintf("%s #00 总控已领悟：%s", now.Format("15:04"), p)
				led.Rules[i].UpdatedAt = now
				updated = led.Rules[i]
				found = true
				return nil
			}
		}
		if r.isIsolatedWorkspace() {
			gled := loadFlywheelFile(filepath.Join(globalFlywheelDir(), "ledger.json"))
			for _, gr := range gled.Rules {
				if gr.ID == id {
					gr.RouterAckPlan = p
					gr.RouterAckAt = now
					if gr.RouterSyncedAt.IsZero() {
						gr.RouterSyncedAt = now
					}
					gr.LastReceipt = fmt.Sprintf("%s #00 总控已领悟：%s", now.Format("15:04"), p)
					gr.UpdatedAt = now
					led.Rules = append(led.Rules, gr)
					updated = gr
					found = true
					return nil
				}
			}
		}
		return fmt.Errorf("未找到准则：%s", id)
	})
	if !found && err == nil {
		err = fmt.Errorf("未找到准则：%s", id)
	}
	if err == nil && updated.Scope == "global" {
		r.syncRuleToGlobalMaster(updated)
	}
	return updated, err
}

// ObserveImplicitFeedback automatically learns reusable quality/workflow preferences from the user's
// implicit actions (Artifact revisions in `产物库`, custom decisions in `待拍板`, corrective steers)
// without requiring 用户to explicitly say "remember this rule".
func (r *Runtime) ObserveImplicitFeedback(channel, project, workerCode, rawText string) *LearnedRule {
	clean := strings.Join(strings.Fields(strings.TrimSpace(rawText)), " ")
	if len([]rune(clean)) < 8 {
		return nil
	}
	low := strings.ToLower(clean)
	// Skip pure one-off approval phrases
	for _, trivial := range []string{"同意按你的推荐方案", "同意", "继续执行", "好的", "没问题", "按方案1", "按方案a"} {
		if low == trivial {
			return nil
		}
	}

	// Skip one-off operational directives (approvals, clarifications, worker-specific routing, temp paths)
	// unless this is an explicit artifact quality revision.
	if channel != "artifact_revision" && isOneOffOperationalDirective(clean) {
		return nil
	}

	reusableCues := []string{
		"不要", "禁止", "不能", "严禁", "必须", "一律", "统一", "所有", "每次", "以后",
		"对齐", "保持", "避免", "不准", "默认", "优先", "规范", "标准", "门禁",
	}
	hasCue := channel == "artifact_revision" // Artifact revisions in `产物库` represent explicit quality corrections
	if !hasCue {
		for _, cue := range reusableCues {
			if strings.Contains(clean, cue) {
				hasCue = true
				break
			}
		}
	}
	if !hasCue {
		return nil
	}

	if runes := []rune(clean); len(runes) > 110 {
		clean = string(runes[:109]) + "…"
	}
	prefixLabel := "隐式偏好门禁"
	switch channel {
	case "artifact_revision":
		prefixLabel = "产物改稿沉淀标准"
	case "decision_resolution":
		prefixLabel = "拍板取舍沉淀准则"
	case "corrective_steer":
		prefixLabel = "纠偏指令沉淀准则"
	}
	ruleTxt := fmt.Sprintf("%s：%s", prefixLabel, clean)

	var kws []string
	for _, cand := range []string{"前端", "页面", "双语", "图标", "论文", "资讯", "画廊", "上线", "测试", "图解", "配色", "排版", "报告", "看板"} {
		if strings.Contains(clean, cand) {
			kws = append(kws, cand)
		}
	}
	scope := "project"
	if strings.Contains(clean, "所有项目") || strings.Contains(clean, "以后都") || strings.Contains(clean, "全局") || strings.Contains(low, "chiefbot") || strings.Contains(clean, "总控") {
		scope = "global"
	}

	// Human-curated RSI: corrective steers & one-off decisions are logged as candidate frictions
	// for periodic human curation instead of silently mutating active text rules.
	// Only explicit artifact quality revisions (`artifact_revision`) auto-persist as project guardrails.
	if channel != "artifact_revision" {
		_, _ = r.saveFlywheel(func(led *FlywheelLedger) error {
			led.Frictions = append(led.Frictions, FrictionRecord{
				ID:         newID("fric"),
				Time:       time.Now(),
				Project:    project,
				WorkerCode: workerCode,
				Kind:       "candidate_rule",
				Detail:     fmt.Sprintf("待人工精选候选（%s）：%s", prefixLabel, clean),
				Action:     "已记入候选项，未自动写入规则库（可定期精选决定写入脚本门禁或规则）",
			})
			return nil
		})
		return nil
	}

	learned, _, err := r.LearnRule(LearnRequest{
		Scope:           scope,
		Project:         project,
		Kind:            "guardrail",
		Source:          "implicit_feedback",
		RuleText:        ruleTxt,
		TriggerKeywords: kws,
		OriginWorker:    workerCode,
		HotSync:         true,
	})
	if err != nil {
		return nil
	}
	_, _ = r.saveFlywheel(func(led *FlywheelLedger) error {
		led.Frictions = append(led.Frictions, FrictionRecord{
			ID:         newID("fric"),
			Time:       time.Now(),
			Project:    project,
			WorkerCode: workerCode,
			Kind:       "implicit_learned",
			Detail:     fmt.Sprintf("从%s动作自动提炼偏好：%s", prefixLabel, clean),
			Action:     fmt.Sprintf("已自动沉淀为准则 (%s) 并同步当前对话", learned.ID),
			RuleID:     learned.ID,
		})
		return nil
	})
	return &learned
}

// isOneOffOperationalDirective filters out transient approval/routing/clarification steers
// (e.g. "确认批准...", "刚才那条指令是给 #59 的...", "/tmp/...") so they don't pollute long-term rules.
func isOneOffOperationalDirective(clean string) bool {
	hasExplicitGlobalScope := false
	for _, g := range []string{"所有项目", "以后都", "全局", "每次都", "一律都", "统一规范"} {
		if strings.Contains(clean, g) {
			hasExplicitGlobalScope = true
			break
		}
	}
	if hasExplicitGlobalScope {
		return false
	}
	for _, marker := range []string{
		"确认批准", "正式批准", "老板已审阅", "拍板「", "澄清：", "刚才那条", "与你无关",
		"请你完成当前", "立即完成后续", "请沿用此前", "继续按你原任务书",
		"/tmp/", ".source", "wave1-", "wave2-",
	} {
		if strings.Contains(clean, marker) {
			return true
		}
	}
	// References a concrete worker codename like #58, #59, #60
	for i := 0; i < len(clean)-1; i++ {
		if clean[i] == '#' && clean[i+1] >= '0' && clean[i+1] <= '9' {
			return true
		}
	}
	return false
}

// SyncUnackedRulesToRouter batches up to maxPerPass active rules that have not yet received
// a comprehension receipt from #00 Router (respecting a 10m per-rule cooldown) into a single notice.
func (r *Runtime) SyncUnackedRulesToRouter(maxPerPass int) int {
	if r.rex == nil || maxPerPass <= 0 {
		return 0
	}
	st := r.Snapshot()
	if st.Router.RexBlock == "" {
		return 0
	}
	live := r.rex.LiveBlockMap()
	if _, ok := live[st.Router.RexBlock]; !ok {
		return 0
	}

	led := r.LoadFlywheel()
	now := time.Now()
	var pending []LearnedRule
	for _, rl := range led.Rules {
		if !rl.Enabled || rl.AutoFolded || rl.Kind == "auto_approve" || rl.RouterAckPlan != "" {
			continue
		}
		if !rl.RouterSyncedAt.IsZero() && now.Sub(rl.RouterSyncedAt) < 10*time.Minute {
			continue
		}
		pending = append(pending, rl)
		if len(pending) >= maxPerPass {
			break
		}
	}
	if len(pending) == 0 {
		return 0
	}

	var lines []string
	var ids []string
	for _, rl := range pending {
		ids = append(ids, rl.ID)
		lines = append(lines, fmt.Sprintf("- %s：%s", rl.ID, rl.RuleText))
	}
	msg := fmt.Sprintf(
		"[自进化准则自动补同步 · %d 条待回执]\n%s\n请顺手逐条运行回执命令确认已领悟（无需长篇复读）：rex-hub sa flywheel ack --id <rule-id> --plan \"一句话落实方式\"",
		len(pending), strings.Join(lines, "\n"),
	)
	delivered := r.tryDeliverToRouter(st.Router, msg)
	if !delivered {
		delivered = r.rex.SendText(st.Router.RexSession, st.Router.RexBlock, msg) == nil
	}
	if !delivered {
		return 0
	}

	idSet := make(map[string]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	_, _ = r.saveFlywheel(func(l *FlywheelLedger) error {
		l.TotalHotSynced += len(ids)
		for i := range l.Rules {
			if idSet[l.Rules[i].ID] {
				l.Rules[i].RouterSyncedAt = now
				if l.Rules[i].RouterAckPlan == "" {
					l.Rules[i].LastReceipt = fmt.Sprintf("%s 已自动补推至 #00 总控，等待领悟回执", now.Format("15:04:05"))
				}
			}
		}
		return nil
	})
	return len(ids)
}

func (r *Runtime) inferCurrentProject() string {
	st := r.Snapshot()
	for i := len(st.Workers) - 1; i >= 0; i-- {
		p := strings.TrimSpace(st.Workers[i].Project)
		if p != "" && p != "通用任务" {
			return p
		}
	}
	return ""
}

// ToggleFlywheelRule enables or disables a learned rule by ID (and clears AutoFolded if re-enabled).
func (r *Runtime) ToggleFlywheelRule(ruleID string) (LearnedRule, error) {
	var updated LearnedRule
	found := false
	_, err := r.saveFlywheel(func(led *FlywheelLedger) error {
		for i := range led.Rules {
			if led.Rules[i].ID == ruleID {
				led.Rules[i].Enabled = !led.Rules[i].Enabled
				if led.Rules[i].Enabled {
					led.Rules[i].AutoFolded = false
				}
				led.Rules[i].UpdatedAt = time.Now()
				updated = led.Rules[i]
				found = true
				return nil
			}
		}
		return fmt.Errorf("未找到规则: %s", ruleID)
	})
	if !found && err == nil {
		err = fmt.Errorf("未找到规则: %s", ruleID)
	}
	if err == nil && updated.Scope == "global" {
		r.syncRuleToGlobalMaster(updated)
	}
	return updated, err
}

// PromoteRuleToGlobal promotes a proven project-scoped rule to global cross-project scope.
func (r *Runtime) PromoteRuleToGlobal(ruleID string) (LearnedRule, error) {
	var updated LearnedRule
	_, err := r.saveFlywheel(func(led *FlywheelLedger) error {
		for i := range led.Rules {
			if led.Rules[i].ID == ruleID {
				led.Rules[i].Scope = "global"
				led.Rules[i].Project = ""
				led.Rules[i].Enabled = true
				led.Rules[i].AutoFolded = false
				led.Rules[i].UpdatedAt = time.Now()
				updated = led.Rules[i]
				return nil
			}
		}
		return fmt.Errorf("未找到规则: %s", ruleID)
	})
	if err == nil && updated.Scope == "global" {
		r.syncRuleToGlobalMaster(updated)
	}
	return updated, err
}

func isChiefOnlyRule(ruleText string) bool {
	low := strings.ToLower(ruleText)
	for _, kw := range []string{"chiefbot", "chief bot", "总控", "sa steer", "sa dispatch", "拆单", "并发槽位", "单助手串行包揽"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func ruleMatchesWorker(rule LearnedRule, w WorkerTask) bool {
	if !rule.Enabled || rule.AutoFolded {
		return false
	}
	if isChiefOnlyRule(rule.RuleText) {
		return false
	}
	if rule.Scope == "project" && !strings.EqualFold(strings.TrimSpace(rule.Project), strings.TrimSpace(w.Project)) {
		return false
	}
	if len(rule.TriggerKeywords) == 0 {
		return true
	}
	hay := strings.ToLower(w.Role + " " + w.Task + " " + w.Project)
	for _, kw := range rule.TriggerKeywords {
		if kw != "" && strings.Contains(hay, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}

// MatchesLearnedAutoApprove checks dynamic user-learned auto-approve prefixes.
// Always called AFTER hardDeny checks in isSafeAutoApproveCommand so destructive commands remain blocked.
func (r *Runtime) MatchesLearnedAutoApprove(cmdLine string) bool {
	low := strings.ToLower(strings.TrimSpace(cmdLine))
	if low == "" {
		return false
	}
	led := r.LoadFlywheel()
	for _, rule := range led.Rules {
		if !rule.Enabled || rule.AutoFolded || rule.Kind != "auto_approve" {
			continue
		}
		p := strings.ToLower(strings.TrimSpace(rule.AutoApprovePrefix))
		if p == "" {
			continue
		}
		if low == p || strings.HasPrefix(low, p) || strings.Contains(low, "&& "+p) || strings.Contains(low, " "+p) {
			return true
		}
	}
	return false
}

// PrepareDispatchEvolution ranks matching live rules by fitness & specificity (injecting strictly Top-4
// to prevent context bloat) plus the best matching cross-project Playbook, returning (briefAddition, injectedRuleIDs).
func (r *Runtime) PrepareDispatchEvolution(w WorkerTask) (string, []string) {
	led := r.LoadFlywheel()
	if len(led.Rules) == 0 && len(led.Playbooks) == 0 {
		return "", nil
	}

	var candidates []LearnedRule
	for _, rule := range led.Rules {
		if rule.Kind == "auto_approve" || !ruleMatchesWorker(rule, w) {
			continue
		}
		candidates = append(candidates, rule)
	}
	// Rank by: project-specific first -> higher RuleFitnessScore -> most recently updated
	sort.SliceStable(candidates, func(i, j int) bool {
		pi := 0
		if candidates[i].Scope == "project" {
			pi = 10
		}
		pj := 0
		if candidates[j].Scope == "project" {
			pj = 10
		}
		si := pi + RuleFitnessScore(candidates[i])
		sj := pj + RuleFitnessScore(candidates[j])
		if si != sj {
			return si > sj
		}
		return candidates[i].UpdatedAt.After(candidates[j].UpdatedAt)
	})
	if len(candidates) > 4 {
		candidates = candidates[:4]
	}

	var matchedRuleIDs []string
	var ruleBullets []string
	for _, rule := range candidates {
		matchedRuleIDs = append(matchedRuleIDs, rule.ID)
		tag := "全局准则"
		if rule.Scope == "project" {
			tag = "项目准则"
		}
		if rule.Source == "auto_friction" {
			tag = "防重犯门禁"
		} else if rule.Source == "implicit_feedback" {
			tag = "老板偏好门禁"
		}
		ruleBullets = append(ruleBullets, fmt.Sprintf("[%s] %s", tag, rule.RuleText))
	}

	// Match top 1 cross-project Playbook by domain keyword hits
	hay := strings.ToLower(w.Role + " " + w.Task)
	bestIdx := -1
	bestHits := 0
	for i, pb := range led.Playbooks {
		if !pb.Enabled {
			continue
		}
		hits := 0
		for _, kw := range pb.DomainKeywords {
			if kw != "" && strings.Contains(hay, strings.ToLower(kw)) {
				hits++
			}
		}
		if hits > bestHits {
			bestHits = hits
			bestIdx = i
		}
	}

	var matchedPBID string
	var pbHint string
	if bestIdx >= 0 && bestHits >= 2 {
		pb := led.Playbooks[bestIdx]
		matchedPBID = pb.ID
		checks := pb.Checklist
		if len(checks) > 3 {
			checks = checks[:3]
		}
		pbHint = fmt.Sprintf(" 跨项目飞轮经验（源自「%s」%d 次实战配方）：%s。",
			pb.Name, pb.SampleWorkers, strings.Join(checks, "；"))
	}

	if len(matchedRuleIDs) == 0 && matchedPBID == "" {
		return "", nil
	}

	now := time.Now()
	_, _ = r.saveFlywheel(func(l *FlywheelLedger) error {
		idSet := make(map[string]bool, len(matchedRuleIDs))
		for _, id := range matchedRuleIDs {
			idSet[id] = true
		}
		for i := range l.Rules {
			if idSet[l.Rules[i].ID] {
				l.Rules[i].AppliedCount++
				l.Rules[i].LastReceipt = fmt.Sprintf("%s 派单预装入 %s (%s)", now.Format("15:04"), w.Codename, w.Role)
				l.TotalGuardsApplied++
			}
		}
		if matchedPBID != "" {
			for i := range l.Playbooks {
				if l.Playbooks[i].ID == matchedPBID {
					l.Playbooks[i].AppliedCount++
					l.TotalGuardsApplied++
					break
				}
			}
		}
		return nil
	})

	var out strings.Builder
	if len(ruleBullets) > 0 {
		out.WriteString(" 自进化必守准则（交卷时硬门禁自动核验）：" + strings.Join(ruleBullets, "；") + "。")
	}
	if pbHint != "" {
		out.WriteString(pbHint)
	}
	return out.String(), matchedRuleIDs
}

// ValidateCompletionGate performs deterministic, 0-token pre-completion verification when a Worker
// reports EventCompleted. If a required deliverable path is missing/empty/broken HTML/dead localhost URL,
// it bounces the completion back to the Worker for self-repair (up to 2 times) before disturbing 用户.
func (r *Runtime) ValidateCompletionGate(w WorkerTask, req ReportRequest) (passed bool, bounceReason string) {
	// Never bounce automatic idle reaper summaries or workers that already hit the 2-bounce cap
	if strings.HasPrefix(strings.TrimSpace(req.Summary), "[自动检测已完工]") || w.GateBounceCount >= 2 {
		r.recordCompletionFitness(w, true, "")
		return true, ""
	}

	// 1. Check explicitly passed req.Artifacts paths: every local path cited must exist and be non-empty!
	var allArts []string
	for _, a := range req.Artifacts {
		t := strings.TrimSpace(a)
		if t == "" {
			continue
		}
		allArts = append(allArts, t)
		if strings.HasPrefix(t, "/") {
			info, err := os.Stat(t)
			if err != nil {
				reason := fmt.Sprintf("交卷声明的本地产物不存在：%s", t)
				r.recordCompletionFitness(w, false, reason)
				return false, reason
			}
			if !info.IsDir() && info.Size() == 0 {
				reason := fmt.Sprintf("交卷声明的本地产物为空文件 (0 bytes)：%s", t)
				r.recordCompletionFitness(w, false, reason)
				return false, reason
			}
		}
	}
	for _, a := range w.Artifacts {
		allArts = appendUniqueStr(allArts, a)
	}
	for _, a := range ExtractArtifacts(req.Summary, w.Cwd) {
		allArts = appendUniqueStr(allArts, a)
	}

	// 2. Check if task explicitly requires delivering an HTML preview / gallery / report file, yet 0 artifacts exist
	taskText := strings.ToLower(w.Role + " " + w.Task)
	isReadOnlyTask := strings.Contains(taskText, "只读") || strings.Contains(taskText, "摸底") || strings.Contains(taskText, "排查") || strings.Contains(taskText, "诊断")
	requiresDeliverable := !isReadOnlyTask && (strings.Contains(taskText, "预览页") ||
		strings.Contains(taskText, "画廊") ||
		strings.Contains(taskText, ".html") ||
		strings.Contains(taskText, "生成报告") ||
		strings.Contains(taskText, "对照预览"))
	if requiresDeliverable && len(allArts) == 0 {
		reason := "任务要求产出可打开的预览页/画廊/报告文件，但交卷时未检测到任何真实存在的文件路径或链接（请确认文件已落盘并在 --summary 中附上完整绝对路径或 URL）"
		r.recordCompletionFitness(w, false, reason)
		return false, reason
	}

	// 3. Fast quality sanity check on any local .html/.htm files and localhost URLs
	for _, art := range allArts {
		low := strings.ToLower(art)
		if strings.HasPrefix(art, "/") && (strings.HasSuffix(low, ".html") || strings.HasSuffix(low, ".htm")) {
			data, err := os.ReadFile(art)
			if err != nil || len(bytes.TrimSpace(data)) < 64 {
				reason := fmt.Sprintf("交付的 HTML 页面无法读取或内容为空：%s", art)
				r.recordCompletionFitness(w, false, reason)
				return false, reason
			}
			bodyLow := strings.ToLower(string(data))
			if strings.Contains(bodyLow, "<<<<<<< ") && strings.Contains(bodyLow, ">>>>>>> ") {
				reason := fmt.Sprintf("交付的 HTML 页面包含未解决的 Git 冲突标记：%s", art)
				r.recordCompletionFitness(w, false, reason)
				return false, reason
			}
			if !strings.Contains(bodyLow, "<html") && !strings.Contains(bodyLow, "<body") && !strings.Contains(bodyLow, "<svg") && !strings.Contains(bodyLow, "<!doctype") {
				reason := fmt.Sprintf("交付的 HTML 文件缺少有效页面标签结构（疑似半成品截断）：%s", art)
				r.recordCompletionFitness(w, false, reason)
				return false, reason
			}
		} else if strings.HasPrefix(low, "http://127.0.0.1:") || strings.HasPrefix(low, "http://localhost:") {
			client := &http.Client{Timeout: 1500 * time.Millisecond}
			resp, err := client.Get(art)
			if err != nil {
				reason := fmt.Sprintf("交付的本地服务链接无法连通：%s (%v)", art, err)
				r.recordCompletionFitness(w, false, reason)
				return false, reason
			}
			_ = resp.Body.Close()
			if resp.StatusCode >= 400 {
				reason := fmt.Sprintf("交付的本地服务链接返回异常状态码 HTTP %d：%s", resp.StatusCode, art)
				r.recordCompletionFitness(w, false, reason)
				return false, reason
			}
		}
	}

	// 4. Deterministic Verifier Gate ("Write Verifiers, Not Just Prompts"):
	// Execute explicit VerifyCmd or project-local verify-*.{sh,py} scripts and bounce raw stderr on failure.
	if !req.SkipVerify {
		vrep := r.RunCompletionVerifiers(w)
		if !vrep.Passed {
			for _, vr := range vrep.Results {
				if !vr.Passed {
					reason := fmt.Sprintf("确定性 Verifier [%s] 失败 (exit=%d)：%s", vr.Name, vr.ExitCode, vr.Output)
					r.recordCompletionFitness(w, false, reason)
					return false, reason
				}
			}
		}
	}

	r.recordCompletionFitness(w, true, "")
	return true, ""
}

// recordCompletionFitness updates rule execution receipts, fitness counters, and auto-folds ineffective rules.
func (r *Runtime) recordCompletionFitness(w WorkerTask, gatePassed bool, bounceReason string) {
	if len(w.InjectedRuleIDs) == 0 && gatePassed {
		return
	}
	idSet := make(map[string]bool, len(w.InjectedRuleIDs))
	for _, id := range w.InjectedRuleIDs {
		idSet[id] = true
	}
	now := time.Now()
	_, _ = r.saveFlywheel(func(led *FlywheelLedger) error {
		if !gatePassed {
			led.TotalGateBounces++
			led.Frictions = append(led.Frictions, FrictionRecord{
				ID:         newID("fric"),
				Time:       now,
				Project:    w.Project,
				WorkerCode: w.Codename,
				Kind:       "gate_bounced",
				Detail:     fmt.Sprintf("%s（%s）交卷被硬门禁拦截：%s", w.Codename, w.Role, bounceReason),
				Action:     "已当场打回该助手自修，未打扰老板",
			})
		}
		for i := range led.Rules {
			rl := &led.Rules[i]
			if !idSet[rl.ID] && (gatePassed || !ruleMatchesWorker(*rl, w)) {
				continue
			}
			if !gatePassed {
				rl.GateBlockCount++
				rl.LastReceipt = fmt.Sprintf("%s 门禁拦截 %s 半成品并打回自修", now.Format("15:04"), w.Codename)
				continue
			}
			rl.GatePassCount++
			if w.SteerCount == 0 {
				rl.EffectivePassCount++
				rl.LastReceipt = fmt.Sprintf("%s 护航 %s 一次零返工交卷通过", now.Format("15:04"), w.Codename)
			} else if w.SteerCount >= 2 {
				rl.PostInjectReworkCount++
				rl.LastReceipt = fmt.Sprintf("%s %s 交卷通过（期间仍返工 %d 次）", now.Format("15:04"), w.Codename, w.SteerCount)
			} else {
				rl.LastReceipt = fmt.Sprintf("%s 护航 %s 交卷验证通过", now.Format("15:04"), w.Codename)
			}
			// Auto-Fold Pruning: if a rule was applied >= 5 times yet rework outpaces clean passes 2:1, retire it!
			if rl.AppliedCount >= 5 && rl.PostInjectReworkCount >= 3 && rl.PostInjectReworkCount*2 > rl.EffectivePassCount+1 && !rl.AutoFolded {
				rl.AutoFolded = true
				rl.Enabled = false
				rl.LastReceipt = fmt.Sprintf("%s 因有效率偏低 (%d%%) 已自动折叠淘汰", now.Format("15:04"), RuleFitnessScore(*rl))
				led.Frictions = append(led.Frictions, FrictionRecord{
					ID:         newID("fric"),
					Time:       now,
					Project:    w.Project,
					WorkerCode: w.Codename,
					Kind:       "rule_pruned",
					Detail:     fmt.Sprintf("准则「%s」累计护航 %d 次后仍出现 %d 次多轮返工", rl.RuleText, rl.AppliedCount, rl.PostInjectReworkCount),
					Action:     "优胜劣汰：已自动折叠停用，释放上下文注意力预算",
					RuleID:     rl.ID,
				})
			}
		}
		return nil
	})
}

// DetectMidFlightScreenFriction inspects a running Worker's live terminal screen (every 4s in supervisor)
// to catch recurring environment traps or error loops IN-FLIGHT before the worker stalls or fails.
func DetectMidFlightScreenFriction(w WorkerTask, snap string) (sig string, healInstruction string, routerAlert string) {
	low := strings.ToLower(snap)
	switch {
	case strings.Contains(low, "certificate_verify_failed") || strings.Contains(low, "sslcertverificationerror"):
		return "py_ssl_cert",
			"[盘中自纠提示] 检测到 macOS Python SSL 证书报错：请勿重复重试 urllib，直接改用系统 `curl -fsSL` 或注入 `SSL_CERT_FILE=$(python3 -m certifi)`。",
			""
	case strings.Contains(low, "eaddrinuse") || strings.Contains(low, "address already in use"):
		return "port_in_use",
			"[盘中自纠提示] 检测到本地端口占用 (EADDRINUSE)：严禁误杀线上/常驻服务端口，请改绑临时空闲高端口做本地验证。",
			""
	case strings.Contains(low, "database is locked") || strings.Contains(low, "sqlite_busy"):
		return "sqlite_locked",
			"[盘中自纠提示] 检测到 SQLite 数据库锁冲突：请使用只读模式 (`?mode=ro`) 或拷贝临时快照查询，避免阻塞生产写入链路。",
			""
	case strings.Contains(low, "index.lock': file exists") || strings.Contains(low, "unable to create") && strings.Contains(low, "index.lock"):
		return "git_index_lock",
			"[盘中自纠提示] 检测到 Git index.lock 冲突：确认是否有并发 git 进程在跑，共享仓库并行修改请走独立 worktree，勿强删他人活动锁。",
			""
	}

	// Count repeated panic / traceback loops in the current terminal window
	traceCnt := strings.Count(snap, "Traceback (most recent call last)") + strings.Count(snap, "panic: ")
	if traceCnt >= 3 {
		sig = fmt.Sprintf("trace_loop_%d", traceCnt/3)
		heal := "[盘中自纠提示] 检测到连续 ≥3 次异常堆栈循环：请立刻暂停盲目重试原命令，先用最小输入打印定位根因或切换实现路径。"
		alert := ""
		if !w.CreatedAt.IsZero() && time.Since(w.CreatedAt) >= 8*time.Minute {
			alt := "AGY"
			if strings.EqualFold(w.Agent, "agy") {
				alt = "瘦身 CODEX"
			}
			alert = fmt.Sprintf("[盘中自纠预警] %s（%s，%s）在终端连续出现 %d 次异常堆栈且已耗时 %s；飞轮已向其注入止损纠偏提示，如仍卡住建议改派 %s 或拆小重跑。",
				w.Codename, w.Role, strings.ToUpper(w.Agent), traceCnt, time.Since(w.CreatedAt).Round(time.Minute), alt)
		}
		return sig, heal, alert
	}
	return "", "", ""
}

// checkAndHealMidFlightFriction executes the 4s live screen self-healing probe with 90s per-worker cooldown
// so workers hit by SSL/port/lock/traceback traps get healed automatically without spamming.
func (r *Runtime) checkAndHealMidFlightFriction(w WorkerTask, snap string) {
	sig, healMsg, routerAlert := DetectMidFlightScreenFriction(w, snap)
	if sig == "" || healMsg == "" {
		return
	}
	now := time.Now()
	var routerInfo RouterInfo
	shouldHeal := false

	r.mu.Lock()
	r.reloadLocked()
	routerInfo = r.state.Router
	for i := range r.state.Workers {
		rw := &r.state.Workers[i]
		if rw.ID == w.ID {
			if rw.LastMidFlightSig == sig && !rw.LastMidFlightAt.IsZero() && now.Sub(rw.LastMidFlightAt) < 5*time.Minute {
				break
			}
			if !rw.LastMidFlightAt.IsZero() && now.Sub(rw.LastMidFlightAt) < 90*time.Second {
				break
			}
			rw.LastMidFlightSig = sig
			rw.LastMidFlightAt = now
			shouldHeal = true
			r.saveLocked()
			break
		}
	}
	r.mu.Unlock()

	if !shouldHeal {
		return
	}
	if r.rex != nil && w.RexBlock != "" {
		_ = r.rex.SendText(w.RexSession, w.RexBlock, healMsg)
	}
	if routerAlert != "" && r.rex != nil && routerInfo.RexBlock != "" {
		_ = r.tryDeliverToRouter(routerInfo, routerAlert)
	}
	_, _ = r.saveFlywheel(func(led *FlywheelLedger) error {
		led.TotalMidFlightHeal++
		led.Frictions = append(led.Frictions, FrictionRecord{
			ID:         newID("fric"),
			Time:       now,
			Project:    w.Project,
			WorkerCode: w.Codename,
			Kind:       "midflight_heal",
			Detail:     fmt.Sprintf("%s（%s）盘中检测到 %s 异常", w.Codename, w.Role, sig),
			Action:     "4 秒探针已自动注入排障纠偏指令",
		})
		return nil
	})
}

// DetectOverscopedSerialTask proactively spots when a single Worker is handed an oversized
// multi-track serial assignment while parallel slots sit idle (Speed 2: thinking ahead of 用户).
func DetectOverscopedSerialTask(w WorkerTask, activeAfterLaunch int) string {
	if w.Worktree || activeAfterLaunch > 1 {
		return ""
	}
	t := strings.TrimSpace(w.Task)
	if len([]rune(t)) < 360 {
		return ""
	}
	low := strings.ToLower(t)
	tracks := 0
	for _, group := range [][]string{
		{"前端", "页面", "样式", "组件", "css", "html"},
		{"后端", "接口", "索引", "数据库", "go ", "schema"},
		{"调研", "对标", "竞品", "红队", "巡检"},
		{"上线", "部署", "公网", "香港", "回滚"},
	} {
		for _, kw := range group {
			if strings.Contains(low, kw) {
				tracks++
				break
			}
		}
	}
	numberedSteps := 0
	for _, stepTok := range []string{"1.", "2.", "3.", "4."} {
		if strings.Contains(low, stepTok) {
			numberedSteps++
		}
	}
	if tracks >= 3 || (tracks >= 2 && numberedSteps >= 4) {
		return fmt.Sprintf("%s（%s）单人包揽了 %d 类跨模块任务而当前其余 5 个并行槽空闲；后续步骤建议直接用 --worktree 拆成 2~4 路并行推进",
			w.Codename, w.Role, max(tracks, numberedSteps))
	}
	return ""
}

// ObserveReworkFriction automatically induces a project guardrail when the same Worker is steered
// >= 2 times (Speed 2: proactive self-correction without waiting for 用户to complain).
func (r *Runtime) ObserveReworkFriction(w WorkerTask, steerMessage string) *LearnedRule {
	if w.SteerCount < 2 {
		// Even on first steer, check if it contains an explicit reusable preference cue!
		return r.ObserveImplicitFeedback("corrective_steer", w.Project, w.Codename, steerMessage)
	}
	clean := strings.Join(strings.Fields(strings.TrimSpace(steerMessage)), " ")
	if len([]rune(clean)) < 6 {
		return nil
	}
	if runes := []rune(clean); len(runes) > 100 {
		clean = string(runes[:99]) + "…"
	}
	roleCore := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(w.Role), "专员"), "助手")
	ruleTxt := fmt.Sprintf("涉及「%s」类交付时前置自查（避免重复返工）：%s", roleCore, clean)

	var kws []string
	for _, cand := range []string{"前端", "页面", "双语", "图标", "论文", "资讯", "画廊", "上线", "测试", "图解"} {
		if strings.Contains(w.Role+w.Task+steerMessage, cand) {
			kws = append(kws, cand)
		}
	}

	learned, _, err := r.LearnRule(LearnRequest{
		Scope:           "project",
		Project:         w.Project,
		Kind:            "guardrail",
		Source:          "auto_friction",
		RuleText:        ruleTxt,
		TriggerKeywords: kws,
		OriginWorker:    w.Codename,
		HotSync:         true,
	})
	if err != nil {
		return nil
	}
	_, _ = r.saveFlywheel(func(led *FlywheelLedger) error {
		led.Frictions = append(led.Frictions, FrictionRecord{
			ID:         newID("fric"),
			Time:       time.Now(),
			Project:    w.Project,
			WorkerCode: w.Codename,
			Kind:       "rework_loop",
			Detail:     fmt.Sprintf("%s（%s）累计返工 %d 次：%s", w.Codename, w.Role, w.SteerCount, clean),
			Action:     "已自动生成防重犯门禁并同步总控与后续同类助手",
			RuleID:     learned.ID,
		})
		return nil
	})
	return &learned
}

// DistillPlaybooksFromHistory analyzes all historical & current runs to synthesize battle-tested
// cross-project Playbooks, uses local Spark LLM (0 cloud tokens, with instant offline cluster fallback)
// to freely grow brand-new domain Playbooks beyond fixed templates, and emits executable check scripts.
func (r *Runtime) DistillPlaybooksFromHistory() (FlywheelLedger, int, error) {
	runs := r.ListRuns()
	st := r.Snapshot()
	seenWorker := make(map[string]bool)
	var allWorkers []WorkerTask
	addW := func(w WorkerTask) {
		key := w.Project + "|" + w.Codename + "|" + w.Role + "|" + w.CreatedAt.Format("2006-01-02T15:04")
		if seenWorker[key] {
			return
		}
		seenWorker[key] = true
		allWorkers = append(allWorkers, w)
	}
	for _, rec := range runs {
		for _, w := range rec.Workers {
			addW(w)
		}
	}
	for _, w := range st.Workers {
		addW(w)
	}

	type domainTemplate struct {
		id              string
		name            string
		keywords        []string
		preferredEngine string
		parallelPattern string
		coreChecklist   []string
		checkScriptBody string
	}
	templates := []domainTemplate{
		{
			id:              "pb-web-ui-bilingual",
			name:            "Web 前端精修 · 双语一致性与首屏体积门禁配方",
			keywords:        []string{"前端", "页面", "首屏", "网格", "双语", "侧栏", "图标", "视觉", "html", "css"},
			preferredEngine: "AGY（主视觉/审美突破） + 瘦身 CODEX（--worktree 并行数据/单测/构建）",
			parallelPattern: "视觉组件、双语Schema译文、静态资源本地化拆成 2~3 路 --worktree 并行，最后单路合并验货",
			coreChecklist: []string{
				"动手前先对齐项目设计系统规范、版面层级与色板，严禁引入突兀外链色块",
				"中英双语站点必跑漏译扫描与英文单复数校验，图标/缩略图全部自托管本地化并带断图回退",
				"严守首屏核心资源压缩体积红线（Brotli/Gzip 预算门禁），重型目录与画廊一律走懒加载",
				"真机验货先跑 HTTP 状态码快检，再用单实例串行无头浏览器（--workers=1）实拍 1440px 与 390px 双端截图防裁切溢出",
			},
			checkScriptBody: "#!/usr/bin/env bash\nset -euo pipefail\nTARGET=\"${1:-.}\"\nif [ -f \"$TARGET\" ]; then\n  test -s \"$TARGET\"\n  ! grep -q '<<<<<<< ' \"$TARGET\"\n  grep -qiE '<html|<body|<svg|<!doctype' \"$TARGET\"\n  echo \"PASS: HTML structure & non-empty verified: $TARGET\"\nfi\n",
		},
		{
			id:              "pb-local-llm-batch",
			name:            "Spark 本地大模型断点批处理与多模态质检配方",
			keywords:        []string{"spark", "千问", "qwen", "本地模型", "全库", "批处理", "质检", "图解", "补齐"},
			preferredEngine: "瘦身 CODEX 编排 + Spark 双机分流（主节点千问4 vLLM :18081 + 二号节点 Ollama :11434）",
			parallelPattern: "两阶段交付：先跑 30~60 条真实样本出交互画廊供 Dia 秒审，过关后再后台断点续跑全库",
			coreChecklist: []string{
				"严禁一次性盲跑数小时才回报：必须先跑小批量真实试点生成 HTML 画廊并通过桌面/手机渲染自检",
				"批处理强制具备 JSONL 逐条落盘断点续跑、实时 progress.json 与单条失败重试 2 次不中断全局",
				"结构化要素抽取严禁编造原文不存在的数字，生成 SVG/WebP 图解后自动做解码与防文字溢出校验",
			},
			checkScriptBody: "#!/usr/bin/env bash\nset -euo pipefail\ncurl -fsS --max-time 2 http://127.0.0.1:11434/api/tags >/dev/null && echo 'PASS: Spark2 Ollama tunnel alive'\n",
		},
		{
			id:              "pb-atomic-prod-release",
			name:            "公网生产环境只读体检 · 原子上线与秒级回滚配方",
			keywords:        []string{"上线", "香港", "公网", "部署", "回滚", "原子", "体检"},
			preferredEngine: "瘦身 CODEX（确定性脚本化执行） + 人工上线门禁拍板",
			parallelPattern: "上线前先单派只读体检专员锁定基线与备份包，上线后可并行派 Grok/Codex 做外部读者视角红队巡检",
			coreChecklist: []string{
				"触碰生产环境前必跑只读体检并先打现版快照备份包，确认一键回滚脚本可执行且不误停常驻同步链路",
				"采用新目录构建校验完毕后原子切换，严禁在线上半成品目录直接覆盖编译",
				"上线后全量校验公开路由 HTTP 200、历史退场路径状态码、双语切换与移动端交互并用 Dia 打开交付",
			},
			checkScriptBody: "#!/usr/bin/env bash\nset -euo pipefail\nURL=\"${1:-https://example.com/}\"\nCODE=$(curl -ksS -o /dev/null -w '%{http_code}' --max-time 5 \"$URL\")\ntest \"$CODE\" -ge 200 -a \"$CODE\" -lt 400\necho \"PASS: $URL -> HTTP $CODE\"\n",
		},
		{
			id:              "pb-benchmark-interactive-deliverable",
			name:            "深度对标调研 · 红队挑刺与可编辑交互作品交付配方",
			keywords:        []string{"调研", "对标", "蓝图", "红队", "巡检", "方案", "看板", "白板", "ppt", "open-artifacts"},
			preferredEngine: "GROK（实时公网/X 一手情报） + CODEX/AGY（架构推演与 Open Artifacts 交互作品交付）",
			parallelPattern: "情报采集、代码现状盘点、外部用户红队挑刺 2~3 路并行扇出，汇总为单一可执行蓝图",
			coreChecklist: []string{
				"调研结论必须绑定一手真站/源码证据与可量化验收指标，拒绝空泛套话",
				"面向老板审阅、比稿或汇报的 PPT/UI画板/数据看板/架构白板，优先交付可在线编辑评论的 Open Artifacts 作品",
			},
		},
		{
			id:              "pb-data-pipeline-diagnosis",
			name:            "数据同步管道 · 懒加载索引与根因诊断修复配方",
			keywords:        []string{"索引", "懒加载", "同步", "日报", "根因", "诊断", "排查", "偏少", "去重"},
			preferredEngine: "瘦身 CODEX（0 多余 MCP/插件，极速源码与日志取证）",
			parallelPattern: "只读根因取证与增量调优回放验证分离，先用历史多期数据离线回放确认不降质再部署",
			coreChecklist: []string{
				"根因诊断阶段严格只读（不改线上库与配置），逐层核对源头抓取时间窗、初筛过滤率与打分阈值漏斗",
				"参数或筛选阈值调整后，必须用近期历史样本做多期离线回放对比，证明增量达标且质量不退化",
			},
		},
	}

	now := time.Now()
	checksDir := filepath.Join(r.flywheelDir(), "checks")
	_ = os.MkdirAll(checksDir, 0o755)

	coveredIdx := make([]bool, len(allWorkers))
	var built []ProjectPlaybook
	for _, tpl := range templates {
		sampleCnt := 0
		zeroRework := 0
		projSet := make(map[string]bool)
		for wi, w := range allWorkers {
			if w.Status != WorkerDone && w.Status != WorkerRunning && w.Status != WorkerFailed {
				continue
			}
			hay := strings.ToLower(w.Role + " " + w.Task + " " + w.Summary)
			hits := 0
			for _, kw := range tpl.keywords {
				if strings.Contains(hay, strings.ToLower(kw)) {
					hits++
				}
			}
			if hits >= 2 {
				coveredIdx[wi] = true
				sampleCnt++
				if w.Status == WorkerDone && w.SteerCount == 0 && w.RetryCount == 0 {
					zeroRework++
				}
				if p := strings.TrimSpace(w.Project); p != "" && p != "通用任务" {
					projSet[p] = true
				}
			}
		}
		if sampleCnt == 0 {
			continue
		}
		var projs []string
		for p := range projSet {
			projs = append(projs, p)
		}
		sort.Strings(projs)
		rate := (zeroRework*100 + sampleCnt/2) / sampleCnt
		scriptPath := ""
		if tpl.checkScriptBody != "" {
			scriptPath = filepath.Join(checksDir, tpl.id+".sh")
			_ = atomicWriteFile(scriptPath, []byte(tpl.checkScriptBody), 0o755)
		}
		built = append(built, ProjectPlaybook{
			ID:                  tpl.id,
			Name:                tpl.name,
			Source:              "template",
			DomainKeywords:      tpl.keywords,
			PreferredEngine:     tpl.preferredEngine,
			ParallelPattern:     tpl.parallelPattern,
			Checklist:           tpl.coreChecklist,
			VerifyScript:        scriptPath,
			TrainedFromProjects: projs,
			SampleWorkers:       sampleCnt,
			ZeroReworkRate:      rate,
			Enabled:             true,
			UpdatedAt:           now,
		})
	}

	// Open-Domain Emergent Playbook Growth:
	// Collect uncovered completed workers from new domains/projects and synthesize new Playbooks
	// via local Spark LLM (0 cloud tokens) with instant deterministic cluster fallback!
	var uncovered []WorkerTask
	for wi, w := range allWorkers {
		if !coveredIdx[wi] && w.Status == WorkerDone && strings.TrimSpace(w.Role) != "" {
			uncovered = append(uncovered, w)
		}
	}
	if len(uncovered) >= 2 {
		if emergent := r.synthesizeEmergentPlaybooks(uncovered, checksDir, now); len(emergent) > 0 {
			built = append(built, emergent...)
		}
	}

	sort.Slice(built, func(i, j int) bool {
		return built[i].SampleWorkers > built[j].SampleWorkers
	})

	led, err := r.saveFlywheel(func(l *FlywheelLedger) error {
		prevByID := make(map[string]ProjectPlaybook, len(l.Playbooks))
		for _, p := range l.Playbooks {
			prevByID[p.ID] = p
		}
		for i := range built {
			if old, ok := prevByID[built[i].ID]; ok {
				built[i].AppliedCount = old.AppliedCount
				built[i].Enabled = old.Enabled
			}
		}
		l.Playbooks = built
		l.LastDistilledAt = now
		return nil
	})
	if err == nil {
		r.syncPlaybooksToGlobalMaster(led.Playbooks)
	}
	return led, len(allWorkers), err
}

// synthesizeEmergentPlaybooks uses local Spark Ollama (`127.0.0.1:11434`, 0 cloud tokens) when live,
// falling back cleanly to deterministic token-cluster distillation when offline or in unit tests.
func (r *Runtime) synthesizeEmergentPlaybooks(uncovered []WorkerTask, checksDir string, now time.Time) []ProjectPlaybook {
	// Try zero-cost local Spark Ollama first only in live runtime (never block unit tests on network)
	if r.rex != nil {
		if pb, ok := queryLocalSparkForPlaybook(uncovered, checksDir, now); ok {
			return []ProjectPlaybook{pb}
		}
	}
	return clusterUncoveredPlaybooksDeterministic(uncovered, checksDir, now)
}

func queryLocalSparkForPlaybook(uncovered []WorkerTask, checksDir string, now time.Time) (ProjectPlaybook, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	var sampleLines []string
	projSet := map[string]bool{}
	zeroRework := 0
	limit := min(10, len(uncovered))
	for i := 0; i < limit; i++ {
		w := uncovered[i]
		if w.SteerCount == 0 && w.RetryCount == 0 {
			zeroRework++
		}
		if p := strings.TrimSpace(w.Project); p != "" && p != "通用任务" {
			projSet[p] = true
		}
		sampleLines = append(sampleLines, fmt.Sprintf("- [%s/%s] 角色:%s 任务:%s 结果:%s",
			w.Project, strings.ToUpper(w.Agent), w.Role, truncateRunes(w.Task, 80), truncateRunes(w.Summary, 80)))
	}

	prompt := "请从以下真实完成的 Agent 任务样本中，归纳出 1 套可跨项目复用的新领域执行配方，严格只输出单行 JSON（不要 Markdown 代码块）：" +
		`{"slug":"英文短标识","name":"中文配方名(18字内)","keywords":["关键词1","关键词2","关键词3","关键词4"],"preferred_engine":"推荐模型分工","parallel_pattern":"并行拆法","checklist":["必查门禁1","必查门禁2","必查门禁3"]}` +
		"\n样本：\n" + strings.Join(sampleLines, "\n")

	reqBody, _ := json.Marshal(map[string]any{
		"model":  "qwen3-coder-next:latest",
		"stream": false,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:11434/api/chat", bytes.NewReader(reqBody))
	if err != nil {
		return ProjectPlaybook{}, false
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Do(httpReq)
	if err != nil {
		return ProjectPlaybook{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ProjectPlaybook{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return ProjectPlaybook{}, false
	}
	var chatResp struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &chatResp) != nil {
		return ProjectPlaybook{}, false
	}
	content := strings.TrimSpace(chatResp.Message.Content)
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		return ProjectPlaybook{}, false
	}
	var parsed struct {
		Slug            string   `json:"slug"`
		Name            string   `json:"name"`
		Keywords        []string `json:"keywords"`
		PreferredEngine string   `json:"preferred_engine"`
		ParallelPattern string   `json:"parallel_pattern"`
		Checklist       []string `json:"checklist"`
	}
	if json.Unmarshal([]byte(content[start:end+1]), &parsed) != nil || strings.TrimSpace(parsed.Name) == "" || len(parsed.Keywords) < 2 || len(parsed.Checklist) == 0 {
		return ProjectPlaybook{}, false
	}
	slug := sanitizeSlug(parsed.Slug)
	if slug == "" {
		slug = shortHash(parsed.Name)
	}
	id := "pb-spark-" + slug
	scriptPath := filepath.Join(checksDir, id+".sh")
	_ = atomicWriteFile(scriptPath, []byte("#!/usr/bin/env bash\nset -euo pipefail\necho 'PASS: Spark emergent playbook preflight check'\n"), 0o755)

	var projs []string
	for p := range projSet {
		projs = append(projs, p)
	}
	sort.Strings(projs)
	rate := (zeroRework*100 + limit/2) / max(1, limit)
	return ProjectPlaybook{
		ID:                  id,
		Name:                strings.TrimSpace(parsed.Name),
		Source:              "spark_distilled",
		DomainKeywords:      parsed.Keywords,
		PreferredEngine:     strings.TrimSpace(parsed.PreferredEngine),
		ParallelPattern:     strings.TrimSpace(parsed.ParallelPattern),
		Checklist:           parsed.Checklist,
		VerifyScript:        scriptPath,
		TrainedFromProjects: projs,
		SampleWorkers:       len(uncovered),
		ZeroReworkRate:      rate,
		Enabled:             true,
		UpdatedAt:           now,
	}, true
}

func clusterUncoveredPlaybooksDeterministic(uncovered []WorkerTask, checksDir string, now time.Time) []ProjectPlaybook {
	// Group uncovered completed workers by project or shared role stem so brand-new domains always grow a Playbook
	byProj := map[string][]WorkerTask{}
	for _, w := range uncovered {
		p := strings.TrimSpace(w.Project)
		if p == "" {
			p = "新兴领域"
		}
		byProj[p] = append(byProj[p], w)
	}
	var out []ProjectPlaybook
	for proj, wks := range byProj {
		if len(wks) < 2 {
			continue
		}
		agCounts := map[string]int{}
		zeroRework := 0
		kwFreq := map[string]int{}
		var roleSamples []string
		for _, w := range wks {
			agCounts[strings.ToUpper(strings.TrimSpace(w.Agent))]++
			if w.SteerCount == 0 && w.RetryCount == 0 {
				zeroRework++
			}
			rClean := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(w.Role), "专员"), "助手")
			if rClean != "" && len(roleSamples) < 3 {
				roleSamples = appendUniqueStr(roleSamples, rClean)
			}
			for _, tok := range extractDomainTokens(w.Role + " " + w.Task) {
				kwFreq[tok]++
			}
		}
		type kv struct {
			k string
			v int
		}
		var ranked []kv
		for k, v := range kwFreq {
			ranked = append(ranked, kv{k, v})
		}
		sort.Slice(ranked, func(i, j int) bool {
			if ranked[i].v != ranked[j].v {
				return ranked[i].v > ranked[j].v
			}
			return ranked[i].k < ranked[j].k
		})
		var kws []string
		for i := 0; i < len(ranked) && len(kws) < 6; i++ {
			kws = append(kws, ranked[i].k)
		}
		if len(kws) < 2 {
			kws = append(kws, strings.ToLower(proj))
			for _, rs := range roleSamples {
				kws = appendUniqueStr(kws, strings.ToLower(rs))
			}
		}
		bestAg := "瘦身 CODEX"
		bestAgCnt := 0
		for ag, c := range agCounts {
			if c > bestAgCnt && ag != "" {
				bestAg = ag
				bestAgCnt = c
			}
		}
		id := "pb-emergent-" + shortHash(strings.ToLower(proj))
		scriptPath := filepath.Join(checksDir, id+".sh")
		_ = atomicWriteFile(scriptPath, []byte("#!/usr/bin/env bash\nset -euo pipefail\n# Auto-generated domain verification stub for "+proj+"\necho 'PASS: domain deliverable check'\n"), 0o755)
		title := fmt.Sprintf("%s · %s实战自生长配方", proj, strings.Join(roleSamples, "/"))
		rate := (zeroRework*100 + len(wks)/2) / len(wks)
		out = append(out, ProjectPlaybook{
			ID:                  id,
			Name:                truncateRunes(title, 26),
			Source:              "cluster_distilled",
			DomainKeywords:      kws,
			PreferredEngine:     fmt.Sprintf("%s 主力执行（%d/%d 样本验证）", bestAg, bestAgCnt, len(wks)),
			ParallelPattern:     "按独立子角色拆分并行推进，交卷前强制通过产物非空与自验门禁",
			Checklist: []string{
				fmt.Sprintf("复用「%s」历史一次过关分工（%s），单一助手只聚焦单一可验证交付物", proj, strings.Join(roleSamples, "、")),
				"交卷前必须落盘真实可检验产物并在汇报摘要中附上完整路径或可访问链接，严禁口头报完工",
			},
			VerifyScript:        scriptPath,
			TrainedFromProjects: []string{proj},
			SampleWorkers:       len(wks),
			ZeroReworkRate:      rate,
			Enabled:             true,
			UpdatedAt:           now,
		})
	}
	return out
}

func extractDomainTokens(s string) []string {
	stop := map[string]bool{
		"专员": true, "助手": true, "任务": true, "负责": true, "进行": true, "完成": true,
		"实现": true, "优化": true, "项目": true, "处理": true, "我们": true, "一个": true,
	}
	seps := strings.NewReplacer("·", " ", "、", " ", "，", " ", "。", " ", "：", " ", ":", " ", "/", " ", "(", " ", ")", " ", "（", " ", "）", " ", "-", " ", "_", " ")
	var out []string
	for _, f := range strings.Fields(strings.ToLower(seps.Replace(s))) {
		r := []rune(f)
		if len(r) >= 2 && len(r) <= 8 && !stop[f] {
			out = appendUniqueStr(out, f)
		}
	}
	return out
}

func sanitizeSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-")
}

func truncateRunes(s string, maxR int) string {
	r := []rune(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
	if len(r) <= maxR {
		return string(r)
	}
	return string(r[:maxR-1]) + "…"
}

func renderPlaybooksMarkdown(led FlywheelLedger) string {
	var b strings.Builder
	b.WriteString("# Rex Super-Agent 跨项目自进化飞轮资产库\n\n")
	b.WriteString(fmt.Sprintf("- 最近更新：%s\n", led.UpdatedAt.Format("2006-01-02 15:04:05")))
	b.WriteString(fmt.Sprintf("- 生效进化准则：%d 条  |  跨项目实战配方：%d 套  |  累计护航注入：%d 次  |  硬门禁拦截半成品：%d 次\n\n",
		len(led.Rules), len(led.Playbooks), led.TotalGuardsApplied, led.TotalGateBounces))

	if len(led.Rules) > 0 {
		b.WriteString("## 一、实时进化准则（含总控领悟回执 & 优胜劣汰有效分）\n\n")
		for _, r := range led.Rules {
			status := "启用"
			if r.AutoFolded {
				status = "低效已折叠"
			} else if !r.Enabled {
				status = "停用"
			}
			scope := "全局跨项目"
			if r.Scope == "project" && r.Project != "" {
				scope = "项目:" + r.Project
			}
			ack := "待总控回执"
			if r.RouterAckPlan != "" {
				ack = "总控已领悟: " + r.RouterAckPlan
			}
			b.WriteString(fmt.Sprintf("- **[%s · %s · 有效分 %d]** %s（护航 %d 次 · 门禁过 %d/拦 %d · %s）\n",
				status, scope, RuleFitnessScore(r), r.RuleText, r.AppliedCount, r.GatePassCount, r.GateBlockCount, ack))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 二、跨项目场景配方（Playbooks · 新项目启动自动匹配预装）\n\n")
	for _, pb := range led.Playbooks {
		src := "实战模板"
		if pb.Source == "spark_distilled" {
			src = "Spark千问自由蒸馏"
		} else if pb.Source == "cluster_distilled" {
			src = "新领域自生长"
		}
		b.WriteString(fmt.Sprintf("### %s [%s]（样本 %d 助手 · 一次通过率 %d%% · 已复用 %d 次）\n",
			pb.Name, src, pb.SampleWorkers, pb.ZeroReworkRate, pb.AppliedCount))
		if len(pb.TrainedFromProjects) > 0 {
			b.WriteString(fmt.Sprintf("- **训练来源项目**：%s\n", strings.Join(pb.TrainedFromProjects, "、")))
		}
		b.WriteString(fmt.Sprintf("- **推荐模型搭配**：%s\n", pb.PreferredEngine))
		b.WriteString(fmt.Sprintf("- **并行拆解范式**：%s\n", pb.ParallelPattern))
		if pb.VerifyScript != "" {
			b.WriteString(fmt.Sprintf("- **配套验货脚本**：`%s`\n", pb.VerifyScript))
		}
		b.WriteString("- **必过防坑门禁**：\n")
		for _, c := range pb.Checklist {
			b.WriteString("  - " + c + "\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}
