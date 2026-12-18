# Design Specification: 模块化架构骨架重构与历史路径收敛（M3-Arch）

**Date**: 2026-12-19 | **Status**: APPROVED | **Target Path**: `docs/specs/2026-12-19-modular-skeleton-refactor-design.md` | **ADR**: [ADR 0006](../adr/0006-modular-architecture-and-dependency-policy.md)

## 1. Problem Statement & User Value

- **Why build this**: 当前 `internal/trial` 将 Git 工作树、Diff、Claude/Codex 执行器、`go test` 验收器、规范证据校验以及 v2/v3 两套执行循环全部揉在一个包内；`internal/app.Service.ExecuteStep` 直接与具体实现强耦合；各处裸调 `exec.CommandContext` 导致取消时无法回收子进程树。继续在此之上堆叠 M3b（断点恢复）与 M3c（多文件/通用验收/多执行器）只会制造高耦合巨石。
- **Target Scenario & Persona**: 面向个人开发者与后续协作维护者（含 AI 编码 Agent），在阅读或扩展 `dfs-flow` 时可以按**渐进式披露**原则逐层理解：看顶层流程不必懂 Git/Win32 细节，加一个执行器或验收器只需实现单个独立插槽接口。
- **Cost of Doing Nothing**: 每次迭代都必须跨 `trial`/`app`/`workflow`/`bridge` 四层联动修改并维护未发版 v1/v2 冗余代码；子进程残留与固定超时会在 M3b 断点恢复中演变为难以排查的文件句柄锁死与竞态缺陷。

## 2. User Journey & Core Flow

本里程碑是**纯结构重构 + 统一子进程底座**，不改变工作台用户的日常操作体验，同时收敛 CLI 入口消除冗余：

- **Happy Path（<= 3 步直达唯一工作台入口）**：
  1. `dfs-flow wb repo --repo <REPO> --json` 探测仓库并 `wb init` 初始化运行目录。
  2. `dfs-flow wb confirm` 确认任务后，执行 `dfs-flow wb step`（内部经由统一 `proc`、`workspace`、`executor`、`verifier` 插槽完成）。
  3. 通过 `wb diff` / `wb logs` 审阅后，调用 `wb deliver` 交付或 `wb return` 退回；遇异常锁时调用 `wb unlock`。
- **Friction Points & Recovery**:
  - 不再存在 `demo` / `trial` / `status` 与 `wb` 多套概念混杂；统一由 `dfs-flow wb <subcommand>`（含 `wb inspect`）作为唯一 CLI 入口。
  - `wb step` 被 `SIGINT`/`SIGTERM` 或桌面端取消时，`internal/proc` 先发优雅终止信号（Unix `SIGTERM` / Windows `CTRL_BREAK_EVENT`）给整个子进程组，超过宽限期后再强制回收整棵进程树（Unix `-pgid` `SIGKILL` / Windows Job Object `TerminateJobObject`），避免残留孙进程占住工作树句柄。

## 3. Architecture & Data Models

### 3.1 目标包拓扑与严格单向依赖 DAG

```text
cmd/dfs-flow          desktop/bridge
      \                     /
       +--------+----------+
                |
                v
          internal/app          (用例编排 · Envelope v1 · 锁 · 日志 · 端口组装)
         /      |      \
        v       v       v
internal/   internal/   Ports (接口定义于消费侧或轻量核心，适配器只实现不反依赖)
workflow    evidence        |
(纯状态机)  (任务与证据)     +---------------+---------------+---------------+
                            |               |               |               |
                            v               v               v               v
                     internal/        internal/       internal/       internal/
                     workspace        executor        verifier          proc
                     (Git/Diff/       (Claude/Codex/  (GoTest/       (进程组/JobObject/
                      Worktree)        未来ACP插槽)    未来通用插槽)    优雅取消/活动超时)
```

**强制包边界规则（铁律）**：
1. **删除 `internal/trial`**：其所有有效能力拆入上述独立包，不保留残留兼容壳。
2. **协议入口隔离**：`cmd/dfs-flow` 与 `desktop/bridge` 只允许导入 `internal/app` 和 `internal/workflow`（值类型），禁止直接导入 `workspace`/`executor`/`verifier`/`evidence`/`proc`。
3. **纯领域零 I/O**：`internal/workflow` 禁止导入 `os`、`os/exec`、`path/filepath` 或任何基础设施包；删除未发版 `NewDemo`/`NewTrial` 分支，只保留唯一工作台状态机。
4. **唯一进程执行口**：仓库内除 `internal/proc`（及测试）外，**禁止**任何业务包直接调用 `os/exec.Command` 或 `os/exec.CommandContext`；Git、Claude、Codex、Verifier 全部通过 `proc.Runner` 启动。
5. **适配器正交**：`workspace`、`executor`、`verifier`、`evidence` 均不得反向导入 `internal/app`；彼此之间保持零直接依赖（仅共享值对象或通过 `app` 组装）。

