---
title: "ADR-0010: 转向对话式协调者架构、长会话运行时、可选安全带与渐进退场策略"
date: 2026-12-21
status: accepted
decision-makers: ROM4n2
---

# ADR 0010：转向对话式协调者架构、长会话运行时、可选安全带与渐进退场策略

> **已演进至 [ADR 0011](0011-river-flow-parallel-tributaries-and-confluence.md)**：Phase 1 长驻对话协调者与零 Hook 原则完整延续；Phase 2 单 Worktree 阻塞派工（`DispatchWorker` / `RunSessionVerify`）演进为 ADR-0011 非阻塞并行支流、后台静默 Verifier 与 L0/L1/L2 分级汇流。

## 1. 背景与问题陈述

在 [ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md) 落地后，使用 `bin/dfs-flow-desktop.exe` 对真实仓库 `coKernel` 与 `opencode-acp` 进行 dogfooding 暴露出 **路线 B（硬编码线性状态机）** 的四个结构性缺陷：

1. **交互被硬状态机绑架**：现有 `intake -> plan -> build -> verify -> review -> complete` 六阶段线性流与割裂的「结构化执行流 / 只读追问」分区，迫使用户在尚不了解仓库现状时就面对表单、强制探索门槛与“生成方案 → 冻结契约 → 交接”打卡流，无法像正常使用 Coding Agent 一样自由沟通、按需让协调者写计划。
2. **每轮冷启动子进程开销高且断上下文**：`internal/executor/acp.go` 每次 `Prompt` 结束即关闭 stdin 并终止进程；`internal/executor/codex.go` 每轮重跑 `--version` 与 `login status`；`internal/executor/claude.go` 强制传入 `--no-session-persistence`。这种无状态冷启动既拉长首字延迟，也丢掉了会话上下文连续性。
3. **防造假与审计反客为主**：早期围绕 [ADR 0002](0002-git-verification.md) 建立的 SHA 绑定验收、不可变 `task.json` 哈希冻结与写锁审计，本意是防止误放行，但在主流程尚未跑通、体感尚未自然之前就膨胀为前台门禁与核心复杂度来源，使日常开发和维护成本急剧升高。
4. **并行工作台（ORCA 等）的经验与反例**：Git Worktree 隔离确实有价值，但通过侵入式 Hook / Skill 硬塞跨 Agent 交接指令极其生硬，且严重污染模型上下文、分散注意力。

## 2. 决策驱动因素（北极星原则）

1. **自然对话优先（Architecture A）**：前台收敛为单一连续、流式的协调者对话区（正文与气泡同步流式生长，思考块在顶部折叠，工具调用以内联胶囊呈现）；废除前台强制表单、强制探索门槛与强制阶段打卡。
2. **能跑通优先，防造假与安全防护退居后台安全带**：默认只守三条轻量底线——**写操作在隔离 Git Worktree 中进行（不污染主分支）、绝不自动合并、不修改外部 Agent 的全局配置**。严格 commit SHA 验收、不可变契约哈希冻结、防篡改证据链与更严的沙箱越界防护降级为**可选/后置增强**，待实际观察到 Agent 脱离沙箱或 Worktree 越界后再按需开启或加固。
3. **有状态长会话优先于冷启动**：ACP 后端保持长连接进程与会话复用（同一进程内多轮 `session/prompt`）；CLI 后端优先会话 `resume` 与探测结果缓存。
4. **干净交接、零 Hook 上下文污染**：协调者向 Worker（Codex / Claude / OpenCode 等）派工只传显式精简的任务摘要或计划文档路径 + 隔离 Worktree，严禁通过侵入式 Hook / Skill 劫持模型注意力。
5. **面向 C（ADE）预留干净底座、渐进演进**：领域模型收敛为 `Project -> Session -> Workspace (Repo / Worktree)`。当前先做好单协调者会话 + 按需派 Worker；未来放开同项目并列多个 Session / Worktree 面板即可平滑扩展为 C 类 ADE，无需推翻底层。

