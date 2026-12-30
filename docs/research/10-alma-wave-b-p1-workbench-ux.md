# Alma 对标 Wave B（P1）：轻量 Git 交付、持久布局、高频导航与交互终端日常入口

> 基准日期：`2026-12-31` | 定位：承接 [Wave A 调研](09-alma-wave-a-dev-ux-benchmark.md)，完成 P1 三项高频减切上下文能力（轻量 Git 交付与聚焦刷新、工作台布局记忆与高频导航、`FLOW-C2` 交互终端日常入口）的 OSS 复用核查与 5 层模块化设计。前置约束见 [docs/architecture.md](../architecture.md)。

## 1. 对标与依赖复用结论（Tier A，0 新增依赖）

| 能力项 | 对标来源 | 复用底座与选型结论 |
| --- | --- | --- |
| **P1-5 轻量 Git 交付 + 聚焦刷新** | Alma `artifacts_git_sections.go` / `artifacts_files_watch.go` | **0 新增依赖**：Git 暂存/取消暂存/提交复用现有 `internal/workspace.GitManager`（经 `internal/proc` 唯一子进程出口）及已解析的 `WorkingTreeFile.Staged`；自动刷新采用 `mygo.Window.OnFocus`（`2s` 防抖冷却）+ 轮次/操作后静默刷新，**暂不引入 `fsnotify`**，避免 Windows `ReadDirectoryChangesW` 句柄锁目录干扰 `git worktree remove` 与 `.git` 抖动。 |
| **P1-6 布局记忆 + 置顶/重命名 + `Ctrl+F` + 输入历史 `↑/↓`** | Alma `c3_window.go`、`sidebar_menu.go`、`composer_history.go` | **0 新增依赖**：窗口位置/尺寸/最大化与栏折叠态复用 `mygo.Window.Bounds()`/`IsMaximized()`/`SetBounds()` 与既有原子持久化 `RunIndex`/`WorkbenchSettings`；输入历史复用 `ui.TextAreaElement.TextSelection()` 实现首行/末行保护（不抢占多行编辑与 IME 组合态）。 |
| **P1-7 `FLOW-C2` 受控交互终端日常入口** | [FLOW-C2 规格](../specs/2026-12-31-flow-c2-windows-interactive-terminal.md) | **0 新增依赖**：复用已合入的 `Service.StartInteractiveCommand` 与 `attachInteractiveTerminalTab`，仅新增底部终端抽屉「受控运行」入口与 `/term <cmd>` 内置斜杠指令；默认 ACP/CLI 轮次与 `dfs-cli run` 仍保持 100% 非交互。 |

## 2. 安全红线与边界约束

1. **Git 交付零越权**：仅提供单文件/全量 Stage & Unstage 与普通 `git commit -m <msg>`（严禁 `--no-verify`、`--amend`、自动合并或自动推送）；严格路径校验并拒绝操作 `.git/` 元数据与符号链接目标。
2. **布局恢复防离屏**：窗口宽高夹紧至 `[980×680, 3840×2160]`（侧栏宽度 `[210, 360]`），剔除异常离屏坐标，防止副屏拔出或损坏 JSON 导致窗口不可见。
3. **会话元信息向后兼容**：`SessionRecord.Pinned` 使用 `omitempty`，旧 `session.json` 零迁移；`ListSessions` 保持「置顶优先，其次按 `UpdatedAt` 倒序」。
4. **输入历史不破坏编辑体验**：仅在无修饰键、无选区、未处于 IME `Composing()`、无补全弹层，且输入框为空或仍等于上次召回文本时生效；多行内容仅在光标位于首行时响应 `↑`、末行时响应 `↓`。

## 3. 立项前置六点模块化核查

| 核查项 | Wave B（P1）落地设计 |
| --- | --- |
| 1. DAG 与叶子正交 | L0 `workflow/layout.go`（零 I/O）→ L1 `workspace/working_tree_ops.go` → L2 `app/diff_ops.go` + `app/session_meta.go` + `app/catalog.go` → L3 `controller/`（`input_history.go`、`chat_search.go`、`cmd_split.go`、`inspector_git_ops.go`、`session_meta_ctrl.go`）→ L4 `views/` 与 `cmd/dfs-flow-native/` |
| 2. 反上帝文件预算 | 所有新增与修改的 `desktop-native/**/*.go` 均严格 `<= 350` 行；新建独立 `*_wave_b_test.go` 与 `diff_git_bar.go`、`chat_search_bar.go`、`session_rename_dialog.go`、`terminal_interactive_launch.go` |
| 3. 扩展插槽复用 | 复用 `WorkbenchSettings`、`InspectorBackend`、`ProjectSessionBackend`、`InteractiveTerminalBackend`、`CompletionItem` 与 `openEmbeddedTerminal` 抽屉 |
| 4. 业务逻辑解耦 | 输入历史状态机、聊天搜索匹配、命令行分词与窗口尺寸夹紧均沉淀在 L0/L3 纯函数，零 MyGo UI 耦合 |
| 5. 渐进式披露 | Git 提交框与「受控运行」输入框按需展开；`Ctrl+F` 搜索条默认隐藏；侧栏置顶/重命名按钮遵循悬停显隐 |
| 6. 开源复用前置门禁 | **`0` 新增依赖**，全部复用仓内 `mygo@v1.0.0-beta.19` 与既有 `internal/workspace` / `internal/app` 基础设施 |