### 3.2 各模块职责与核心插槽接口（Ports）

#### (1) `internal/proc` — 跨平台受控子进程运行时（借鉴 MIT `gastownhall/gascity`）
- 吸收并裁剪移植 `gastownhall/gascity`（MIT，commit `a73abd94`）的 `execgrace`（纯标准库）与 `processgroup` 核心语义，引入官方 `golang.org/x/sys` 支持 Windows Job Object：
  - **优雅取消**：命令运行于独立进程组/作业对象；`ctx` 取消时先向进程组发送 `SIGTERM`（Unix）或 `CTRL_BREAK_EVENT`（Windows），在 `GracePeriod`（默认 3s）内等待有序退出，超时升级为整树强制终止（Unix `SIGKILL` to `-pgid` / Windows `TerminateJobObject`），并确认退出后返回。
  - **活动感知超时（`Monitor`）**：同时支持 `IdleTimeout`（无输出空闲超时 -> `ErrIdle`）与 `CeilingTimeout`（绝对上限 -> `ErrCeiling`），二者均可通过零值按需启用；用 `context.Cause(ctx)` 精确区分用户取消、空闲卡死与绝对超时。
  - **统一执行接口**：
    ```go
    type Spec struct {
        Path           string
        Args           []string
        Dir            string
        Env            []string
        Stdin          io.Reader
        Stdout         io.Writer
        Stderr         io.Writer
        IdleTimeout    time.Duration // 0 表示不启用空闲检测
        CeilingTimeout time.Duration // 0 表示仅遵循上层 ctx
        GracePeriod    time.Duration // 0 回退默认 3s
    }

    type Result struct {
        ExitCode int
        Exited   bool
        Fault    FaultKind // "", "cancelled", "idle_timeout", "ceiling_timeout", "process"
    }

    type Runner interface {
        Run(ctx context.Context, spec Spec) (Result, error)
    }
    ```
  - 提供可复用 `CachedLookPath(name string)`（迁移自 `c12d003` 修复，统一供 Git/Go/Builder 复用，防止 Windows `go test` testlog 膨胀）。

#### (2) `internal/workspace` — Git 仓库探测、Worktree 隔离与只读 Diff
- 承接原 `trial/git.go`、`trial/diff.go` 与 `InspectRepoHead`、`PrepareExistingOut`、`OpenWorkspace`、`Commit`、`Checkout`、`ReadCommitDiff`。
- 内部全部通过注入的 `proc.Runner` 执行 `git` 命令，保留 `checkGitEnv()` 环境变量防注入护栏与 `--no-ext-diff --no-textconv --no-color` 防护。
- 对外暴露清晰接口 `Manager` / `Session`：
  - `InspectRepo(ctx, repo) (RepoHead, error)`
  - `Prepare(ctx, repo, outDir, runID, task) (Session, error)` / `Open(ctx, outDir, parentSHA, nextRound) (Session, error)`
  - `ReadCommitDiff(ctx, repo, fromSHA, toSHA, opts) (DiffResult, error)`
- 保留为 M3c 多文件变更预留的边界：Diff 结构体已是 `[]DiffFileStat`；工作树提交与校验逻辑独立成方法，后续放开单文件限制只需调整 `workspace` 校验策略而不动 `app`。

#### (3) `internal/executor` — 可插拔编码执行器插槽
- 承接原 `trial/claude.go`、`trial/codex.go`，将执行器抽象为无状态适配器 + 注册表（`Registry`）：
  ```go
  type Request struct {
      WorkDir       string
      Task          workflow.Task
      Feedback      string
      DiagnosticLog io.Writer
  }

  type Outcome struct {
      Version string
  }

  type Executor interface {
      Name() string
      Execute(ctx context.Context, req Request) (Outcome, error)
  }
  ```
- 移除原 `diagnosticBuilder` 隐式类型断言和结构体上的可变 `diagnostic`/`Version` 字段，消除并发复用实例时的数据竞争（适配 M3c 多运行并行）。
- `Registry` 管理内置适配器（`claude`、`codex`），测试与未来扩展（如 ACP、自定义 CLI）只需注册新实现，不再在 `app`/`workflow` 里散落 `source != "claude" && source != "codex"` 硬编码。

#### (4) `internal/verifier` — 可插拔独立验收器插槽
- 承接原 `trial/verify.go` 与 `trial/events.go`：
  ```go
  type Request struct {
      OutDir      string
      WorktreeDir string
      Key         workflow.Key
      Task        workflow.Task
      CheckClean  func(ctx context.Context, treeDir, headSHA string) error
  }

  type Outcome struct {
      Report     workflow.Report
      ResultHash string
  }

  type Verifier interface {
      Name() string
      Verify(ctx context.Context, req Request) (Outcome, error)
  }
  ```
