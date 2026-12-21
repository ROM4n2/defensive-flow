---
title: "ADR-0011: 河道并行支流模型、静默分级汇流与前端轻量开源复用策略"
date: 2026-12-21
status: accepted
decision-makers: ROM4n2
---

# ADR 0011：河道并行支流模型、静默分级汇流与前端轻量开源复用策略

> **演进关系**：本 ADR 继承 [ADR 0010](0010-conversational-coordinator-architecture.md) 的对话式协调者、长会话运行时与零 Hook 上下文污染原则，并将其 Phase 2 单 Worktree 阻塞派工演进为**形态甲「河道并行支流与分级汇流」工作台**；同时依据 [ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md) §3.3 务实依赖策略，明确前端流式 Markdown 与轻交互的开源复用方案。

## 1. 背景与问题陈述

在 [ADR 0010](0010-conversational-coordinator-architecture.md) 落地 M1–M4 后，使用 `bin/dfs-flow-desktop.exe` 对真实仓库 `coKernel` 与 `opencode-acp` 进行 dogfooding，暴露出单线阻塞派工的五类体感瓶颈（完整调研与路由表见 [docs/research/README.md](../research/README.md) 与 [04-river-flow-model.md](../research/04-river-flow-model.md)）：

1. **派工锁死主河道、无法并行推进**：M4 的 `DispatchWorker` 与主河道共享同一把会话锁 `session:<id>`。一旦派工给 Worker，用户既无法继续与协调者讨论下一件事，也无法再并行开启支流 B，体验退化回线性「等待 → 人工搬运上下文 → 下一步」。
2. **原始派工任务书被覆盖或不可见**：派工抽屉擅自将协调者上一条回复预填进输入框，且 Worker 完成后主时间线难以直观追溯到底派发了什么原始任务书、也无法直接潜入该 Worker 线程连续纠偏。
3. **视觉噪声淹没正文**：思考块与十余次工具调用胶囊风格与正文过于接近，长对话产生严重阅读疲劳。
4. **缺少内联补全与异步防连点反馈**：输入框空态塞入冗长说明，输入 `/` 无命令补全、输入 `@` 无法引用支流；「打开 Worktree」「运行测试」按钮缺少即时 `loading`/禁用态与 Toast 反馈，用户在 2 秒等待期内连续点击 4 次直接弹出 4 个系统终端。
5. **缺少统一的运行中实时态与体系级反馈通道**：并行支流如果只在完工后回推消息，用户无法看到运行中的支流节点，也无法中途潜入观看流式输出；而工具链缺陷、上游 CLI Bug 或长期流程改进建议缺少显式上浮主河道的通道。

## 2. 决策驱动因素

1. **形态甲三栏河道布局（拒绝 Node-Graph 乱麻与看板打地鼠）**：
   - **左栏**：项目 / 会话列表、`+ 新对话`、Agents 管理、**预留「插件」扩展槽位**、左下角设置与诊断。
   - **中栏（主角）**：顶部极简**河道地图条**（`主河道` | 各支流状态胶囊 | `+ 新支流`）+ 主河道对话流（高对比度正文、默认折起的「执行过程」暗流条、运行中支流活体水牌、L0/L1/L2 汇流卡）+ 点击潜入单条支流视图（`← 返回主河道`，首条气泡明文展示原始任务书，可直接追问纠偏）。
   - **右栏**：Git Graph / 改动 Diff / 项目文件与产物。
2. **真正的非阻塞并行**：主河道与每条支流拥有**独立并发锁、独立长会话（ACP / CLI resume）、独立 Git Worktree 与分支、独立消息流**；支流启动完成 Worktree 准备并写入 `Status: "running"` 后**立即推送实时事件**，且首轮即可按统一键 `session:<id>:trib:<tribID>` 中途取消。
3. **后台静默 Verifier 与 L0 / L1 / L2 分级汇流**：
   - 支流 Worker 完工并提交到自身隔离 Worktree 后，后台静默运行轻量验证（不抢焦点、不阻塞主河道）：
     - **`L0`（平静汇流）**：验证通过或纯调查任务无改动 → 主河道安静落下极简汇流卡（精简结论 + Diff 统计 + 操作按钮）。
     - **`L1`（支流内消化）**：首次局部验证失败 → 仅在支流节点亮 amber 提示，用户潜入支流即可让 Worker 修一轮，不把噪音灌进主河道。
     - **`L2`（主动上浮主河道）**：① **阻断型工程问题**（执行报错、连续验证失败 `>= 2` 次、冲突/越界风险）；② **体系进化与长期提效建议**（发现工具链、上游 CLI/Skill 缺陷需提 Issue 或工程流程可一劳永逸优化之处，标记 `【体系改进建议】`）→ 主动带着结构化摘要浮回主河道，与用户和协调者共同拍板。
