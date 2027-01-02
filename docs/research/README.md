# 多 Agent UI/UX 与架构调研知识库（路由表）

> **维护原则**：本目录是 `dfs-flow` 的常驻调研底座（最新整理基准日期：`2027-01-02`）。后续会话在做 **UI/UX 设计、多 Agent 协作模型、流式渲染优化、工作台原生能力或运行时选型** 前，**必须先查下表与 [架构与模块化宪章](../architecture.md)**；仅针对未覆盖的新盲区或上游重大版本变更做增量调研，并将结论回填至对应文档，禁止重复推导。

## 快速路由（按问题域分组）

### 1. 流式渲染与单 Agent 交互

| 问题域 / 决策场景 | 目标文档 | 核心结论摘要 |
| --- | --- | --- |
| 流式 Markdown 吐字卡顿、未闭合语法闪烁、性能帧率 | [01-single-agent-ux.md](01-single-agent-ux.md) | 未闭合语法容错 + `rAF` 帧合批 + 历史块 AST 缓存 + 仅流式期轻量过渡；禁用 JS 逐字定时器 |
| 思考块 / 工具调用视觉太吵、折叠状态被流式冲开 | [01-single-agent-ux.md](01-single-agent-ux.md) | 合并为单行可折叠「执行过程」暗流条（结束后默认收起）；折叠态与流式 delta 更新隔离 |
| 输入框 `/` 指令补全、`@` 引用、按钮防连点反馈 | [01-single-agent-ux.md](01-single-agent-ux.md) | 极简 placeholder；`/` 浮层 + `Tab`/`Enter` 补全；`@` 引用支流/文件；异步动作即时 loading + 防重入 |
| 单 Agent 标杆（Codex / Claude Code / Antigravity / Zed）交互对比 | [01-single-agent-ux.md](01-single-agent-ux.md) | 吸收 Fork-to-Worktree、Parent-Surface Primacy、混合模型分工与原生 Diff，补足单线阻塞与跨异构短板 |

### 2. 多 Agent 河道模型、运行时与安全隔离

| 问题域 / 决策场景 | 目标文档 | 核心结论摘要 |
| --- | --- | --- |
| 轻量开源运行时、可分叉会话树、热切模型、ACP 长连接 | [02-oss-runtimes-and-guis.md](02-oss-runtimes-and-guis.md) | 借鉴 Pi 可分叉会话树、T3 Code 每线独立 Worktree、Gas City `runtime.Provider`；直接复用 `coder/acp-go-sdk` |
| 为什么不做 ORCA 式 Hook 交接、看板打地鼠或 Node-Graph | [03-multi-agent-workbenches.md](03-multi-agent-workbenches.md) | 侵入式 Hook/Skill 污染注意力；看板/多终端造成 $O(N)$ 打地鼠疲劳；Node-Graph 随规模退化 |
| 核心模型：形态甲布局、主河道、并行支流、静默 Verifier、L0/L1/L2 分级汇流 | [04-river-flow-model.md](04-river-flow-model.md) | 三栏形态甲 + 河道地图条 + 潜入支流；非阻塞并行；后台静默验证；L2 同步上浮阻断与长期改进建议 |
| 协调者只读隔离、AGY/OpenCode/Codex 能力实测、会话级 MCP 派工、Diff 审阅面板 | [05-containment-mcp-and-diff-review.md](05-containment-mcp-and-diff-review.md) | 实测 `opencode`/`agy`/`codex-cli`；五层纵深只读防线；`127.0.0.1:0` 会话级 HTTP MCP；Working-Tree-First Diff |
| `dsh`/`Pi` 薄 Harness、插件化边界、Alma 扩展取舍与设置去极客化（2027-01-02） | [18-thin-harness-plugins-and-settings-ux.md](18-thin-harness-plugins-and-settings-ux.md) | **厚底盘 + 薄编排 + 窄插槽**：拒 JS 宿主与 26 开关墙；核查 `dsh` PM-0001/0002/0004 与 `LifecycleHook` 空转；沉淀设置 3 Tab 去极客化与 Agents 一行粘贴接入 P0/P1 蓝图 |