- 首个实现为 `GoTestVerifier`（使用 `proc.Runner` 的 `IdleTimeout` + `CeilingTimeout` 替代脆弱的 120s 死超时）。未来 M3c 接入通用命令验收器（如 `npm test`/`pytest`/自定义验收脚本）时只需新增实现。

#### (5) `internal/evidence` — 任务契约与规范证据完整性校验
- 承接原 `trial/task.go`、`trial/evidence.go`（`TaskDigest`、`ParseTask`、`ReadEvidenceDetail`、`FailureSummary`、`CanonicalJSON`）。
- 消除 `evidence.go` 中 `k.Attempt > 2` 的硬编码校验（只要求 `k.Attempt >= 1`，上限由工作流策略控制，避免“一规则两实现”）。
- `internal/app` 向上暴露 `PreviewTask` / `ComputeTaskDigest` 给 `desktop/bridge`，使 `desktop/bridge` 不再绕过 `app` 直接调用底层解析包。

#### (6) `internal/app` — 瘦身后的应用编排层与统一协议真源
- 保持 `Envelope v1`、`SuggestedAction`、`LockInfo` 四态、`ReadLog`、`ReadCandidateDiff`、`Unlock` 全部对外契约不变。
- `Service` 通过构造函数注入 `Dependencies`（默认装配生产实现，测试可按需替换单个 Port，无需伪造整个 Git 仓即可测编排逻辑）：
  - `Workspaces workspace.Manager`
  - `Executors  *executor.Registry`
  - `Verifiers  verifier.Verifier`
  - `Proc       proc.Runner`
- `ExecuteStep` 按阶段拆分为清晰私有子步骤（`prepareStepWorkspace`、`runBuilderAndCommit`、`runIndependentVerify`、`commitStepOutcome`、`finalizeStepFailure`），为 M3b 在各阶段之间落盘中间检查点（Checkpoint）铺平结构通道。
- `Inspect` 删除 v1 `simulation` 与 v2 `trial` 分支，只服务唯一规范格式 `schema_version = 3, mode = "workbench"`。

### 3.3 持久化与协议兼容性边界
- `run.json`（`schema_version = 3, mode = "workbench"`）、`task.json`、`attempts/<N>/result.json`、`run.lock`、`lock-audit.local.log` 与 `Envelope v1` 的 JSON 字段保持**完全不变**，本里程碑不做存储 schema 迁移。
- 删除 CLI 旧命令 `demo`、`trial`、`status` 后，`cmd/dfs-flow` 统一入口为 `dfs-flow wb <repo|init|inspect|confirm|step|diff|logs|deliver|return|unlock> ...`（`wb --json` 为唯一机器协议输出）。

## 4. Edge Cases & Resilience

- **进程树与超时边界**：
  - Unix：`SysProcAttr{Setpgid: true}`，取消时先 `syscall.Kill(-pgid, syscall.SIGTERM)`，等待 `GracePeriod`（3s）后若仍存活则 `syscall.Kill(-pgid, syscall.SIGKILL)`。
  - Windows：`CREATE_NEW_PROCESS_GROUP` + Job Object（`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`），取消时先发送 `CTRL_BREAK_EVENT` 到子进程组，等待 `GracePeriod`（3s）后调用 `TerminateJobObject` 并关闭 Job 句柄，保证孙进程（如 `go test` 派生测试二进制或 `claude`/`codex` 子工具进程）全部回收且不残留目录文件锁。
  - `IdleTimeout`（如验收器无输出空闲超时）与 `CeilingTimeout`（绝对上限）通过 `context.WithCancelCause` 区分，日志与 `AppError.Detail` 明确记录具体原因（`idle_timeout` vs `ceiling_timeout` vs `cancelled`）。
- **并发与无状态适配器**：
  - `executor.Executor`、`verifier.Verifier`、`proc.Runner` 与 `app.Service` 全程无共享可变实例字段，彻底满足并发多运行隔离前提。
- **四类已知缺陷防御自检（Four Known Defect Classes）**：
  1. **Error-classification width**：`proc.Result.Fault` 精确区分 `cancelled`、`idle_timeout`、`ceiling_timeout`、`process`；`app` 层通过唯一 `NormalizeAppError` 映射到结构化 `Code`、`Retryable`、`SuggestedAction`，同时保留底层原因 `Detail` 与 `LogPath`。
  2. **Cancelled-context teardown**：子进程取消经由 `internal/proc` 的独立宽限期完成回收；`app.Service.ExecuteStep` 收尾写盘 `run.json` 与释放 `run.lock` 保持使用 `context.WithoutCancel(ctx)` + 5s 超时。
  3. **Progress semantics**：`ProgressState`、`ActionState`、`LockInfo` 维持每次读取由磁盘事实与 OS 探针现算，绝不引入内存增量计数器。
  4. **One rule, two implementations**：删除 `internal/trial` v2/v3 双循环、`evidence.go` 硬编码 `Attempt > 2`、`desktop/bridge` 直调 `trial.ParseTask`，以及散落各处的 `exec.CommandContext`，每条规则只在唯一包中实现并由架构导入测试锁死。

