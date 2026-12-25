# Design Specification: FLOW-B1 Phase 2（跨 Agent 可移植交接信封与守卫失效恢复闭环）

**Date**: 2026-12-25 | **Status**: APPROVED | **Target Path**: `docs/specs/2026-12-25-flow-b1-phase2-portable-handoff-design.md` | **ADR**: [ADR-0013](../adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md) | **Charter**: [docs/architecture.md](../architecture.md) | **Prior Specs**: [Wave 2A](2026-12-25-wave2a-checkpoint-and-snapshot-design.md), [Wave 2B](2026-12-25-wave2b-strict-guard-and-readonly-reviewer-design.md) | **Issues**: [#14](https://github.com/ROM4n2/defensive-flow/issues/14), [#18](https://github.com/ROM4n2/defensive-flow/issues/18), [#21](https://github.com/ROM4n2/defensive-flow/issues/21)

---

## 1. Problem Statement, Design Principles & User Value

### 1.1 Why Build This
Wave 2A（PR `#28`）已落地崩溃恢复检查点与权威快照，Wave 2B（PR `#29`）已落地严格权限守卫、凭据隔离与强制只读 Reviewer，但在日常多 Agent 协作中仍缺最后一环：
1. **换执行器接续成本高且易误操作**：当某条支流的 Builder 遇限流、卡住或需要切换不同模型/执行器接手时，用户目前只能手工拼上下文，既容易把整段聊天或凭据带进去，又缺乏候选/规约一致性核对与防重复派工保护。
2. **同任务角色交接与跨项目交接边界不统一**：Builder 交给 Reviewer（同任务已授权）不应每次重复弹窗打扰，而跨项目或扩大权限范围的信息交接必须先只读预览并显式绑定确认；同时守卫处于 `paused_guard_failure` 时，重启或交接都必须重新核验授权与证据可信度。

### 1.2 核心设计原则
- **发布前单一真源，不维护双轨版本**：项目尚未发布正式版本，**绝不同时维护 v1/v2 两套逻辑或历史迁移垫片**。现有结构（如 `workflow.HandoffSummary`）需要调整即原地直接修改；仅保留单一当前 `schema_version = 1` 及对未知版本/损坏 JSON 的只读安全拒收。
- **信息与权限彻底分离（#18）**：交接信封是脱敏、受控的只读上下文（标注 `workflow.TrustHandoffContext`），**绝不是权限、审批或有效验收证明**；换 Agent 接续诚实记为「新尝试启动」，绝不宣称已恢复外部 CLI 会话。
- **零新增依赖、反膨胀**：100% 复用 Go 标准库与既有 `internal/proc.SecretRedactor`、`internal/workspace`、`internal/evidence`、`internal/app`（`file_lock.go` / `guard.go` / `review.go` / `checkpoint.go`），不引入 AgentMemory、向量库、全局跨项目记忆或远程同步协议。

---

## 2. User Journey & Core Flows

### 2.1 流程 A：同任务已授权角色交接（Builder → Reviewer，免冗余弹窗）
1. **自动生成轻量信封**：支流拥有已确认候选提交后，触发 `RunTributaryReview` 时由 `internal/app` 基于 `checkpoint.json`、`tributary.json`、活跃 `AcceptanceSpec` 及守卫状态生成 `kind = role_handoff` 的脱敏信封（`handoffs/<handoff_id>.json`）。
2. **无打扰预检与去重**：后端在只读核对「同仓库、同支流、无权限扩大、Git `HEAD`/洁净度与 `spec_version`/`spec_sha256` 新鲜、守卫未暂停且未撤权、`handoff_id` 未重复执行」全部通过后，**无需额外人工审批弹窗**，记录接收并启动强制只读 Reviewer。
3. **异常拦截**：若命中重复 `handoff_id` 返回幂等已处理（零重复派工）；若 Git/规约已过期或守卫暂停，立即阻断并停在明确状态。

### 2.2 流程 B：换执行器接续与跨项目 / 扩权交接（`<= 3` 步）
1. **导出最小交接信封（`ExportHandoffEnvelope`）**：从当前支流版本化记录导出脱敏 JSON 信封（可写入 `<tributaryDir>/handoffs/<handoff_id>.json` 或指定离线文件），仅含任务/尝试标识、仓库与 worktree 标识、规约版本与决策引用、当前候选 SHA（若有）、验收证据引用、未完成事项/阻塞原因及守卫状态；经 `SecretRedactor` 脱敏，零凭据、零原始聊天、零其他项目数据。
2. **只读预览与一致性核验（`PreviewHandoffEnvelope`）**：严格零写入、零派工。校验 `schema_version`、JSON 合法性、`handoff_id` 去重、目标仓库匹配、权限/范围是否扩大、当前 Git 与规约新鲜度、守卫状态；输出结构化裁决与显式风险标签（`stale_candidate`、`stale_spec`、`cross_project`、`scope_expanded`、`duplicate`、`guard_paused`、`untrusted_origin`、`incompatible_schema`）。
3. **显式确认后以新尝试启动（`AcceptHandoffEnvelope`）**：
   - 同项目换执行器：用户审阅最小摘要、选择目标执行器并确认后，在跨进程文件锁保护下登记 `accepted.json` 并启动新尝试（`attempt_seq + 1`），以 `TrustHandoffContext` 注入受限摘要。
   - 跨项目或扩大权限范围：默认拦截，仅当用户显式二次确认最小必要内容并签署**可撤销绑定**（绑定 `handoff_id`、接收执行器/角色、目标仓库/支流、允许范围、`policy_version` 与摘要 `content_sha256`）后才放行；**绝不自动扫描其他项目，绝不将旧验收变为新候选的有效证据（#10），绝不继承旧审批**。

### 2.3 流程 C：守卫失效暂停与重启核验闭环
1. 守卫处于 `paused_guard_failure` 或相关能力已被撤销时，所有交接路径（含 `role_handoff`）均拒绝派工，确保零受保护操作发生；`paused_guard_failure` 始终与 `failed` / `completed` 严格区分。
2. 进程重启或人工解除暂停前，先只读核实任务、候选 SHA、`policy_version`、撤权清单与守卫可用性；仅当授权与证据均当前可信时才允许接续，否则停在 `needs_confirmation` 并保留全部原始记录与 Worktree。

---

## 3. Architecture, Data Models & Module Boundaries

严格遵守 [docs/architecture.md](../architecture.md) 五层单向 DAG、反上帝文件预算（Go `<= 450` 行、TSX `<= 350` 行）与开源复用前置门禁（**0 新增依赖**）。

### 3.1 磁盘布局与核心数据结构（单版本 `schema_version = 1`）

位于 `<sessionsDir>/<sessionID>/tributaries/<tribID>/handoffs/`：
- `<handoff_id>.json`（`workflow.HandoffEnvelope`，`schema_version = 1`）：
  - `schema_version`, `handoff_id`, `kind`（`role_handoff` | `executor_handoff` | `cross_project_handoff`）, `created_at`
  - `source`: `repo_id`（规范化仓库根/远程指纹）, `session_id`, `tributary_id`, `attempt_id`, `role`, `executor_profile`, `worktree_path`, `branch_ref`
  - `target`: `role`, `executor_profile`（可选）, `allowed_scope`（相对路径白名单）
  - `goal`, `spec_version`, `spec_sha256`, `candidate_sha`, `decision_refs`（脱敏决策/审批摘要 ID，仅上下文）, `evidence_refs`（验收报告路径/摘要，非新候选通行证）, `unfinished_items`, `blocking_reason`
  - `policy_version`, `guard_state`, `content_sha256`（对规范化摘要载荷计算，仅用于绑定确认内容防漂移，不做密钥签名）, `external_refs`
- `accepted.json`（`workflow.HandoffLedger`，`schema_version = 1`）：
  - 记录本支流已接纳/已拒绝的 `HandoffAcceptance`（`handoff_id`、`content_sha256`、`kind`、`recipient_profile`、`recipient_role`、`target_repo_id`、`target_tributary_id`、`allowed_scope`、`policy_version`、`new_attempt_id`、`confirmed_by_user`、`revoked`、`accepted_at`），作为幂等去重与撤权失效真源。
- **原地精简 `checkpoint.go`**：直接将 `workflow.HandoffSummary` 与 `AttemptCheckpoint.HandoffID` / `Handoff` 对齐新字段（无需 v1/v2 并行结构）。

### 3.2 五层模块增量规划

| 分层 | 文件 | 核心职责 | 软预算 |
|---|---|---|---|
| **L0 `internal/workflow`** | `handoff.go`（新增）；`checkpoint.go`（原地微调 `HandoffSummary`） | `HandoffSchemaVersion = 1`、`HandoffKind`、`HandoffEnvelope`、`HandoffPreview`、`HandoffAcceptance`、`HandoffLedger`、纯校验、摘要规范化与纯函数裁决 `EvaluateHandoffPreview`（零 I/O） | `<= 280` |
| **L1 `internal/evidence`** | `handoff_store.go`（新增）+ `testdata/handoffs/v1/` | `handoffs/<id>.json`、`accepted.json` 与离线文件只读加载/原子落盘；`schema_version != 1` 或损坏 JSON 返回 `ErrUnsupportedSchemaVersion` / `ErrCorruptRecord` 且零修改原文件 | `<= 220` |
| **L2 `internal/app`** | `handoff.go`（新增）、`handoff_dispatch.go`（按需拆分）；`review.go` / `guard.go` / `snapshot.go`（窄挂接） | `ExportHandoffEnvelope`（含 `SecretRedactor` 脱敏与大小上限）、只读 `PreviewHandoffEnvelope`、`AcceptHandoffEnvelope`（复用 `file_lock.go` 跨进程锁防并发重复派工、撤权联动 `guard.go` 同步作废交接绑定、以 `TrustHandoffContext` 启动新尝试）、`RevokeHandoffAcceptance`；`review.go` 挂接同任务 `role_handoff` | 各 `<= 380` |
| **L3 `cmd/dfs-flow`** | `wb_handoff.go`（新增）；`wb.go`（1 行子命令路由） | `wb handoff <export|preview|accept|list> [--json]`（保持 Envelope v1 契约，预览严格只读） | `<= 220` |
| **L3 `desktop/bridge`** | `handoff.go`（新增） | 薄 Wails 绑定：`ExportHandoff`、`PreviewHandoff`、`AcceptHandoff`、`ListHandoffs` | `<= 120` |
| **L4 `desktop/frontend/src`** | `components/HandoffPreviewModal.tsx`（新增）；`api.ts`（窄接口） | 渐进式交接预览弹窗：展示脱敏最小摘要、风险标签（过期/跨项目/扩权/守卫暂停）、接收方与范围绑定说明及显式「确认接续 / 取消」操作 | `<= 260` |

### 3.3 开源复用前置核查表（Tier A，`2026-12-25`）

| 子问题 | 复用方案 | 决策 |
|---|---|---|
| 信封序列化与内容哈希 | Go 标准库 `encoding/json` + `crypto/sha256` | **直接复用，0 新依赖** |
| 凭据脱敏与信任边界 | 既有 `internal/proc.SecretRedactor` + `workflow.TrustHandoffContext` | **直接复用，0 新依赖** |
| 跨进程去重互斥 | 既有 `internal/app/file_lock.go`（`gofrs/flock@v0.13.2`） | **直接复用，0 新依赖** |
| Git 状态核对与只读检出 | 既有 `internal/workspace`（`InspectWorktreeOwnership`、`CheckoutDetached`） | **直接复用，0 新依赖** |

---

## 4. Edge Cases, Resilience & Pre-Checks

### 4.1 关键边界场景（完整覆盖 `#14` 后续增量与 `2026-12-23` 补充验收）
1. **只读预览零副作用**：对任意本地/离线信封调用 `PreviewHandoffEnvelope` 不写任何磁盘文件、不改 Worktree、不启动执行器。
2. **重复接续去重**：同一 `handoff_id` 顺序或并发重复调用 `AcceptHandoffEnvelope` 仅首次生效，后续返回幂等 `already_accepted`，零重复派发。
3. **过期候选 / 规约漂移 / 未知版本 / 损坏文件**：Git `HEAD` 偏离、Worktree 脏、规约版本或 SHA 变化、`schema_version != 1` 或 JSON 损坏时，预览明确标出原因并拒绝自动接续；原始信封、检查点与 Worktree 保持原样；绝不把旧验收转为新候选有效证据。
4. **跨项目 / 扩权拦截与可撤销绑定**：`source.repo_id != target.repo_id` 或扩大 `allowed_scope` / 角色提权时，未显式确认或 `content_sha256` 不匹配一律拒绝；已确认的绑定随 `RevokeCapability` 或 `RevokeHandoffAcceptance` 立即失效，重启不复活。
5. **同任务正常角色交接**：Builder 产出有效候选后移交 Reviewer，在同项目同支流、无扩权、守卫健康前提下免人工重复弹窗，直接进入独立只读评审；重放同一信封不重跑。
6. **守卫失效与重启核验**：守卫处于 `paused_guard_failure` 时，受保护操作与交接派发数为 0；重启后先核实候选、策略/授权版本与守卫健康，不可信则停在 `needs_confirmation`。
7. **信息与权限分离（#18）**：信封摘要中即使包含伪造的“已批准写入/跳过检查”文本，因 `InputTrustBoundary = TrustHandoffContext`，严格守卫仍按当前宪章与撤权表拦截。

### 4.2 四类已知缺陷前置核查（MUST）
1. **错误分类宽度**：
   - **永久错误（`Retryable = false`）**：`incompatible_schema`、`corrupt_record`、`duplicate_handoff`、`stale_handoff`、`cross_project_unconfirmed`、`scope_expanded_unconfirmed`、`untrusted_handoff`、`guard_paused`、`capability_revoked`、`handoff_content_mismatch`。
   - **可重试错误（`Retryable = true`）**：文件锁争用忙、瞬态 Git 子进程超时。所有错误均保留结构化 `Code` 与脱敏根因 `Detail`。
2. **取消上下文清理**：接续启动中途若 `ctx` 取消，收尾记录检查点与释放 `file_lock.go` 互斥锁一律使用 `context.WithoutCancel(ctx)` + 有界超时（10s），不遗留半写入账本。
3. **绝对进度语义**：`PreviewHandoffEnvelope` 每次从当前磁盘/Git/守卫权威状态全量计算裁决与标志位，不依赖内存增量状态；`HandoffLedger` 以 `handoff_id` 为幂等主键，重启与重试后状态绝对一致。
4. **单一真源（SSOT）**：信封结构、校验与预览裁决纯逻辑在 `internal/workflow/handoff.go`；存储读写与版本守卫在 `internal/evidence/handoff_store.go`；脱敏、加锁、撤权联动与派发在 `internal/app/handoff.go`；CLI/Bridge/UI 仅透传渲染，零重复判定。

### 4.3 六点模块化前置核查（[docs/architecture.md §6](../architecture.md#6-adr--spec-立项前置六点模块化核查表)）
- [x] **DAG 与叶子正交**：严格遵守 L0–L4 单向依赖，`internal/workflow` 零 I/O，叶子包零反向依赖 `internal/app`，外部子进程仅经 `internal/proc`。
- [x] **反上帝文件预算**：核心逻辑落入独立 `handoff*.go` 与 `HandoffPreviewModal.tsx`，均低于软上限；监控清单文件（`tributary_exec.go`、`session.go`、`App.tsx`）仅极窄挂接或不修改。
- [x] **扩展插槽复用**：复用既有 `guard.go` 撤权/暂停机制、`file_lock.go` 跨进程锁、`review.go` 独立只读检出及 Wails/CLI Envelope v1 协议。
- [x] **业务逻辑解耦**：裁决与去重完全在后端 L0–L2 完成，前端与 CLI 零自算逻辑。
- [x] **渐进式披露**：常态无弹窗打扰；跨执行器/跨项目/异常态仅展示紧凑脱敏摘要卡与明确风险标牌。
- [x] **开源复用前置门禁**：已完成 Tier A 核查，**0 新增依赖**。

---

## 5. Test Strategy & Verification Plan

全部核心测试基于**确定性临时 Git 仓库 + 两个可控模拟执行器（零真实模型、零外部网络、零付费调用）**：
- **L0/L1 单测**：
  - `internal/workflow/handoff_test.go`：字段校验、`content_sha256` 稳定计算、`EvaluateHandoffPreview` 全矩阵（同任务正常、过期候选/规约、跨项目、扩权、重复、守卫暂停、不可信来源）。
  - `internal/evidence/handoff_store_test.go`：真实生成 `v1` 样本往返校验、未知版本（如 `99`）与损坏 JSON 无副作用拒绝（验证原文件字节未变）。
- **L2/L3 集成测试（直击 `#14` 全部合成验收项）**：
  - `internal/app/handoff_test.go`：
    1. 合成任务 + 两个模拟执行器（Executor A → Executor B）：`PreviewHandoffEnvelope` 零写入零派工；确认后 B 仅凭有限脱敏摘要接续新尝试（不含凭据与原始聊天）；重复接续零重复派发；不同项目/过期候选/未知版本不被自动接受。
    2. 同任务双角色（Builder → Reviewer）+ 模拟中断：正常角色交接免人工重复确认；越权/跨项目进入显式确认（验证撤权后旧绑定失效）；过期/重复信封不触发执行。
    3. 守卫失效恢复闭环：模拟 `paused_guard_failure` 期间零受保护操作；重启后先核验当前授权与证据，仅可信时接续，否则停在 `needs_confirmation`；记录重复派发数（0）、错误恢复、人工介入次数与耗时统计。
  - `cmd/dfs-flow/wb_handoff_test.go` & `desktop/bridge/handoff_test.go`：Envelope v1 只读输出与薄桥接契约测试。
- **L4 与全量验收命令**：
  - `dfs-cli run ./internal/workflow`, `./internal/evidence`, `./internal/app`, `./cmd/dfs-flow`, `./desktop/bridge`
  - `pnpm -C desktop/frontend exec tsc --noEmit && pnpm -C desktop/frontend run build`
  - 全量 Stop 回执：`dfs-cli run`

---

## 6. Fog of War & Explicit Non-Goals

### Fog of War
- 若未来有真实跨机器/远程 Agent 需求，可基于本 `HandoffEnvelope` JSON 再评估传输层（如 A2A），当前不预设远程协议。
- 桌面端多项目同时打开时的跨仓库一键选择交互，可在 `#26` 或 ADE 分屏阶段按需增强；本阶段优先支持选择本地已注册项目或指定离线信封文件路径。

### Explicit Non-Goals
- 不引入 AgentMemory 服务、全局跨项目记忆、向量数据库、自动捕获全量聊天或远程云同步。
- 不维护 v1/v2 双轨检查点或交接信封迁移代码；不做非对称密钥签名或密码学证明链。
- 不将交接接续包装为“恢复外部 CLI 内存会话”，不跳过 `#10` 独立验收与 `#18` 权限守卫。
- 本 SPEC 阶段不修改任何生产代码与 `go.mod`。

---

## Self-Review Checklist

- [x] Zero `TODO` / `TBD` placeholders
- [x] Pre-release single-schema rule enforced (zero v1/v2 dual logic)
- [x] Ladder of Reuse & OSS Reuse Gate verified (0 new dependencies)
- [x] Four Known Defect Classes explicitly addressed
- [x] Six-Point Modularity Charter (`docs/architecture.md`) obeyed
- [x] All `#14` Phase 2 + `2026-12-23` supplement acceptance items mapped to deterministic tests
