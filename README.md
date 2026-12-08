<div align="center">

# RexHarness

**突破「5 窗格人力盯屏极限」：单入口连续对话、零 Token 纯 Go 硬门禁与三速 RSI 自进化的本地 Super-Agent 运行时**

*A local-first, terminal-native Super-Agent &amp; Three-Speed RSI Self-Evolving Runtime built in pure Go on top of Rex.*

<p>
  <a href="docs/ARCHITECTURE.md"><strong>架构白皮书</strong></a> ·
  <a href="docs/architecture-explorer.html"><strong>交互式架构浏览器</strong></a> ·
  <a href="https://blog.heystone.site/posts/rex-harness-local-super-agent-and-rsi-flywheel.html"><strong>技术深度长文 ↗</strong></a> ·
  <a href="#快速开始3-分钟跑通"><strong>3 分钟上手</strong></a> ·
  <a href="#english"><strong>English</strong></a>
</p>

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/hero-dark.webp" />
  <source media="(prefers-color-scheme: light)" srcset="docs/assets/hero-light.webp" />
  <img alt="RexHarness Architecture & Value Brief: Continuous Router, Zero-Token Go Fast-Path Gate, Heterogeneous ~50 MB Worktrees, and Three-Speed Self-Evolving RSI Flywheel" src="docs/assets/hero-light.webp" width="100%" />
</picture>

</div>

<br />

**已验证生产状态：** `go test -count=1 ./...` 全绿通过 · 已在真实多模块项目中连续调度 **98+ 并发子 Agent**（瘦身 Worker 单进程 `~50 MB` 内存，`/compact` 双层记忆回灌体积压缩 **97%**）。

---

## 为什么做 RexHarness

同时开四五个 Coding Agent 终端写项目时，真正的瓶颈很快不再是模型能力，而是**人的注意力上限**：你得手动在标签页之间来回切、盯着谁卡在了命令授权、复制上下文帮它们对齐接口，而且上一个项目踩过的坑，开下一个项目又得从头叮嘱一遍。

DeepSeek Harness 在《Exploring Super-agent Design》中提出了一个很漂亮的解耦方向：**用常驻 Router 承接所有人类对话以保证连续性，把具体重活交给上下文隔离的并发 Worker 层**。但那篇文章仍停留在依赖云端容器与专属插件框架的架构构想。

**RexHarness** 用纯 Go 把这套构想直接落在了本地终端（`Rex`）之上，并针对真实工程落地补上了四块关键拼图：

1. **不绑死单一模型厂商的异构执行池**：同一个项目里按任务混编 `Antigravity (AGY)`（界面视觉与多模态）、动态剥离冗余 MCP/插件压到 `~50 MB` 的瘦身 `Codex`（`--worktree` 独立分支高并发改代码）、`Grok`（实时公网情报）和本地 `Ollama / vLLM` 零成本批处理。
2. **0 Token 纯 Go 快路径监督与交卷硬门禁**：后台守护进程每 4 秒巡检终端流——安全本地命令自动放行、高危命令硬拦截、盘中撞上 SSL/端口/死循环当场递排障提示；助手报完工时毫秒级核验产物非空、HTML 结构闭合与 HTTP 状态码，**半成品当场打回自修，不拿烂尾结果打扰你**。
3. **三速 RSI 自进化飞轮（杜绝“说了白说”的黑盒提示词）**：
   - **第一速（秒级热纠偏 + 总控领悟回执）**：你随口纠偏一句，或在产物库提一次改稿意见，规则 `<1s` 热推给在跑助手与 `#00 总控对话`，总控必须亲口写回具体落地方案并在面板点亮 **`[✓总控已领悟]`**；
   - **第二速（项目内主动自纠）**：单助手包揽多模块且并发槽空闲时主动提醒拆 `--worktree` 并行；同一助手返工 ≥2 次自动生成项目防坑护栏；
   - **第三速（跨项目配方蒸馏 + 优胜劣汰 + 源码自迭代）**：从历史实战与本地模型自动蒸馏跨项目 `Playbooks` 与可执行验货脚本，按有效分只挑 **Top-4 精锐准则**预装进新项目，低效废规则自动折叠退场；甚至能拉起独立 `--worktree` 给 `RexHarness` 自己的 Go 源码写补丁跑单测（配 `.prev` 一键秒级回滚）。
4. **反黑盒的可视化 TUI 中控室**：固定 `中控画布 · 待拍板 · 产物库 · 项目复盘 · 自进化 · 对话归类` 六大工作台，随时看清全局拓扑、一键拍板、用中文标题打开历史产物或升级为可编辑的 Open Artifacts。

---

## 核心能力一览

