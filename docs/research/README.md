# 多 Agent UI/UX 与架构调研知识库（路由表）

> **维护原则**：本目录是 `dfs-flow` 的常驻调研底座（基准日期：`2026-12-22`，`2026-12-26` 增量补充 MyGo 调研）。后续会话在做 **UI/UX 设计、多 Agent 协作模型、流式渲染优化或运行时选型** 前，**必须先查下表与 [架构与模块化宪章](../architecture.md)**；仅针对表中未覆盖的新盲区或上游版本重大变更做增量检索，并将结论回填至对应文件，禁止反复重复调研。

## 快速路由表

| 问题域 / 决策场景 | 目标文档 | 核心结论摘要 |
| --- | --- | --- |
| 流式 Markdown 吐字卡顿、未闭合语法闪烁、性能帧率 | [01-single-agent-ux.md](01-single-agent-ux.md) | 借鉴 `Streamdown` / `remend` 思路：未闭合语法容错 + `rAF` 帧合批 + 历史块 `React.memo`/AST 缓存 + 仅流式期轻量过渡；禁用 JS 逐字定时器 |
| 思考块 / 工具调用视觉太吵、折叠状态被流式冲开 | [01-single-agent-ux.md](01-single-agent-ux.md) | 合并为单行可折叠「执行过程」暗流条（结束后默认收起）；正文高对比度排版去重框；折叠态必须与流式数据更新隔离（Zed 踩坑教训） |
| 输入框 `/` 指令补全、`@` 引用、按钮防连点反馈 | [01-single-agent-ux.md](01-single-agent-ux.md) | 极简静默 placeholder；`/` 命令浮层 + `Tab`/`Enter` 补全；`@` 引用支流/文件；所有外部异步动作即时进入 loading + 防重入 |
| 单 Agent 标杆（Codex / Claude Code / Antigravity / Zed）交互对比 | [01-single-agent-ux.md](01-single-agent-ux.md) | 吸收 Fork-to-Worktree、Parent-Surface Primacy、混合模型分工与原生 Diff，补足单线阻塞与跨异构生态短板 |
| 轻量开源运行时、可分叉会话树、热切模型、ACP 长连接 | [02-oss-runtimes-and-guis.md](02-oss-runtimes-and-guis.md) | 借鉴 Pi 的 JSONL 可分叉会话树与极简循环、T3 Code 的性能优先与每线独立 Worktree、Gas City 的 `runtime.Provider` 分层；直接复用 `coder/acp-go-sdk` |
| 为什么不做 ORCA 式 Hook 交接、不做看板打地鼠或 Node-Graph | [03-multi-agent-workbenches.md](03-multi-agent-workbenches.md) | ORCA 侵入式 Hook/Skill 污染注意力；看板/多终端造成 $O(N)$ 打地鼠疲劳；Node-Graph 随规模退化为乱麻 |
| **`dfs-flow` 独特核心模型：形态甲布局、主河道、并行支流、静默 Verifier、L0/L1/L2 分级汇流** | [04-river-flow-model.md](04-river-flow-model.md) | 三栏形态甲（中栏顶部河道地图条 + 主河道活体水牌/汇流卡 + 潜入支流）；非阻塞多 Lane 并行；后台静默验证；L2 同步覆盖阻断问题与长期提效/上游 Issue 建议 |
| **协调者只读隔离、AGY/OpenCode/Codex 能力实测、会话级 MCP 派工、未提交改动 Diff 审阅面板与防复发不变量** | [05-containment-mcp-and-diff-review.md](05-containment-mcp-and-diff-review.md) | 实测 `opencode 1.19.6`/`agy 1.6.1`/`codex-cli 0.179.0`；五层纵深只读防线（超出 Plan 模式）；`127.0.0.1:0` 会话级 HTTP MCP（零落盘、非 ORCA Hook）；Working-Tree-First 审阅面板与三条防复发硬不变量 |
| **Issue #21 全波次（P0–P3）OSS 复用核查、逐条验收/检查点/严格守卫/权威快照/Diff 引用/ConPTY 选型、`CLI #48` 隔离边界与体积审计** | [06-roadmap-oss-reuse-and-modular-contracts.md](06-roadmap-oss-reuse-and-modular-contracts.md) | 仓内既有资产复用清单（`Checkout`/`CommandVerifier`/`WriteCanonicalJSON`/`DiffViewWithMultiSelect`）；批准 `doublestar/v4@v4.10.7`（MIT 0 依赖）用于 A1；登记 `flock`/`charmbracelet/x/conpty` 备选与不引入红线；沉淀 `CLI #48` Job Object 教训与监控清单 |
| **MyGo `v1.0.0-beta.16` 原生 UI 可行性、Windows 实测与 Go 结论（Issue #19，2026-12-26）** | [07-mygo-native-ui-feasibility.md](07-mygo-native-ui-feasibility.md) | **Go（零补丁达标）**：同机 `N=5` 冷启动 `93.83 ms` vs `773.55 ms`、总工作集 `105.90 MB` vs `404.15 MB`、`0` WebView2 / `0` npm（原 18）；Windows IME/OLE/DPI/Diff/Markdown HITL 通过（A=13, UNVERIFIED=0）；建议立项 `ADR-0014` |

## 已调研对象索引（`2026-12-22`）

- **单 Agent 标杆（Tier B）**：Codex App & CLI、Claude Code Desktop、Google Antigravity、Zed Agent Panel、Cursor
- **开源运行时与控制面（Tier A/B）**：`badlogic/pi-mono`（Pi）、`pingdotgg/t3code`（T3 Code）、`gastownhall/gascity`（MIT）、`coder/acp-go-sdk v0.20.0`（仓内 `go.mod`，Tier A）、`opencode 1.19.6 acp --pure`（Tier A 握手实测）、`agy.exe 1.6.1 acp`（Tier A 握手实测）、`codex-cli 0.179.0`（Tier A CLI 实测）、`agentclientprotocol/claude-agent-acp`、`agentclientprotocol/codex-acp`
- **多 Worktree 并行工作台（Tier B）**：ORCA、Vibe Kanban、Superset（Paradev）、Conductor
- **前端流式渲染与 Diff 引用参考（Tier A/B）**：Vercel `Streamdown`（MIT）、`assistant-ui`（MIT）、`@git-diff-view/react@0.1.8`（MIT，内置 `DiffViewWithMultiSelect` 与 Widget 插槽）
- **Issue #21 演进路线 Go OSS 核查（Tier A，`2026-12-22`）**：`github.com/bmatcuk/doublestar/v4@v4.10.7`（MIT，0 传递依赖）、`github.com/gofrs/flock@v0.13.2`（BSD-3-Clause，备选）、`github.com/charmbracelet/x/conpty@v0.2.0`（MIT，条件备选）
- **上游事故与隔离边界（Tier A，`2026-12-22`）**：`ROM4n2/defensive-cli#48`（Win11 自动页文件下 Job Object 1.2 GB 上限未阻断 55–63 GB 逃逸导致蓝屏 `0x3B`）
- **原生桌面 GUI 选型核查（Tier A，`2026-12-26`）**：`egoist/mygo@v1.0.0-beta.16`（MIT，纯 Go 零 CGO / D3D11 / `ui/editor` / `ui/markdown` / `ui.NewTester`）、`yetone/alma` `desktop-native`（MIT，旧版 `v0.7.4` 携带 2.62 MB `mygo.patch` 对标教训）
