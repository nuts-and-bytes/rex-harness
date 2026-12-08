# RexHarness 技术架构白皮书

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/hero-dark.webp" />
  <source media="(prefers-color-scheme: light)" srcset="assets/hero-light.webp" />
  <img alt="RexHarness 产品宣贯与技术架构全图" src="assets/hero-light.webp" width="100%" />
</picture>

本文档详述 **RexHarness** 的内部工程实现：如何不依赖云端容器或特定模型 SDK，基于终端复用器（`Rex`）与纯 Go 守护进程构建一套**连续交互、异构多引擎并发、零 Token 确定性监督且具备三速 RSI 自进化飞轮**的本地 Super-Agent 运行时（配套提供单文件离线可交互视图 [`docs/architecture-explorer.html`](architecture-explorer.html)）。

---

## 1. 设计起点：对 DeepSeek Harness Super-Agent 构想的本地工程化与演进

DeepSeek Harness 在《Exploring Super-agent Design: Towards a More Autonomous Agent System》中指出了单会话 Coding Agent 的核心瓶颈：**单任务吞吐受限于模型，但多任务并行受限于人类只能同时盯住 3–5 个终端标签页的注意力上限**。

RexHarness 将该文提出的四项核心系统原则落地为纯 Go 本地进程总线，并针对真实多模型生产环境补齐了四块原文未覆盖的工程机制：

| 系统维度 | DeepSeek Harness 架构构想 | RexHarness 本地工程实现与演进 |
| --- | --- | --- |
| **双层解耦** | Router 保持连续上下文，Worker 隔离执行 | `#00 总控会话` 永不执行耗时命令；后台分层池支持最多 **6 路并发**（瘦身 `Codex` ≤ 6、`AGY` ≤ 2）+ `--worktree` Git 物理隔离 |
| **异构模型调度** | 基于同一插件框架（Cordis）替换 Adapter | 直接编排原生 CLI：`AGY`（视觉/多模态）、**动态剥离冗余 MCP/插件压至 ~50 MB 的瘦身 `Codex`**、`Grok`（实时公网情报）与本地 `vLLM/Ollama` |
| **Fast / Slow Path** | 确定性代码先滤除低信噪比事件，再调大模型 | 纯 Go 守护进程（`0 Token`）每 **4 秒**巡检终端流：安全命令自动放行 + `hardDeny` 硬红线、盘中异常自纠、完工 **15 秒**自动收窗释放内存 |
| **Inline & Spill 记忆** | 上下文内保留稠密摘要，长状态溢出外部按需召回 | 达到轮次/水位自动 `/compact` 后，将 2,500+ 字完整决策与准则刷入磁盘 Markdown，仅向窗口注入 **~99 字单行文件指针（节省 97% 窗口空间）** |
| **质量门禁（新增）** | 依赖 Worker 自觉或事后 PR 审查 | **Pre-Completion 确定性硬门禁**：交卷时毫秒级校验产物文件存在且非空、HTML 结构闭合无冲突标记、本地 HTTP 200，半成品当场打回自修 |
| **三速自进化（新增）** | 未涉及跨项目经验沉淀与运行时自迭代 | **三速 RSI 飞轮**：① `<1s` 热规注入 + 总控亲口领悟回执；② 返工与盘中报错自动生成防坑护栏；③ 跨项目实战配方蒸馏 + 有效分优胜劣汰 + 独立 worktree 改自身源码 |

---

## 2. 核心子系统实现

### 2.1 跨进程原子状态机（`internal/superagent/store_lock.go`）
总控 CLI、多个并行 Worker 的 `sa report` 短进程、后台 `supervisor` 守护进程以及 TUI 中控室会同时读写 `~/.config/rex/superagent.json` 与 `~/.config/rex/flywheel/ledger.json`。
- 采用 `syscall.Flock(LOCK_EX)` 文件锁配合 `os.CreateTemp` + `Sync()` + `os.Rename()` 原子替换与递增 `Revision` 计数，杜绝高并发汇报下的状态覆盖（Lost Update）或半写 JSON 损坏。
- `SteerWorker` 内置终态复活守卫：已关闭回收窗格的终态任务拒绝盲目注字，引导走 `retry` 或新派单。

