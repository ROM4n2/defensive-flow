# 工作台内置终端、遥测状态条与 L2 进化闭环对标调研

> 基准日期：`2026-12-30` | 定位：面向 `dfs-flow` 原生 MyGo 桌面工作台（[ADR-0014](../adr/0014-mygo-native-desktop-migration.md) / [ADR-0015](../adr/0015-acp-first-native-agent-shell.md)）的四项高频能力对标与 OSS 复用核查结论。前置架构约束见 [docs/architecture.md](../architecture.md)。

## 1. 对标对象与版本快照（Tier A/B）

| 对象 | 关键版本 / 许可证 | 核查范围 |
| --- | --- | --- |
| `egoist/mygo` | `v1.0.0-beta.16`（当前仓内）→ `v1.0.0-beta.19`（最新，`2026-12-29`），MIT | `plugins/terminal`、`internal/pty/pty_windows.go`、`ui.Popover`、`ui.SplitVertical` 与 `beta.17`–`beta.19` release notes |
| `yetone/alma` (`desktop-native/`) | `github.com/yetone/alma`（`pushed_at: 2026-12-30`），MIT | `desktop-native/go.mod`（仍锁 `mygo v0.7.4` + `2.62 MB mygo.patch`）、`artifacts_term.go`、`chatview_split.go`、`bd_dock.go` |
| OpenAI Codex Desktop App | Tier B 公开文档与产品形态 | Worktree 隔离、底部终端/日志抽屉、右侧 Diff 审阅、`/plan` 与上下文管理 |
| Zed Agent Panel | Tier B 公开文档与产品形态 | 底部可折叠终端抽屉（`Ctrl+~`）、右侧/左侧 Agent 面板与水平宽度权衡 |

## 2. 四项能力对标矩阵与选型结论

### A. 可插拔内置 PTY 终端（Wave 2 目标，P0）

- **标杆对比**：
  - **Alma**：放在右侧 Artifacts Tab，隐藏时保活进程，并支持终端选区一键引用回喂输入框（`artifacts_term_quote`）。因锁在 `mygo v0.7.4`，自研了 `artifacts_term_vt.go` 终端仿真层。
  - **Codex App / Zed**：底部可折叠抽屉（`Ctrl+\`` / `Ctrl+~`），优先保住代码/Diff 面板的水平宽度。
- **复用结论（零自造轮子）**：
  - 直接复用官方 `github.com/egoist/mygo/plugins/terminal`（MIT、**`CGO_ENABLED=0`**）：内部以纯 Go `kernel32.dll` 调用 Windows 原生 ConPTY（`pty_windows.go`），并通过 runtime FFI 加载 Ghostty `libghostty-vt`（无需 CGO）。
  - `mygo build` 会在构建期下载并按 SHA-256 校验 `ghostty-vt.dll`，随发布目录一同打包，**正式 `.exe` 运行期零联网、不弹防火墙**。
  - **`beta.18` 修复了 3 个关键终端问题**：启动中关闭终端能正确结束 shell、移走焦点不丢后续输入、快速滚轮不倒退；因此推进 Wave 2 前同步升级至 `v1.0.0-beta.19`。
- **交互布局**：
  - 采用 **中栏底部可折叠抽屉**（`ui.SplitVertical(...).Second()` + `Ctrl+\``），不继续拥挤右侧检查器（已含 `Git Graph / 改动 Diff / 项目文件`）。
  - 按仓库/Worktree 分多标签并保活；保留外部终端（`wt.exe`/`pwsh.exe`）作为兜底。
  - 集成 `Options.LinkAt`（报错文件路径点击跳右侧「项目文件」）与选区 Quote 回喂输入框（复用 `quote_chips.go`）。
- **无头单测与生命周期风险**：
  - `go test` 无头单测中若直接调用 `terminal.New`，缺少本地 DLL 时可能触发下载或失败；因此控制器与视图单测必须经抽象接口/桩隔离，不强依赖真实 DLL。
  - 关闭窗口、切换/移除项目或中止确认时必须显式回收所有存活 PTY，防止残留孤儿 `pwsh.exe`。

### B. 会话上下文与遥测状态条（Wave 1，P1）