4. **零 Hook 显式上下文交接**：
   - 分流时派工抽屉**默认留空**，提供显式「引用协调者最近回复」按钮；首条消息完整明文保留原始任务书。
   - 汇流时默认仅落汇流卡；仅当用户点击「汇入主线」或在主河道使用 `@<tribID>` / `@trib:<id>` 显式引用时，才将该支流的精简结论与 Diff 摘要干净地附加给协调者。
5. **视觉分层与防回归硬约束**：
   - Thinking 与 N 次 Tool 调用合并为**单行可折叠「执行过程」暗流条**（运行中滚单行最新动作，结束后默认收起；折叠状态严格按 `messageId` 与流式 delta 更新解耦，避免 Zed 踩坑回归）。
   - 正文 Markdown 提权（去重外框、加深正文色与层级对比）；所有外部异步动作统一 `loading` + 禁用 + Toast 反馈。

## 3. 备选方案与开源模块复用评估（遵循 ADR-0009 §3.3）

> 下列 npm 版本、许可证与传递依赖均为 `2026-12-21` 在本机执行 `pnpm view` 实测结果（Tier A）。

### 3.1 前端流式 Markdown 渲染

- **方案 1（采用）：`remend@1.5.2` + `marked@18.4.2`（`marked.lexer`）+ 现有 `react-markdown@^10.1.0`**
  - **`remend@1.5.2`**（Apache-2.0，**0 传递依赖**）：Vercel 从 `streamdown` 中拆出的独立未闭合 Markdown 语法自愈预处理器，无 Tailwind CSS 要求，专治流式期间半截代码块、未闭合 `**bold**` 和半截链接导致的跳闪。
  - **`marked@18.4.2`**（MIT，**0 传递依赖**）：仅用 `marked.lexer` 将长消息切分为顶层 Markdown 块；已完成的前序块通过 `React.memo` 缓存跳过重渲染，仅末尾活跃块走 `remend` + `react-markdown` + `remark-gfm`。
  - **优点**：零样式体系冲突、零额外重型运行时、两个新包均为 0 传递依赖、直接复用仓内已有 `react-markdown` 渲染管线。
- **方案 2（否决）：直接整包引入 `streamdown`（Apache-2.0）**
  - **缺点**：`streamdown` 强依赖 Tailwind CSS（需在 CSS 中配置 `@source "../node_modules/streamdown/dist/*.js"` 扫描类名），而本仓库桌面前端采用纯 CSS（`styles.css`）；整包引入会破坏样式或被迫背入 Tailwind 构建链。
- **方案 3（否决）：自研正则未闭合语法补全 + JS `setInterval` 打字机**
  - **缺点**：正则修补边界脆弱，属于重复造轮子；JS 定时器会引入延迟与流式状态失步（见 [01-single-agent-ux.md](../research/01-single-agent-ux.md)）。

### 3.2 非阻塞通知与防连点反馈

- **采用：`sonner@2.0.8`**（MIT，**0 传递依赖**，兼容 React 19，~9.2 kB gzipped）
  - 原生支持 `toast.loading` / `toast.promise` / `toast.success` / `toast.error` 与带动作按钮的轻量堆叠 Toast，直接承载「打开 Worktree」「运行测试」即时反馈及 L0/L2 汇流到达提示，替代手写单条字符串 toast。

### 3.3 输入框内联 `/` 与 `@` 补全

- **采用：复用已安装的 `cmdk@^1.1.1`（MIT）+ 原生 `<textarea>`**
  - 仓内 `desktop/frontend/package.json` 已安装 `cmdk@^1.1.1`，结合原生 `<textarea>` 光标触发检测（行首 `/`、光标处 `@`）与轻量键盘浮动菜单（`↑`/`↓`/`Tab`/`Enter`/`Esc`）。
