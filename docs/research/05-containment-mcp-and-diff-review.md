# 05 · 协调者只读隔离、会话级 MCP 派工与未提交改动审阅

> 基准日期：`2026-12-21` | 证据等级：Tier A（本机真实二进制握手与 `--help` 实测）/ Tier B（业界产品公开文档与社区实测）

## 1. 本机 4 类 Agent 实测能力矩阵（Tier A，`2026-12-21`）

| Agent / 版本 | 只读 / Plan 模式 | OS 沙箱 / 工具白名单 | 会话续接（Resume / Load） | 临时 MCP 能力 | 已发现缺口 / 注意事项 |
| --- | --- | --- | --- | --- | --- |
| **`opencode-acp`**（`1.19.6 acp --pure`） | `session/new` 返回 `configOptions[id="mode", category="mode"]`，**默认 `build`**，可选 `plan`（`"Plan mode. Disallows all edit tools."`） | 仅依赖 `plan` 模式仍偏软（社区反馈偶有写 `.md` 或执行写盘命令）；支持进程级内存环境变量 `OPENCODE_CONFIG_CONTENT` 注入 `deny` 规则（零落盘） | `loadSession: true`，`sessionCapabilities.resume: {}`、`fork: {}`、`list: {}`、`close: {}` | `mcpCapabilities: {"http": true, "sse": true}` | **高危踩坑**：内置 `edit`/`bash` 不经由 ACP Client `WriteTextFile`/`RequestPermission`；当前 `session_runtime.go` 未切 `plan` 模式导致默认可写主仓库 |
| **`agy-acp`**（`agy.exe 1.6.1 acp`） | `session/new` 同时返回 `modes`（`currentModeId: "default"`，可选 `default` / `accept-edits` / `plan`）与 `configOptions[id="mode"]` | CLI 支持 `--sandbox`（终端受限沙箱）；`_meta.antigravity.systemPrompt.append: true` | `loadSession: true`，`sessionCapabilities.resume: {}`、`load: {}`、`fork: {}`、`list: {}`、`additionalDirectories: {}` | `mcpCapabilities: {"http": true}`（仅 `http`，无 `sse`） | `agy.exe acp` 还有 `--ide-mcp-port` 但依赖 `nc`，优先走标准 ACP `NewSessionRequest.McpServers`（HTTP） |
| **`codex-cli`**（`0.179.0`） | 无 ACP `plan` 模式；通过 `codex exec --sandbox read-only` 强制只读 | 原生 OS 级沙箱 `--sandbox read-only`、`--no-subagents`、`--ignore-rules`、`--ephemeral`；支持 `--output-schema` | `codex exec resume <id>` 继承线程初始沙箱，**不接受 `--sandbox` 参数** | 无一次性临时 HTTP MCP CLI 参数（`-c` 覆盖已标记 `deprecated`） | 派工继续走 ```` ```dfs-branch ```` 兜底（可评估 `--output-schema`）；`codex-acp` 留待后续按需评估 |
| **`claude-cli`**（`internal/executor/claude.go`） | 已使用显式工具白名单与 `--permission-mode dontAsk` | `--strict-mcp-config --disable-slash-commands --permission-mode dontAsk --tools Read,Grep,Glob` | `--resume <id>` | 支持 `--mcp-config <temp-json>`（非 ACP 原生，但可零全局污染注入） | 本机 Windows `claude.exe` 当前存在 `%1` 无法启动问题，暂不作为主 dogfooding 通道 |

> **SDK 基础（Tier A）**：仓内 `github.com/coder/acp-go-sdk v0.20.0` 已原生导出 `SetSessionConfigOption`、`SetSessionMode`、`ResumeSession`、`LoadSession` 及 `McpServer{Http, Sse, Stdio}`，无需引入新 Go 依赖。

## 2. 除 Plan 模式外，业界通用的五层只读隔离防线（Defense-in-Depth）

单靠提示词或单靠某一家 Agent 的 `plan` 模式都不足以保证协调者绝不误改主仓库。业界成熟运行时采用**五层纵深防御 + 渐进式披露**（正常洁净时保持界面极简静默，仅在异常或需要审计时展开）：

1. **协议原生模式锁（Protocol Mode Lock）**：ACP 建连后解析 `NewSessionResponse.ConfigOptions`（`category == "mode"`）或 `Modes.AvailableModes`，当 `Permission == PermReadOnly` 时自动切换至 `plan` / `ask` / `architect`。
2. **工具白名单裁剪（Tool Allowlist / Capability Stripping）**：在 CLI 层显式缩减工具面——如 Claude `--tools Read,Grep,Glob`、Codex `--no-subagents`，从源头去掉写工具与无控子进程派发能力。
3. **进程级零落盘硬权限 / OS 沙箱（Process-Scoped Hard Sandbox）**：不改用户磁盘配置文件，仅对当前子进程生效——Codex `--sandbox read-only`、`agy acp --sandbox`、OpenCode 内存环境变量 `OPENCODE_CONFIG_CONTENT`（`edit` / 写盘工具 `deny`）。
4. **物理工作区隔离（Detached / Read-Only Worktree，按需选项）**：严格高敏场景可将协调者挂载到只读/分离 Worktree；默认仍读主仓库以便实时感知用户未提交改动与上下文（避免盲区）。
5. **回合前后主仓库脏区差值守卫（Pre/Post-Turn Dirty Guard）**：协调者每轮开始前与结束后各采一次 `git status --porcelain` 快照；若发现未知第三方 Agent 绕过前四层改脏了文件，在消息下方渐进式展开告警条，展示受影响文件列表并直达右侧 Diff / 单文件回滚。

## 3. 会话级临时 MCP（Ephemeral Per-Session MCP）vs 侵入式 Hook/Skill

| 对比维度 | ORCA 式侵入式 Hook / Skill（坚决反对） | 会话级临时 MCP 工具（业界主流标准解） |
| --- | --- | --- |
| **磁盘 / 全局配置污染** | 往 `~/.claude/` 或仓库 `.claude/` 写入钩子与技能文件，脱离平台也持续影响模型 | **零文件写入**。经 ACP `NewSessionRequest.McpServers` 传入 `127.0.0.1:0` 内存 HTTP 端点 + 随机 Bearer Token，会话关闭即销毁 |
| **上下文与注意力开销** | Hook 强截断每一步并灌入大段流程纪律提示词 | 仅暴露 2 个极简工具（`dispatch_tributary`、`list_tributaries`），纯讨论时不触发、不劫持注意力 |
| **触发可靠性** | 依赖模型自觉遵守规则，易被外部全局规则（如 `dfs-debug`）压过 | 走大模型原生 Function Calling，结构化参数命中率远高于 ```` ```dfs-branch ```` 文本围栏 |

