# 对标 Alma：UI 减法、终端停靠位、额度胶囊、BTW 只读旁聊与轻量产物预览

> 整理基准日期：`2027-01-02` | 前置上下文：[15-acp-fork-mcp-steer-polish-benchmark.md](15-acp-fork-mcp-steer-polish-benchmark.md)、[16-external-session-discovery-benchmark.md](16-external-session-discovery-benchmark.md) | 架构红线：[docs/architecture.md](../architecture.md)

## 0. 核心结论

- **0 新增依赖、0 MyGo 补丁、0 WebView2**：基于仓内既有 `github.com/egoist/mygo@v1.0.0-beta.19`、Go 标准库（`encoding/json`、`net/url`、`os`、`io`、`weak` 等）以及 `internal/proc` / `controller` / `internal/app` 既有原语即可完成全部闭环，满足 `internal/arch_test.go` Rule 8 零补丁门禁。
- **本波拆解为四块可独立合流能力**：
  1. **UI 减法 + 终端停靠位（`bottom` ↔ `right`）+ 检查器稳定标签槽位**（本提交先行落地底座与预留槽位）；
  2. **本地订阅额度胶囊**（只读零凭据接触，挂接于左栏底部 `// [slot] quota capsule`）；
  3. **BTW 只读旁聊**（独立运行时键与输入状态，挂接于检查器 `// [slot] side_chat tab`）；
  4. **轻量化产物预览面板**（单层右侧检查器按需显示，挂接于检查器 `// [slot] preview tab`）。

## 1. MyGo `v1.0.0-beta.19` 原语核验

| 原语 / 源码位置 | 核验结论 | 踩坑与工程对策 |
| --- | --- | --- |
| `plugins/terminal/view.go` + `compress.go` + `remount_test.go` | `terminal.View(t)` 重挂时复用 `t.v` 缓存并执行 `t.stopCompression()`、`t.draw.Store(&draw)`；旧视图 `ui.OnCleanup` 以 CAS 守卫仅停定时器、释放输入态并延迟 5s 压缩，**不调用 `t.Close()`、不销毁 ConPTY 句柄或 VT 回滚缓冲** | 同一 `*Terminal` 同一时刻仅允许挂载一个 View；`SplitElement.Collapsed` 仅 `Hidden(true)` 不卸载子树，因此中栏 `SplitVertical` 第二格必须用 `ui.DynamicOn` 仅在 `bottom` 模式渲染抽屉，严禁双挂载 |
| `ui/flow.go` `ui.DynamicOn` | 先构建新子树再 `defer old.Dispose()`，配合终端视图 CAS 守卫可平滑跨槽位迁移；保持外层 `SplitVertical` 常驻可使 `ChatPane` / `composer` / `ChatScroll` 零重建 | `wire_terminal_pane.go` 原先在每次 `Render()` 无条件调用 `.Focus()` 会抢焦，须改为 `atomic.Bool` 单次聚焦标志，仅主动展开/新建/点击标签时触发 |
| `ui/tabs.go` `ui.SegmentedBase` | 与 `ui.Segmented` 同属 `RoleRadioGroup`/`RoleRadio` 族（规避旧 Tabs 问题），支持 `s.Wrap(true)` 与紧凑内边距 | 默认 `ui.Segmented` 在 `320px` 窄栏下 6 个标签内边距加文案超 `400 DIP` 必溢出重叠；改用 `SegmentedBase` + `Padding(3, 7)` + `FontSize(11)` + `Wrap(true)` 并保留原长标签兼容 `--self-test` |
| `ui/markdown/view.go` `Options.Menu` | `ShareSelection == false` 时右键菜单直接收到精确选中 Markdown 字符串 | 无 `OnSelectionChange` 推送事件与划词悬浮条，采用右键菜单 + 消息动作按钮替代 |
| `ui/markdown.Options.CodeBlock` / `Code` | 支持包裹 `DefaultCodeBlock(b)` 并在块头挂自定义按钮 | 钩子体只执行一次，流式场景必须在 `ui.Dynamic` 内读取 `b.Code()` / `b.Open()`；`ChatMDOptions` 须独立于预览用的 `MDOptions` 防止递归出现「在右侧预览 / 旁聊追问」 |
| `ui/markdown.Options.OnLink` + `ui.SafeToOpen` | `OnLink` 返回 `true` 可完全拦截链接打开 | `ui.SafeToOpen` 默认放行任意明文 `http://` 与 `mailto:`，必须在应用层前置 `net/url.Parse` 严格白名单（仅 `https://` 与严格匹配 `localhost`/`127.0.0.1` 的 `http://`），被拒链接返回 `true` 阻断穿透 |
| `ui/editor.View` + `ui/syntax` | 支持只读代码高亮、行号与复制 | 内置词法器无 Mermaid；已于后续 [ADR-0017](../adr/0017-pure-go-mermaid-rendering.md) 准入 `xmengnet/go-mermaid@v0.2.0`（仅 `desktop-native/go.mod`）经 `ui.ParseSVG` 实现原生矢量图渲染，失败/未闭合流式自动回退源码 |
| `ui.Popover` / `ui.PopoverMenuButton` | 原生支持自动翻转、Escape/外点关闭、动态菜单项 `.Checked()` / `.Disabled()` | 用于精简 `chat_header.go`（收拢导出 MD 三项、外部终端、终端停靠位与 DFS 状态）以及后续额度详情 Popover |