| 模块 | 你能直接感受到的效果 |
| --- | --- |
| **双层 Router-Worker + 分层并发池** | 你只跟 `#00 总控` 一个窗口说话；后台支持 6 路并发（瘦身 Codex ≤ 6、AGY ≤ 2），带 `--after` 依赖的任务在上一棒完工 **0 秒后自动接力补派** |
| **Git `--worktree` 零冲突并行** | 多名助手同时改同一仓库时自动分配 `.worktrees/` 独立分支，配合 `sa board` 共享进度，告别互相覆盖代码 |
| **Inline & Spill 单行压缩记忆** | 对话触发 `/compact` 后，2,500+ 字完整决策、红线与进化准则自动刷入本地 Markdown，窗口只注入 **~99 字单行文件指针**，不刷屏占窗口 |
| **Pre-Completion 交卷硬门禁** | 声明的文件不存在、0 字节、HTML 残缺/含冲突标记或本地端口非 200 时，由纯 Go 门禁直接打回该助手自修（最多 2 次） |
| **4 秒盘中自纠 & 6 分钟自巡检** | 自动识别 Python 证书报错、端口/SQLite 锁冲突与连续异常堆栈注入解法；每 6 分钟自动清理无窗格僵尸死账、合并重复规则 |
| **三速 RSI 自进化工作台** | 可视化浏览跨项目配方的一次通过率、查看 `#00 总控` 对每条准则的领悟回执、按 `e` 手写热规、按 `d` 蒸馏历史、按 `o` 触发系统自迭代 |

---

## 快速开始（3 分钟跑通）

### 前置依赖
- **Go 1.23+**
- **macOS / Linux** + 已安装 **Rex** 终端（`rex` CLI 在 `PATH` 中）
- 至少安装以下任一 Agent CLI：`codex`、`agy` 或 `grok`（可选：本地 `127.0.0.1:11434` Ollama / vLLM 用于零成本开放域配方蒸馏）

### 一键编译安装

```bash
git clone https://github.com/nuts-and-bytes/rex-harness.git
cd rex-harness
make install
```

> `make install` 会先运行全套单元测试，再把 `rex-harness`（含兼容别名 `rex-hub`）和一键启动器 `rex-super` 安装到 `~/.local/bin`（请确认 `~/.local/bin` 已加入 `PATH`）。

### 启动单入口 Super-Agent + 中控室

```bash
# 默认以 agy 作为 #00 总控启动（也可传 codex 或 grok）
REX_USER_NAME="Stone" REX_CONTROL_TITLE="我的中控室" rex-super agy
```

启动后会自动在 Rex 中建好双标签会话：
- **标签 1 `Router · Super-Agent`**：你唯一需要对话的入口，直接用自然语言交代多模块项目目标；
- **标签 2 `◎ 我的中控室`**：可视化工作台（按 `a` 看中文产物库，按 `r` 看项目复盘，按 `v` 看三速自进化飞轮，按 `g` 看对话归类）。

---

## 常用 CLI 命令速查

```bash
# 1. 派发隔离后台助手（支持 --worktree 独立分支与 --after 流水线依赖）
rex-harness sa dispatch --role "前端首屏改造专员" --agent agy --project "my-app" \
  --cwd ~/workspace/my-app --worktree --task "完成双语首屏卡片并跑 1440/390px 自验"

rex-harness sa dispatch --role "接口压测与验收专员" --agent codex --project "my-app" \
  --cwd ~/workspace/my-app --after "#01" --task "核验首屏构建产物与核心接口状态码"

# 2. 第一速秒级学习新准则（自动热推 #00 总控索取领悟回执 + 热推在跑助手）
rex-harness sa learn --scope global --kind guardrail \
  --rule "所有对外预览页交卷前必须校验 390px 移动端无横向溢出"

# 3. 动态学习某类安全本地命令前缀免人工审批（仍受 hardDeny 红线保护）
rex-harness sa learn --scope project --project "my-app" --kind auto_approve \
  --approve-prefix "pnpm test:unit"

# 4. 从本机历史实战蒸馏跨项目 Playbooks 与可执行验货脚本
rex-harness sa flywheel distill

# 5. 运行系统自巡检自瘦身（加 --code 可在独立 worktree 自迭代自身 Go 源码，配 rollback 秒级回滚）
rex-harness sa flywheel evolve
rex-harness sa flywheel evolve --code
rex-harness sa flywheel rollback
```

---

## 项目结构

