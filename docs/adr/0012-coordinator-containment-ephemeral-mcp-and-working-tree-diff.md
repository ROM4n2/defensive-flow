---
title: "ADR-0012: 协调者纵深只读隔离、会话级临时 HTTP MCP 派工与未提交改动审阅面板"
date: 2026-12-21
status: accepted
decision-makers: ROM4n2
---

# ADR 0012：协调者纵深只读隔离、会话级临时 HTTP MCP 派工与未提交改动审阅面板

> **演进关系**：本 ADR 继承并修订 [ADR 0011](0011-river-flow-parallel-tributaries-and-confluence.md) §2 与 §3.5（`Amends / Extends ADR-0011`），坚持零侵入式 Hook / 零磁盘配置污染与 [ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md) L1 标准库优先策略。详细 Tier A 实测与业界对比见 [05-containment-mcp-and-diff-review.md](../research/05-containment-mcp-and-diff-review.md)。

## 1. 背景与问题陈述（`weather` 真实 dogfood 复盘）

使用 `bin/dfs-flow-desktop.exe`（`0320e5e`）在测试仓库 `weather` 上以 `opencode-acp` 进行 dogfooding 时，暴露出三层结构性断层叠加造成的三个异常现象：

1. **只读协调者越界直改主仓库**：第 3 轮对话中，`opencode acp --pure` 无视 ACP `WriteTextFile: false`，直接通过进程内内置 `edit` 工具修改了主仓库 3 个文件（`main.go`、`weather/client.go`、`weather/client_test.go`），`deniedRequests == 0`。根因在于本机实测 `opencode 1.19.6` 在 `session/new` 中默认将模式设为 `build`，而我们从未切换至 `plan` 模式，也未做进程级硬权限兜底与回合前后脏区守卫。
2. **明确要求并行拆分支流，却未触发自动派工**：第 4 轮对话虽明确要求拆成两条支流，但协调者仅输出纯 Markdown 的 `Stream A / Stream B`，未输出 ```` ```dfs-branch ```` 自定义围栏（`branch_proposals` 为空）。单靠提示词软约定无法稳定穿透外部 Agent 的系统提示词与全局规则。
3. **主工作区改动在 UI 中完全“隐身”**：右侧 [RightInspector.tsx](../../desktop/frontend/src/components/RightInspector.tsx) 仍延续旧硬状态机假设，将 `改动 Diff` 标为 `scope: "run"`。在无 `runDir` 的协调者会话态下，未提交改动既无新 Commit（Git Graph 不可见）也无汇流卡（支流不可见），用户在界面上无从察觉文件已被修改。

## 2. 决策内容

### 2.1 三层零落盘协调者只读隔离 + ACP 会话续接

在保持**渐进式披露**（正常洁净时静默无干扰，异常或需要审计时展开详情）的前提下，为协调者（`PermReadOnly`）建立三层零磁盘污染防线：

1. **协议原生模式锁**：ACP 建连/恢复后自动读取 `configOptions[category="mode"]` 与 `modes.availableModes`，将协调者切换至 `plan`（优先）/ `ask` / `architect`；在状态信息中透传实际生效模式（`RuntimeContainmentInfo`），若后端不支持则降级告警。
2. **进程级硬权限 / OS 沙箱（零落盘）**：
   - `opencode-acp`：通过子进程环境变量 `OPENCODE_CONFIG_CONTENT` 在内存注入 `deny` 规则，不改动用户磁盘配置。
   - `agy-acp`：结合 `plan` 模式与按需 `--sandbox` 参数（M5c-1 期间验证 Windows 行为）。
   - `codex-cli` / `claude-cli`：延续并巩固现有 `--sandbox read-only` / `--tools Read,Grep,Glob --permission-mode dontAsk`。
3. **回合前后脏区差值守卫**：协调者每轮执行前后采样 `git status --porcelain`；若发现本轮新增或被改脏的未提交文件，在对应消息上记录 `UnexpectedDirtyFiles` 并渐进式展示可折叠告警条，提供一键跳转右侧 Diff 审阅。
4. **ACP 原生会话续接**：利用 `opencode 1.19.6` 与 `agy 1.6.1` 均已声明的 `sessionCapabilities.resume` / `loadSession`，在长连接重建后优先尝试 `ResumeSession` / `LoadSession`，避免无故重置回“第 1 轮”并丢失上下文。

### 2.2 会话级临时 Streamable HTTP MCP 派工（升级 ADR-0011 §3.5）

- **机制**：在 `internal/app` 复用官方 **`github.com/modelcontextprotocol/go-sdk@v1.9.1`**（Apache-2.0 / MIT，`mcp.NewServer` + `mcp.NewStreamableHTTPHandler`，严禁手写易脆 JSON-RPC），外包仅监听 `127.0.0.1:0` 且校验**每会话随机 Bearer Token** 的鉴权中间件，经 ACP `NewSessionRequest.McpServers`（`McpServer.Http`）注入。**会话关闭即销毁、绝不向磁盘或用户配置写入任何 Hook / Skill**。
- **暴露工具（极简、低噪声）**：
  - `dispatch_tributary`：接收 `{title, brief, worker_profile?}`，**复用既有 `BranchProposal` 与全局 `branch_dispatch_mode`（`auto` / `confirm`）契约**；`auto` 模式下立即入队后台并发启动隔离支流，`confirm` 模式下产出待确认提案卡片。
  - `list_tributaries`：只读返回当前会话支流摘要（ID、标题、状态、分支、汇流级别），便于协调者感知并行进度。
- **降级兼容**：对于暂不支持动态临时 HTTP MCP 的 CLI 驱动（如 `codex-cli 0.179.0`，其 `-c` 覆盖已标记 `deprecated`），继续保留 ```` ```dfs-branch ```` 文本围栏解析作为兜底。

