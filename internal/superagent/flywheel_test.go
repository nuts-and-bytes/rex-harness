package superagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestThreeSpeedFlywheelEndToEnd(t *testing.T) {
	r := newTestRuntime(t)
	now := time.Now()

	// Seed Project A ("bilingual-portal") + an uncovered emergent domain ("quant-backtest")
	r.state.RunID = "2026-12-07-120000"
	r.state.Router.StartedAt = now.Add(-2 * time.Hour)
	r.state.Workers = []WorkerTask{
		{
			ID: "w1", Codename: "#01", Role: "全站双语前端精修与首屏网格专员", Agent: "agy",
			Project: "bilingual-portal", Task: "修复中英双语页面、首屏卡片网格与图标本地化",
			Summary: "双语与首屏网格通过 1440px/390px 验货", Status: WorkerDone, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "w2", Codename: "#02", Role: "全库论文Spark千问4质检与补图专员", Agent: "codex",
			Project: "bilingual-portal", Task: "调用 Spark 本地模型千问4 跑全库批处理质检与图解补齐",
			Summary: "前50篇画廊过关后后台断点续跑全库", Status: WorkerDone, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "w3", Codename: "#03", Role: "香港公网只读体检与原子上线专员", Agent: "codex",
			Project: "bilingual-portal", Task: "执行香港公网只读体检、备份回滚与原子上线部署",
			Summary: "公网 4845 个地址全部 200 且回滚包就绪", Status: WorkerDone, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "w4", Codename: "#04", Role: "工作台页面精修专员", Agent: "agy",
			Project: "bilingual-portal", Task: "精修工作台页面",
			RexBlock: "blk-live-4", Status: WorkerRunning, CreatedAt: now, UpdatedAt: now,
		},
		// Brand-new uncovered domain ("quant-backtest") to verify open-domain emergent Playbook synthesis!
		{
			ID: "wq1", Codename: "#05", Role: "因子回测滑点校准专员", Agent: "codex",
			Project: "quant-backtest", Task: "计算高频夏普比率与撮合滑点矩阵",
			Summary: "滑点校准完成", Status: WorkerDone, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "wq2", Codename: "#06", Role: "仓位风控回撤压测专员", Agent: "codex",
			Project: "quant-backtest", Task: "执行极端行情最大回撤与滑点风控压测",
			Summary: "风控压测完成", Status: WorkerDone, CreatedAt: now, UpdatedAt: now,
		},
	}
	r.saveLocked()

	// 1. Speed 1: Instant hot-rule learning + Chief Bot comprehension receipt (`AckRuleComprehension`)
	rule, _, err := r.LearnRule(LearnRequest{
		Scope:    "global",
		Kind:     "guardrail",
		RuleText: "所有双语卡片标题禁止超过两行，手机 390px 必检横向滚动条",
		HotSync:  false,
	})
	if err != nil || rule.ID == "" {
		t.Fatalf("LearnRule failed: %v", err)
	}
	acked, err := r.AckRuleComprehension(rule.ID, "每次派发前端/双语卡片任务必附两行截断与 390px 防溢出门禁")
	if err != nil || acked.RouterAckPlan == "" || acked.RouterAckAt.IsZero() {
		t.Fatalf("AckRuleComprehension failed: %v, acked=%+v", err, acked)
	}

	// Dynamic safe command learning (with hardDeny intact)
	_, _, err = r.LearnRule(LearnRequest{
		Scope:             "global",
		Kind:              "auto_approve",
		AutoApprovePrefix: "just test-ui",
	})
	if err != nil {
		t.Fatalf("LearnRule auto_approve failed: %v", err)
	}
	if !r.isSafeOrLearnedAutoApprove("just test-ui --fast") {
		t.Fatalf("expected learned safe command prefix 'just test-ui' to be auto-approved")
	}
	if r.isSafeOrLearnedAutoApprove("just test-ui && rm -rf /Users/dev/important") {
		t.Fatalf("expected hardDeny to block destructive rm even when combined with learned prefix")
	}

	// 2. Implicit preference learning (without user saying "remember this")
	imp := r.ObserveImplicitFeedback("artifact_revision", "bilingual-portal", "#46", "所有行业图解底色统一对齐官网暖纸色，禁止使用深黑背景")
	if imp == nil || imp.Source != "implicit_feedback" {
		t.Fatalf("expected ObserveImplicitFeedback to learn reusable quality standard, got %+v", imp)
	}

	// 3. Speed 2: Repeated rework friction (>=2 steers) auto-induces a project guardrail
	_ = r.SteerWorker("#04", "调整圆角")
	_ = r.SteerWorker("#04", "补齐手机端 390px 抽屉顶栏高度对齐")
	ledAfterSteer := r.LoadFlywheel()
	foundAutoFriction := false
	for _, rl := range ledAfterSteer.Rules {
		if rl.Source == "auto_friction" && rl.Project == "bilingual-portal" {
			foundAutoFriction = true
			promoted, err := r.PromoteRuleToGlobal(rl.ID)
			if err != nil || promoted.Scope != "global" {
				t.Fatalf("PromoteRuleToGlobal failed: %v", err)
			}
			break
		}
	}
	if !foundAutoFriction {
		t.Fatalf("expected >=2 steers to automatically induce an auto_friction guardrail")
	}

	// Mid-flight 4s screen probe catches Python SSL trap & repeated traceback loops
	sig, heal, _ := DetectMidFlightScreenFriction(WorkerTask{Codename: "#04"}, "urllib.error.URLError: <urlopen error [SSL: CERTIFICATE_VERIFY_FAILED]>")
	if sig != "py_ssl_cert" || !strings.Contains(heal, "curl") {
		t.Fatalf("expected mid-flight probe to catch SSL cert error, got sig=%q heal=%q", sig, heal)
	}
	loopSnap := strings.Repeat("Traceback (most recent call last):\n  File \"x.py\", line 1\n", 3)
	if sig2, _, _ := DetectMidFlightScreenFriction(WorkerTask{Codename: "#04"}, loopSnap); !strings.HasPrefix(sig2, "trace_loop_") {
		t.Fatalf("expected mid-flight probe to catch >=3 traceback loop, got %q", sig2)
	}

	// Proactive overscoped serial detection
	overscoped := WorkerTask{
		Codename: "#09",
		Role:     "全栈大包揽专员",
		Task:     strings.Repeat("1. 先做竞品调研与红队分析；2. 修改后端 Go 接口与数据库索引 schema；3. 重写前端 HTML/CSS 页面组件；4. 直接执行香港公网部署上线与回滚校验。", 6),
	}
	if advice := DetectOverscopedSerialTask(overscoped, 1); advice == "" {
		t.Fatalf("expected overscoped multi-track serial task to trigger proactive parallelization advice")
	}

	// 4. Speed 3: Cross-project Playbook distillation + Open-Domain emergent Playbook synthesis!
	distilled, samples, err := r.DistillPlaybooksFromHistory()
	if err != nil {
		t.Fatalf("DistillPlaybooksFromHistory failed: %v", err)
	}
	if samples < 5 || len(distilled.Playbooks) < 4 {
		t.Fatalf("expected >=4 distilled playbooks (including emergent quant-backtest), got samples=%d playbooks=%d", samples, len(distilled.Playbooks))
	}
	foundEmergent := false
	for _, pb := range distilled.Playbooks {
		if pb.Source == "cluster_distilled" || strings.Contains(pb.Name, "quant-backtest") {
			foundEmergent = true
			if pb.VerifyScript == "" {
				t.Fatalf("expected emergent playbook to generate executable VerifyScript")
			}
		}
	}
	if !foundEmergent {
		t.Fatalf("expected open-domain emergent playbook for uncovered project 'quant-backtest'")
	}

	// Dispatch a task in a BRAND-NEW project ("new-saas-site") and verify Top-K rule + Playbook injection
	newProjWorker := WorkerTask{
		ID:        "w-next-1",
		Codename:  "#07",
		Role:      "新项目双语首屏预览页专员",
		Project:   "new-saas-site",
		Task:      "产出新 SaaS 网站双语首屏预览页 .html 并完成视觉精修",
		Status:    WorkerRunning,
		CreatedAt: now,
		UpdatedAt: now,
	}
	injected, ruleIDs := r.PrepareDispatchEvolution(newProjWorker)
	if !strings.Contains(injected, "自进化必守准则") || !strings.Contains(injected, "跨项目飞轮经验") || len(ruleIDs) == 0 {
		t.Fatalf("expected Project B worker to inherit both global rules and Project A's distilled Playbook, got: %s", injected)
	}

	// 5. Pre-Completion Hard Gate: bounces half-baked completion without real HTML artifact, passes once written!
	r.enforceGateInTest = true
	newProjWorker.InjectedRuleIDs = ruleIDs
	r.state.Workers = append(r.state.Workers, newProjWorker)
	r.saveLocked()

	// Attempt 1: Claims completion with NO HTML file -> MUST BOUNCE back to WorkerRunning!
	ev1, err := r.ReportEvent(ReportRequest{
		WorkerID: "w-next-1",
		Kind:     EventCompleted,
		Summary:  "我已经做好了双语预览页，效果很好",
	})
	if err != nil {
		t.Fatalf("ReportEvent attempt 1 failed: %v", err)
	}
	if ev1.Kind != EventProgress || !strings.Contains(ev1.Summary, "硬门禁打回自修") {
		t.Fatalf("expected completion without deliverable path to be bounced by hard gate, got %+v", ev1)
	}
	snapAfterBounce := r.Snapshot()
	lastW := snapAfterBounce.Workers[len(snapAfterBounce.Workers)-1]
	if lastW.Status != WorkerRunning || lastW.GateBounceCount != 1 {
		t.Fatalf("expected bounced worker to remain WorkerRunning with GateBounceCount=1, got %+v", lastW)
	}

	// Attempt 2: Writes valid HTML deliverable and attaches path -> MUST PASS!
	htmlPath := filepath.Join(t.TempDir(), "preview.html")
	if err := os.WriteFile(htmlPath, []byte("<!doctype html><html><body><h1>Bilingual Dev Portal Preview</h1><p>Valid deliverable verified.</p></body></html>"), 0o644); err != nil {
		t.Fatalf("write html failed: %v", err)
	}
	ev2, err := r.ReportEvent(ReportRequest{
		WorkerID:  "w-next-1",
		Kind:      EventCompleted,
		Summary:   "双语预览页已落盘并通过自验：" + htmlPath,
		Artifacts: []string{htmlPath},
	})
	if err != nil || ev2.Kind != EventCompleted {
		t.Fatalf("expected valid HTML deliverable to pass Pre-Completion Hard Gate, got ev=%+v err=%v", ev2, err)
	}
	finalLed := r.LoadFlywheel()
	if finalLed.TotalGateBounces < 1 {
		t.Fatalf("expected TotalGateBounces >= 1 in flywheel ledger, got %d", finalLed.TotalGateBounces)
	}
}

