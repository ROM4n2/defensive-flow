---
title: "ADR-0006: 模块化架构插槽重构、去历史包袱与分级依赖准入策略"
date: 2026-12-19
status: accepted
decision-makers: ROM4n2
---

# ADR 0006：模块化架构插槽重构、去历史包袱与分级依赖准入策略

## 1. 背景与问题陈述

截至 M3a（[ADR 0005](0005-cli-agent-contract-and-lock-recovery.md)），`dfs-flow` 已完成统一协议封套（`Envelope v1`）、工作台 CLI（`wb`）、受控日志/Diff 与残留锁恢复，但尚未发布任何对外版本。在启动 M3b（断点恢复与执行健壮性）前，对现有代码与开源多 Agent 编码工作流项目（`gastownhall/gascity`、`OrchestratorInc/agent-orchestrator`、`openai/symphony`、`BloopAI/vibe-kanban`、`coder/agentapi`）开展一手源码对标后，暴露出三项结构性债：

1. **`internal/trial` 已演变为“上帝包”**：单包内耦合了 Git 工作树与 Diff（`git.go`/`diff.go`）、任务解析（`task.go`）、Claude/Codex 执行器（`claude.go`/`codex.go`）、`go test` 验收器（`verify.go`）、规范证据读写（`evidence.go`）以及 v2/v3 两套并行执行循环（`run.go` 与 `workbench.go`）。连 `desktop/bridge` 也直接穿透 `internal/app` 引用 `internal/trial`。
2. **未发版项目背负双轨历史包袱**：v1 模拟（`demo`）、v2 自动试点（`trial`）、顶层多版本兼容 `status` 与 v3 工作台（`wb`）并存，导致“同一条执行与校验逻辑维护两份实现”，持续拖慢架构演进。
3. **教条式“零第三方依赖”妨碍复用成熟基础设施**：当前 `claude`/`codex`/`go test`/`git` 各自裸调 `exec.CommandContext`，缺少跨平台进程树回收与活动感知超时。开源 MIT Go 项目（如 `gastownhall/gascity` 的 `internal/execgrace` 与 `internal/processgroup`）已在生产级验证了优雅终止与 Windows Job Object / Unix 进程组方案，但其中 Windows 底层调用依赖 Go 官方扩展库 `golang.org/x/sys/windows`。

若不先立好清晰、可插拔的模块骨架就继续往里叠加 M3b（断点恢复）与 M3c（多文件/通用验收/多运行），耦合与返工成本将指数级上升。

## 2. 决策驱动因素

- **渐进式披露与模块化拓展性**：上层编排（`internal/app`）只看清晰接口（Ports），底层工作树、执行器、验收器、进程控制与证据存储各自成为独立叶子包，后续扩展 M3b/M3c 或接入 ACP 等新执行器时做到“插槽接入、零侵入主循环”。
- **单真源、零双轨包袱**：项目处于未发版阶段，优先收敛为唯一、干净、易维护的工作台架构，消除 v1/v2 并行执行路径与历史兼容胶水。
- **高质量复用、拒绝垃圾依赖**：能复用的官方扩展库与 MIT 高内聚模块直接引入或按许可证归属移植，避免重复造脆弱的 OS 底层轮子，同时严防重型框架与传递依赖爆炸。
- **保留已验证的契约资产**：保持 M3a 已落地的 `Envelope v1`、`wb` CLI 交互面与 `desktop/bridge` 桥接契约平稳演进，不在重构里程碑中混入 M3b 新业务功能。

## 3. 备选方案

### 3.1 架构演进节奏与旧路径处置

- **方案 1（采用）：单开纯结构重构与解耦里程碑，拆清模块化插槽并彻底清除未发版 v1/v2 历史路径**
  - 按单向依赖 DAG 将 `internal/trial` 拆解为职责单一的独立包：`internal/proc`（子进程与进程树生命周期）、`internal/workspace`（Git 隔离/提交/只读 Diff）、`internal/executor`（可插拔执行器 Port + `claude`/`codex` 适配器）、`internal/verifier`（可插拔验收器 Port + `gotest` 适配器）、`internal/evidence`（任务解析与规范证据校验）。
  - 删除未发版的 v1 `demo`、v2 `trial`、顶层多版本 `status` 与 `internal/trial` 包，CLI 与应用层收敛为唯一的工作台模型（`dfs-flow wb ...` + `schema_version = 3`）；`desktop/bridge` 只依赖 `internal/app` 与 `internal/workflow`。
  - **优点**：彻底根除上帝包与双份执行逻辑；以纯结构重构为界，回归边界清晰；为 M3b/M3c 提供真正可拼装的扩展插槽。
  - **缺点**：需同步删除并重编原有 v1/v2 单元测试，调整 `AGENTS.md` / `README.md` / `docs/project.md` 中对 `demo`/`trial`/`status` 的说明，短期内不产出用户可见新功能。
