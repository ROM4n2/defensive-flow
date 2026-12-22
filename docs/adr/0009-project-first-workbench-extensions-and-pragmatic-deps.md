---
title: "ADR-0009: 项目优先工作台、延迟契约冻结、声明式扩展注册表与务实依赖准入"
date: 2026-12-21
status: accepted
decision-makers: ROM4n2
---

# ADR 0009：项目优先工作台、延迟契约冻结、声明式扩展注册表与务实依赖准入

> **延续与部分修订（见 [ADR 0010](0010-conversational-coordinator-architecture.md) / [ADR 0011](0011-river-flow-parallel-tributaries-and-confluence.md)）**：保留 Project-First、扩展插槽与 §3.3 务实分级依赖策略；`ConfirmPlan` 强制冻结 `task.json`/`spec_sha256` 已降级退场。

## 1. 背景与问题陈述

在 [ADR 0008](0008-structured-event-stream-git-graph-and-delivery-workbench.md) 完成三栏桌面工作台与结构化事件流之后，首次真机试用（指向本地 `coKernel` 仓库）暴露出三项结构性问题：

1. **交互顺序倒置与实现细节泄漏**：当前新建任务弹窗沿用早期 CLI 批处理心智，强迫用户在尚未与 Planner 讨论前就手填完整 `task.json` 契约（需求描述、验收标准、验证命令），并将底层实现概念「运行输出目录」暴露在前台表单中，甚至引发了 `SuggestRunDir -> Init` 双实现漂移 Bug（已另案修复）。
2. **缺少以本地项目为中心的常驻工作区**：左侧栏仅能从已有运行记录反向聚合分组，用户无法像 VS Code / Codex 等成熟 Agent 平台那样先「添加项目文件夹」浏览仓库代码、Git Graph 与技术栈，再零表单直接开始与 Planner 的需求共创。
3. **历史「零第三方依赖」惯性与硬编码白名单阻力**：早年 [ADR 0004](0004-desktop-workbench-and-shared-app.md) / [ADR 0005](0005-cli-agent-contract-and-lock-recovery.md) 的“根模块绝对零外部依赖”条款虽在 [ADR 0006](0006-modular-architecture-and-dependency-policy.md) 放宽为分级白名单，但在 `internal/arch_test.go` 中仍落地为硬编码模块名检查（仅允许 `golang.org/x/*` 与 `github.com/coder/acp-go-sdk`），在评估成熟轻量第三方库时造成不必要的制度摩擦。

同时，项目仍处于未对外发版阶段，应遵循 `AGENTS.md` 单轨收敛原则，不为未发版旧路径背负双版本兼容包袱，并为未来的插件化能力预留清晰、低耦合的扩展边界。

## 2. 决策驱动因素

- **对齐成熟 Agent 工作台体感**：吸收 VS Code 1.106+ Agent Sessions & Plan Mode、Zed Agent Client Protocol（ACP）、Claude Code Plugins/Hooks 与 Vibe Kanban 的已验证模式——以项目/会话为入口、先只读讨论规划再明确交接实现。
- **单轨收敛、零双轨包袱**：项目尚未发布正式版本，直接在现有 `schema_version = 4` 内收敛演进，不引入 v4/v5 双读双写兼容胶水。
- **保留核心差异化防线**：坚决保留 [ADR 0002](0002-git-verification.md) 的隔离 Git Worktree、契约冻结后指定 commit SHA 独立验收与绝不自动合并红线；错的是「强迫在第 0 秒手填契约」，不是「在进隔离编码前锁死可检验契约」。
- **低耦合、可插拔的扩展边界**：通过正交接口与声明式贡献点注册表为未来插件化（自定义面板、命令、技术栈探测、生命周期钩子、内置终端等）留足接缝，但避免在缺乏真实插件生态前过早建设重型进程外插件宿主。
- **务实审慎的依赖准入**：不教条拒绝成熟第三方库，也不盲目堆砌重型黑盒框架；按体量、许可证、传递依赖面与维护活跃度分级评审。

## 3. 备选方案

### 3.1 项目模型与契约冻结时机