func TestAutonomousSelfOptimizationAndSlimAnchor(t *testing.T) {
	r := newTestRuntime(t)
	staleTime := time.Now().Add(-4 * time.Hour)
	now := time.Now()

	// Seed 2 stale blockless zombies (#16 waiting, #34 running) + 1 live running worker (#47)
	r.state.Workers = []WorkerTask{
		{
			ID: "wz1", Codename: "#16", Role: "旧前端升级专员", Agent: "agy",
			Project: "bilingual-portal", Status: WorkerWaiting, DecisionNeeded: "历史旧待拍板",
			RexBlock: "", CreatedAt: staleTime, UpdatedAt: staleTime,
		},
		{
			ID: "wz2", Codename: "#34", Role: "旧图解专员", Agent: "agy",
			Project: "bilingual-portal", Status: WorkerRunning,
			RexBlock: "", CreatedAt: staleTime, UpdatedAt: staleTime,
		},
		{
			ID: "wlive", Codename: "#47", Role: "行业深度信息图专员", Agent: "agy",
			Project: "bilingual-portal", Status: WorkerRunning,
			RexBlock: "block:live-47", CreatedAt: now, UpdatedAt: now,
		},
	}
	r.saveLocked()

	_, _ = r.UpdateProjectMemory(MemoryUpdate{
		Project:     "bilingual-portal",
		Goal:        "打造双语官网与日报体系",
		Decisions:   []string{strings.Repeat("这是一段非常长的历史阶段决策记录摘要；", 20)},
		Constraints: []string{strings.Repeat("严禁触碰核心生产知识库与定时任务红线；", 15)},
	})

	// Seed two near-identical overlapping rules
	_, _, _ = r.LearnRule(LearnRequest{Scope: "global", Kind: "guardrail", RuleText: "所有双语页面卡片标题禁止超过两行并检查手机 390px 宽度"})
	_, _, _ = r.LearnRule(LearnRequest{Scope: "global", Kind: "guardrail", RuleText: "所有双语页面卡片标题禁止超过两行并且检查手机 390px 宽度"})

	rep, err := r.RunAutonomousSelfOptimization(false)
	if err != nil {
		t.Fatalf("RunAutonomousSelfOptimization failed: %v", err)
	}
	if len(rep.ZombiesCleaned) != 2 {
		t.Fatalf("expected 2 blockless zombies (#16, #34) cleaned, got %v", rep.ZombiesCleaned)
	}
	if rep.RulesDeduplicated < 1 {
		t.Fatalf("expected overlapping rules to be deduplicated, got %d", rep.RulesDeduplicated)
	}
	if rep.CompactAnchorChars >= 160 || rep.CompactAnchorChars >= rep.FullAnchorChars/3 {
		t.Fatalf("expected compact anchor (<160 chars) to be dramatically smaller than full anchor (%d vs %d)",
			rep.CompactAnchorChars, rep.FullAnchorChars)
	}
	led := r.LoadFlywheel()
	if len(led.SelfIterations) == 0 {
		t.Fatalf("expected autonomous self-optimization to record SelfIterations in ledger")
	}
}

