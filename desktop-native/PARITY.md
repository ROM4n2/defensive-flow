# `desktop-native` 功能对等核销清单（PARITY）

> 依据：[ADR-0014](../docs/adr/0014-mygo-native-desktop-migration.md)（`accepted`）｜状态：**已完成 Wave M0–M4 迁移与 Wails v3 + React 19 整块退场**，`desktop-native/` 为唯一正式桌面入口（由 `internal/arch_test.go` 守护防回归）。
>
> **历史纪律**：迁移期（Wave M1–M3）曾冻结 Wails 仅修阻断性 Bug，新 UI 需求（`FLOW-C1 / #11`、`#26`）均直接在 `desktop-native` 落地。

## 核销汇总

- **Wave M0（底座与护栏前置）**：5 / 5（已合入 `main @ 67590f3`）
- **Wave M1（主河道与会话核心闭环）**：9 / 9（已合入 `main @ 25864b5`）
- **Wave M2（检查器、Diff、独立验收、交接与 `#11`）**：13 / 13（已合入 `main @ f668115`）
- **Wave M3（Agent 诊断 `#26`、命令面板、设置与发布打包）**：7 / 7（已合入 `main`：应用侧 `4840fff` + CI 泳道 `7e46939`）
- **Wave M4（Wails 整块退场与 Windows 真窗 HITL 门禁）**：已完成整块退场 PR（用户 `2026-12-27` 真窗体验确认后决定先退场 Wails，界面视觉精修排入后续独立波次）

---

## Wave M0：底座与护栏前置（5 / 5，已合入）

- [x] 全仓工具链统一升至 Go `1.27.3`（`go.mod`、`desktop/go.mod`、`desktop-native/go.mod`）并确认 CI `go-version-file` 泳道全绿。
- [x] L0 `internal/workflow/reconcile.go` 收口纯函数 `ApplyStateDelta`、`CloneSnapshot` 与候选 SHA 审批失效逻辑。
- [x] 修复 `StateDeltaEvent.PendingActions` `omitempty` 线协议缺陷（`*[]PendingAction` + `workflow.PendingActionsDelta`），Go/TS 共享 `internal/workflow/testdata/golden_state_deltas.json` 全绿。
- [x] `internal/arch_test.go` 扩展覆盖 `desktop-native/...`（禁穿透 L1 叶子包、禁直调 `os/exec`、禁任何指向 MyGo 的 `replace` —— 机械化 Zero-Patch Gate）与根 `go.mod` 禁含 `github.com/egoist/mygo`。
- [x] `desktop-native` 脚手架落盘（`go.mod` 固定 `github.com/egoist/mygo v1.0.0-beta.16`、`tool github.com/egoist/mygo/cmd/mygo`、`mygo.json`、`cmd/dfs-flow-native` `--self-test` 与 `ui.NewTester`）。

## Wave M1：主河道与会话核心闭环（9 / 9）

> 历史对标（Wails 已于 Wave M4 退场）：原参考源为 `desktop/main.go` 与 `desktop/frontend/src/components/`。新建 UI Go 文件须守 `<= 250` 行软预算、`<= 350` 行硬上限；使用 `ui.Segmented` 规避 MyGo `#4487`；严禁在 `ui.Dynamic` 构建期内写信号；后台状态推送经 `ui.Current().Post` 投递。

- [x] `Sidebar`（项目列表、会话切换、新建会话、状态徽章）。
- [x] `ProjectHome`（未选会话时的仓库概览与快速启动）。
- [x] `CoordinatorChat`（主河道协调者对话、流式 Markdown、会话/泳道切换复位滚动）。
- [x] `StreamingMarkdown`（基于 `ui/markdown.Stream`，支持 CJK 强调边界与未闭合围栏容错）。
- [x] `RiverStreamMap`（主河道与并行支流可视化拓扑与快速聚焦）。
- [x] `ComposerWithCompletion`（指令输入、`/` 与 `@` 补全弹窗、中文 IME `Composing()` 防误提交；Windows 真窗候选窗与 OLE 粘贴归入 Wave M4 HITL）。
- [x] `ExecutionProcessBar`（运行中步骤摘要、耗时、取消控制）。
- [x] `BranchProposalCards`（协调者提案确认派发与忽略）。
- [x] 窗口关闭确认与优雅清理（对齐 `desktop/main.go`：有活动步骤时弹出确认「继续等待 / 中止并关闭」，调用 `CancelAllAndWait` 与幂等 `CloseSessions`）。

## Wave M2：检查器、Diff、独立验收、交接与 `#11`（13 / 13）

> 万行日志组件最终选型已定：采纳 MyGo `v1.0.0-beta.16` 内置只读 **`editor.View`**（`ReadOnly: true, LineNumbers: LineNumbersOn, NoFolding: true`），原生百万行虚拟化、多行拖选、`Ctrl+C`、`Find()` 与 `SelectedText()`/`Buffer.Pos()` 行号提取，规避 `#1471`。Windows 真窗交互与 DPI 手感归入 Wave M4 HITL 统一核验。

