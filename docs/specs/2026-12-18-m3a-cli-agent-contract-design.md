# 设计规格：M3a Agent 调用闭环、统一应用协议与残留锁安全恢复

**Date**: 2026-12-18 | **Status**: APPROVED | **Target Path**: `docs/specs/2026-12-18-m3a-cli-agent-contract-design.md` | **ADR**: [ADR 0005](../adr/0005-cli-agent-contract-and-lock-recovery.md)

## 1. 问题陈述与用户价值

- **为什么要做**：M2 已落地 `internal/app`、`wb` 基础命令与 Wails 实验桌面壳，但日常通过 Agent 或终端操作 `dfs-flow` 时仍存在四处明显断层：
  1. `wb ... --json` 在错误路径退回纯文本 `stderr` 且丢失 `step` 失败后的最新快照，Agent 无法稳定做自动化判断；
  2. CLI 缺少读取仓库信息（`repo`）、证据/诊断日志（`logs`）和候选提交变更（`diff`）的入口，复核与排障必须手动翻目录找工作树与日志文件；
  3. 进程崩溃或强杀后残留的 `run.lock` 无法判断死活、也无安全解锁命令，只能手工删文件；
  4. CLI JSON 与 `desktop/bridge` 响应结构分叉，若现在不统一协议与扩展边界，后续推进 M3b（断点恢复）、M3c（多文件/通用验收/并行运行）与桌面 UX 重构时将产生大面积返工。
- **目标用户与场景**：
  - **调用方 A（外部编排 Agent）**：通过 `dfs-flow wb <cmd> --json` 稳定驱动“探仓 → 建任务 → 人工/脚本确认 → 执行单轮 → 读取 diff 与日志 → 确认交付或带反馈退回 → 死锁恢复”。
  - **调用方 B（单人开发者终端）**：无需翻找工作树或拼 `git` 命令，即可用 `wb inspect / diff / logs / unlock` 快速核对证据与定位故障。
  - **未来调用方 C（桌面前端 UX 重构）**：直接消费 `internal/app` 同一套响应结构、动作能力位与错误建议枚举，不重复实现规则。
- **不做的代价**：在缺少日志/diff 可观测性与结构化错误前直接攻坚 M3b 断点恢复或重写桌面 UI，排查成本高且契约极易返工。

## 2. 用户旅程与核心交互流

### 2.1 主路径（Agent / 终端 ≤ 3 步触达核心价值）

1. **探仓与建单**：调用 `wb repo --repo <REPO> --json` 获取 `head_sha`、`clean` 与可编辑文件 → 调用 `wb init ... --json` 初始化运行目录并取得 `spec_sha256` 与 `actions`。
2. **确认并执行**：人工或授权流程确认摘要后调用 `wb confirm --dir <DIR> --confirm <SHA256> --json` → 调用 `wb step --dir <DIR> --json` 执行单轮 Builder + 独立 Verifier（支持 `Ctrl+C` / `SIGTERM` 优雅取消并仍输出 JSON 封套）。
3. **核对证据并裁决**：
   - 调用 `wb diff --dir <DIR> [--attempt N] [--against base|prev] [--stat-only] --json` 查看候选提交相对基准（或上一轮）的变更摘要与受限补丁；
   - 调用 `wb logs --dir <DIR> --attempt N --stream stdout|stderr|diagnostic [--offset B | --tail B] [--limit B] --json` 分块读取测试输出或执行器诊断日志；
   - 依据 `actions` 与证据，调用 `wb deliver --dir <DIR> --candidate <SHA> --json` 确认交付，或调用 `wb return --dir <DIR> --candidate <SHA> --reason "..." [--stop] --json` 退回。

### 2.2 异常与锁恢复路径