- **方案 1（采用）：独立持久化 `projects` 注册表 + 现有 v4 内延迟契约冻结**
  - 在 `workbench-index.json` 中独立持久化 `projects` 列表（支持空项目常驻、添加/移出项目且不删磁盘），并在左侧栏提供一键 `+` 零表单创建任务。
  - 在 `schema_version = 4` 内新增 `contract_frozen: bool` 语义：处于 `intake` / `plan` 且未冻结时，新建任务只需 `repo`（运行目录由后端静默托管），讨论与规划草案写入 `draft.json` / `dialogue.local.json` / `plan/rev-<n>.md`，不生成不可变 `task.json` 与 `spec_sha256`；直到用户在 `ConfirmPlan` 闸门确认（并可内联微调 Planner 起草的需求摘要、验收标准、验证命令）时，才原子写入只读 `task.json`、冻结 `spec_sha256` 并推进至 `build`。
  - 对既有磁盘上已含 `task.json` 与非空 `spec_sha256` 的未发版 v4 记录，加载时自动视作 `contract_frozen = true`，实现平滑兼容。
  - **优点**：彻底消除「第 0 秒手填合同」的反人类门槛与假占位符污染；`build` 及后续阶段 100% 沿用现有严格证据校验；无双版本维护成本。
  - **缺点**：需同步放宽 `workflow.Run` / `replayWorkbench` 对草稿态的校验分支，并补充 Planner 结构化契约提取失败时的手动编辑兜底。
- **方案 2（否决）：升级 `schema_version = 5` 并保留 v4/v5 双轨加载器**
  - **优点**：版本语义形式上绝对隔离。
  - **缺点**：未发版项目无外部存量用户，强行维护两套 schema 序列化、状态重放与测试套件直接违背单轨收敛原则。
- **方案 3（否决）：保持 `Init` 强校验不变，前端先塞默认占位文本创建 `task.json` 再靠后续修订覆盖**
  - **优点**：后端几乎零改动。
  - **缺点**：将伪造的占位需求与验收标准写入不可变证据文件与 SHA-256 摘要，污染审计链并制造「状态与真实意图不一致」隐患。

### 3.2 插件与扩展边界

- **方案 1（采用）：四组正交插槽 + 声明式 `WorkbenchExtensionRegistry`（借鉴 VS Code Contribution Points 与 Claude Code JSON Hooks）**
  - 在 `internal/app` 中建立声明式扩展清单模型与注册表（覆盖 `panels`、`commands`、`detectors`、`hooks`、`agents`），与现有 `ProfileRegistry`、`RunSource`、`TerminalPort` 同构。
  - 新增 `RepoDetectorPort`（内置 Go/Node/Rust/Python 探测与推荐验证命令）与 `LifecycleHookPort`（定义 `run.created` / `plan.confirmed` / `verify.finished` / `review.finished` / `run.delivered` 确定性 JSON payload 契约，V1 落地接口与内存事件总线）。
  - **优点**：前后端均按贡献点驱动渲染（右侧检查器标签与 `Ctrl+K` 命令面板），后续接入内置 PTY、PR 视图或外部钩子零入侵核心编排；无需引入重型插件宿主运行时。
  - **缺点**：V1 暂不支持热加载任意第三方二进制或进程外插件市场。
- **方案 2（否决）：本期直接落地进程外第三方插件宿主、RPC SDK 与沙箱权限系统**
  - **优点**：一步到位支持第三方独立插件分发。
  - **缺点**：在核心交互闭环尚未经高频真机狗食验证前，过早背负跨进程协议兼容、版本协商与安全沙箱维护债，典型过度设计。

### 3.3 第三方依赖准入策略（修订 ADR-0006 §3.2）

