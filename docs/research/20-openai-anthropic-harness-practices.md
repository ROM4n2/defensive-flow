# 20 · OpenAI 与 Anthropic 官方 Harness 工程实践综合及 Wave 2 落点

> 基准日期：`2027-01-02` | 证据等级：Tier A（2024–2027 官方工程博客、API/工具链文档、开源实现与本仓源码核查） | 前置基线：Wave 1 已随 PR `#76`（`2047309`，CI Run `53278749524`，Windows 构建与 `--self-test` 通过）合入 `main` | 关联：[DECISIONS.md](../DECISIONS.md)、[architecture.md](../architecture.md)、[18-thin-harness-plugins-and-settings-ux.md](18-thin-harness-plugins-and-settings-ux.md)、[19-handoff-and-recovery-semantic-integrity.md](19-handoff-and-recovery-semantic-integrity.md)

## 0. 核心结论

- **架构方向被双重印证**：`dfs-flow` 既有的「ACP 优先长连接 + 薄编排 + 厚底盘（机械门禁、Worktree 隔离、确定性 `verifier`、`schema_version = 1` 恢复日志）」与 OpenAI（App Server / Harness Engineering）及 Anthropic（Session–Harness–Sandbox 解耦 / Unhobbling）的一手实践高度一致，**无需推翻底座或引入重型编排框架**。
- **聚焦 6 条真实可观测缺口（Wave 2）**：拒绝追逐营销数字与概念堆砌，只将有本仓源码实证（假绿、状态残留、无界输出锁死会话、超时误分类与静默吞错、MCP 工具契约、`allow_always` 快捷键提权与审批盲点）的 6 项修复纳入 Wave 2 并行轨道。
- **务实复用，拒绝零依赖教条**：严格遵循 [DECISIONS.md](../DECISIONS.md) §2.2 阶梯——成熟宽松许可 OSS（MIT/Apache-2.0/BSD/ISC）在确实优于标准库与仓内原语时直接复用；Wave 2 的 6 项改动规模小且紧耦合域契约，经评估采用标准库与仓内既有真源成本更低、边界更清晰（详见 §3）。
- **明确消除重复立项**：核查确认 `gh issue view 27`（2026-12-29）关于 ACP `Prompt` `StopReason` 漏检的旧线索**已修复**；`docs/research/18` 中提到的 `ValidateProfile` 与 `emitHook` 漂移项亦**已在现码落地**。

---

## 1. OpenAI 一手信源表（2025–2027）

| 标题 | 规范 URL | 日期 / 状态 | 核心工程主题 |
| --- | --- | --- | --- |
| *Harness engineering: leveraging Codex in an agent-first world*（Ryan Lopopolo） | `https://openai.com/index/harness-engineering/` | `2026-02-11` | Repo-as-System-of-Record、单向域分层、报错内嵌修复指引、Doc-Gardening 熵治理 |
| *Unrolling the Codex agent loop* | `https://openai.com/index/unrolling-the-codex-agent-loop/` | `2026-01-23` | 无状态 Responses API、严格前缀缓存卫生（防 `tools/list_changed` 破缓存）、`/responses/compact` |
| *Unlocking the Codex harness: how we built the App Server* | `https://openai.com/index/unlocking-the-codex-harness-how-we-built-the-app-server/` | `2026-02-04` | 双向 JSON-RPC 三原语（Thread / Turn / Item）取代 MCP 承载 IDE/GUI 交互 |
| *Introducing the Codex app*（OpenAI Blog） | （检索仅得跳转链接，无直接规范 URL） | `2026-02-02` | Worktree 隔离、后台 Automations 工作树与 Handoff |
| *Auto-review* | `https://openai.com/safety-alignment/auto-review/` | `2026-04-30` | Guardian 次级审查 Agent（减少打断，但存在延迟、token 成本与非确定性漏拦） |
| `openai/codex` & Codex Docs | `https://github.com/openai/codex` / `https://developers.openai.com/codex` | 滚动更新（具体提交日期未知） | `truncate.rs` Head+Tail 截断、`execpolicy` 前缀规则、`AGENTS.md` 32 KiB 静默截断、`apply_patch`、`turn/steer` |
| *A Practical Guide to Building Agents* | `https://cdn.openai.com/business-guides-and-resources/a-practical-guide-to-building-agents.pdf` | `2025-04` | Handoffs/`input_filter`、纵深 Guardrails、HITL 暂停恢复与结构化退出 |
| `openai/openai-agents-python` & Docs | `https://github.com/openai/openai-agents-python` / `https://openai.github.io/openai-agents-python/` | 滚动更新（具体版本/日期未知） | `tool_error_formatter`、分类错误文案、`RunState`、`max_turns`、`output_type` |

