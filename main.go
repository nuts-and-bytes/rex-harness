package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/nuts-and-bytes/rex-harness/internal/canvas"
	"github.com/nuts-and-bytes/rex-harness/internal/rexctl"
	"github.com/nuts-and-bytes/rex-harness/internal/server"
	"github.com/nuts-and-bytes/rex-harness/internal/superagent"
	"github.com/nuts-and-bytes/rex-harness/internal/ui"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "roster":
			runRosterCLI(os.Args[2:])
			return
		case "sa":
			runSuperAgentCLI(os.Args[2:])
			return
		case "project":
			runProjectCLI(os.Args[2:])
			return
		}
	}

	dock := flag.Bool("dock", false, "run in docked left-sidebar mode (stays open)")
	tab := flag.Bool("tab", false, "run as a pinned top-bar tab (full dual-pane view, stays open)")
	control := flag.Bool("control", false, "run as embedded Stone's Control Room inside Rex")
	floating := flag.Bool("floating", false, "run in floating overlay mode (closes after opening a session)")
	serve := flag.Bool("serve", false, "run local HTTP API server for RexStudio macOS Liquid Glass app")
	addr := flag.String("addr", "127.0.0.1:19420", "listen address for --serve mode")
	flag.Parse()

	if *serve {
		srv := server.New()
		if err := srv.Start(*addr); err != nil {
			fmt.Fprintf(os.Stderr, "rex-hub serve error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	mode := ui.ModeFloating
	if *control {
		mode = ui.ModeControlRoom
		_, _, _ = superagent.StartSupervisorDaemon("")
	} else if *tab {
		mode = ui.ModeTab
	} else if *dock && !*floating {
		mode = ui.ModeDock
	}

	app := ui.NewApp(mode)
	p := tea.NewProgram(
		app,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
	)
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "rex-hub error: %v\n", err)
		os.Exit(1)
	}
}

