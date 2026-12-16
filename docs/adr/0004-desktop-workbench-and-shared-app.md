---
title: "ADR-0004: M2 独立 Wails v3 桌面工作台、共享应用层与原生人工闸门"
date: 2026-12-16
status: accepted
decision-makers: ROM4n2
---

# ADR 0004：M2 独立 Wails v3 桌面工作台、共享应用层与原生人工闸门

## 1. 背景与问题陈述

M1 已验证“预置失败 A → 自动传递失败用例 → Builder 修复为 B → 独立工作树重验通过”的真实 Git 闭环（见 [ADR 0002](0002-git-verification.md) 与 [ADR 0003](0003-builder-selection.md)）。但 M1 的 `trial` 是一次性同步命令，且存在三个阻碍人类日常使用与 M2 交付的缺口：

1. **缺少人工闸门闭环**：M1 在运行前通过 `--confirm SHA256` 静态确认任务，运行中无人工介入点；`trial.Load` 仅接受已终结（`complete` 或有 `stop_reason`）的 `run.json`，无法表达“等待人核对证据后确认交付或退回”。
2. **缺少可视化与桌面操作入口**：用户需要在终端手动拼装 `task.json`、计算 SHA256、读取 JSON 与多个日志文件，违背 [立项文档](../project.md) 中 M2“中文优先的独立 Wails 桌面窗口，第一屏解决看阶段、核对证据、确认或退回，且同一运行可从 CLI 观察和操作”的目标。
3. **第三方依赖与 CI 边界冲突**：[AGENTS.md](../../AGENTS.md) 规定根 Go 模块不引入第三方依赖，[ADR 0001](0001-go-and-desktop.md) 要求“Go CLI 按 OS/架构构建，桌面端单独核验各平台依赖”，且当前 [.github/workflows/ci.yml](../../.github/workflows/ci.yml) 在无桌面系统库的 `ubuntu-latest` 上直接运行 `go test ./...`。引入 Wails 若直接写入根 `go.mod`，会破坏纯标准库核心与现有 CI。

## 2. 决策驱动因素

- **单真源与零漂移**：CLI 与桌面端必须操作同一运行目录与同一状态机，禁止 GUI 另存业务状态或旁路裁决文件。
- **完整可视操作与边界克制**：桌面端需支持人类完成“创建/载入 → 确认任务 → 受控执行并观察实时状态 → 核对证据 → 确认交付或退回”完整链路，但不引入常驻后台守护进程/IPC，不自动合并代码，不修改外部 Agent 全局配置。
- **根模块零第三方依赖**：根 `go.mod` 保持纯 Go 标准库，保证 CLI 跨平台构建与现有 `ubuntu-latest` CI 门禁零侵入。
- **向后兼容**：保留 M1 `schema_version = 1`（`simulation`）与 `schema_version = 2`（`trial`）记录的只读回放与既有 `demo`/`trial`/`status` 行为。

## 3. 备选方案

### 3.1 运行模型与人工闸门

- **方案 A（采用）：原生阶段闸门（`schema_version = 3` / `mode = "workbench"`）+ 共享应用层 `internal/app` + 单写目录锁**
  - 固定五阶段（`intake → plan → build → verify → complete`）不变，新增正交字段 `gate`（`confirm_task` / `review_delivery` / `review_rejection` / 空）表达“等待人操作”，`stop_reason` 独立表达异常或人工中止。
  - CLI 与桌面端共用 `internal/app` 对同一运行目录执行原子读写与单写锁（`run.lock`），无需常驻守护进程或本地网络端口；桌面端在用户点击确认/执行/退回时通过 `internal/app` 触发受控单轮执行并接收实时事件。
  - **优点**：单一事实来源；人工退回可直接驱动下一轮受限修复；CLI 与桌面行为完全对等；兼容只读查看 M1 v1/v2 记录。
  - **缺点**：需扩展 `workflow.Run` 与持久化原子替换/锁逻辑，并规范取消与窗口关闭时的清理路径。
- **方案 B（否决）：保持 M1 一次性 `trial.Run` 不变 + 外挂 `review.json` 审阅文件**
  - 桌面端仅充当表单启动器和日志查看器，跑完后将人工确认/退回写入旁路文件。
  - **优点**：核心 `workflow`/`trial` 改动小。
  - **缺点**：出现 `run.json` 为 `complete` 而 `review.json` 为“退回”的双真源冲突（单规则双实现）；人工退回无法反馈给下一轮 Builder。
