package superagent

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SelfIterationRecord logs an autonomous self-optimization or code-level evolution cycle
// executed by rex-hub on itself.
type SelfIterationRecord struct {
	ID             string    `json:"id"`
	Time           time.Time `json:"time"`
	Layer          string    `json:"layer"` // "zombie_heal" | "context_slim" | "rule_dedup" | "code_worktree"
	Finding        string    `json:"finding"`
	ActionTaken    string    `json:"action_taken"`
	VerifiedResult string    `json:"verified_result"`
}

// BottleneckFinding represents a concrete architectural or workflow weakness diagnosed from real telemetry.
type BottleneckFinding struct {
	Code           string `json:"code"`
	Severity       string `json:"severity"` // "high" | "medium" | "low"
	Title          string `json:"title"`
	Evidence       string `json:"evidence"`
	SuggestedPatch string `json:"suggested_patch"`
}

// SelfOptimizationReport summarizes one autonomous self-iteration pass.
type SelfOptimizationReport struct {
	Time               time.Time           `json:"time"`
	ZombiesCleaned     []string            `json:"zombies_cleaned,omitempty"`
	RulesDeduplicated  int                 `json:"rules_deduplicated"`
	RulesAutoFolded    int                 `json:"rules_auto_folded"`
	PlaybooksCount     int                 `json:"playbooks_count"`
	CompactAnchorChars int                 `json:"compact_anchor_chars"`
	FullAnchorChars    int                 `json:"full_anchor_chars"`
	Bottlenecks        []BottleneckFinding `json:"bottlenecks,omitempty"`
	ReportPath         string              `json:"report_path"`
}

