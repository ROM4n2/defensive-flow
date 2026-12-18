# 设计规格：M2 独立桌面工作台与 CLI 共享应用层

**Date**: 2026-12-16 | **Status**: APPROVED | **Target Path**: `docs/specs/2026-12-16-m2-desktop-workbench-design.md` | **ADR**: [ADR 0004](../adr/0004-desktop-workbench-and-shared-app.md)

## 1. 问题陈述与用户价值

- **为什么要做**：M1 已打通真实 Git 工作树与独立验收，但全程依赖终端命令行手工准备 `task.json`、计算 SHA256、阅读多份 JSON 与日志，且缺少“看阶段 → 核对证据 → 确认或退回”的可视化交互闭环。
- **目标用户与场景**：单人开发者在 Windows 本机针对可信本地 Go 仓库使用 `dfs-flow` 协作编码。需要一个中文优先的独立桌面窗口，直观完成任务发起、阶段观察、证据核对与人工裁决，同时不丧失 CLI 脚本化观察与操作同一运行的能力。
- **不做的代价**：用户每次验收失败或交付确认仍需手工在多个终端与文件间跳转，容易误读旧轮次日志、误判当前阶段，无法验证“只通过龙头工作台减少人工交接损耗”的产品核心假设。

## 2. 用户旅程与核心交互流

- **主路径（≤ 3 步触达核心价值）**：
  1. **打开或新建运行**：在中文桌面主界面选择「打开已有运行目录」（支持 M1 v1/v2 历史记录与 M2 v3 运行）或「新建工作台运行」（选择本地 Git 仓库、填写或导入任务单、预览 SHA256 与输出目录并初始化）。
  2. **确认与观察执行**：顶部五阶段流水线清晰高亮当前阶段（`需求确认 → 架构 → 实现 → 验收 → 交付`）与当前闸门；在「任务确认」卡核对需求、基准 SHA、允许改动文件、验收用例与 ADR/计划后点击「确认并开始」，实时查看 Builder 执行状态与独立 Verifier 检查结果。
  3. **核对证据并确认或退回**：在证据分栏查看每轮候选 SHA、执行器来源、目标用例与全套测试结果、变更范围及可滚动检索的 stdout/stderr 日志；若验收通过，点击「确认交付」（仅签收证据，不自动合并）或填写原因点击「退回重做」；若第 1 轮验收失败，核对失败用例后点击「按失败原因退回 Builder 修复」或「停止并退回」。
- **CLI 对等操作与互见**：
  - 同一运行目录在任何时刻都可通过 CLI 观察与操作：
    - `dfs-flow status [--json] <RUN_JSON 或 RUN_DIR>`：读取 v1/v2/v3 状态、当前闸门、轮次进度与锁占用状态。
    - `dfs-flow wb init ...`：初始化 `schema_version = 3` 运行目录（停在 `intake / confirm_task`）。
    - `dfs-flow wb confirm --dir <RUN_DIR> --confirm <SHA256> [--run]`：确认任务（可选立即执行一轮）。
    - `dfs-flow wb step --dir <RUN_DIR> [--builder claude|codex]`：在 `build` 阶段执行单轮受控 Builder + Verifier。
    - `dfs-flow wb deliver --dir <RUN_DIR> --candidate <SHA>`：在 `verify / review_delivery` 确认交付当前候选。
    - `dfs-flow wb return --dir <RUN_DIR> --reason "<原因>" [--candidate <SHA>] [--stop]`：在任务确认、验收通过或验收失败闸门执行人工退回。
- **异常与恢复路径**：
  - 遇 `run_locked`：清晰提示“当前运行目录正被另一进程（CLI/桌面，PID）占用”，提供刷新按钮，不强制抢锁。
  - 遇执行异常（`git`、`executor`、`timeout`、`drift` 等）：界面红色横幅展示结构化错误码、原因与诊断日志路径，原地停机，提供「打开日志/证据」入口，禁止自动重试。
  - 窗口关闭保护：若 Builder/Verifier 正在运行，弹出中文确认框，确认后取消子进程上下文、等待收尾写盘与解锁完成后再退出。

## 3. 架构与数据模型