### 2.3 Working-Tree-First 右侧检查器（未提交改动一等公民）

- **解耦旧 `runDir`**：右侧检查器的 `改动 Diff` 标签改为 `scope: "both"`，在协调者会话态**常驻可见并展示实时未提交文件数角标**（如 `改动 · 3`）。
- **多来源切换**：顶部提供 `主工作区未提交` / `支流 / 提交 Diff` 切换器，统一展示 Modified / Added / Deleted / Untracked 文件清单与 `+N/-M` 行数统计及补丁。
- **安全单文件回滚**：支持在二次确认后放弃单个未提交文件改动（已跟踪文件 `git restore --` / 未跟踪文件仅在仓库边界校验后安全移除），严禁自动批量清空工作区。
- **前端模块化红线与组件复用**：由于 `App.tsx` 已达 992 行（逼近 1000 行 `[BLOAT]` 限制），未提交改动状态与轮询/刷新逻辑独立封装为 `desktop/frontend/src/useWorkingTreeDiff.ts` Hook；Diff 解析与渲染优先引入 **`@git-diff-view/react@0.1.8`**（MIT，纯 CSS 无需 Tailwind，支持 Unified/Split 切换与行内 Widget 扩展槽位，替代脆弱的手写 `parseUnifiedDiff()` 正则；超轻量备选为 `parse-diff@0.14.0`）。

### 2.4 四条防复发工程硬不变量

1. **`Probe-Before-Trust`**：接入或升级外部 Agent 驱动前必须完成真实握手探测，验证默认模式、权限通道与 MCP/Resume 能力。
2. **`Tool-First Over Prompt-Fencing`**：确定性控制面动作在支持会话级 MCP 的后端上必须走原生工具调用，提示词围栏仅作降级兜底。
3. **`Working-Tree-First Visibility`**：审阅面板以仓库真实磁盘状态为第一视角，杜绝改动在 UI 中隐身。
4. **`OSS-Reuse-Before-Code`**：协议层与解析/渲染组件动手前强制输出开源复用核查表（已固化至 [AGENTS.md](../../AGENTS.md)）。