## 3. 备选方案与开源复用调研

### 3.1 总体协作路线

- **方案 1（采用）：A（对话式协调者 + C-ready 数据模型）**
  - 前台是连续流式长会话，开发者自然探讨项目与需求，随时显式触发让协调者写计划或派 Worker 到隔离 Worktree 实施，结果与 Diff 自然回流对话流及右侧视图。
  - **优点**：体感自然、上下文连续、无 Hook 污染，同时为未来多会话并行 ADE（C）保留统一数据模型。
  - **缺点**：需要重构前端对话气泡流与后端有状态会话池。
- **方案 2（否决）：继续在 B（硬编码线性状态机）上打 UI 补丁**
  - **缺点**：治标不治本，越补越臃肿，无法解决日常开发非线性交互的本质矛盾。
- **方案 3（否决）：首版即建设重型 C（ORCA 类多会话并行 ADE + Hook/Skill 自动交接）**
  - **缺点**：跨 Agent 协作依赖侵入式 Hook/Skill 会严重污染模型注意力，且初期工程面过大。
- **方案 4（否决）：D（去中心化 Swarm 群聊接力）**
  - **缺点**：Peer-to-Peer 自由踢皮球容易死循环，调试和收口成本最高。

### 3.2 旧硬状态机退场策略（决策 1A）

- **方案 1（采用 · 1A）：渐进退场**
  - 本 ADR 正式宣告现有 `internal/workflow` 硬阶段闸门与 `task.json` / `spec_sha256` 强制冻结路径进入**降级冻结期**（仅保持可编译、可测试，不再继续叠加新交互补丁）。待 Phase 1–2 新协调者链路真机跑通后，整块清理删除，避免长期双轨与大断档。
- **方案 2（否决 · 1B）：立即硬删全部旧状态机与 `wb` 闸门代码**
  - **缺点**：改动面过宽、中间不可运行窗口长，不利于稳步验证新运行时。

### 3.3 第一版协调者派工触发机制（决策 2A）

- **方案 1（采用 · 2A）：显式轻触发 + 预留自动工具/MCP 插槽**
  - 第一版由用户在对话中随时通过轻量动作（或 `/dispatch`）把当前讨论摘要/方案派给选定 Worker 在隔离 Worktree 执行；底层接口预留 Tool/MCP 回调插槽，待各家 CLI 稳定后再按需开启协调者自主派工。
  - **优点**：零厂商绑定、零 Hook 上下文污染、实现最轻量。
- **方案 2（否决 · 2B）：首版即内嵌 MCP Server 并适配各家 CLI 注入**
  - **缺点**：需要同时处理 Codex / OpenCode / Claude 的 MCP 注入与权限差异，首版复杂度过高。

### 3.4 `agent-runtime` 与 MIT / Apache-2.0 开源模块复用评估

- **直接复用（零新增依赖，Tier A）**：
  - 仓内已引入 `github.com/coder/acp-go-sdk v0.20.0`（0 传递依赖）。经 `go doc github.com/coder/acp-go-sdk.ClientSideConnection` 实测，其原生提供 `Initialize` / `NewSession` / `LoadSession` / `ResumeSession` / `CloseSession` / `ListSessions` / `Prompt` / `Cancel` / `SetSessionMode` / `UnstableForkSession` 等完整长会话原语。
  - 上游 ACP 生态（Apache-2.0 `agentclientprotocol/claude-agent-acp`、`agentclientprotocol/codex-acp` 及 MIT `opencode acp`）可逐步将多 Agent 统一到长连接 ACP 协议，避免为每家 CLI 重复编写脆弱的文本解析。
- **架构借鉴（MIT，Tier B）**：
  - `gastownhall/gascity`（MIT，亦为 `internal/proc` 裁剪来源）Layer 0–1 的 `runtime.Provider` 接口分层（将生命周期、输入投递、存活探测、元数据与上层编排解耦，支持 `acp` / `subprocess` / `fake` 插槽）。本项目借鉴其分层思想升级 `internal/executor` 为有状态会话运行时，但**不引入**其重型 Dolt / Beads / tmux 运维栈。
