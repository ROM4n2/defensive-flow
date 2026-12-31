# ACP 分叉/挂载、外部 MCP 透传与交互打磨调研（Benchmark）

> 基准日期：`2026-12-31` | 新增依赖：**0**（全部基于仓内 `github.com/coder/acp-go-sdk@v0.20.0`、`github.com/egoist/mygo@v1.0.0-beta.19` 与标准库/`golang.org/x/sys/windows/registry`）

## 1. ACP 会话分叉与原生历史挂载

- **协议能力核验（`acp-go-sdk@v0.20.0`）**：
  - `SessionCapabilities.List` / `ClientSideConnection.ListSessions(Cwd, Cursor)` 支持按仓库目录分页列出远端 Agent 原生历史会话。
  - `SessionCapabilities.Fork` / `ClientSideConnection.UnstableForkSession(SessionId, Cwd, McpServers)` 支持从既有会话分叉新上下文而不污染原会话。
- **工程落地方案**：
  - 在 `*executor.SessionPool` 上以可选接口 `ACPSessionInspector` 暴露能力，不扩大 `SessionRuntime` 核心接口。
  - 分叉处于末尾且目标 ACP Agent 声明 `fork` 且会话空闲时，走 `acp_native` 原生分叉；历史中间节点分叉、非 ACP Agent 或 `fork` 不支持/忙碌时，自动回退为 `summary_fallback` 本地截断复制并附摘要恢复提示。
  - 挂载远端 ACP 会话仅创建本地引用记录（`ProviderSessionID`），不改动外部 Agent 存储。

## 2. 会话级外部 MCP 透传与 L2 只读 `gh` 查重

- **零全局配置污染**：参考 Alma 与 ACP 规范，`McpServer.Stdio` 为全部 ACP Agent 基线必选传输（`Args` 与 `Env` 必须非 `nil`）；`Http` / `Sse` 分别门控于 `mcpCapabilities.http` / `mcpCapabilities.sse`。
- **隔离边界**：禁止用户注册保留名称 `dfs-flow`；仅通过 `NewSessionRequest.McpServers` / `ResumeSessionRequest` 按仓库范围（`RepoScope`）临时透传，不触碰外部 Agent 全局配置文件；`mcpServersSignature` 包含传输、命令/URL、参数、环境变量与请求头，变更即自动重建长连接。
- **L2 只读查重**：基于 `sanitizeExportText` + `redactHostPaths` 提取脱敏关键词，经 `internal/proc` 以 10s 超时调用只读 `gh issue list --state open --limit <N> --search <q> --json number,title,url,state`；`gh` 缺失或未登录时返回 `Available: false` 优雅降级，严禁自动发帖或外写。

## 3. 安全纠偏（Steer）、草稿暂存与日常体验打磨

- **安全 `Steer`（严守 `#27` 边界）**：纠偏消息插入待发队列队头并标记 `纠偏` 徽章；`CanSafeCancelForSteer(hasActiveTool, hasPendingPerm)` 强制要求无活跃工具调用且无待审批权限请求时才允许中止当前轮次，否则保留队头等待本轮安全收尾后发出。
- **草稿暂存（`Alt+S`）**：借鉴 Alma `composer_stash.go`，按泳道维护上限 12 条的 LIFO 暂存栈，恢复草稿时若输入框非空自动互换，防止覆盖误丢。
- **全局字号缩放（`Ctrl+=` / `Ctrl+-` / `Ctrl+0`）**：借鉴 Alma `fa6_zoom.go`，复用 MyGo `ui.Preferences.TextScale`，夹紧至 `[0.85, 1.40]` 并通过 `WindowLayoutConfig.FontScale`（`omitempty`）持久化，零 schema 版本升级。
- **自然日分隔线与提问大纲**：借鉴 Alma `cz_dates.go`，在消息流本地自然日切换处插入轻量分隔标签（`今天` / `昨天` / `YYYY-MM-DD`），在对话顶栏提供 `大纲 (N)` 快速按轮次跳转。
- **Windows 原生通知 AUMID**：借鉴 Alma `fa6_aumid_windows.go`，在正式运行（跳过 `--self-test`、`go test` 与 `DFS_FLOW_DISABLE_AUMID=1`）时先向 `HKCU\Software\Classes\AppUserModelId\com.rom4n2.dfsflow.native` 注册 `DisplayName`，再调用 `SetCurrentProcessExplicitAppUserModelID`，避免 Toast 被 Windows 静默丢弃。
