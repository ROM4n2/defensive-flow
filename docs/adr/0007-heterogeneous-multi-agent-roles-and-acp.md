---
title: "ADR-0007: 异构多 Agent 四角色原生编排、ACP 协议插槽与真实工程任务契约"
date: 2026-12-19
status: accepted
decision-makers: ROM4n2
---

# ADR 0007：异构多 Agent 四角色原生编排、ACP 协议插槽与真实工程任务契约

> **演进与部分废弃（见 [ADR 0010](0010-conversational-coordinator-architecture.md) / [ADR 0011](0011-river-flow-parallel-tributaries-and-confluence.md)）**：保留异构角色与原生 ACP 协议插槽；六阶段硬线性状态机已冻结并进入退场期。

## 1. 背景与问题陈述

[ADR 0006](0006-modular-architecture-and-dependency-policy.md) 已完成 `dfs-flow` 的正交插槽重构（`proc` / `workspace` / `executor` / `verifier` / `evidence` / `workflow` / `app` + `arch_test.go`），地基已干净。但当前工作台业务模型仍停留在早期单文件 Go 试点假设上，导致无法解决个人开发者的核心痛点：

1. **多 Agent / 多模型额度分散且角色未拆分**：强推理订阅（如 Antigravity / Codex）适合做架构规划与代码审查，高性价比模型/套餐（如 OpenCode 托管的 DeepSeek 或未来 CodeBuddy CLI）适合干编码脏活；但现有 `workflow.Run` 仅支持单一 `Builder`、`ConfirmTask` 静态跳过 `Plan`，且 [ADR 0003](0003-builder-selection.md) 禁止同一次运行中切换执行器，既无法“强脑规划 + 性价比手实现 + 强脑审查”，也无法在额度耗尽或卡死时换手接管。
2. **Skill / Hook 式编排污染模型注意力**：将协作规则与交接模板塞进 Agent 的 Prompt / Skill / Hook 会挤占上下文并导致注意力涣散，本质仍是人肉传声筒的自动化变形。编排必须下沉到 `dfs-flow` 原生控制面，并通过标准协议（ACP / Headless CLI）向各角色传递最小化输入。
3. **任务与验收仍绑死单文件 Go 试点**：`workflow.Task` 强依赖单一 `EditPath` / `Package` / `Test` 与固定 `go test`，无法在真实多文件仓库（包括 `dfs-flow` 自身或前端/多语言仓库）上日常使用。

本机实测（2026-12-19）确认 `agy`（`agy acp`）、`opencode`（`1.19.6`，`opencode acp --pure`）、`codex`（`0.177.3`，`codex exec` / `codex exec review`）与 `claude` 均已就绪；CodeBuddy 当前为桌面 IDE（无 `PATH` CLI），可通过标准插槽后续零改代码接入。

## 2. 决策驱动因素

- **消除传声筒、零 Skill/Hook 污染**：流程状态、Worktree 隔离、上下文裁剪、Diff 收集、失败回流与换人接管全部由 `dfs-flow` 原生控制面托管；被调度的 Agent 仅收单角色最小上下文，绝不改写外部 Agent 全局配置。
- **协议层物理控权**：优先采用 ACP（Agent Client Protocol，JSON-RPC 2.0 over stdio），在客户端权限回调（`session/request_permission`）按角色实施硬边界（规划/审查只读，编码仅限隔离 Worktree），不靠软 Prompt 祈祷模型守规矩。
- **真实工程可用且交互极简（`<= 3` 步见效）**：桌面工作台为主视觉入口、CLI `wb --json` 为同源机器入口；用户从“建任务 -> 审方案 -> 交付验收”三步完成闭环。
- **遵循 ADR-0006 依赖克制原则**：不重复造脆弱的 JSON-RPC 联合类型解析轮子，仅引入零传递依赖、许可证清晰的成熟 Go SDK。

## 3. 备选方案

### 3.1 多 Agent 通信协议选型

- **方案 1（采用）：ACP（stdio JSON-RPC 2.0）为主插槽 + Headless CLI 为兼容插槽，通过配置化 `AgentProfile` 统一注册**
  - 引入 `github.com/coder/acp-go-sdk`（`v0.20.0`，Apache-2.0，**0 传递依赖**）实现 `internal/executor/acp`，一次原生打通 `agy acp`、`opencode acp --pure` 及未来任意 ACP Agent（含后续若提供 ACP 的 CodeBuddy）。
  - 保留并扩展 `codex`（`exec` / `exec review`）与 `claude` 等 Headless CLI 适配器，作为暂未原生支持 ACP 工具的平滑入口。
  - **优点**：一套协议打通多款订阅与多模型工具；原生支持权限回调与流式事件；零 Skill/Hook 污染；零传递依赖负担。
  - **缺点**：`internal/proc` 需补齐双向流式子进程接口（`Starter` / `Process`），仍由 `internal/proc` 统一管理进程树回收。
