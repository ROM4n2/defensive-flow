# 演进路线图与发散点子沉淀（Roadmap & Backlog）

> 基准日期：`2026-12-26` | 维护原则：对话中产生的后续演进思路、暂缓项与体系级建议统一沉淀于此，避免散落遗忘；已确认的架构决策沉淀至 `docs/adr/`，分层与模块化红线沉淀至 [docs/architecture.md](architecture.md)。

## 当前推进（M5）

- **形态甲「河道并行支流与分级汇流」工作台**（见 [ADR 0011](adr/0011-river-flow-parallel-tributaries-and-confluence.md)）：
  - **M5a（已完成，`af79136`）**：后端独立支流存储、非阻塞并行 Worktree、后台静默 Verifier 与 L0/L1/L2 分级汇流、`@` 引用零 Hook 摘要拼接。
  - **M5a-fix（已完成，`f0f7390`）**：`StartTributaryRequest.OnStarted` 启动即推送运行态，统一首轮取消键 `session:<id>:trib:<tribID>`。
  - **M5b（已完成，`67e7184`）**：前端接入 `remend` / `marked` / `sonner`（复用已有 `cmdk`），落地河道地图条、运行中活体水牌、潜入支流视图、L0/L1/L2 汇流卡、合并折叠「执行过程」栏、`/` & `@` 补全、空态派工抽屉与按钮防连点反馈。
  - **M5b 补丁（已完成，`6182676` / `0320e5e`）**：允许脏源仓库创建支流 Worktree、防白屏崩溃；协调者主动派发并行支流 V1（`dfs-branch` JSON 围栏 + 全局 `branch_dispatch_mode: auto | confirm`）。
  - **M5c（已完成，`dirsnapper` 真机验证通过，[ADR 0012](adr/0012-coordinator-containment-ephemeral-mcp-and-working-tree-diff.md) accepted）**：基于 `weather`/`dirsnapper` dogfood 复盘与 `opencode 1.19.6`/`agy 1.6.1`/`codex-cli 0.179.0` 实测，落地能力级只读工具权限护栏（`edit:deny`/`task:deny`/只读 `bash` 白名单）+ ACP 会话续接、基于官方 `modelcontextprotocol/go-sdk@v1.9.1` 的每会话临时 Streamable HTTP MCP 派工（`dispatch_tributary` / `list_tributaries`，附 `ReadOnlyHint`）、Worktree 感知自动刷新、基于 `@git-diff-view/react@0.1.8` 的未提交改动审阅面板（统一/分栏切换 + 单文件安全回滚）及 PR 式 `基准 ⇄ 目标` Diff 对比栏。

## 已完成（M6 / PR #13 · 旧双轨整块退场与架构收敛）

- **M6（已合并至 `main`，`63d92964`，`2026-12-22`）**：收敛为单一河道并行支流工作台架构，整块移除过渡期兼容代码：
  - 后端：`internal/workflow` 瘦身为纯零 I/O 共享值类型与校验（删除 `workbench.go` 硬阶段状态机）；删除 `internal/app/session_dispatch.go`、`service_plan.go`、`draft*`、`dialogue*`、`init.go`、`store.go`、`prompts.go`、`logs*`、`stream*`、`lock*`、`delete_run*`；新增 `fsutil.go` 与 `ListProjects`，保留 `extensions.go`、`hooks.go`（解耦为河道事件）、`detector.go`、`terminal.go`、`internal/verifier`、`internal/evidence` 可选安全带。
  - 桥接与 CLI：`desktop/bridge` 移除遗留线性任务与阻塞派工 RPC；CLI 唯一入口收敛为 `wb <repo|agents|sessions|diff>`（保持 Envelope v1 `--json`）。
  - 前端与护栏：删除 `RunWorkspace.tsx`、`NewRunModal.tsx`、`ReturnModal.tsx`、`PlanContractCard.tsx`、`TestOutputTab.tsx`、`streamCoalesce.ts`；新增 `useProjectInspector.ts` 保持 `App.tsx` 模块化简洁；`RightInspector` 简化为 `graph | diff | files`；`internal/arch_test.go` 新增 M6 退场防回归护栏。