- **否决：`react-mentions` / `react-mentions-ts` / 富文本框架（Draft/Slate/Lexical）**
  - 原版 `react-mentions` 已基本停维且与 React 19 peer deps 冲突；`react-mentions-ts` 与重型富文本编辑器对「`/` 命令 + `@` 支流 ID 引用」来说样式覆写和包体积成本均高于收益。

### 3.4 Go 后端运行时与明确不引入项

- **Go 后端（零新增外部依赖，L1 标准库优先）**：继续复用已有 `github.com/coder/acp-go-sdk v0.20.0`（0 传递依赖）与 `internal/proc`（裁剪移植自 MIT `gastownhall/gascity`），使用标准库 `sync` / `context` 实现每支流独立锁、独立 Worktree 与 `OnStarted` 实时推送。
- **明确不引入**：
  - `@assistant-ui/react`（MIT）：现阶段交互卡片复杂度尚未超过轻量栈维护边界，按需后续再评。
  - `xyflow` / 任意 Node-Graph 库：违背形态甲「拒绝 Node-Graph 乱麻」原则。
  - ORCA 式侵入式 Hook / Skill 跨 Agent 编排：严重污染模型上下文与注意力。

### 3.5 协调者主动派发并行支流与全局模式（`auto` / `confirm`）

- **问题**：仅靠用户手动复制回复贴进「新支流」抽屉，仍会退化为“人肉搬运工”。
- **决定**：新增全局设置 `branch_dispatch_mode`（持久化于 `workbench-index.json`）：
  - **`auto`（默认，全自动派发）**：协调者输出结构化派工块后，桌面桥接层在后台并发拉起对应隔离支流（不阻塞主河道返回），实时弹出活体水牌。
  - **`confirm`（半自动确认卡）**：协调者回复下方渲染「拟派并行支流」确认卡片（完整任务书、可选 Worker），点击启动后才创建 Worktree。