- **方案 2（否决）：保留 `internal/trial` 作为 v2 薄兼容门面，双轨共存**
  - **优点**：`trial` 与 `demo` 旧命令和旧测试无需删除。
  - **缺点**：在零外部用户的未发版阶段继续背负 `NewDemo`/`NewTrial`/v1/v2/v3 三套状态分支与测试维护成本，与“干净、易维护”目标相悖。
- **方案 3（否决）：不做独立重构，直接在现有 `internal/trial` 与 `internal/app` 上叠加 M3b 功能**
  - **优点**：表面上能更快看到 M3b 功能代码。
  - **缺点**：`ExecuteStep` 与 `internal/trial` 继续膨胀为不可拆解的巨石，M3b 断点恢复与 M3c 多执行器/通用验收将反复大面积修改核心文件。

### 3.2 依赖与开源代码复用策略

- **方案 1（采用）：分级准入白名单策略（修订 ADR 0004/0005 中的零第三方依赖条款）**
  - **L1（标准库优先）**：Go 标准库可清晰表达的逻辑优先用标准库。
  - **L2（官方扩展库直引）**：Go 官方维护的 `golang.org/x/*`（当前具体为 `golang.org/x/sys`，用于跨平台进程树与锁/句柄系统调用）允许直接 `go get` 引入根 `go.mod`。
  - **L3（MIT 高内聚模块裁剪移植）**：对许可清晰（MIT）、高内聚且上游位于 `internal/`（Go 语法禁止跨模块 `import`）或整仓附带重型运行时（如 Dolt/Bazel）的优质模块（如 `gastownhall/gascity` 的 `internal/execgrace` 与 `internal/processgroup` 核心机制），允许裁剪移植至本仓独立包（`internal/proc`），**必须**保留上游 MIT 许可证声明、版权归属与精确来源 commit SHA，并配齐本仓单测。严禁从 AGPL-3.0 仓库复制代码。
  - **L4（其他外部库 ADR 审批）**：任何非 `golang.org/x/*` 的第三方依赖或框架均须先经 ADR 论证必要性与传递依赖面，拒绝垃圾依赖。
  - **优点**：既能直接站在官方库与 MIT 成熟实现之上，又避免了拉入重型上游框架导致的依赖爆炸与编译膨胀。
  - **缺点**：裁剪移植的 MIT 模块需由本仓自行承担后续安全修复与上游同步评估。
- **方案 2（否决）：坚持根模块绝对零外部依赖**
  - **优点**：`go.mod` 无任何 `require` 行。
  - **缺点**：迫使团队手工维护脆弱的 Win32 `syscall.NewLazyDLL` 结构体内存布局与跨平台进程组边界，典型重复造轮子。
- **方案 3（否决）：无约束放开任意 MIT/Apache 外部依赖 `go get`**
  - **优点**：引入外部包无流程阻力。
  - **缺点**：容易滑向堆砌重型框架与传递依赖膨胀，重新失控。

## 4. 决策结论

同时采纳 **3.1 方案 1** 与 **3.2 方案 1**：

1. **确立独立骨架解耦里程碑（先于 M3b）**：先完成模块化插槽拆分、去 v1/v2 历史包袱与 `internal/proc` 子进程底座建设，全套测试与门禁稳定后，再以该骨架为地基启动 M3b（断点恢复与执行健壮性）。
2. **明确单向分层依赖边界**：
   - `cmd/dfs-flow`、`desktop/bridge` -> 仅依赖 `internal/app`（及必要值类型 `internal/workflow`），严禁触碰底层适配器包。
   - `internal/app` -> 编排 `internal/workflow`、Ports 接口与 `internal/evidence`，不硬编码具体执行器或验收器实现。
   - 叶子适配器包：`internal/proc`、`internal/workspace`、`internal/executor`、`internal/verifier`、`internal/evidence` 彼此正交、禁止反向依赖 `internal/app`，除共同复用 `internal/proc` / `internal/workflow` 外互不耦合。
