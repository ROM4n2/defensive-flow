# 架构与模块化宪章（Architecture & Modularity Charter）

> 基准日期：`2026-12-27` | 定位：`dfs-flow` 模块分层、领域结构/接口归属、扩展插槽、反上帝文件预算与 ADR/SPEC 前置门禁的**单一真源（SSOT）**。
>
> **强制约定**：后续任何会话在起草 **ADR、SPEC 或跨模块计划** 前，必须先阅读本文与 [docs/research/README.md](research/README.md)，不得重复推导或绕开已锁定的分层与接口边界。

## 1. 五层单向依赖 DAG

所有生产代码严格遵守自上而下的五层单向依赖；`internal/arch_test.go` 静态守护依赖 DAG、`os/exec` 唯一出口、Zero-Patch Gate、M6 与 ADR-0014 Wave M4 Wails 退场护栏。

```mermaid
flowchart TD
    L4["L4 表现层: desktop-native/internal/views (纯 Go MyGo 原生 UI)"]
    L3C["L3 入口层: cmd/dfs-flow (CLI wb --json Envelope v1)"]
    L3D["L3 入口层: desktop-native/cmd + internal/controller (MyGo 薄编排层)"]
    L2["L2 编排层: internal/app (Dependencies Ports 注入与用例编排)"]
    L1P["L1 叶子层: internal/proc (受控子进程 / Job Object)"]
    L1W["L1 叶子层: internal/workspace (Git 探测 / Worktree / Diff / Graph)"]
    L1E["L1 叶子层: internal/evidence (Canonical JSON / SHA-256 证据存储)"]
    L1V["L1 叶子层: internal/verifier (独立验收器 / CriterionChecker 注册表)"]
    L1X["L1 叶子层: internal/executor (ACP / CLI 会话运行时与权限策略)"]
    L0["L0 纯值层: internal/workflow (零 I/O 纯值类型与校验规则)"]

    L4 --> L3D
    L3C --> L2
    L3D --> L2
    L3C --> L0
    L3D --> L0
    L2 --> L1P
    L2 --> L1W
    L2 --> L1E
    L2 --> L1V
    L2 --> L1X
    L2 --> L0
    L1V --> L1P
    L1V --> L1E
    L1V --> L0
    L1E --> L0
    L1W --> L0
    L1X --> L1P
    L1X --> L0
```

> **静态机械护栏**：
> - `internal/arch_test.go` & `internal/arch_hygiene_test.go`：守护 Rule 1–9（五层单向依赖 DAG、`os/exec` 唯一出口、Zero-Patch Gate、M6 与 Wails 退场）以及 **Rule 10–13**：
>   - **Rule 10（域命名门禁）**：禁止按波次/里程碑/临时标签命名 Go 文件（`*_wave*` / `*_m[0-9]*` / `*_ux*.go`）或顶层 `*State`/`*Actions` 类型（`Wave*`/`UX*`）；
>   - **Rule 11（桌面子包导入门禁）**：`desktop-native/internal/controller` 禁导 `github.com/egoist/mygo/...`；`desktop-native/internal/views` 禁导 `os`、`os/exec`、`io/fs`、`net/http`、`regexp`、MyGo 根包与 `plugins/...`、`github.com/sahilm/fuzzy`；
>   - **Rule 12（统一检索门禁）**：`controller`/`views` 非白名单文件禁重复手写 `strings.Contains(strings.ToLower(...), ...)`；
>   - **Rule 13（大文件棘轮）**：锁死监控大文件行数上限（`session.go <= 350`、`tributary_exec.go <= 410`、`acp.go <= 320`、`session_runtime.go <= 410`），只降不升。
> - **已完成迁移（[ADR-0014](adr/0014-mygo-native-desktop-migration.md)，`accepted`）**：Wave M0–M4 已将 `ApplyStateDelta` 收口至 L0 `internal/workflow`，以隔离 L3 子模块 `desktop-native`（纯 Go MyGo `v1.0.0-beta.16` 零补丁）替代 Wails v3 + React 19 作为唯一正式桌面入口。