- **评估后不整包引入（Tier B）**：
  - `coder/agentapi`：侧重 HTTP + PTY 屏幕抓取控制 TUI，而本项目已具备原生 ACP 与结构化事件流。
  - `kart-io/goagent`、`Protocol-Lattice/go-agent`、`OpenHands`、`intelligent-iterations/ii-agent-runtime`：偏向自持 LLM API Key 或重型图/容器运行时，与本地已登录异构 CLI / ACP 编排定位错位。
- **前端流式对话 UI 评估（MIT，Tier B）**：
  - Phase 1 优先复用现有轻量前端依赖（`react-markdown` + `remark-gfm` + `lucide-react`）实现单一连续流式气泡、顶部可折叠思考块与内联工具胶囊；若后续会话分支与交互式工具卡片复杂度明显上升，再按 [ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md) §3.3 评审引入 `@assistant-ui/react`（MIT）。

## 4. 四层目标架构与渐进演进路线图

```text
Layer 4 · 表现层（Presentation）
  desktop/frontend      — 单一流式对话气泡（字与气泡同步生长、折叠思考、内联工具胶囊）+ 右侧 Git Graph / Diff / 文件
  cmd/dfs-flow          — 轻量 CLI 入口
        ↓
Layer 3 · 会话与协调层（Session & Coordinator）
  internal/session      — Project -> Session -> Workspace 长会话生命周期、流式消息持久化、计划/产物引用
  internal/coordinator  — 对话式协调者编排：自然对话、显式轻触发派 Worker 到隔离 Worktree、结果/Diff 回流
        ↓
Layer 2 · 运行时与工作区底座（Runtime & Workspace，复用现有稳固资产）
  internal/executor     — 升级为有状态会话池（ACP 长连接复用 + CLI resume + 探测缓存 + 统一流式事件）
  internal/proc         — 保留：跨平台子进程与进程树回收
  internal/workspace    — 保留：Git 探测、Worktree 隔离、Graph & Diff
        ↓
Layer 1 · 可选安全带插槽（Optional Safety & Verification，锦上添花、非阻塞）
  internal/verifier     — 按需独立跑测试（可选触发）
  internal/evidence     — 可选证据归档与校验（退居后台，不再主导前台流转）
```

**演进节奏**：
- **Phase 0（立宪，当前）**：落地本 ADR 并同步更新 `AGENTS.md` 与 `docs/project.md`。
- **Phase 1（长会话运行时 + 单一流式对话体感）**：`ACP` 升级为长驻会话复用（多轮共享进程与 session）；CLI 适配器消除每轮无谓 `--version` / `login status` 重复探测并接入 `resume`；前端合并为单一连续流式对话气泡（正文流式吐字 + 折叠思考块 + 内联工具胶囊），撤除前台强制阶段条与契约冻结卡。
- **Phase 2（显式轻派工到 Worktree + 结果回流）**：对话内提供轻量派工动作 / `/dispatch`，将选定讨论摘要或计划文档派给指定 Worker 在隔离 Worktree 执行，完成后将 Diff 与可选测试结果回流对话流与右侧 Git Graph / Diff。
- **Phase 3（整块退场 + 按需向 C 扩展）**：确认新协调者链路真机稳定后整块删除旧硬状态机与强制冻结代码；按需在 `Project -> Session -> Workspace` 上放开同项目多会话并列 Worktree 视图，以及可选的后台验证/沙箱增强插槽。

## 5. ADR 修订与降级声明（Amendments / Waivers）

