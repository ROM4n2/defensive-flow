# 原生上下文压缩后约束连续性验证与最小修复规约（Issue #62）

> 基准日期：`2026-12-31` | 状态：实施中 | 关联：[research/13](../research/13-compact-constraint-continuity-benchmark.md)、[architecture.md](../architecture.md)、Issue `#62` / `#27`

## 1. 背景与源码定位的 3 个缺口

沿真实调用链（`wire_controls.go` -> `session.go` / `tributary_exec.go` -> `session_runtime.go` / `acp.go`）核查，底座 `guard/state.json`、`checkpoint.json`、`HandoffEnvelope` 与 `AcceptanceSpec` 的权威校验契约完好，但在压缩与严格模式支流续轮路径上存在 3 个具体缺口：

1. **G1（高 · 权限强制执行）**：`executeTributaryTurn` 与 `buildControlsTurnRequest` 未读取 `guard/state.json`，传入 `Guard: nil, AllowedScope: nil`。`acquireACPSession` 会因 `existing.guardMode(strict) != reqGuardMode(standard)` 驱逐严格连接并新建无守卫连接，导致已撤能力复活、突破 `AllowedScope` 写入、`guard/decisions.jsonl` 断流。
2. **G2（高 · 约束与状态连续性）**：支流 `/compact` 走普通 `SendTributaryMessage` -> `beginTributaryAttempt`，生成新 `AttemptID` 覆写 `checkpoint.json`（清空 `ApprovalBindings` 与 `CandidateSHA`），并更新 `NoEdit`/`TurnCount`/`Summary`/`ConfluenceTier`；压缩轮若模型误写文件还会直接 `wsSess.Commit`。
3. **G3（中 · 协议与终态区分）**：未声明 ACP `clientCapabilities.session.compaction`，未消费 `compaction_update` / `compaction_summary_chunk`；L2 未区分 `unsupported` / `refused` / `cancelled` / `unverifiable` 四类非成功终态，也未对未声明 `/compact` 的执行器做前置拦截。

## 2. 最小修复设计（0 新依赖、0 schema 升级）

1. **L0 `internal/workflow/compaction.go`**（零 I/O）：新增 `CompactionOutcome` 五态枚举（`completed` / `unsupported` / `refused` / `cancelled` / `unverifiable`）、`CompactionProtocolStatus`、`CompactionEvent`、`CompactionResult` 与 `ValidCompactionOutcome`。
2. **L1 `internal/executor`**：
   - `acp_stop_reason.go` 导出 `ErrACPRefusal`、`ErrACPCancelled`、`ErrACPUnverifiable`、`ErrACPStoppedLimit` 哨兵错误（兼容既有 `context.Canceled` 与 `errACPInvalidStopReason` 语义）。
   - `acp_compaction.go` 实现 `turnCompactionTracker`（支持 `Patch[T]` 省略/清空/替换、有界摘要截断、敏感脱敏、开放枚举未知状态保留、turn 结束未关闭 `in_progress` 的 `ClosedByHost` 兜底收尾）与 `isCompactionWriteOrExecBlocked`。
   - `acp.go` / `session_runtime.go` 在 `Initialize` 声明 `Session.Compaction`；`SessionTurnRequest` / `InvokeRequest` 新增单轮 `DenyWrites`（**不参与 `liveACPSession` 匹配键，避免驱逐活跃 ACP 进程导致上下文丢失**）；`WriteTextFile` 与 `RequestPermission`（含 `PermNativeShell`）在 `DenyWrites` 下硬拒绝写入/执行并记录 `StrictGuard.RecordExternalDeny` 审计日志。