## 2. Anthropic 一手信源表（2024–2026）

| # | 标题 | 规范 URL | 日期 / 状态 | 核心工程主题 |
| --- | --- | --- | --- | --- |
| S1 | *Building effective agents* | `https://www.anthropic.com/engineering/building-effective-agents` | `2024-12-19`（基线） | Workflow vs Agent 最小复杂度、确定性编排原语 |
| S2 | *Claude Code: Best practices for agentic coding* + 滚动文档 | `https://www.anthropic.com/engineering/claude-code-best-practices` / `https://code.claude.com/docs/en/{best-practices,permissions,sandboxing}` | `2025-04-18`（文档滚动更新，exact date unknown） | `CLAUDE.md` 瘦身（软指南 vs 硬配置）、`deny → ask → allow` 规则优先 |
| S3 | *How we built our multi-agent research system* | `https://www.anthropic.com/engineering/multi-agent-research-system` | `2025-06-13` | Orchestrator-Worker 隔离上下文、约 `4×` / `15×` token 成本乘数、证据引用 |
| S4 | *Writing effective tools for agents — with agents* | `https://www.anthropic.com/engineering/writing-tools-for-agents` | `2025-09-11` | 任务级少而精工具、`concise`/`detailed` 响应分级、有界截断与可操作报错 |
| S5 | *Effective context engineering for AI agents* | `https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents` | `2025-09-29` | Attention Budget、JIT 检索、Compaction、Tool Result Clearing、`NOTES.md` |
| S6 | *Making Claude Code safer with sandboxing* | `https://www.anthropic.com/engineering/claude-code-sandboxing` | `2025-10-20` | macOS Seatbelt / Linux+WSL2 bubblewrap 双隔离（原生 Windows 不支持内置 OS 沙箱） |
| S7 | *Code execution with MCP* | `https://www.anthropic.com/engineering/code-execution-with-mcp` | `2025-11-04` | 大量工具场景下以代码沙箱过滤中间数据 |
| S8 | *Introducing advanced tool use on the Claude Developer Platform* | `https://www.anthropic.com/engineering/advanced-tool-use` | `2025-11-24` | Tool Use Examples、`defer_loading`、Programmatic Tool Calling |
| S9 | *Effective harnesses for long-running agents* | `https://www.anthropic.com/engineering/effective-harnesses-for-long-running-agents` | `2025-11-26` | Initializer/Coding 分工、单特性切片、端到端验证与干净交接 |
| S10 | *Demystifying evals for AI agents* | `https://www.anthropic.com/engineering/demystifying-evals-for-ai-agents` | `2026-01-09` | Outcome vs Transcript、`pass@k` vs `pass^k`、三类 Grader |
| S11 | *Lessons from Building Claude Code: Prompt Caching Is Everything*（Thariq Shihipar）+ API 文档 | `platform.claude.com/docs` prompt caching（原帖发于 X，无独立 engineering slug） | `2026-02-20`（文档 date unknown） | `tools → system → messages` 精确前缀缓存层级与防抖 |
| S12 | *Harness design for long-running application development*（Prithvi Rajasekaran） | `https://www.anthropic.com/engineering/harness-design-long-running-apps` | `2026-03-24` | Evaluator 分离与强模型时代适度卸除冗余 sprint 脚手架 |
| S13 | *How we built Claude Code auto mode: a safer way to skip permissions* | `anthropic.com/engineering` 同名文（精确 slug 未在检索文本中逐字确认）+ `https://code.claude.com/docs/en/permissions` | `2026-03-24`（`2026-08` 起对 Pro/Max/Team 默认） | 93% 盲点审批疲劳、两阶段推理盲区分类器（披露 Shell FPR `0.4%`、FNR `17%`） |
| S14 | *Scaling Managed Agents: Decoupling the brain from the hands* | `https://www.anthropic.com/engineering/scaling-managed-agents` | `2026-04-08` | Session / Harness / Sandbox 三层解耦与只追加事件日志 |
| S15 | *Unhobbling agent harnesses*（Lance Martin） | `https://claude.dev/blog/unhobbling-agent-harnesses/` | `2026-12-08` | 模型迭代后定期删除过时脚手架；逐工具 LLM judge 最高膨胀 `+89%` 成本 |

---

## 3. 客观开源复用评估（无「零依赖教条」）

