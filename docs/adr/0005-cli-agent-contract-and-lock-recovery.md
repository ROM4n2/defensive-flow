---
title: "ADR-0005: M3a 统一 CLI/桌面协议封套、受控证据读取与残留锁安全恢复"
date: 2026-12-18
status: accepted
decision-makers: ROM4n2
---

# ADR 0005：M3a 统一 CLI/桌面协议封套、受控证据读取与残留锁安全恢复

## 1. 背景与问题陈述

M2（见 [ADR 0004](0004-desktop-workbench-and-shared-app.md)）已交付共享应用层 `internal/app`、`schema_version = 3` 原生人工闸门、CLI `wb` 基础命令与独立 Wails v3 桌面子模块。进入 M3 阶段后，项目确认优先打磨 **Agent 调用与日常 CLI 闭环（M3a）**，随后推进 **断点恢复与执行健壮性（M3b）** 与 **多文件/通用验收/多运行并行评估（M3c）**，待领域模型稳定后再开展桌面端 UX 专项重构。

在现有代码中，三个跨层契约缺口会直接阻碍 Agent 自动化调用，并在后续演进和桌面重构时引发返工：

1. **CLI `--json` 与桌面 Bridge 协议分裂且错误路径丢失状态**：
   - 现有 `wb ... --json`（`cmd/dfs-flow/wb.go`）成功时输出裸 `RunView`，失败时往 `stderr` 输出非结构化纯文本，且在 `wb step` 失败或被阻断时丢弃 `svc.ExecuteStep` 已返回的最新 `RunView` 快照。
   - 现有 `desktop/bridge/service.go` 另行封装了 `RunResponse{View, Error}`、`LogResponse{Chunk, Error}` 等结构。两套协议并存会导致前端、CLI 与 Agent 各自维护不同的错误解析逻辑。
2. **证据、诊断日志与候选 Diff 缺少统一的只读应用层与 CLI 入口**：
   - `internal/app` 已有 `InspectRepo` 与 `ReadEvidenceLog`（且仅支持 `stdout`/`stderr`，不支持 `claude-N.local.log` / `codex-N.local.log` 诊断日志），CLI 均未暴露。
   - 缺少受控只读候选 `diff` 接口，人工或 Agent 在 `review_delivery` / `review_rejection` 闸门必须手动解析 `workspace.local.json` 并进入临时工作树执行 `git show`，容易误看未提交文件或被大补丁淹没上下文。
3. **崩溃残留 `run.lock` 缺少安全识别与解锁机制**：
   - `internal/app/store.go` 的 `run.lock` 仅记录 `pid/source/operation/started_at`，没有主机标识、锁唯一令牌与进程存活判定。进程异常终止后目录会被永久锁死，只能手工删除文件；同时 `run.json` 严格执行规范性重放，不能把本机锁清理写入 `run.json` 事件流。

## 2. 决策驱动因素

- **单真源与面向未来不返工**：`internal/app` 必须成为 CLI、Agent 与未来桌面前端的唯一契约源，协议具备明确版本号与前向兼容的增量扩展能力，避免 M3b/M3c 与桌面 UX 重构时破坏既有接口。
- **Agent 可确定性消费**：机器调用模式（`--json`）在成功、业务拒绝、系统故障与用户取消路径上都必须输出可解析 JSON，并给出闭集枚举 `suggested_action`，消除正则解析中文文案。
- **零第三方依赖与跨平台确定性**：根模块继续坚持 Go 标准库零第三方依赖，Windows/Unix 进程存活探测与 Git 只读查询均基于标准库与既有安全边界实现。
- **零破坏向后兼容**：保留 M1 `status --json`（v1/v2/v3）既有输出，保持 `schema_version = 3` 的 `run.json` 规范性重放规则不变。

## 3. 备选方案

### 3.1 统一响应协议（CLI `--json` 与桌面 Bridge）

- **方案 1（采用）：在 `internal/app` 定义统一协议封套 `Envelope[T]`（`protocol_version = 1`）+ 闭集 `SuggestedAction`，所有 `wb <subcommand> --json` 统一采用，保留顶层 `status --json` 向后兼容**
  - 结构：`{"protocol_version":1,"ok":bool,"command":string,"data":T|null,"error":AppError|null}`。
  - `wb` 命令在 `--json` 模式下，无论成功还是失败（含 `step` 阻断/取消、参数错误、锁冲突）都向 `stdout` 输出单个合法 JSON 封套；失败时进程仍返回非 0 退出码。`step` 失败且产生最新快照时，`data`（最新 `RunView`）与 `error`（含 `code`、`suggested_action`、`log_path`）同时返回。
  - 新增 `wb inspect --dir <RUN_DIR> --json` 作为统一协议读入口；保留 `dfs-flow status --json` 对 M1 v1/v2 与既有脚本的 100% 向后兼容。
  - `desktop/bridge` 直接复用 `internal/app` 的错误码、`SuggestedAction`、`DiffView`、`LogChunk`、`LockInfo` 与 `UnlockResult`，保持薄适配层零业务分叉。
  - **优点**：Agent、CLI 与未来桌面前端共享同一套数据结构和错误恢复语义；错误路径不丢快照；协议字段可按版本前向扩展。
  - **缺点**：变更了 M2 刚引入的 `wb ... --json` 顶层形态（从裸 `RunView` 改为封套），需同步更新 `cmd/dfs-flow/wb_test.go` 与文档。