- **遇到 `run_locked`**：
  - 响应 `error.code == "run_locked"`；当 `internal/app` 探测该锁已失活时，`error.suggested_action == "unlock_stale"`，且 `wb inspect --dir <DIR> --json` 显示 `lock.status == "stale"`、`actions.can_unlock_stale == true`。
  - 调用 `wb unlock --dir <DIR> --json` 安全清理该失活锁并记录至 `lock-audit.local.log`。
  - 若 `lock.status == "active"` 或 `"unknown"`（活锁或跨主机锁），`wb unlock` 默认返回 `AppError{Code: "lock_active", SuggestedAction: "refresh"}` 并拒绝删除；仅当操作者明确核实后执行 `wb unlock --dir <DIR> --force --reason "<原因>" --json` 才强制清理。
- **遇到执行故障或验收阻断**：
  - `wb step --json` 仍向 `stdout` 输出合法封套：`ok: false`、`data` 为落盘后的最新 `RunView`、`error` 含根因 `code`、`detail`、`log_path` 与 `suggested_action`（如 `"inspect_logs"`），进程退出码为 `1`。

## 3. 架构与数据模型

### 3.1 统一响应协议（Protocol v1）

所有新增与既有 `wb <subcommand> --json` 统一通过 `internal/app.Envelope[T]` 序列化输出到 `stdout`：

```go
const ProtocolVersion = 1

type SuggestedAction string

const (
	ActionNone        SuggestedAction = "none"
	ActionRefresh     SuggestedAction = "refresh"
	ActionConfirmTask SuggestedAction = "confirm_task"
	ActionExecuteStep SuggestedAction = "execute_step"
	ActionReviewGate  SuggestedAction = "review_gate"
	ActionInspectDiff SuggestedAction = "inspect_diff"
	ActionInspectLogs SuggestedAction = "inspect_logs"
	ActionUnlockStale SuggestedAction = "unlock_stale"
	ActionFixInput    SuggestedAction = "fix_input"
)

type Envelope[T any] struct {
	ProtocolVersion int       `json:"protocol_version"`
	OK              bool      `json:"ok"`
	Command         string    `json:"command"`
	Data            *T        `json:"data,omitempty"`
	Error           *AppError `json:"error,omitempty"`
}
```

- **错误对象扩展（向后兼容增量字段）**：
  - `AppError` 新增 `SuggestedAction SuggestedAction`（JSON 字段 `suggested_action,omitempty`）。
  - 所有错误码（`input`、`git`、`executor`、`timeout`、`process`、`build_error`、`incomplete`、`evidence`、`drift`、`attempt_limit`、`user_returned`、`cancelled`、`run_locked`、`lock_active`、`stale_candidate`、`stale_gate`）在 `internal/app` 中通过单一映射表赋默认值，调用点可按上下文覆盖（例如 `run_locked` 且锁为 `stale` 时为 `unlock_stale`，为 `active` 时为 `refresh`）。
- **退出码与输出流规则**：
  - `--json` 模式：`stdout` 始终且仅输出**一个**合法 JSON `Envelope`（无论成功或失败）；`stderr` 不混入重复错误文本，避免调用方拼接解析出错；`ok == true` 退出 `0`，`ok == false` 退出 `1`。
  - 人类文本模式（不带 `--json`）：成功写 `stdout`（中文可读摘要），失败写 `stderr` 并退出 `1`。
  - 兼容保留：顶层 `dfs-flow status [--json] <RUN_PATH>` 保持 M1/M2 原有输出格式不破坏既有脚本；统一协议读入口为 `dfs-flow wb inspect --dir <RUN_PATH> [--json]`。

### 3.2 `internal/app` 新增与扩展契约

在保持 `internal/app.Service` 无进程级全局可变状态、零第三方依赖的前提下，扩展如下公开契约：