## 5. Test Strategy

- **架构护栏测试（新增）**：
  - `internal/arch_test.go`（或顶层测试包）：调用 `go list -json ./internal/... ./cmd/...` 静态断言包依赖 DAG、无 `internal/trial`、业务包禁止直接导入 `os/exec`（除 `internal/proc`）、`desktop/bridge` 不导入底层适配器。
- **单包单元测试（隔离快速）**：
  - `internal/proc`：Unix + Windows 实测子进程 + 孙进程树取消回收（验证孙进程确认退出且无残留进程）、`ErrIdle` 空闲超时、`ErrCeiling` 绝对上限、优雅终止信号捕获、以及 `CachedLookPath` 缓存行为。
  - `internal/workspace`：迁移原 `trial/git_test.go`、`trial/diff_test.go` 与工作树隔离测试。
  - `internal/executor`：迁移原 `trial/claude_test.go`、`trial/codex_test.go` 并新增 `Registry` 与并发调用安全测试（`go test -race`）。
  - `internal/verifier` & `internal/evidence`：迁移原 `trial/verify_test.go`、证据完整性校验与防篡改测试。
  - `internal/workflow`：清理 `NewDemo`/`NewTrial` 用例，保留并强化工作台状态机与闸门转移测试。
- **集成与契约测试**：
  - `internal/app`：保留全部锁四态、解锁恢复、日志读取、Diff、步骤失败视图与工作台端到端测试。
  - `cmd/dfs-flow`：保留全部 `wb` 子命令 `--json` 封套契约测试与 Unix 信号取消测试；删除已退市的 `demo`/`trial`/`status` 测试。
  - `desktop/bridge`：保留全部桌面桥接契约测试，并确认 `desktop/go.mod` 与根模块协同编译通过。
- **Verification Commands**：
  - 根模块：`go test -count=1 ./...`
  - 竞态检测（Linux CI）：`go test -race -count=1 ./...`
  - 桌面桥接：`cd desktop && go test -count=1 ./...`
  - CI 工作流验证：Ubuntu + Windows 双平台矩阵全绿。

## 6. Fog of War & Out of Scope

- **Fog of War（实施阶段重点实测验证）**：
  - Windows 下 `go test` 派生子进程在嵌套 Job Object（如 CI Runner 或 IDE 本身已处于 Job Object 中）上的 `AssignProcessToJobObject` 行为（Windows 8+ 原生支持嵌套 Job，需在本地 Windows 与 GitHub Actions `windows-latest` 实测确认）。
  - Windows 控制台应用发送 `GenerateConsoleCtrlEvent(CTRL_BREAK_EVENT, pid)` 在无控制台（headless / Wails GUI）场景下的降级路径（若 `GenerateConsoleCtrlEvent` 返回无效句柄，立即回落到宽限或 `TerminateJobObject`，避免误杀当前宿主进程）。
- **Explicit Non-Goals（本重构里程碑明确不做）**：
  - 不做 M3b 断点检查点落盘与崩溃后原轮续跑（骨架立好后的下一里程碑立即承接）。
  - 不做 M3c 多文件 `edit_path`、通用非 Go 验收器或并发多运行调度。
  - 不新增 ACP 执行器实现（仅确保 `executor.Executor` 插槽兼容未来接入）。
  - 不改 `desktop/frontend` UI 布局与样式。
  - 不修改 `run.json`（`schema_version = 3`）和 `Envelope v1` 的外部协议形态。

## Self-Review Checklist

- [x] 无任何 `TODO` / `TBD` 占位符
- [x] 已对齐开源多 Agent 架构范式（`gascity` `execgrace`/`processgroup`、`agent-orchestrator` 分层 Ports、`symphony` 组件边界、`vibe-kanban` 职责切分）并标注 Tier A 来源与 commit SHA
- [x] 已明确修订 ADR 0004/0005 中的历史条款（分级依赖白名单 + 清理未发版 v1/v2 路径）
- [x] 四类已知缺陷（错误分类宽度、取消上下文收尾、绝对进度语义、单规则单实现）全部给出具体设计与机械护栏
- [x] 严格区分架构解耦里程碑与 M3b/M3c 边界，零功能蔓延
