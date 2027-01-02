# 18 · Thin Harness、`dsh` / `Pi` 插件化边界、`Alma` 取舍与设置去极客化蓝图

> 基准日期：`2027-01-02` | 证据等级：Tier A（一手开源仓库源码/Post-mortem 与本仓源码逐行审计） | 前置真源：[docs/DECISIONS.md](../DECISIONS.md)、[docs/architecture.md](../architecture.md)、[02-oss-runtimes-and-guis.md](02-oss-runtimes-and-guis.md)、[17-alma-workbench-quota-btw-panel-polish.md](17-alma-workbench-quota-btw-panel-polish.md)

## 0. 核心结论

- **`dfs-flow` 的目标形态**：**「厚底盘（隔离/审批/进程/验收/脱敏）+ 薄编排（对话式主河道 + 零 Hook 污染）+ 窄插槽（编译期强类型接口，外部 Agent 走 ACP 进程外协议隔离）」**。
- **不做两件错事**：不抄 `dsh` 的“进程内万物皆插件”微内核，不抄 `yetone/alma` 的 JS 插件双栈宿主与 26/27 个“只藏按钮不关后台”开关墙。
- **眼下最高 ROI 的动作**：先把 `dfs-flow` 当前过度极客化、混入死链假控件与真实校验漏洞的「设置弹窗」与「Agents 管理页」做彻底的零配置分层减法（详见 §4）。

---

## 1. `dsh`、`Pi` 与 “Thin Harness” 业界潮流

### 1.1 `dsh` 同名项目区分