func TestObserveImplicitFeedbackFiltersOneOffSteers(t *testing.T) {
	r := newTestRuntime(t)

	noisyCases := []string{
		"确认批准：请沿用此前固定了主机指纹的香港连接建立临时 SSH 别名（严格核验主机指纹，严禁使用 sudo），立即完成后续公网切换闭环",
		"澄清：刚才那条公网切换指令是只给 #59（30篇首批上线）的，与你无关！你（#58）绝对不要碰香港公网",
		"老板已审阅 Dia 里的 2x 对比页并拍板「清晰度可以」，正式批准上线！请你完成当前 final package replay",
		"先拉一下最新代码再跑一下单测看看结果",
	}
	for _, msg := range noisyCases {
		if got := r.ObserveImplicitFeedback("corrective_steer", "humandata-club", "#59", msg); got != nil {
			t.Fatalf("expected one-off steer %q to be filtered out, but learned rule %+v", msg, got)
		}
	}

	// Human-curated RSI: corrective_steer logs a candidate_rule friction without auto-mutating active rules
	reusable := r.ObserveImplicitFeedback("corrective_steer", "humandata-club", "#60", "以后所有项目生成图解时严禁使用低清缩略图拉伸，必须直出 2x 高清资源")
	if reusable != nil {
		t.Fatalf("expected corrective_steer to log candidate_rule instead of silently adding active rule, got %+v", reusable)
	}
	led := r.LoadFlywheel()
	foundCand := false
	for _, fr := range led.Frictions {
		if fr.Kind == "candidate_rule" && strings.Contains(fr.Detail, "低清缩略图") {
			foundCand = true
			break
		}
	}
	if !foundCand {
		t.Fatalf("expected candidate_rule friction to be logged for human curation, got %+v", led.Frictions)
	}
}