- [x] `RightInspector`（可拖拽分栏 `ui.Split(...).Second().Collapsed(...)`、最大化隐藏中栏、`ui.Segmented` 标签切换）。
- [x] `DiffViewerTab`（`editor.DiffView` `Split`⇄`Unified`、PR 式对比、单文件安全回滚二次确认）。
- [x] `GitGraphTab`（虚拟化 `ui.List` 提交图、懒加载详情、精确路径补丁过滤与基线/候选 SHA 对照）。
- [x] `FilesSummaryTab`（懒展开目录树、递归搜索、多 Tab 切换、切仓库清空缓存、只读 `editor.View` 代码与图片预览）。
- [x] `MarkdownViewerEditor`（YAML frontmatter 折叠、`preview`/`split`/`source` 三态、`truncated` 强制只读、`Ctrl+S` 与未保存脏改动确认）。
- [x] `ConfluenceCardView` / `SessionResultCards`（L0/L1/L2 分级汇流卡、验证结果卡含历史结果标注、派工结果卡，严守 `ExecutorExited != AcceptancePassed` 与零自动合并）。
- [x] `AcceptanceSpecCard`（规约确认与版本化展示、5 桶计数、历史版本只读禁用人工确认）。
- [x] `AcceptanceEvidenceDrawer`（L1 逐条证据清单与 L2 只读 `editor.View` 万行命令日志/`Find()`/产物深钻，忙碌时锁定防 `Escape` 关闭）。
- [x] `HandoffPreviewModal` / `TributaryHandoffAction`（跨 Agent 可移植交接导出/离线 JSON `mygo.Dialog.Open`/预览、10 类风险色阶、覆盖接收执行器重置确认与忙碌锁定）。
- [x] `GuardApprovalBanner`（严格守卫审批放行/拒绝，绑定 `attempt_id` 与 `policy_version`，候选变更自动作废旧项）。
- [x] `RecoveryActionBanner`（异常恢复现场双状态徽章、折叠 Git 事实、不兼容 `schema_version` / 损坏记录严格只读告警）。
- [x] 权威快照调和接线（直连 L0 `workflow.ApplyStateDelta`、缺口自动只读重同步、候选 SHA 变动作废旧审批、零自动合并）。
- [x] **`FLOW-C1 / #11`**：Diff / 日志 / 验证输出有界引用到草稿（`1,200` 字符 / `24` 行上限、保留用户输入、绝不自动发送、候选推进标 **`旧候选`**；已在原生 UI 落地）。

## Wave M3：Agent 诊断 `#26`、命令面板、设置与发布打包（7 / 7）

- [x] `AgentsView`（Agent 探测列表、启用/默认配置）。
- [x] **`#26` Agent 就绪 / 能力 / 配置来源诊断**（已在原生 UI 与只读探测层落地）。
- [x] `SettingsModal`（工作台配置、扩展插槽只读查看与目录选择原生对话框）。
- [x] `CommandPalette`（键盘快捷唤起与命令派发）。
- [x] `TopBanners` / `AppOverlays` / `ErrorBoundary`（全局告警、状态提示与错误分类边界）。
- [x] `CGO_ENABLED=0 go tool mygo build -skip-installer` 与 `--self-test` 打包流水线打通（`desktop-native/scripts/build-windows.ps1`）。
- [x] `.github/workflows/ci.yml` 增补 `desktop-native` `windows-latest` CI 泳道（已授权接入）。

## Wave M4：Wails 整块退场与 Windows 真窗 HITL 门禁

> 2026-12-27 记录：用户在实窗启动 `desktop-native/dist/windows-amd64/dfs-flow 工作台.exe` 后确认「就这样吧，先收 PR、先退场 Wails，后面再慢慢磨界面」。因此本 PR 整块移除 Wails v3 + React 19（`desktop/`、`internal/frontend_css_test.go` 与对应 CI 步骤）并在 `internal/arch_test.go` 增补退场防回归护栏。下面真窗专项核验仅勾选已完成实证项，其余专项留作后续视觉精修波次一并复核。

