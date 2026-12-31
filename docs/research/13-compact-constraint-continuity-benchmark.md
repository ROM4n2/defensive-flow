# 原生上下文压缩后约束连续性与协议支持调研（Issue #62）

> 基准日期：`2026-12-31` | 关联 Issue：`#62`、`#27` | 范围：只读调研与依赖准入评估（0 新增第三方依赖）。

## 1. 结论摘要

1. **仓内现有 `github.com/coder/acp-go-sdk@v0.20.0` 已是最新版本**，并已原生内置 ACP 正式压缩协议类型：`ClientCapabilities.Session.Compaction`（`CompactionCapabilities`）、`SessionCompactionUpdate`、`SessionUpdateCompactionSummaryChunk`、`CompactionStatus`（`in_progress` / `completed` / `failed` / `cancelled`）与 `StopReason`。**不需要引入新依赖，也不引入 OPA/Casbin/CEL 等重型策略引擎**。
2. 同行真实故障集中在三点：**压缩后角色/权限状态丢失**、**压缩摘要轮仍暴露写/执行工具**、**取消或异常退出后压缩状态悬挂且混淆 `cancelled` 与 `failed`**。
3. 业界一致原则：**压缩摘要仅是可丢弃的模型软记忆（user-displayable projection），不是授权凭据，也不是验收证据**；权限强制执行与约束连续性必须分开验证，权威状态永远由宿主持久化存储裁决。

## 2. 协议、适配器与同类项目对照

| 对象 / 版本 | 许可证 | 关键证据与可借鉴机制 | 对 `dfs-flow` `#62` 的落点 |
| --- | --- | --- | --- |
| `coder/acp-go-sdk@v0.20.0`（仓内 `go.mod`） | MIT / Apache-2.0（以仓库为准） | `ClientCapabilities.Session.Compaction` 显式 opt-in；`SessionCompactionUpdate` 采用 `Patch[T]`（省略保持、`null`/空数组清空、具体值替换）；`CompactionStatus` 为开放枚举（保留未知值）；`StopReason` 区分 `end_turn` / `refusal` / `cancelled` / `max_tokens` / `max_turn_requests`；`NewSessionRequest.SystemPrompt` 仅作参考，不替代执行时校验 | 直接复用；在 `Initialize` 声明 `session.compaction`，消费 `compaction_update` / `compaction_summary_chunk`，导出 `StopReason` 哨兵错误 |
| `agentclientprotocol/agent-client-protocol`（`docs/rfds/session-compaction.mdx`） | Apache-2.0 | 能力门禁（v1 仅在客户端声明 `session.compaction` 时下发）；按 `compactionId` 原地更新；`summary` 仅为用户可见投影，非无损内部历史替换 | 严禁把 `summary` 文本当授权凭据或验收依据；未知状态按不透明字符串保留并归为不可验证 |
| `agentclientprotocol/codex-acp`（本地 `v2.18.0`，`src/CodexSessionCompactions.ts`） | Apache-2.0 | 检查 `capabilities?.session?.compaction != null`；追踪未结束压缩实体并在 `finishTurn` / `finishOutstanding` 强制收尾 | 对齐能力门禁与 turn 结束兜底收尾 |
| `agentclientprotocol/claude-agent-acp`（`v0.80.0+`，`src/context-compaction.ts`，PR `#1134`/`#1154`） | Apache-2.0 | 同时处理手动 `/compact` 与自动压缩边界；针对取消、上游故障等中断补齐未完成压缩实体的终态清理 | 仅声明支持边界，未验证自动压缩不宣称全覆盖 |
| `yetone/alma`（`server-go/internal/acpsession/compaction.go`、`PM-357`、`PM-469`、`PM-470`） | MIT | 1) `EndCompaction` 在 turn 结束时强制关闭仍为 `in_progress` 的压缩，防卡死；2) 严格区分 `cancelled` 与 `failed`（不把用户取消计入失败熔断）；3) 清理逻辑走 `context.WithoutCancel`；4) 摘要易失，任务约束/待办必须落盘由宿主持有 | `turnCompactionTracker.finalize(cancelled)` 标记 `ClosedByHost`；严格分列 `cancelled` vs `refused` vs `unverifiable`；宿主磁盘状态（`guard/state.json`、`checkpoint.json`）为准 |
| `anomalyco/opencode`（`#16372`/`#16375`、`#54697`） | MIT | 1) `#16372/#16375`：压缩切到独立 runner 后导致原只读角色权限约束丢失（与本项目 G1 同构）；2) `#54697`：摘要请求携带会话全量工具，存在经由历史不可信文本触发工具调用的注入面 | 1) 修复支流续轮/预热丢弃 `StrictGuard` 与 `AllowedScope`（G1）；2) 引入单轮 `DenyWrites`（不改变会话池键、不驱逐 ACP 进程）+ 压缩前后工作树漂移校验 |
| `pydantic/pydantic-ai`（PR `#16804`，`#27` 已引） | MIT | 不可重载的能力撤除在压缩后依然持久化保留；客户端/历史消息不能解除撤权或复活旧审批 | 复用现有 `guard/state.json` 实时复核与 `ApprovalBindings` 绑定，压缩不改写撤权或审批 |
| `badlogic/pi-mono` | MIT | 压缩模板包含 `Constraints & Preferences` 章节，本质仍属软性模型记忆 | 不依赖提示词重复注入来替代宿主执行时校验 |

## 3. Go 依赖准入结论

| 候选 | 结论 | 理由 |
| --- | --- | --- |
| `github.com/coder/acp-go-sdk@v0.20.0` | **复用（已在 `go.mod`）** | 最新版本，已完整提供压缩生命周期与补丁类型 |
| `github.com/bmatcuk/doublestar/v4`、`github.com/gofrs/flock` | **复用（已在 `go.mod`）** | 既有范围校验与跨进程锁已覆盖所需能力 |
| OPA / Casbin / CEL 等外部策略引擎 | **不引入** | 属于重做 `#18` 权限系统，违背 `#62` 最小验证/最小修复非目标 |

## 4. 本机宿主实测补充（2026-12-31）

- **`codex-acp`（`v2.18.0`）**：支持原生 ACP `compaction_update`（实测 `in_progress` → `completed`，`summary` 为空）；`available_commands_update` 在 `NewSession` 返回后异步到达。
- **`agy-acp`（`v1.6.1`）**：声明 `/compact`，但实测仅返回 `end_turn`，**不发送 `compaction_update`**；宿主诚实归类为 `unverifiable` 且保持权威状态不变。
- **`opencode-acp`**：异步推送 10 条命令，未声明 `/compact`。
- **`codex-cli`**：CLI 通道不支持 ACP 原生 `/compact`，零子进程返回 `unsupported`。