### 3.1 模块分层与边界

| 模块 / 目录 | 所在 `go.mod` | 职责与边界 |
| --- | --- | --- |
| `internal/workflow` | 根模块（纯标准库） | 固定五阶段状态机、v1/v2/v3 规则、候选 SHA 绑定、人工闸门迁移（`confirm_task` / `review_delivery` / `review_rejection`） |
| `internal/trial` | 根模块（纯标准库） | Git 工作树隔离、单父后继提交、独立 Verifier（`go test -count=1 -json ./...`）、证据完整性校验、Claude/Codex 执行器适配（拆分可复用单轮执行能力供 `internal/app` 调用，同时保持现有 `trial.Run` 与 `trial.Load` 行为不变） |
| `internal/app` | 根模块（纯标准库） | CLI 与桌面端唯一共享应用服务：运行目录初始化、原子快照读写、`run.lock` 单写锁、带取消与收尾上下文的受控执行、事件回调（`EventSink`）、结构化 `ViewModel` 与 `AppError` |
| `cmd/dfs-flow` | 根模块（纯标准库） | 保留 `demo`/`trial`/`status`，新增 `wb` 子命令薄壳，直接调用 `internal/app` |
| `desktop/` | `desktop/go.mod`（`github.com/ROM4n2/defensive-flow/desktop`） | Wails v3.0.0 桌面入口、服务绑定（转发至 `internal/app`）、原生文件/目录选择对话框、`app.Event.Emit` 实时状态转发、`WindowClosing` 关闭保护与 `embed.FS` 静态资源托管 |
| `desktop/frontend` | Vite + React + TS（`pnpm`） | 中文优先桌面界面：阶段进度条、任务初始化/确认面板、轮次与证据核对面板、日志查看器、确认/退回弹窗；不实现业务状态机规则 |

### 3.2 `schema_version = 3`（`mode = "workbench"`）核心数据与状态转移

- **目录布局（与 M1 兼容扩展）**：
  - `task.json`：已格式化任务原文（SHA256 绑定至 `spec_sha256`）。
  - `run.json`：当前权威快照（原子临时文件替换写入，含 `schema_version: 3`、`mode: "workbench"`、`stage`、`gate`、`builder`、`candidate`、`attempts`、`events`、`result_sha256`、`stop_reason`、`last_error`、`updated_at`）。
  - `workspace.local.json`：首次进入执行时落盘的本机工作树元数据（不参与可移植证据摘要）。
  - `attempts/N/{result.json, stdout.log, stderr.log}`：每轮独立验收证据（沿用 M1 规范与哈希校验）。
  - `pending-N.json` / `verified-N.json`：过程审计快照。
  - `claude-N.local.log` / `codex-N.local.log`：执行器诊断日志（不作为验收依据）。
  - `run.lock`：活动写操作期间的排他锁文件（操作结束或收尾后删除）。
- **合法状态迁移矩阵**：
  1. `Init` → `stage: intake, gate: confirm_task`
  2. `ConfirmTask(confirmSHA)`：`intake (confirm_task)` → `plan` → `build (gate: "")`
  3. `ReturnTask(reason)`：`intake (confirm_task)` → `intake (gate: "", stop_reason: "user_returned")`
  4. `ExecuteStep(builder)`（仅当 `stage == build && stop_reason == "" && len(attempts) < 2`）：
     - 提交候选并进入 `verify` → 独立 Verifier 校验：
     - Verifier `accepted` → `stage: verify, gate: review_delivery`
     - Verifier `rejected`（`test_failed`）：
       - 若 `attempt == 1` → `stage: build, gate: review_rejection`（保存失败用例摘要）
       - 若 `attempt == 2` → `stage: build, gate: "", stop_reason: "attempt_limit"`
     - Verifier 或 Builder 异常 → 原地停止，`gate: ""`，`stop_reason` 记具体故障码，`last_error` 记根因与日志路径
  5. `ConfirmDelivery(candidateSHA)`：`verify (review_delivery)` → `complete (gate: "")`（校验 `candidateSHA == run.Candidate` 且最新轮次证据完整通过）
  6. `ReturnCandidate(candidateSHA, reason, stopAfter)`：
     - 在 `verify (review_delivery)`：校验 `candidateSHA == run.Candidate` 且 `reason != ""`，记录 `human/returned` 事件并回到 `build`；若 `stopAfter || len(attempts) >= 2`，置 `stop_reason: "user_returned"`，否则置 `gate: "review_rejection"` 允许用户触发第 2 轮修复（携带受限长度的人工退回原因给 Builder）。
     - 在 `build (review_rejection)`：若用户选择停止退回，记录 `human/returned` 事件并置 `stop_reason: "user_returned"`。