- **跨后端零 Hook 载体**：V1 采用 ```` ```dfs-branch ```` JSON 块 + Go 标准库 `encoding/json` 解析，天然兼容 `opencode-acp`、`agy-acp` 与 `codex-cli`/`claude-cli`，无需各家私有 MCP 注入；同时预留平滑升级路径至原生 ACP `NewSessionRequest.McpServers`（`github.com/coder/acp-go-sdk v0.20.0`），复用同一套 `BranchProposal` / `StartTributaryRequest` 契约。

## 4. 领域模型、事件协议与单源真相（SSOT）

- **数据层级**：`Project -> Session (Main Stem) -> Tributaries[] (Worktree + Branch + SessionKey + JSONL)`。
  - 主河道持久化：`<sessionsDir>/<sessionID>/session.json` + `messages.local.jsonl`。
  - 支流独立持久化：`<sessionsDir>/<sessionID>/tributaries/<tribID>/tributary.json` + `messages.local.jsonl` + `worktree/`。
- **单源真相（SSOT）**：
  - 河道地图条与主河道中的「运行中活体水牌」**唯一派生自** `SessionView.Tributaries` 与 `tributary:updated` 实时事件，**禁止**向主河道 `messages.local.jsonl` 写入临时“运行中”假消息。
  - `kind: "confluence"` 消息作为持久里程碑落在主河道时间线中，记录汇流时刻的 `ConfluenceCard`（级别、原因、结论、体系改进建议、提交与验证摘要、`absorbed` 状态）。
- **事件协议**：
  - `session:delta`：携带 `session_id`、`lane_id`（`"main"` 或具体 `tribID`）、`message_id`、`kind`、`delta`、`detail` 等，供前端按 Lane 分桶合批渲染。
  - `session:updated`：主河道元数据、消息或支流摘要列表更新。
  - `tributary:updated`：支流创建并进入 `running` 时**立即推送一次**，并在每轮完工、追问、验证或汇入主线后更新推送。

## 5. 对既有 ADR 的修订、演进与废弃声明

| 既有 ADR | 关系 | 保留项 | 修订 / 降级 / 废弃项 |
| --- | --- | --- | --- |
| [ADR 0002](0002-git-verification.md) | `Reaffirms / Demotes` | 隔离 Git Worktree、绝不自动合并 | 严格单提交 SHA 阻塞门禁降级为可选安全带，日常由支流后台静默 Verifier 提供反馈 |
| [ADR 0006](0006-modular-architecture-and-dependency-policy.md) | `Reaffirms` | 单向依赖 DAG、`internal/proc` 唯一子进程出口、禁止长期双轨包袱 | — |
| [ADR 0007](0007-heterogeneous-multi-agent-roles-and-acp.md) | `Retains / Deprecates` | 异构多 Agent 角色与原生 ACP 协议插槽 | 六阶段硬线性状态机维持冻结，待 M5b 狗食通过后整块退场 |
| [ADR 0008](0008-structured-event-stream-git-graph-and-delivery-workbench.md) | `Amends / Partially Supersedes` | `StreamEvent`、纯 Git Graph、`TerminalPort` 外部终端逃生舱 | Vibe-Kanban 交付闸门主画布及“不渲染聊天气泡”约定已被河道对话工作台取代 |
| [ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md) | `Extends / Amends` | Project-First 常驻项目列表、声明式扩展注册表（左栏预留插件槽）、§3.3 务实分级依赖策略 | `ConfirmPlan` 强制原子冻结 `task.json`/`spec_sha256` 处于降级退场态 |
| [ADR 0010](0010-conversational-coordinator-architecture.md) | `Evolves / Amends` | Phase 1 长驻对话协调者、有状态会话池、零 Hook 上下文污染 | Phase 2 单 Worktree 阻塞派工（`DispatchWorker` / `RunSessionVerify`）标记为过渡期兼容路径，演进为多支流非阻塞 `StartTributary` + 静默 Verifier + L0/L1/L2 汇流 |

## 6. 权衡与四类已知缺陷前置核查

- **正面影响**：彻底解除派工阻塞，支持主河道讨论与多条隔离支流并行；后台静默验证与 L0/L1/L2 分级大幅降低注意力噪音；体系进化建议通道让工具链与流程问题可一劳永逸解决；前端借力零传递依赖的成熟 MIT/Apache-2.0 小包显著改善流式渲染与反馈体感。
- **负面影响与缓解**：多支流并行增加了前端 Lane 状态管理复杂度与磁盘 Worktree 数量；通过统一 `useRiverFlow` 按 `lane_id` 分桶、严格 SSOT 以及后续 M6 清理旧路径控制复杂度。
- **四类已知缺陷前置核查（Known Defect Classes Pre-Check）**：
  1. **错误分类宽度**：支流执行失败、验证失败与 Worktree/Git 准备错误分别透传根因文本，并在 `L1` / `L2` 分级原因中清晰展示。
  2. **取消上下文清理**：首轮 `StartTributary` 在 `OnStarted` 内将 bridge `active` 取消句柄重键为统一的 `session:<id>:trib:<tribID>`，确保 `CancelTributaryTurn` 在 Worktree 准备、Worker 执行与静默验证期间均可即时取消；退出时使用 `context.WithoutCancel` 刷盘并保存已收部分输出。
  3. **绝对进度语义**：支流列表、消息数、改动文件数、验证失败计数与 `absorbed` 状态全部由磁盘持久化 `tributary.json` 与 `messages.local.jsonl` 派生。
  4. **单一真源**：`session:delta` / `tributary:updated` / `session:updated` 与 `SessionView.Tributaries` 由 `internal/app` 唯一定义；前端禁止向主河道消息流插入虚假临时运行态消息。

## 7. 参考与证据分级

- **Tier A（仓内源码与实测，2026-12-21）**：
  - [desktop/frontend/package.json](../../desktop/frontend/package.json)（已安装 `react-markdown@^10.1.0`、`remark-gfm@^4.0.1`、`cmdk@^1.1.1`、`lucide-react@^1.94.0`）
  - `pnpm view remend/sonner/marked version license dependencies --json`（`remend@1.5.2` Apache-2.0 0-dep；`sonner@2.0.8` MIT 0-dep；`marked@18.4.2` MIT 0-dep）
  - [internal/app/tributary.go](../../internal/app/tributary.go)、[internal/app/tributary_exec.go](../../internal/app/tributary_exec.go)、[desktop/bridge/tributary.go](../../desktop/bridge/tributary.go)（提交 `af79136`）
- **Tier B（调研知识库，2026-12-21）**：
  - [01-single-agent-ux.md](../research/01-single-agent-ux.md)
  - [02-oss-runtimes-and-guis.md](../research/02-oss-runtimes-and-guis.md)
  - [03-multi-agent-workbenches.md](../research/03-multi-agent-workbenches.md)
  - [04-river-flow-model.md](../research/04-river-flow-model.md)