// RunAutonomousSelfOptimization performs a closed-loop, zero-risk self-optimization pass on the running system:
//  1. Cleans dead/blockless zombie worker entries so they stop polluting 待拍板 and memory recaps;
//  2. Deduplicates near-identical rules and folds low-fitness rules to keep prompt injection lean;
//  3. Audits post-/compact anchor size vs full disk memory size (context budget self-check);
//  4. Diagnoses remaining architectural/approval bottlenecks from real telemetry into SELF_ITERATION.md.
func (r *Runtime) RunAutonomousSelfOptimization(forceDistill bool) (SelfOptimizationReport, error) {
	now := time.Now()
	rep := SelfOptimizationReport{Time: now}

	// 1. Heal stale zombie workers (empty RexBlock or dead pane not present in LiveBlockMap)
	var live map[string]string
	if r.rex != nil {
		live = r.rex.LiveBlockMap()
	}
	r.mu.Lock()
	r.reloadLocked()
	stateChanged := false
	for i := range r.state.Workers {
		w := &r.state.Workers[i]
		if w.Status != WorkerRunning && w.Status != WorkerWaiting {
			continue
		}
		lastT := w.UpdatedAt
		if lastT.IsZero() {
			lastT = w.CreatedAt
		}
		isBlocklessStale := w.RexBlock == "" && (lastT.IsZero() || now.Sub(lastT) >= 90*time.Second)
		isDeadPane := false
		if w.RexBlock != "" && live != nil && len(live) > 0 {
			if _, ok := live[w.RexBlock]; !ok && !lastT.IsZero() && now.Sub(lastT) >= 3*time.Minute {
				isDeadPane = true
			}
		}
		if isBlocklessStale || isDeadPane {
			rep.ZombiesCleaned = append(rep.ZombiesCleaned, fmt.Sprintf("%s(%s)", w.Codename, w.Role))
			w.DecisionNeeded = ""
			w.LastPermPrompt = ""
			w.RexBlock = ""
			if strings.TrimSpace(w.Summary) != "" {
				w.Status = WorkerDone
			} else {
				w.Status = WorkerFailed
				w.Summary = "自迭代巡检：已自动回收无存活窗格的历史残留记录"
			}
			w.UpdatedAt = now
			if r.canvas != nil {
				r.canvas.CloseNodeByCodename(w.Codename)
			}
			stateChanged = true
		}
	}
	if stateChanged {
		r.saveLocked()
	}
	r.mu.Unlock()

	// 2. Deduplicate overlapping rules & auto-fold low-fitness rules
	var newRecords []SelfIterationRecord
	if len(rep.ZombiesCleaned) > 0 {
		newRecords = append(newRecords, SelfIterationRecord{
			ID:             newID("iter"),
			Time:           now,
			Layer:          "zombie_heal",
			Finding:        fmt.Sprintf("检测到 %d 个无存活窗格的历史残留任务占用待拍板与主记忆：%s", len(rep.ZombiesCleaned), strings.Join(rep.ZombiesCleaned, "、")),
			ActionTaken:    "自动清理运行态死账并归档，释放待拍板与记忆恢复体积",
			VerifiedResult: "运行态与待拍板已归零对齐真实存活窗格",
		})
	}

	_, err := r.saveFlywheel(func(led *FlywheelLedger) error {
		// Deduplicate rules with >=80% token overlap within the same scope
		var kept []LearnedRule
		for _, rl := range led.Rules {
			mergedIntoExisting := false
			for j := range kept {
				if kept[j].Scope == rl.Scope && strings.EqualFold(kept[j].Project, rl.Project) && kept[j].Kind == rl.Kind {
					if ruleTokenSimilarity(kept[j].RuleText, rl.RuleText) >= 0.82 {
						kept[j].AppliedCount += rl.AppliedCount
						kept[j].EffectivePassCount += rl.EffectivePassCount
						kept[j].GatePassCount += rl.GatePassCount
						kept[j].GateBlockCount += rl.GateBlockCount
						if kept[j].RouterAckPlan == "" && rl.RouterAckPlan != "" {
							kept[j].RouterAckPlan = rl.RouterAckPlan
							kept[j].RouterAckAt = rl.RouterAckAt
						}
						rep.RulesDeduplicated++
						mergedIntoExisting = true
						break
					}
				}
			}
			if !mergedIntoExisting {
				// Auto-fold low-fitness noisy rules
				if rl.Enabled && !rl.AutoFolded && rl.AppliedCount >= 5 && rl.PostInjectReworkCount >= 3 && RuleFitnessScore(rl) < 55 {
					rl.AutoFolded = true
					rl.Enabled = false
					rep.RulesAutoFolded++
				}
				kept = append(kept, rl)
			}
		}
		led.Rules = kept
		if rep.RulesDeduplicated > 0 || rep.RulesAutoFolded > 0 {
			newRecords = append(newRecords, SelfIterationRecord{
				ID:             newID("iter"),
				Time:           now,
				Layer:          "rule_dedup",
				Finding:        fmt.Sprintf("发现 %d 条语义重复准则、%d 条低效高返工准则", rep.RulesDeduplicated, rep.RulesAutoFolded),
				ActionTaken:    "自动合并重复条目并折叠低效准则，维持 Top-4 精锐注入预算",
				VerifiedResult: fmt.Sprintf("当前精简为 %d 条有效准则", len(kept)),
			})
		}
		if len(newRecords) > 0 {
			led.SelfIterations = append(led.SelfIterations, newRecords...)
			if len(led.SelfIterations) > 50 {
				led.SelfIterations = led.SelfIterations[len(led.SelfIterations)-50:]
			}
			led.TotalSelfOptimized += len(newRecords)
		}
		led.LastSelfIteratedAt = now
		rep.PlaybooksCount = len(led.Playbooks)
		return nil
	})
	if err != nil {
		return rep, err
	}

	if forceDistill {
		led, _, _ := r.DistillPlaybooksFromHistory()
		rep.PlaybooksCount = len(led.Playbooks)
	}

	// 3. Measure compact vs full anchor size and diagnose system bottlenecks
	rep.FullAnchorChars = len([]rune(r.BuildAnchorSummary()))
	rep.CompactAnchorChars = len([]rune(r.BuildCompactRouterAnchor()))
	rep.Bottlenecks = r.DiagnoseSystemBottlenecks()

	mdPath := filepath.Join(r.flywheelDir(), "SELF_ITERATION.md")
	rep.ReportPath = mdPath
	_ = atomicWriteFile(mdPath, []byte(r.renderSelfIterationMarkdown(rep)), 0o644)
	return rep, nil
}