**业界并行派工三条主流路线对比**：
- **闭环宿主内置 Tool**（Claude Code `Agent`/`Task`、Antigravity `invoke_subagent`、Cursor Background Agent）：宿主直控模型 API，原生提供派工工具。
- **跨异构编排器 ACP + Ephemeral MCP**（Zed / `dfs-flow` 路线）：宿主不直控模型 API，而是复用官方 **`github.com/modelcontextprotocol/go-sdk`** 的 `StreamableHTTPHandler` 起临时 loopback HTTP MCP（**不手写 JSON-RPC**），经 ACP 注入协调者会话；不支持动态 HTTP MCP 的旧 CLI 降级回 ```` ```dfs-branch ````。
- **纯人工开线派**（Conductor / Superset / Vibe Kanban / T3 Code）：协调者不派工，全靠人手工点 `+ New Workspace` 建 Worktree 线程（易退化为人肉搬运工）。

## 4. 业界 Agent 平台未提交改动（Working Tree Diff）审阅面板对比

| 平台 | 未提交改动呈现方式 | 标配交互能力 |
| --- | --- | --- |
| **Codex App** | 右侧常驻 **Review Pane**，支持切换 `未提交改动` / `分支对比` / `上一轮改动` | 文件树 + `+N/-M` 统计、按文件回滚、Diff 行级 `+` 评论回喂对话 |
| **Conductor / Vibe Kanban** | 中心化 **Changes Panel**（如 `Cmd+Shift+D`），聚合当前 Worktree 全部未提交修改 | 文件清单 + Unified/Split Diff、行级评论回喂 Agent、顶栏 Rebase/Merge/PR |
| **Claude Code Desktop / TUI** | 聊天旁常驻实时刷新的 **`/diff` 面板**，编辑文件后自动更新 | 默认折叠生成物/噪声文件、按轮次聚焦改动 |
| **Zed / Cursor** | 原生 Git Panel + Multibuffer / AI Review Pane，区分 Staged / Unstaged | 文件/Hunk 级 Accept、Stage、Discard/Revert |
| **T3 Code** | 控制面内置 **Diff Panel**，按线程/Worktree 展示 `Uncommitted` 与分支对比 | 按轮次列出触及文件、针对改动发起追问 |

**`dfs-flow` 右侧 Inspector 渐进式披露映射**：
- **L0（默认常驻可见）**：协调者会话态不再隐藏 `改动 Diff` 标签，显示实时未提交文件数角标（如 `改动 · 3`）。
- **L1（切换审阅）**：顶部来源切换器支持 `主工作区未提交` / `支流 / 提交 Diff`，清晰区分 Modified / Added / Deleted / Untracked 与 `+N/-M`。
- **L2（安全微操作）**：提供**单文件回滚 / 放弃未提交改动**（二次确认）及外部终端打开；行级评论回喂主河道/支流作为后续 Backlog 增量演进。

## 5. 开源依赖复用核查表（Tier A，`2026-12-21` 实测）

| 能力模块 | 候选方案 | 版本 / 许可 | 传递依赖与扩展性评估 | 结论 |
| --- | --- | --- | --- | --- |
| **Go MCP Server**（M5c-2） | **`github.com/modelcontextprotocol/go-sdk`** | `v1.9.1` / Apache-2.0 & MIT（Anthropic/Google 官方） | 无 CGO；8 个直接依赖（`jsonschema-go`、`uritemplate`、`oauth2`、`time`、`jwt`、`segmentio/encoding`、`go-cmp`、`x/tools`）；原生 `StreamableHTTPHandler` 对齐 OpenCode `StreamableHTTPClientTransport` 与新协议修订 | **推荐采用** |
| Go MCP Server（备选） | `github.com/mark3labs/mcp-go` | `v1.10.0` / MIT | 额外拉入 `testify`、`spf13/cast`、`gopkg.in/yaml.v3` 及双套 jsonschema 库 | 暂不采用（官方 SDK 更干净） |
| Go MCP Server（手写） | 自研 `net/http` JSON-RPC | — | 易在 `Mcp-Session-Id`、SSE 混合流与协议版本协商处踩坑 | **否决（重造轮子）** |
| **Go ACP Client**（M5c-1） | **`github.com/coder/acp-go-sdk`** | `v0.20.0`（仓内已引入，代理最新） | 原生导出 `SetSessionConfigOption`、`SetSessionMode`、`ResumeSession`、`LoadSession`、`McpServer{Http}` | **直接复用** |
| **前端 Diff 渲染/解析**（M5c-3） | **`@git-diff-view/react`** | `0.1.8` / MIT | 兼容 React 19，**纯 CSS（无需 Tailwind）**；内置 Unified/Split 切换、高亮及行内 Widget/评论插槽（直接承接 Backlog #8） | **推荐采用** |
| 前端 Diff 解析（超轻备选） | `parse-diff` | `0.14.0` / MIT（**0 依赖**） | 仅替代脆弱的 `parseUnifiedDiff()` 正则，继续沿用现有 `prism-react-renderer` | 备选方案 |
| 前端 Diff 渲染（备选） | `@pierre/diffs` | `1.7.3` / Apache-2.0 | 兼容 React 19 + Shiki 高亮与批注，但 Shiki 包体积明显更重 | 暂不采用 |
| 前端 Diff 解析（手写） | 现有 `parseUnifiedDiff()` 正则 | — | 复杂 rename/路径/边界 hunk 易错且无 Split 与批注扩展能力 | **淘汰** |
| **Go Git 操作**（M5c-1/3） | 本机 `git` CLI（经 `internal/proc`） | — | 相对 `go-git/go-git` 无重型依赖且完整兼容 Worktree 与 Windows 符号链接 | **继续沿用** |

## 6. 根治“三层结构性断层”的 4 条工程硬不变量

1. **`Probe-Before-Trust`（协议能力真机探测契约）**：接入或升级任何外部 Agent 驱动前，必须实测其 `initialize` 与 `session/new` 握手返回（模式默认值、工具权限通道、`mcpCapabilities`、`resume`），禁止凭文档臆测默认行为。
2. **`Tool-First Over Prompt-Fencing`（确定性控制面动作走原生工具边界）**：凡需要稳定触发的编排动作（如派发支流），在支持会话级 MCP 的后端上一律走原生 Tool Calling，文本围栏仅保留作旧 CLI 的降级兜底。
3. **`Working-Tree-First Visibility`（审阅视图与旧运行态解耦）**：右侧检查器以仓库真实磁盘状态为一等公民，彻底脱离旧 `runDir` 绑定，确保主工作区未提交改动、支流改动与已提交 Commit 永不隐身。
4. **`OSS-Reuse-Before-Code`（协议与渲染组件强制先做开源复用核查）**：已写入 [AGENTS.md](../../AGENTS.md) 前置门禁；凡协议层/解析器/渲染组件必须先附开源核查表再动手。

## 7. 真机实测修正（`dirsnapper` + `opencode-acp 1.19.6` dogfood）

- **问题**：强制切换 Agent 内建 `plan` 模式后，① OpenCode 把宿主 MCP 工具 `dispatch_tributary` 误判为“写操作”并因缺少退出工具陷入死锁（即使用户回复“批准”也无法调用）；② 粗粒度 `bash: deny` 且未禁 `task`，导致模型无法执行 `git status`/`git diff` 而转去派生不可见、不可控的内置 `explore` 子代理。
- **修正**：有工具级权限策略或已挂载宿主 MCP 时，**不再强制切入 Agent 内建 `plan` 模式**。改用 **能力级工具权限策略**（`opencode` 内存环境变量 `OPENCODE_CONFIG_CONTENT`：`edit: deny`、`task: deny`、只读 `bash` 白名单；`agy-acp` 保持 `default` 询问模式走 `RequestPermission`）+ MCP `ToolAnnotations{ReadOnlyHint: true}` 语义声明。
