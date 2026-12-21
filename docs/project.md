# 立项：dfs-flow

## 要解决的问题

在多个终端间手工传递需求、计划和验证结果时，容易丢约束、重复沟通，或把对旧提交的验收误用到新提交上。目标不是同时开更多 Agent，而是让一个人只通过龙头就能完成一条可回退、可审计的编码流程。不改 Agent 的全局配置。

## 第一个真实里程碑（试点中）

验收方案见 [ADR 0002：只验收指定提交，不验收工作目录](adr/0002-git-verification.md)，执行器选择见 [ADR 0003：每次试点选择一个执行器](adr/0003-builder-selection.md)。

| 阶段 | 交付物 | 下一步由什么决定 |
| --- | --- | --- |
| 需求确认 | 版本化需求、基准提交、验收标准 | 用户确认；标准改变要重新确认 |
| 架构 | ADR、实现计划、待决问题 | 关键待决问题退回龙头 |
| 实现 | Builder 工作树中的候选 commit SHA | 有新候选才派 Verifier |
| 验收 | 独立 checkout 对该 SHA 的检查结果、日志和结论 | 不通过退回 Builder；新 SHA 必须重验 |
| 交付 | ADR、计划、通过的 SHA、证据链接 | 只交付证据，不自动合并 |

首条真实流程只选一个有测试的低风险改动、一个仓库、一个已登录的 Agent 执行器。先把角色和权限映射清楚，不用四个不同模型来冒充协作。Builder 只写自己的工作树；Verifier 测试自己的 checkout，不修改 Builder 候选；不是正当的重试就停下来报告原因。独立 checkout 不等于安全沙箱，权限由执行器和运行环境保证。

## 阶段交付