func TestDiagnoseRecurringSystemFaults(t *testing.T) {
	r := newTestRuntime(t)
	now := time.Now()
	r.state.Events = []BusEvent{
		{Time: now.Add(-10 * time.Minute), Kind: EventWatchdogAlert, Summary: "#59 窗格异常退出"},
		{Time: now.Add(-5 * time.Minute), Kind: EventWatchdogAlert, Summary: "#60 窗格异常退出"},
		{Time: now.Add(-3 * time.Minute), Kind: EventWorkerIdle, Summary: "#59 空闲漏推完工回执"},
		{Time: now.Add(-2 * time.Minute), Kind: EventWorkerIdle, Summary: "#60 空闲漏推完工回执"},
		{Time: now.Add(-30 * time.Hour), Kind: EventFailed, Summary: "old failure outside 24h"},
		{Time: now.Add(-1 * time.Minute), Kind: EventFailed, Summary: "single recent failure"},
	}
	r.saveLocked()

	findings := r.DiagnoseSystemBottlenecks()
	foundCodes := map[string]BottleneckFinding{}
	for _, f := range findings {
		foundCodes[f.Code] = f
	}
	if wd, ok := foundCodes["recurring_watchdog_alert"]; !ok || wd.Severity != "high" || !strings.Contains(wd.SuggestedPatch, "evolve --code") {
		t.Fatalf("expected high recurring_watchdog_alert finding, got %+v", findings)
	}
	if wi, ok := foundCodes["recurring_worker_idle"]; !ok || wi.Severity != "high" {
		t.Fatalf("expected high recurring_worker_idle finding, got %+v", findings)
	}
	if _, ok := foundCodes["recurring_worker_failed"]; ok {
		t.Fatalf("did not expect recurring_worker_failed with only 1 event inside 24h: %+v", findings)
	}

	// Setting FaultWatermarkAt to now should clear historical pre-fix recurring faults
	_, _ = r.saveFlywheel(func(l *FlywheelLedger) error {
		l.FaultWatermarkAt = now
		return nil
	})
	postWatermark := r.DiagnoseSystemBottlenecks()
	for _, f := range postWatermark {
		if strings.HasPrefix(f.Code, "recurring_") {
			t.Fatalf("expected pre-watermark recurring faults to be suppressed, got %+v", f)
		}
	}
}