func runSuperAgentCLI(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: rex-hub sa <register-router|dispatch|report|steer|status> [flags]")
		return
	}
	sub := args[0]
	rest := args[1:]
	if sub == "codex-stop" {
		// A failed receipt must never hold Codex open or restart the turn.
		r := superagent.NewRuntime(nil, nil)
		_ = r.RecordCodexStop(os.Getenv("REX_BLOCK"), os.Stdin)
		return
	}
	rex := rexctl.New()
	eng := canvas.NewEngine(rex)
	rt := superagent.NewRuntime(rex, eng)

	switch sub {
	case "register-router":
		fs := flag.NewFlagSet("register-router", flag.ExitOnError)
		ag := fs.String("agent", "agy", "router CLI agent (agy|codex|grok)")
		sess := fs.String("session", os.Getenv("REX_SESSION"), "Rex session ID")
		blk := fs.String("block", os.Getenv("REX_BLOCK"), "Rex block ID")
		_ = fs.Parse(rest)
		info := rt.RegisterRouter(*ag, *sess, *blk)
		_, _, _ = superagent.StartSupervisorDaemon("")
		out, _ := json.MarshalIndent(info, "", "  ")
		fmt.Println(string(out))

	case "dispatch":
		fs := flag.NewFlagSet("dispatch", flag.ExitOnError)
		codename := fs.String("codename", "", "worker codename e.g. SCOUT-02, FORGE-03")
		role := fs.String("role", "执行专员", "worker role title")
		ag := fs.String("agent", "codex", "worker CLI agent (codex|agy|grok)")
		proj := fs.String("project", "通用任务", "project name")
		task := fs.String("task", "", "isolated task description")
		cwd := fs.String("cwd", "~", "working directory")
		peer := fs.String("peer", "", "optional partner worker codename for 2-agent collaboration (max 3 rounds)")
		after := fs.String("after", "", "optional comma-separated upstream dependency codenames, e.g. #01,#02")
		worktree := fs.Bool("worktree", false, "create an isolated git worktree under .worktrees/ for conflict-free parallel coding")
		profile := fs.String("profile", "", "optional reusable agent profile (e.g. backend-coder, frontend-polish, verifier, researcher)")
		verify := fs.String("verify", "", "optional deterministic verifier command run at completion gate (e.g. 'go test ./...')")
		taskID := fs.String("task-id", "", "optional TaskBoard item ID (e.g. T-01) linked to this worker")
		_ = fs.Parse(rest)
		if strings.TrimSpace(*task) == "" {
			fmt.Fprintln(os.Stderr, "error: --task is required")
			os.Exit(1)
		}
		_, _, _ = superagent.StartSupervisorDaemon("")
		var deps []string
		for _, p := range strings.Split(*after, ",") {
			if p = strings.TrimSpace(p); p != "" {
				deps = append(deps, p)
			}
		}
		req := superagent.DispatchRequest{
			Codename:  *codename,
			Role:      *role,
			Agent:     *ag,
			Project:   *proj,
			Task:      *task,
			Cwd:       *cwd,
			PeerWith:  *peer,
			DependsOn: deps,
			Worktree:  *worktree,
			Profile:   *profile,
			VerifyCmd: *verify,
			TaskID:    *taskID,
		}
		wt, err := rt.DispatchWorker(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "dispatch failed: %v\n", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(wt, "", "  ")
		fmt.Println(string(out))

	case "scenes":
		scenes := superagent.ListCollaborationScenes()
		out, _ := json.MarshalIndent(scenes, "", "  ")
		fmt.Println(string(out))

	case "discover":
		clis := superagent.DiscoverLocalAgents()
		out, _ := json.MarshalIndent(clis, "", "  ")
		fmt.Println(string(out))

	case "cast":
		fs := flag.NewFlagSet("cast", flag.ExitOnError)
		scene := ""
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			scene = rest[0]
			rest = rest[1:]
		}
		to := fs.String("to", "", "target CLI engine (e.g. codex, agy, claude; auto-selected from scene prefer if empty)")
		me := fs.String("me", "", "caller engine name to avoid calling self")
		cwd := fs.String("cwd", "", "working directory (used for git diff & read-only context)")
		task := fs.String("task", "", "question, plan, or change goal")
		round := fs.Int("round", 1, "consultation round (capped by scene max_rounds)")
		_ = fs.Parse(rest)
		if scene == "" && fs.NArg() > 0 {
			scene = fs.Arg(0)
		}
		if strings.TrimSpace(*task) == "" {
			fmt.Fprintln(os.Stderr, "用法: rex-hub sa cast <review|plan|check|ask> --cwd <目录> --task \"<内容>\" [--to codex] [--round 1]")
			os.Exit(1)
		}
		res, err := superagent.RunFastCast(superagent.CastRequest{
			Scene: scene,
			To:    *to,
			Me:    *me,
			Cwd:   *cwd,
			Task:  *task,
			Round: *round,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "cast failed: %v\n", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(out))

	case "profiles":
		profiles := superagent.ListAgentProfiles()
		out, _ := json.MarshalIndent(profiles, "", "  ")
		fmt.Println(string(out))

	case "adapters":
		var items []map[string]any
		for _, ad := range superagent.ListAgentAdapters() {
			items = append(items, map[string]any{
				"name":               ad.Name(),
				"completion_channel": ad.CompletionChannel(),
				"supports_worktree":  ad.SupportsWorktree(),
			})
		}
		out, _ := json.MarshalIndent(items, "", "  ")
		fmt.Println(string(out))

	case "task":
		sub := "ls"
		var subArgs []string
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			sub = rest[0]
			subArgs = rest[1:]
		} else {
			subArgs = rest
		}
		switch sub {
		case "add":
			fs := flag.NewFlagSet("task add", flag.ExitOnError)
			title := fs.String("title", "", "task title")
			proj := fs.String("project", "", "project name")
			acc := fs.String("acceptance", "", "explicit acceptance criteria")
			prof := fs.String("profile", "", "recommended agent profile")
			verify := fs.String("verify", "", "deterministic verifier command")
			_ = fs.Parse(subArgs)
			created, err := rt.AddTask(superagent.TaskItem{
				Project:    *proj,
				Title:      *title,
				Acceptance: *acc,
				Profile:    *prof,
				VerifyCmd:  *verify,
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "task add failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(created, "", "  ")
			fmt.Println(string(out))
		case "done":
			fs := flag.NewFlagSet("task done", flag.ExitOnError)
			id := fs.String("id", "", "task ID e.g. T-01")
			ev := fs.String("evidence", "", "verification evidence")
			_ = fs.Parse(subArgs)
			updated, err := rt.UpdateTaskStatus(*id, "verified", "", *ev)
			if err != nil {
				fmt.Fprintf(os.Stderr, "task done failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(updated, "", "  ")
			fmt.Println(string(out))
		default:
			tb := rt.LoadTaskBoard()
			out, _ := json.MarshalIndent(tb, "", "  ")
			fmt.Println(string(out))
		}

	case "queue":
		q := rt.ListQueuedWorkers()
		out, _ := json.MarshalIndent(q, "", "  ")
		fmt.Println(string(out))

	case "board":
		fs := flag.NewFlagSet("board", flag.ExitOnError)
		proj := fs.String("project", "", "optional project name filter")
		_ = fs.Parse(rest)
		fmt.Print(rt.BuildSharedBoard(*proj))

	case "learn":
		fs := flag.NewFlagSet("learn", flag.ExitOnError)
		rule := fs.String("rule", "", "actionable evolution rule learned from user feedback or friction")
		scope := fs.String("scope", "", "global | project (defaults to project if --project given, else global)")
		proj := fs.String("project", "", "project name when scope=project")
		kind := fs.String("kind", "guardrail", "guardrail | workflow | auto_approve")
		kws := fs.String("keywords", "", "optional comma-separated trigger keywords")
		approvePrefix := fs.String("approve-prefix", "", "optional safe local command prefix to auto-approve")
		noHotSync := fs.Bool("no-hot-sync", false, "do not steer currently running workers immediately")
		_ = fs.Parse(rest)
		var kwList []string
		for _, k := range strings.Split(*kws, ",") {
			if t := strings.TrimSpace(k); t != "" {
				kwList = append(kwList, t)
			}
		}
		saved, synced, err := rt.LearnRule(superagent.LearnRequest{
			Scope:             *scope,
			Project:           *proj,
			Kind:              *kind,
			Source:            "user_explicit",
			RuleText:          *rule,
			TriggerKeywords:   kwList,
			AutoApprovePrefix: *approvePrefix,
			HotSync:           !*noHotSync,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "learn failed: %v\n", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(map[string]any{
			"rule":               saved,
			"hot_synced_workers": synced,
		}, "", "  ")
		fmt.Println(string(out))

	case "flywheel":
		sub := "status"
		var subArgs []string
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			sub = rest[0]
			subArgs = rest[1:]
		} else {
			subArgs = rest
		}
		switch sub {
		case "distill":
			led, samples, err := rt.DistillPlaybooksFromHistory()
			if err != nil {
				fmt.Fprintf(os.Stderr, "distill failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(map[string]any{
				"trained_workers": samples,
				"playbooks_count": len(led.Playbooks),
				"playbooks":       led.Playbooks,
			}, "", "  ")
			fmt.Println(string(out))
		case "promote":
			fs := flag.NewFlagSet("flywheel promote", flag.ExitOnError)
			id := fs.String("id", "", "rule ID to promote to global scope")
			_ = fs.Parse(subArgs)
			updated, err := rt.PromoteRuleToGlobal(*id)
			if err != nil {
				fmt.Fprintf(os.Stderr, "promote failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(updated, "", "  ")
			fmt.Println(string(out))
		case "toggle":
			fs := flag.NewFlagSet("flywheel toggle", flag.ExitOnError)
			id := fs.String("id", "", "rule ID to toggle enabled/disabled")
			_ = fs.Parse(subArgs)
			updated, err := rt.ToggleFlywheelRule(*id)
			if err != nil {
				fmt.Fprintf(os.Stderr, "toggle failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(updated, "", "  ")
			fmt.Println(string(out))
		case "ack":
			fs := flag.NewFlagSet("flywheel ack", flag.ExitOnError)
			id := fs.String("id", "", "rule ID acknowledged by Chief Bot")
			plan := fs.String("plan", "", "1-sentence concrete execution plan showing comprehension")
			_ = fs.Parse(subArgs)
			updated, err := rt.AckRuleComprehension(*id, *plan)
			if err != nil {
				fmt.Fprintf(os.Stderr, "ack failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(updated, "", "  ")
			fmt.Println(string(out))
		case "sync":
			fs := flag.NewFlagSet("flywheel sync", flag.ExitOnError)
			id := fs.String("id", "", "rule ID to push to active Chief Bot conversation and running workers")
			_ = fs.Parse(subArgs)
			updated, synced, err := rt.SyncRuleToConversation(*id)
			if err != nil {
				fmt.Fprintf(os.Stderr, "sync failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(map[string]any{
				"rule":           updated,
				"synced_targets": synced,
			}, "", "  ")
			fmt.Println(string(out))
		case "evolve":
			fs := flag.NewFlagSet("flywheel evolve", flag.ExitOnError)
			codePatch := fs.Bool("code", false, "also dispatch an isolated codex --worktree engineer to patch & test rex-hub itself")
			focus := fs.String("focus", "", "optional focus hint for code self-evolution")
			_ = fs.Parse(subArgs)
			rep, err := rt.RunAutonomousSelfOptimization(true)
			if err != nil {
				fmt.Fprintf(os.Stderr, "evolve failed: %v\n", err)
				os.Exit(1)
			}
			res := map[string]any{
				"self_optimization": rep,
			}
			if *codePatch {
				wt, backup, err := rt.TriggerCodeSelfEvolution(*focus)
				if err != nil {
					fmt.Fprintf(os.Stderr, "code self-evolution dispatch failed: %v\n", err)
					os.Exit(1)
				}
				res["code_evolution_worker"] = wt
				res["rollback_backup"] = backup
			}
			out, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(out))
		case "co-evolve":
			fs := flag.NewFlagSet("flywheel co-evolve", flag.ExitOnError)
			kind := fs.String("kind", "开单习惯", "category: 开单习惯 | know-how | 协同避坑")
			proj := fs.String("project", "", "project name")
			note := fs.String("note", "", "concise takeaway to persist in CO_EVOLUTION.md")
			_ = fs.Parse(subArgs)
			docPath, err := superagent.AppendCoEvolutionNote(*kind, *proj, *note)
			if err != nil {
				fmt.Fprintf(os.Stderr, "co-evolve failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(map[string]any{"ok": true, "path": docPath, "kind": *kind, "project": *proj}, "", "  ")
			fmt.Println(string(out))
		case "rollback":
			restored, err := superagent.RollbackSelfEvolutionBinary()
			if err != nil {
				fmt.Fprintf(os.Stderr, "rollback failed: %v\n", err)
				os.Exit(1)
			}
			out, _ := json.MarshalIndent(map[string]any{"restored": restored}, "", "  ")
			fmt.Println(string(out))
		default:
			led := rt.LoadFlywheel()
			out, _ := json.MarshalIndent(led, "", "  ")
			fmt.Println(string(out))
		}

	case "cancel":
		fs := flag.NewFlagSet("cancel", flag.ExitOnError)
		wid := fs.String("worker", "", "queued worker ID or codename (e.g. #36)")
		_ = fs.Parse(rest)
		wt, err := rt.CancelQueuedWorker(*wid)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cancel failed: %v\n", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(wt, "", "  ")
		fmt.Println(string(out))

	case "report":
		fs := flag.NewFlagSet("report", flag.ExitOnError)
		wid := fs.String("worker", "", "worker ID or codename")
		kind := fs.String("kind", "progress", "progress|decision_needed|completed|failed")
		stage := fs.String("stage", "", "workflow stage")
		skills := fs.String("skills", "", "comma-separated skills")
		summary := fs.String("summary", "", "concise summary or decision prompt")
		artifact := fs.String("artifact", "", "optional comma-separated output file paths or URLs")
		_ = fs.Parse(rest)
		var sk []string
		for _, s := range strings.Split(*skills, ",") {
			if s = strings.TrimSpace(s); s != "" {
				sk = append(sk, s)
			}
		}
		var arts []string
		for _, a := range strings.Split(*artifact, ",") {
			if a = strings.TrimSpace(a); a != "" {
				arts = append(arts, a)
			}
		}
		req := superagent.ReportRequest{
			WorkerID:  *wid,
			Kind:      superagent.EventKind(*kind),
			Stage:     *stage,
			Skills:    sk,
			Summary:   *summary,
			Artifacts: arts,
		}
		ev, err := rt.ReportEvent(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "report failed: %v\n", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(ev, "", "  ")
		fmt.Println(string(out))

	case "retry":
		fs := flag.NewFlagSet("retry", flag.ExitOnError)
		wid := fs.String("worker", "", "worker ID or codename to retry")
		ag := fs.String("agent", "", "optional override agent (codex|agy|grok)")
		_ = fs.Parse(rest)
		wt, err := rt.RetryWorker(*wid, *ag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "retry failed: %v\n", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(wt, "", "  ")
		fmt.Println(string(out))

	case "anchor":
		rt.SyncProjectMemories()
		fmt.Println(rt.BuildAnchorSummary())

	case "compact":
		fs := flag.NewFlagSet("compact", flag.ExitOnError)
		reason := fs.String("reason", "手动阶段压缩", "reason for compacting")
		wait := fs.Bool("wait", false, "wait until compaction and memory reinjection finish")
		_ = fs.Parse(rest)
		if err := rt.TriggerSafeRouterCompact(*reason, *wait); err != nil {
			fmt.Fprintf(os.Stderr, "compact failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(`{"ok":true,"action":"compact_triggered"}`)

	case "memory":
		action := "show"
		subRest := rest
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			action = rest[0]
			subRest = rest[1:]
		}
		switch action {
		case "list":
			mems := rt.ListProjectMemories()
			if len(mems) == 0 {
				fmt.Println("暂无持久化项目主记忆（目录：" + superagent.DefaultMemoryDir() + "）")
				return
			}
			for _, pm := range mems {
				_, mp := rt.ProjectMemoryPaths(pm.Project)
				fmt.Printf(" - [%s] 决策 %d · 红线 %d · 资产 %d · 待办 %d | %s\n",
					pm.Project, len(pm.Decisions), len(pm.Constraints), len(pm.Artifacts), len(pm.OpenTodos), mp)
			}
		case "sync":
			paths := rt.SyncProjectMemories()
			out, _ := json.MarshalIndent(map[string]any{"ok": true, "synced": paths}, "", "  ")
			fmt.Println(string(out))
		case "set":
			fs := flag.NewFlagSet("memory set", flag.ExitOnError)
			proj := fs.String("project", "", "project name (defaults to active project)")
			goal := fs.String("goal", "", "project master goal")
			phase := fs.String("phase", "", "current project phase")
			src := fs.String("source", "router", "source label")
			var decisions, constraints, artifacts, todos, doneTodos stringListFlag
			fs.Var(&decisions, "decision", "add key user decision (repeatable)")
			fs.Var(&constraints, "constraint", "add hard constraint or redline (repeatable)")
			fs.Var(&artifacts, "artifact", "add milestone artifact path or URL (repeatable)")
			fs.Var(&todos, "todo", "add open todo item (repeatable)")
			fs.Var(&doneTodos, "done-todo", "mark matching open todo as done (repeatable)")
			_ = fs.Parse(subRest)
			pm, err := rt.UpdateProjectMemory(superagent.MemoryUpdate{
				Project:      *proj,
				Goal:         *goal,
				CurrentPhase: *phase,
				Decisions:    decisions,
				Constraints:  constraints,
				Artifacts:    artifacts,
				AddTodos:     todos,
				DoneTodos:    doneTodos,
				Source:       *src,
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "memory update failed: %v\n", err)
				os.Exit(1)
			}
			_, mp := rt.ProjectMemoryPaths(pm.Project)
			out, _ := json.MarshalIndent(map[string]any{
				"ok":      true,
				"project": pm.Project,
				"md_path": mp,
				"counts": map[string]int{
					"decisions":   len(pm.Decisions),
					"constraints": len(pm.Constraints),
					"artifacts":   len(pm.Artifacts),
					"open_todos":  len(pm.OpenTodos),
				},
			}, "", "  ")
			fmt.Println(string(out))
		default: // show
			fs := flag.NewFlagSet("memory show", flag.ExitOnError)
			proj := fs.String("project", "", "project name (defaults to latest active project)")
			asJSON := fs.Bool("json", false, "output JSON")
			_ = fs.Parse(subRest)
			targetProj := strings.TrimSpace(*proj)
			if targetProj == "" {
				mems := rt.ListProjectMemories()
				if len(mems) > 0 {
					targetProj = mems[0].Project
				}
			}
			if targetProj == "" {
				fmt.Println("暂无持久化项目主记忆。")
				return
			}
			pm := rt.GetProjectMemory(targetProj)
			if *asJSON {
				out, _ := json.MarshalIndent(pm, "", "  ")
				fmt.Println(string(out))
				return
			}
			fmt.Print(superagent.RenderProjectMemoryMarkdown(pm))
		}

	case "steer":
		fs := flag.NewFlagSet("steer", flag.ExitOnError)
		wid := fs.String("worker", "", "worker ID or codename")
		msg := fs.String("message", "", "decision or follow-up instruction")
		_ = fs.Parse(rest)
		// Run one direct attempt. Falling back after an HTTP timeout can paste
		// the same instruction again while the first caller is still verifying it.
		result := rt.SteerWorker(*wid, *msg)
		_ = json.NewEncoder(os.Stdout).Encode(result)
		if !result.OK {
			os.Exit(1)
		}

	case "peer":
		fs := flag.NewFlagSet("peer", flag.ExitOnError)
		from := fs.String("from", "", "sender worker ID or codename")
		to := fs.String("to", "", "partner worker ID or codename")
		msg := fs.String("message", "", "message to discuss")
		_ = fs.Parse(rest)
		link, escalated, err := rt.SendPeerMessage(*from, *to, *msg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "peer failed: %v\n", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(map[string]any{
			"ok":         true,
			"escalated":  escalated,
			"rounds":     link.Rounds,
			"max_rounds": link.MaxRounds,
			"pair_key":   link.PairKey,
		}, "", "  ")
		fmt.Println(string(out))

	case "approve":
		fs := flag.NewFlagSet("approve", flag.ExitOnError)
		wid := fs.String("worker", "", "worker ID or codename")
		_ = fs.Parse(rest)
		if err := rt.ApproveWorker(*wid); err != nil {
			fmt.Fprintf(os.Stderr, "approve failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(`{"ok":true,"action":"approved"}`)

	case "reject":
		fs := flag.NewFlagSet("reject", flag.ExitOnError)
		wid := fs.String("worker", "", "worker ID or codename")
		_ = fs.Parse(rest)
		if err := rt.RejectWorker(*wid); err != nil {
			fmt.Fprintf(os.Stderr, "reject failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(`{"ok":true,"action":"rejected"}`)

	case "gc":
		reclaimed := rt.GCWorkers()
		fmt.Printf(`{"ok":true,"reclaimed":%d}`+"\n", reclaimed)

	case "close":
		fs := flag.NewFlagSet("close", flag.ExitOnError)
		wid := fs.String("worker", "", "worker ID or codename")
		_ = fs.Parse(rest)
		if err := rt.CloseWorker(*wid); err != nil {
			fmt.Fprintf(os.Stderr, "close failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(`{"ok":true,"action":"closed"}`)

	case "supervisor":
		action := "status"
		if len(rest) > 0 {
			action = rest[0]
		}
		switch action {
		case "run":
			if err := rt.RunSupervisorLoop(); err != nil {
				fmt.Fprintf(os.Stderr, "supervisor exited: %v\n", err)
				os.Exit(1)
			}
		case "start":
			pid, startedNew, err := superagent.StartSupervisorDaemon("")
			if err != nil {
				fmt.Fprintf(os.Stderr, "supervisor start failed: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf(`{"ok":true,"pid":%d,"started_new":%v}`+"\n", pid, startedNew)
		case "stop":
			stopped := superagent.StopSupervisor()
			fmt.Printf(`{"ok":true,"stopped":%v}`+"\n", stopped)
		default:
			pid, alive := superagent.IsSupervisorRunning()
			memMB, agP, mcpP := superagent.MeasureMemoryUsage()
			connection, verified := superagent.ReadSupervisorConnection(pid)
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
				"alive": alive, "pid": pid, "total_mem_mb": memMB,
				"agent_procs": agP, "mcp_procs": mcpP,
				"rex_connected":  alive && verified && connection.Connected,
				"rex_connection": connection,
			})
		}

	case "runs":
		fs := flag.NewFlagSet("runs", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "output JSON")
		_ = fs.Parse(rest)
		runs := rt.ListRuns()
		if *asJSON {
			out, _ := json.MarshalIndent(runs, "", "  ")
			fmt.Println(string(out))
			return
		}
		if len(runs) == 0 {
			fmt.Println("暂无 rex-super 运行记录（目录：" + superagent.DefaultRunsDir() + "）")
			return
		}
		for _, rec := range runs {
			fmt.Printf(" - [%s] Router=%s | Worker=%d (完成 %d) | 自放行 %d | 人工拍板 %d | 结对 %d组\n   复盘报告: %s\n",
				rec.RunID, strings.ToUpper(rec.Router.Agent),
				rec.Metrics.TotalWorkers, rec.Metrics.CompletedWorkers,
				rec.Metrics.AutoApprovedCnt, rec.Metrics.HumanDecisionCnt, rec.Metrics.PeerPairsCnt,
				rec.ReportPath)
		}

	case "retro":
		fs := flag.NewFlagSet("retro", flag.ExitOnError)
		runID := fs.String("run", "", "specific run ID (defaults to latest)")
		_ = fs.Parse(rest)
		runs := rt.ListRuns()
		if len(runs) == 0 {
			fmt.Println("暂无可复盘的 rex-super 运行记录。")
			return
		}
		target := runs[0]
		if *runID != "" {
			for _, rec := range runs {
				if rec.RunID == *runID {
					target = rec
					break
				}
			}
		}
		fmt.Println(superagent.RenderRunMarkdown(target))
		fmt.Println("已保存至：" + target.ReportPath)

	case "status":
		fs := flag.NewFlagSet("status", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "output JSON")
		_ = fs.Parse(rest)
		st := rt.Snapshot()
		if *asJSON {
			out, _ := json.MarshalIndent(st, "", "  ")
			fmt.Println(string(out))
			return
		}
		fmt.Printf("Router: %s (block=%s)\n", st.Router.Agent, st.Router.RexBlock)
		if len(st.Workers) == 0 {
			fmt.Println("Workers: (none)")
			return
		}
		for _, w := range st.Workers {
			extra := w.Summary
			if w.DecisionNeeded != "" {
				extra = "⚠ 需决策: " + w.DecisionNeeded
			}
			fmt.Printf(" - [%s] %s (%s) | %-8s | %s | %s\n",
				w.Codename, w.Role, strings.ToUpper(w.Agent), w.Status, w.Project, extra)
		}
	case "notify-test":
		fs := flag.NewFlagSet("notify-test", flag.ExitOnError)
		kind := fs.String("kind", "all", "decision_needed|completed|failed|watchdog_alert|all")
		_ = fs.Parse(rest)
		res := rt.TestNotifications(*kind)
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(out))

	case "notify-config":
		fs := flag.NewFlagSet("notify-config", flag.ExitOnError)
		macos := fs.String("macos", "", "true|false")
		feishu := fs.String("feishu", "", "true|false")
		uid := fs.String("feishu-user", "", "Feishu open_id (ou_...)")
		_ = fs.Parse(rest)
		cfg := superagent.LoadNotifyConfig(superagent.DefaultNotifyConfigPath())
		changed := false
		if *macos == "true" || *macos == "false" {
			cfg.MacOSEnabled = (*macos == "true")
			changed = true
		}
		if *feishu == "true" || *feishu == "false" {
			cfg.FeishuEnabled = (*feishu == "true")
			changed = true
		}
		if strings.TrimSpace(*uid) != "" {
			cfg.FeishuUserID = strings.TrimSpace(*uid)
			changed = true
		}
		if changed {
			_ = superagent.SaveNotifyConfig(superagent.DefaultNotifyConfigPath(), cfg)
		}
		out, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(string(out))

	default:
		fmt.Fprintf(os.Stderr, "unknown sa subcommand: %s\n", sub)
		os.Exit(1)
	}
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ", ") }
func (s *stringListFlag) Set(v string) error {
	if t := strings.TrimSpace(v); t != "" {
		*s = append(*s, t)
	}
	return nil
}

func runRosterCLI(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: rex-hub roster <register|update> [--role chief|worker] [--codename CHIEF-01] [--name 角色] [--agent codex|grok|agy] [--project 项目] [--task 任务] [--stage 阶段] [--skills s1,s2] [--block BLOCK_ID] [--session SESS_ID] [--status running|waiting|done]")
		return
	}
	fs := flag.NewFlagSet("roster", flag.ExitOnError)
	role := fs.String("role", "", "chief or worker")
	codename := fs.String("codename", "", "employee codename e.g. CHIEF-01, SCOUT-02")
	name := fs.String("name", "", "role title")
	agent := fs.String("agent", "", "codex, grok, or agy")
	project := fs.String("project", "", "project name")
	task := fs.String("task", "", "minimal loop task description")
	stage := fs.String("stage", "", "workflow stage")
	skills := fs.String("skills", "", "comma-separated skill names")
	block := fs.String("block", os.Getenv("REX_BLOCK"), "Rex block ID")
	session := fs.String("session", os.Getenv("REX_SESSION"), "Rex session ID")
	status := fs.String("status", "", "running|waiting|done|idle")
	_ = fs.Parse(args[1:])

	var skillList []string
	for _, s := range strings.Split(*skills, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			skillList = append(skillList, s)
		}
	}

	node := canvas.BotNode{
		Role:       canvas.NodeRole(*role),
		Codename:   *codename,
		Name:       *name,
		Agent:      *agent,
		Project:    *project,
		LoopGoal:   *task,
		Stage:      *stage,
		Skills:     skillList,
		RexBlock:   *block,
		RexSession: *session,
		Status:     canvas.NodeStatus(*status),
	}

	body, _ := json.Marshal(node)
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Post("http://127.0.0.1:19420/api/canvas/roster", "application/json", bytes.NewReader(body))
	if err == nil {
		_ = resp.Body.Close()
		fmt.Println("ok")
		return
	}
	eng := canvas.NewEngine(rexctl.New())
	eng.RegisterOrUpdate(node)
	fmt.Println("ok")
}