// DiagnoseSystemBottlenecks analyzes real telemetry across events, frictions, and workers to identify
// concrete code/config improvements rex-hub itself can iterate on next.
func (r *Runtime) DiagnoseSystemBottlenecks() []BottleneckFinding {
	st := r.Snapshot()
	led := r.LoadFlywheel()
	var findings []BottleneckFinding

	// 1. Scan repeated approval friction on non-destructive commands
	permFreq := map[string]int{}
	for _, ev := range st.Events {
		if ev.Kind == EventDecisionNeeded && strings.Contains(ev.Summary, "等命令授权：") {
			idx := strings.Index(ev.Summary, "等命令授权：")
			cmd := strings.TrimSpace(ev.Summary[idx+len("等命令授权："):])
			if dot := strings.Index(cmd, "。"); dot > 0 {
				cmd = cmd[:dot]
			}
			fields := strings.Fields(cmd)
			if len(fields) >= 2 && !isHardDeniedCommand(cmd) {
				prefix := fields[0] + " " + fields[1]
				permFreq[prefix]++
			}
		}
	}
	for prefix, cnt := range permFreq {
		if cnt >= 2 && !r.MatchesLearnedAutoApprove(prefix) {
			findings = append(findings, BottleneckFinding{
				Code:           "repeated_safe_approval",
				Severity:       "medium",
				Title:          fmt.Sprintf("本地命令前缀 `%s` 重复触发人工授权 %d 次", prefix, cnt),
				Evidence:       fmt.Sprintf("在 BusEvents 中累计拦截 %d 次且未命中高危红线", cnt),
				SuggestedPatch: fmt.Sprintf("可自动执行 `rex-hub sa learn --kind auto_approve --approve-prefix %q` 免除重复打扰", prefix),
			})
		}
	}

	// 2. Scan un-acknowledged rules
	unacked := 0
	for _, rl := range led.Rules {
		if rl.Enabled && !rl.AutoFolded && rl.Kind != "auto_approve" && rl.RouterAckPlan == "" {
			unacked++
		}
	}
	if unacked > 0 {
		findings = append(findings, BottleneckFinding{
			Code:           "unacked_active_rules",
			Severity:       "low",
			Title:          fmt.Sprintf("有 %d 条启用准则尚未获取当前 #00 总控对话的领悟回执", unacked),
			Evidence:       "多见于历史预置准则或新开总控会话后尚未热同步",
			SuggestedPatch: "在中控室 `自进化` 面板选中对应准则按 `s` 键，或在总控启动时自动批量同步未回执准则",
		})
	}

	// 3. Scan multi-steer rework hotspots across workers
	reworkRoles := map[string]int{}
	for _, w := range st.Workers {
		if w.SteerCount >= 2 {
			reworkRoles[w.Role] += w.SteerCount
		}
	}
	for role, cnt := range reworkRoles {
		findings = append(findings, BottleneckFinding{
			Code:           "rework_hotspot",
			Severity:       "high",
			Title:          fmt.Sprintf("角色「%s」存在高频返工摩擦（累计追单 %d 次）", role, cnt),
			Evidence:       "单一提示词约束不足以一次性兜底输出质量",
			SuggestedPatch: "在 `ValidateCompletionGate` 或 `~/.config/rex/flywheel/checks/` 中为该类产物增加自动化结构/视觉预检脚本",
		})
	}

	sort.SliceStable(findings, func(i, j int) bool {
		rank := map[string]int{"high": 3, "medium": 2, "low": 1}
		return rank[findings[i].Severity] > rank[findings[j].Severity]
	})
	return findings
}