- **方案 2（否决）：以 A2A（HTTP + Agent Card）作为 V1 本地编排主协议**
  - **优点**：适合跨服务、远程自治 Agent 协同。
  - **缺点**：当前主流本地编码工具（Codex / Claude / OpenCode / Antigravity / CodeBuddy）均未原生作为本地 A2A Server 运行，强推 A2A 必须自建一层重型本地 HTTP 包装壳，违背“不堆胶水”的克制原则（A2A 留作后续远程 Agent 插槽）。
- **方案 3（否决）：纯手写 ACP JSON-RPC 解析器，拒绝任何第三方 SDK**
  - **优点**：`go.mod` 不增加依赖条目。
  - **缺点**：ACP 规范含复杂联合类型、能力协商、取消与入站请求屏障；`github.com/coder/acp-go-sdk` 本身零传递依赖且 Apache-2.0 许可清晰，手写属于重复造脆弱轮子。
- **方案 4（否决）：通过 Skill / Hook 在主 Agent 内部编排子 Agent（ORCA 模式）**
  - **优点**：表面无需写 Go 编排器。
  - **缺点**：严重污染上下文、导致模型注意力涣散、强耦合特定客户端生态，直接违背本项目立项初衷。

### 3.2 角色流与换手策略

- **方案 1（采用）：固定六阶段四角色流水线（`Planner` / `Builder` / `Verifier` / `Reviewer`），按角色绑定 Profile 且允许轮次间显式换手**
  - 阶段集合封闭：`intake -> plan -> build -> verify -> review -> complete`；人工闸门：`confirm_plan`（审方案）、`review_delivery`（审交付）、`review_rejection`（看失败/审查意见，可同人重做或显式换 Agent 接管）。`reviewer` 角色可留空跳过（直通 `review_delivery`）。
  - 每轮记录真实 `profile_id` 与候选 SHA，保留独立 Worktree 检出指定 SHA 验收的核心不变量。
  - **优点**：既锁死阶段不让模型乱跳，又释放异构协作与额度切换能力；桌面端 3 步闭环（建任务 -> 拍板方案 -> 验收交付）。
  - **缺点**：需将 `workflow.Task` 与 `workflow.Run` 演进至 `schema_version = 4`（未发版项目直接收敛，不保留旧单文件双轨）。
- **方案 2（否决）：一步到位做多子任务并行拆解与多 Worktree 合并**
  - **优点**：理论上吞吐更高。
  - **缺点**：冲突解决、跨子任务依赖与并行 UI 复杂度飙升，在单任务异构闭环尚未每日狗食前属于过早复杂化（明确留作后续里程碑）。

## 4. 决策结论

同时采纳 **3.1 方案 1** 与 **3.2 方案 1**：

1. **建立四角色异构编排模型（`schema_version = 4`）**：
   - `Planner`（只读强脑）产出结构化方案与建议范围；用户经 `confirm_plan` 拍板后进入 `build`；
   - `Builder`（性价比手，独立 Worktree）执行真实多文件修改并由协调器生成洁净候选提交 SHA；
   - `Verifier`（机械确定性验收）在独立分离检出的候选 SHA Worktree 中执行项目真实命令（`CommandVerifier`，并保留 `GoTestVerifier` 适配）；
   - `Reviewer`（可选只读强脑）审阅基准到候选的 `git diff` 与验收证据，输出结构化 `approve` / `reject` 与可执行意见；通过进入 `review_delivery`，未通过进入 `review_rejection` 供用户重做或切换 Agent 接管。
2. **确立 `AgentProfile` 与 ACP + CLI 双协议插槽**：
   - `internal/proc` 增补流式子进程接口 `Starter` / `Process`，保持全仓唯一 `os/exec` 出口与跨平台 Job Object / PGID 进程树回收。
   - `internal/executor` 统一以角色感知调用（`RolePlan` / `RoleBuild` / `RoleReview`）驱动 `acp`（基于 `github.com/coder/acp-go-sdk`）与 `cli`（`codex` / `claude` / 通用模板）适配器；ACP 客户端按角色在协议层执行只读/工作树范围权限策略。
3. **生效的 ADR 修订与豁免声明（Durable ADR Waivers / Amendments）**：
   - **Supersedes ADR-0003（单次运行锁定单一执行器、失败不切换）**：替换为“按角色独立绑定 `AgentProfile`，且允许用户在 `review_rejection` / 重试闸门显式切换执行器接管”，每轮证据精确记录真实执行的 `profile_id` 与协议来源。
   - **Amends ADR-0002（单文件 `.go` + 固定 `go test` 试点限制）**：保留“独立分离 Worktree 检出指定完整 SHA 验收、拒绝自报成功、不自动合并、不改外部 Agent 全局配置”的全部硬不变量；任务模型升级为真实多文件工程（可选 `scope` 路径前缀限制 + 通用 `verify_cmd`）。
   - **Amends ADR-0001 & ADR-0004（五阶段集合与 v3 契约）**：阶段集合保持固定封闭，增补 `review` 成为六阶段；未发版项目直接收敛至工作台 `schema_version = 4`（按 ADR-0006 去历史双轨原则，不保留单文件 v3 平行执行路径）。
   - **Extends ADR-0006（§3.2 L4 外部依赖准入）**：正式批准根 `go.mod` 引入 `github.com/coder/acp-go-sdk`（`v0.20.0`，Apache-2.0，0 传递依赖）；同步更新 `internal/arch_test.go` 白名单仅精确放行 `golang.org/x/*` 与 `github.com/coder/acp-go-sdk`。