## 2. 核心 Struct 与接口 Port 归属矩阵（SSOT）

| 分层 / 包 | 既有核心文件与主要类型 | Wave 1–2 预留增量文件 | 业务解耦硬边界 |
| --- | --- | --- | --- |
| **L0 `internal/workflow`** | `workflow.go`（`Role`、`Task`、`VerifySpec`、`ReviewReport`、`Key`、`Report`、`ValidateTask`） | `acceptance.go`（A1：`AcceptanceSpec`、`CriterionSpec`、`CriterionEvidence`、`AcceptanceEvidenceTable`、`ValidateAcceptanceSpec`、`AggregateAcceptanceStatus`）；`checkpoint.go`（B1）；`snapshot.go`（B3） | 纯内存零 I/O，仅允许标准库纯包；所有跨层枚举与校验规则在此唯一定义 |
| **L1 `internal/proc`** | `proc.go`、`proc_windows.go`、`proc_unix.go`、`stream.go`（`Runner`、`Starter`、`Process`、`Spec`） | 按 B2/C2 实测需求增补最小接口，不承载业务语义 | 唯一 `os/exec` 出口；Job Object 仅负责进程树回收，**不宣称为硬内存沙箱**（见 CLI #48） |
| **L1 `internal/workspace`** | `types.go`、`git.go`、`diff.go`、`graph.go`、`working_tree.go`（`Manager`、`Session`、`Checkout`、`CheckClean`、`DiffResult`） | `ownership.go`（B1：只读核对 attempt worktree 与候选 SHA 归属） | 不感知 `AcceptanceSpec`、会话 UI 或审批闸门；仅处理 Git 仓库与隔离工作树 |
| **L1 `internal/evidence`** | `evidence.go`、`task.go`、`events.go`（`Detail`、`Result`、`WriteCanonicalJSON`、`DecodeCanonical`、`Sum`） | `acceptance_store.go`（A1：版本化规约与证据表不可变落盘、严格拒绝未知未来 `schema_version`、同 `(SHA, SpecVersion)` 复用索引） | 只负责规范化编码、摘要与防篡改校验，不执行子进程或 Git 命令 |
| **L1 `internal/verifier`** | `verifier.go`、`command.go`、`gotest.go`（`Verifier`、`CommandVerifier`、`GoTestVerifier`） | `criterion.go`、`command_checker.go`、`artifact_checker.go`、`suite_evaluator.go`（A1：`CriterionChecker` 插件接口与注册表） | 不感知 `Session`/`Tributary` 或调用 Git；干净检出目录由 L2 经 `workspace.Session.Checkout` 传入 |
| **L1 `internal/executor`** | `executor.go`、`session_runtime.go`、`acp.go`、`acp_containment.go`、`policy.go`、`stream.go`、`claude.go`、`codex.go`（`AgentProfile`、`SessionRuntime`、`StreamEvent`） | `strict_guard.go`、`env_sanitize.go`（B2）；`lifecycle.go`（B3：ACP/CLI 归一化生命周期事件） | 不读写会话/支流元数据，不裁定验收通过或失败 |
| **L2 `internal/app`** | `service.go`、`types.go`、`session.go`、`tributary.go`、`tributary_exec.go`、`tributary_dispatch.go`、`coordinator_mcp.go`、`fsutil.go`、`extensions.go`、`hooks.go`、`detector.go`、`terminal.go` | `acceptance.go`、`acceptance_types.go`、`acceptance_view.go`、`acceptance_confirm.go`、`acceptance_verify.go`（A1）；`checkpoint.go`（B1）；`snapshot.go`（B3） | 经 `Dependencies` Ports 组合 L1 叶子包；禁止将新子系统逻辑堆入既有大文件 |
| **L3 `cmd/dfs-flow`、`desktop-native/cmd`、`desktop-native/internal/controller`** | `wb.go`、`main.go`；`ports.go`、`workbench.go`、`actions.go`、`sync.go`、`inspector.go`、`acceptance_ctrl.go`、`guard_recovery_ctrl.go`、`handoff_ctrl.go`、`quote.go`、`agents_ctrl.go`、`settings_ctrl.go`、`palette.go` | `wire_admin.go`、`wire_delivery.go`、`wire_handoff.go`、`wire_inspector.go` | 仅依赖 `internal/app` 与 `internal/workflow`，禁穿透 L1；不自行计算闸门或通过状态 |
| **L4 `desktop-native/internal/views`** | `app_shell.go`、`sidebar.go`、`chat_pane.go`、`composer.go`、`inspector_shell.go`、`diff_tab.go`、`git_graph_tab.go`、`files_tab.go`、`acceptance_drawer.go`、`handoff_modal.go`、`agents_view.go`、`settings_modal.go`、`command_palette.go` | `error_boundary.go`、`top_banners.go`、`app_overlays.go` | 纯 Go MyGo 原生渲染与动作派发，**不自算验收通过与否或审批资格**；文件严守 `<= 250` 行软预算、`<= 350` 行硬上限 |

