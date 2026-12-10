-- ==============================================================================
-- Rex 个性化高效配置 (~/.config/rex/init.lua)
-- 贴合 Ghostty 肌肉记忆 + 多 AI Agent 分屏协同工作流
-- 修改后执行 `rex config reload` 生效
-- ==============================================================================

-- --- 1. 分屏与焦点导航（沿用 Ghostty / macOS 习惯）---
rex.bind("cmd+d", "pane.split.right")
rex.bind("cmd+shift+d", "pane.split.down")
rex.bind("cmd+alt+left", "pane.focus.left")
rex.bind("cmd+alt+right", "pane.focus.right")
rex.bind("cmd+alt+up", "pane.focus.up")
rex.bind("cmd+alt+down", "pane.focus.down")

-- --- 2. 专注放大与布局均衡（看 Agent 长输出 / Diff 神器）---
rex.bind("cmd+shift+enter", "pane.zoom")
rex.bind("cmd+alt+=", "pane.balance")

-- --- 3. 悬浮临时终端 & Agent 活动监控（统一 Cmd+Option，避开系统与搜索冲突）---
rex.bind("cmd+alt+f", "pane.new_floating")
rex.bind("cmd+alt+s", "client.sidebar.activity.toggle")


-- --- 4. 高频快捷键悬浮速查卡（Cmd + Option + /，避开 macOS Help 菜单与中文输入法冲突）---
rex.action{
  name        = "cheatsheet",
  title       = "Rex 日常高频快捷键速查卡 (Cheat Sheet)",
  description = "以悬浮窗打开日常高频快捷键速查卡（按 q 关闭）",
  category    = "Help",
  keywords    = "help cheat sheet commands shortcuts 命令 速查 快捷键",
  run         = function(ctx, args)
    local res, err = rex.session.new_layer{
      bounds = { 0.14, 0.10, 0.72, 0.78 },
      focus  = true,
      layout = rex.layout.block{
        flavor  = "com.superlogical.terminal.shell",
        label   = "高频快捷键速查卡",
        options = { command = { os.getenv("HOME") .. "/.local/bin/rex-cheatsheet" } },
      },
    }
    if err ~= nil then error(err, 0) end
    return res
  end,
}

rex.bind("cmd+alt+/", "cheatsheet")

-- --- 5. Rex Session Hub：跨终端（AGY / Codex）项目文件夹与会话管理器 ---
rex.action{
  name        = "session_hub",
  title       = "Rex Session Hub · 会话与项目管理",
  description = "悬浮窗打开跨终端（Antigravity / Codex）项目文件夹与历史会话管理器",
  category    = "Sessions",
  keywords    = "session hub history agy codex project folder 会话 项目 管理 历史",
  run         = function(ctx, args)
    local res, err = rex.session.new_layer{
      bounds = { 0.10, 0.08, 0.80, 0.84 },
      focus  = true,
      layout = rex.layout.block{
        flavor  = "com.superlogical.terminal.shell",
        label   = "Rex Session Hub",
        options = { command = { os.getenv("HOME") .. "/.local/bin/rex-hub", "--floating" } },
      },
    }
    if err ~= nil then error(err, 0) end
    return res
  end,
}

rex.action{
  name        = "session_hub_dock",
  title       = "Rex Session Hub · 停靠左侧项目栏",
  description = "在当前工作区左侧停靠常驻项目与会话管理栏",
  category    = "Sessions",
  keywords    = "session hub dock sidebar left 项目 侧边栏 停靠",
  run         = function(ctx, args)
    local res, err = rex.session.new_layer{
      bounds = { 0.01, 0.04, 0.24, 0.92 },
      focus  = true,
      layout = rex.layout.block{
        flavor  = "com.superlogical.terminal.shell",
        label   = "Rex Hub 侧边栏",
        options = { command = { os.getenv("HOME") .. "/.local/bin/rex-hub", "--dock" } },
      },
    }
    if err ~= nil then error(err, 0) end
    return res
  end,
}

rex.bind("cmd+alt+m", "session_hub")
rex.bind("cmd+alt+shift+m", "session_hub_dock")

-- --- 6. 石头的中控室（按 Cmd + Option + K 自动以固定标签页挂回当前项目分组）---
rex.action{
  name        = "control_room",
  title       = "石头的中控室 · 挂回当前项目固定标签页",
  description = "自动识别当前项目分组并挂回专属中控室标签页（支持多项目隔离）",
  category    = "Sessions",
  keywords    = "control room chief bot super agent 石头 中控室 仪表盘 挂回",
  run         = function(ctx, args)
    local res, err = rex.session.new_layer{
      bounds = { 0.32, 0.42, 0.36, 0.14 },
      focus  = true,
      layout = rex.layout.block{
        flavor  = "com.superlogical.terminal.shell",
        label   = "正在挂回中控室…",
        options = { command = { os.getenv("HOME") .. "/.local/bin/rex-control-tab" } },
      },
    }
    if err ~= nil then error(err, 0) end
    return res
  end,
}

rex.bind("cmd+alt+k", "control_room")

-- --- 7. 一键新建隔离项目文件夹并开聊（Cmd + Option + N，免起名，聊完第一句自动命名）---
rex.action{
  name        = "new_project",
  title       = "新建隔离项目并开聊 (Rex Project New)",
  description = "新建独立隔离项目文件夹（.rex/ + 共享跨项目 RSI 母库）并立即打开 agy 总控开聊",
  category    = "Sessions",
  keywords    = "new project workspace super agent 新建 项目 文件夹 开聊",
  run         = function(ctx, args)
    local res, err = rex.session.new_layer{
      bounds = { 0.25, 0.35, 0.50, 0.28 },
      focus  = true,
      layout = rex.layout.block{
        flavor  = "com.superlogical.terminal.shell",
        label   = "正在新建项目工作区…",
        options = { command = { os.getenv("HOME") .. "/.local/bin/rex-project", "new" } },
      },
    }
    if err ~= nil then error(err, 0) end
    return res
  end,
}

rex.bind("cmd+alt+n", "new_project")