### 3. 原生桌面底座与高频工作台能力

| 问题域 / 决策场景 | 目标文档 | 核心结论摘要 |
| --- | --- | --- |
| MyGo `v1.0.0-beta.16` 原生 UI 可行性、Windows 实测与 Go 结论（Issue #19） | [07-mygo-native-ui-feasibility.md](07-mygo-native-ui-feasibility.md) | **Go（零补丁达标）**：冷启动 `93.83 ms` vs `773.55 ms`、总工作集 `105.90 MB` vs `404.15 MB`、`0` WebView2 / `0` npm；Windows IME/OLE/DPI/Diff/Markdown HITL 通过，已立项 [ADR-0014](../adr/0014-mygo-native-desktop-migration.md) 并完成退场 Wails |
| 内置 PTY 终端、上下文/遥测状态条、L2 进化闭环、多会话分屏 ADE 对标（2026-12-30） | [08-workbench-terminal-telemetry-benchmark.md](08-workbench-terminal-telemetry-benchmark.md) | **Wave 1** 升级 L0/L1 `ui.Popover` 遥测条与 L2 建议一键回喂/脱敏草稿；**Wave 2** 复用官方 `mygo/plugins/terminal`（ConPTY + `libghostty-vt` 随包打包）做底部抽屉；暂缓 Alma 式递归分屏树 |
| Alma 对标 Wave A：排队追问、截图粘贴/拖放、Markdown 路径跳转/代码块复制、后台原生通知（2026-12-31） | [09-alma-wave-a-dev-ux-benchmark.md](09-alma-wave-a-dev-ux-benchmark.md) | **0 新增依赖**：复用 `mygo@v1.0.0-beta.19` 与 `acp-go-sdk@v0.20.0`；吸收 `400ms` SHA-256 粘贴去重、出错暂停/编辑回填队列、基线与聚焦抑制通知 |
| Alma 对标 Wave B（P1）：轻量 Git 交付/聚焦刷新、布局记忆/置顶重命名/`Ctrl+F`/输入历史、`FLOW-C2` 入口（2026-12-31） | [10-alma-wave-b-p1-workbench-ux.md](10-alma-wave-b-p1-workbench-ux.md) | **0 新增依赖**：复用 `workspace.GitManager`、`Window.OnFocus`（2s 冷却）与 `WorkbenchSettings`；暂不引入 `fsnotify` 防 Windows 句柄锁 |
| Alma 对标 Wave C + `#27` 工程收敛与域命名/门禁根治（2026-12-31） | [12-alma-wave-c-navigation-telemetry-export.md](12-alma-wave-c-navigation-telemetry-export.md) | 全面复用 MyGo `ContextMenu`/`PopoverMenuButton`/`Drag`/`OnFileDrop`/`ShortcutText`；`desktop-native` 引入 `sahilm/fuzzy@v0.1.3`（MIT）；落地 Rule 10–13 机械门禁并消除 `wave_*`/`mN_*`/`_ux` 命名 |
| Alma 对标 Wave D：Git 分支/Stash、Worktree 清理、跨会话搜索与压缩卡片（2026-12-31） | [14-workbench-git-worktree-search-benchmark.md](14-workbench-git-worktree-search-benchmark.md) | **0 新增依赖**：拒绝 `go-git`/`bleve`；借鉴 Alma 分支 find-or-create、Worktree 结构化拒绝码、可取消异步检索与内联压缩状态卡片 |
| ACP 分叉/挂载、外部 MCP 透传与 Steer/暂存/缩放/大纲/AUMID 打磨（2026-12-31） | [15-acp-fork-mcp-steer-polish-benchmark.md](15-acp-fork-mcp-steer-polish-benchmark.md) | **0 新增依赖**：复用 `acp-go-sdk` `ListSessions`/`UnstableForkSession` 与基线 `stdio` MCP 透传、只读 `gh` 查重、`#27` 安全 `Steer`、草稿暂存、`TextScale` 缩放、自然日分隔/大纲及 Windows AUMID |
| L2 外部近期会话发现与接力：同行实现与依赖调研（2027-01-01） | [16-external-session-discovery-benchmark.md](16-external-session-discovery-benchmark.md) | **0 新增依赖**：对标 `yetone/alma` 拒绝 `llmkit`/`tail-claude`/`modernc.org/sqlite`；规避 64KB 超长行中断、Windows `\\?\` 前缀、Claude `sessions-index.json` 失步与 ACP `session/load` 静默回退 |
| 对标 Alma：UI 减法、终端停靠位、额度胶囊、BTW 只读旁聊与轻量产物预览（2027-01-02） | [17-alma-workbench-quota-btw-panel-polish.md](17-alma-workbench-quota-btw-panel-polish.md) | MyGo `terminal.View` 重挂保活 ConPTY/VT；`SegmentedBase` 折行防 320px 重叠；Codex 尾扫避 64KB/空窗口、`agy usage` 5.73s 写盘副作用须开关控制；BTW `<sid>:btw` 严守只读；`OnLink` 前置白名单拦截 `ui.SafeToOpen`；Mermaid 已由 [ADR-0017](../adr/0017-pure-go-mermaid-rendering.md) 准入 `xmengnet/go-mermaid` |

### 4. 工程演进路线与 OSS 复用核查

| 问题域 / 决策场景 | 目标文档 | 核心结论摘要 |
| --- | --- | --- |
| Issue #21 全波次（P0–P3）OSS 复用、验收/检查点/守卫/快照/ConPTY 选型与 `CLI #48` 边界 | [06-roadmap-oss-reuse-and-modular-contracts.md](06-roadmap-oss-reuse-and-modular-contracts.md) | 仓内资产复用清单；`doublestar/v4`、`gofrs/flock` 准入与不引入红线；沉淀 `CLI #48` Win11 Job Object 逃逸教训 |
| Windows 人工接管交互终端后继续原进程（`FLOW-C2 / #16`，2026-12-31） | [2026-12-31-flow-c2-windows-interactive-terminal.md](../specs/2026-12-31-flow-c2-windows-interactive-terminal.md) | 借鉴 Crush v1.0.0 输入归属互斥概念（禁复制 FSL 源码）；L1 `x/conpty@v0.2.0` + `CREATE_SUSPENDED` + Job Object + `PauseIdle`，L2 环形缓冲与非杀进程 `attachConn`，L3/L4 复用 `mygo/plugins/terminal` `Options.Conn` |
| `dfs-cli v5.5.0` 跨会话 `strict_env`、CI `v4.2.1` 兼容性与窄 ACL 升级（2026-12-31） | [11-dfs-cli-v55-acl-and-config.md](11-dfs-cli-v55-acl-and-config.md) | `v4.2.1` 忽略未知子表无需改 CI；`strict_env = true` 在 Windows 覆盖全部测试必需键并消除 `agent_harness` 缓存失效；保留多模块 Go 自动影响图；扩展 `DFSImpactInspectSummary` 与只读 `AdvisoryProposal` |
| 原生上下文压缩后约束连续性与 ACP 协议支持（`#62`，2026-12-31） | [13-compact-constraint-continuity-benchmark.md](13-compact-constraint-continuity-benchmark.md) | **0 新增依赖**：复用 `acp-go-sdk@v0.20.0` 原生 `session.compaction` / `compaction_update`；借鉴 `alma`（`EndCompaction` / 区分 `cancelled` 与 `failed`）、`opencode`（防角色失权与摘要期写暴露）、`codex-acp` / `claude-agent-acp` / `pydantic-ai #16804` 边界收尾 |
| 跨 Agent 交接与中断续跑任务语义完整性（`#70`，2027-01-02） | [19-handoff-and-recovery-semantic-integrity.md](19-handoff-and-recovery-semantic-integrity.md) | 保持 `schema_version = 1`；修 5 处缺口（保留 `trib.Brief`、双边界透传规约上下文、策略/撤权/暂停即时失效人工审批、拦未核对 `running` 与 `SessionBusy` 重复派发）并附 4 组续跑 vs 重跑实测 |
| OpenAI 与 Anthropic 官方 Harness 工程实践综合及 Wave 2 落点（2027-01-02） | [20-openai-anthropic-harness-practices.md](20-openai-anthropic-harness-practices.md) | 汇总 2024–2027 一手源并做务实 OSS 复用评估（无零依赖教条）；划清 Wave 2 六条采纳轨道、已覆盖项（含 `gh issue #27` StopReason 已修与 `research/18` 漂移核销）与延后/拒绝矩阵 |