| 仓库 | 语言 / 许可 | Stars / 最近推送 | 定位与区分 |
| --- | --- | --- | --- |
| [`deepseek-ai/deepseek-harness`](https://github.com/deepseek-ai/deepseek-harness) | TS / MIT | ~304k / `2027-01-01` | **主目标 `dsh`**：DeepSeek 官方开源 Harness，基于 [Cordis](https://github.com/cordiverse/cordis)（arXiv:2608.25512）微内核，无特权内核，连模型适配器、工具注册表、会话日志与 Agent 循环均由 `profile + bundle + cordis.patch.yml` 组装；官方 `SAFETY.md` 声明未做安全审计、不可作唯一安全边界 |
| [`deepseek-ai/dsh-superagent-prototype`](https://github.com/deepseek-ai/dsh-superagent-prototype) | TS / MIT | ~26k / `2026-11-03` | 官方研究原型（非生产产品），以 `dsh` bundle 监听 GitHub/飞书并低打扰派单 |
| `anywhere-labs/dsh-desktop` / `dataelement/dsh-desktop` / `ccch1mneyyy/dsh-Go` / `dsh-TUI` | TS / Dart | 10k–89k | DSH 外围桌面壳、手机端与 TUI 插件（非独立 Harness） |
| `gokul6350/dsh-shell`（及 Unix 分布式 `dsh`） | HTML / C | 低 | **无关同名**：早于 DSH 的自然语言终端 "Deep Shell" 与传统分布式 shell |

`dsh` 关键契约：服务挂在 `ctx.<key>`（`inject` 声明拓扑、`ctx.effect()`/`ctx.on()` 可逆卸载），事件显式区分 `emit` / `waterfall` / `parallel` / `serial` / `bail` 五种派发语义。

### 1.2 `Pi` 最新架构（已迁仓 [`earendil-works/pi`](https://github.com/earendil-works/pi)）

原 `badlogic/pi-mono` 已重定向至 `earendil-works/pi`（MIT，~131k★）：
- **Monorepo 分层**：保留 `pi-ai`、`pi-agent-core`、`pi-tui`、`pi-coding-agent`（append-only JSONL 树状会话，含 `read`/`write`/`edit`/`bash`/`powershell`/`find`/`grep`/`ls` 及突变队列/输出截断），新增 `chord`、`durable`、`codemode`、`mcp`、`schema`、`telemetry`、`env`、`evals`。
- **四级扩展粒度**：
  1. `Extensions`（进程内 TS，经 `jiti` 免编译加载 + `/reload` 热重载，`pi.on()` 订阅生命周期与工具改参/门禁，`pi.registerTool()` 动态增删，`ctx.ui.custom()` 自定义 UI）；
  2. `Skills`（`SKILL.md` 启动仅注入 `name`/`description`/路径，命中再读全文）；
  3. `Prompt Templates & Themes`（Markdown 模板 + OKHSL JSON Schema 主题）；
  4. `Packages`（`package.json` `"pi"` 字段打包分发；通过 `project_trust` 决定是否信任项目级扩展，但明文提示 `AGENTS.md`/`CLAUDE.md` 与 `sessionDir` 初次探测不受拦截）。
- **安全边界外置**：明文**不内置 OS 级沙箱**，需隔离时外层套 Gondolin micro-VM / Docker / OpenShell。

### 1.3 “Thin Harness” 收敛规律

| 项目 | 变薄（交给模型） | 加厚锁死（工程底盘） |
| --- | --- | --- |
| [`anthropics/claude-code`](https://github.com/anthropics/claude-code)（闭源） | 精简硬编排，通用工具 + `CLAUDE.md` / Skill / MCP 渐进加载 | 权限审批、Hooks、隔离 subagent 上下文与验证反馈环 |
| [`openai/codex`](https://github.com/openai/codex)（Apache-2.0） | 极简主循环与模型自主推理 | **极厚 OS 沙箱层**：`codex-rs` 专设 `linux/mxc/windows-sandbox`、`execpolicy`、`network-policy-types`、`exec-server` |
| [`anomalyco/opencode`](https://github.com/anomalyco/opencode)（MIT，原 `sst/opencode`） | 模型无关薄交互循环 + `packages/plugin` | 独立 `process-daemon`、`protocol`、`schema`、C/S 分离与多端同步 |
| [`charmbracelet/crush`](https://github.com/charmbracelet/crush)（**FSL-1.1-MIT，禁拷贝源码**） | 轻量 TUI 与直接代码循环 | `internal/{permission,redact,lsp,acp,filetracker,session,workspace,lock}` |
| [`aaif-goose/goose`](https://github.com/aaif-goose/goose)（Apache-2.0，原 `block/goose`） | 轻核心循环 + YAML Recipes | 单二进制、`goose-mcp` 与类型化 `goose-acp-*` 协议层 |
| Sourcegraph Amp（托管） | "Thin harness, fat skills" + `AGENTS.md` | `Orbs` 云端隔离沙箱、持久 Thread、多端审批与测试传感器反馈 |

**一句话收敛**：
- **越薄越好**：硬编码多阶段状态机、企图教模型写代码的巨型系统提示、脆弱正则启发式与静态工具堆砌。
- **必须加厚锁死**：OS/Worktree 隔离、权限与审批状态机（Fail-Closed、不可复活）、可信 Diff 与干净检出验证（`ExecutorExited != AcceptancePassed`）、受控子进程树回收、脱敏与未知 `schema_version` 拒绝。

---

## 2. “一切功能皆插件”的冷静辩证与 `dfs-flow` 核/外边界

### 2.1 一手实证的 6 大陷阱

1. **静默装配故障**：`dsh` **PM-0001** 中 `export default apply` 导致 Cordis Loader 丢弃 `inject`（178 单测 + 100% 覆盖率全绿却首调即崩）；**PM-0002** 中 `disabled: !!js ...` 未求值成 truthy，静默禁掉全部读写工具，快照测试甚至把 `UNKNOWN_TOOL` 当基线放绿。
2. **启动与上下文延迟**：多进程插件/MCP 冷启动叠加大量工具 Schema，拖慢首字延迟并污染上下文。
3. **跨插件冲突与调试黑盒**：共享可变上下文 + `waterfall` 隐式顺序，升级易破坏第三方扩展。
4. **类型安全与 UI 一致性崩塌**：动态脚本与任意 UI 注入破坏纯 Go 强类型与 MyGo 视觉/线程约束（`ui.Current().Post`、`<= 350` 行预算）。
5. **安全边界无法外包给插件**：Cordis 同上下文无能力隔离（PM-0002 原文确认运行时权限预设约束不住进程内文件系统栈）；`dsh` 自写插件与 Pi 进程内 `jiti` 插件均放大供应链与递归提示词注入面。
6. **平台差异错判**：`dsh` **PM-0004** 将 ripgrep `exit 1` 误判为 `landlock-run:` 沙箱故障。

### 2.2 `dfs-flow` 核 / 外分层清单

| 维度 | 薄内核（不可让渡，编译期硬编码 + 机械门禁） | 窄插槽（编译期类型安全 / 进程外协议隔离） |
| --- | --- | --- |
| 分层与构建 | 五层单向 DAG、L0 纯值与 `ApplyStateDelta`、MyGo `desktop-native/` 隔离、Rules 10–13 域命名与大文件棘轮 | `app.WorkbenchExtensionRegistry`（后续按域拆分清单，不再全堆进 `coreWorkbenchManifest()`） |
| 进程与通道 | `internal/proc` 唯一 `os/exec` 出口与 `context.WithoutCancel` 树回收、ACP 优先长会话/CLI 候补、未知 `schema_version` Fail-Closed | `executor.ProfileRegistry`（外部 Agent 经 ACP/CLI 进程外隔离，含 `LoadExtraProfiles`） |
| 隔离与验收 | 支流 Git Worktree 隔离、**绝不自动合并**、**绝不改外部 Agent 全局配置**、交互式审批 + 脏区检测 + Working-Tree Diff、SHA 绑定验收、单一脱敏真源 | `verifier.CriterionChecker`（`command`/`artifact`/只读 `formal_proof`）、`app.RepoDetector` |
| 观测与外设 | 权威状态投影、L0→L1→L2 渐进披露、零 Hook/Skill 污染主河道模型上下文 | `app.LifecycleHook`（**现状空转**：`emitHook` 当前生产代码 0 调用点，须补活或清理）、`app.TerminalPort` / `InteractiveTerminalPlugin` |

**未来外部扩展演进优先级**：① 纯声明式 JSON（扩展 `LoadExtraProfiles` / 面板与命令清单）→ ② 受控外部进程（唯一经 `internal/proc` + `LifecycleHook` 只读 payload 或现有 MCP 端点）→ ③ **永不**在内核内嵌 JS/脚本引擎。

---

## 3. `yetone/alma` 扩展架构与设置取舍对照

### 3.1 扩展面与膨胀代价

- **6 类扩展面**：JS 插件宿主（`server-go/internal/plugins/manifest.go` + Node `nodebridge`）、Agent Plugins 1.0（纯扫描 `~/.agents/plugins/<name>/{plugin.json,skills/,mcp.json}`）、Skills（`skills/turn.go` 会拼入 `<available_skills>` 污染模型上下文）、MCP（含 OAuth/资源订阅）、Hooks（仍桥接 Node `hooksManager`）、Channels（群聊接入，超出研发工作台边界）。
- **JS 插件宿主影子补丁代价**：为免启动拉起 Node 子进程，被迫维护 `g23_pluginhost.go`（`IdleBoot`）→ `idle.go` → `live.go`（目录指纹休眠）→ `g252_parkplugins.go` → `g470_pluginstatewhy.go` 共 4 层影子状态机。
- **`features_shown.go` 开关墙**：桌面端 `HEAD` **26 项**（Sidebar 7 + More 7 + Chat 7 + Side panel 5），加 iOS 独有 `ship` 跨端共 **27 个 ID**（注释直引 `X: @Ecc1esia_: 功能太多了`）。本质是**只藏按钮不关后台**（快捷键/⌘K 仍可打开），逻辑散落 21 个文件且跨三端重复维护永不能改的 ID 枚举。
- **设置页膨胀**：`settingsTabs` 膨胀至 **36 个 tab / ~100 个 `settings_*.go`**，被迫把 22 项低频 tab 折进默认收起的 `More`。

### 3.2 对 `dfs-flow` 的明确取舍

- **该学（4 条）**：
  1. `fr_quicksetup.go`：**零配置探测 → 一键连通 → 探活失败回滚**（Alma 注释实证：仅提示跳 `Settings > Providers` 时，约一半新装用户从未发出首条消息）；
  2. `hds_onboard.go` / `postmortem 865`：用户明确点击前**零自动下载**，失败文案说人话并折叠原始日志；
  3. `agentplugins.go`：纯文件扫描开放目录约定，零脚本运行时；
  4. `g442_discover.go`：ACP 能力探测设硬界（5s 总超时 / 最多 32 模型 / 保留 64KB stderr 尾诊断）。
- **坚决不抄（4 条）**：JS 插件宿主与 4 层影子休眠状态机、`features_shown.go` 26/27 个开关墙、36 tab 设置大杂烩/插件市场、`skills/turn.go` 自动注入上下文与改写外部 `hooks.json`。

---

## 4. `dfs-flow` 设置与 Agent 配置去极客化审计及 P0/P1 改造蓝图

### 4.1 源码审计诊断与顺带发现的真实缺陷

1. **入口与瀑布流**：
   - `desktop-native/internal/views/sidebar.go:135-145`：`"Agents 管理 (2/8)"` 把未安装内置项算进分母，像坏了 6 个；
   - `sidebar.go:183-208`：`"设置与诊断"` 混绑高频偏好与 Debug；
   - `settings_modal.go:91-180`（已 **339/350 行**）：9 张卡片无 Tab 无折叠平铺；
   - `wire_admin.go:98-128`：每次打开设置及点“刷新诊断日志”均串台触发 `refreshSpeechModelsAsync()`。
2. **设置页黑话、假控件与校验/安全漏洞**：
   - 裸露 `branch_dispatch_mode` / `auto` / `confirm`（`settings_modal.go:108-118`）、`Crisp Studio Light` / `Slate Studio Dark` 内部色板名、`"语音听写（对标 Alma）"`（`settings_speech.go:44`）、开发者调试信息 `"已注册扩展插槽 core.workbench v0.6.0"`（`settings_modal.go:151-175`）及额度实现黑话（`settings_quota.go:17-23`）；
   - **死链假控件**：`"本地目录选择（只读辅助）"`（`settings_modal.go:129-148` + `wire_admin.go:206-216`）仅写内存信号，`OnSaveSettings` 从不读取保存；
   - **明文凭据风险**：`settings_speech.go:88` OpenAI API Key 输入框无密码掩码，且明文持久化进 `workbench-index.json`（`internal/app/catalog.go:42`）；
   - **MCP 表单缺陷**：`settings_mcp.go:31,36-38,57-58,108-117` 选 `stdio` 仍显示 `URL`、用 `strings.Fields` 拆参数（遇空格路径会炸）且校验直接透传英文原错（`internal/workflow/mcp.go:38-61`）；
   - 试验开关混杂纯 UI 展示项（`SidebarExternalSessions`）与网络监听项（协调者 MCP）。
3. **Agent 管理页“假黄警 + 6 字段表单”**：
   - `agents_view.go:128-181` 标题 `"Agents 管理与就绪诊断"`、返回按钮 `"返回运行"`，顶部甩出配置文件全路径；
   - `probe.go:255-261` 跳过守护进程探测导致所有健康内置 ACP 均顶着黄色警告 `"已发现未验证"`；`probe.go:202-208` 将 4 项能力硬编码 `unknown`，卡片（`agents_cards.go:154-177`）仍常驻渲染整行“未知”与 `"探测：0ms · 子进程 0 · 缓存命中"`；
   - `agents_cards.go:14-56` 强迫理解 `Planner / Builder / Reviewer` 并允许误选未安装项；`internal/app/agents.go:239-243` 在回退 CLI 时仍恒标 `"已按本机可用 ACP 自动匹配"`；
   - `agents_form.go:14-100` 永久展开 6 字段（暴露 `ID` / `acp` / `cli-template`），**真实校验漏洞**：`ValidateProfile`（`internal/executor/profile.go:164-187`）未校验 `Protocol`↔`Driver` 一致性且 `RoleRouter.Invoke` 静默忽略 `Protocol`；`internal/app/agents.go:291-293` 删除被引用项硬拒绝，无“切换推荐项并删除”。

### 4.2 分批改造蓝图（P0 / P1）

- **P0 · 设置弹窗 3 Tab 去极客化 + 缺陷修复**（拆分独立 UI 文件，把 `settings_modal.go` 压回 `<= 250` 行软预算）：
  1. **常规**：外观（去内部色板名）、侧栏显示（毕业“显示其他工具的历史对话”+“显示订阅额度提醒”）、并行任务启动方式（“直接开始 / 先让我确认”，删内部键名）；**删除死链假控件**“本地目录选择”。
  2. **Agent 与扩展**：跳转 `Agents` 管理页卡片；外部工具连接（MCP）按类型动态仅展示 `stdio` 或 `HTTP/SSE` 字段（统一改用 `controller.TokenizeArgs` + 中文错因）；语音输入（删“对标 Alma”、语言改下拉、API Key 加密码掩码或改环境变量引用、仅选离线时拉取模型）。
  3. **实验室与诊断**：仅放真有副作用/实验性的项（主河道只读模式、本地协作服务、Antigravity 用量命令行探针）；诊断摘要 + `复制`/`导出`（80 条原始日志默认折叠）；`DFS 诊断与回执` 与 Debug 平级；`扩展插槽` 收进开发者信息。
  4. **顺带缺陷修复**：移除 `wire_admin.go:128` 串台调用 `refreshSpeechModelsAsync()`；切换 Tab 才按需加载对应数据；`ValidateProfile` 补 `Protocol`↔`Driver` 一致性校验与中文错因。
- **P1 · Agents 管理页傻瓜化接入 + `LifecycleHook` 治理**：
  1. 入口改名 `Agents`（去 `(2/8)` 分母与 `返回运行` → `返回工作台`）；顶部默认只选 **1 个「默认 Agent」**（自动保存、置灰未安装），三角色拆分收进折叠行；修正 `AutoDetectedRoles` 诚实文案。
  2. 同工具 ACP/CLI 视觉归并（移除 `--pure`）；卡片默认 2 行（图标 + 友好名 + 绿点 `"已安装 · 首次使用时验证"` + `设为默认` / `测试连接` / `编辑`），删 4 项恒“未知”行与探测遥测并折叠进 `▸ 技术详情`；未安装项给只读安装命令复制提示（严守授权前零下载）；支持删除被引用项时一键切换至推荐项。
  3. **「＋ 添加自定义 Agent」默认折叠**：主交互支持粘贴一整条完整启动命令（复用 `TokenizeArgs` 自动拆参数、生成 ID、推断“标准 ACP / 通用命令行”），其余全收进 `▸ 高级选项`。
  4. **补活或清理 `LifecycleHook`**：在 `session.created` / `tributary.{started,completed,merged}` / `verify.finished` 接入 `emitHook`，避免插槽长期空转。

### 4.3 防退化成 Alma 式 27 开关墙的 4 条硬规则

1. **只暴露用户行为开关，绝不暴露内核不变量开关**（Worktree 隔离、脱敏、不改外部全局配置、不自动合并永远写死）。
2. **默认零配置 + 上下文就近引导**：未启用/未安装模块仅在用户点击入口时引导，不预设开关墙。
3. **单一扩展清单契约 + 硬预算封顶**：每可选模块最多贡献 **1 个顶层启停开关 + 独立折叠子页**（未启用不渲染表单、不后台探测）；设置首页常驻一级控件封顶 **≤ 8 个**。
4. **实验开关带毕业/退场期限**：成熟展示项及时转正进“常规”，低价值项淘汰删除。