- **方案 2（否决）：仅在 `--json` 失败时往 `stderr` 输出裸 `AppError` JSON，成功继续输出裸对象**
  - **优点**：不改动现有 `wb_test.go` 的成功路径断言。
  - **缺点**：`step` 失败时仍无法在同一 JSON 中同时携带最新 `RunView` 与 `AppError`；调用方需分别解析 `stdout` 与 `stderr` 且无法区分版本；`desktop/bridge` 与 CLI 协议继续双轨分裂。

### 3.2 候选 Diff 读取边界

- **方案 1（采用）：在 `internal/app` 新增只读 `ReadCandidateDiff`，默认对比 `base_sha..candidate` 累计变更，支持 `--against prev` 对比上一轮增量，并强制大小上限与 `--stat-only`**
  - 仅通过 `checkGitEnv()` 保护的只读 `git diff --no-ext-diff --no-textconv --no-color` 比较 `run.json` 已登记的提交 SHA，绝不读取工作区未提交文件；输出结构化 `Files []DiffFileStat`（天然兼容 M3c 多文件）与有界 `Patch`（默认 64 KiB，上限 256 KiB，标记 `Truncated` 与 `TotalBytes`）。
  - **优点**：默认视图直接对应 `review_delivery` 交付审阅所需；`--against prev` 支持聚焦第 2 轮修复；有界返回保护 Agent 上下文与未来 WebView 内存。
  - **缺点**：依赖源仓库 Git 对象库中仍保留对应候选提交（若用户手动删除了源仓或清理了孤立分支对象，将返回明确 `git`/`evidence` 错误）。
- **方案 2（否决）：固定只对比单轮增量 `parent..candidate` 或直接输出未截断的原始 `git show`**
  - **优点**：实现略简单。
  - **缺点**：第 2 轮交付前看不到相对 `base_sha` 的完整改动；大改动可能一次性灌爆 Agent 上下文或前端渲染。

### 3.3 残留锁识别与安全解锁

- **方案 1（采用）：`run.lock` 扩展 `host` 与随机 `lock_id` + 纯标准库 OS 级 PID 存活探测 + 仅默认解锁 `stale` 锁 + 本地 `lock-audit.local.log` 审计**
  - `LockInfo` 返回确定性四态 `Status`（`unlocked` / `active` / `stale` / `unknown`）。
  - 本机同主机名下使用 Go 标准库系统调用探测进程存活：Windows 使用 `syscall.OpenProcess`（`PROCESS_QUERY_LIMITED_INFORMATION = 0x1000`）+ `syscall.GetExitCodeProcess`（`STILL_ACTIVE = 259`），遇权限拒绝（`ERROR_ACCESS_DENIED`）保守判 `active`；Unix 使用 `syscall.Kill(pid, 0)`，遇 `EPERM` 保守判 `active`、仅 `ESRCH` 判 `stale`。跨主机或缺少 `host`/`lock_id` 的旧锁保守判 `unknown`。
  - 写入持有 OS 文件锁直至写入和释放结束；恢复先取得同一个锁后才检查和删除。固定使用 run.lock.guard，关闭或进程退出即释放 OS 所有权，不删除占位文件。只在本地文件系统使用，不混用未使用此互斥的旧客户端。
  - 默认只清理 stale；已知活锁不能强制删除，核实后的 unknown 才可使用 --force --reason。run.lock 格式和 run.json 重放不变。
  - 解锁审计记录追加到本机文件 `lock-audit.local.log`（JSON Lines），绝不修改可移植证据 `run.json`。
  - **优点**：零第三方依赖；精准区分崩溃残留与活动长任务；避免误抢活锁；保持 `schema_version = 3` 证据重放 100% 兼容。
  - **缺点**：存在极低概率的本机同 PID 复用（旧进程退出后恰好被另一存活进程复用同一 PID），此时会被保守判为 `active` 并拒绝删除；不要为清理残留锁而终止无关进程。
- **方案 2（否决）：仅按固定超时时间判定死锁，并将解锁事件写入 `run.json`**
  - **优点**：无需编写按 OS 分文件的存活探测代码。
  - **缺点**：崩溃后在超时窗口内无法自动识别为 `stale`，而长耗时合法构建超过阈值又会被误判为死锁；写入 `run.json` 会将本机运行时状态混入可移植证据链并破坏现有重放。

## 4. 决策结论

同时采纳 **3.1 方案 1**、**3.2 方案 1** 与 **3.3 方案 1**：