// resolveSelfRepoDir locates the local RexHarness source repository via REX_HARNESS_REPO
// or common local developer paths (`~/projects/rex-harness`).
func resolveSelfRepoDir(home string) string {
	if env := strings.TrimSpace(os.Getenv("REX_HARNESS_REPO")); env != "" {
		return env
	}
	for _, cand := range []string{
		filepath.Join(home, "projects", "rex-harness"),
		filepath.Join(home, "rex-harness"),
	} {
		if _, err := os.Stat(filepath.Join(cand, "go.mod")); err == nil {
			return cand
		}
	}
	return filepath.Join(home, "projects", "rex-harness")
}

// TriggerCodeSelfEvolution snapshots `~/.local/bin/rex-harness` (or `rex-hub`) to `.prev` (for 1-second atomic rollback)
// and dispatches an isolated `codex --worktree` self-evolution engineer on RexHarness's own Go codebase
// to implement and unit-test the top diagnosed architectural improvement!
func (r *Runtime) TriggerCodeSelfEvolution(focusHint string) (WorkerTask, string, error) {
	home, _ := os.UserHomeDir()
	repoDir := resolveSelfRepoDir(home)
	if _, err := os.Stat(filepath.Join(repoDir, "go.mod")); err != nil {
		return WorkerTask{}, "", fmt.Errorf("未找到 rex-harness 源码仓库：%s（可通过 REX_HARNESS_REPO 指定）", repoDir)
	}

	// 1. Atomic backup of live binary for instant rollback protection
	binPath := filepath.Join(home, ".local", "bin", "rex-harness")
	if _, err := os.Stat(binPath); err != nil {
		binPath = filepath.Join(home, ".local", "bin", "rex-hub")
	}
	backupPath := binPath + ".prev"
	if err := copyFileAtomic(binPath, backupPath, 0o755); err != nil && !os.IsNotExist(err) {
		return WorkerTask{}, "", fmt.Errorf("备份现版二进制失败：%w", err)
	}

	// 2. Gather real telemetry bottlenecks
	rep, _ := r.RunAutonomousSelfOptimization(false)
	targetBrief := strings.TrimSpace(focusHint)
	if targetBrief == "" {
		if len(rep.Bottlenecks) > 0 {
			var items []string
			for i := 0; i < len(rep.Bottlenecks) && i < 2; i++ {
				b := rep.Bottlenecks[i]
				items = append(items, fmt.Sprintf("[%s] %s（证据：%s；建议：%s）", b.Code, b.Title, b.Evidence, b.SuggestedPatch))
			}
			targetBrief = "根据本机真实运行遥测诊断出的系统短板进行源码级自迭代优化：" + strings.Join(items, "；")
		} else {
			targetBrief = "巡检 rex-hub internal/superagent 的门禁校验、慢任务诊断与异常自愈逻辑，补充一处最小高价值优化与对应单元测试"
		}
	}

	taskPrompt := fmt.Sprintf(
		"%s。严格安全规范：1) 你运行在独立 git worktree 分支中，只做最小精准代码改动并补齐 *_test.go 单元测试；2) 必须实跑 `go test -count=1 ./...` 与 `go build -o ./rex-hub-candidate .` 确保 100%% 编译单测全绿；3) 严禁直接覆盖 ~/.local/bin/rex-hub 线上二进制，交卷汇报中写明 worktree 分支名、优化点、单测输出与一键合入命令，供老板审阅放行。",
		targetBrief,
	)

	wt, err := r.DispatchWorker(DispatchRequest{
		Role:     "系统自迭代架构师",
		Agent:    "codex",
		Project:  "rex-hub",
		Cwd:      repoDir,
		Task:     taskPrompt,
		Worktree: true,
	})
	if err != nil {
		return WorkerTask{}, backupPath, err
	}

	_, _ = r.saveFlywheel(func(led *FlywheelLedger) error {
		led.SelfIterations = append(led.SelfIterations, SelfIterationRecord{
			ID:             newID("iter"),
			Time:           time.Now(),
			Layer:          "code_worktree",
			Finding:        targetBrief,
			ActionTaken:    fmt.Sprintf("已备份 rex-hub.prev 并在独立 worktree 派发 %s (%s) 编写补丁与单测", wt.Codename, wt.WorktreeBranch),
			VerifiedResult: "等待 worktree 单测全绿交卷",
		})
		led.TotalSelfOptimized++
		return nil
	})
	return wt, backupPath, nil
}