## 2.5 仓内公共能力与底座复用索引（写前必查）

| 能力需求 | 唯一真源 / 复用入口 | 禁止重复实现 |
| --- | --- | --- |
| 模糊搜索与相关性排序 | `desktop-native/internal/controller/search_match.go`（基于 `github.com/sahilm/fuzzy@v0.1.3`） | 禁在 `views`/`controller` 各自手写 `strings.Contains(strings.ToLower(...))`（Rule 12） |
| 密钥 / 宿主机路径脱敏 | `internal/app/diaglog.go` `RedactSensitiveText` + `redactHostPaths` | 禁在 `views` 引入 `regexp` 复制脱敏规则（Rule 11） |
| 会话脱敏 Markdown 导出 | `internal/app/session_export.go` `BuildSessionMarkdown` / `ExportSessionMarkdown` | 禁在 `views` 或 `wire_*` 拼接导出文本 |
| 证据 / 文件选区引用 | `controller.EvidenceQuote` + `views/result_cards.go` `extractEditorQuote` / `extractFileEditorQuote` | 禁另写选区行号提取逻辑 |
| 会话导航历史与 MRU 切换 | `desktop-native/internal/controller/nav_history.go` `NavHistory` | 禁引入与 `ActiveSession` 冲突的第二状态源 |
| 原生菜单 / 拖拽 / 文件拖放 / 弹窗 / 快捷键文案 | `egoist/mygo`：`ContextMenu`、`PopoverMenuButton`、`Drag`/`OnDrop`、`OnFileDrop`/`OnFileDragHover`、`Dialog.Save`、`AlertDialog`、`ui.ShortcutText` | 禁自造菜单、保存框或快捷键格式化器 |

## 3. 扩展插槽注册表（Extension Slots）

新增执行器、检查器、面板、生命周期钩子或终端能力时，**必须经下列插槽接入**，禁止在核心编排里堆砌 `switch` 上帝分支：

| 插槽 / 注册表 | 所属包 | 职责 | 接入规则 |
| --- | --- | --- | --- |
| `verifier.CriterionChecker`（Wave 1 新增） | `internal/verifier` | 逐条验收判定（`command` / `artifact` / 预留只读 `formal_proof`） | 新检查类型实现接口并注册进 `SuiteEvaluator`，不修改调度循环 |
| `executor.ProfileRegistry` | `internal/executor` | 异构 Agent 执行器与角色能力注册 | 按 `AgentProfile` 与 `PermissionMode` 接入，保持 Fail-Closed |
| `app.WorkbenchExtensionRegistry` | `internal/app` | 声明式工作台面板与命令贡献点 | 遵循 ADR-0009，前后端按贡献点驱动 |
| `app.LifecycleHook` | `internal/app` | 河道与任务生命周期事件观察钩子 | 只读事件负载，严禁污染外部 Agent 全局配置或模型提示词 |
| `app.RepoDetector` | `internal/app` | 仓库技术栈探测与推荐验证命令 | 新语言探测器独立文件注册，不侵入 `Service` |
| `app.TerminalPort` / `InteractiveTerminalPlugin` | `internal/app` | 外部终端打开与条件触发的 ConPTY 交互终端插件 | P2 `C2 / #16` 触发时经此插槽接入，不改核心编排 |