### 3.3 共享应用层接口草案（`internal/app`）

```go
type Service struct { /* 注入 Builder 工厂与时钟，零全局可变状态 */ }

func (s *Service) Inspect(runPath string) (RunView, error) // 支持 v1/v2/v3，只读并校验完整性
func (s *Service) Init(ctx context.Context, req InitRequest) (RunView, error)
func (s *Service) ConfirmTask(ctx context.Context, runDir, confirmSHA string) (RunView, error)
func (s *Service) ReturnTask(ctx context.Context, runDir, reason string) (RunView, error)
func (s *Service) ExecuteStep(ctx context.Context, req StepRequest, sink EventSink) (RunView, error)
func (s *Service) ConfirmDelivery(ctx context.Context, runDir, candidateSHA string) (RunView, error)
func (s *Service) ReturnCandidate(ctx context.Context, req ReturnRequest) (RunView, error)
func (s *Service) ReadEvidenceLog(runDir string, attempt int, stream string, offset, limit int64) (LogChunk, error)
```

`RunView` 除完整运行数据与每轮证据摘要外，还返回由服务端唯一计算的 `Actions`（`CanConfirmTask`、`CanReturnTask`、`CanExecuteStep`、`CanConfirmDelivery`、`CanReturnCandidate`）、`Lock`（是否被占用及占用方信息）与 `Progress`（绝对进度：`AttemptCount`、`AttemptLimit: 2`、`StageIndex`）。

## 4. 边界条件与韧性

- **传输与 I/O 边界**：
  - `ReadEvidenceLog` 按字节偏移分段读取并限制单次返回上限（如 64 KiB），防止大日志阻塞 WebView 渲染。
  - `run.json` 使用同目录临时文件 `Sync` 后原子替换（Windows 遇瞬态共享冲突做短退避重试），杜绝半截 JSON。
  - 传给 Builder 的人工退回原因沿用长度上限与纯文本清洗（不超过 800 字节），绝不放宽文件编辑范围或自动授权。
- **并发与锁竞争**：
  - 单写排他锁 `run.lock` 使用 `O_CREATE|O_EXCL` 创建；任何并发写请求立即返回 `AppError{Code: "run_locked", Retryable: true}` 并附占用方 PID/来源/操作名。
  - 同一桌面实例内按 `runDir` 追踪活动 `cancelFunc`，禁止对同一运行重复并发触发 `ExecuteStep`。
  - 桌面端关闭或用户点击「中止当前步骤」时，取消执行上下文，收尾写盘（`stop_reason = "cancelled"`）与删锁使用 `context.WithoutCancel(ctx)` + 5 秒超时。
- **错误边界与分类**：
  - 所有对外错误统一为 `AppError{Code, Message, Detail, LogPath, Retryable}`：
    - 并发/陈旧视图类（`run_locked`、`stale_candidate`、`stale_gate`）：`Retryable: true`，提示刷新后重试。
    - 业务验证失败（`test_failed` 且轮次 1）：进入 `review_rejection` 由人决定是否修复。
    - 环境/完整性/越界故障（`input`、`git`、`executor`、`timeout`、`process`、`build_error`、`incomplete`、`evidence`、`drift`、`cancelled`）：永久停机，`Retryable: false`，保留完整日志与现场路径。

## 5. 验证与测试策略