按 [DECISIONS.md](../DECISIONS.md) §2.2 明确口径：**本仓不搞零依赖教条**，复用顺序为「原生工具/SDK 内置原语 → 标准库 → 仓内既有真源 → 成熟宽松许可 OSS（MIT/Apache-2.0/BSD/ISC，严禁 AGPL-3.0）」。本仓当前已按此原则直接复用了 `coder/acp-go-sdk`、`modelcontextprotocol/go-sdk`、`egoist/mygo`、`sahilm/fuzzy`（MIT）、`gofrs/flock`（BSD-3-Clause）、`bmatcuk/doublestar/v4`（MIT）与 `xmengnet/go-mermaid`（纯 Go 原生渲染）。

**为什么 Wave 2 的 6 项修复客观上优先选择了标准库与仓内既有真源**：

| 改造面 | 现有标准库 / 仓内原语 | 引入新第三方库的成本与收益对比 | 结论 |
| --- | --- | --- | --- |
| JSONL 假绿识别 | `encoding/json` + 既有 `lineStreamWriter` | 纯协议字段判定（`result.is_error` / `turn.failed`），无通用库可替代 | 标准库 + 仓内扩展 |
| 支流守卫前置失败回滚与忙锁 | `internal/app` 状态机 + `SessionBusy` | 仓内私有业务不变量 | 仓内修改 |
| 有界缓冲、UTF-8 Head+Tail、4MB JSONL 防锁死与脱敏 | `unicode/utf8.RuneStart` + 既有 `SecretRedactor` / `diaglog` | 仅 ~40–60 行内聚助手即可按字节边界与中文安全规则裁切并嵌入省略标记；外部截断库无法共享仓内 `SecretRedactor` 且易带传递依赖 | 标准库 + 仓内单一真源 |
| 超时分类、32 KiB stderr 尾缓冲与静默吞错诊断 | `errors.Is(ctx.Err(), context.DeadlineExceeded)` + 固定容量切片环形缓冲 + `RecordDiagEvent` | 无需为数十行固定环缓冲引入外部 ringbuf 依赖 | 标准库 + 仓内真源 |
| `coordinator_mcp` 契约与 `@trib` 信任边界 | 已复用官方 `modelcontextprotocol/go-sdk` + `diaglog` 脱敏 + `[TRUST_BOUNDARY=...]` | 仅补充参数校验、示例文案、`concise`/`detailed` 裁剪与确定性排序 | 复用既有 SDK |
| 权限审批防疲劳与 `allow_always` 快捷键提权 | 已复用 `egoist/mygo` 控件与 `Semantic` 主题令牌 | 仅收紧匹配函数、区分样式并外置展开态信号 | 复用既有 GUI 框架 |

**未来按需可重评的成熟宽松许可 OSS 候选**：
- **`github.com/rivo/uniseg`（MIT）**：若未来需要在终端、窄列表或表格内按 **grapheme cluster / 东亚双宽显示列** 精确截断（超出 `utf8.RuneStart` 字节安全语义），优先复用而非自写 Unicode 宽字符表。
- **`@anthropic-ai/sandbox-runtime`（Apache-2.0）**：若未来扩展 Linux/macOS 端并需要外置 OS 级文件系统+网络代理沙箱（参考 S6），可评估经受控适配接入，绝不在本仓自研 OS 沙箱。

---

## 4. 三维度决策矩阵

### (a) Wave 2 采纳矩阵（6 条具体改造轨道）

> 说明：轨道 1–5 对应 Wave 2 并行实施轨道（`internal/executor` + `internal/workspace` 与 `internal/app`），轨道 6 与本文在本分支先行落地。

