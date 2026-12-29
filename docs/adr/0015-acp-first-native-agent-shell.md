---
title: "ADR-0015: ACP 优先原生 Agent GUI 外壳与可选试验性只读/计划模式"
date: 2026-12-29
status: accepted
decision-makers: ROM4n2
---

# ADR-0015：ACP 优先原生 Agent GUI 外壳与可选试验性只读/计划模式

> **演进关系**：本 ADR 修订 [ADR 0007](0007-heterogeneous-multi-agent-roles-and-acp.md)（异构角色与 ACP 通道定位）、[ADR 0010](0010-conversational-coordinator-architecture.md) / [ADR 0011](0011-river-flow-parallel-tributaries-and-confluence.md)（主河道协调者定位）及 [ADR 0012](0012-coordinator-containment-ephemeral-mcp-and-working-tree-diff.md)（主河道三层只读隔离改为可选试验开关）；依赖借用延续 [ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md)。配套能力规约见 [2026-12-29-agent-native-controls.md](../specs/2026-12-29-agent-native-controls.md)。

## 1. 背景与问题陈述

在将 `desktop-native` 投入真实日常任务前，实测暴露三个阻断体验的问题：
1. **原生斜杠命令缺失**：内置 `/branch`、`/verify`、`/clear` 可显示，但 `opencode` / `agy` 推送的原生命令在 `acp.go` 中被直接丢弃。
2. **无法切换模型与模式**：会话内声明的 `configOptions`（模型、思考等级、模式）未透出到 UI。
3. **看不到上下文用量**：`usage_update` 未被消费，无法感知当前窗口占用。

本机只读探测（仅 `initialize` + `session/new`，未发 `prompt`）证实 ACP 已覆盖核心能力：

| Agent | 原生命令 | 模型 / 思考等级 | 模式 | 上下文用量 |
| --- | --- | --- | --- | --- |
| `agy acp` v1.6.1 | 22 条 | 8 基础模型 + 4 思考等级（另含 23 项 legacy `models`） | `default` / `accept-edits` / `plan` | 初始推送 `usage_update`（`0 / 1048576`） |
| `opencode acp --pure` | 11 条（含 `/init`、`/review`、`/dfs-*`） | 43 项 | `build` / `plan` | 8s 空闲内未推送（待发轮次实测） |
| `codex-acp` (`@agentclientprotocol/codex-acp` v2.18.0) | 70 条 | `configOptions` 5 项（9 模型 / 7 思考 / 2 速度 / 4 模式 / 2 协作）；另 53 项 legacy `models` | `read-only` / `workspace-write` / `agent` / `agent-full-access` | 8s 空闲内未推送（待发轮次实测） |

## 2. 决策内容

1. **ACP 为主，CLI 候补**：交互会话主通道统一走 ACP；Codex 借用项目级 `@agentclientprotocol/codex-acp`（Apache-2.0，`2.18.0`，锁于 `tools/acp-adapters/`，替代已废弃的 `@zed-industries/codex-acp@0.16.0`），Claude 同理可借用 `@zed-industries/claude-agent-acp`（Apache-2.0，`0.23.1`），避免重复造轮子。CLI 仅保留为后备通道（批量/无人值守任务或无 ACP 的 Agent）。
2. **主河道直接作为原生 Agent 的 GUI 外壳**：原生斜杠命令、模型、思考等级、模式等全部透出；`dfs-flow` 的并行支流、独立验收、可移植交接作为增值能力叠加在上面。
3. **能力驱动的 UI**：UI 严格按 Agent 在协议中声明的能力渲染——未声明的能力不显示，不报错，也不降级伪造。
4. **只读 / 计划模式降级为试验功能**：在全局设置或 Agent 管理界面提供开关，明确标注「试验」，**默认关闭**。并非所有 Agent 都支持 `plan`/只读模式，计划模式本身必要性也有限；主河道**不再自动切换**至 `plan`/`ask`（改变现行 `applyACPReadOnlyMode` 的隐式行为）。
5. **务实借用，不追求零依赖/零补丁教条**：成熟开源库与社区适配器（如 `acp-go-sdk`、`codex-acp`、`claude-agent-acp`）按 ADR-0009 直接引用，避免手造轮子与上帝文件。本需求暂不需 MyGo 补丁，未来确需时经评审放开 `internal/arch_test.go` 即可。

