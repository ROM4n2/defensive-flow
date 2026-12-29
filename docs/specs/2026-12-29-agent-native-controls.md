# Agent 原生控制规约（斜杠命令、模型/模式切换、上下文用量）

> 日期：2026-12-29｜分支：`feat/agent-native-controls`｜状态：**ADR-0015 已接受，进入实施拆解**
>
> 前提与约束：
> - 通道策略：**ACP 为主，CLI 候补**；Codex 走项目级 `@agentclientprotocol/codex-acp`（Apache-2.0，`2.18.0`）。
> - 依赖策略：不追求零依赖；优先复用成熟协议库与社区适配器（`github.com/coder/acp-go-sdk v0.20.0`、`@zed-industries/codex-acp` 等），避免手造轮子与上帝文件（见 [ADR-0009](../adr/0009-project-first-workbench-extensions-and-pragmatic-deps.md)）。
> - 外部参考：`yetone/alma`（MIT，SHA `2e4e69092652670bfaa0090904492802b9064d73`），仅借鉴设计，不复制代码。
> - 探测纪律：仅发 `initialize` + `session/new`（空临时目录 `cwd`），**未发 `session/prompt`**，未消耗额度，未写真实仓库。

---

## 1. 斜杠补全复现结论（已确认）

- 临时 `ui.NewTester` 验证（已删除未提交）与用户实测一致：主河道与支流 composer 输入 `/` **能够显示**内置的 `/branch`、`/verify`、`/clear` 三条命令。
- OpenCode 原生命令完全不显示的**根因**：`internal/executor/acp.go` 的 `acpClient.SessionUpdate`（L441–L511）仅处理 `AgentMessageChunk`、`AgentThoughtChunk`、`ToolCall`、`ToolCallUpdate`，直接丢弃了 `AvailableCommandsUpdate`、`CurrentModeUpdate`、`ConfigOptionUpdate`、`UsageUpdate`。
- 此外，`desktop-native/internal/controller/completion.go` 目前仅认句首 `/`（`strings.HasPrefix(draft, "/")`），可一并放宽为 `(?:^|[\s\p{Z}])/(\S*)$`。

---

## 2. 能力矩阵（证据驱动）

> 图例：**实测** = 本机只读探测或源码核实；**文档** = CLI `--help` / 上游元数据；**未知** = 待真实轮次或接入适配器后核实。

| 能力 | Antigravity (`agy acp` v1.6.1) | OpenCode (`opencode acp --pure`) | Codex（项目级 `@agentclientprotocol/codex-acp` v2.18.0） |
| --- | --- | --- | --- |
| 原生斜杠命令 | **实测支持**：22 条（`/goal`、`/compact`、`/plan`、`/grill-me`、`/teamwork`、`/learn`、`/boost` 及本地 skills） | **实测支持**：11 条（`/init`、`/review`、`/customize-opencode` 及 `/dfs-*` skills） | **实测支持**：70 条（含 Codex 内置命令与本地 skills/插件） |
| 模型切换 | **实测支持**：`configOptions` `id=model`（8 基础模型）+ `id=thought_level`（4 档）；另返回 23 项 legacy `models` | **实测支持**：`configOptions` `id=model`（43 项） | **实测支持**：`configOptions` 5 项（`model` 9 基础模型、`reasoning_effort` 7 档、`fast-mode` 2 档、`mode` 4 档、`collaboration_mode` 2 档）；另含 53 项 legacy `models` |
| 模式切换 | **实测支持**：`default` / `accept-edits` / `plan` | **实测支持**：`build` / `plan` | **实测支持**：`read-only` / `workspace-write` / `agent` / `agent-full-access` |
| 上下文用量 | **实测支持**：`session/new` 后推送 `usage_update`（`0 / 1048576`）；`_meta.antigravity.turnUsage=true` | **未知**：8 秒空闲内未推送（待发轮次实测） | **未知**：8 秒空闲内未推送（待发轮次实测） |
| 会话续接 (`resume`) | **实测支持**：含 `resume` / `load` / `list` / `fork` / `close` | **实测支持**：含 `resume` / `list` / `fork` / `close`（无 `load`） | **实测支持**：含 `resume` / `load` / `list` / `delete` / `fork` / `close`（`mcpCapabilities.http=true`） |

---

## 3. Codex 通道决策

- **已定**：新增基于项目级依赖 `@agentclientprotocol/codex-acp`（Apache-2.0，`2.18.0`，位于 `tools/acp-adapters/`，bin `dist/index.js`，已替代废弃的 `@zed-industries/codex-acp@0.16.0`）的 ACP Profile，与 `agy`、`opencode` 共享同一套命令、配置与用量通道；现有 `codex-cli` 保留为候补。
- Claude 同理可按需接入 `@zed-industries/claude-agent-acp`（Apache-2.0，`0.23.1`）。
- 全部适配器依赖均锁定在项目内 `tools/acp-adapters/`（`package.json` + `pnpm-lock.yaml`，`node_modules/` 不入库），不执行全局安装、不修改 `PATH`。

---

## 4. `yetone/alma` 参考要点（MIT，`2e4e6909`）

| 维度 | Alma 位置 | 可借鉴设计 |
| --- | --- | --- |
| ACP 协议控制 | `server-go/ai/acp/client.go` | 统一封装 `session/set_mode`、`session/set_model`、`session/set_config_option` |
| 原生命令触发与懒加载 | `desktop-native/internal/app/composer_slash.go`、`tk_slash.go` | 正则 `(?:^|[\s\p{Z}])/(\S*)$`；触发 `/` 后再懒加载命令列表，避免粘贴路径/URL 时误拉起进程 |
| 模型选择器 | `desktop-native/internal/app/composer_model.go` | 分组 + 搜索过滤 + 收藏置顶 + 去重（避免重复 ID 同时高亮） |
| 上下文用量 | `desktop-native/internal/app/chatview_gauge.go`、`server-go/ai/acp/usage_test.go` | 50% / 75% / 90% 分级着色；**关键避坑**：`agy` 的 `PromptResponse.usage` 会累加整轮多次请求的 token，须以 `usage_update` 的最新上下文占用为准 |

