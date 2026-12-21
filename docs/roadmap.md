# 演进路线图与发散点子沉淀（Roadmap & Backlog）

> 基准日期：`2026-12-21` | 维护原则：对话中产生的后续演进思路、暂缓项与体系级建议统一沉淀于此，避免散落遗忘；已确认的架构决策沉淀至 `docs/adr/`。

## 当前推进（M5）

- **形态甲「河道并行支流与分级汇流」工作台**（见 [ADR 0011](adr/0011-river-flow-parallel-tributaries-and-confluence.md)）：
  - **M5a（已完成，`af79136`）**：后端独立支流存储、非阻塞并行 Worktree、后台静默 Verifier 与 L0/L1/L2 分级汇流、`@` 引用零 Hook 摘要拼接。
  - **M5a-fix（进行中）**：`StartTributaryRequest.OnStarted` 启动即推送运行态，统一首轮取消键 `session:<id>:trib:<tribID>`。
  - **M5b（进行中）**：前端接入 `remend` / `marked` / `sonner`（复用已有 `cmdk`），落地河道地图条、运行中活体水牌、潜入支流视图、L0/L1/L2 汇流卡、合并折叠「执行过程」栏、`/` & `@` 补全、空态派工抽屉与按钮防连点反馈。

## 下一阶段（M6 · 旧双轨整块退场）

待 M5b 在真实仓库（`coKernel` + `opencode-acp` / `codex-cli`）dogfooding 稳定后，按 ADR-0010 / ADR-0011 一次性清理过渡期兼容代码：

- 整块删除冻结中的 `internal/workflow` 硬阶段闸门与 `task.json` / `spec_sha256` 强制冻结路径。
- 清理旧的单 Worktree 阻塞式 `DispatchWorker` / `RunSessionVerify` 及旧 `RunWorkspace` 前台视图。

## 后续演进项（Backlog / Emergent Ideas）

1. **会话上下文与遥测状态条**：展示当前会话 Token 用量、上下文窗口占用比例、活跃模型、轮次与响应延迟。
2. **形态甲左栏「插件（Plugins）」生态落地**：基于 ADR-0009 声明式扩展注册表，逐步支持自定义面板、命令、生命周期钩子与仓库技术栈探测器；待出现真实外部插件需求后再评估进程外插件宿主。
3. **L2 体系进化闭环一键化**：当支流上浮 `【体系改进建议】` 时，支持一键检索上游 `gh issue list` 去重、生成脱敏最小复现 Issue 草稿，或快捷追加至本文件 / `AGENTS.md`。
4. **路线 C 多会话 / 多支流并列分屏 ADE 视图**：在现有 `Project -> Session -> Tributaries` 底座上放开同项目多面板并列浏览与编辑。
5. **自主协调者派工（MCP / Tool 插槽）**：待各家 ACP / CLI 的 Tool / MCP 注册标准稳定后，启用 `WorkerDispatcher` 插槽允许协调者按需自动发起并行支流。
6. **按需强化的可选后台安全带**：仅在真机观察到 Agent 脱离沙箱或 Worktree 越界时，启用严格 commit SHA 验收、不可变证据链与路径越界拦截。
7. **可插拔内置 PTY 终端插件**：经 `TerminalPort` 按需接入 ConPTY / TUI 交互式终端面板。

## 上游工具链跟踪（`ROM4n2/defensive-cli`）

- `#39`：前端/纯文档变更时跳过无关后端全量测试（[issue #39](https://github.com/ROM4n2/defensive-cli/issues/39)）
- `#40`：`hygiene [BLOAT]` 支持按扩展名/glob 放宽行数上限并提前提示（[issue #40](https://github.com/ROM4n2/defensive-cli/issues/40)）
- `#41`：`run` 减少长任务心跳噪声，区分超时并保留恢复线索（[issue #41](https://github.com/ROM4n2/defensive-cli/issues/41)）