## 4. 反上帝文件行数预算与监控清单（`2026-12-22` 实测）

- **软预算**：新建或重构后的 Go 业务文件建议 `<= 450` 行；React `.tsx` 组件建议 `<= 350` 行。接近上限时按内聚职责拆分为同包兄弟文件或独立 hook。
- **当前监控清单（严禁继续堆入新子系统逻辑）**：

| 文件 | 实测行数 | 约束动作 |
| --- | ---: | --- |
| `internal/app/tributary_exec.go` | 368 | 棘轮上限 `410`（Rule 13）；回合执行与汇流已拆至 `tributary_turn.go`、`tributary_confluence.go` |
| `internal/app/session.go` | 310 | 棘轮上限 `350`（Rule 13）；持久化与发送回合已拆至 `session_store.go`、`session_turn.go` |
| `internal/executor/acp.go` | 281 | 棘轮上限 `320`（Rule 13）；客户端流处理与权限/文件回调已拆至 `acp_client.go`、`acp_callbacks.go` |
| `internal/executor/session_runtime.go` | 371 | 棘轮上限 `410`（Rule 13）；长连接管理与会话建链已拆至 `session_runtime_acp.go`、`session_runtime_open.go` |
| `desktop-native/**/*.go` | `<= 350`（硬上限） | 软预算 `<= 250` 行，由 `views_guardrails_test.go` 阻断；按业务域拆分，严禁 `wave_*`/`mN_*`/`_ux` 命名（Rule 10） |

## 5. 渐进式披露契约

- **产品界面三层披露**：
  - **L0（默认河道表面）**：快通道支流保持极简静默；带规约支流仅展示一行紧凑汇总徽章（如 `规约 v1 · 3/4 通过 · 1 待人工`），未全满足前绝不显示“验收通过”。
  - **L1（点击展开）**：抽屉/面板内展示逐条条件清单（稳定 ID、通过条件、证据类型徽章 `测试 / 产物 / 人工`、当前状态、人工确认按钮、绑定的 SHA 与规约版本）。
  - **L2（按需深钻）**：点击单条条件再按需加载干净检出 SHA、命令 argv、有界 stdout/stderr 日志或产物校验详情。
- **文档知识库两层披露**：
  - **L0（路由入口）**：本文与 [docs/research/README.md](research/README.md) 提供精炼索引与边界摘要。
  - **L1（详情落盘）**：按主题拆分至 `docs/adr/NNNN-*.md`、`docs/specs/YYYY-MM-DD-*.md` 与 `docs/research/NN-*.md`，避免单文件膨胀和跨会话重复调研。

## 6. ADR / SPEC 立项前置六点模块化核查表

每次起草 ADR、SPEC 或跨模块 `dfs-plan` 前，逐项确认：

1. **DAG 与叶子正交**：改动是否严守 5 层单向依赖？L1 叶子包之间是否零业务耦合、零反向依赖 `internal/app`？
2. **反上帝文件预算**：是否避免了往第 4 节监控清单文件堆逻辑？新增文件是否控制在 Go `<= 450` 行 / TSX `<= 350` 行以内？
3. **扩展插槽复用**：是否优先复用第 3 节既有插槽与注册表，而非新增大段 `switch` 硬分支？
4. **业务逻辑解耦**：单一判定规则是否只有唯一真源（L0/L1/L2）？入口层（CLI/bridge）与 UI 是否只做透传与渲染？
5. **渐进式披露**：默认视图是否静默克制，复杂明细是否按 L0 → L1 → L2 按需展开？
6. **开源复用前置门禁**：协议、解析、glob 或 UI 复杂组件是否先查 [docs/research/README.md](research/README.md) 并完成 OSS 复用核查？
