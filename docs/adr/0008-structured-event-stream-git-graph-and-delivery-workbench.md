---
title: "ADR-0008: 结构化事件流执行引擎、纯 Git Graph 与可插拔终端逃生舱"
date: 2026-12-20
status: accepted
decision-makers: ROM4n2
---

# ADR 0008：结构化事件流执行引擎、纯 Git Graph 与可插拔终端逃生舱

> **部分修订（见 [ADR 0010](0010-conversational-coordinator-architecture.md) / [ADR 0011](0011-river-flow-parallel-tributaries-and-confluence.md)）**：保留 `StreamEvent`、纯 Git Graph 与 `TerminalPort` 外部终端逃生舱；Vibe-Kanban 交付闸门主画布及“不渲染聊天气泡”约定已被河道对话式工作台取代。

## 1. 背景与问题陈述

在 [ADR 0007](0007-heterogeneous-multi-agent-roles-and-acp.md) 完成 `schema_version = 4` 四角色后端引擎与 ACP 协议插槽、以及本地提交 `e53de20` 落地 Agent 目录、只读角色对话和文件预览契约后，桌面端进入重构收口期。原型迭代与代码审视暴露出三处根本性错位：

1. **无状态 CLI 被硬包成“聊天气泡”**：现有 `claude-cli` / `codex-cli` 以无状态子进程运行，强行拼历史 prompt 渲染成微信式聊天气泡，不仅增加脆适配层，还丢失了真实的读文件、改代码、跑命令过程；发送框内附加的“同时按此意见生成新版方案”前置勾选框混淆了“讨论追问”与“正式交接修订”。
2. **手绘流程图脱离真实 Git 历史**：工作台的每次尝试本质上都是隔离 Worktree 中的真实 Git commit SHA。用硬编码流程图表达回流和状态，不如直接基于只读 `git log` 绘制纯 Git Graph 来得真实、可审计、零漂移。
3. **内置 PTY 终端与轻量化受控交付存在张力**：桌面壳采用 Wails v3 + 系统 WebView2，主目标平台为 Windows。内置 `ConPTY + xterm.js` 虽能提供原版 TUI 体感，但会引入重依赖、Windows 调整尺寸风暴和“终端 ANSI 与工作台状态机割裂”的长期维护债。

同时，未来若在真实日常使用中确认存在原版 TUI 痛点，架构必须预留干净的插件/端口边界，避免推倒重来。

## 2. 决策驱动因素

- **轻量实用、克制依赖**：Go 根模块当前（M1–M3）保持 **零新增外部依赖**（标准库 `bufio`/`encoding/json` + 已有 `acp-go-sdk` + `internal/proc` 调原生 `git log` 足够清晰稳健）；桌面前端（M4）经本 ADR 批准按需引入 4 组轻量 MIT 包（`lucide-react`、`react-markdown` + `remark-gfm`、`prism-react-renderer`、`react-resizable-panels`），拒绝重型黑盒框架与过早背入 `xterm.js` / Windows ConPTY。
- **真实可审计的执行体感**：直接将 ACP `session/update` 与 CLI JSONL 流渲染为干净的结构化事件时间线，取代伪造聊天气泡。
- **受控交付流优先**：借鉴 `BloopAI/vibe-kanban` 的「任务 → 隔离 Worktree → 方案/执行交接 → Git Graph & Diff 审阅交付」闭环，严守“指定 SHA 独立验收、绝不自动合并”。
- **面向未来的可插拔扩展**：通过明确接口预留 `TerminalPort`，V1 以“一键打开外部系统终端进入隔离 Worktree”做逃生舱，后续可零入侵接入插件化或内置 PTY 终端面板。

## 3. 备选方案

### 3.1 底层 Agent 接入与呈现引擎

- **方案 1（采用）：结构化事件流为主（ACP + `codex exec --json` + Claude `stream-json`）+ 外部系统终端逃生舱 + 预留可插拔 `TerminalPort`**
  - 主路径全部经 `internal/proc.Starter` 异步按行消费结构化事件，统一映射为 `AgentStreamEvent` 并实时推送至桌面端时间线。
  - 提供 `TerminalPort` 端口，V1 实现 `ExternalTerminal`（按安全参数表启动系统终端并定位到隔离 Worktree），同时保留会话级可插拔终端接口供未来按证据扩展为插件/内置 PTY。
  - **优点**：纯管道读写内存极低、无 WebGL/终端缓冲开销；无 ANSI 乱码与权限提示死锁；完整保留受控角色交接与失败归因；零新增 Go/npm 依赖。
  - **缺点**：不支持 JSON 流或 ACP 的任意三方互动 CLI 无法在主界面直接敲键，需通过外部系统终端逃生舱介入。