## 2. UI 减法、检查器标签槽位与终端停靠位

- **左栏（`sidebar.go`）**：移除无测试引用的死按钮 `插件 · 预留`（净减 4 行）；在 `ui.ScrollView()` 结束与底部设置栏之间固定预留 `// [slot] quota capsule`，避免项目树滚动时将额度胶囊滚出视野。
- **顶栏（`chat_header.go`）**：左侧取消 `s.Wrap(true)`，`Repo / Title` 改为单行防抖动（`MaxLines(1)` + Tooltip 完整标题），轮次与护栏徽章降噪为低对比静音胶囊（兼容既有 `views_chat_test.go` 与 `views_palette_test.go` 断言）；右侧保留高频开关 `大纲`、`内置终端`、`检查器`，将其余操作收拢进 `更多 ⋯` `ui.PopoverMenuButton`。`project_home_header.go` 暂不改动以维持既有测试契约。
- **检查器标签（`state_inspector_tabs.go` + `inspector_shell.go`）**：
  - `state_inspector.go` 已达 334/350 行，禁止塞新字段；使用独立 `state_inspector_tabs.go`（基于 `weak.Pointer[InspectorState]` + `runtime.AddCleanup` 惰性绑定，零内存泄漏、零旧结构膨胀）。
  - 稳定字符串 Tab ID：`graph | diff | files | side_chat | preview | terminal`；常驻显示 `Git Graph` / `改动 Diff` / `项目文件` / `旁聊`，按需显示 `预览` / `终端`，动态维护 `visibleTabs <-> SegIndex` 映射并向后兼容直接读写 `ActiveTab`（`0/1/2` 或 `-1`）。
  - `wire_inspector.go` 显式拦截 `side_chat` / `preview` / `terminal`，严禁落入 `default:` 误触发 `ReadRepoGitGraph`。
- **终端停靠位（`bottom` ↔ `right`）**：
  - `internal/workflow/layout.go` 新增 `TerminalDock`（`json:"terminal_dock,omitempty"`）与 `NormalizeTerminalDock`（仅认 `"right"`，空值或非法值回退 `"bottom"`），零 schema 升级。
  - 切换停靠位仅更新 `DockMode`、联动检查器 `terminal` 标签可见性/展开态并异步持久化布局，**绝不调用 `t.Close()` 或重建 `*Terminal`**；关闭最后一个标签时隐藏 `terminal` 标签并回退至上一个非终端标签。

## 3. 本地订阅额度胶囊（零凭据接触调研实测）