1. **统一协议封套与错误动作建议**：在 `internal/app` 建立 `ProtocolVersion = 1` 的 `Envelope[T]` 与 `SuggestedAction` 闭集枚举；全部 `wb <subcommand> --json` 统一走封套输出（错误路径亦返回合法 JSON 与非 0 退出码），保留 `status --json` 向后兼容。
2. **补齐共享只读观测与锁恢复能力**：在 `internal/app.Service` 统一提供 `ReadLog`（支持 `stdout` / `stderr` / `diagnostic` 及 `tail` 模式）、`ReadCandidateDiff`、`Unlock`，并在 `wb` CLI 中补齐 `inspect`、`logs`、`diff`、`repo`、`unlock` 子命令；同步更新 `desktop/bridge` 使其保持可编译且复用同一契约。
3. **四类已知缺陷防御基线**：
   - **错误分类宽度**：`AppError` 强制携带结构化 `Code`、`Retryable` 与闭集 `SuggestedAction`；永久故障、并发冲突（`run_locked` / `stale_candidate` / `stale_gate`）与残留锁（`run_locked` + `suggested_action: "unlock_stale"`）严格区分，失败时保留最新快照与日志路径。
   - **取消路径上下文拆离**：CLI `wb step` 接入 `signal.NotifyContext` 传递取消信号，`internal/app` 沿用 `context.WithoutCancel` + 5 秒超时落盘 `cancelled` 并释放锁；`--json` 模式下取消退出前仍输出完整 JSON 封套。
   - **绝对进度与锁态语义**：`ProgressState`、`Actions`（含新增 `CanUnlockStale`）与 `LockInfo.Status` 均在每次读取时从磁盘快照与实时 OS 探测派生，不使用进程内存增量计数。
   - **单规则单实现**：封套、错误建议、日志流边界、Diff 生成、锁存活判定与 `lock_id` 校验全部集中于 `internal/app`，CLI 与 `desktop/bridge` 禁止重复实现。
4. **面向 M3b / M3c / 桌面重构的扩展边界**：
   - `internal/app.Service` 维持无全局可变状态，所有读写与锁严格按 `runDir` 隔离，为 M3c 多运行并行保留洁净地基。
   - `DiffView.Files` 与 `ReadLog` 轮次校验采用数据驱动而非写死单文件或 2 轮上限，避免 M3c 扩充时破坏协议。
   - 本 ADR 不实现 M3b 断点续跑、子进程树强杀或 M3c 多文件/多运行调度。

## 5. 影响、权衡与护栏

- **正面影响**：
  - 外部 Agent 可通过稳定的 `wb <cmd> --json` 封套完成“探仓 → 初始化 → 确认 → 执行 → 查日志/看 Diff → 交付或退回 → 死锁恢复”完整闭环，零屏幕抓取、零手工找路径。
  - 后续 M3b、M3c 与桌面 UX 重构均直接复用 `internal/app` 契约，避免跨层协议返工。
  - 根模块继续保持零第三方 Go 依赖与现有 Linux CI 零新增外部工具链要求。
- **负面影响与缓解**：
  - **跨平台锁探测维护**：需在 `internal/app` 增加 `lock_alive_windows.go` 与 `lock_alive_unix.go` 两个小型构建标签文件。缓解：探测逻辑严格封装为纯函数并支持在 `Service` 中注入探针函数，保证单元测试在 Windows 与 Linux CI 上均可 100% 确定性覆盖 `active`/`stale`/`unknown` 分支。
  - **M2 `wb --json` 输出格式变更**：由裸 `RunView` 切换为 `Envelope` 封套。缓解：M2 刚落地尚无外部稳定发布版本，同步更新 `wb_test.go`、`README.md` 并以 `protocol_version: 1` 固定后续演进契约。
- **合规护栏（Compliance Guardrails）**：
  1. **根模块零依赖护栏**：根 `go.mod` 不含任何 `require` 第三方模块，根 `go test ./...` 与 `dfs-cli run` 保持全绿。
  2. **协议契约护栏**：`cmd/dfs-flow/wb_test.go` 断言全部 `wb` 子命令在成功、参数错误、`run_locked`、`stale_candidate`、`step` 失败/取消路径下 `--json` 均输出合法 `protocol_version: 1` 封套且失败退出码非 0；同时回归验证 `status --json` 对 v1/v2/v3 记录向后兼容。
  3. **锁安全护栏**：`internal/app` 单测通过注入进程探针覆盖 `stale` 自动解锁、`active`/`unknown` 拒绝无 `--force` 解锁、`--force --reason` 强解、以及 `lock_id` 变化时拒绝误删新锁，并验证 `lock-audit.local.log` 落盘且 `run.json` 重放校验不受影响。
  4. **桌面桥接不腐烂护栏**：`desktop/bridge` 保持可编译且 `cd desktop && go test -count=1 ./...` 通过。

## 6. 参考

- [ADR 0002：M1 只验收指定提交，不验收工作目录](0002-git-verification.md)
- [ADR 0004：M2 独立 Wails v3 桌面工作台、共享应用层与原生人工闸门](0004-desktop-workbench-and-shared-app.md)
- [M3a 设计规格](../specs/2026-12-18-m3a-cli-agent-contract-design.md)
- Go 1.27.4 标准库 Windows `syscall.OpenProcess` / `syscall.GetExitCodeProcess`（Tier A，2026-12-18 本地 `go doc` 实测验证）