## 延伸索引（架构决策与规格）

- **架构分层与扩展插槽（SSOT）**：[docs/architecture.md](../architecture.md)
- **近期关键 ADR**：[ADR-0014 MyGo 原生桌面迁移](../adr/0014-mygo-native-desktop-migration.md)、[ADR-0015 ACP 优先原生 Agent 外壳](../adr/0015-acp-first-native-agent-shell.md)、[ADR-0016 外部 CLI 契约与窄 ACL](../adr/0016-external-cli-contract-and-acl.md)
- **演进路线图**：[docs/roadmap.md](../roadmap.md)

## 已调研对象索引

- **单 Agent 标杆（Tier B）**：Codex App & CLI、Claude Code Desktop、Google Antigravity、Zed Agent Panel、Cursor
- **开源运行时与控制面（Tier A/B）**：`deepseek-ai/deepseek-harness`（`dsh`，Cordis 微内核，MIT）、`earendil-works/pi`（原 `badlogic/pi-mono`，MIT）、`anomalyco/opencode`（原 `sst/opencode`，MIT）、`charmbracelet/crush`（**FSL-1.1-MIT，禁拷贝源码**）、`aaif-goose/goose`（原 `block/goose`，Apache-2.0）、`pingdotgg/t3code`（T3 Code，MIT）、`gastownhall/gascity`（MIT）、`coder/acp-go-sdk v0.20.0`（仓内 `go.mod`，Tier A）、`opencode 1.19.6 acp --pure`、`agy.exe 1.6.1 acp`、`codex-cli 0.179.0`、`agentclientprotocol/claude-agent-acp`、`agentclientprotocol/codex-acp`
- **多 Worktree 并行工作台（Tier B）**：ORCA、Vibe Kanban、Superset（Paradev）、Conductor
- **前端/流式渲染参考（Tier A/B）**：Vercel `Streamdown`（MIT）、`assistant-ui`（MIT）、`@git-diff-view/react@0.1.8`（MIT，Wails 期参考已退场）
- **Issue #21 演进路线 Go OSS 核查（Tier A，`2026-12-22`）**：`github.com/bmatcuk/doublestar/v4@v4.10.7`（MIT）、`github.com/gofrs/flock@v0.13.2`（BSD-3-Clause）、`github.com/charmbracelet/x/conpty@v0.2.0`（MIT，备选；MyGo `plugins/terminal` 已优先覆盖）
- **上游事故与隔离边界（Tier A，`2026-12-22`）**：`ROM4n2/defensive-cli#48`（Win11 自动页文件下 Job Object 1.2 GB 上限未阻断逃逸）
- **原生桌面 GUI 与工作台组件（Tier A，`2026-12-26`–`2026-12-31`）**：`egoist/mygo@v1.0.0-beta.16`→`v1.0.0-beta.19`（MIT，纯 Go 零 CGO、`ui.Popover`、`ui.SplitVertical`、`plugins/terminal` + `libghostty-vt`）、`github.com/sahilm/fuzzy@v0.1.3`（MIT，零运行期传递依赖，统一模糊检索）、`yetone/alma` `desktop-native/`（MIT，`mygo v0.7.4` + 2.62 MB patch、`artifacts_term.go`、`chatview_split.go`、`bd_dock.go`、`ex_thread_export.go`、`composer_queue.go`）