- **方案 2（否决）：以内置 Windows ConPTY + `xterm.js` 作为主交互界面**
  - **优点**：对重度终端用户最原汁原味，零转译损耗。
  - **缺点**：Windows 下 ConPTY 本地 reflow 与 `xterm.js` 时序错位易触发 resize storm 与断行花屏（需实现单在途 resize 协议与 16ms 帧合批），异常退出易留孤儿 ConPTY 宿主进程；且从 ANSI 流无法可靠提取阶段结论、方案修订与审批动作，向 stdin 注入按键易引发竞态，使 `dfs-flow` 退化为多开终端壳；还需放宽 ADR-0006 依赖白名单并增大前端包体积。
- **方案 3（暂缓，经端口预留）：一步到位双轨内置可折叠 PTY 抽屉**
  - **优点**：同时覆盖结构化流与原版 TUI。
  - **缺点**：在真实日常狗食尚未证实外部终端逃生舱不够用前，提前承担 ConPTY 维护债与跨平台调试成本，违反 YAGNI。

### 3.2 工作台产品骨架与交互重心

- **方案 1（采用）：Vibe Kanban 交付流骨架 + 纯 Git Graph 视图 + 讨论与交接解耦**
  - 以「任务 → 隔离 Worktree → 结构化执行/方案产物交接 → 纯 Git Graph & Diff 审阅交付」为主轴。
  - 右栏以只读 `git log` 派生的 **Git Graph** 为核心视觉锚点，叠加候选 SHA、验收结论、审查状态与待交付标记；点击任意节点即可对比改动 Diff。
  - 中栏去掉“同时按此意见生成新版方案”前置勾选框；输入框仅保留极简浅色占位提示（如 `向 架构规划 (codex-cli) 提问…`），将讨论追问与方案交接明确拆开：只有产出/修订方案后，才在方案卡片上呈现**「确认并交接给实现」**动作。
  - **优点**：页面克制不杂乱，直击 `dfs-flow` “隔离 Worktree + 真实 SHA 验收 + 不自动合并”的差异化优势，零手绘假图漂移。
  - **缺点**：不适合追求“多标签自由闲聊平台”的使用预期。
- **方案 2（否决）：Paseo / ACP-UI 会话中心骨架**
  - **优点**：自由多会话聊天体验更贴近通用 AI 聊天客户端。
  - **缺点**：Git、Diff 与独立验收退居次级侧栏，容易弱化受控交付与强制验收纪律，界面也更易显得零散臃肿。

## 4. 决策结论

同时采纳 **3.1 方案 1** 与 **3.2 方案 1**，并锁死以下四项架构契约：

1. **统一结构化事件模型（`executor.StreamEvent`）**：在 `internal/executor` 定义只读流事件（生命周期、思考/文本增量、工具调用、命令输出、权限拒绝、方案/审查产物），通过 `InvokeRequest.OnEvent` 向上转发；`internal/app` 经 `workbench:stream` 向前端推送实时执行时间线并做有界本地持久化，不伪造聊天气泡。
2. **预留可插拔终端端口（`app.TerminalPort`）**：定义 `Capabilities()` 与 `OpenWorktree(ctx, req)` 基础能力，以及预留的会话型插件接口描述（不提前引入实现依赖）。V1 默认提供 `ExternalTerminal` 适配器（显式 argv 拉起 `wt.exe` / `pwsh` / `cmd`，禁止 shell 拼接注入），当用户需要原版 TUI 时一键进入隔离 Worktree。
3. **纯 Git Graph 单一真源（`workspace.ReadCommitGraph` + `app.ReadGitGraph`）**：通过 `internal/proc` 执行只读 `git log` 解析提交拓扑、分支/引用与父子关系，`internal/app` 唯一负责叠加每轮 `Attempt`、验收结果、审查结论和当前待交付候选标记，前端只读渲染。
4. **解耦角色讨论与方案交接**：保留 `dialogue.go` 的只读追问能力作为轻量辅助区，移除前端“发消息前勾选生成新版方案”的反直觉开关；正式重规划/交接统一收口为明确的阶段动作（方案卡片上的「更新方案」与「确认并交接给实现」）。

本决策**不修改** [ADR 0006](0006-modular-architecture-and-dependency-policy.md) 根模块 `go.mod` 外部依赖白名单（M1–M3 零新增 Go 依赖；未来若因真实痛点通过 `TerminalPort` 插件化接入内置 PTY，再经 ADR 补充审批 Go PTY 库）；同时按 ADR-0006 务实准入原则，正式批准桌面前端子模块（`desktop/frontend/package.json`，M4 阶段）引入 4 组轻量 MIT 开源依赖：`lucide-react`、`react-markdown` + `remark-gfm`、`prism-react-renderer`、`react-resizable-panels`。完整继承 [ADR 0002](0002-git-verification.md) 与 [ADR 0007](0007-heterogeneous-multi-agent-roles-and-acp.md) 的全部安全与隔离不变量。

