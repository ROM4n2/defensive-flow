# Design Specification: FLOW-A1（#10）逐条任务验收证据

**Date**: 2026-12-22 | **Status**: APPROVED | **Target Path**: `docs/specs/2026-12-22-flow-a1-acceptance-evidence-design.md` | **ADR**: [ADR-0013](../adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md) | **Charter**: [docs/architecture.md](../architecture.md)

## 1. Problem Statement & User Value

- **Why build this**: 当前支流在 [tributary_exec.go](../../internal/app/tributary_exec.go#L415-L430) 仅在 `BuilderDir` 原地运行单条命令并落布尔值 `VerifyPassed`。「仓库测试全绿」无法证明任务的每条具体要求都已满足——例如必需产物缺失、人工确认项未确认、或仅跑了无关但通过的命令。
- **Target Scenario & Persona**: 个人开发者在 `dfs-flow` 中把可信交付级需求交给支流 Builder 执行时，需要在汇流/交付闸门一眼看清「当前候选 SHA 相对已确认规约版本的每一条验收条件是否独立核验通过」。
- **Cost of Doing Nothing**: 容易将旧候选 SHA 的通过记录、旧规约的结论、无关测试或 Builder 自报当成当前通过，产生错放风险；同时破坏日常对话快通道与严格交付之间的清晰边界。

## 2. User Journey & Core Flow

### Happy Path（`<= 3` 步）

1. **确认规约（派工前或交付前）**：用户在主河道或支流确认一份只读版本化 `AcceptanceSpec`（包含稳定条件 `ID`、通过标准描述、证据类型 `command` / `artifact` / `manual`）。未确认规约的支流继续走「轻量快通道」（明确标注无验收规约，绝不显示“已验收通过”）。
2. **独立干净检出并逐条核验**：Builder 在隔离工作树产出候选 `CommitSHA` 后，后端经 `workspace.Session.Checkout` 创建独立干净 detached checkout，交由 `verifier.SuiteEvaluator` 逐条执行检查并构造待发布证据表；协调层仅在独立检出成功清理后发布权威表，验收期间汇流持有同一互斥边界；Builder 无法修改已确认规约，也不得以自述充当证据。
3. **渐进式披露审阅与人工闸门**：
   - **L0（河道表面）**：支流胶囊与汇流卡仅展示一行紧凑摘要（如 `规约 v1 · 3/4 通过 · 1 待人工`）。
   - **L1（点击展开）**：打开 `AcceptanceEvidenceDrawer`，逐条展示条件 `ID`、描述、证据类型徽章（`测试 / 产物 / 人工`）、状态（`passed` / `failed` / `unverified` / `pending_manual` / `blocked`）、绑定的 `CandidateSHA` 与 `SpecVersion`，并对 `manual` 项提供人工确认按钮。
   - **L2（单条深钻）**：点击某条条件按需展开独立检出 SHA、显式 argv、有界 stdout/stderr 日志或产物匹配摘要与字节/SHA-256 校验结果。

### Friction Points & Recovery

- **规约变更**：任何条件增删改均生成新 `spec_version`（不可覆盖旧版本），旧记录保持可查，但当前视图明确提示「规约已升版，需按新版本重验」。
- **产物缺失或人工未确认**：即便所有 `command` 条件全绿，汇总状态仍为未全部通过并清晰列出阻断条目。
- **取消或检出脏区**：保留可读错误原因（`blocked` / `cancelled`），清理检出目录并使用非取消上下文落盘状态。 被阻断的人工项不得直接确认，须重新完成独立核验并进入 `pending_manual` 后才能确认通过。

## 3. Architecture & Data Models

严格遵守 [docs/architecture.md](../architecture.md) 的五层单向依赖 DAG 与反上帝文件预算，所有新增逻辑落入独立内聚文件：

### 3.1 分层文件规划

| 分层 | 新增文件 | 核心职责 | 软行数目标 |
| --- | --- | --- | --- |
| **L0 `internal/workflow`** | `acceptance.go` | 纯值类型、枚举、校验 `ValidateAcceptanceSpec`、状态聚合 `AggregateAcceptanceStatus`（零 I/O） | `<= 250` |
| **L1 `internal/evidence`** | `acceptance_store.go` | 规范 JSON + SHA-256 落盘、排他写不可变规约版本、严拒未知 `schema_version`、同 `(CandidateSHA, SpecVersion)` 复用索引 | `<= 320` |
| **L1 `internal/verifier`** | `criterion.go` | `CriterionChecker` 可插拔接口与注册表 | `<= 120` |
| **L1 `internal/verifier`** | `command_checker.go` | 显式 argv 执行器（复用 `proc.Runner` + 前后 `CheckClean` 漂移检测 + 有界日志） | `<= 220` |
| **L1 `internal/verifier`** | `artifact_checker.go` | 精确相对路径与 `doublestar/v4` `**` glob 检查（严格防 `..`/symlink/`.git` 逃逸 + 可选 `MinBytes`/`ExpectedSHA256`） | `<= 220` |
| **L1 `internal/verifier`** | `suite_evaluator.go` | 按规约遍历检查器、命中同 `(SHA, SpecVersion, SpecSHA256, CriterionID, ArgvHash)` 复用已验日志不重跑、`manual`/`formal_proof` 边界处理 | `<= 260` |
| **L2 `internal/app`** | `acceptance.go` | `ConfirmAcceptanceSpec`、`ConfirmManualCriterion`、`InspectAcceptance`（维护支流级当前规约版本与历史记录查询） | `<= 300` |
| **L2 `internal/app`** | `acceptance_verify.go` | `VerifyTributaryAcceptance`（调 `workspace.Session.Checkout` 干净检出 → `SuiteEvaluator` → 写回证据表与闸门资格）；`tributary_exec.go` 仅做窄委托 | `<= 280` |
| **L3 `cmd/dfs-flow` / `desktop/bridge`** | `wb.go`（增量）、`bridge/acceptance.go` | 只读 CLI `wb` 验收查询（Envelope v1 `--json`）与 Wails 薄绑定，不自算通过与否 | `<= 180` |
| **L4 `desktop/frontend/src`** | `hooks/useAcceptanceEvidence.ts`、`components/AcceptanceSpecCard.tsx`、`components/AcceptanceEvidenceDrawer.tsx` | 独立 Hook 与三层渐进式披露组件，不向 `CoordinatorChat.tsx` / `App.tsx` 堆状态机 | 各 `<= 320` |

### 3.2 核心数据模型与落盘布局（SSOT）

- **`AcceptanceSpec`（`schema_version = 1`，只读不可变）**：
  - `SchemaVersion int`、`SpecVersion int`（自 1 单调递增）、`SpecSHA256 string`、`CreatedAt time.Time`、`Criteria []CriterionSpec`
- **`CriterionSpec`**：
  - `ID string`（稳定标识，如 `ac-tests`、`ac-dist-bundle`、`ac-manual-ux`）
  - `Title string`、`Description string`、`Required bool`
  - `Kind CriterionKind`：`command` | `artifact` | `manual` | `formal_proof`（仅预留只读枚举；A1 不接入证明器，测试通过**严禁**标注为 `formal_proof`）
  - `Command []string`（`kind == command` 必填显式 argv）
  - `ArtifactPath string`、`ArtifactGlob string`、`MinBytes int64`、`ExpectedSHA256 string`（`kind == artifact` 必填路径或 glob 之一）
- **`CriterionEvidence`**：
  - `CriterionID string`、`Kind CriterionKind`、`Status CriterionStatus`（`passed` | `failed` | `unverified` | `pending_manual` | `blocked`）
  - `CandidateSHA string`、`SpecVersion int`、`SpecSHA256 string`
  - `EvidenceRef string`（相对日志/产物记录路径）、`ReusedFrom string`（复用同 `(SHA, SpecVersion)` 既有验证时记录来源）、`Summary string`、`CheckedAt time.Time`
- **`AcceptanceEvidenceTable`**：
  - `SchemaVersion int`、`TributaryID string`、`CandidateSHA string`、`SpecVersion int`、`SpecSHA256 string`
  - `Items []CriterionEvidence`、`AllRequiredPassed bool`、`Counts`（`Passed`/`Failed`/`Unverified`/`PendingManual`/`Blocked`）
- **磁盘布局**（位于 `<tributaryDir>/acceptance/`）：
  - `specs/v<N>.json`：排他创建、只读不可变（`WriteCanonicalJSON`）。
  - `runs/<spec_sha8>-<cand_sha8>/table.json`：当前候选与规约组合的证据表及日志子目录 `logs/<criterion_id>.{stdout,stderr}.log`。
- **复用键与防串用**：
  - 仅当 `CandidateSHA`、`SpecVersion`、`SpecSHA256`、`CriterionID`、`CommandArgvHash` 全部完全一致且现有日志/摘要校验通过时，才复用既有 `command` 证据，不重复执行同一命令。
- **依赖接入**：
  - `artifact_checker.go` 在 `dfs-exec` 阶段引入 `github.com/bmatcuk/doublestar/v4@v4.10.7`（MIT，0 传递依赖，已在 [research/06](../research/06-roadmap-oss-reuse-and-modular-contracts.md) 完成 Tier A 核查）。本 SPEC 阶段**不修改 `go.mod`**。

## 4. Edge Cases & Resilience

### 4.1 逐条覆盖 Issue #10 验收边界

1. **命令全绿但必需产物缺失或人工项未确认**：`AggregateAcceptanceStatus` 返回 `AllRequiredPassed = false`，汇流卡与交付闸门不得显示“全部验收通过”。
2. **无关测试全绿但指定产物未验到**：每条条件按自身 `CriterionID` 与预声明检查独立裁定；无关命令成功不可跨条件顶替，旧候选证据不可补齐当前条件。
3. **更换候选 SHA**：新候选只匹配自身 `CandidateSHA` 的证据表；旧候选证据保留在磁盘可供历史查询，绝不沿用到新候选。
4. **候选 SHA 不变、规约升版（`v1 -> v2`）**：`v1` 记录仍可查询，但当前视图与 CLI `wb` 按 `v2` 展示为待验/未验证，绝不把 `v1` 通过结论算到 `v2`。
5. **同 `(CandidateSHA, SpecVersion)` 重复触发验证**：命中复用索引且日志 SHA-256 校验通过时直接复用已有证据，不重复执行相同命令。
6. **历史支流无验收证据**：缺规约或无证据表的历史记录一律显示 `无验收规约 / 未验证`，绝不显示“已通过”。
7. **类型诚实性**：`command` / `artifact` / `manual` 各自展示真实类型徽章，测试通过永不标为 `formal_proof`。

### 4.2 四类已知缺陷前置核查

1. **错误分类宽度**：区分永久错误（未知 `schema_version`、重复/空 `CriterionID`、路径/symlink 逃逸、必需产物缺失、argv 为空）与可重试执行故障（进程超时、临时 Git 锁），日志与 UI 透传根因。
2. **取消上下文清理**：验收过程中 `ctx` 被取消时，清理独立 detached checkout 与写入 `cancelled`/`blocked` 证据记录一律使用 `context.WithoutCancel(ctx)` + 有界超时。
3. **绝对进度语义**：`Counts` 与 `AllRequiredPassed` 每次均由当前 `(CandidateSHA, SpecVersion)` 的完整 `Items` 实时计算，无增量计数器，重开或无操作重跑恒准。
4. **单一真源**：规约与聚合规则仅在 `internal/workflow/acceptance.go`；存储校验仅在 `internal/evidence/acceptance_store.go`；检查执行仅在 `internal/verifier/`；CLI 与前端仅透传与渲染。

## 5. Test Strategy

- **Unit & Contract Tests**：
  - `internal/workflow/acceptance_test.go`：校验规则、重复 ID 拒绝、未知 `Kind`、聚合逻辑（含命令全绿+产物缺/人工未确认、`formal_proof` 不被误标）。
  - `internal/evidence/acceptance_store_test.go`：排他写、SHA-256 防篡改、未知未来 `schema_version` 拒绝、旧版本只读历史可查。
  - `internal/verifier/acceptance_test.go`：合成夹具覆盖 `command` + `artifact`（精确路径与 `**` glob、逃逸与悬空 symlink 拒绝）+ `manual` + 同 `(SHA, SpecVersion)` 日志复用不重跑。
  - `internal/app/acceptance_test.go`：端到端合成 Git 仓库测试全部 7 项边界（换 SHA 不沿用、同 SHA 升规约不沿用、无关测试不顶替产物、历史无证据不显示通过、取消后干净清理）。
- **Real Small-Requirement Acceptance（Issue #21 P0 门槛）**：在合成夹具全部通过后，用 1 个真实小型仓库需求跑完「确认规约 → Builder 提交 → 独立干净检出逐条核验 → 人工确认 → 仅交付候选与证据不自动合并」。
- **Verification Commands**：
  - `go test ./...`
  - `dfs-cli run ./desktop/bridge`
  - `pnpm -C desktop/frontend exec tsc --noEmit && pnpm -C desktop/frontend run build`
  - `dfs-cli run`

## 6. Fog of War & Out of Scope

- **Fog of War（留待后续波次证据）**：
  - 崩溃后尝试/worktree/候选归属核对与跨 Agent 轻量摘要交接（归 **FLOW-B1 / #14**）。
  - 桌面离线重开状态快照与 `state_version` 增量对账（归 **FLOW-B3 / #17**）。
  - 执行器严格权限守卫、凭据剥离与 Reviewer 只读强制边界（归 **FLOW-B2 / #18**）。
- **Explicit Non-Goals**：
  - 不接入形式证明器（仅预留只读枚举）。
  - 不恢复 M6 已退场的旧硬状态机与旧 `RunWorkspace`。
  - 不自动合并业务候选，不修改外部 Agent 全局配置。
  - 本 SPEC 审阅阶段不修改任何生产代码与 `go.mod`（`doublestar/v4` 留待 `dfs-plan` 批准后的 `dfs-exec` 阶段引入）。

## Self-Review Checklist

- [x] Zero `TODO` / `TBD` placeholders
- [x] Ladder of Reuse verified (reuses `workspace.Session.Checkout`, `internal/verifier`, `internal/evidence`, `internal/proc`; single zero-dep MIT lib `doublestar/v4` justified)
- [x] Four Known Defect Classes addressed
- [x] 5-Layer DAG & Anti-God-File charter (`docs/architecture.md`) obeyed
- [x] All Issue #10 acceptance requirements explicitly mapped to tests