3. **生效的 ADR 修订声明（ADR Waivers / Amendments）**：
   - **Waives/Supersedes ADR-0004 & ADR-0005（根模块零第三方依赖护栏）**：替换为本 ADR §3.2 分级准入白名单，允许根 `go.mod` 引入 `golang.org/x/sys` 等官方 `golang.org/x/*` 模块。
   - **Waives/Supersedes ADR-0004 & ADR-0005（保留 v1 `demo` / v2 `trial` / 顶层 `status --json` 多版本向后兼容条款）**：项目尚未对外发版，收敛为唯一工作台模型（`wb` CLI + `schema_version = 3`），删除未发版历史执行路径与 `internal/trial`。
   - **保留不变的既有核心决策**：固定阶段与人工闸门（ADR 0001/0004）、候选 SHA 绑定独立检出验收（ADR 0002）、单次运行不混换执行器（ADR 0003）、统一 `Envelope v1` 与安全解锁契约（ADR 0005）。

## 5. 影响、权衡与护栏

- **正面影响**：
  - 删除双轨历史路径与上帝包后，核心代码边界清晰，每个包只讲清一件事（渐进式披露）。
  - `internal/proc` 统一接管所有外部子进程（Git / Claude / Codex / Verifier），从根源消除跨平台僵尸子进程与固定死超时隐患，直接成为 M3b 的可靠基石。
  - `executor` / `verifier` / `workspace` 成为标准插槽，M3b（断点恢复）与 M3c（多文件、通用验收、ACP/多执行器、并行工作树）可增量接入而无需推翻主流程。
- **负面影响与缓解**：
  - **破坏未发版旧 CLI 子命令（`demo`/`trial`/`status`）**：仓库尚未发布正式版，无外部存量用户；将在同次重构中同步更新 `README.md`、`AGENTS.md`、`docs/project.md` 与测试集，避免文档与代码漂移。
  - **移植 MIT 模块的维护责任**：仅移植体量克制、边界清晰的 `execgrace` 与进程树控制核心，不复制上游特有业务逻辑；在包内 `NOTICE`/文件头标明上游仓库、许可证与 commit SHA，并由本仓跨平台 CI（Ubuntu + Windows）持续验证。
- **合规护栏（Compliance Guardrails）**：
  1. **包依赖方向护栏**：新增包级静态依赖测试（基于 `go list -json ./internal/... ./cmd/...` 或等价导入检查），机械断言：① 仓库内不存在 `internal/trial`；② `desktop/bridge` 与 `cmd/dfs-flow` 不导入 `internal/workspace`/`internal/executor`/`internal/verifier`/`internal/proc`；③ 叶子适配器包不反向导入 `internal/app`；④ 所有 `exec.Command`/`exec.CommandContext` 仅出现在 `internal/proc` 及其测试中（适配器统一走 `proc.Runner`）。
  2. **依赖白名单护栏**：根 `go.mod` 仅允许 `golang.org/x/sys`（及其他经 ADR 批准的模块）；MIT 移植目录必须包含上游许可证归属注释与来源 commit SHA。
  3. **协议与桌面桥接回归护栏**：`wb` 全子命令 `--json` 的 `Envelope v1` 契约测试与 `cd desktop && go test -count=1 ./...` 全部通过。
  4. **跨平台进程树护栏**：`internal/proc` 在 Ubuntu 与 Windows CI 中实测验证“取消后子进程及其孙进程全部退出（无残留句柄/孤儿进程）”以及“空闲超时（`ErrIdle`）与绝对上限（`ErrCeiling`）区分”。

## 6. 参考（Tier A 一手源码与规格，2026-12-19 核验）

- `gastownhall/gascity`（Go，MIT，commit `a73abd94c5c9d4eb216453fd69f4f2484d45903e`，2026-12-18）：
  - `internal/execgrace/execgrace.go`（纯 Go 标准库优雅取消 + 活动感知超时）
  - `internal/processgroup/ownership.go`、`internal/processgroup/processgroup_windows.go`（进程树所有权与 Windows Job Object + `CTRL_BREAK_EVENT`）
- `OrchestratorInc/agent-orchestrator`（Go 后端 + TS，Apache-2.0，commit `3f9045f29f8b59cb523510f2321`，2026-12-18）：
  - `docs/backend-code-structure.md`（Protocol / Services / Core / Data(Domain+Ports+Storage) / Infra 分层边界）
- `openai/symphony`（Apache-2.0，commit `be10a1b79df723d6d7612b5651c8522704dafb2e`，2026-09-15）：
  - `SPEC.md` §3.1（组件边界）与 §14（故障分类与恢复策略）
- `BloopAI/vibe-kanban`（Rust，Apache-2.0，commit `09576b3e6589abe3ee11d090fc1abd506bc39272`，2026-12-05）：
  - `crates/` 模块切分（`executors` / `git` / `worktree-manager` / `workspace-manager` / `desktop-bridge`）
- 既有关联 ADR：[ADR 0002](0002-git-verification.md)、[ADR 0004](0004-desktop-workbench-and-shared-app.md)、[ADR 0005](0005-cli-agent-contract-and-lock-recovery.md)