| Provider | 只读数据源 | 关键 Schema / 约束 | 缓存 TTL / 超时 | 实测副作用与降级 |
| --- | --- | --- | --- | --- |
| **Codex / ChatGPT** | `~/.codex/sessions/**/*.jsonl` 尾部扫描（禁读 `auth.json`） | `event_msg` + `payload.type=="token_count"` + 非空 `rate_limits`；`resets_at` 为 **10 位 Unix 秒** | 60s（按 mtime+size 失效）/ 单文件尾 16MB、最多扫 5 个文件、500ms `ctx` | 实测最新 rollout 文件达 **66.7 MB / 72.7 MB**，尾 8 MB 内含 **12 行 >64 KB**（单行最大 **2.82 MB**），禁止 `bufio.Scanner` 默认 64 KB 缓冲；且末尾可能仅含 `limit_id:"premium"` 与空 `primary/secondary`，须继续回溯优先 `limit_id:"codex"` |
| **Antigravity (`agy`)** | 经 `internal/proc` 调 `agy usage --json`（`Stdin: nil`、`HideWindow`、Job Object） | `status=="SUCCESS"`、`command.data.groups[].buckets[]`（`id`/`window`/`remaining_fraction`/`reset_time`/`disabled`） | 5min + singleflight / `10s` 上限 + `3s` 宽限 | 本机 `1.6.1` 单次实测耗时 **5.73s**（`EXIT=0`）；虽不改认证配置，但**会写入 CLI 自身的 `cache`/`cli.log`/`conversation_summaries.db(-shm/-wal)`/`conversations`/`crashes`/`log`**。须作为默认关闭的设置开关或手动刷新；`disabled:true` 须忽略假 `100%`；失败静默降级且错误经 `RedactSensitiveText` 脱敏 |
| **Claude Code** | 无零凭据实时源（`~/.claude.json` 无额度字段，`claude /usage` 为交互 TUI） | — | — | 严禁读取 `.credentials.json` 或携 OAuth token 调外网 API；UI 不渲染伪额度 |
| **CodeBuddy / WorkBuddy** | 无实时剩余额度/重置倒计时文件（仅低额度提醒确认周期与 UI 计数） | — | — | 首期跳过，严禁读取扩展 auth 目录 |

- **关于 `codex app-server` 与第三方网关**：`codex app-server` 存在常驻 daemon/SQLite 干扰风险，首期坚持纯 JSONL 只读；本地第三方网关（如 Magpie）缓存文件含邮箱/账号标签等高敏 PII 且 CLI 会主动请求外网，不纳入默认依赖。

## 4. BTW 只读旁聊与轻量化产物预览设计约束

- **独立隔离与只读防线**：使用独立运行时键 `<sessionID>:btw`（独立连接槽位、独立 `ProviderSessionID` 与取消键）；强制 `executor.PermReadOnly`、`PermissionPrompter: nil`、`MCPServers: nil`、`OnControls: nil`、`ResumeID: ""`；严禁复用 `ForkSession`（其使用 `PermNativeShell` 且落盘污染会话列表）。
- **状态与输入隔离**：独立 `DraftSide`/`SideSending`/`SideStream`/`SideQuotes`/`SideMessages`，禁止旁聊嵌套旁聊，不支持 `/branch`、`/verify`、`/compact`、`/term`。
- **交互入口**：`/btw <问题>`（补全带参语义）、`Ctrl+Alt+S`（提示非美式 Windows 键盘 `AltGr` 冲突并保留按钮/命令入口）、Markdown 右键划词引用（挂载紧凑引用胶囊 + Popover 悬停预览）、整条消息「旁聊」按钮、以及「回填主输入框」（经 `AppendQuoteToDraft` 有界追加，绝不覆盖主草稿或自动发送）。
- **上下文注入**：仅首轮（或切换 Profile）截取主会话最近 10 条消息，复用 `truncateUTF8` 与 `sanitizeExportText` 拼装只读摘要；事后复用工作树快照做脏区告警。
- **单层检查器产物预览**：不复制 Alma 的双层右侧栏；纯函数从围栏代码块提取 `mermaid`（不限行数）、长 Markdown（≥8 行）与长代码（≥12 行），流式未闭合块标记 `Streaming: true`。

## 5. 显式非目标（Non-Goals）

- **不引入新依赖或 MyGo 补丁**：拒绝 WebView2、SQLite 驱动、第三方 HTTP/额度 SDK 与 Mermaid JS 引擎。
- **不接触任何凭据或外网私有额度接口**：严禁读取 `auth.json`、`.credentials.json`、OAuth token 或扩展 auth 目录。
- **不做递归分屏树或双层右侧检查器**：保持单层检查器 + `bottom`/`right` 双停靠位。
- **不在本波引入实时 Mermaid 图形渲染器**：诚实降级为结构摘要 + 只读源码，确有需求另立 ADR。
- **不让旁聊写入主会话历史或复用 `ForkSession`**：零污染主河道 `ProviderSessionID`、`session.json` 与 `messages.local.jsonl`。
- **不改动现有棘轮监控大文件核心结构**：`state_inspector.go`（零新字段）、`session.go`、`session_runtime.go`、`tributary_exec.go`、`acp.go` 均保持稳定边界。