```text
rex-harness/
├── main.go                          # CLI 入口（--control TUI / sa 编排与飞轮命令）
├── scripts/rex-super                # 一键拉起 Router + 中控室 + 后台监督员脚本
├── internal/
│   ├── superagent/
│   │   ├── runtime.go               # 分层并发池、瘦身 Codex 裁剪、流水线队列与快路径审批
│   │   ├── supervisor.go            # 纯 Go 守护进程：内存减压、防复读熔断、安全 /compact
│   │   ├── flywheel.go              # 三速 RSI 飞轮：热规领悟回执、隐式偷师、交卷硬门禁、配方蒸馏
│   │   ├── self_evolve.go           # 6 分钟运行态自巡检、双字重合去重、worktree 源码自迭代与回滚
│   │   ├── store_lock.go            # flock + CreateTemp 跨进程原子状态持久化
│   │   ├── worktree.go              # Git worktree 自动拉取与隔离管理
│   │   ├── memory.go / artifacts.go # 项目持久化主记忆、Inline & Spill 单行锚点与中文产物提取
│   │   └── runs.go / notify.go      # 多轮项目自动复盘与 macOS / 可选飞书通知
│   ├── ui/                          # Bubble Tea 可视化中控室（6 大固定工作台，亮暗自适应）
│   ├── canvas/                      # 三层节点拓扑状态机与终端授权提示词解析
│   ├── rexctl/                      # Rex 终端窗格创建、屏幕捕获与按键投递封装
│   └── provider/                    # 本地多 Agent 会话历史扫描与自动中文主题归类
└── docs/
    ├── ARCHITECTURE.md              # 深度技术架构白皮书
    ├── architecture-explorer.html   # Archify 交互式多视角架构拓扑浏览器
    └── assets/                      # 昼/夜双色产品宣贯架构全图 (hero-light/dark.webp)
```

---

## 安全与隐私边界

- **100% 本地状态存储**：所有会话状态、项目记忆与自进化飞轮账本均保存在你本机 `~/.config/rex/`，无任何云端遥测上传。
- **不可绕过的 `hardDeny` 命令红线**：即便通过 `sa learn --approve-prefix` 学习了动态免批前缀，凡包含非 `/tmp/<子目录>` 的 `rm`、路径穿越 `..`、`sudo`、`ssh/scp`、`git push/reset --hard`、重定向覆写 `>`、命令替换 `$(...)` 或外部写请求 `-X POST/PUT/DELETE` 的命令，一律强制拦截交由人工拍板。
- **源码自迭代双保险**：`sa flywheel evolve --code` 仅在独立 `.worktrees/` 分支内编译跑测试，绝不后台静默覆盖你正在运行的正式二进制，且自动保留 `.prev` 秒级回滚副本。

---

<a id="english"></a>

## English

**RexHarness** is a local-first, terminal-native **Super-Agent & Three-Speed Recursive Self-Improvement (RSI) Runtime** written in pure Go on top of the `Rex` terminal multiplexer.

Inspired by DeepSeek Harness's architectural whitepaper (*Exploring Super-agent Design: Towards a More Autonomous Agent System*), RexHarness brings the **Two-Level Router-Worker topology**, **Fast/Slow Path event filtering**, and **Inline & Spill context compaction** directly to your local machine—while extending it with four production-hardened capabilities:

1. **Heterogeneous Multi-CLI Orchestration & Zero-Bloat Process Trimming**: Combine `Antigravity (AGY)` for UI/multimodal work, dynamically MCP/plugin-trimmed `Codex` (`~50 MB` RAM per worker) in isolated `git --worktree` branches, `Grok` for live web intelligence, and local `Ollama / vLLM` models in one dependency-aware pipeline (`6` concurrent slots).
2. **0-Token Pure-Go Supervisor & Pre-Completion Deterministic Hard Gate**: A lightweight Go daemon inspects worker panes every `4s` to auto-approve safe dev commands (guarded by a strict `hardDeny` boundary), inject mid-flight fixes for SSL/port/lock/traceback loops, reap finished panes after `15s`, compress post-`/compact` memory anchors by **97%** (`2,560 -> 99` chars via disk spill), and deterministically bounce empty/broken deliverables before waking the human.
3. **Three-Speed RSI Self-Evolving Flywheel**:
   - **Speed 1 (`<1s` Hot Rule + Verifiable Router Comprehension Receipt)**: Explicit `sa learn` rules and implicit preferences learned from artifact edits/decisions are hot-synced to running workers and `#00 Router`, which writes back an explicit execution plan (`[✓ Router Understood]`).
   - **Speed 2 (Proactive Lookahead & Auto-Friction Guardrails)**: Flags overscoped serial tasks when parallel slots are idle and auto-induces project guardrails when a worker hits `>= 2` rework steers.
   - **Speed 3 (Cross-Project Playbook Distillation, Fitness Pruning & Worktree Self-Evolution)**: Distills historical runs into reusable domain Playbooks + executable `checks/*.sh` scripts, injects strictly the **Top-4 highest-fitness rules**, auto-folds ineffective rules, and can dispatch an isolated `codex --worktree` engineer to patch and unit-test `RexHarness` itself (with 1-second `.prev` binary rollback).
4. **Visual TUI Control Room**: Six pinned workspaces (`Canvas · Decisions · Artifacts · Project Retro · Self-Evolution · Conversations`) built with Bubble Tea.

### Quick Start

```bash
git clone https://github.com/nuts-and-bytes/rex-harness.git
cd rex-harness
make install
rex-super agy
```

### License

Released under the [MIT License](LICENSE).