## 5. 影响、权衡与护栏

- **正面影响**：
  - 直接解决额度分散痛点：本机已装的 `agy acp`、`codex` 与 `opencode acp --pure` 无需额外 API 账单即可组成“强脑 + 性价比手”闭环。
  - 彻底摆脱 Skill / Hook 注意力污染，在 ACP 协议层实现只读与目录隔离的硬权限控制。
  - 摆脱单文件 Go 玩具限制，`dfs-flow` 可立即用于自身仓库及任意语言项目的日常开发狗食。
- **负面影响与缓解**：
  - **CodeBuddy 桌面端暂无法直接调度**：本机当前仅安装 CodeBuddy 桌面 IDE、无无头 CLI/ACP 入口；缓解方式为 V1 先用本机已就绪的 `agy` / `codex` + `opencode` 跑通闭环，并保持 `AgentProfile` 配置化，后续安装 CodeBuddy CLI/ACP 零改代码即插即用。
  - **通用命令验收放弃了 Go 专属单测名称级解析**：普通 `verify_cmd` 以退出码 + 完整规范日志 + 前后工作树洁净度为准；若用户显式选择 `go-test` 模式仍保留原有 `go test -json` 细粒度校验能力。
  - **ACP 工具权限命名存在跨实现差异**：不同 ACP Agent 上报的 `ToolCall` 类型与路径字段可能略有差异；缓解方式为**默认拒绝（Fail-Closed）**策略——只读角色仅放行明确归类为只读（`read` / `search` / `fetch` 等 `ToolKindRead`/`ToolKindSearch`）的请求，未知或写入类一律拒绝并写入诊断日志。
- **四类已知缺陷前置护栏（Known Defect Classes Pre-Check）**：
  1. **错误分类宽度**：严格区分“业务拒绝”（`verify` 命令非零退出、`review` 返回结构化 `reject` -> 转 `review_rejection` 并附根因摘要与日志路径）与“协议/基础设施故障”（`FaultIdleTimeout` / `FaultCeilingTimeout` / `FaultCancelled` / ACP 断连 / 非法 JSON / 越界写入 -> 停在当前阶段并记录带根因的 `AppError` 与诊断日志，绝不伪装成测试失败）。
  2. **取消上下文清理**：子进程取消或超时触发后，`internal/proc.Process.Terminate` 回收整棵进程树；`internal/app` 落盘最终状态与错误快照时必须使用脱离取消的短超时上下文（`context.WithoutCancel` + 有界超时），防止中断写坏 `run.json`。
  3. **绝对进度语义**：`ProgressState`（阶段序号/总数、方案修订次、当前轮次/上限）完全从磁盘权威 `Run` 快照直接派生，跨换手、重试与桌面重启永不漂移。
  4. **单一真源**：阶段转移、闸门操作权限（`ActionState`）、目录范围校验（`scope`）与本机 Profile 探测（`ProbeProfiles`）均唯一实现于 `internal/workflow` / `internal/workspace` / `internal/app`，CLI 与桌面端只做透传渲染。
- **架构测试护栏**：`internal/arch_test.go` 继续强制执行单向包 DAG、禁止业务包直接导入 `os/exec`（ACP 流式进程同样经 `internal/proc`）、`internal/workflow` 纯内存零 I/O，以及根 `go.mod` 精确白名单。

## 6. 参考（Tier A 一手核验，2026-12-19）

- `github.com/coder/acp-go-sdk`（Apache-2.0，tag `v0.20.0`，commit `35272678141a7533a7dc58977ee419ceceb6af3b`，`go.mod` 实测 0 传递依赖）
- 本机可执行文件实测（2026-12-19，Windows）：
  - `agy.exe acp --help`（原生 ACP stdio 服务）与 `agy.exe --help`（支持 `--disable-slash-commands`、`--json-schema`）
  - `opencode 1.19.6`：`opencode acp --help`（支持 `--pure` 无外部插件原生 ACP stdio 服务）
  - `codex-cli 0.177.3`：`codex exec --help` 与 `codex review`（原生非交互执行与代码审查）
- 既有关联 ADR：[ADR 0001](0001-go-and-desktop.md)、[ADR 0002](0002-git-verification.md)、[ADR 0003](0003-builder-selection.md)、[ADR 0004](0004-desktop-workbench-and-shared-app.md)、[ADR 0005](0005-cli-agent-contract-and-lock-recovery.md)、[ADR 0006](0006-modular-architecture-and-dependency-policy.md)