```go
type LockStatus string

const (
	LockUnlocked LockStatus = "unlocked"
	LockActive   LockStatus = "active"
	LockStale    LockStatus = "stale"
	LockUnknown  LockStatus = "unknown"
)

type LockInfo struct {
	Held      bool       `json:"held"`
	Status    LockStatus `json:"status"`
	PID       int        `json:"pid,omitempty"`
	Host      string     `json:"host,omitempty"`
	LockID    string     `json:"lock_id,omitempty"`
	Source    string     `json:"source,omitempty"`
	Operation string     `json:"operation,omitempty"`
	StartedAt time.Time  `json:"started_at,omitzero"`
}

type ActionState struct {
	CanConfirmTask     bool `json:"can_confirm_task"`
	CanReturnTask      bool `json:"can_return_task"`
	CanExecuteStep     bool `json:"can_execute_step"`
	CanConfirmDelivery bool `json:"can_confirm_delivery"`
	CanReturnCandidate bool `json:"can_return_candidate"`
	CanUnlockStale     bool `json:"can_unlock_stale"`
}

type LogRequest struct {
	RunDir  string `json:"run_dir"`
	Attempt int    `json:"attempt"`          // 0 表示最新一轮
	Stream  string `json:"stream"`           // stdout | stderr | diagnostic
	Offset  int64  `json:"offset,omitempty"` // 与 TailBytes 互斥
	Tail    int64  `json:"tail,omitempty"`   // 读取末尾 N 字节（<= MaxLogChunkBytes）
	Limit   int64  `json:"limit,omitempty"`  // 单次读取上限（默认且最大 64 KiB）
}

type DiffRequest struct {
	RunDir    string `json:"run_dir"`
	Attempt   int    `json:"attempt,omitempty"`   // 与 Candidate 互斥，均空默认最新候选
	Candidate string `json:"candidate,omitempty"` // 40 位提交 SHA，须存在于 run.Attempts
	Against   string `json:"against,omitempty"`   // base（默认）| prev
	Path      string `json:"path,omitempty"`      // 可选单路径过滤，面向 M3c 多文件预留
	StatOnly  bool   `json:"stat_only,omitempty"`
	MaxBytes  int64  `json:"max_bytes,omitempty"` // 默认 64 KiB，最大 256 KiB
}

type DiffFileStat struct {
	Path       string `json:"path"`
	Status     string `json:"status"` // M | A | D | R | ...
	Additions  int    `json:"additions"`
	Deletions  int    `json:"deletions"`
	Binary     bool   `json:"binary,omitempty"`
}

type DiffView struct {
	RunDir     string         `json:"run_dir"`
	Attempt    int            `json:"attempt"`
	Against    string         `json:"against"`
	FromSHA    string         `json:"from_sha"`
	ToSHA      string         `json:"to_sha"`
	Files      []DiffFileStat `json:"files"`
	Patch      string         `json:"patch,omitempty"`
	Truncated  bool           `json:"truncated"`
	TotalBytes int64          `json:"total_bytes"`
}

type UnlockRequest struct {
	RunDir string `json:"run_dir"`
	Force  bool   `json:"force,omitempty"`
	Reason string `json:"reason,omitempty"`
	Source string `json:"source,omitempty"`
}

type UnlockResult struct {
	RunDir      string   `json:"run_dir"`
	Unlocked    bool     `json:"unlocked"`
	Forced      bool     `json:"forced"`
	Previous    LockInfo `json:"previous"`
	AuditLog    string   `json:"audit_log,omitempty"`
	CurrentView RunView  `json:"view"`
}
```

新增/演进的 `Service` 方法签名：
- `func (s *Service) ReadLog(req LogRequest) (LogChunk, error)`（保留既有 `ReadEvidenceLog` 作为转发包装，不破坏已有调用方与测试）
- `func (s *Service) ReadCandidateDiff(ctx context.Context, req DiffRequest) (DiffView, error)`
- `func (s *Service) Unlock(ctx context.Context, req UnlockRequest) (UnlockResult, error)`

### 3.3 CLI `wb` 子命令矩阵（完整闭环）