---

## 5. 分层设计要点

- **L0 `internal/workflow`（纯值类型）**：会话能力快照（命令列表、`configOptions`、当前模式/模型/思考等级、`ContextUsage` 指针，缺失即 `nil`）。
- **L1 `internal/executor`**：`acp.go` / `session_runtime.go` 消费 4 类 `SessionUpdate` 并透出 `ListCommands`、`SetConfigOption`、`SetMode`；优先 `SetSessionConfigOption`，无则回退 `SetSessionMode`；`RequestPermission` 支持交互式审批回调。
- **L2 `internal/app`**：统一会话控制接口 + 「只读/计划模式（试验）」全局/Agent 设置项。
- **L5 `desktop-native`**：按声明渲染，未声明不显示不报错；所有后台信号写入经 `ui.Current().Post` 投递；新建/修改 Go 文件守 `<= 250` 行软预算、`<= 350` 行硬上限。

---

## 6. 安全边界与模式策略

详见 [ADR-0015 §3](../adr/0015-acp-first-native-agent-shell.md)。核心原则：
- **主河道不硬禁用任何模式**；只要 Agent 声明了该模式，即可在未开启只读试验开关时按原生外壳方式使用。
- **「只读 / 计划模式（试验）」默认关闭**，置于全局设置或 Agent 管理界面；开启后沿用现有 env 工具策略、`WriteTextFile: false` 与自动拒写。
- 默认非只读模式下，依赖**交互式 `RequestPermission` 审批卡片** + **回合前后脏区检测与 Working-Tree Diff 面板**兜底；不发起权限请求直接用内置工具写入的 Agent 属于 ADR-0015 明确记录的已接受代价。

---

## 7. 能力清单（未排期，审阅 ADR 后再定顺序）

| 能力项 | 主要影响文件 | 验收方式 |
| --- | --- | --- |
| 原生斜杠命令补全 | `internal/executor/acp.go`、`session_runtime.go`、`internal/app`、`desktop-native/internal/controller/completion.go`、`views/composer_completion.go` | 单测覆盖 `AvailableCommandsUpdate` 合并与 `input.hint`；真窗输入 `/` 看到 `opencode`/`agy` 原生命令 |
| 模型 / 思考等级 / 模式切换 | `internal/executor/session_runtime.go`、`internal/app`、`desktop-native/internal/views/composer.go`（或拆分小文件） | 单测覆盖 `ConfigOptionUpdate` / `CurrentModeUpdate` 与未声明时隐藏；真窗切换生效 |
| 上下文用量指示器 | `internal/executor/acp.go`、`internal/app`、`desktop-native/internal/views/` | 单测覆盖 `used=0`、更新与 `nil` 显示「未知」（规避整轮累加陷阱） |
| 交互式权限审批 UI | `internal/executor/acp.go`（`RequestPermission`）、`internal/app`、`desktop-native/internal/views/` | 单测覆盖允许/拒绝/超时与只读试验开关自动拒写；真窗完成一次审批 |
| `codex-acp` 适配器接入 | `internal/executor/profile.go`、`internal/app`（本机安装需用户批准） | `codex-acp` 探测可用并在真窗跑通对话/命令/模型/用量 |
| 只读 / 计划模式（试验）开关 | `internal/executor/acp_containment.go`、`acp_containment_test.go`、`internal/app`、`desktop-native/internal/views/settings*` | 单测覆盖默认关闭不自动切 `plan`、开启后恢复只读策略 |

每项完成后统一验证：`dfs-cli run` 全绿 + `Push-Location desktop-native; go test -race -count=1 ./...; Pop-Location`。

---

## 8. 上下文用量指示器（Wave 3）

- **数据源**：严格消费 `SessionControlsSnapshot.Usage`（来自最新一次 ACP `usage_update` 覆盖写入），**严禁**累加整轮 `PromptResponse.usage`，规避 `agy` 多请求叠加导致数值超出窗口上限。
- **显示格式**：`上下文 <used> / <size> · <pct>%`（`<1000` 原样，`<1e6` 显示 `K`，其余显示 `M`，去掉末尾 `.0`），配 `48px × 4px` 细进度条；`Usage == nil` 或 `Size <= 0` 时显示 `上下文 未知` 且隐藏进度条；未连接会话时整体隐藏。
- **分级着色**：`<50%` 常规（`TextMuted` / `Success` 条）；`50%–74%` 提示（`WarningText` / `Warning` 条）；`75%–89%` 警告（`WarningSoft` 底色 + 加粗）；`>=90%` 危险（`DangerSoft` 底色 + `Danger` + 加粗）。`used > size` 时进度条截断到 `100%`，文本保留真实数值与百分比。
- **验证状态**：headless `ui.NewTester`（150% DPI）已验证 `PASS`；`opencode` 与 `codex-acp` 在真实对话轮次后是否推送 `usage_update` 待真窗实测确认（**UNVERIFIED**）。

---

## 9. 待定事项

1. **命令列表冷启动**：首次打 `/` 时会话未建立——已采用打开/选择 ACP 会话即后台静默建连预热（不发 `session/prompt`）。
2. **OpenCode / Codex 用量推送时机**：空闲 8 秒内未推送 `usage_update`，待真实轮次确认是否仅在 `prompt` 后推送（**UNVERIFIED**）。