- [x] 上述 Wave M1–M3 项 **100% 勾选**（无遗留未豁免项）。
- [x] **Windows 真窗 HITL — IME**：`FLOW-D1 / #19` 选型期 Tier-A 实窗通过（中文组合态、候选窗、提交/取消）。
- [x] **Windows 真窗 HITL — OLE 粘贴**：`FLOW-D1 / #19` 选型期 Tier-A 实窗通过。
- [x] **Windows 真窗 HITL — DPI**：`FLOW-D1 / #19` 选型期 `100%`/`150%` 实窗核对通过（跨屏持续留意上游 `#4234`）。
- [ ] **Windows 真窗 HITL — 关闭取消**：推迟至真实使用时验证（单测与 `close_guard.go` 已覆盖）。
- [ ] **Windows 真窗 HITL — 断线重同步**：推迟至真实使用时验证（控制器单测已覆盖）。
- [ ] **Windows 真窗 HITL — 安全不变量**：推迟至真实使用时验证（单测与 `--self-test` 已覆盖）。
- [x] 自动化护栏：`go test -race ./...`（`len(tt.Untracked()) == 0`、`len(tt.OwnedWrites()) == 0`）与 `dfs-cli run` 全绿。
- [x] Zero-Patch Gate 复核：`desktop-native/go.mod` 无任何指向 MyGo 的 `replace`，`internal/arch_test.go` 规则 9 守护 Wails/React 退场不回归。

## 后续演进：ADR-0015 原生 Agent 外壳与 Alma 对标（已合入主干）

- [x] 上下文用量指示器（`internal/views/context_usage.go`：基于最新 `usage_update`、`50%/75%/90%` 三档着色、缺失显示 `上下文 未知`；headless `ui.NewTester` 已验证，三 Agent 真实窗口轮次推送待实测）。
- [x] 真窗多控件布局、Diff 提交可读性、测试配置隔离与默认零端口 MCP（PR `#43`，`7050141`）。
- [x] 双插槽语音听写与可搜索收藏模型选择器（PR `#44`，`6631384`；真窗听写与模型切换待实测）。
- [x] Ubuntu CI 锁竞态根因修复与 PR `#42` 跟进项清债（PR `#45`，`3f413b1`）。
- [x] Wave 1 日常高频交互打磨：意图驱动贴底跟随与「回到底部」、消息复制/编辑/重试、主河道草稿按会话隔离、`@file` 文件补全、全局快捷键、大输入框切换、侧栏筛选与注意力徽章（PR `#46`，`0e2fdb3`）。
- [x] Wave 2 可选 `dfs-cli` 工具链联动（回执状态徽章、受白名单约束的 `run`/`check --mode ci`、Markdown 回执复制、`inspect --stats/--events` 只读诊断与脱敏上游 Issue 草稿、确认式 `.dfs.toml` 初始化）与 Diff 行内批注队列（PR `#47`，`4b7321c`）。
- [x] ADR-0016 外部 CLI 契约与窄 ACL：`dfs-cli` `schema_version: 1` `--json` 只读解析（失配 fail-closed、仅不支持 `--json` 时回退旧文本、严格分离 `stdout`/`stderr`）、双槽单飞合流刷新与结构化回执/统计/事件弹窗（PR `#48`，`744dddd`；上游 `ROM4n2/defensive-cli#143` 已关单）。
- [x] 工作台能力对标落地与 Dependabot：MyGo `v1.0.0-beta.16`→`v1.0.0-beta.19` 零补丁升级、上下文与轮次遥测 L1 `ui.Popover` 及高水位动作、L2 体系建议「回喂主河道 / 复制脱敏 Issue 草稿」、基于官方 `mygo/plugins/terminal` 的中栏底部可折叠 ConPTY 终端抽屉（`Ctrl+\``、选区引用、路径跳项目文件、随包 `ghostty-vt.dll`）与 `.github/dependabot.yml`（PR `#49`，`adae3d7`；真窗 HITL 待实测）。
- [x] `FLOW-C2 / #16` Windows ConPTY 人工接管闭环（PR `#54`，`95d5756`；Issue `#16` 已关单）。
- [x] Alma 对标 Wave A：排队追问队列、剪贴板截图粘贴/拖放、Markdown 路径跳转/代码块复制、后台原生通知与任务栏提醒（PR `#55`，`0df73ab`）。
- [x] Alma 对标 Wave B：轻量 Git 暂存/提交与聚焦刷新、窗口布局记忆、会话置顶/重命名、聊天内 `Ctrl+F`、输入历史 `↑/↓` 与 `/term` 受控终端入口（PR `#56`，`874d6f6`）。
- [x] `dfs-cli v5.5.0` `strict_env = true` 跨会话缓存与窄 ACL 影响诊断（PR `#57`，`d8a21f7`）。
- [x] 域结构重构、机械门禁（Rule 10–13）与 Alma 对标 / `#27` 收敛：统一 `sahilm/fuzzy` 模糊检索、L2 脱敏收敛与两档 Markdown 导出、逐轮/累计遥测分列、原生右键菜单/`PopoverMenuButton`/侧栏目录拖放/队列拖拽重排与安全即发、删除二次确认、导航历史与 `Ctrl+Tab`、快捷键速查、Diff 暂存分组筛选/全折展、Files 选区引用，并消除全仓 `wave_*`/`mN_*`/`_ux` 命名（当前分支）。
