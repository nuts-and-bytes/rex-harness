package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/superagent"
)

func runProjectCLI(args []string) {
	if len(args) == 0 {
		printProjectUsage()
		return
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "ls", "list":
		fs := flag.NewFlagSet("project ls", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "output JSON")
		_ = fs.Parse(rest)
		reg := superagent.LoadProjectRegistry()
		if *asJSON {
			out, _ := json.MarshalIndent(reg.Projects, "", "  ")
			fmt.Println(string(out))
			return
		}
		if len(reg.Projects) == 0 {
			fmt.Printf("暂无已登记的项目文件夹（默认目录：%s）。\n用法：rex-project new <项目名>\n", superagent.DefaultProjectsRoot())
			return
		}
		for _, p := range reg.Projects {
			statusTag := "进行中"
			if p.Status == "archived" {
				statusTag = "已归档"
			}
			desc := ""
			if p.Description != "" {
				desc = " · " + p.Description
			}
			fmt.Printf("• %-20s [%s] (%s)  %s%s\n", p.Slug, statusTag, p.Agent, p.Dir, desc)
		}

	case "new", "init":
		fs := flag.NewFlagSet("project "+sub, flag.ExitOnError)
		dir := fs.String("dir", "", "project directory path (default ~/RexProjects/<slug> for new, cwd for init)")
		name := fs.String("name", "", "project name (optional for new: auto-drafts and opens immediately)")
		agent := fs.String("agent", "agy", "default router agent (agy|codex|grok)")
		desc := fs.String("desc", "", "short project description")
		noOpen := fs.Bool("no-open", false, "only create workspace without launching chat immediately")
		// Allow positional name before flags: `rex-project new my-app --desc "..."`
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			*name = rest[0]
			rest = rest[1:]
		}
		_ = fs.Parse(rest)
		if *name == "" && fs.NArg() > 0 {
			*name = fs.Arg(0)
		}
		if sub == "init" && *dir == "" {
			if cwd, err := os.Getwd(); err == nil {
				*dir = cwd
			}
		}
		if sub == "new" && *name == "" && *dir == "" {
			*name = "draft-" + time.Now().Format("0102-1504")
		}
		meta, err := superagent.InitProjectWorkspace(*dir, *name, *agent, *desc)
		if err != nil {
			fmt.Fprintf(os.Stderr, "创建/初始化项目失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ 项目工作区就绪：%s\n", meta.Name)
		fmt.Printf("  目录：%s\n", meta.Dir)
		fmt.Printf("  隔离状态：%s/.rex/（专属规则、主记忆、运行台账）\n", meta.Dir)
		fmt.Printf("  专属技能：%s/.agents/skills/（不污染其他项目）\n", meta.Dir)
		fmt.Printf("  跨项目共享：自动继承全局铁律与 Playbooks（~/.config/rex/flywheel/）\n")
		if sub == "new" && !*noOpen {
			launchProjectSession(meta, meta.Agent)
			return
		}
		fmt.Printf("  立即打开：rex-project open %s\n", meta.Slug)

	case "open":
		if len(rest) == 0 {
			fmt.Fprintln(os.Stderr, "用法: rex-project open <项目名/部分字符/路径> [agy|codex|grok]")
			os.Exit(1)
		}
		target := rest[0]
		agentOverride := ""
		if len(rest) > 1 {
			agentOverride = rest[1]
		}
		meta, err := superagent.ResolveProject(target)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		meta, _ = superagent.SetProjectStatus(meta.Slug, "active")
		ag := meta.Agent
		if agentOverride != "" {
			ag = agentOverride
		}
		launchProjectSession(meta, ag)

	case "rename":
		fs := flag.NewFlagSet("project rename", flag.ExitOnError)
		from := fs.String("from", "", "existing project slug/path (defaults to active REX_WORKSPACE)")
		desc := fs.String("desc", "", "short Chinese description")
		newName := ""
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			newName = rest[0]
			rest = rest[1:]
		}
		_ = fs.Parse(rest)
		if newName == "" && fs.NArg() > 0 {
			newName = fs.Arg(0)
		}
		oldSlug := ""
		if prev, err := superagent.ResolveProject(*from); err == nil {
			oldSlug = prev.Slug
		}
		meta, err := superagent.RenameProject(*from, newName, *desc)
		if err != nil {
			fmt.Fprintf(os.Stderr, "重命名项目失败: %v\n", err)
			os.Exit(1)
		}
		renameLiveRexSessionAndTabs(oldSlug, meta.Slug)
		fmt.Printf("✓ 项目已建档命名为「%s」（目录：%s）。以后输入 `rex-project open %s`（或前几个字母）即可精准进入。\n", meta.Slug, meta.Dir, meta.Slug)

	case "close", "archive":
		target := ""
		if len(rest) > 0 {
			target = rest[0]
		}
		meta, err := superagent.ResolveProject(target)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		// Stop this project's isolated supervisor and close its Rex session (all tabs together)
		_ = os.Setenv("REX_WORKSPACE", meta.Dir)
		stoppedSup := superagent.StopSupervisor()
		closedSess := killRexSessionsByLabel("sa-"+meta.Slug, "sa-"+meta.Slug+"-workers")
		meta, err = superagent.SetProjectStatus(meta.Slug, "archived")
		if err != nil {
			fmt.Fprintf(os.Stderr, "归档项目失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ 已合上并归档项目：%s（关闭会话=%d，监督员已停=%v，目录保留在 %s）\n", meta.Slug, closedSess, stoppedSup, meta.Dir)
		fmt.Printf("  下次随时执行 `rex-project open %s`（或输入前几个字母）一键全部重新打开。\n", meta.Slug)

	case "path":
		target := ""
		if len(rest) > 0 {
			target = rest[0]
		}
		meta, err := superagent.ResolveProject(target)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(meta.Dir)

	case "bind":
		if len(rest) < 2 {
			fmt.Fprintln(os.Stderr, "用法: rex-project bind <项目名或路径> <agy对话ID>")
			os.Exit(1)
		}
		meta, err := superagent.BindProjectConversation(rest[0], rest[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "绑定对话失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ 已将对话 %s 绑定到项目「%s」，下次打开将自动恢复该对话历史。\n", meta.RouterConversationID, meta.Slug)

	default:
		printProjectUsage()
	}
}

func renameLiveRexSessionAndTabs(oldSlug, newSlug string) {
	if newSlug == "" || oldSlug == newSlug {
		return
	}
	out, err := exec.Command("rex", "ls", "--json").Output()
	if err != nil {
		return
	}
	var parsed struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
			Label     string `json:"label"`
		} `json:"sessions"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return
	}
	envSess := strings.TrimSpace(os.Getenv("REX_SESSION"))
	oldLabel := "sa-" + oldSlug
	targetID := ""
	for _, s := range parsed.Sessions {
		if (oldSlug != "" && s.Label == oldLabel) || (envSess != "" && s.SessionID == envSess) {
			targetID = s.SessionID
			break
		}
	}
	if targetID == "" {
		return
	}
	_ = exec.Command("rex", "session", "rename", targetID, "sa-"+newSlug).Run()

	if oldSlug == "" {
		return
	}
	winOut, err := exec.Command("rex", "window", "ls", "-s", targetID, "--json").Output()
	if err != nil {
		return
	}
	var wParsed struct {
		Windows []struct {
			WindowID string `json:"window_id"`
			Label    string `json:"label"`
			Title    string `json:"title"`
		} `json:"windows"`
	}
	if json.Unmarshal(winOut, &wParsed) != nil {
		return
	}
	for _, w := range wParsed.Windows {
		cur := w.Label
		if cur == "" {
			cur = w.Title
		}
		if cur != "" && strings.Contains(cur, oldSlug) {
			next := strings.ReplaceAll(cur, oldSlug, newSlug)
			_ = exec.Command("rex", "window", "rename", "-s", targetID, w.WindowID, next).Run()
		}
	}
}

func killRexSessionsByLabel(labels ...string) int {
	want := make(map[string]bool, len(labels))
	for _, l := range labels {
		if l != "" {
			want[l] = true
		}
	}
	out, err := exec.Command("rex", "ls", "--json").Output()
	if err != nil {
		return 0
	}
	var parsed struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
			Label     string `json:"label"`
		} `json:"sessions"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return 0
	}
	killed := 0
	for _, s := range parsed.Sessions {
		if want[s.Label] && s.SessionID != "" {
			if exec.Command("rex", "session", "kill", s.SessionID).Run() == nil {
				killed++
			}
		}
	}
	return killed
}