### 2.5 开源依赖复用核查表（Tier A，`2026-12-21` 实测）

| 能力 | 选型 | 版本 / 许可 | 理由 |
| --- | --- | --- | --- |
| Go MCP Server | **`github.com/modelcontextprotocol/go-sdk`** | `v1.9.1` / Apache-2.0 & MIT | 官方 SDK，原生 `StreamableHTTPHandler` 对齐 OpenCode；比 `mcp-go@v1.10.0` 依赖面更干净，避免手搓 JSON-RPC |
| Go ACP Client | **`github.com/coder/acp-go-sdk`** | `v0.20.0`（已有） | 代理最新，原生导出 Mode / Resume / `McpServer.Http` |
| 前端 Diff 渲染/解析 | **`@git-diff-view/react`**（备选 `parse-diff`） | `0.1.8` / MIT（`0.14.0` / MIT 0 依赖） | 纯 CSS、React 19 兼容、内置 Split/Unified 与行内评论 Widget 插槽，淘汰手写正则 |
| Go Git 工作树操作 | 本机 `git` CLI（经 `internal/proc`） | — | 拒绝重型 `go-git`，完整兼容 Worktree 与 Windows 符号链接 |

## 3. 备选方案与权衡

- **仅强化提示词注入（否决）**：提示词是软约束，无法对抗外部全局规则（如 `dfs-debug`）或模型的“好心直改”倾向；也无法稳定提升 ```` ```dfs-branch ```` 的命中率。
- **写入全局/项目级 Hook 或 Skill（否决）**：重蹈 ORCA 覆辙，污染用户配置并劫持模型注意力。
- **协调者默认运行在独立只读 Worktree（暂缓为 Backlog）**：虽能物理隔离，但会丢失对用户当前未提交工作区的即时感知，暂不作为默认；待高敏隔离需求出现后作为可选开关。

## 4. 四类已知缺陷前置核查（Known Defect Classes Pre-Check）

1. **错误分类宽度**：区分模式切换失败、沙箱/环境变量不支持、MCP 鉴权/调用错误、未提交 Diff 读取/回滚失败（均透传真实原因与建议操作）。
2. **取消上下文清理**：每个临时 HTTP MCP 服务随会话生命周期绑定 `Shutdown(context.WithoutCancel(ctx))`，严禁泄漏 goroutine 或端口；回合取消不破坏会话已有的合法 `BranchProposal`。
3. **绝对进度语义**：未提交改动角标、文件清单与 `UnexpectedDirtyFiles` 均实时派生自 `git status --porcelain -z` 与 `git diff`，不维护易漂移的内存计数。
4. **单一真源（SSOT）**：`BranchProposal`、`RuntimeContainmentInfo`、Working Tree Diff 与回滚规则全部收口于 `internal/app`（Git 适配在 `internal/workspace`），遵守 `internal/arch_test.go` 单向依赖 DAG（入口层不穿透叶子包，叶子包不反向依赖 `internal/app`）。

## 5. 真机实测修正（`dirsnapper` + `opencode-acp` dogfood）

在 `dirsnapper` 实测中发现：强锁 `opencode-acp` 内建 `plan` 模式会导致模型将 `dispatch_tributary` 误判为写操作且无法退出（死锁），同时粗粒度 `bash: deny` 会迫使其派生不可见的内置 `explore` 子代理。现修订 §2.1：

- 存在工具级权限策略（`opencode-perm-policy`：`edit: deny`、`task: deny`、只读 `bash` 白名单）或已挂载宿主 MCP 时，**保持会话在可交互模式**，由工具权限策略与 `RequestPermission` 执行真只读隔离，不再强制锁死在 Agent 内建 `plan` 模式。
- 为 `dispatch_tributary` / `list_tributaries` 补齐 MCP `ToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, OpenWorldHint: false}` 与只读语义说明，并在 `policy.go` 中显式放行无文件写入路径的宿主协调工具。