## Issue #21 演进路线波次跟踪（总纲：[ADR 0013](adr/0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md) · [architecture.md](architecture.md) · [research/06](research/06-roadmap-oss-reuse-and-modular-contracts.md)）

- **Wave 0（已完成）**：`FLOW-A0 / PR #13`（`63d92964`）与 `#22`（`41383f5`）、`#23`（`9eeae11`）已合并至 `main`；建立 `docs/architecture.md`、`docs/research/06` 与 `ADR-0013`。
- **Wave 1（P0 · 已完成）**：`FLOW-A1 / #10` 逐条任务验收证据已随 PR `#24`（`ed84861`）与 PR `#25`（`0aec753`）合入 `main`，Issue `#10` 已关闭 — 见 [2026-12-22-flow-a1-acceptance-evidence-design.md](specs/2026-12-22-flow-a1-acceptance-evidence-design.md)。
- **Wave 2A（P1 · 恢复核心与权威快照已完成）**：`FLOW-B1 / #14`（核心检查点恢复、`gofrs/flock`、`v1` 历史样本回归）+ `FLOW-B3 / #17`（权威快照、`state_version` 与生命周期事件归一化）+ 可选 `DFSCLIDetector` 已随 PR `#28`（`426c2ef`）合入 `main`，Issue `#17` 已关闭 — 见 [2026-12-25-wave2a-checkpoint-and-snapshot-design.md](specs/2026-12-25-wave2a-checkpoint-and-snapshot-design.md)。
- **Wave 2B（P1 · 已完成）**：`FLOW-B2 / #18`（严格权限守卫、凭据隔离、撤权与 Reviewer 强制只读，遵循 `CLI #48` 隔离边界）已随 PR `#29`（`3e0bd6c`，0 新增依赖）合入 `main` — 见 [2026-12-25-wave2b-strict-guard-and-readonly-reviewer-design.md](specs/2026-12-25-wave2b-strict-guard-and-readonly-reviewer-design.md)（`#18` 暂留待选真实付费模型 `Prompt` 中途撤权实测）。
- **Wave 2C（P1 · 已完成）**：`FLOW-B1 Phase 2 / #14`（单版本 `schema_version = 1` 跨 Agent 可移植交接信封、只读预览与可撤销绑定确认、Builder -> Reviewer 角色交接及守卫失效恢复闭环）已随 PR `#30`（`a9d0157`，0 新增依赖）与 PR `#32`（`0a02282`，补齐桌面端交接预览入口挂载与 4 条 Round-3 黄牌）合入 `main`，Issue `#14` 与 `#18` 已关闭 — 见 [2026-12-25-flow-b1-phase2-portable-handoff-design.md](specs/2026-12-25-flow-b1-phase2-portable-handoff-design.md)。
- **测试基础设施（已完成）**：PR `#31`（`dd7d69e`，仅测试代码、0 新增依赖）引入 `TestMain` 单模板 Git 仓库、HOME/配置目录隔离与有界并行，`internal/app` 全包测试耗时由 `565s -> 218s`（`-race` 零竞争）。
- **Wave 3（P2 · 前置选型 + 解耦并行）**：
  - **`FLOW-D1 / #19`（已完成并完成 Wails 退场，`2026-12-27`）**：M1–M4 同机 `N=5` 基准、Wails 闭环基线与 Windows 真窗 HITL 实测已全部完成（零补丁 `egoist/mygo@v1.0.0-beta.16` 达标，冷启动 `93.83 ms` vs `773.55 ms`、总工作集 `105.90 MB` vs `404.15 MB`、`0` WebView2 / `0` npm），满足 **Go** 决策门 — 见 [research/07](research/07-mygo-native-ui-feasibility.md) 与 [2026-12-26-flow-d1-mygo-prototype-and-wails-baseline-design.md](specs/2026-12-26-flow-d1-mygo-prototype-and-wails-baseline-design.md)；[ADR 0014](adr/0014-mygo-native-desktop-migration.md) Wave M0–M4 已全部合入 `main` 并整块退场 Wails v3 + React 19（`desktop-native/` 为唯一正式桌面入口，由 `internal/arch_test.go` 守护防回归）。
  - **UI 门控项（已落地）**：`FLOW-C1 / #11` 与 `#26`（Ekko Studio 对标：Agent 就绪状态/能力/配置来源可见化）的桌面 UI 已随 [ADR 0014](adr/0014-mygo-native-desktop-migration.md) 直接落地于 MyGo 原生工作台（Wave M2 与 Wave M3）。
  - **后续演进（已合入）**：[ADR 0015](adr/0015-acp-first-native-agent-shell.md)（PR `#42`、`8ba1adf`）落地 ACP 原生外壳控制与项目级 `codex-acp`；PR `#43`（`7050141`）修复真窗布局、Diff 提交可读性、测试配置隔离与默认零端口 MCP；PR `#44`（`6631384`）落地双插槽语音听写与可搜索收藏模型选择器；PR `#45`（`3f413b1`）修复 Ubuntu CI 锁竞态并关闭 PR `#42` 跟进项；PR `#46`（`0e2fdb3`）落地 Wave 1 日常高频交互打磨（贴底跟随、`@file` 补全、快捷键、侧栏过滤与注意力徽章）；PR `#47`（`4b7321c`）落地可选 `dfs-cli` 联动与 Diff 行内批注队列；PR `#48`（`744dddd`，[ADR 0016](adr/0016-external-cli-contract-and-acl.md)）落地外部 CLI `schema_version: 1` `--json` 窄 ACL、双槽单飞合流与结构化诊断弹窗（上游 `ROM4n2/defensive-cli#143`）。
  - **工作台能力对标（已完成，`2026-12-30`）**：见 [research/08](research/08-workbench-terminal-telemetry-benchmark.md) — PR `#49`（`adae3d7`）已落地 Wave 1B（上下文/遥测 L1 `ui.Popover` 与高水位动作）、Wave 1C（L2 体系建议一键回喂/脱敏草稿）、Wave 2（基于官方 `mygo/plugins/terminal` 的底部可折叠 ConPTY 终端抽屉）、MyGo `v1.0.0-beta.19` 升级与 `.github/dependabot.yml`；PR `#50`（`cb4b0da`）与 PR `#52`（`2ecae23`）已完成首批依赖与 Actions 收口。
  - **独立并行项**（[交接观测与复审规约](specs/2026-12-28-p2-investigations.md)）：`FLOW-C3 / #12`（已在 `adae3d7` 复测通过，结论：**暂缓预热**）、`FLOW-C4 / #15`（本地 `qwen3.5:4b` A/B 实验 v1 已完成，`1/3 vs 1/3` 且成本增加，结论：**不新增默认复审步骤，暂不触发跨引擎复测**）均已完成调研并关单；`FLOW-C2 / #16`（Windows ConPTY 人工接管闭环）已随 PR `#54`（`95d5756`）合入 `main` 并关单；`#27` 维持外部工程实践借鉴索引（非派工）。
  - **Alma 对标 Wave A（已完成，`2026-12-31`）**：见 [research/09](research/09-alma-wave-a-dev-ux-benchmark.md) — PR `#55`（`0df73ab`）零新增依赖落地排队追问队列、剪贴板截图粘贴/文件拖放、Markdown 路径跳转与默认代码块复制、后台 OS 原生通知与任务栏提醒。
  - **Alma 对标 Wave B（P1 · 已完成，`2026-12-31`）**：见 [research/10](research/10-alma-wave-b-p1-workbench-ux.md) — PR `#56`（`874d6f6`）零新增依赖落地轻量 Git 暂存/提交与聚焦刷新、窗口/布局持久化、会话置顶/重命名、聊天内 `Ctrl+F` 搜索、输入历史 `↑/↓` 与 `FLOW-C2` 受控交互终端日常入口。
  - **`dfs-cli v5.5.0` 契约升级（已完成，`2026-12-31`）**：见 [research/11](research/11-dfs-cli-v55-acl-and-config.md) — PR `#57`（`d8a21f7`）落地 `strict_env = true` 跨会话缓存稳定性、窄 ACL `DFSImpactInspectSummary` 与只读 `inspect --toml` 建议展示。
  - **Alma 对标 Wave C + `#27` 工程收敛与域命名/门禁根治（已完成，`2026-12-31`）**：见 [research/12](research/12-alma-wave-c-navigation-telemetry-export.md) — `114d849` 引入 `sahilm/fuzzy@v0.1.3`（MIT）统一模糊检索、L2 脱敏收敛与两档会话 Markdown 导出、逐轮/累计遥测分列、删除确认/右键菜单/`Ctrl+Tab`/导航历史/快捷键速查、队列拖拽重排与安全即发、Diff 暂存分组筛选/全折展、Files 选区引用，并将全仓 `wave_*`/`mN_*`/`_ux` 命名重构为稳定业务域且落地 Rule 10–13 机械门禁。
  - **原生 `/compact` 约束连续性（`#62` · 已完成并关单，`2026-12-31`）**：见 [research/13](research/13-compact-constraint-continuity-benchmark.md) — PR `#63`（`f39ec74` + `5002c98`，0 新增依赖）完成 ACP 原生 `session.compaction` 消费、非驱逐 `DenyWrites`、长驻 ACP 进程生命周期解耦与 4 宿主真机探针；Issue `#62` 已关单。
  - **大文件拆解 + `#62` 压缩 UI 卡片 + Alma 对标 Wave D（已完成，`2026-12-31`）**：见 [research/14](research/14-workbench-git-worktree-search-benchmark.md) — 拆解 `acp.go` / `session_runtime.go` / `tributary_exec.go` / `session.go` 并收紧 Rule 13 棘轮；新增 `#62` 压缩结果卡片与导出块；零新增依赖落地 Git 分支/Stash、Worktree 生命周期安全清理与跨会话全文搜索（`Ctrl+Shift+F`）。
  - **ACP 分叉/挂载 + 外部 MCP 透传 + L2 `gh` 查重 + 安全 `Steer`/暂存/缩放/大纲/AUMID（已完成，`2026-12-31`）**：见 [research/15](research/15-acp-fork-mcp-steer-polish-benchmark.md) — 零新增依赖落地会话分叉（`acp_native` + `summary_fallback`）与 ACP 原生会话挂载、按仓库外部 MCP 临时透传、只读 `gh issue list` 查重、严守 `#27` 边界的队列纠偏、草稿暂存（`Alt+S`）、全局字号缩放（`Ctrl+=/-/0`）、自然日分隔/提问大纲与 Windows AUMID 注册。
  - **Alma 对标打磨波次（PR `#71` / `#72` / `#73` 已合入 `main`，`2027-01-02`）**：见 [research/17](research/17-alma-workbench-quota-btw-panel-polish.md) 与 [ADR-0017](adr/0017-pure-go-mermaid-rendering.md) — 已合入 UI 减法、终端 `bottom`/`right` 停靠位、检查器 `SegmentedBase` 稳定标签、只读零凭据额度胶囊、`<sid>:btw` 只读旁聊、单层轻量产物预览、`wire_markdown.go` 外链白名单门禁、全工作台 `.AutoFocus()`/键盘闭环及纯 Go `xmengnet/go-mermaid@v0.2.0` 原生矢量图渲染（失败回退源码）。
  - **薄 Harness 与设置/Agent 接入去极客化（已完成 · PR `#74`，`5076ab7`，`2027-01-02`）**：见 [research/18](research/18-thin-harness-plugins-and-settings-ux.md) — 锁定「厚底盘 + 薄编排 + 窄插槽」（不引入 JS 插件宿主与开关墙）；已完成 **P0**（设置弹窗拆 3 Tab 全人话改写 + 修死链控件/串台刷新/`TokenizeArgs`/API Key 掩码/`Protocol`↔`Driver` 校验）与 **P1**（Agents 页单默认选择器、归并 ACP/CLI、去掉假黄警与 4 项恒“未知”、一行粘贴命令添加、删除回退与 `LifecycleHook` 接线）。
  - **跨 Agent 交接与中断续跑语义完整性（`#70` · 本地验证完成待审，`2027-01-02`）**：见 [research/19](research/19-handoff-and-recovery-semantic-integrity.md) — 保持 `schema_version = 1` 修复 5 处实证缺口（保留 `trib.Brief`、双边界透传规约上下文、策略/撤权/暂停即时失效人工审批、阻断未核对 `running` 检查点与 `SessionBusy` 重复派发），补齐确定性端到端与 4 组中断续跑 vs 重跑对比回归。
  - **工作台对标深化五项（Wave 1 · 已完成 · PR `#76`，`2047309`，`2027-01-02`）**：CI Run `53278749524` 全绿、Windows 桌面重建与 `--self-test` 通过（零新增依赖、零 `schema_version` 变更）；涵盖 ① 跨会话后台注意力与待审批队列（`Ctrl+Shift+A` 一键跳转）；② PR 级审阅增强（Diff `已审阅` 进度与补丁变更自动失效、Hunk 级暂存/取消暂存/回滚、`file:line` 精准跳行）；③ 输入框长粘贴自动折叠与向后兼容会话归档（`Archived`）；④ 支流历史提交安全分叉（`StartTributaryRequest.BaseSHA`）与提交对比；⑤ 只读 `gh pr view` PR & CI 状态胶囊与脱敏 PR 草稿复制。
  - **OpenAI / Anthropic Harness 工程实践加固（Wave 2 · 推进中，`2027-01-02`）**：见 [research/20](research/20-openai-anthropic-harness-practices.md) — 基于 2024–2027 一手源与仓内实证审计推进 6 条零新增依赖轨道（并核销 `gh issue #27` StopReason 旧线索与 `research/18` 漂移项）：① Claude/Codex JSONL 假绿修复；② 支流守卫前置失败回滚与 `sendTributaryCompactTurn` `SessionBusy` 检查；③ 有界输出、UTF-8 Head+Tail 截断、4MB JSONL 防锁死与 `diag` 脱敏（保留 `filterProfileEnv` 兼容 API Key profile）；④ `DeadlineExceeded` vs `Canceled` 分类、ACP 32 KiB stderr 尾缓冲与静默吞错诊断；⑤ `coordinator_mcp` 工具契约与 `@trib` 脱敏/`[TRUST_BOUNDARY=tributary_summary]`；⑥ 权限审批防疲劳、`allow_always` 警示与禁用 `Ctrl+Shift+Y` 静默提权。
