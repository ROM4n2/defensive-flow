# 交付型工作台设计规格：结构化事件流、纯 Git Graph 与可插拔终端端口

- **日期**：2026-12-20
- **关联决策**：[ADR 0008](../adr/0008-structured-event-stream-git-graph-and-delivery-workbench.md)
- **状态**：已实现（M1–M4 落地于分支 `feat/stage3-desktop-ui`；真机端到端狗食待人工触发）
- **前置基线**：提交 `e53de20`（已完成 Agent 目录与角色持久化、只读角色对话、文件/图片预览与运行摘要契约）

## 1. 目标与非目标

### 目标
1. **用真实结构化事件流取代伪聊天气泡**：将 ACP `session/update`、`codex exec --json` 与 Claude `stream-json` 统一抽象为 `StreamEvent`，在工作台实时展示读文件、改代码、跑命令、方案产出与失败根因。
2. **补齐纯 Git Graph 视图**：基于只读 `git log` 展示真实分支与提交拓扑，并叠加候选 SHA、验收结果、审查结论和当前待交付标记，替代手绘假流程图。
3. **预留可插拔终端端口（`TerminalPort`）**：V1 交付“一键打开系统终端进入隔离 Worktree”逃生舱，并预留会话型终端插件接口供未来按需接入原生 PTY/TUI。
4. **理顺讨论与交接交互**：移除发消息前“同时按此意见生成新版方案”勾选框，输入框仅保留极简浅色占位提示；把方案生成/修订与“确认并交接给实现”收口为清晰阶段动作。
5. **落地最终三栏可拖拽桌面端 UI**：融合 `Vibe Kanban` 的克制交付骨架与淡墨宣纸玻璃态视觉（浅色主题；M4 引入经 ADR-0008 批准的 4 组轻量 MIT 前端依赖：`lucide-react`、`react-markdown` + `remark-gfm`、`prism-react-renderer`、`react-resizable-panels`）。

### 非目标与边界（Out of Scope / Fog of War）
- V1 **不**内置 Windows ConPTY 与 `xterm.js` 终端面板（待日常使用证实外部终端逃生舱存在明确痛点后，通过 `TerminalPort` 独立立项以插件方式引入）。
- V1 **不**接入 GitHub PR / Issue 远程 API，严格遵守“只交付本地证据，绝不自动合并”。
- V1 **不**实现多 Worktree 并行自动冲突合并。
- `claude` CLI 本机实机流式探针因当前 shell `PATH` 未安装 `claude` 仍属 `UNVERIFIED`，待安装登录后补测，不阻塞 `codex-cli` 与 `opencode-acp` 主链路验证。

## 2. 里程碑拆分与接口契约（供 `dfs-plan` 细化）

### M1：统一结构化事件流（`executor` + `app` + `bridge`）
- **新增类型（`internal/executor/stream.go`）**：
  - `StreamEventKind`：`lifecycle` | `text_delta` | `thinking` | `tool_call` | `tool_result` | `command_output` | `permission_denied` | `artifact` | `error`
  - `StreamEvent`：`Seq int64`、`Kind StreamEventKind`、`Role workflow.Role`、`ProfileID string`、`Title string`、`Summary string`、`Detail string`、`Path string`、`Status string`、`Timestamp time.Time`
  - `StreamHandler func(StreamEvent)`
  - `InvokeRequest` 增加可选字段 `OnEvent StreamHandler`（为 `nil` 时保持完全向后兼容）。
- **适配器接入**：
  - `acp.go`：将 `session/update` 与权限拒绝事件映射为 `StreamEvent`（保持原有 Fail-Closed 策略不变）。
  - `codex.go`：执行路径启用 `--json`（保留诊断日志原始记录），逐行解析 JSONL 事件并转发 `StreamEvent`；无法解析的行写入诊断日志而不静默丢弃。
  - `claude.go`：预留 `--output-format stream-json --verbose` NDJSON 解析器，保持 `PermReadOnly` / `PermWorktreeWrite` 权限边界不变（本机未安装时由单测覆盖解析器）。
- **应用层与桥接**：
  - `internal/app` 将事件以有界 JSONL 形式追加至运行目录 `stream.local.jsonl`（不污染不可变证据与 `run.json`），并提供 `ReadStreamEvents(runDir string, offset int64, limit int)` 供桌面端刷新回放。
  - `desktop/bridge` 推送 `workbench:stream` 事件，并对单条 `Detail` 实施字节上限截断，防前端卡顿。

### M2：纯 Git Graph 与可插拔终端端口（`workspace` + `app` + `bridge`）
- **只读 Git Graph（`internal/workspace/graph.go` + `internal/app/graph.go`）**：
  - `workspace.Manager`（或独立只读方法 `ReadCommitGraph`）通过 `internal/proc` 调用 `git log --all --date-order --parents --decorate=short --format=...`，限制默认 `limit = 80`、上限 `200`，绝不使用 shell 拼接。
  - `app.GitGraphNode` 仅由 `internal/app` 叠加业务状态：`Attempt int`、`BuilderProfile string`、`VerifyOutcome string`、`ReviewVerdict string`、`IsBase bool`、`IsCurrentCandidate bool`、`IsDelivered bool`。
  - `desktop/bridge` 暴露 `ReadGitGraph(runDir string, limit int)`。