### CLI 与 ACP 对比

| 维度 | ACP（长驻进程，stdio JSON-RPC） | CLI（每轮 `exec --json` + `resume`） |
| --- | --- | --- |
| 进程模型 | 会话内常驻复用 | 每轮冷启动（#12 测得准备阶段约占 77%） |
| 原生斜杠命令 | 标准推送（`available_commands_update`） | 无标准列表，只能硬编码或猜测 |
| 模型/思考等级/模式 | 会话内动态切换（`configOptions`） | 仅启动参数，下一轮生效 |
| 上下文用量 | 标准推送（`usage_update`） | 各家 JSONL 格式不一，需逐家解析 |
| 权限与写入 | 宿主可经 `RequestPermission` 与 FS 回调拦截 | 交由 Agent 自带沙盒参数，宿主主要靠事后检查 |
| 功能完整度 | 取决于适配器实现进度 | 官方一手入口，功能最全 |
| 风险 | 部分方法仍在演进，适配器质量参差 | 输出格式随版本变化 |

## 3. 风险与已接受的代价

ADR-0012 的起因是 `opencode` 在 `build` 模式下无视 `WriteTextFile: false`，直接用内置工具修改了主仓库文件。主河道取消默认强制只读后，这类写入会重新变成可能。

**缓解措施**：
- **(a) 交互式权限审批 UI（必需件）**：将 ACP `RequestPermission` 从当前 `acp.go` 的自动选项策略改造为宿主审批卡片，交给用户明确点击允许/拒绝。
- **(b) 脏区检测与 Diff 可见性**：保留回合前后工作区脏区检测，保持 Working-Tree Diff 面板随时可见。
- **(c) 只读试验开关保留原防线**：用户显式开启「只读/计划模式（试验）」时，沿用现有 env 工具策略、`WriteTextFile: false` 与自动拒写。

**已接受的代价**：对于不发起 `RequestPermission`、直接通过进程内内置工具写入文件的 Agent，宿主在默认非只读模式下**无法事前拦截**，只能依赖事后脏区检测与 Diff 面板发现。

## 4. 备选方案

- **继续以 CLI 为主**：否决。拿不到原生命令清单、会话内模型切换与统一用量信号，且每轮冷启动耗时高。
- **PTY 真终端接管（`#16`）**：暂缓。可拿到完整 TUI 体验但缺失结构化数据，留作未来第三通道按需启用。
- **对接 `codex app-server`**：暂不采用。官方仍标记 `[experimental]`，协议稳定性风险高于社区成熟的 `codex-acp`。

## 5. 影响面清单（本次仅立项，不改代码）

- `internal/executor/acp.go`、`session_runtime.go`：消费 `AvailableCommandsUpdate`、`ConfigOptionUpdate`、`CurrentModeUpdate`、`UsageUpdate`；`RequestPermission` 改为支持交互式审批回调。
- `internal/executor/acp_containment.go`：主河道自动切换 `plan`/`ask` 改为受设置开关控制（默认关闭）。
- `internal/executor/acp_containment_test.go`：`TestACPSessionSwitchesToPlanModeForReadOnlyAndAttachesHTTPMCP` 与 `TestACPSessionLegacySetSessionModeForReadOnly` 须随开关语义迁移。
- `internal/executor/profile.go`、`adapter_resolve.go`：新增 `codex-acp` Profile，优先解析项目级 `tools/acp-adapters/node_modules/`（零全局安装、零 `PATH` 修改）。
- `internal/app`：新增「只读/计划模式（试验）」设置项与会话级能力查询/控制接口。
- `desktop-native`：composer 合并原生命令补全、按声明渲染模型/思考等级/模式下拉、展示上下文用量、新增权限审批卡片。
- `AGENTS.md`：已随本 ADR 接受同步更新（清理过时的零依赖/零补丁与主河道强制只读措辞）。

## 6. 待定事项

1. **命令列表冷启动**：用户首次打 `/` 时会话可能尚未建立——采取预热会话，还是借鉴 Alma 在触发 `/` 时按需懒加载？
2. **OpenCode 用量推送时机**：空闲 8 秒内未见 `usage_update`，待实施期发真实轮次确认是否仅在 `prompt` 后推送。