| # | 轨道 | 实证问题（来源：`codebase-gap-auditor`） | 关键落点 | 对应一手实践 |
| --- | --- | --- | --- | --- |
| 1 | **JSONL 假绿修复**（P0） | Claude/Codex CLI 输出 `result.is_error: true` / `turn.failed` 但退出码为 `0` 时，`lineStreamWriter` 仅发错误事件却返回 `err == nil` | `internal/executor/{stream,claude,codex}.go`：记录 `LastError()`，退出码 `0` 但存在末次错误时转结构化非 `nil` 错误 | OpenAI `tool_error_formatter` / 零静默失败 |
| 2 | **支流守卫前置失败回滚 + 忙锁补齐**（P0） | `beginTributaryTurnGuarded` 失败后仍追加空回复、`TurnCount++`、残留 `running`；`sendTributaryCompactTurn` 漏查 `SessionBusy` | `internal/app/{tributary_turn,tributary_exec,session_compact_turn}.go`：区分前置失败标志并回滚状态，守住 `tributary_exec.go <= 410` 棘轮 | Anthropic S14 / `#70` 恢复一致性 |
| 3 | **有界输出 + UTF-8 Head+Tail + 4MB 防锁死 + `diag` 脱敏**（P0/P1） | 流/工具切片与 `ReadTextFile` 无界，单行超 `4MB` 永久触发 `bufio.ErrTooLong`；原始字节截断打碎中文；`lineStreamWriter.diag` 未脱敏 | `internal/executor/{output_bounds,stream,acp_client,acp_callbacks}.go`、`internal/workspace/git.go`、`internal/app/{session_store,session_turn,tributary_turn,diaglog,tributary_verify}.go` | OpenAI `truncate.rs` Head+Tail + 省略标记 + Remediation-in-Error |
| 4 | **超时 vs 取消分类 + ACP stderr 尾缓冲 + 静默吞错诊断**（P1） | `DeadlineExceeded` 被误标为 `cancelled`；MCP 跳过/损坏行/写盘失败被静默丢弃；ACP 启动退出缺 stderr 上下文 | `internal/executor/{session_runtime_acp,acp,session_runtime_open,acp_containment}.go`（32 KiB 脱敏 stderr 环缓冲 + MCP 挂载跳过告警）与 `internal/app/{session_turn,tributary_turn,side_chat,session_store,external_mcp}.go`（补 `RecordDiagEvent`） | 失败可诊断性与诚实错误分类 |
| 5 | **`coordinator_mcp` 工具契约 + `@trib` 信任边界**（P1） | `dispatch_tributary` 报错无示例且缺数量/字节界，`list_tributaries` 无裁剪；`@trib` 注入未脱敏且缺 `VerifyPassed` 与边界标记 | `internal/app/coordinator_mcp.go`（参数界、可操作报错、`concise`/`detailed` 与截断、固定注册序防破前缀缓存）、`internal/app/tributary.go`（脱敏 + `[TRUST_BOUNDARY=tributary_summary]`） | Anthropic S4/S8/S11；OpenAI 前缀缓存稳定性 |
| 6 | **权限审批防疲劳与 `allow_always` 快捷键提权修复**（P1 · 本分支已实现） | `preferredAllowOptionID` 无 `allow_once` 时静默回退到非 reject 项（可误触 `allow_always`）；卡片硬剪裁 `Paths`/`Detail` 无展开 | `desktop-native/internal/views/{shortcuts_helpers,permission_card,app_shell}.go`、`views_permission_test.go`（`allow_once` 独占快捷键、`allow_always` 警示样式+文案、按请求展开/收起且信号外置于 `WorkbenchShell`） | Anthropic S13 审批疲劳治理（去 LLM 判官，用 UI 清晰度与确定性硬边界防误点） |

### (b) `dfs-flow` 已覆盖矩阵（请勿重复立项）

| 机制 / 历史线索 | 仓内证据 | 状态说明 |
| --- | --- | --- |
| **`gh issue view 27`（2026-12-29）ACP `Prompt` `StopReason` 漏检线索** | `acp.go:182,244`、`session_runtime_acp.go:111,144`、`acp_audio.go:87,97`、`acp_stop_reason.go:22-35` | **不再成立（已修复）**：3 处生产 `conn.Prompt` 均经 `acpPromptStopError` 校验仅放行 `end_turn`，未知终态主动驱逐连接 |
| **`docs/research/18` 已漂移项（现码已实现）** | `internal/executor/profile.go:172-196`、`session.go:196`、`tributary_exec.go:125`、`tributary_turn.go:258`、`tributary_confluence.go:200`、`tributary_verify.go:69` | ① `ValidateProfile` 已校验 `Protocol`↔`Driver` 一致性并返回中文错因；② `emitHook` 已在 5 个生命周期点真实接入 |
| Repo-as-System-of-Record 与渐进式披露 | `AGENTS.md`、`docs/DECISIONS.md`、`docs/architecture.md` §2.5、`docs/research/README.md` | 对齐 OpenAI Harness Engineering 与 Anthropic S5 |
| 五层单向 DAG、命名与大文件棘轮门禁 | `internal/arch_test.go`（Rules 1–9）、`internal/arch_hygiene_test.go`（Rules 10–13）、`views_guardrails_test.go` | 报错自带替代指引（Remediation-in-Error） |
| 双向长连接会话原语（对标 Codex App Server） | `coder/acp-go-sdk` 长驻连接 + 主河道原生能力透传 | 无需自研 App Server 或协议层 |
| 原生 `/compact` 约束连续性与边界收尾（`#62`） | `acp_compaction.go`、`session_compact_{outcome,capability}.go`、`docs/research/13` | 对齐 OpenAI 压缩概念与 Anthropic S5（无私有 API 绑定） |
| 跨 Agent 交接信封、审批失效与恢复核对（`#70`） | `internal/app/{handoff*,checkpoint*,acceptance_view}.go`、`docs/research/19` | `schema_version = 1`、权威规约双边界透传、`SessionBusy` 防重派 |
| 确定性验收、Worktree 隔离、路径防逃逸与进程回收 | `internal/verifier/command_checker.go`、`internal/executor/policy.go`、`internal/proc/proc_windows.go` | Worktree 绝不自动合并，严格模式 `StripCredentialEnv` + 64 KiB 有界缓冲 |
| 任务级少而精 MCP 与回环鉴权 | `internal/app/coordinator_mcp.go`（`127.0.0.1:0` + 常量时间 Bearer，仅 2 个工具） | 对齐 Anthropic S4；默认零端口按开关启用 |