| 子命令 | 作用 | 关键参数 | 返回 `Envelope.Data` |
| --- | --- | --- | --- |
| `wb repo` | 只读探测本地 Git 仓库 | `--repo REPO [--json]` | `RepoInfo` |
| `wb init` | 初始化 v3 运行目录 | `--repo ... --out ... (--spec ... \| 表单参数) [--builder] [--json]` | `RunView` |
| `wb inspect` | 完整只读核验、动作位与锁存活状态 | `--dir RUN_PATH [--json]` | `RunView` |
| `wb confirm` | 核对 SHA-256 确认任务 | `--dir DIR --confirm SHA256 [--run] [--json]` | `RunView` |
| `wb step` | 执行单轮受控 Builder + Verifier（支持信号取消） | `--dir DIR [--builder] [--json]` | `RunView` |
| `wb diff` | 只读查看候选提交相对 `base` 或 `prev` 的变更 | `--dir DIR [--attempt N \| --candidate SHA] [--against base\|prev] [--path P] [--stat-only] [--max-bytes N] [--json]` | `DiffView` |
| `wb logs` | 分块/尾部读取证据或诊断日志 | `--dir DIR [--attempt N] --stream stdout\|stderr\|diagnostic [--offset B \| --tail B] [--limit B] [--json]` | `LogChunk` |
| `wb deliver` | 绑定候选 SHA 确认交付 | `--dir DIR --candidate SHA [--json]` | `RunView` |
| `wb return` | 退回任务或候选并记录修改原因 | `--dir DIR --reason "..." [--candidate SHA] [--stop] [--json]` | `RunView` |
| `wb unlock` | 安全清理失活残留锁（活锁需显式 `--force --reason`） | `--dir DIR [--force --reason "..."] [--json]` | `UnlockResult` |

### 3.4 锁文件与本地审计持久化

- `run.lock`（兼容旧版，新增 `host` 与 `lock_id`）：
  ```json
  {
    "pid": 12345,
    "host": "WORKSTATION",
    "lock_id": "<16字节随机十六进制>",
    "source": "cli",
    "operation": "execute_step",
    "started_at": "2026-12-18T03:30:00Z"
  }
  ```
- `lock-audit.local.log`：仅在 `Unlock` 实际移除锁文件时追加一行 JSON（`timestamp`、`source`、`forced`、`reason`、`previous_lock`），属于本机运行日志，不纳入 `run.json` 可移植证据重放。

### 3.5 `desktop/bridge` 与前向扩展预留

- **桌面桥接对齐**：`desktop/bridge` 同步接入 `ReadLog`（支持 `diagnostic`）、`ReadCandidateDiff`、`Unlock` 与扩展后的 `LockInfo` / `AppError.SuggestedAction` / `ActionState.CanUnlockStale`，响应结构体直接复用 `internal/app` 类型并确保 `desktop/` 编译与桥接测试持续通过（本阶段不改 `desktop/frontend` 视觉设计）。
- **M3b（断点恢复与执行健壮性）预留**：
  - `Envelope` 的 `protocol_version: 1` 允许在 `RunView` / `ActionState` 中增量追加 `recovery` 与 `can_resume`，不破坏 M3a 客户端。
  - `wb logs --stream diagnostic` 与 `wb unlock` 为排查和恢复异常中断提供完整前置可观测性。
- **M3c（多文件 / 通用验收 / 多运行并行）预留**：
  - `DiffView.Files` 为多文件切片，`DiffRequest.Path` 支持按文件过滤，无需改协议即可承接多文件任务。
  - `LogRequest.Attempt` 按当前运行实际记录的轮次集合校验（不再硬编码 `1..2`），兼容未来可配轮次上限。
  - `internal/app.Service` 维持零进程级全局状态、全部操作以 `runDir` 作用域隔离，为 M3c 多工作树并行运行预留无阻架构。

## 4. 边界条件与韧性