// RollbackSelfEvolutionBinary atomically restores `~/.local/bin/rex-hub.prev` -> `~/.local/bin/rex-hub`.
func RollbackSelfEvolutionBinary() (string, error) {
	home, _ := os.UserHomeDir()
	binPath := filepath.Join(home, ".local", "bin", "rex-hub")
	backupPath := binPath + ".prev"
	info, err := os.Stat(backupPath)
	if err != nil || info.Size() == 0 {
		return "", fmt.Errorf("未找到可回滚的备份二进制：%s", backupPath)
	}
	if err := copyFileAtomic(backupPath, binPath, 0o755); err != nil {
		return "", err
	}
	return binPath, nil
}

func copyFileAtomic(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	return atomicWriteFile(dst, data, perm)
}

func ruleTokenSimilarity(a, b string) float64 {
	na := normalizeRuleSignature(a)
	nb := normalizeRuleSignature(b)
	if na == nb {
		return 1.0
	}
	setA := runeBigrams(na)
	setB := runeBigrams(nb)
	if len(setA) == 0 || len(setB) == 0 {
		return 0
	}
	inter := 0
	union := len(setA)
	for g := range setB {
		if setA[g] {
			inter++
		} else {
			union++
		}
	}
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func runeBigrams(s string) map[string]bool {
	var clean []rune
	for _, r := range s {
		if r == ' ' || r == '，' || r == '。' || r == '：' || r == ':' || r == '；' || r == '、' {
			continue
		}
		clean = append(clean, r)
	}
	out := make(map[string]bool, len(clean))
	if len(clean) == 1 {
		out[string(clean)] = true
		return out
	}
	for i := 0; i < len(clean)-1; i++ {
		out[string(clean[i:i+2])] = true
	}
	return out
}

func (r *Runtime) renderSelfIterationMarkdown(rep SelfOptimizationReport) string {
	var b strings.Builder
	b.WriteString("# Rex Super-Agent 系统自迭代与自瘦身报告\n\n")
	b.WriteString(fmt.Sprintf("- 巡检时间：%s\n", rep.Time.Format("2006-01-02 15:04:05")))
	b.WriteString(fmt.Sprintf("- 对话窗口恢复体积对比：旧版全量复盘 **%d 字** ➔ 现版单行指针 **%d 字**（节省 **%d%%** 窗口占用）\n",
		rep.FullAnchorChars, rep.CompactAnchorChars,
		max(0, 100-rep.CompactAnchorChars*100/max(1, rep.FullAnchorChars))))
	b.WriteString(fmt.Sprintf("- 本轮自动清理残留僵尸会话：%d 个  |  合并重复规则：%d 条  |  自动淘汰低效规则：%d 条\n\n",
		len(rep.ZombiesCleaned), rep.RulesDeduplicated, rep.RulesAutoFolded))

	if len(rep.ZombiesCleaned) > 0 {
		b.WriteString("## 一、本轮自动自愈项\n\n")
		for _, z := range rep.ZombiesCleaned {
			b.WriteString("- 已自动回收无存活窗格的历史残留任务：" + z + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## 二、真实遥测自诊断待进化点（供 `rex-hub sa flywheel evolve --code` 靶向迭代）\n\n")
	if len(rep.Bottlenecks) == 0 {
		b.WriteString("- 当前运行态无高频审批卡点、无死账残留、所有准则均处于健康水位。\n")
	} else {
		for _, f := range rep.Bottlenecks {
			b.WriteString(fmt.Sprintf("- **[%s · %s]** %s\n  - 遥测证据：%s\n  - 迭代方向：%s\n",
				strings.ToUpper(f.Severity), f.Code, f.Title, f.Evidence, f.SuggestedPatch))
		}
	}
	return b.String()
}