func launchProjectSession(meta superagent.ProjectMeta, ag string) {
	if ag == "" {
		ag = "agy"
	}
	rexSuper := filepath.Join(os.Getenv("HOME"), ".local", "bin", "rex-super")
	if _, err := os.Stat(rexSuper); err != nil {
		rexSuper = "rex-super"
	}
	cmd := exec.Command(rexSuper, "--project", meta.Dir, ag)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "打开项目失败: %v\n", err)
		os.Exit(1)
	}
}

func printProjectUsage() {
	fmt.Println(`RexHarness 项目文件夹管理（隔离工作区 + 跨项目 RSI 共享母库）:
  rex-project new [名] [--no-open]                 直接新建隔离项目并立刻开聊（不传名则聊完第一句自动起名）
  rex-project open <部分字符或路径> [agy|codex]     模糊匹配精准进入项目并自动恢复 agy 历史对话
  rex-project rename <新名> [--desc "..."]          给当前项目起正式短名与说明
  rex-project ls                                   列出所有项目文件夹及状态
  rex-project close <部分字符或路径>                合上项目归档并释放后台进程（随时可再 open）
  rex-project bind <部分字符> <对话ID>              绑定已有 agy 对话，打开时自动 --resume 恢复历史
  rex-project init [--dir <路径>] [--name <名>]     把已有目录接入隔离项目工作区`)
}