- **方案 C（否决）：桌面内置常驻协调器守护进程 + 本地 IPC/HTTP**
  - **优点**：多客户端并发推送更统一。
  - **缺点**：引入守护进程生命周期、端口/套接字鉴权、断线重连与僵尸进程复杂度，超出 M2 单人单窗口需求（YAGNI）。

### 3.2 桌面依赖与模块隔离

- **方案 A（采用）：独立子模块 `desktop/go.mod` + Wails v3.0.0 + Vite / React / TypeScript**
  - 根 `go.mod`（`github.com/ROM4n2/defensive-flow`）保持 Go 1.26 纯标准库，容纳 `cmd/dfs-flow` 与 `internal/{workflow,trial,app}`。
  - 桌面壳置于 `desktop/`，声明 `module github.com/ROM4n2/defensive-flow/desktop` 并本地 `replace github.com/ROM4n2/defensive-flow => ..`（符合 Go `internal/` 路径前缀规则，可直接导入 `internal/app` 而无需公开内部包）。
  - 桌面框架选用 **Wails v3.0.0**（Tier A 验证：`https://wails.io/status/`，更新于 2026-12-16，已为 Stable，要求 Go ≥ 1.26，Windows 使用系统 WebView2，提供 `application.NewService`、`app.Event.Emit` 与 `WindowClosing` 钩子）；前端采用 Vite + React + TypeScript，构建为静态产物并通过 Go `embed.FS` 内嵌，运行时不依赖 Node。
  - **优点**：根模块与 `ubuntu-latest` CI 零第三方依赖；JSX 默认转义降低展示原始测试日志与 diff 时的 XSS/DOM 拼接风险；桌面端按目标平台独立验证。
  - **缺点**：仓库新增独立 Go 子模块与前端构建链（`pnpm` + Vite），开发者构建桌面版需额外安装 Wails v3 工具链与 Node/pnpm。
- **方案 B（否决）：将 Wails 直接加入根 `go.mod` 并用 `//go:build desktop` 隔离**
  - **优点**：单一 `go.mod` 结构较扁平。
  - **缺点**：根 `go.mod`/`go.sum` 引入 Wails 及其整棵第三方依赖树，破坏根核心纯标准库约束。
- **方案 C（否决）：Wails v3 + 无框架原生 HTML/JS DOM 手工拼接**
  - **优点**：前端依赖更少。
  - **缺点**：多面板实时日志流、阶段状态同步、表单校验与退回弹窗在原生 DOM 字符串拼接下易出状态不同步与转义缺陷。

## 4. 决策结论

同时采纳 **3.1 方案 A** 与 **3.2 方案 A**：

1. **共享应用接口层 `internal/app`**：封装运行初始化、完整只读回放与校验（`Inspect`）、任务确认（`ConfirmTask`）、任务退回（`ReturnTask`）、受控单轮执行（`ExecuteStep`）、证据交付确认（`ConfirmDelivery`）与候选退回（`ReturnCandidate`）。CLI 与 Wails 桌面服务均只作为 `internal/app` 的薄适配层。
2. **原生人工闸门与候选强绑定**：
   - `ConfirmTask` 必须核对 `spec_sha256`，防止确认内容与落盘任务不一致。
   - 独立 Verifier 通过后停在 `verify`（`gate = "review_delivery"`），必须由人显式传入当前 `candidate_sha` 执行 `ConfirmDelivery` 才推进至 `complete`（仍**不自动合并**）。
   - 人类在 `review_delivery` 或 `review_rejection` 点击退回时必须填写非空原因并绑定当前 `candidate_sha`；同一运行最多 2 轮候选（沿用 ADR 0002），异常停止（`git`/`executor`/`timeout`/`drift` 等）原地停机、绝不伪装成测试拒绝或自动重试。