- **Wave 4（P3 · 条件触发，暂不立项）**：`FLOW-D2 / #20`（Windows 主机 + Android 伴侣只读/审批；D1 不是 D2 的硬依赖，且 `#20` 不纳入 `#19` 迁移范围）。

## 后续演进项（Backlog / Emergent Ideas）

1. **会话上下文与遥测状态条**：*已落地（PR `#49`，`adae3d7`）*，展示上下文窗口占用比例、最近耗时、轮次、协议层 Token 明细与高水位快捷动作（`ui.Popover`）。
2. **形态甲左栏「插件（Plugins）」生态落地**：基于 ADR-0009 声明式扩展注册表，逐步支持自定义面板、命令、生命周期钩子与仓库技术栈探测器；待出现真实外部插件需求后再评估进程外插件宿主。
3. **L2 体系进化闭环一键化**：*已落地（PR `#49` + 只读查重增强）*，支持「回喂主河道处理」、「复制脱敏 Issue 草稿」与只读 `gh issue list` 查重弹窗（零自动外写）。
4. **路线 C 多会话 / 多支流并列分屏 ADE 视图**：暂缓递归分屏树（见 [research/08](research/08-workbench-terminal-telemetry-benchmark.md)）；若日后真机高频出现双河道对照需求，再评估受控 2 栏双泳道模式。
5. **自主协调者派工（MCP / Tool 插槽）**：*已提升至 M5c（见 [ADR 0012](adr/0012-coordinator-containment-ephemeral-mcp-and-working-tree-diff.md)）*，经 ACP `NewSessionRequest.McpServers` 注入每会话临时 loopback HTTP MCP，CLI 继续保留 ```` ```dfs-branch ```` 兜底。
6. **按需强化的可选后台安全带**：仅在真机观察到 Agent 脱离沙箱或 Worktree 越界时，启用严格 commit SHA 验收、不可变证据链与路径越界拦截。
7. **可插拔内置 PTY 终端插件**：*已落地（PR `#49`，`adae3d7`）*，复用官方 `mygo/plugins/terminal` 实现中栏底部可折叠 ConPTY 终端抽屉（`Ctrl+\``、选区引用回喂与路径跳项目文件），并保留外部终端兜底。
8. **Diff 行级评论回喂主河道 / 支流**：*已落地（PR `#47`，`4b7321c`）*，支持 Diff 行内批注队列并回喂对应会话上下文。
9. **协调者按需只读 Worktree 沙箱选项**：在高敏仓库场景下允许将协调者会话挂载至分离/只读 Worktree，默认仍保留读取主工作区以感知未提交改动。
10. **外部近期会话自动发现与一键接力（L2）**：*已落地*，针对当前打开的仓库只读扫描本机 Codex（`~/.codex/sessions`）、Claude Code（`~/.claude/projects`）与 CodeBuddy（`~/.codebuddy/projects`）近期落盘的 `.jsonl` 会话（绝不修改外部存储与全局配置），在项目页展示「本仓库近期外部会话」并支持一键经 `AttachRemoteACPSession` 挂载到主河道继续。
11. **外部运行中 Agent 进程雷达（L3 · 条件触发）**：仅在真机高频出现“外部终端跑一半需切回 GUI 观测状态并按 SessionID 接力”需求后再立项；复用 `golang.org/x/sys/windows` 进程内枚举（`CreateToolhelp32Snapshot` + `NtQueryInformationProcess`）与只读本地状态接口，不改外部全局配置、不抢 Magpie 代理网关职责。

## 上游工具链跟踪（`ROM4n2/defensive-cli`）

- `#39`：已随 Go 单线版 `v5.0.1` / `v5.1.0-dev` 合入关单（前端/纯文档变更跳过无关后端测试与智能选测）
- `#40`：`hygiene [BLOAT]` 支持按扩展名/glob 放宽行数上限并提前提示（[issue #40](https://github.com/ROM4n2/defensive-cli/issues/40)）
- `#41`：已随 Go 单线版 `v5.0.1` 合入关单（减少长任务心跳噪声，保留失败锚点与脱敏日志）
- `#48`：Win11 自动页文件下 Job Object 1.2 GB 上限未阻断逃逸实证（[issue #48](https://github.com/ROM4n2/defensive-cli/issues/48)，Wave 2B 严格模式隔离边界依据）
- `#59`：`run` 失败输出仅保留末 40 行，截掉 Go 超时栈头部（[issue #59](https://github.com/ROM4n2/defensive-cli/issues/59)）
- `#122`：`run` 长任务心跳噪声与测试 `ok` 后收尾卡顿反馈（[issue #122](https://github.com/ROM4n2/defensive-cli/issues/122)）
