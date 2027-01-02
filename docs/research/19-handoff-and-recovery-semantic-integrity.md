# 19 · 跨 Agent 交接与中断续跑任务语义完整性验证（Issue #70）

> 基准日期：`2027-01-02` | 证据等级：Tier A（本仓源码逐行审计 + 合成 Git 仓库与可控执行器 `-race` 端到端实测） | 关联：[Issue #70](https://github.com/ROM4n2/defensive-flow/issues/70)、[ADR-0013](../adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md)、[13-compact-constraint-continuity-benchmark.md](13-compact-constraint-continuity-benchmark.md)

## 0. 核心结论

- **未引入任何 `schema_version` 升级或新机制**：`HandoffSchemaVersion`、`CheckpointSchemaVersion`、`AcceptanceSpecSchemaVersion` 均保持 `1`，零新增依赖、零额外模型调用、零第二套交接/检查点存储。
- **审计实证并修复 5 处真实语义缺口**（详见 §2），覆盖任务目标截断丢参数、交接接收端缺少已确认验收规约上下文、策略/撤权/暂停后陈旧人工审批未即时失效，以及活跃执行器/未核对 `running` 检查点仍可能被重复派发。
- **确定性端到端回归与 4 组中断夹具对比全部通过**：`missing_constraints=0`、`wrong_reuses=0`、`duplicate_executions=0`；已持久化提交场景下续跑较从头重跑减少 1 次执行器调用并节省约 2.0s，未保存脏区与未知现场严格 fail-closed 停在人工确认。

## 1. 审计范围与实际入口

本次验证直接走生产入口，而非仅测 JSON 序列化：
- 导出与预览：`internal/app/handoff.go`（`ExportHandoffEnvelope`、`PreviewHandoffEnvelope`、`RevokeHandoffAcceptance`）
- 接纳、派工与角色交接：`internal/app/handoff_dispatch.go`（`AcceptHandoffEnvelope`、`runHandoffAttemptTurn`、`prepareAndReserveRoleHandoff`）、`internal/app/review.go`（`RunTributaryReview` / `runTributaryReviewWithHandoff`）
- 边界提示构造：`internal/app/handoff_types.go`（`buildBoundedHandoffPrompt` / `buildBoundedHandoffPromptForTributary`）
- 验收与人工审批绑定：`internal/app/acceptance.go`、`internal/app/acceptance_view.go`、`internal/app/acceptance_confirm.go`、`internal/app/checkpoint.go`
- 恢复核对与防重复派发：`internal/app/checkpoint_recovery.go`（`ReconcileTributaryAttempt`、`ClaimRecoveredCandidate`、`AbandonUnconfirmedAttempt`）、`internal/app/tributary_exec.go`（`SendTributaryMessage`）

## 2. 实证缺口与最小修复

| # | 实证缺口 | 修复位置与方式 | 契约保证 |
| --- | --- | --- | --- |
| 1 | `ExportHandoffEnvelope` 在 `req.Goal` 为空时优先取 `trib.Title`（已截断为 48 runes），导致 `trib.Brief` 中的精确参数与排除项不可达；`prepareAndReserveRoleHandoff` 也显式传入 `Goal: trib.Title`。 | `internal/app/handoff.go` 默认优先拼接脱敏后的 `trib.Brief`（必要时保留 `trib.Title`）；`internal/app/handoff_dispatch.go` 改为传 `Goal: ""`。 | 脱敏规则不变（`scrubAndBoundText` + `DefaultEnvRedactor`），`sk-` 等敏感串仍被拦截。 |
| 2 | Builder B 与 Reviewer 交接边界均未附带权威 `AcceptanceSpec` 条件清单（且 Reviewer 未收到 `handoff_context` 信封摘要），摘要一旦遗漏参数即无法在边界核对。 | `internal/app/handoff_types.go` 新增 `formatBoundedAcceptanceCriteria` 与 `buildBoundedHandoffPromptForTributary`（只读、限条数与字节、脱敏并标注规约漂移）；分别接入 `runHandoffAttemptTurn` 与 `runTributaryReviewWithHandoff`。 | 全部置于 `[TRUST_BOUNDARY=handoff_context]`，显式声明“仅作只读参考，非授权/非审批/非新候选证据”。 |
| 3 | 策略升级（`ReauthorizePolicy`）、能力撤权（`RevokeCapability`）或守卫暂停（`paused_guard_failure`）后，`InspectAcceptance` / `AbsorbTributaryToMain` 仍可能读到旧 `table.json` 中已通过的 `manual` 条件，`recordCheckpointApprovalBinding` 也读取了可能过期的 `cp.PolicyVersion`。 | `internal/app/acceptance_view.go` 新增只读 `liveTributaryPolicyVersion` 与 `reconcileManualApprovalsAgainstCheckpoint`（在 `buildAcceptanceView` 对最新规约无写入复核）；`checkpoint.go` 复用该函数并取实时 `PolicyVersion`；`acceptance_confirm.go`（`ConfirmManualCriterion`）与 `acceptance.go`（`enforceAbsorbAcceptanceGate`）补守卫暂停拦截。 | 兼容无 `checkpoint.json` 的既有单测，策略/撤权/暂停/新尝试均即时将过期人工审批降回 `pending_manual`。 |
| 4 | `checkDispatchAllowed` 仅拦 `AttemptStatusNeedsConfirmation`，未拦未核对的 `AttemptStatusRunning` 检查点。 | `internal/app/checkpoint.go` 将 `AttemptStatusRunning` 纳入 `stale_gate` 拦截。 | 崩溃遗留未核对现场必须先核对/认领/放弃，不得静默继续派工。 |
| 5 | `SendTributaryMessage` 与 `AcceptHandoffEnvelope` 仅查磁盘 `trib.Status == "running"`，未查运行时 `SessionBusy`。 | `internal/app/tributary_exec.go` 与 `internal/app/handoff_dispatch.go` 增加 `SessionBusy` 拦截。 | 旧执行器仍活跃时拒绝重复派发并保持 `ReconcileTributaryAttempt` 返回 `RecoveryNone`。 |

## 3. 确定性测试矩阵（`internal/app/handoff_integrity_test.go`）

固定合成任务：`pkg/config/route.txt`（保留 `source_port=8080`、修改 `target_port=9090`、精确写入 `X-Trace-ID=v2`、严禁修改 `legacy/do_not_touch.txt`），独立验收规约 v1 含 `ac-route-artifact`（artifact）、`ac-exact-header`（command `git grep`）与 `ac-manual-review`（manual），另配独立 Git 评分函数 `scoreRouteCandidate`。

1. **`TestHandoffSemanticIntegrityAcrossRoleAndExecutorBoundaries`**：
   - 验证 Builder B（`fake-a → fake-b`）与 Reviewer（`opencode-acp`）真实收到的 `Prompt`、`AllowedScope`、`ResumeID == ""`、`[TRUST_BOUNDARY=handoff_context]`、完整任务参数与排除范围、`SpecVersion`/`SpecSHA256`、`ConfirmedAcceptanceCriteria`、`CandidateSHA` 与 `EvidenceRefs`，且不包含原始聊天诱饵与合成 `sk-` 凭据。
   - **故障注入**：① 摘要遗漏（人为精简 `Goal: "Update port config"`）→ 权威规约仍到达接收端，若省略 `X-Trace-ID=v2`，A1 独立验收判失败（零假绿）；② 参数对调区分 → 信封被篡改时拒收 `untrusted_handoff` 且零派工，原始提示准确而执行器写反时由独立评分精确检出。
2. **`TestInterruptionPointsReuseInvalidationAndNoDuplicateDispatch`**：
   - 已持久化提交（分裂状态崩溃）：重启核对免重跑，`VerifyTributaryAcceptance` 复用 `command` 证据（`ReusedFrom != ""`）与有效 `ApprovalBinding`。
   - 失效矩阵：`ReauthorizePolicy`、`RevokeCapability`、`RecordGuardPause`、`ConfirmAcceptanceSpec` v2 及新候选提交均立即失效受影响的审批或证据复用。
   - 未保存脏区（保留脏文件，`needs_confirmation` 且 `CanClaimCandidate=false`）、无改动中断（`interrupted_no_edit`）、活跃旧执行器（`SessionBusy` 零重判零重派）、未核对 `running` 检查点（`stale_gate`）、缺失工作树（快照出现 `PendingConfirmRecovery`）、未来 `schema_version=99`（`blocked_invalid` 且原文件字节不变）。
   - 分开计量：同进程恢复保持 `AttemptSeq` 不变且 `CandidateSource=recovered_trailer`；换执行器交接递增 `AttemptSeq`、`ResumeID==""` 并记录 `HandoffID`。

## 4. 续跑/交接 vs 从头重跑实测对照（`TestCompareResumeVsCleanRerunMetrics`）

命令：`go test -v -count=1 -run TestCompareResumeVsCleanRerunMetrics ./internal/app`（PASS，`45.335s`）：

| 中断夹具 | 模式 | 正确交付 | 约束遗漏 | 错误复用 | 重复执行 | 耗时 (ms) | 实际执行次数 | 恢复免重跑 | 换执行器新尝试 | 可观测 Token / 费用 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `persisted_trailer_commit` | `resume_or_handoff` | 1 | 0 | 0 | 0 | 4856 | 1 | 1 | 0 | `unknown` / `unknown` |
| `persisted_trailer_commit` | `clean_rerun` | 1 | 0 | 0 | 0 | 6858 | 2 | 0 | 0 | `unknown` / `unknown` |
| `unsaved_dirty_worktree` | `resume_or_handoff` | 0 | 0 | 0 | 0 | 4375 | 1 | 0 | 0 | `unknown` / `unknown` |
| `unsaved_dirty_worktree` | `clean_rerun` | 1 | 0 | 0 | 0 | 6338 | 2 | 0 | 0 | `unknown` / `unknown` |
| `active_old_executor` | `resume_or_handoff` | 1 | 0 | 0 | 0 | 3547 | 1 | 0 | 0 | `unknown` / `unknown` |
| `active_old_executor` | `clean_rerun` | 1 | 0 | 0 | 0 | 5920 | 2 | 0 | 0 | `unknown` / `unknown` |
| `executor_switch_partial` | `resume_or_handoff` | 1 | 0 | 0 | 0 | 6157 | 2 | 0 | 1 | `unknown` / `unknown` |
| `executor_switch_partial` | `clean_rerun` | 1 | 0 | 0 | 0 | 5994 | 2 | 0 | 0 | `unknown` / `unknown` |

说明：`unsaved_dirty_worktree` 在 `resume_or_handoff` 模式下主动停于 `needs_confirmation`（未重跑、未清理脏区、未错误复用），因此 `correct_deliveries=0` 属于预期 fail-closed 保护行为。

## 5. 未验证边界（`UNVERIFIED`）

- 未运行真实付费 LLM 宿主抽查（本轮可控假执行器无真实 token/费用计数，按契约如实记为 `unknown`）。
- 仅在合成仓库与可控 ACP/执行器桩上验证边界契约；真实外部 CLI/ACP 宿主跨机器崩溃后的进程存活状态检测不在本仓恢复承诺范围内。