func TestProactiveDiscoveryPulseConditionsAndCooldown(t *testing.T) {
	r := newTestRuntime(t)
	now := time.Now()
	r.state.Workers = []WorkerTask{
		{
			ID: "w-done-60", Codename: "#60", Role: "全站Retina高清与91篇本地预演专员", Agent: "codex",
			Project: "humandata-club", Status: WorkerDone, Summary: "518篇论文和91篇行业文章已升级，另2篇保留人工复核",
			CreatedAt: now.Add(-20 * time.Minute), UpdatedAt: now.Add(-6 * time.Minute),
		},
	}
	r.saveLocked()

	// Should NOT fire if workers are still active
	if _, _, _, ok := r.buildProactiveDiscoveryPrompt(now, 1, 0); ok {
		t.Fatalf("expected proactive discovery not to fire while workers are active")
	}

	// Should fire when idle, no open todos, and last done is 6m ago
	proj, doneID, prompt, ok := r.buildProactiveDiscoveryPrompt(now, 0, 0)
	if !ok || proj != "humandata-club" || doneID != "w-done-60" ||
		!strings.Contains(prompt, "人机双向复盘") ||
		!strings.Contains(prompt, "给老板的协同反馈") ||
		!strings.Contains(prompt, "拓展 Know-How") ||
		!strings.Contains(prompt, "4路分流落地清单") ||
		!strings.Contains(prompt, "co-evolve") {
		t.Fatalf("expected co-evolution proactive discovery prompt with 4-way routing, got ok=%v proj=%q doneID=%q prompt=%q", ok, proj, doneID, prompt)
	}

	// Record milestone + cooldown -> should NOT fire again for the same milestone
	_, _ = r.saveFlywheel(func(l *FlywheelLedger) error {
		l.LastProactiveDoneID = map[string]string{proj: doneID}
		l.LastProactiveDiscovery = map[string]time.Time{proj: now}
		return nil
	})
	if _, _, _, ok := r.buildProactiveDiscoveryPrompt(now.Add(10*time.Minute), 0, 0); ok {
		t.Fatalf("expected proactive discovery to respect per-milestone dedup and 45m cooldown")
	}
}