- **可插拔终端端口（`internal/app/terminal.go`）**：
  - `TerminalCapabilities`：`Mode string`（`"external"` | `"embedded"`）、`SupportsInteractiveAttach bool`、`Available bool`、`Label string`
  - `OpenTerminalRequest`：`RunDir string`、`Target string`（`"worktree"` | `"repo"`）
  - `TerminalPort` 接口：
    - `Capabilities() TerminalCapabilities`
    - `OpenWorktree(ctx context.Context, req OpenTerminalRequest) (TerminalLaunchResult, error)`
  - 预留可选会话接口 `InteractiveTerminalPlugin`（`StartSession` / `Write` / `Resize` / `Close`）与注册入口，V1 **不提供**内置 ConPTY 实现。
  - V1 默认实现 `ExternalTerminal`：Windows 下按安全 argv 顺序探测 `wt.exe`（`-d <dir>`）→ `pwsh.exe`（`-NoExit -WorkingDirectory <dir>`）→ `cmd.exe`，严格校验目标目录位于有效运行 Worktree 或源仓库内，禁止任意命令注入。
  - `desktop/bridge` 暴露 `GetTerminalCapabilities()` 与 `OpenWorktreeTerminal(req app.OpenTerminalRequest)`。

### M3：讨论与方案交接解耦（`internal/app/dialogue.go` + 前端契约）
- 将“普通只读追问”与“正式修订/交接方案”彻底分开：
  - `SendRoleMessage` 默认只做只读追问（不要求用户提前勾选 `revise_plan`）。
  - 方案修订/重规划统一走明确的 `RunPlan` / `ReturnPlan` 动作；当前方案卡片在 `confirm_plan` 闸门下直接提供清晰的**「按意见更新方案」**与**「确认并交接给实现」**按钮。
  - 角色输入区去除说教式占位文字，仅展示极简浅色提示：`向 <角色> (<profile_id>) 发送…`。
  - 保持现有后端 `RevisePlan` 字段向后兼容或经 `dfs-plan` 确认后收敛，不在本规格中提前删改已提交接口。

### M4：最终桌面端三栏可拖拽工作台（`desktop/frontend/src`）
- **视觉基调**：淡墨宣纸玻璃态（复用 `bg-xuan-landscape.jpg`）、浅色主题、全白话现代中文、极细半透明墨色滚动条；使用经 ADR-0008 批准的 `lucide-react`、`react-markdown` + `remark-gfm`、`prism-react-renderer`、`react-resizable-panels`（Go 根模块零新增依赖）。
- **三栏布局（均支持拖拽调宽、收起/展开、双击复位，右栏支持最大化）**：
  - **左栏**：`+ 新建任务`、`Agents 管理`（探测状态、默认角色绑定、自定义 CLI/ACP 增删）、`项目运行` 仓库分组树、底部独立 `设置` 浮层（`default_runs_dir`、`scan_roots`）。
  - **中栏**：极简面包屑与「在系统终端中打开 Worktree」按钮、结构化实时执行时间线（`StreamEvent` 卡片）、方案产物交接卡、轻量角色追问输入框、底部阶段操作栏（就地换手 `实现` / `审查`、`退回重做` / `确认交付`）。
  - **右栏多功能查看器（4 个标签）**：
    1. **Git Graph**：纯 Git 提交拓扑图 + 候选/验收/审查标记，点击任意提交直看 Diff。
    2. **改动 Diff**：`对比基准 (base)` / `对比上一轮 (prev)`、文件折叠、双列行号、横向滚动防截断。
    3. **文件与摘要**：顶部摘要指标 + 产物清单（计划、API 文档、图片、任务清单）+ 仓库文件树多标签只读预览。
    4. **测试输出**：`stdout` / `stderr` / `diagnostic` 切换、关键词过滤与失败归因摘要。

## 3. 安全、并发与缺陷防线

1. **进程与取消安全**：所有外部进程（`codex` / `claude` / `acp` / `git` / 外部终端启动）统一经 `internal/proc` 执行，禁止业务包裸调 `os/exec`；流式取消收尾使用 `context.WithoutCancel` + 有界超时写回最终状态与释放锁。
2. **错误分级与可观测性**：区分业务拒绝（验收失败 / 审查 `reject`）与基础设施故障（未鉴权、参数非法、超时、JSON 损坏）；原始输出与解析错误完整写入本地诊断日志，界面提供直达入口。
3. **路径与命令安全**：外部终端目录必须经 `resolveRunPaths` / `filepath.EvalSymlinks` 校验；`git log` 与终端启动全程显式 argv，禁止拼 shell 字符串。
4. **单一真源**：阶段流转权限、Git Graph 节点状态、`TerminalCapabilities` 与文件安全校验全部由 `internal/app` 唯一提供。

## 4. 验收准则

- `go test ./...` 与 `cd desktop && go test -count=1 ./...` 全绿，包含 `internal/arch_test.go`（零违规、依赖白名单未扩大）。
- `StreamEvent` 单测覆盖 `codex` JSONL、`claude` NDJSON、ACP 更新与畸形行诊断落盘。
- `ReadCommitGraph` 单测覆盖真实 Git 分支/父子拓扑、`Attempt`/验收/审查叠加标记与 `limit` 边界。
- `ExternalTerminal` 单测覆盖 Windows/跨平台参数构建与越界目录拒绝。
- 桌面端 `pnpm typecheck`、`pnpm build`、`go -C desktop build` 全绿，裸 `dfs-cli run` 产出最新 Stop 回执。