- **`Demotes / Amends ADR-0002`**：完整保留“写操作在隔离 Git Worktree 进行、绝不自动合并”；将“仅验收指定 commit SHA 才可放行”降级为可选后台增强能力，不再阻塞日常对话与交付。
- **`Demotes / Amends ADR-0007`**：保留异构 Agent 角色与原生 ACP 协议插槽；废止前台必须按 `intake -> plan -> build -> verify -> review -> complete` 六阶段线性推进的强约束。
- **`Amends ADR-0009`**：保留 Project-First 常驻项目列表、扩展插槽与 §3.3 务实分级依赖策略；取消 `ConfirmPlan` 强制原子冻结 `task.json` / `spec_sha256` 作为前台必经门禁（仅在用户主动启用严格证据模式时使用）。
- **`Reaffirms ADR-0006`**：继续坚守单向依赖 DAG、禁止上帝包与长期双轨包袱、`internal/proc` 唯一子进程出口与不改外部 Agent 全局配置。

## 6. 权衡、护栏与四类已知缺陷前置核查

- **正面影响**：日常编码回归自然流畅的对话体验；消除每轮冷启动延迟与上下文割裂；大幅削减为硬状态机打补丁的维护债；为未来多会话并行 ADE（C）保留干净边界。
- **负面影响与缓解**：放松默认前台闸门后，模型在自由对话中的行为自由度更高；缓解方式是默认坚持 **Worktree 隔离 + 不自动合并 + 可视化 Diff 人工确认**，并在未来真机观察到越界行为时再针对性挂载后台安全带。
- **四类已知缺陷前置核查（Known Defect Classes Pre-Check）**：
  1. **错误分类宽度**：长会话运行时需区分永久配置/认证/协议错误（如二进制缺失、认证失败、会话不存在）与可瞬态重试错误（进程意外退出、网络超时），并在诊断日志与气泡错误提示中透传根因文本，不只返回状态码。
  2. **取消上下文清理**：用户中断流式生成或关闭会话时，发送 ACP `Cancel` 通知、flush 已接收增量文本、持久化会话消息与回收子进程必须使用脱离取消的短超时上下文（`context.WithoutCancel` + 有界超时）。
  3. **绝对进度语义**：会话列表、消息计数、活跃 Worktree 与派工结果均从持久化会话存储与真实 Git Worktree / commit 状态派生，重启或断连重开后保持绝对一致。
  4. **单一真源**：单一会话状态与事件流协议由 `internal/session` / `internal/app` 唯一定义，禁止前端自行维护第二套消息合并或阶段判定真相源。

## 7. 参考与证据分级

- **Tier A（仓内源码与实测，2026-12-21 核验）**：
  - [go.mod](../../go.mod)（`github.com/coder/acp-go-sdk v0.20.0`、`golang.org/x/sys v0.51.0`）
  - `go doc github.com/coder/acp-go-sdk.ClientSideConnection`（实测 `NewSession` / `LoadSession` / `ResumeSession` / `CloseSession` / `ListSessions` / `Prompt` / `Cancel` 等方法）
  - [internal/executor/acp.go](../../internal/executor/acp.go)（当前每轮 `Prompt` 后关闭并终止进程）
  - [internal/executor/codex.go](../../internal/executor/codex.go)（当前每轮重跑 `--version` 与 `login status`）
  - [internal/executor/claude.go](../../internal/executor/claude.go)（当前强制 `--no-session-persistence`）
  - [ADR 0002](0002-git-verification.md)、[ADR 0006](0006-modular-architecture-and-dependency-policy.md)、[ADR 0007](0007-heterogeneous-multi-agent-roles-and-acp.md)、[ADR 0008](0008-structured-event-stream-git-graph-and-delivery-workbench.md)、[ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md)
- **Tier B（公开开源仓库与协议生态，2026-12-21 检索评估）**：
  - `agentclientprotocol/claude-agent-acp`、`agentclientprotocol/codex-acp`（Apache-2.0 ACP 适配器）
  - `opencode`（MIT，原生 ACP 支持）
  - `gastownhall/gascity`（MIT，`runtime.Provider` 会话运行时分层参考）
  - `assistant-ui`（MIT，备选前端流式对话 UI 组件库）
  - `coder/agentapi`、`kart-io/goagent`、`Protocol-Lattice/go-agent`、`OpenHands`、`intelligent-iterations/ii-agent-runtime`（对比评估后不整包引入）