1. **自动化已覆盖：**保留 v1 模拟。v2 以真实 Git 工作树、真实 Go 测试和可控 Builder 验证预置 A 被拒、自动传递失败用例、B 独立重验通过；也覆盖两拒停止、历史证据篡改和空编辑。使用方法见[真实试点](../README.md#真实试点)。
2. **产品 M1 已取得真实 B：**两次 Codex 试点均未留下编辑，分别以 `git` 和 `executor` 停止，未误放行。随后使用同一已确认任务和独立适配副本，预置 A 的 `TestEmpty` 失败后，Claude Code 2.1.346 一次调用仅改动 `sort.go`，协调器提交直接后继 B，独立检出后 `TestEmpty`、`TestOrder` 和全套均通过。无人工转发，原工作树及抽查配置未变。正式 CLI 已只读回放三份记录；不把副本试验当作正式 CLI 的新模型调用，不推断底层模型或提效幅度。
3. **M2（核心闭环与独立桌面壳已完成，桌面 UX 待后续专项重构）：**按 [ADR 0004](adr/0004-desktop-workbench-and-shared-app.md) 落地共享应用层 `internal/app`、`schema_version = 3` 原生人工闸门（`confirm_task` / `review_delivery` / `review_rejection`）、目录单写锁 `run.lock`、CLI `wb` 对等子命令，以及独立子模块 `desktop/`（Wails v3.0.0 + Vite/React/TS，根 `go.mod` 保持零第三方依赖）。已在独立 `parseenv` 练习仓库用 `dfs-flow wb` 与 Claude Code 2.1.348 实测通过“第 1 轮实现通过停在交付闸门 → 人工审阅代码以 `wb return` 附带修改意见退回 → 跨进程续接第 2 轮修复为直接后继 B 并独立重验通过 → 旧候选 A 调 `wb deliver` 被拒 → 用 B 完成交付”；另实测并发写锁冲突（`run_locked`）与证据篡改检出，源仓库及抽查 Agent 全局配置未变。当前独立桌面窗口仅完成功能打通与 Windows 构建验证，人类可读性与交互体验较差、尚未达到日常可用标准，列为后续独立 UX 立项解决。
4. **M3a（Agent 调用闭环、统一应用协议与残留锁安全恢复已完成）：**按 [ADR 0005](adr/0005-cli-agent-contract-and-lock-recovery.md) 与[设计规格](specs/2026-12-18-m3a-cli-agent-contract-design.md)，在 `internal/app` 建立 `protocol_version = 1` 的 `Envelope` 与闭集 `SuggestedAction`，所有 `wb <cmd> --json` 在成功、失败、阻断与取消路径统一向 `stdout` 输出单个合法 JSON 封套，`wb step` 失败时同时保留最新 `RunView` 与结构化错误；补齐 `wb repo` / `inspect` / `diff` / `logs`（`stdout` / `stderr` / `diagnostic` 与 `tail`）/ `unlock` 子命令；`ReadCandidateDiff` 默认比较 `base_sha..candidate`，支持 `--against prev`、`--path`、`--stat-only` 与 64 KiB 默认（256 KiB 上限）截断；`run.lock` 扩展 `host` 与 `lock_id`，`inspect` 输出 `unlocked` / `active` / `stale` / `unknown` 四态，`wb unlock` 默认仅清理 `stale` 锁并在删除前复核 `lock_id`，活锁/未知锁需 `--force --reason`，审计写入本机 `lock-audit.local.log` 且不修改 `run.json`；`desktop/bridge` 同步复用 `ReadLog`、`ReadCandidateDiff`、`Unlock`、`LockInfo` 四态与 `suggested_action` 契约；顶层 `status --json` 保持 v1/v2/v3 向后兼容。交付边界为自动化契约测试（根模块、`cmd/dfs-flow` 与 `desktop/bridge`），本阶段未开展新的真实模型试点，不做断点续跑、多文件/多运行并行调度或桌面前端 UX 重构。
5. **M3-Arch（模块化骨架重构与历史路径收敛已完成）：**按 [ADR 0006](adr/0006-modular-architecture-and-dependency-policy.md) 与[设计规格](specs/2026-12-19-modular-skeleton-refactor-design.md)，将原 `internal/trial` 上帝包拆解为职责单一、彼此正交的模块：`internal/proc`（裁剪移植 MIT `gastownhall/gascity@a73abd94` 核心并引入官方 `golang.org/x/sys`，提供跨平台进程组/Job Object 回收与活动感知空闲/绝对超时）、`internal/evidence`（任务解析与规范证据校验，解除 `Attempt > 2` 硬编码）、`internal/workspace`（Git 工作树隔离与只读 `ReadCommitDiff`）、`internal/executor`（无状态执行器接口、`Registry` 与 `claude`/`codex` 适配器）、`internal/verifier`（独立验收器接口与 `GoTestVerifier`）；`internal/app` 改为 Ports 注入（`NewServiceWithDeps`）并拆分 `ExecuteStep` 子阶段；删除未发版的 `demo`、`trial`、顶层 `status` 与 `internal/trial`，CLI 与 `desktop/bridge` 仅依赖 `internal/app` 与 `internal/workflow`，并由 `internal/arch_test.go` 静态锁死依赖 DAG。
6. **阶段 2（异构多 Agent 四角色后端引擎与原生 ACP 协议插槽，代码与自动化验证已完成，真机端到端狗食待人工触发）：**按 [ADR 0007](adr/0007-heterogeneous-multi-agent-roles-and-acp.md) 与[设计规格](specs/2026-12-19-heterogeneous-workbench-design.md) 收敛至 `schema_version = 4` 六阶段四角色流（`intake -> plan -> build -> verify -> review -> complete`，`reviewer` 可选跳过，允许轮次间显式换手 `OverrideBuilder`/`OverrideReviewer`）：`internal/proc` 增补流式受控进程接口 `Starter`/`Process`；根模块引入 `github.com/coder/acp-go-sdk@v0.20.0`（0 传递依赖）并同步精确更新 `internal/arch_test.go` 白名单；`internal/workspace` 放宽通用 Git 仓库探测与多文件新增/修改/删除提交及 `Scope` 越界拒绝；`internal/verifier` 新增显式 argv `CommandVerifier` 与 `NewRouter`；`internal/executor` 落地 `AgentProfile`/`ProfileRegistry`/`ACPDriver`（Fail-Closed 权限守卫）、角色化 `Codex`/`Claude`/`CLITemplate` 与 `ParseReviewOutput`；`internal/app`、`cmd/dfs-flow wb` 与 `desktop/bridge` 全量对齐 v4 契约（含 `agents`/`plan`/`confirm-plan`/`return-plan`/`step --builder --reviewer`）。本机探针实测 `opencode acp --pure`（1.19.6）`Initialize` + `NewSession` 通过，`agy acp`（1.5.29）`Initialize` 通过但 `NewSession` 返回 `-32000 Authentication required`。
7. **阶段 3（交付型桌面工作台：结构化事件流、纯 Git Graph、可插拔终端与三栏 UI，代码与自动化验证已完成，真机端到端狗食待人工触发）：**按 [ADR 0008](adr/0008-structured-event-stream-git-graph-and-delivery-workbench.md) 与[设计规格](specs/2026-12-20-delivery-workbench-stream-and-gitgraph-design.md)，`internal/executor` 将 ACP `session/update`、`codex --json` 与 Claude `stream-json` 统一为 `StreamEvent`，`internal/app` 落地有界 `stream.local.jsonl` 落盘与 `ReadStreamEvents` 回放；`internal/workspace` 新增只读 `ReadCommitGraph`，`internal/app` 叠加候选/验收/审查/交付标记并提供只读 Git Graph 视图；`internal/app` 新增 `TerminalPort` 插槽与 V1 `ExternalTerminal`（Windows `wt`/`pwsh`/`cmd` 安全 argv 与目录边界校验），并预留 `InteractiveTerminalPlugin` 接口；补齐 Agent 目录管理（`agents`/自定义 Agent/默认角色绑定）、本地运行目录索引与默认输出目录（`list`/`settings`/`suggest-run-dir`/`forget`）、项目文件预览与只读角色对话；`internal/executor` 为 `claude`/`codex` 增加驱动专属默认安装路径探测兜底；桌面端 `desktop/frontend` 重构为淡墨宣纸玻璃态三栏可拖拽工作台（可收起/最大化、内置演示、`lucide-react`/`react-markdown`+`remark-gfm`/`prism-react-renderer`/`react-resizable-panels` 四组 MIT 依赖均经 ADR-0008 批准，根 `go.mod` 未扩大白名单），包含 Git Graph/改动 Diff/文件与摘要/测试输出四个右栏查看器、Agents 管理页与新建任务向导（讨论与方案交接解耦）；已完成 5 屏界面截图目检、根模块与 `desktop/bridge` 自动化测试及桌面 EXE 重建。
8. **后续按证据决定：**本机真实多 Agent 端到端闭环狗食（`codex-cli` + `opencode-acp`）、断点检查点与崩溃原地续跑、会话型终端插件（ConPTY/TUI，经 `TerminalPort` 按需立项）。不是为了多 Agent 就先实现通用图编辑器。

真实试点的成功指标：要手动补发的交接消息、发生误放行的次数、从被拒到得知原因的时间，至少要比手工切会话更好。Go 性能用冷启动、空闲内存和同时跑多个执行器时的开销实测，不从语言推导。

## 架构转向（ADR-0010，2026-12-21）

在 `coKernel` + `opencode-acp` 真机试用后，确认原有硬编码线性状态机（路线 B）与每轮冷启动子进程严重制约日常对话开发体感，且防造假与审计反客为主增加了不必要的复杂度。项目正式按 [ADR 0010](adr/0010-conversational-coordinator-architecture.md) 转向：

- **路线 A（对话式协调者）为主轴**：单一连续流式对话区（正文与气泡同步流式生长、思考折叠、工具胶囊内联），零 Hook 污染，显式轻触发派 Worker 到隔离 Worktree，并预留自动 Tool/MCP 插槽。
- **面向对象模型为 C-ready**：收敛为 `Project -> Session -> Workspace (Repo / Worktree)`，后续放开同项目多会话并列 Worktree 即可平滑演进为 ADE。
- **安全与防造假降级为可选安全带**：默认只守 Worktree 隔离、不自动合并、不改外部 Agent 全局配置三条底线；旧硬状态机与强制契约哈希冻结进入降级冻结期，待新协调者链路真机跑通后整块清理。

## 演进：河道并行支流与分级汇流（ADR-0011，2026-12-21）

- 按 [ADR 0011](adr/0011-river-flow-parallel-tributaries-and-confluence.md) 将 Phase 2 单 Worktree 阻塞派工演进为形态甲「主河道 + 多条并行隔离支流 + 后台静默 Verifier + L0/L1/L2 分级汇流（含 `【体系改进建议】` 上浮通道）」。
- 前端流式 Markdown 采用 `remend` + `marked.lexer` + 现有 `react-markdown`；异步防连点与汇流通知采用 `sonner`；`/` 与 `@` 补全复用已有 `cmdk`。
- 后续演进项与发散点子统一沉淀于 [roadmap.md](roadmap.md)。