### (c) 延后 / 拒绝矩阵（含失效模式与成本权衡）

| 机制 / 提议 | 处置 | 具体失效模式与成本权衡 |
| --- | --- | --- |
| **内置 LLM Auto-Review / Auto-Mode 逐工具分类器**（OpenAI Auto-review / Anthropic S13） | **拒绝** | Anthropic 官方披露 Shell 场景 FNR 高达 `17%`（不能替代确定性隔离与人工核对），S15 实测逐工具 LLM judge 最高膨胀 `+89%` 任务成本；违背 `dfs-flow` 零额外 API Key 与主河道透明审批原则 |
| **原生 Windows 宣称内置 OS 级进程沙箱**（Anthropic S6 / Codex Windows 沙箱） | **拒绝** | Claude Code 本身仅支持 macOS Seatbelt / Linux+WSL2 bubblewrap；结合 `CLI #48`（Win11 自动页文件下 Job Object 限制未阻断内存逃逸），诚实声明 `Worktree != OS 沙箱`、`Job Object != 硬内存沙箱` |
| **代码执行 MCP 沙箱 / Tool Search 工具目录**（Anthropic S7/S8） | **拒绝** | `dfs-flow` 自有协调者 MCP 仅 2 个工具，属于典型 `N=1` 过度工程；仅补极简参数示例即可 |
| **叠建自由文本 `NOTES.md` / `claude-progress.txt` 双真源**（Anthropic S5/S9） | **拒绝** | 已有确定性 `AcceptanceSpec`、`checkpoint.json` 与 `handoff` 信封；自由文本笔记易漂移且绝不可作授权/验收真源 |
| **非严格模式盲剥 `os.Environ()`** | **拒绝（修正原审计建议）** | 当 `strict=false && len(AuthEnvKeys)==0` 时，内置 CLI Profile 依赖用户 Shell 里的 `ANTHROPIC_API_KEY` / `OPENAI_API_KEY`；盲目清空会直接打断默认开箱可用性。改为保留 `filterProfileEnv` 语义、在 `lineStreamWriter.diag` 接入脱敏，并在 `verifier/command_checker.go` 维持 `StripCredentialEnv` |
| **重型 `VictoriaMetrics` / CDP 临时观测栈**（OpenAI Harness Engineering） | **拒绝** | 纯 Go MyGo 原生桌面无 WebView2/DOM，已具 `ui.Tester` 无头渲染 + `--self-test` 零写入闭环 |
| **`apply_patch` DSL / 私有 `/responses/compact` 依赖** | **拒绝** | 宿主不应侵入替换下游 Agent 文件编辑原语，也不绑定单厂商私有压缩接口 |
| **`AGENTS.md` 链 32 KiB 体积诊断 / 低频只读 Doc-Gardening 巡检**（OpenAI） | **延后** | 有真实防坑价值（防深层规则被静默丢弃），但属诊断增强而非阻断缺陷；适合后续作为只读 `AdvisoryProposal` 小单排期（严禁自动合并） |
| **`pass@k` vs `pass^k` 评估口径与多支流并发成本透明**（Anthropic S3/S10） | **延后** | 跨执行器对比时区分探索能力（`pass@k`）与稳定性（`pass^k`）；遥测缺真值时继续诚实标 `unknown`（避免拍脑袋估价） |
| **独立大文件重构（如 `internal/workspace/git.go` 644 行）** | **延后（分离重构）** | 严格遵循 Bugfix 与重构分离红线，待 Wave 2 合入后再单独按职责拆解 |