- **传输与 I/O 边界**：
  - `ReadLog` 的 `Offset` 与 `Tail` 互斥；`Tail` 从 `max(0, total - tail)` 起读并仍受 `MaxLogChunkBytes`（64 KiB）限制；路径严格规范化，禁止通过 `..` 或符号链接逃逸运行目录；读取 `diagnostic` 时仅允许按当前轮次来源定位已登记的 `<source>-<attempt>.local.log` 普通文件。
  - `ReadCandidateDiff` 仅接受 `run.json` 中已登记的候选 SHA，所有 `git` 调用均经过 `checkGitEnv()` 并传入 `--no-ext-diff --no-textconv --no-color --` 防止选项注入；`MaxBytes` 限制在 `[1, 256 KiB]`（默认 64 KiB），超出时截断 UTF-8 安全边界并设 `Truncated = true`。
  - `wb repo` 与 `wb diff` 使用带超时上下文（如 30 秒）执行只读 Git 查询，避免挂起。
- **并发与锁竞态**：
  - `Unlock` 流程：先读取 `run.lock` 并解析 `LockInfo`（含实时 OS 存活探测）→ 校验是否允许解锁（`stale` 直接允许；`active`/`unknown` 必须 `Force == true && strings.TrimSpace(Reason) != ""`）→ 删除前再次核对磁盘 `run.lock` 的 `lock_id` 与原始字节未发生变化，若已变化说明另一进程已完成解锁并重新加锁，立即返回 `run_locked`（`Retryable: true`）而不误删新锁。
  - `acquireRunLock` 遇已有锁时复用同一 `inspectLockFile` 逻辑：若判为 `stale`，返回 `AppError{Code: "run_locked", Retryable: true, SuggestedAction: "unlock_stale"}`，引导调用方显式调用 `wb unlock`，**绝不自动静默抢锁**。
- **错误边界与四类已知缺陷防御**：
  1. **Error-classification width**：所有错误统一走 `AppError{Code, Message, Detail, LogPath, Retryable, SuggestedAction}`；`wb step` 失败/阻断时同时保留 `RunView` 与 `AppError`，绝不退化为裸退出码。
  2. **Cancelled-context teardown**：`wb step` 使用 `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)` 接入取消信号；`internal/app.Service.ExecuteStep` 使用 `context.WithoutCancel` + 5 秒超时落盘 `cancelled` 并解锁；CLI 捕获后仍输出完整 JSON 封套再退出。
  3. **Progress semantics**：`ProgressState`、`Actions` 与 `LockInfo.Status` 均由磁盘权威文件 + 实时 OS 探针现算，重载或跨进程调用结果绝对一致。
  4. **One rule, two implementations**：协议封套、错误建议映射、日志流权限边界、Diff 构建与锁存活判定仅在 `internal/app` 实现一次，CLI 与 `desktop/bridge` 只做参数解析与转发。

## 5. 验证与测试策略

- **单元测试与契约测试（根模块 `go test ./...`）**：
  - `internal/app`：
    - 注入可控进程存活探针，覆盖 `LockStatus` 四态（`unlocked`/`active`/`stale`/`unknown`）、旧格式 `run.lock` 向下兼容、`stale` 默认解锁、`active`/`unknown` 无 `--force` 拒绝、`--force --reason` 强解、`lock_id` 变化防误删、`lock-audit.local.log` 落盘且 `Inspect` 重放保持通过。
    - `ReadLog` 覆盖 `stdout` / `stderr` / `diagnostic`、`offset` 分块、`tail` 尾部读取、互斥参数报错、路径越界与符号链接拒绝。
    - `ReadCandidateDiff` 在真实临时 Git 仓库中覆盖第 1 轮 `base..A`、第 2 轮 `base..B` 与 `--against prev`（`A..B`）、`--stat-only`、`--path` 过滤、超过 `MaxBytes` 截断与未登记 SHA 拒绝。
    - `AppError.SuggestedAction` 映射表与 `step` 失败同时返回快照+错误验证。
  - `cmd/dfs-flow`：
    - 全部 `wb` 子命令（`repo`/`init`/`inspect`/`confirm`/`step`/`diff`/`logs`/`deliver`/`return`/`unlock`）的 `--json` 封套契约测试：覆盖成功、参数错误、`run_locked`（`unlock_stale` vs `refresh`）、`stale_candidate`、`step` 阻断/取消，确保 `stdout` 恒为单个合法 JSON、错误路径退出码非 0。
    - 回归验证 `status --json` 对 v1/v2/v3 记录向后兼容。
