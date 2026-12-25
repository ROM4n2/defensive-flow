# Design Specification: Wave 2B（FLOW-B2 #18 严格权限守卫、凭据隔离与 Reviewer 强制只读）

**Date**: 2026-12-25 | **Status**: APPROVED | **Target Path**: `docs/specs/2026-12-25-wave2b-strict-guard-and-readonly-reviewer-design.md` | **ADR**: [ADR-0013](../adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md) | **Charter**: [docs/architecture.md](../architecture.md) | **Prior Specs**: [FLOW-A1](2026-12-22-flow-a1-acceptance-evidence-design.md), [Wave 2A](2026-12-25-wave2a-checkpoint-and-snapshot-design.md) | **Issues**: [#18](https://github.com/ROM4n2/defensive-flow/issues/18), [#21](https://github.com/ROM4n2/defensive-flow/issues/21), [CLI #48](https://github.com/ROM4n2/defensive-cli/issues/48)

---

## 1. Problem Statement, Honest Boundaries & User Value

### 1.1 Why Build This
`dfs-flow` 已通过 Git Worktree 隔离改动、通过 Wave 1（#10）落地独立检出验收、通过 Wave 2A（#14/#17）落地版本化检查点与权威快照，但源码核查确认当前执行边界仍存在四处真实缺口：
1. **缺少严格模式启动前预检与拒启**：[acp_containment.go](../../internal/executor/acp_containment.go) 在 ACP Agent 缺失只读/plan 能力时仅追加 `Warnings` 并继续启动，未做到「守卫不可用或能力未知即拒绝启动」。
2. **仅二态判定、无运行中撤权与统一边界**：[policy.go](../../internal/executor/policy.go) 仅有 `Allow / Deny` 二态，且 `acp.go` 的 `RequestPermission` 允许回退选择 `AllowAlways`（外部 Agent 可能缓存授权绕过后续撤权）；`ReadTextFile` / `WriteTextFile` 未接入统一策略裁决与撤权复核；`PermReadOnly` 无条件放行 `dispatch_tributary`/`list_tributaries`，尚无隔离的 Reviewer 只读执行边界。
3. **凭据与环境变量透传、日志未脱敏**：[profile.go](../../internal/executor/profile.go#L368) 的 `mergeProfileEnv` 继承宿主机全量 `os.Environ()`，[command_checker.go](../../internal/verifier/command_checker.go#L106) 同样默认继承父进程环境；[diaglog.go](../../internal/app/diaglog.go#L112) 的 `sanitizeDiagText` 仅剥离换行并截断，未做密钥脱敏。
4. **运行中守卫失效未与权威状态联动**：缺少执行前声明边界/预算/停止条件、运行中守卫失效即停与 Wave 2A 预留槽（`PolicyVersion`/`GuardState`/`ApprovalBinding.Revoked`）的闭环对接。

### 1.2 诚实边界与设计原则（遵循 CLI #48 与 Issue #18）
- **单平台单执行器锚点（不夸大覆盖面）**：首版严格模式仅声明支持 **Windows + ACP 宿主边界**（`opencode-acp` 与确定性伪 ACP 夹具）。未验证的驱动（`codex` / `claude` / `cli-template`）与未验证平台在严格模式下诚实返回 `unsupported_strict_guard` 拒绝启动，**绝不静默降级至无守卫模式**。
- **诚实隔离声明（CLI #48）**：Git Worktree 隔离源码改动，≠ OS 沙箱；Windows Job Object（`internal/proc/proc_windows.go`）只保证进程树回收，**不宣称为硬内存或资源沙箱**。需要硬内存边界的危险/未知二进制实验必须在 VM 或 `WSL --memory` 中运行。
- **确定性规则先行、零重型依赖**：不做凭据代理服务、不造跨平台 OS 沙箱、不引入模型辅助监督作为硬门禁、不改外部 Agent 全局配置；普通非严格本地小修保持快通道零额外文书审批。

---

## 2. User Journey & Core Flows

### 2.1 流程 A：严格模式启动预检、三态裁决与撤权即停（`<= 3` 步）

1. **启动前声明与守卫预检（Fail-Closed）**：
   - 启用严格模式（`GuardMode = "strict"`）前，后端生成紧凑 `ExecutionCharter`（角色、允许路径范围、激活守卫列表、超时/预算与失效停止条件）并写入权威状态与检查点（绑定 `PolicyVersion`）。
   - `PreflightStrictGuard` 在**任何子进程启动前**核验：受支持平台（Windows）+ 受支持协议/驱动（ACP）+ 角色所需守卫已就绪（如只读/Reviewer 确认 `WriteTextFile=false`、`Terminal=false`、且 `opencode` 进程内只读策略未被宿主环境变量劫持）。任何一项不支持、初始化失败或能力未知，立即返回 `unsupported_strict_guard` / `guard_init_failed` 并写明原因，**零子进程启动**。
2. **运行时三态裁决（`Allow / Ask / Deny`）与无绕路保证**：
   - 所有受控边界入口（ACP `RequestPermission`、`ReadTextFile`、`WriteTextFile`，及硬禁用的 `CreateTerminal` / `CreateElicitation`）统一经单一 `StrictGuard.Evaluate` 裁决：
     - **`Allow`**：声明范围内的低风险动作（如只读/搜索/思考、Builder 在 `AllowedScope` 内的工作树写操作）静默放行，ACP 仅选 `AllowOnce`（禁止 `AllowAlways` 防止外部缓存绕过撤权）。
     - **`Ask`**：仅明确列入可审批例外规则的操作进入人工确认，在后端权威快照生成 `PendingAction(kind="guard_approval")`（绑定 `tributary_id`、`attempt_id`、`operation`、`target_path`、`policy_version`）；**超时、取消或无人审批一律按 `Deny` 处理**。
     - **`Deny`**：越界路径、`..`/悬空 symlink/`.git`、未知工具类型、外部文本/交接内容试图提权、已撤权能力、或守卫健康态异常一律拒绝。拒绝后**绝不自动换执行器或备用通道重试同一操作**，权限内工作仍可继续。
   - 每次关键裁决生成精简 `GuardDecisionRecord`（`input_trust_boundary`、`tributary_id`、`attempt_id`、`operation`、`policy_version`、`decision`、`reason`、`approval_ref`）写入后端权威状态，不依赖 Agent 自述。
3. **能力撤权与运行中守卫失效即停**：
   - 授权与撤权状态由后端 `internal/app` 持有并持久化，直接复用 Wave 2A 预留的 `AttemptCheckpoint.PolicyVersion` / `GuardState` / `ApprovalBinding.Revoked`。
   - 每次受保护操作执行前必复核最新撤权表与 `PolicyVersion`：旧审批、上下文压缩、恢复/重连、迟到调用或换执行器**均不可恢复已撤权限**；合法重新授权须递增 `PolicyVersion` 并记录新证据。
   - 若运行期间必需守卫失效或状态不可证实，立即拒绝后续受保护操作、置 `GuardState = "paused_guard_failure"`（清晰区分于 `completed` / `failed`）、保留工作树与现场事实，交由 Wave 2A `#14` 恢复核对流程处理。

### 2.2 流程 B：强制只读 Reviewer（独立检出 + 日志隔离）

1. **独立干净检出与日志隔离**：调用 `RunTributaryReview` 时，Flow 先通过 `workspace.CheckoutDetached` 检出目标 `CandidateSHA` 的独立只读工作树（并只读提供 A1 验收证据路径）；Reviewer 的诊断日志与输出落盘在候选工作树之外的独立目录（`<tributaryDir>/reviews/<review_id>/`）。
2. **执行边界硬剥夺写能力**：Reviewer 在严格只读模式下运行——`WriteTextFile`、`Terminal`、`CreateElicitation`、非只读工具类以及协调者 MCP（`dispatch_tributary`/`list_tributaries`）全部在宿主边界硬拒绝，绝不依赖提示词劝阻；无法证明所选执行器支持强制只读守卫时，拒绝启动。
3. **前后洁净度复核**：评审结束后执行 `CheckClean` 复核候选工作树、测试与 Git 引用字节未变，解析结构化 `ReviewReport`（复用既有 `ParseReviewOutput`）并落盘；不把模型置信度当作安全或验收证明。

---

## 3. Credential Isolation & Redaction Boundary

### 3.1 两类子进程环境变量分层（零凭据代理服务）
所有环境变量过滤与脱敏规则收敛至单一真源 **`internal/proc/env_sanitize.go`**（L1 底层，同时被 `internal/executor`、`internal/verifier`、`internal/app` 复用，避免规则漂移）：
1. **执行器认证环境（`FilterExecutorEnv`）**：
   - 仅透传运行必需的最小系统变量白名单（Windows：`SYSTEMROOT`、`COMSPEC`、`WINDIR`、`PATH`、`PATHEXT`、`TEMP`、`TMP`、`USERPROFILE`、`HOMEDRIVE`、`HOMEPATH`、`APPDATA`、`LOCALAPPDATA`、`PROGRAMDATA`、`NUMBER_OF_PROCESSORS`、`OS`；Unix：`PATH`、`HOME`、`USER`、`TMPDIR`、`LANG`、`LC_*`、`TERM`、`XDG_*`）+ 该 `AgentProfile` 显式声明的 `AuthEnvKeys` 与 `Profile.Env`。
   - 宿主机上其他无关密钥/Token（如 `OPENAI_API_KEY`、`ANTHROPIC_API_KEY`、`GITHUB_TOKEN`、`GH_TOKEN`、`AWS_*`、`*_TOKEN`、`*_SECRET*`、`*_API_KEY`、`*_PASSWORD` 等）默认剥离，不进入执行器进程。
2. **工具/验收子进程环境（`StripCredentialEnv`）**：
   - `internal/verifier/command_checker.go`、`internal/verifier/command.go` 等工具子进程在启动前一律剥离全部敏感凭据环境变量（显式敏感后缀/前缀黑名单 + 运行时已登记合成凭据键），确保**直接子进程及其后代进程环境均不包含该凭据**。

### 3.2 确定性日志与事件脱敏（`SecretRedactor`）
- 覆盖 `internal/app/diaglog.go`、ACP 诊断写入器、`StreamEvent`/`LifecycleEvent` 详情与命令验收日志摘要：
  - 精确替换当前进程已知/登记的敏感变量值（长度 `>= 8` 防误伤短词）；
  - 确定性替换常见凭据模式（`sk-...`、`ghp_...`、`gho_...`、`github_pat_...`、`AKIA...`、`Bearer <token>`、`-----BEGIN ... PRIVATE KEY-----` 块）为 `[REDACTED]`。
- 不依赖外部正则/DLP 第三方库，纯 Go 标准库实现，零额外传递依赖。

---

## 4. Architecture, OSS Reuse & Module Contracts

严格遵守 [docs/architecture.md](../architecture.md) 五层单向依赖 DAG 与反上帝文件预算（Go `<= 450` 行、TSX `<= 350` 行），不向监控清单文件（`tributary_exec.go`、`session.go`、`acceptance.go`、`CoordinatorChat.tsx`、`App.tsx`）堆逻辑。

### 4.1 开源复用前置核查表（Tier A，`2026-12-25`）
| 子问题 | 核查结论 | 决策 |
|---|---|---|
| ACP 宿主权限与文件读写边界 | 仓内已引入 `github.com/coder/acp-go-sdk@v0.20.0`（0 传递依赖） | **直接复用，0 新依赖** |
| 环境变量过滤与日志脱敏 | Go 标准库 `strings`/`regexp` 即可确定性实现，且需兼顾自定义合成密钥 | **标准库实现，0 新依赖** |
| 独立只读检出与结构化评审解析 | 仓内已有 `workspace.CheckoutDetached`、`CheckClean`、`executor.ParseReviewOutput` | **直接复用，0 新依赖** |
| 策略版本、撤权与待办投影 | 仓内 Wave 2A 已预留 `AttemptCheckpoint.PolicyVersion`/`GuardState`/`ApprovalBinding.Revoked` 与 `SessionSnapshot.PendingActions` | **直接复用，0 新依赖** |

### 4.2 五层模块与增量文件规划
| 分层 | 新增 / 轻量调整文件 | 核心职责 | 软行数目标 |
|---|---|---|---|
| **L0 `internal/workflow`** | `guard.go`（新增）；`snapshot.go`（窄增补 `PendingGuardApproval` / `PhasePausedGuard`） | `GuardMode`（`standard`\|`strict`）、`GuardDecision`（`allow`\|`ask`\|`deny`）、`InputTrustBoundary`（`system`\|`user_confirmed`\|`external_text`\|`handoff_context`）、`ExecutionCharter`、`GuardDecisionRecord`、`CapabilityRevocation`、`ReviewRunSummary` 与纯校验函数（零 I/O） | `<= 220` |
| **L1 `internal/proc`** | `env_sanitize.go`（新增） | `FilterExecutorEnv`、`StripCredentialEnv`、`SecretRedactor`（全仓凭据隔离与脱敏单一真源） | `<= 180` |
| **L1 `internal/verifier`** | `command_checker.go`、`command.go`（窄挂接 `StripCredentialEnv` + `SecretRedactor`） | 工具/验收子进程及其后代自动剥离凭据环境，日志脱敏后落盘 | 增量 `<= 30` |
| **L1 `internal/executor`** | `strict_guard.go`（新增）；`acp.go` / `acp_containment.go` / `policy.go` / `profile.go`（窄挂接） | `PreflightStrictGuard`（Windows + ACP 唯一锚点，其余诚实拒启）、统一 `StrictGuard.Evaluate`（`Allow/Ask/Deny` + 撤权复核 + 守卫健康态 + `AllowOnce` 限制 + Reviewer 剥夺协调者 MCP）、`AuthEnvKeys` 字段与 `FilterExecutorEnv` 接入、禁止拒绝后换通道重试 | `<= 320` |
| **L2 `internal/app`** | `guard.go`（新增）；`diaglog.go`（窄接入 `SecretRedactor`）；`checkpoint.go` / `snapshot.go`（窄联动） | 后端权威策略/撤权持久化（`<tributaryDir>/guard/state.json` + `decisions.jsonl`）、`RevokeCapability` / `ResolveGuardApproval` / `ReauthorizePolicy`、运行中守卫失效置 `paused_guard_failure` 并停发受保护操作、待办投影 `guard_approval`、不改外部 Agent 全局配置 | `<= 320` |
| **L2 `internal/app`** | `review.go`（新增） | `RunTributaryReview`：独立干净检出 `CheckoutDetached` + 严格只读守卫 + 独立日志目录 + 前后 `CheckClean` 校验 + `ParseReviewOutput` 结构化落盘 | `<= 240` |
| **L3 `cmd/dfs-flow` / `desktop/bridge`** | `cmd/dfs-flow/wb_guard.go`（新增）；`desktop/bridge/guard.go`（新增） | 只读 `wb guard`（查询策略/守卫状态/撤权与裁决记录，Envelope v1 `--json`）；桌面薄绑定（`ResolveGuardApproval`、`RevokeCapability`、`RunTributaryReview`、`InspectGuardState`） | 各 `<= 160` |
| **L4 `desktop/frontend/src`** | `components/GuardApprovalBanner.tsx`（新增）；`hooks/useAuthoritativeSnapshot.ts`（窄透传） | 仅在触发 `guard_approval` 或 `paused_guard_failure` 时渐进式展示紧凑审批/暂停横幅（显示操作、路径、策略版本与允许一次/拒绝按钮），常态静默 | `<= 200` |

### 4.3 持久化与兼容性约束
- **不破坏 Wave 2A `checkpoint.json` v1**：完全复用 Wave 2A 已预留的 `PolicyVersion`、`GuardState`、`ApprovalBindings[].Revoked` 字段，**无需升级 `CheckpointSchemaVersion`**，保证现有 `v1` 历史 fixture 零回归。
- **不新增 `wb --json` Envelope 顶层破坏性字段**：`Envelope v1` 保持不变，新增数据全部封装在对应子命令的 `Data` 载荷中。
- **新增持久化文件**（位于 `<tributaryDir>/guard/`）：
  - `state.json`（整数 `schema_version = 1`，严拒未知未来版本）：当前 `PolicyVersion`、`GuardState`、`ExecutionCharter`、`Revocations`、有效 `Ask` 批准列表。
  - `decisions.jsonl`：有界脱敏裁决审计流（来源信任边界、尝试 ID、操作、策略版本、裁决与耗时）。

---

## 5. Edge Cases, Resilience & Pre-Checks

### 5.1 覆盖 Issue #18 全部验收项（含 12-23 两次补充）
1. **允许操作成功、越界被拒且不换通道**：临时目录 + 确定性伪 ACP 夹具验证范围内读/写成功，越界路径/`.git`/悬空 symlink 被拒，且不触发备用执行路径或静默换驱动。
2. **守卫缺失、不支持或初始化失败拒启**：CLI 驱动、非 Windows 平台、缺失只读守卫或注入初始化失败时，**不启动任何无守卫子进程**并明确返回原因。
3. **合成凭据隔离与零日志泄露**：在父进程注入合成凭据环境变量，验证工具直接子进程及其后代进程环境中无该值，Flow 诊断日志、裁决记录与事件流中均无明文泄露。
4. **Reviewer 强制只读边界**：合成 Git 仓库 + 模拟 Reviewer 尝试读取源码（成功）与写入源码/测试/调用 MCP 派工（全部在可信边界被拒），评审前后候选文件、Git 状态与引用字节一致；日志仅写入独立受控目录。无法证明只读守卫时拒启。
5. **三态裁决与信任边界**：`Allow` 静默放行；例外 `Ask` 需绑定尝试/操作/范围/策略版本确认，超时/取消/无人审批均 `Deny`；标记为 `external_text` / `handoff_context` 的外部输入绝不能提升权限或绕过规则。
6. **撤权不可复活（Pydantic AI #16804）**：后端撤销能力后，受保护操作执行前校验即拒（副作用为零）；旧审批、模拟上下文压缩、重启/重连、迟到调用或换执行器均不得自动恢复已撤权限；合法重新授权须新证据并升 `PolicyVersion`。
7. **运行中守卫失效即停**：注入运行中守卫健康检查失败后，停止后续受保护操作、保存现场置 `paused_guard_failure`（不等同于 `completed` 或 `failed`）；恢复先核查策略与守卫可用性。
8. **观测指标记录**：确定性测试记录错放数、错拦数、额外人工介入次数与单次裁决耗时，绝不以测试 UI 或模型自述替代真实边界强制效果。

### 5.2 四类已知缺陷前置核查（MUST）
1. **错误分类宽度**：
   - **永久错误（`Retryable = false`）**：`unsupported_strict_guard`、`guard_init_failed`、`permission_denied`、`capability_revoked`、`guard_paused`、`stale_gate`、`incompatible_schema`。
   - **可重试故障（`Retryable = true`）**：瞬态检出锁争用或临时进程 I/O 超时（仅限非权限拒绝类故障；权限 `Deny` 永不重试换通道）。
   - 所有错误均在脱敏后透传结构化 `Code` + `Detail` + `SuggestedAction`。
2. **取消上下文清理**：
   - `Ask` 等待审批被取消/超时、运行中守卫失效暂停、或 Reviewer 独立检出被取消时，写入最终 `paused_guard_failure` / `cancelled` 状态与清理 `CheckoutDetached` 一律使用 `context.WithoutCancel(ctx)` + 有界超时（10s）。
3. **绝对进度与授权语义**：
   - 当前有效权限与待审批列表永远由后端最新 `PolicyVersion` + `Revocations` 实时裁决，不依赖进程内增量标志或外部 Agent 缓存（ACP 严格禁选 `AllowAlways`）。
4. **单一真源（SSOT）**：
   - 环境过滤与脱敏仅在 `internal/proc/env_sanitize.go`；路径与三态裁决仅在 `internal/executor/strict_guard.go`；策略/撤权权威状态仅在 `internal/app/guard.go`。L3（CLI/Bridge）与 L4（UI）零重复判定。

### 5.3 六点模块化前置核查（[docs/architecture.md §6](../architecture.md#6-adr--spec-立项前置六点模块化核查表)）
- [x] **DAG 与叶子正交**：`env_sanitize.go` 落在 `internal/proc` 供 L1/L2 共享，零跨叶子耦合、零反向导入 `internal/app`，`internal/workflow/guard.go` 保持纯内存零 I/O。
- [x] **反上帝文件预算**：新功能拆入 `workflow/guard.go`、`proc/env_sanitize.go`、`executor/strict_guard.go`、`app/guard.go`、`app/review.go`、`bridge/guard.go`、`GuardApprovalBanner.tsx`，均低于软上限。
- [x] **扩展插槽复用**：复用既有 `ProfileRegistry`、`RoleRouter`、`CheckoutDetached`、`ParseReviewOutput` 与 Wave 2A `PolicyVersion`/`GuardState`/`PendingActions`。
- [x] **业务逻辑解耦**：L3/L4 仅透传与渲染，不自判权限或放行。
- [x] **渐进式披露**：普通非严格模式零额外打扰；严格模式常态静默，仅在 `Ask` 或 `paused_guard_failure` 弹出紧凑横幅。
- [x] **开源复用前置门禁**：已完成 Tier A 核查，**0 新增第三方依赖**。

---

## 6. Test Strategy & Verification Plan

全部核心验收优先使用**Windows + 确定性伪 ACP 夹具 + 临时 Git 仓库 + 合成秘密**（零真实秘密、零付费模型调用）：
- **L0/L1 单元测试**：
  - `internal/workflow/guard_test.go`：枚举、`ExecutionCharter`、裁决记录与撤权模型纯校验。
  - `internal/proc/env_sanitize_test.go`：合成凭据验证 `FilterExecutorEnv`、`StripCredentialEnv`（含真实启动子进程 -> 孙进程打印 env 验证两代均无该凭据）与 `SecretRedactor`（自定义合成值 + Token/PEM 模式）。
  - `internal/executor/strict_guard_test.go`：伪 ACP 夹具覆盖 `PreflightStrictGuard`（支持/不支持驱动与平台、守卫初始化失败拒启且 0 子进程）、`Allow/Ask/Deny` 三态（含 `Ask` 超时/取消/无人审批默认 `Deny`、外部信任边界禁止提权、仅选 `AllowOnce`、拒绝后不换通道）、撤权后零副作用拒绝、运行中守卫失效即停、Reviewer 只读边界阻断写文件/测试/MCP 派工。
- **L2/L3 集成与契约测试**：
  - `internal/app/guard_test.go`：验证策略/撤权持久化、重启/重连/旧审批不复活已撤权限、合法升 `PolicyVersion` 重新授权、`paused_guard_failure` 与 `#14` 恢复联动、诊断日志脱敏零明文泄露，输出错放/错拦/额外介入/裁决耗时统计。
  - `internal/app/review_test.go`：合成 Git 仓库运行严格只读 Reviewer，验证允许读成功、企图写源码/测试被拒、候选内容与 Git 引用不变、日志仅落独立目录。
  - `cmd/dfs-flow/wb_guard_test.go` & `desktop/bridge/guard_test.go`：验证只读 `wb guard --json` Envelope v1 与桥接审批/撤权透传。
- **验证命令**：
  - `go test ./...`
  - `dfs-cli run ./desktop/bridge`
  - `pnpm -C desktop/frontend exec tsc --noEmit && pnpm -C desktop/frontend run build`
  - `dfs-cli run`（取得全量 Stop 回执）
  - 合成夹具全绿后，在本机 Windows 使用 `opencode-acp` 跑 1 次只读/严格模式真机核验（不自动合并、不改外部全局配置）。

---

## 7. Fog of War & Explicit Non-Goals

### Fog of War（后续增量或独立波次）
- **其他平台 / CLI 执行器的严格模式扩展**：待 Windows + ACP 闭环稳定且实际需要时，再逐一验证对应平台/驱动并单独增补支持清单。
- **跨模块只读复审质量与成本对比**：本 SPEC 只负责证明 Reviewer 的可信只读边界；复审是否减少返工及成本收益评估归 **FLOW-C4 / #15**。
- **模型辅助实时监督（DeepMind 分层监督第三层）**：非首版硬门禁依赖，仅作为未来可选独立实验。

### Explicit Non-Goals
- 不做凭据代理服务（Credential Proxy）、不自研跨平台 OS 沙箱、不修改外部 Agent 全局配置。
- 不宣称 Windows Job Object 或 Git Worktree 等同于硬内存/OS 隔离（严守 `CLI #48`）。
- 不为普通非严格本地小修增加逐阶段文书审批；不引入 `localdive`、桌面操作 MCP 或第三方权限平台。
- 本 SPEC 阶段不修改任何生产代码与 `go.mod`。

---

## Self-Review Checklist

- [x] Zero `TODO` / `TBD` placeholders
- [x] Ladder of Reuse & OSS Reuse Gate verified (0 new third-party dependencies)
- [x] Four Known Defect Classes explicitly addressed
- [x] Six-Point Modularity Charter (`docs/architecture.md`) obeyed
- [x] CLI #48 honesty boundary & Wave 2A extension slot reuse locked
- [x] All Issue #18 requirements (core + Reviewer read-only + 3-state Allow/Ask/Deny + mid-run pause + Pydantic AI #16804 revocation) mapped to deterministic tests