### 2.2 动态零膨胀 Codex 裁剪（`buildLeanCodexArgs`）
在本地同时开 5 个默认配置的 Coding CLI 往往会拉起数十个 Node/Python MCP 子进程，瞬间吃满数 GB 内存。
- `RexHarness` 在拉起 `codex` Worker 前动态解析 `~/.codex/config.toml`，对当前任务不需要的 `mcp_servers.<name>.enabled=false`、`plugins.<id>.enabled=false` 与后台记忆索引逐一注入无引号覆盖参数，将单 Worker 常驻占用压至 **~50 MB**。

### 2.3 纯 Go 快路径监督员与两道质量防线（`supervisor.go` / `flywheel.go`）
1. **盘中 4 秒实时自纠探针（`DetectMidFlightScreenFriction`）**：
   复用 4 秒一次的 `rex capture` 终端快照（零额外进程开销），实时捕获 macOS Python `CERTIFICATE_VERIFY_FAILED`、`EADDRINUSE` 端口冲突、`SQLite database is locked`、`git index.lock` 以及连续 ≥3 次重复异常堆栈死循环，在任务烂尾前按 90 秒冷却节流自动向窗格注入针对性排障提示。
2. **交卷前确定性硬门禁（`ValidateCompletionGate`）**：
   当 Worker 调用 `rex-harness sa report --kind completed` 时，系统先在 `<15ms` 内核验：声明的本地路径必须真实存在且 `size > 0`；网页/预览任务必须附带可打开产物且 HTML 标签闭合、无 `<<<<<<<` 冲突标记；本地服务链接必须返回 HTTP `200..399`。未过关直接保留 `running` 状态并向该 Worker 窗格打回自修（上限 2 次防止死循环），不拿半成品打扰用户。

### 2.4 三速 RSI 自进化飞轮与系统自迭代（`flywheel.go` / `self_evolve.go`）
- **第一速（显式 + 隐式学习 & 总控领悟回执）**：支持 `sa learn` 显式写入，也会在用户于中控室 `产物库` 提改稿意见、`待拍板` 写自定义取舍、或下发纠偏指令时自动提炼 `implicit_feedback` 准则；规则会同步推送给在跑 Worker 与 `#00 总控对话`，并要求总控调用 `sa flywheel ack --id <ID> --plan "..."` 写回具体落地方案，在中控室点亮 **`[✓总控已领悟]`**。
- **第二速（过重串行预判 & 返工自生护栏）**：单人包揽多模块且并发槽空闲时主动向总控发 `--worktree` 并行建议；同一 Worker 累计 `SteerCount >= 2` 自动生成防重犯项目准则。
- **第三速（跨项目配方蒸馏、Top-4 注意力预算与源码自迭代）**：
  - 从历史与现役项目实战统计一次通过率，结合本地 `Ollama / vLLM`（`127.0.0.1:11434`，离线自动退化为本地词簇聚类）为新出现领域自由长出跨项目 `Playbook` 及配套可执行验货脚本 `~/.config/rex/flywheel/checks/*.sh`。
  - 每条规则追踪注入后的真实零返工通过次数与返工次数，动态计算 `RuleFitnessScore (10..99)`：每次派单严格只挑 **Top-4** 最高分规则注入防上下文稀释；护航 ≥5 次仍高频返工的低效规则自动标记 `AutoFolded` 淘汰。
  - 后台每 6 分钟自动执行运行态自迭代（回收无窗格僵尸死账、基于中文双字 Bigram Jaccard 合并重复规则、审计记忆锚点压缩率）；执行 `sa flywheel evolve --code` 时自动备份 `.prev` 二进制并在独立 `--worktree` 分支派瘦身 `codex` 修改自身 Go 源码并跑通全套单测，支持 `sa flywheel rollback` 秒级原子回滚。