- **方案 1（采用）：务实分级评审制，移除 `internal/arch_test.go` 的硬编码模块白名单**
  - **L1（标准库优先）**：Go 标准库能清晰、简短表达且无脆弱底层绑定时，优先标准库。
  - **L2（常规轻量库斟酌直引）**：官方 `golang.org/x/*` 及成熟小体量开源库（MIT / Apache-2.0 / BSD / ISC，维护活跃、传递依赖克制、无 CGO 或重型黑盒运行时）经人工评估性价比后可直接引入，**不再**在 `internal/arch_test.go` 写死模块名白名单一刀切阻断。
  - **L3（重型/架构级依赖 ADR 审批）**：引入重型框架、CGO 原生绑定、改变持久化/协议底座或带来显著传递依赖面的库，仍须先经 ADR 论证必要性与替代方案。
  - **硬红线**：严禁复制或引入 AGPL-3.0 代码；禁止无审视的 `replace` 指令与未评估许可证的新依赖。
  - **优点**：保留高质量工程克制的同时消除教条式流程摩擦，使团队能合理借力成熟生态。
  - **缺点**：移除硬编码模块白名单后，依赖体量与许可证合规需由 PR 评审与定期 `go.mod` / `package.json` 审计把关。
- **方案 2（否决）：继续在 `internal/arch_test.go` 硬编码仅放行 2 个模块名**
  - **优点**：机械阻断最严格。
  - **缺点**：每评估一个成熟轻量库都要修改测试代码并走审批，滋生“宁可自己手写脆弱轮子也不愿改白名单”的逆向激励。
- **方案 3（否决）：完全放弃许可证、体量与传递依赖评审，任意自由引入**
  - **优点**：短期接入门槛最低。
  - **缺点**：易引发依赖爆炸、许可证污染与安全维护风险。

## 4. 决策结论与 ADR 修订声明

同时采纳 **3.1 方案 1**、**3.2 方案 1** 与 **3.3 方案 1**。

- **生效的修订声明（ADR Amendments / Waivers）**：
  - `Amends ADR-0006 (§3.2 依赖白名单与合规护栏 #2)`：废除根 `go.mod` 仅允许硬编码模块列表的限制，改为本 ADR §3.3 的务实分级评审制；`internal/arch_test.go` 收敛为守护**单向依赖 DAG**、**`internal/proc` 唯一 `os/exec` 出口**、**禁止残留 `internal/trial`** 与 **禁止 `replace` 指令**（另在审批后同步更新 `AGENTS.md` 对应条款）。
  - `Amends ADR-0007 (v4 契约冻结时机)`：由 `Init` 时一次性强制冻结 `task.json` 与 `spec_sha256`，修订为草稿态（`contract_frozen = false`）先共创后在 `ConfirmPlan` 闸门原子冻结；冻结后自 `build` 阶段起完整保留原校验强度。
  - `Extends ADR-0008 (工作台骨架与扩展面)`：在已有三栏桌面工作台、`StreamEvent`、`GitGraph`、`TerminalPort` 之上，补齐 Project-First 常驻项目列表、`RepoDetectorPort`、`LifecycleHookPort` 与声明式 `WorkbenchExtensionRegistry`。
- **完整保留的既有红线**：
  - [ADR 0002](0002-git-verification.md)：隔离 Worktree、仅验收指定 commit SHA、绝不自动合并。
  - [ADR 0006](0006-modular-architecture-and-dependency-policy.md)：入口层不穿透叶子适配器、叶子包正交无反向依赖、`internal/workflow` 纯内存零 I/O、`internal/proc` 统一子进程控制。

## 5. 影响、权衡与护栏

- **正面影响**：
  - 新手与日常使用体感对齐 VS Code / Codex：「选文件夹添加项目 → 直接聊想法 → 审阅确认 Planner 拟定的方案与契约 → 自动进隔离执行」，运行输出目录彻底退居幕后。
  - 未发版代码保持单轨简洁，同时通过声明式注册表与正交 Ports 为后续插件化保留干净接缝。
  - 依赖准入回归理性务实，减少无意义的流程摩擦。
