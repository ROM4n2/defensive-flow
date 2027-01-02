# 02 · 开源运行时与控制面调研

> 基准日期：`2026-12-21` | 证据等级：Tier A（仓内已接入依赖实测）/ Tier B（公开开源仓库调研）

## 1. 关键项目评估表

| 项目 | 许可 | 核心架构与 UX 精华 | 对 `dfs-flow` 的取舍 |
| --- | --- | --- | --- |
| **Pi（[`earendil-works/pi`](https://github.com/earendil-works/pi)，原 `badlogic/pi-mono`）** | MIT | **“反框架”极简哲学**：薄核心（`pi-ai`/`pi-agent-core`/`pi-tui`/`pi-coding-agent`）+ 四级扩展（TS `Extensions`/`SKILL.md`/模板主题/`Packages`）；**append-only JSONL 可分叉会话树**；零重启热切模型；明确不内置 OS 沙箱 | **重点借鉴**：① JSONL 可分叉树状结构天然契合「主河道分叉出并行支流」；② 保持核心编排极简（最新核验见 [18-thin-harness-plugins-and-settings-ux.md](18-thin-harness-plugins-and-settings-ux.md)） |
| **T3 Code (`pingdotgg/t3code`)** | MIT | BYO 订阅控制面，聚合 Claude / Codex / OpenCode / Antigravity 等多 CLI；**每条线程独立 Git Worktree**；**性能优先观**（把 UI 掉帧与高延迟当 P0 Bug，瘦身推送负载）；支持多端同步 | **重点借鉴**：验证“异构 CLI + 每线独立 Worktree + 高帧率轻前端”可行；**差异化**：T3 Code 仍是平铺线程列表，缺乏「主河道统筹与分级汇流」 |
| **Gas City (`gastownhall/gascity`)** | MIT | Layer 0–1 `runtime.Provider` 会话抽象（解耦生命周期、投递、存活探测、元数据与编排）；Mayor/Polecat 分层 | **已部分移植与借鉴**：`internal/proc` 裁剪移植自其进程组模块，`internal/executor/session_runtime.go` 借鉴其 `runtime.Provider` 分层；**不引入**其重型 Dolt/Beads/tmux 运维栈 |
| **ACP 生态（`coder/acp-go-sdk`、`opencode acp`、`claude-agent-acp`、`codex-acp`）** | Apache-2.0 / MIT | 标准化 JSON-RPC over stdio（`initialize` / `session/new` / `session/resume` / `session/prompt` / `session/update` / `session/cancel`），客户端与 Agent 子进程彻底解耦 | **直接复用（Tier A）**：仓内 `go.mod` 已引入 `github.com/coder/acp-go-sdk v0.20.0`（0 传递依赖），支撑 `SessionPool` 长驻多轮会话复用 |

## 2. 明确不整包引入的方案

- **`coder/agentapi`**：侧重 HTTP + PTY 屏幕抓取控制 TUI，而本项目已具备原生 ACP 与结构化流事件。
- **`kart-io/goagent` / `Protocol-Lattice/go-agent` / `OpenHands` / `ii-agent-runtime`**：偏向自持 LLM API Key 或重型容器/图框架，与本项目“本地已登录异构 CLI / ACP 编排”定位错位。
- **`@assistant-ui/react`（MIT）**：Phase 1–2 保持现有轻量栈（`react-markdown` + `remark-gfm` + `lucide-react`），仅在后续交互卡片复杂度显著超出自研维护性价比时按 ADR-0009 评审引入。
- **`streamdown`（Apache-2.0，2026-12-21 评估）**：强依赖 Tailwind CSS 扫描类名（`@source`），与当前纯 CSS 前端栈冲突；改为仅引入其拆出的零依赖自愈包 `remend@1.5.2` + `marked@18.4.2`（`marked.lexer`）。
- **`react-mentions`（MIT，2026-12-21 评估）**：长期停维且与 React 19 peer deps 冲突；改为复用仓内已安装的 `cmdk@^1.1.1` + 原生 `<textarea>` 实现 `/` 与 `@` 内联补全。