- **桌面桥接兼容性测试**：
  - `cd desktop && go test -count=1 ./...` 验证 `desktop/bridge` 与新 `internal/app` 契约完全同步、无编译或行为回归。
- **验证命令**：
  - 根模块与门禁：`go test -count=1 ./... && dfs-cli run`
  - 桌面桥接：`cd desktop && go test -count=1 ./...`

## 6. 未知风险与明确不做（Fog of War & Out of Scope）

- **Fog of War（留待实现/实测阶段核实）**：
  - Windows 下不同权限级别进程调用 `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` 时的精确错误码边界（如受保护系统进程返回 `ERROR_ACCESS_DENIED` vs 已退出进程返回 `ERROR_INVALID_PARAMETER`），需在实现时结合本机单测与实测锁定。
  - 源仓库路径在 `run.json` 落盘后若被移动或删除，`wb diff` 应返回明确 `git` 错误且不影响 `wb inspect` / `wb logs` 的只读审计能力，需在契约测试中验证。
- **Explicit Non-Goals（M3a 明确不做）**：
  - 不做崩溃断点续跑（留待 M3b）。
  - 不做跨平台子进程树强杀与执行器流式心跳重构（留待 M3b）。
  - 不放开单文件 `edit_path` 与纯 Go `go test` 验证限制，不做多运行并行调度器（留待 M3c）。
  - 不改 `desktop/frontend` 界面布局与交互样式（留待后续独立 UX 专项）。
  - 不改变 `schema_version = 3` 的 `run.json` 规范性重放格式，不自动合并代码，不修改外部 Agent 全局配置。

## Self-Review Checklist

- [x] 无任何 `TODO` / `TBD` 占位符
- [x] 已按 Ladder of Reuse 校核（全部基于 Go 标准库与现有 `internal/app` / `internal/trial`，根模块零新增第三方依赖）
- [x] 四类已知缺陷（错误分类宽度、取消上下文收尾、绝对进度语义、单规则单实现）均已给出具体约束与测试目标
- [x] 已为 M3b（断点恢复）、M3c（多文件/通用验收/并行运行）与未来桌面 UX 重构预留非破坏性协议与架构边界
- [x] 外部技术声明（Go 1.27.4 Windows `syscall.OpenProcess` / `syscall.GetExitCodeProcess`）已通过本地 `go doc` 实测核验（Tier A，2026-12-18）

## 实施修正（2026-12-18）

本小节按 ADR amendment 纪律只追加实现阶段的偏差事实，不改写上文章节原文。

- **§2.1 第 3 步 / §3.3 `wb return`**：`--candidate` 只在验收通过（`verify / review_delivery`）与失败复核（`build / review_rejection`）闸门可用；任务确认闸门（`intake / confirm_task`）只退回任务，显式传 `--candidate` 返回 `input` 错误而非静默忽略。
- **§3.3 `wb return`**：失败复核闸门退回候选必须带 `--stop`（工作流不接受无条件回退），验收通过闸门仍为可选。
- **§2.2 执行故障封套**：`data` 为解锁后重新只读 `Inspect` 的工作台 `RunView`；该兜底策略下沉在 `internal/app.Service.ExecuteStep`，CLI 与 `desktop/bridge` 不再各自补拍。非工作台记录（v1/v2）或不可读目录保持 `data` 缺省，避免跨版本泄漏。
- **`--json` 识别**：仅当 token 位于 flag 解析真正读取的位置才计为 JSON 意图；被 `--builder` 等需要取值的 flag 消费、或写在 `--` 终止符之后的 `--json` 按位置参数处理，错误输出保持纯文本。