- **负面影响与缓解**：
  - **Planner 输出可能缺失结构化契约块**：解析器仅将 ` ```dfs-contract ` 视为增强提取；缺失或 JSON 非法时不判规划失败，而是保留 Markdown 方案并标记 `draft_incomplete`，用户在确认卡内补全即可通过 `ConfirmPlan` 冻结。
  - **移除硬编码模块白名单后的漂移风险**：在后续 `dfs-plan` 与代码评审中要求每次新增依赖说明用途、许可证（拒绝 AGPL-3.0）、体量与传递依赖数。
- **四类已知缺陷前置护栏（Known Defect Classes Pre-Check）**：
  1. **错误分类宽度**：项目探测、草稿解析、契约冻结与扩展注册必须区分永久输入/格式错误（如 `draft` 缺少必填 `verify.command`、仓库路径无效）与可重试执行错误（Planner 瞬态超时）；解析失败原因需写入应用级诊断日志与 `draft` 状态提示，不得只报笼统错误码。
  2. **取消上下文清理**：草稿态发起 Planner 对话/规划被取消或中止后，落盘已收到的流事件、记录最终错误状态与释放 `run.lock` 必须继续使用脱离取消的短超时上下文（`context.WithoutCancel` + 有界超时）。
  3. **绝对进度语义**：项目列表状态汇总、任务是否冻结（`contract_frozen`）、阶段与轮次计数均从磁盘 `workbench-index.json`、`draft.json` / `task.json` 与 `run.json` 直接派生，刷新或重启后结果恒定。
  4. **单一真源**：契约校验（仅 `workflow.ValidateTask`）、可触发动作资格（仅 `internal/app` 计算的 `ActionState`）、输出目录创建（仅 `prepareInitOutDir`）、以及扩展贡献清单（仅 `WorkbenchExtensionRegistry`）均保持唯一真源，禁止前后端各自维护两份规则。

## 6. 参考与证据分级

- **Tier A（仓内源码与既有 ADR，2026-12-21 核验）**：
  - [internal/workflow/workflow.go](../../internal/workflow/workflow.go#L209-L250)（现有 `ValidateTask` 强校验）
  - [internal/evidence/task.go](../../internal/evidence/task.go)（严格 `ParseTask` 与 `TaskDigest`）
  - [internal/app/catalog.go](../../internal/app/catalog.go)（现有 `RunIndex`、`ListRuns` 与目录偏好）
  - [internal/app/dialogue.go](../../internal/app/dialogue.go)（只读角色对话）
  - [internal/app/prompts.go](../../internal/app/prompts.go)（Planner / Builder / Reviewer 提示词）
  - [internal/arch_test.go](../../internal/arch_test.go#L132-L182)（现有硬编码模块白名单）
  - [desktop/frontend/package.json](../../desktop/frontend/package.json)（当前 4 组已批准 MIT 前端依赖）
  - [ADR 0002](0002-git-verification.md)、[ADR 0006](0006-modular-architecture-and-dependency-policy.md)、[ADR 0007](0007-heterogeneous-multi-agent-roles-and-acp.md)、[ADR 0008](0008-structured-event-stream-git-graph-and-delivery-workbench.md)
- **Tier B（官方文档与公开平台架构，2026-12-21 检索调研）**：
  - **VS Code Extension Contribution Points**：`package.json` 静态声明（`contributes.commands`、`viewsContainers`、`views`、`menus`）与延迟激活分离，避免启动时加载所有扩展代码。
  - **VS Code 1.106+ Agent Sessions & Plan Mode**：以 workspace/session 为核心工作单元，关联 git worktree；Plan Mode 强制先只读调研、追问澄清、产出结构化 Markdown 计划并由用户点击交接至实现。
  - **Zed Agent Client Protocol (ACP) & ACP Registry**：JSON-RPC over stdio（`initialize` / `session/new` / `session/prompt` / `session/update`），将编辑器宿主与 Agent 子进程解耦，并通过注册表分发。
  - **Claude Code Plugins & Lifecycle Hooks**：目录化清单（`.claude-plugin/plugin.json`）整合 skills/agents/hooks/MCP；Hooks 通过 JSON stdin + 确定性退出码（`0` 放行、`2` 阻断）覆盖会话、回合与工具生命周期。
  - **OpenCode Plugin/Hook 架构**：区分 Server / TUI / GUI 扩展面，通过 `execute.before` 等钩子安全拦截工具调用与格式化。
  - **Vibe Kanban Local-First 架构**：本地元数据管理 + 原生 `git worktree` 任务隔离 + 内联 Diff 审阅闭环。