- **现状核查**：
  - `desktop-native/internal/views/context_usage.go` 已实现 L0 进度条与四档告警（`<50%` / `[50%,75%)` / `[75%,90%)` / `>=90%`）；`internal/executor/acp_controls.go` 已监听 `usage_update`。
  - `github.com/coder/acp-go-sdk` 的 `PromptResponse.Usage` 提供可选 `InputTokens`、`OutputTokens`、`CachedReadTokens`、`ThoughtTokens`、`TotalTokens`（unstable 字段）。
- **设计结论（L0 静默 + L1 展开）**：
  - **L0**：不新增常驻仪表盘行；仅将现有进度条升级为可点击胶囊，若存在上一轮耗时则追加紧凑文本（如 `· 4.2s`）。
  - **L1（`ui.Popover`，`ui.SideTop`）**：点击展开详情，严格区分**「上下文窗口占用（来自最新 `usage_update`）」**与**「本轮 / 累计 Token 遥测（来自 `PromptResponse.Usage`）」**，严禁把逐轮请求 Usage 累加进窗口占用。
  - **高水位行动入口**：仅在 Agent 实际声明 `compact` 斜杠命令时显示「压缩上下文 (/compact)」；主河道提供「新建干净对话」（`>=75%` 时高亮）。

### C. L2 体系进化闭环一键化（Wave 1，P1）

- **差异化定位**：竞品无此模型，是 `dfs-flow` 河道模型与分级汇流（[04-river-flow-model.md](04-river-flow-model.md)）的独特闭环。
- **现状核查**：`internal/app/tributary_exec.go` 已提取 `SystemicSuggestion`，`confluence_card.go` 已渲染提示块，但仅为只读文本。
- **设计结论（非破坏、零静默外写）**：
  - 在「体系改进建议」卡片补 2 个轻量按钮：**「回喂主河道处理」**（切至主河道并将结构化建议追加进草稿框，保留原有草稿、绝不自动发送）与**「复制脱敏 Issue 草稿」**（复用 `redactHostPaths` 剥离宿主机绝对路径，提醒提交前先用 `gh issue list` 去重）。

### D. 多会话 / 多支流并列分屏 ADE（P3 暂缓）

- **标杆对比**：Alma `chatview_split.go` 实现递归分屏树（每窗格最小 `280px` + 拖拽落区 + per-pane store）；Codex App 坚持侧栏多 Worktree 线程切换，不做无限嵌套分屏。
- **结论**：暂缓递归分屏树。它需要将对话流、输入框、模型菜单与光标全面改造为 per-pane store，并极易将 3 栏布局挤压到窄条，与河道模型「降低 $O(N)$ 打地鼠疲劳」的目标冲突。若未来真机高频出现双河道对照需求，仅考虑受控的**最多 2 栏双泳道模式**（开启时自动折叠右侧检查器）。

## 3. 立项前置六点模块化核查

| 核查项 | Wave 1（B + C） | Wave 2（A 内置终端） |
| --- | --- | --- |
| 1. DAG 与叶子正交 | L0 增 `TurnTelemetry`，L1 `executor` 填充，L2 `app` 导出脱敏草稿，L3/L4 消费；零反向依赖 | `mygo/plugins/terminal` 仅留在 `desktop-native/`（L3/L4）；根 `go.mod` 不引入 MyGo |
| 2. 反上帝文件预算 | 新增 `context_telemetry_popover.go`、`systemic_draft.go`；`desktop-native/**/*.go` 均 `<= 350` 行 | 独立 `terminal_drawer.go` / `wire_terminal.go` / `terminal_session.go`，不堆入 `app_shell.go` |
| 3. 扩展插槽复用 | 复用 `SessionControlsSnapshot`、`ControlsActions`、`DeliveryActions`、`redactHostPaths` | 经 `app.TerminalPort` 校验目录，与现有外部终端并存 |
| 4. 业务逻辑解耦 | 脱敏草稿生成在 L2 `internal/app`；窗口占用与单轮 Token 严格分离 | 终端生命周期与进程回收集中在 L3 控制器，视图只做渲染与动作派发 |
| 5. 渐进式披露 | L0 紧凑胶囊 → L1 `ui.Popover` 明细与按需高水位动作 | 默认折叠（`Ctrl+\`` 按需打开），隐藏时保活 |
| 6. 开源复用前置门禁 | 零新依赖，复用 MyGo 内置 `ui.Popover` | 复用官方 `mygo/plugins/terminal`（MIT，零补丁） |