- **根模块单元测试与契约测试（`go test ./...`）**：
  - `internal/workflow`：v3 人工闸门全迁移矩阵、旧候选 SHA 拒绝、第 2 轮后禁止再派发、v1/v2 兼容性回归。
  - `internal/app`：使用可控假 Builder + 真实临时 Git 仓库验证完整链路（`Init → ConfirmTask → ExecuteStep(A 失败) → Return/Step(B 通过) → ConfirmDelivery`；以及 `Verify 通过 → 人工 ReturnCandidate → 第 2 轮修复 → ConfirmDelivery`）、篡改证据检出、锁冲突 `run_locked`、取消上下文时的 `cancelled` 落盘与锁释放、绝对进度在重载后一致。
  - `cmd/dfs-flow`：CLI `wb` 子命令与 `status` 对同一运行目录的端到端操作与 JSON 输出契约测试。
- **桌面子模块验证（Windows 本机独立验收）**：
  - `desktop/` Go 绑定单元测试（不启动窗口，直接校验 Wails Service 适配层与 `internal/app` 错误/事件透传）。
  - `desktop/frontend` TypeScript 类型检查（`pnpm typecheck`）与生产构建（`pnpm build`）。
  - Windows Wails v3 桌面二进制构建与人工首屏端到端演练（打开历史 M1 记录 + 新建练习仓库运行完成“看阶段 → 核对证据 → 退回/确认” + CLI 同期 `status` 验证）。
- **验证命令**：
  - 根模块与门禁：`go test ./... && dfs-cli run`
  - 桌面前端与桌面模块（进入实现后在 `desktop/` 执行）：`pnpm --dir desktop/frontend typecheck && pnpm --dir desktop/frontend build` 与 `go test ./...`（在 `desktop/` 目录）及 Wails 构建命令。

## 6. 未知风险与明确不做（Fog of War & Out of Scope）

- **Fog of War（留待实现/实测阶段核实）**：
  - 本机尚未安装 `wails3` CLI，首次安装版本与 Windows WebView2 运行时实测表现需在 `dfs-plan` / `dfs-exec` 依赖审批后验证。
  - Windows 下运行中取消外部子进程（`claude.exe` / `codex` / `go test`）时，子进程树回收行为需按 ADR 0002 边界实测并明确提示，不伪造“全部子进程必然已退出”的保证。
  - `desktop/go.mod` 与根 `go.mod` 并存时，需在 `dfs-plan` 确认 `.gitignore` / `.git/info/exclude` 与 `dfs-cli` 对 `desktop/frontend/node_modules`、`desktop/frontend/dist` 的忽略规则，避免误入工作树。
- **Explicit Non-Goals（M2 明确不做）**：
  - 不做崩溃断点续跑与多运行并发调度队列。
  - 不做自动 `git merge` / `git push` / 自动清理工作树。
  - 不做通用 DAG / 节点图编辑器与可配置任意阶段。
  - 不修改外部 Agent（Claude Code / Codex）的任何全局配置、MCP 或 hooks。
  - 不在本里程碑内承诺 Linux/macOS 桌面安装包发布与代码签名。

## Self-Review Checklist

- [x] 无任何 `TODO` / `TBD` 占位符
- [x] 已按 Ladder of Reuse 校核（根核心零新增第三方依赖；仅桌面壳独立引入 Wails v3.0.0 与前端 React/Vite）
- [x] 四类已知缺陷（错误分类宽度、取消上下文收尾、绝对进度语义、单规则单实现）均已给出具体约束与测试目标
- [x] 全部外部技术声明附带 Tier A 来源与日期锚点（Wails v3.0.0，`https://wails.io/status/`，2026-12-16）

## 实施修正（2026-12-18）

本小节按 ADR amendment 纪律只追加实现阶段的偏差事实，不改写上文章节原文。

- **主路径 `wb return`**：`--candidate` 只在验收通过（`verify / review_delivery`）与失败复核（`build / review_rejection`）闸门可用；确认任务闸门只退回任务，传 `--candidate` 返回 `input` 错误。失败复核闸门退回候选必须带 `--stop`。
- **失败视图一致性**：`wb step` / `wb confirm --run` 失败时携带的 `RunView` 由 `internal/app.Service.ExecuteStep` 在解锁后统一补拍，`desktop/bridge` 不再单独重查，避免 CLI 与桌面端行为分叉。
