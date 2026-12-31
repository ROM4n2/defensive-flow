# Alma 对标 Wave C、#27 收敛与域结构/门禁根治调研

> 基准日期：`2026-12-31` | 定位：记录 `egoist/mygo@v1.0.0-beta.19` 原生控件复用核查、`github.com/sahilm/fuzzy@v0.1.3`（MIT）引入依据、Alma `ex_thread_export.go`/`composer_queue.go` 借鉴、`#27`（2026-12-29）遥测与队列收敛，以及彻底根治 `wave_*` 命名与重复造轮子的机械门禁方案。前置宪章见 [docs/architecture.md](../architecture.md)。

## 1. 底座原生 API 与 Go OSS 复用结论

| 能力域 | 选型 / 复用底座 | 避免的重复造轮子 |
| --- | --- | --- |
| 侧栏行右键操作 | `mygo/ui` `Element.ContextMenu` + `m.Submenu` + `m.Item.Danger()` | 避免继续往行尾堆悬停按钮或自造弹出菜单 |
| 聊天顶栏导出菜单 | `mygo/ui` `ui.PopoverMenuButton` + `mygo.Dialog.Save` | 零自造导出弹窗与路径输入 |
| 队列拖拽排序 | `mygo/ui` `Element.Drag` / `OnDrop[queueDragItem]`（借鉴 Alma `composer_queue.go`）+ `↑`/`↓` 按钮兜底 | 零自研指针命中与重排动画逻辑 |
| 侧栏拖入项目文件夹 | `mygo/ui` `Element.OnFileDragHover` / `Element.OnFileDrop`（`Window.OnFileDrop` 兜底目录分流） | 解耦「侧栏加项目」与「输入区附文件」两域 |
| 快捷键速查与删除确认 | `mygo/ui.ShortcutText(mods, key)` + `ui.AlertDialog` | 零跨平台按键名拼接，防侧栏单点误删会话 |
| 统一模糊搜索与排序 | **`github.com/sahilm/fuzzy@v0.1.3`（MIT、零运行期传递依赖）**，经 `controller/search_match.go` 封装 | 消除 `palette.go`、`session_attention.go`、`completion.go`、`model_picker.go` 与 Diff 过滤 5 处重复 `strings.Contains(strings.ToLower(...))` |
| 敏感脱敏单一真源 | `internal/app/diaglog.go` `RedactSensitiveText` + `redactHostPaths` | 移除 `desktop-native/internal/views/error_boundary.go` 重复 `regexp` |
| 会话两档 Markdown 导出 | `internal/app/session_export.go`（借鉴 Alma `ex_thread_export.go`：精简/完整两档、单工具详情上限 `4096` runes、Windows 安全文件名） | 复用 L2 统一脱敏，不引入第三方渲染器 |
| 导航历史与 MRU 切换 | 轻量纯 Go `controller/nav_history.go`（不直接采用 `ui.Router`） | `ui.Router` 默认缓存 10 份页面树且无按 `sessionID` 剪枝与 MRU 排序，避免形成双状态源 |

## 2. `#27`（2026-12-29）遥测与队列安全性收敛

- **逐轮 vs 累计遥测分列**：`workflow.TurnTelemetry` 增量记录 `Model`、`Source`（`acp_prompt_response` / `acp_timing_only`）、`CacheReported`、`LastTurnSeq`、`UsageTurns` 与 `Cumulative*`；按 `LastTurnSeq` 去重防重复累加；缺失 `usage` 时清零本轮 Token 字段而不污染累计总量；严禁累加至 `ContextWindowUsage`。
- **队列安全边界**：空闲态提供「立即发」，忙碌或存在待审批权限请求时强制拒绝（绝不强杀活跃工具或绕过审批）。

## 3. 结构根治：消灭 `wave_*`/`mN_*`/`_ux` 命名与机械门禁（Rule 10–13）

- 将既有 `state_ux.go`、`state_wave_a.go`、`state_wave_b.go` 与 `wire_ux.go`、`wire_wave_a.go`、`wire_wave_b.go` 整块重构为长期稳定业务域（`chat_flow`、`composer_media`、`navigation`、`export`、`git_ops`、`terminal`），并重命名全部 34 个按波次/里程碑命名的测试文件。
- 新增 `internal/arch_hygiene_test.go`（随 `go test ./...` / `dfs-cli run` / CI 自动阻断，附正反例自证）：
  - **Rule 10**：禁止按 `wave*` / `m[0-9]*` / `_ux` 命名文件或 `Wave*`/`UX*` `State`/`Actions` 类型；
  - **Rule 11**：`controller` 禁导 `mygo/...`；`views` 禁导 `os`/`os/exec`/`io/fs`/`net/http`/`regexp`/MyGo 根包或 `plugins/...`/`sahilm/fuzzy`；
  - **Rule 12**：`controller`/`views` 非白名单禁手写 `strings.Contains(strings.ToLower(...), ...)`；
  - **Rule 13**：历史大文件行数棘轮（`session.go <= 760`、`tributary_exec.go <= 820`）。
- 在 `AGENTS.md` 新增「编码前强制三查（Pre-Code Reuse Gate）」并在 `docs/architecture.md` 新增「§2.5 仓内公共能力与底座复用索引」。

## 4. 立项前置六点模块化核查

| 核查项 | 本轮落地结果 |
| --- | --- |
| 1. DAG 与叶子正交 | L0 `workflow/session_controls.go` → L1 `executor/acp_controls.go` → L2 `app/session_export.go` + `app/diaglog.go` → L3 `controller/` + `cmd/dfs-flow-native/` → L4 `views/`，经 Rule 1–12 机械守护 |
| 2. 反上帝文件预算 | 所有 `desktop-native/**/*.go` 严守 `<= 350` 行；监控大文件由 Rule 13 棘轮锁死 |
| 3. 扩展插槽复用 | 复用 `coreWorkbenchManifest().Commands`、`extractEditorQuote` 模式与 `mygo` 原生控件 |
| 4. 业务逻辑解耦 | 模糊检索、脱敏、导出渲染、导航历史、队列重排全部收敛于 L2/L3 纯函数 |
| 5. 渐进式披露 | 导出入口收于 `PopoverMenuButton` / 右键子菜单，快捷键收于速查弹窗，遥测明细收于 L1 Popover |
| 6. 开源复用前置门禁 | 仅新增经用户批准的 `github.com/sahilm/fuzzy@v0.1.3`（MIT、零传递依赖）至 `desktop-native/go.mod`，根 `go.mod` 零变更 |
