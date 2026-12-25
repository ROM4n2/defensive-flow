# Design Specification: Wave 2A（FLOW-B1 #14 恢复核心 + FLOW-B3 #17 权威快照与生命周期事件）

**Date**: 2026-12-25 | **Status**: APPROVED | **Target Path**: `docs/specs/2026-12-25-wave2a-checkpoint-and-snapshot-design.md` | **ADR**: [ADR-0013](../adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md) | **Charter**: [docs/architecture.md](../architecture.md) | **Prior Spec**: [FLOW-A1](2026-12-22-flow-a1-acceptance-evidence-design.md) | **Issues**: [#14](https://github.com/ROM4n2/defensive-flow/issues/14), [#17](https://github.com/ROM4n2/defensive-flow/issues/17), [#21](https://github.com/ROM4n2/defensive-flow/issues/21)

---

## 1. Problem Statement, Design Principles & User Value

### 1.1 Why Build This
`FLOW-A1`（PR #24 / #25）已落地版本化逐条验收规约与独立检出证据表，但在真实日常使用中仍存在两个核心断层：
1. **崩溃/中断后的现场核对缺失（#14）**：Builder 可能已在支流专用 Worktree 中完成提交，但 Flow 在写回 `tributary.json` 前异常退出或被关闭；此外 [acceptance_lock.go](../../internal/app/acceptance_lock.go) 当前采用手写 15 分钟陈旧锁文件，[tributary.go](../../internal/app/tributary.go#L216) 尚未拒绝未知未来 `schema_version`，且 [tributary_exec.go](../../internal/app/tributary_exec.go#L114) 记录的 `WorktreeBranch`（`dfs-flow/...`）与 [git.go](../../internal/workspace/git.go#L53) 实际创建的分支（`refs/heads/dfs/wb-...`）存在不一致。直接重派可能覆盖或重复改动，而仅凭 `HEAD` 前进盲目认领又会引入误归属风险。
2. **桌面断开/重开后的权威状态与事件漂移（#17）**：关闭或重载桌面界面后，前端目前仅靠 [useRiverFlow.ts](../../desktop/frontend/src/useRiverFlow.ts#L6-L13) 中的 `turn_count`/`message_count` 防旧视图覆盖，缺乏后端单调 `state_version`、缺口自动重拉及统一 ACP/CLI 执行器生命周期事件，导致离线期间推进到人工审批或验收失败的状态无法可靠自愈呈现。

### 1.2 核心设计原则（务实、可扩展、非僵硬）
- **不做密码学式过度设计**：持久化保持人类可读 JSON 与简单整数 `schema_version`，不引入哈希链、数字签名或复杂二进制协议；复核归属靠确定性 Git 元数据，无法自动确证时提供顺滑的人工恢复动作，绝不把用户死锁在僵硬错误态。
- **单一权威状态源与职责边界**：后端 `internal/app` 持有权威状态投影与版本号，磁盘为跨重启真源；UI/CLI 只读展示与转发指令，绝不自算验收通过或自动重派。
- **务实 OSS 复用（ADR-0009）**：能用标准库或原生 Git 解决的不引入重库；对反复踩坑的跨平台崩溃锁痛点引入零传递依赖的轻量成熟库（`gofrs/flock`）。
- **DFS 系列协同与扩展预留**：清晰定义 `dfs-flow` 与 `dfs-cli` 的互补边界，并为 `#14` 跨 Agent 交接信封、`#18` 严格权限守卫与撤权、`#12/#26` 观测诊断及 `#19/#20` 多客户端预留结构化插槽。

---

## 2. User Journey & Core Flows

### 2.1 流程 A：Builder 中断恢复与非僵硬人工接管（`<= 3` 步，#14）

1. **派发前写检查点**：支流启动新尝试前，在持跨进程文件锁保护下写入版本化 `checkpoint.json`（`schema_version = 1`、`attempt_id`、`tributary_id`、`start_sha`、`worktree_path`、`branch_ref`、`status = running`、`started_at`）。Flow 代为提交时写入确定性 Git trailer：`DFS-Tributary-ID: <tribID>` 与 `DFS-Attempt-ID: <attemptID>`。
2. **重启只读核对（`ReconcileTributaryAttempt`）**：先只读校验 `schema_version` 与 Worktree Git 现场（不修改任何文件、不重跑 Builder、不清理修改），落入以下确定性分支之一：
   - **自动认领候选（`recovered_candidate`）**：检查点版本受支持 + 规范路径匹配 + 仍挂在预期 `branch_ref` + 工作区完全干净 + `HEAD != start_sha` 且 `start_sha` 为 `HEAD` 祖先 + **`HEAD` 携带匹配的 `DFS-Attempt-ID` trailer** → 幂等补记 `candidate_sha`，不重跑 Builder，直接转入现有 A1 独立检出 Verifier 流程（绝不跳过验收）。
   - **干净无改动中断（`interrupted_no_edit`）**：版本合法 + 分支与工作区干净 + `HEAD == start_sha` → 标记该尝试中断且无改动，允许用户显式发起新尝试。
   - **结果待确认（`needs_confirmation`）**：工作区有未提交/未跟踪改动、Builder 自行提交但未带 `DFS-Attempt-ID` trailer、detached HEAD 或切错分支/分叉历史 → 保留完整工作树与原始记录，展示观测到的路径、分支、`HEAD`、`start_sha`、脏文件清单，并向用户提供务实一键操作：
     - **认领当前候选并独立验收**（仅在工作区干净且 `HEAD != start_sha` 时可用：记录人工认领来源，强制走 A1 独立检出验收，绝不跳过验收）；
     - **保留现场打开目录人工处理**（不重置、不清理、不重派）；
     - **显式放弃旧尝试并允许新开尝试**（将旧尝试标为 `abandoned` 并保留提交/日志记录可追溯，再放开新派工）。
   - **不兼容版本或记录损坏（`incompatible_schema` / `corrupt_record`）**：`schema_version` 超出当前支持范围或 JSON 损坏 → 停在只读待确认，明确提示「磁盘版本 vs 当前支持版本」或解析原因，**绝不覆盖原文件、不清理工作树、不静默降级或重派**。
3. **跨重启持久审批与幂等性**：人工确认绑定 `(tributary_id, attempt_id, candidate_sha, spec_version, spec_sha256, policy_version)` 并持久化；恢复核对发现有效绑定未变化时不重复打扰用户；一旦候选、规约或策略版本变化（或后续 `#18` 撤权），旧审批自动失效。重复执行核对绝不重复登记同一候选或重复派工。

### 2.2 流程 B：桌面重开只读恢复与离线事件自愈（`<= 3` 步，#17）

1. **后端权威投影与版本广播**：`internal/app` 为每个会话维护单调递增 `state_version` 与权威 `SessionSnapshot`（含每条支流的阶段、`attempt_id`、`candidate_sha`、验收汇总、`recovery` 现场、待办列表 `pending_actions` 与最近归一化生命周期事件）。每次状态跃迁先完成权威状态更新，再带新 `state_version` 推送增量 `StateDeltaEvent`。
2. **先读快照再接增量（防竞态）**：桌面客户端打开、刷新或重连时，先只读调用 `GetSessionSnapshot`，再按 `state_version` 消费实时事件：
   - `event.state_version <= local_version`：重复或过期事件，静默丢弃；
   - `event.attempt_id` 属于已被取代的旧尝试：迟到旧事件，禁止覆盖当前候选或阶段；
   - `event.state_version > local_version + 1`（或连接断开后重连）：检测到事件缺口，自动触发只读 `GetSessionSnapshot` 全量对齐。
3. **诚实终态与只读恢复边界**：
   - 页面重开与快照同步**严格只读**，绝不触发重新派工、重跑或自动提交审批；审批提交仍由后端校验当前候选 SHA、规约版本与待办 ID。
   - **执行器退出/Agent 自报完成 ≠ 验收通过**：生命周期事件中的 `exited` 仅代表进程/轮次结束，绝不直接改写 A1 验收结果或汇流闸门资格。

---

## 3. DFS 系列协同（`dfs-flow` × `dfs-cli`）与扩展预留

`dfs-flow` 与 `dfs-cli`（当前本机实测 `dfs-cli 5.1.0-dev+1b9d797`）同属 DFS 工具系列，坚持**职责互补、零硬耦合依赖、语义互通**：

### 3.1 清晰分工
| 维度 | `dfs-cli`（仓库级确定性验证与本地门禁） | `dfs-flow`（多 Agent 工作台与候选交付编排） |
|---|---|---|
| 核心职责 | 测试入口探测（`inspect`）、影响选测与缓存（`run`）、静态卫生/防泄露审计（`check --mode ci\|pre-commit`）、本地树哈希回执（`receipt`） | `Project -> Session -> Tributaries`、隔离 Worktree、版本化崩溃检查点（#14）、权威快照（#17）、独立检出逐条验收（#10）、人工汇流闸门 |
| 明确边界 | 不管理多 Agent 会话、崩溃恢复或交互审批 | 不重造多语言选测引擎、静态防泄露扫描器或 Stop Hook；不把 `dfs-cli` 引入 Go `go.mod` 依赖 |

### 3.2 具体配合接口与红线
1. **探测器插槽复用（可选增强，零硬依赖）**：经既有 `RepoDetector` 插槽（[detector.go](../../internal/app/detector.go)）新增轻量 `DFSCLIDetector`——仅当目标仓库存在 `.dfs.toml` 且本机 `PATH` 存在 `dfs-cli`（经 `proc.CachedLookPath`）时，推荐 `["dfs-cli", "run"]` 与 `["dfs-cli", "check", "--mode", "ci"]` 作为候选验收命令；无 `dfs-cli` 的普通仓库行为 100% 不变。
2. **回执边界红线（防假绿）**：`dfs-cli` 的本地 `<git-dir>/dfs-state.json` 或 `dfs-cli receipt` 在 Flow 中仅作**只读观测参考**，**绝不替代 Flow 对指定候选 SHA 的独立检出验收（#10）**。当 `dfs-cli run` 作为一条显式 `command` 验收条件运行在 Flow 独立 detached checkout 中时，其 `dfs-state.json` 落在 `.git/worktrees/<name>/` 下（工作树外），不影响 `workspace.Session.CheckClean`；但验收命令不得在检出工作树内产生未忽略残留文件。
3. **CLI 只读脚本互通**：扩展 `dfs-flow wb` 只读子命令（`wb snapshot`、`wb checkpoint`，保持 Envelope v1 `--json` 与非交互退出码），供 `dfs-cli`、自动化脚本或未来外部宿主只读查询权威状态与待办，零 UI 依赖。

### 3.3 前向扩展插槽（仅预留清晰字段/接口，首版不提前实现）
| 预留接缝 | 落点 | 服务目标 |
|---|---|---|
| `PolicyVersion string` + `GuardState string` | `AttemptCheckpoint` / `PendingAction` / `TributarySnapshot` | Wave 2B（`#18` 严格权限守卫失效暂停、撤权不可复活） |
| `HandoffSummary` 投影接口 + `HandoffID` 去重键 | `internal/workflow/checkpoint.go` | `#14` 后续增量（跨 Agent 轻量可移植交接信封：预览 → 确认 → 去重） |
| `LifecycleEvent.Phase` / `ElapsedMs` / `Usage`（可空指针） | `internal/workflow/snapshot.go` + `internal/executor/lifecycle.go` | Wave 3 `C3 (#12)` 启动/首输出耗时拆分 与 `#26`（Agent 就绪诊断） |
| 传输无关的 `SessionSnapshot` + `StateDeltaEvent` | `internal/workflow/snapshot.go` + `internal/app/snapshot.go` | Wave 4 `D1 (#19 MyGo)` 与 `D2 (#20 Android 伴侣)` 直接复用同一状态契约 |
| `ExternalRefs map[string]string`（可选观测元数据） | `AttemptCheckpoint` / `TributarySnapshot` | 与 `dfs-cli receipt` / 外部诊断关联而不耦合其内部 schema |

---

## 4. Architecture, OSS Reuse & Data Models

严格遵守 [docs/architecture.md](../architecture.md) 五层单向依赖 DAG 与反上帝文件预算（Go `<= 450` 行、TSX `<= 350` 行），绝不向监控清单文件（`tributary_exec.go` 746 行、`session.go` 717 行、`acceptance.go` 669 行、`CoordinatorChat.tsx` 654 行、`App.tsx` 464 行）堆叠新子系统逻辑。

### 4.1 开源复用前置核查表（Tier A，`2026-12-25` 实测）

| 子问题 | 候选与版本 | 许可证 | 依赖与核查结果 | 决策 |
|---|---|---|---|---|
| 跨进程崩溃自动释放文件锁 | `github.com/gofrs/flock@v0.13.2` | BSD-3-Clause | `go list -m -json` 实查：`go 1.26.0`，仅复用仓内已有的 `golang.org/x/sys`，**0 新增传递依赖**；Windows `LockFileEx` / Unix `flock` 崩溃即由内核回收，根治现有 [acceptance_lock.go](../../internal/app/acceptance_lock.go) 15 分钟陈旧锁痛点 | **批准，于 `dfs-exec` 阶段引入 `go.mod`**（本 SPEC 阶段不改 `go.mod`） |
| Git 归属 Trailer 写入与解析 | 本机原生 Git（实测 `2.56.0`） | — | `git log -1 --format=%(trailers:key=DFS-Attempt-ID,valueonly)` 原生支持，经 `internal/proc` 调用 | **直接复用，0 新依赖**（不引 `go-git`） |
| 权威快照、单调版本与事件总线 | Go 标准库 + 既有 Wails v3 (`@wailsio/runtime@3.0.0`) | — | 借鉴 AG-UI 快照+增量重同步与 harness9 归一化事实语义 | **直接复用，0 新依赖**（不引 AG-UI / harness9 SDK） |
| 版本化持久化与原子落盘 | 既有 [fsutil.go](../../internal/app/fsutil.go) + `internal/evidence` | — | 可读 JSON + 原子 rename 重试，无需 SQLite / Protobuf | **直接复用，0 新依赖** |

### 4.2 五层模块与增量文件规划

| 分层 | 新增 / 轻量调整文件 | 核心职责 | 软行数目标 |
|---|---|---|---|
| **L0 `internal/workflow`** | `checkpoint.go`（新增） | `CheckpointSchemaVersion = 1`、`AttemptStatus`、`RecoveryDisposition`、`AttemptCheckpoint`、`ApprovalBinding`、`RecoveryObservation` 与纯校验函数（零 I/O） | `<= 220` |
| **L0 `internal/workflow`** | `snapshot.go`（新增） | `SnapshotSchemaVersion = 1`、`LifecycleEventKind`、`LifecycleEvent`、`UsageSummary`（指针可空表未知）、`PendingAction`、`TributarySnapshot`、`SessionSnapshot`、`StateDeltaEvent` 与纯版本比较/去重规则 | `<= 240` |
| **L1 `internal/workspace`** | `ownership.go`（新增）；`types.go` / `git.go`（窄增补） | `Session.BranchRef()` 暴露真实分支名（修复 `dfs-flow/` 与 `refs/heads/dfs/wb-` 漂移）；`Commit` 支持可选确定性 trailer；只读 `InspectWorktreeOwnership(...)` 核对路径、分支、洁净度、祖先关系与 `DFS-Attempt-ID` trailer | `<= 220` |
| **L1 `internal/evidence`** | `checkpoint_store.go`（新增）+ `testdata/checkpoints/v1/` | `checkpoint.json` 读写与版本守卫（`SupportedMin=1, SupportedMax=1`，遇 `>1` 返回 `ErrUnsupportedSchemaVersion` 且零写入）；不破坏现有 `acceptance_store.go` | `<= 260` |
| **L1 `internal/executor`** | `lifecycle.go`（新增）；`session_runtime.go` / `acp.go` / `codex.go` / `claude.go`（窄挂接） | 将 ACP/Codex/Claude 可观察事实归一化为 `workflow.LifecycleEvent`（`started` / `tool_start` / `tool_end` / `exited` / `failed` / `cancelled` + 可选 `Usage`，缺失一律为 `nil`，绝不从文本臆测） | `<= 180` |
| **L2 `internal/app`** | `file_lock.go`（新增，重构 `acceptance_lock.go`） | 基于 `gofrs/flock` 的统一进程内+跨进程互斥（供检查点/恢复与 A1 验收共用），彻底移除 15 分钟硬编码陈旧锁 | `<= 120` |
| **L2 `internal/app`** | `checkpoint.go`（新增）；`tributary.go` / `session.go` / `tributary_exec.go`（仅窄委托与版本校验） | 派发前落盘检查点、只读 `ReconcileTributaryAttempt`、幂等自动认领转独立 Verifier、显式人工恢复动作（`ClaimRecoveredCandidate` / `AbandonUnconfirmedAttempt`）、`loadTributaryRecord` / `loadSessionRecord` 严拒未知未来 `schema_version`、`WorktreeBranch` 对齐真实 `BranchRef()` | `<= 340` |
| **L2 `internal/app`** | `snapshot.go`（新增） | 权威 `SessionSnapshot` / `TributarySnapshot` 投影、单调 `StateVersion` 管理、有界内存事件订阅与广播（`SubscribeStateEvents`）、旧尝试迟到事件过滤、待办动作统一投影 | `<= 340` |
| **L2 `internal/app`** | `detector_dfs.go`（新增） | 可选 `DFSCLIDetector`（命中 `.dfs.toml` 且 `dfs-cli` 可用时推荐验证命令） | `<= 90` |
| **L3 `cmd/dfs-flow` / `desktop/bridge`** | `cmd/dfs-flow/wb_snapshot.go`（新增）；`desktop/bridge/snapshot.go`（新增） | 只读 `wb snapshot` / `wb checkpoint`（Envelope v1 `--json`）；Wails 薄绑定（`GetSessionSnapshot`、`ReconcileTributary`、`ClaimRecoveredCandidate`、`AbandonUnconfirmedAttempt`）及带 `state_version` 的 `state:delta` 事件转发；前端视图断连/重载不中断后台进行中的步骤 | 各 `<= 180` |
| **L4 `desktop/frontend/src`** | `hooks/useAuthoritativeSnapshot.ts`（新增）；`components/RecoveryActionBanner.tsx`（新增） | 快照优先水合、`state_version` 去重与缺口自动重拉、旧尝试事件过滤、只读恢复保证；渐进式展示 `needs_confirmation` / `incompatible_schema` 与务实恢复按钮，清晰区分「执行器退出」与「验收通过」 | 各 `<= 240` |

### 4.3 核心持久化契约与升级/回滚兼容性（#14）

- **磁盘布局**（位于 `<sessionsDir>/<sessionID>/tributaries/<tribID>/`）：
  - `tributary.json`（`schema_version = 1`，兼容既有无版本号旧档按 `1` 读，**新增严格拒绝 `> 1`**，不修改未知文件）。
  - `checkpoint.json`（`schema_version = 1`，独立于应用版本）：
    ```json
    {
      "schema_version": 1,
      "tributary_id": "trib-xxxx",
      "session_id": "sess-xxxx",
      "attempt_id": "att-0001-a1b2c3",
      "attempt_seq": 1,
      "worktree_path": "...",
      "branch_ref": "refs/heads/dfs/wb-sess-xxxx-trib-xxxx",
      "start_sha": "<40-hex>",
      "candidate_sha": "",
      "candidate_source": "",
      "status": "running",
      "policy_version": "default-v1",
      "guard_state": "standard",
      "approval_bindings": [],
      "external_refs": {},
      "started_at": "2026-12-25T00:00:00Z",
      "updated_at": "2026-12-25T00:00:00Z"
    }
    ```
  - `locks/tributary.flock`：由 `gofrs/flock` 管理的跨进程互斥文件（进程异常退出即由内核释放）。
- **升级与回滚兼容原则（借鉴 OpenAI Agents SDK v0.29.0 语义）**：
  1. 格式 `schema_version` 独立于应用版本；任何影响恢复语义的字段变化必须升级 `schema_version`。
  2. 先上线读取方支持新格式，再允许写入方输出新格式；回滚期间保留对支持版本的只读兼容，绝不静默丢弃 `attempt_id`、`candidate_sha` 或 `approval_bindings`。
  3. 遇到未知未来版本时，明确返回 `incompatible_schema`（带磁盘版本与支持范围），保持原文件和 Worktree 零改动，严禁静默降级、覆盖或重派。
  4. CI 固化由真实代码生成的 `v1` 历史检查点与支流样本（`testdata/`），禁止靠手工拼改假版本号冒充历史样本。

### 4.4 权威快照与生命周期事件契约（#17）

- **`SessionSnapshot`**（传输无关）：
  - `SchemaVersion int`、`SessionID string`、`StateVersion uint64`（会话内单调递增，跨重启由持久化 `last_state_version` 续接或至少从 `>= 1` 单调递增）、`GeneratedAt time.Time`
  - `MainPhase LifecyclePhase`、`Tributaries []TributarySnapshot`、`PendingActions []PendingAction`
- **`TributarySnapshot`**：
  - `TributaryID`、`Title`、`WorkerProfile`、`Phase`（`idle` | `running` | `verifying` | `awaiting_manual` | `needs_confirmation` | `ready_to_absorb` | `absorbed` | `failed` | `cancelled`）
  - `AttemptID`、`AttemptSeq`、`StartSHA`、`CandidateSHA`、`Recovery *RecoveryObservation`、`Acceptance *AcceptanceSummary`
  - `ExecutorExited bool`、`ExecutorOutcome string`（`""` | `exited` | `failed` | `cancelled`，与 `Acceptance.AllRequiredPassed` 彻底分离）
  - `LastLifecycle *LifecycleEvent`（含可选 `*UsageSummary`，`nil` 表示未知）
- **`PendingAction`**：
  - `ActionID`、`Kind`（`manual_criterion` | `confirm_recovery` | `absorb_tributary` | `branch_proposal`）
  - `TributaryID`、`AttemptID`、`CandidateSHA`、`SpecVersion`、`CriterionID`、`PolicyVersion`、`Title`、`Reason`
  - 任何候选/规约/恢复状态变化后，由后端实时重算 `PendingActions`，旧待办自动消失且后端二次校验拒收过期动作。
- **`StateDeltaEvent`**：
  - `SessionID`、`StateVersion uint64`、`Kind`（`snapshot_replaced` | `tributary_changed` | `lifecycle` | `pending_changed`）、`TributaryID`、`AttemptID`、`CandidateSHA`、`Lifecycle *LifecycleEvent`、`Tributary *TributarySnapshot`、`PendingActions []PendingAction`、`Timestamp`

---

## 5. Edge Cases, Resilience & Pre-Checks

### 5.1 关键边界场景映射（覆盖 #14 与 #17 全部验收项）
1. **Builder 已提交但 Flow 记账前中断（带 trailer）**：重启只读核对后自动认领候选、补齐 `checkpoint.json` 与 `tributary.json`，**不重跑 Builder**，直接走 A1 独立检出验收。
2. **工作区未提交改动 / Builder 无 trailer 自提交 / 分支错位**：停在 `needs_confirmation`，列出观测到的 `HEAD`、分支、脏文件与下一步动作；不清理修改、不重置、不自动重派、不给成功结论。
3. **重复恢复幂等性**：连续多次触发 `ReconcileTributaryAttempt` 不会重复登记同一候选、不会重复生成汇流卡或重复启动验收。
4. **未知未来 `schema_version` 或损坏 JSON**：保留原文件字节与 Worktree 零改动，返回明确原因并停在待确认，不静默降级或重派。
5. **跨重启审批持久化与失效**：有效 `(attempt_id, candidate_sha, spec_version, policy_version)` 审批恢复后保留、不重复询问；新候选或升规约后旧审批失效。
6. **桌面断开/重开期间后台推进至人工审批**：重开后立即看到正确 `CandidateSHA` 与 `PendingAction`；Builder 全程仅启动一次；审批绝不自动提交。
7. **重复、过期、乱序、漏事件与旧尝试迟到事件**：单调 `state_version` 丢弃重复/过期事件，缺口自动只读重拉快照；旧 `attempt_id` 迟到事件被忽略，旧候选与已撤销待办永不复活。
8. **执行器正常退出但验收失败 / 取消 / 执行失败 / CLI 无工具与用量事件**：明确呈现真实阶段与失败原因，绝不把 `exited` 显示为验收通过；缺少工具/用量事件时明确显示“未知/无数据”，绝不臆测。

### 5.2 四类已知缺陷前置核查（MUST）
1. **错误分类宽度**：
   - **永久错误（`Retryable = false`）**：`incompatible_schema`、`corrupt_record`、非法 `AttemptID`/`SHA`、路径逃逸、旧审批/过期 `PendingAction`（`stale_gate`）。
   - **可重试故障（`Retryable = true`）**：文件锁争用忙、瞬态 Git 子进程超时、网络/事件断连。
   - 所有错误均在日志（`diaglog.go`）与 UI 中保留结构化 `Code` + 根因 `Detail`，严禁只吞状态码。
2. **取消上下文清理**：
   - 当 Builder 执行、独立验收或恢复写入遇 `ctx` 取消/中断时，最终检查点状态写入（`cancelled`）、独立 detached checkout 清理与 `gofrs/flock` 释放一律使用 `context.WithoutCancel(ctx)` + 有界超时（如 10s），绝不将已取消 `ctx` 传给收尾落盘。
3. **绝对进度语义**：
   - `TributarySnapshot` 的阶段、`Acceptance.Counts`、`PendingActions` 与 `RecoveryObservation` 每次均由当前权威状态完整投影派生，无增量计数累加，在重启、重连与无操作重复核对后始终绝对准确。
4. **单一真源（SSOT）**：
   - 版本边界与纯校验在 `internal/workflow`；磁盘读写/未知版本拦截在 `internal/evidence`；Git 归属事实在 `internal/workspace`；生命周期归一化在 `internal/executor`；恢复状态机/快照版本号/待办投影在 `internal/app`。L3（CLI/Bridge）与 L4（React UI）只做透传与渲染，不另写判定规则。

### 5.3 六点模块化前置核查（[docs/architecture.md §6](../architecture.md#6-adr--spec-立项前置六点模块化核查表)）
- [x] **DAG 与叶子正交**：全部新增文件严格遵守 L0–L4 单向依赖，L1 叶子包零反向依赖 `internal/app`，`internal/workflow` 零 I/O，唯一 `os/exec` 出口仍在 `internal/proc`。
- [x] **反上帝文件预算**：核心新逻辑拆入 `checkpoint.go` / `snapshot.go` / `ownership.go` / `lifecycle.go` / `file_lock.go` / `useAuthoritativeSnapshot.ts` / `RecoveryActionBanner.tsx`，均低于软上限；监控清单文件仅增窄委托。
- [x] **扩展插槽复用**：`DFSCLIDetector` 走既有 `RepoDetector` 插槽；事件联动复用既有 `LifecycleHook` / Wails 事件机制。
- [x] **业务逻辑解耦**：恢复裁决、审批校验与快照投影全部收口在 L0–L2，CLI 与前端零重复规则。
- [x] **渐进式披露**：常态支流静默无噪；仅异常/待确认时出现紧凑横幅，点击展开现场明细与操作按钮；验收与生命周期详情继续沿用 L0 → L1 → L2。
- [x] **开源复用前置门禁**：已完成 Tier A 实查，仅引入 0 传递依赖的 `github.com/gofrs/flock@v0.13.2`（`dfs-exec` 阶段入 `go.mod`）。

---

## 6. Test Strategy & Verification Plan

所有核心测试均基于**确定性临时 Git 仓库与可控假执行器**，零真实模型调用与外部网络依赖：
- **L0/L1 单元测试**：
  - `internal/workflow/checkpoint_test.go`、`internal/workflow/snapshot_test.go`：校验规则、版本单调比较、旧尝试过滤、缺失 `Usage` 保持未知。
  - `internal/workspace/ownership_test.go`：真实临时 Git 仓库验证 `BranchRef()`、`DFS-Attempt-ID` trailer 读写、干净归属匹配、无 trailer 自提交、脏工作树、detached HEAD 与非祖先历史。
  - `internal/evidence/checkpoint_store_test.go`：加载真实生成的 `v1` 历史 fixture（往返不丢尝试/候选/审批字段）、拒绝 `v99` 未来版本且文件字节未改、损坏 JSON 安全报错。
  - `internal/executor/lifecycle_test.go`：覆盖 ACP / Codex / Claude 适配器归一化事件（含正常退出、取消、执行失败、缺失工具/用量字段保持 `nil`）。
- **L2/L3 集成与契约测试**：
  - `internal/app/checkpoint_test.go`：模拟「已提交但未记候选崩溃 → 自动恢复并走独立 Verifier，Builder 不重跑」「脏区 / 无 trailer → `needs_confirmation` → 人工认领后仍走独立 Verifier」「重复核对幂等」「跨重启审批持久化与换 SHA/升规约失效」「`gofrs/flock` 崩溃释放」。
  - `internal/app/snapshot_test.go` + `desktop/bridge/snapshot_test.go`：模拟「Builder 运行中前端断开 → 后台推进到人工审批 → 重开只读恢复，Builder 仅启一次、审批未自动提交」「重复/过期/缺口/旧尝试迟到事件自愈」「正常退出但验收失败绝不假通过」。
  - `internal/app/detector_dfs_test.go`：验证 `.dfs.toml` + `dfs-cli` 探测与回执不替代独立验收。
  - `cmd/dfs-flow/wb_test.go`：覆盖 `wb snapshot --json` / `wb checkpoint --json` 合法 Envelope v1 只读输出。
- **L4 前端验证**：
  - `useAuthoritativeSnapshot` 单元测试（去重、乱序、缺口重拉、旧尝试丢弃、只读恢复）+ `tsc --noEmit` + `vite build` + `internal/frontend_css_test.go`。
- **端到端验收命令**：
  - `go test ./...`
  - `dfs-cli run ./desktop/bridge`
  - `pnpm -C desktop/frontend exec tsc --noEmit && pnpm -C desktop/frontend run build`
  - `dfs-cli run`（取得全量 Stop 回执）
  - 合成套件全绿后，补跑 1 条小型真实本地仓库闭环验证（含中断恢复与重开状态同步），不自动合并。

---

## 7. Fog of War & Explicit Non-Goals

### Fog of War（后续增量或独立波次）
- **`#14` Phase 2（跨 Agent 可移植交接信封）**：待本 SPEC 恢复核心通过后，基于同一 `checkpoint.json` 与 `HandoffSummary` 插槽增量实现「离线只读预览 → 显式确认接续 → 按作用域去重」，不混入全量聊天。
- **Wave 2B（`FLOW-B2 / #18` 严格权限守卫与 Reviewer 只读）**：另立独立 SPEC 与并行 Worktree，直接对接本 SPEC 预留的 `PolicyVersion` / `GuardState` 插槽实现守卫失效暂停与撤权不可复活。
- **`#26`（Ekko Studio Agent 就绪可见化）与 Wave 3（`C1`/`C2`/`C3`/`C4`）**：在 Wave 2A 稳定后按实测证据推进。

### Explicit Non-Goals
- 不拆分常驻后台 Daemon、不新增 HTTP/WebSocket 远程传输层或公网中继。
- 不引入 AG-UI SDK、harness9 SDK、LangGraph、jillclimb 运行时、AgentMemory 服务、向量数据库或 `go-git`。
- 不将 `dfs-cli` 引入根 `go.mod`，不用 `dfs-cli receipt` 替代 Flow 独立检出验收。
- 不做密码学签名/哈希链式仪式化检查点，不把外部进程内存快照纳入范围。
- 本 SPEC 阶段不修改任何生产代码与 `go.mod`。

---

## Self-Review Checklist

- [x] Zero `TODO` / `TBD` placeholders
- [x] Ladder of Reuse & OSS Reuse Gate verified (`gofrs/flock@v0.13.2` Tier A verified, 0 transitive deps; native Git trailers; stdlib + Wails v3)
- [x] Four Known Defect Classes explicitly addressed
- [x] Six-Point Modularity Charter (`docs/architecture.md`) obeyed
- [x] DFS series (`dfs-flow` × `dfs-cli`) integration boundary and forward extensibility slots locked
- [x] All `#14` (core + version compat + persisted approvals) & `#17` (snapshot + lifecycle events) acceptance requirements mapped to deterministic tests