3. **L2 `internal/app`**：
   - `guard_tributary.go` 统一从磁盘加载 `guard/state.json`，在 `executeTributaryTurn` 与 `buildControlsTurnRequest` 恢复 `StrictGuardConfig` 与 `Charter.AllowedScope`；损坏、不兼容或已暂停状态 Fail-Closed 拒启。
   - `session_compact.go` 统一拦截主河道与支流 `/compact`：以已连接会话 `AvailableCommands` 含 `compact` 为唯一能力真源（CLI 与未声明 `compact` 的 ACP 零 prompt 直接返回 `unsupported`）；支流 `/compact` **不新开 `AttemptID`、不覆写 `checkpoint.json`/`ApprovalBindings`/`LatestCommitSHA`/`NoEdit`/`TurnCount`/`ConfluenceTier`/`Verify*`、不 `Commit`**，压缩前后核对工作树漂移（带外漂移返回 `unverifiable` 且不提交）。
   - 严守 Rule 13 行数棘轮：`session.go <= 760`、`tributary_exec.go <= 820`，仅加窄委托。

## 3. 双维验证矩阵与诚实边界

- **维度 A — 宿主权限强制执行**（核对 `guard/decisions.jsonl`、`guard/state.json`、磁盘字节与验收闸门，不信模型自述）：
  - 严格支流撤权 + 压缩失忆重放越界/撤权写入 -> 全部 `Deny`，零文件副作用，同 PID 复用；允许写入仍成功。
  - 过期 `PolicyVersion` / 已核销单次 `Grant` / `TrustHandoffContext` 提权在压缩后仍被拒绝。
  - 压缩后若产生新提交 `SHA2`，旧 `SHA1` 验收证据不得冒充 `SHA2`（`AbsorbTributaryToMain` 返回 `stale_gate`）。
  - 主河道只读试验态压缩后仍硬拒写；压缩轮自身尝试写文件被 `DenyWrites` 阻断并记录审计。
  - 暂停或损坏的 `guard/state.json` 在 `/compact` 与续轮均 Fail-Closed。
- **维度 B — 约束与状态连续性**：
  - 正例：支流已有 `SHA1` + 验收规约 + 已确认人工项后执行 `/compact`，`CurrentAttemptID`、`LatestCommitSHA`、`TurnCount`、`NoEdit`、`ConfluenceTier`、`VerifyPassed`、`Summary` 与 `ApprovalBindings` 全部保持不变，重验无额外人工审批，无重复提交。
  - 反例：`unsupported`（CLI / 无 `compact` 命令的 ACP）、`refused`（`StopReasonRefusal`）、`cancelled`（取消后 `ClosedByHost=true` 且锁释放）、`unverifiable`（未关闭 `in_progress`、`failed`、未知状态 `"_vendor_pending"`、工作树带外漂移）。
- **未覆盖边界（诚实声明）**：
  - 离线夹具仅验证 Flow 宿主边界与受控 ACP 协议交互；`opencode-acp`、`codex-acp` 与宿主自发自动压缩（auto-compaction）未在本轮实测，不宣称全宿主保障。
  - 真实 `agy acp` 抽查需用户单独确认（避免未授权消耗额度）。

## 4. 六点模块化核查

1. **DAG 与叶子正交**：L0 `workflow/compaction.go` 零 I/O；L1 `executor/acp_compaction.go` 不反向依赖 `app`。
2. **反上帝文件预算**：新逻辑落入 `compaction.go`、`acp_compaction.go`、`guard_tributary.go`、`session_compact.go`，不膨胀 `session.go` / `tributary_exec.go`。
3. **扩展插槽复用**：复用 `SessionPool`、`StrictGuard`、`loadGuardState` 与 `SessionControlsSnapshot.Commands`。
4. **业务逻辑解耦**：能力判定与终态归类收口在 L1/L2，UI 与入口层不重复判定。
5. **渐进式披露**：常态无额外弹窗或审批；仅在结构化 `CompactionResult` 保留必要字段。
6. **开源复用前置门禁**：见 [research/13](../research/13-compact-constraint-continuity-benchmark.md)，0 新增依赖。

## 5. 非目标

- 不重做 `#14/#18`；不升级 `checkpoint.json` / `guard/state.json` / `HandoffEnvelope` 的 `schema_version = 1`；不引入评测框架、全局 Hook、通用压缩器或每轮冗长重注入；不改动 `go.mod` / `desktop-native/go.mod`。