## 5. 影响、权衡与护栏

- **正面影响**：
  - 桌面端冷启动快、内存占用低，完全避开 Windows ConPTY 与 `xterm.js` 的跨平台渲染和进程泄漏坑。
  - 执行过程（读文件、改代码、跑命令、失败根因）直接透明可见，比硬转译气泡更具工程可信度。
  - 纯 Git Graph 与真实仓库提交历史 1:1 对齐，彻底消灭手绘流程图与真实候选 SHA 脱节问题。
  - `TerminalPort` 为未来按需插件化内置终端留出清晰接缝，避免架构返工。
- **负面影响与缓解**：
  - **不支持结构化流的任意交互 CLI 无法内置敲键**：缓解方式为提供 `ExternalTerminal` 一键进入 Worktree 逃生舱；若日常使用出现高频刚需，再独立立项基于 `TerminalPort` 插件化引入 ConPTY/`xterm.js`。
  - **本地 `claude` CLI 流式参数暂未实机验证**：本机当前 shell `PATH` 未安装 `claude`，其 `--output-format stream-json` / `--resume` 适配按 Tier B 文档实现并标注 `UNVERIFIED`，待本机安装登录后以真实探针与契约测试核验。
- **四类已知缺陷前置护栏（Known Defect Classes Pre-Check）**：
  1. **错误分类宽度**：流式解析与终端启动必须区分永久错误（如未鉴权 `-32000`、可执行文件缺失、不支持的 JSON 格式）与可重试错误（瞬态超时/中断）；原始 stderr 与非法 JSON 行必须写入诊断日志，不得只返回错误码。
  2. **取消上下文清理**：中止流式子进程后，收尾落盘最终事件、更新 `run.json` 与释放 `run.lock` 必须使用脱离取消的短超时上下文（`context.WithoutCancel` + 有界超时），防止运行永久卡在“执行中”。
  3. **绝对进度语义**：阶段、轮次、Git Graph 节点与候选状态全部从磁盘权威快照与只读 `git log` 派生；断线重连、窗口刷新或重复打开后结果一致。
  4. **单一真源**：阶段交接资格、角色绑定与 Git Graph 节点状态均仅在 `internal/app` 计算，CLI 与桌面端禁止自行推导状态机或分支图叠加规则。
- **合规护栏**：
  - `internal/arch_test.go` 强制约束单向依赖 DAG（`desktop/bridge` 仅依赖 `internal/app` 与 `internal/workflow`）、全仓唯一 `os/exec` 出口（`internal/proc`）及根 `go.mod` 白名单零扩充。
  - 所有新建与修改源文件严格控制在预提交 1000 行 `[BLOAT]` 阈值以下，新能力拆入独立高内聚文件。

## 6. 参考与证据分级

- **Tier A（一手本机与仓内核验，2026-12-20）**：
  - `codex-cli 0.177.3` 本地 `--help` 实测确认支持 `codex exec --json` 与 `codex exec resume`（非交互 JSONL 事件输出与会话续接）。
  - 仓内代码：[acp.go](../../internal/executor/acp.go)、[codex.go](../../internal/executor/codex.go)、[claude.go](../../internal/executor/claude.go)、[arch_test.go](../../internal/arch_test.go#L180-L182)。
  - 既有关联 ADR：[ADR 0002](0002-git-verification.md)、[ADR 0006](0006-modular-architecture-and-dependency-policy.md)、[ADR 0007](0007-heterogeneous-multi-agent-roles-and-acp.md)。
- **Tier B / `UNVERIFIED`**：
  - Claude Code CLI `--output-format stream-json` / `--input-format stream-json` / `--resume` 能力依据官方文档与公开仓库资料；因当前 shell `PATH` 未安装 `claude`，本地实机行为标记为 `UNVERIFIED`。
- **Tier B / C（开源工作台与工程问题对标）**：
  - `BloopAI/vibe-kanban`（任务 → 隔离 Worktree → 流式执行 → 内联 Diff 交付骨架）
  - `getpaseo/paseo`（多 CLI 并行 Worktree 桌面控制台参考）
  - `formulahendry/acp-ui`（协议原生 ACP 事件渲染参考）
  - `winfunc/opcode`（轻量原生 WebView Agent 管理台参考）
  - Windows ConPTY + `xterm.js` 社区工程反馈：reflow / resize storm、孤儿宿主进程与 ANSI/结构化状态冲突。