3. **四类已知缺陷防御基线**：
   - **错误分类宽度**：区分可继续修复（仅 `test_failed` 且轮次 < 2、或人工退回且轮次 < 2）、永久停机（`input`/`git`/`executor`/`timeout`/`process`/`build_error`/`incomplete`/`evidence`/`drift`/`attempt_limit`/`user_returned`/`cancelled`）与瞬态并发冲突（`run_locked`/`stale_candidate`/`stale_gate`）。所有错误以结构化 `{Code, Message, Detail, LogPath, Retryable}` 返回并记录根因，禁止仅暴露模糊状态码。
   - **取消路径上下文拆离**：取消正在运行的 Builder/Verifier 或在 Wails `WindowClosing` 中确认退出时，终态写入（`stop_reason = "cancelled"`）、诊断日志刷新关闭与 `run.lock` 释放必须使用脱离已取消上下文的独立收尾上下文（`context.WithoutCancel` + 5 秒超时），防止写入被取消而永久残留“运行中”与死锁文件。
   - **绝对进度语义**：所有阶段状态、轮次计数（`len(attempts)/2`）与运行中标记均直接从磁盘权威记录（`run.json`、`task.json`、`attempts/N/result.json`、`run.lock`）派生，不使用前端内存增量计数，保证重载窗口或 CLI/GUI 交替操作后视图严格一致。
   - **单规则单实现**：所有状态迁移、候选校验与可用动作判定（`Actions` 能力位）仅在 `internal/workflow` 与 `internal/app` 实现；前端只消费服务端返回的 `ViewModel`，服务端对每次写操作再次做权威校验。
4. **独立桌面模块边界**：Wails v3.0.0 仅出现在 `desktop/go.mod`；桌面端首个核验平台为 Windows（WebView2），不承诺在 M2 中覆盖 Linux/macOS 安装包签名或崩溃断点续跑。

## 5. 影响、权衡与护栏

- **正面影响**：
  - 人类可在独立中文桌面窗口中可视化完成整条“立项确认 → 执行观察 → 证据核对 → 确认或退回”链路，且随时可切换到 CLI 检查或接管同一运行目录。
  - 根模块继续零第三方依赖，CI 保持轻量与确定性。
  - M1 全部测试与历史记录回放不受破坏。
- **负面影响与缓解**：
  - **双模块维护成本**：根模块与 `desktop/` 需分别维护测试与构建命令。缓解：所有业务逻辑集中在根模块 `internal/app`，`desktop/` 仅保留薄 Wails 绑定与 UI 视图，业务单测全部跑在根 `go test ./...`。
  - **跨进程文件竞争**：CLI 与桌面端可能同时指向同一运行目录。缓解：采用 `O_CREATE|O_EXCL` 排他锁文件 `run.lock`（记录 PID、来源、操作与时间）加原子临时文件替换写入 `run.json`，写操作遇锁立即返回 `run_locked` 而不覆盖，只读 `Inspect` 不争抢写锁。
  - **桌面工具链前置要求**：构建桌面端需本机安装 `wails3` CLI、Node/pnpm 与 Windows WebView2 运行时。缓解：将桌面构建与验收命令独立于根 CI，并明确记录前置检查。
- **合规护栏（Compliance Guardrails）**：
  1. 根模块零依赖护栏：自动化测试/门禁持续验证根 [go.mod](../../go.mod) 不含任何 `require` 第三方模块，且根 `go test ./...` 与 `dfs-cli run` 保持全绿。
  2. 单真源与篡改护栏：`internal/app` 契约测试覆盖“CLI 与应用层交替操作同一运行目录”、“旧候选 SHA 无法确认/退回新候选”、“篡改 `result.json` 或 `stdout.log` 被 `Inspect` 拒绝”、“锁冲突返回 `run_locked`”。
  3. 取消收尾护栏：单元测试模拟 Builder 执行中被取消 `ctx`，断言 `run.json` 成功原子写入 `stop_reason = "cancelled"` 且 `run.lock` 已释放。

## 6. 参考

- [ADR 0001：Go 核心，CLI 与独立桌面界面共用工作流](0001-go-and-desktop.md)
- [ADR 0002：M1 只验收指定提交，不验收工作目录](0002-git-verification.md)
- [ADR 0003：每次试点选择一个执行器](0003-builder-selection.md)
- Wails v3.0.0 稳定版与平台支持矩阵（Tier A，2026-12-16 核验）：https://wails.io/status/
- Wails v3 服务绑定与事件机制（Tier A）：https://wails.io/contributing/extending-wails 与 https://wails.io/contributing/binding-system
