# dfs-flow

面向个人开发者的多 Agent 编码工作台。你只和龙头确认需求，流程把 ADR、计划、实现候选提交和独立验收串起来。最终形态是中文优先的独立桌面应用，并保留 CLI 给人和 Agent 操作。

**当前状态：阶段 3 交付型桌面工作台已完成代码与自动化验证。** 工作台已对齐 `schema_version = 4` 异构四角色六阶段流（`intake -> plan -> build -> verify -> review -> complete`），提供结构化执行事件流（`StreamEvent`）、只读 Git Graph、改动 Diff / 文件与摘要 / 测试输出查看器、可插拔终端逃生舱（`TerminalPort`）、运行目录索引与三栏可拖拽桌面 UI。进展见[阶段交付](docs/project.md#阶段交付)与 [ADR 0004](docs/adr/0004-desktop-workbench-and-shared-app.md)、[ADR 0006](docs/adr/0006-modular-architecture-and-dependency-policy.md)、[ADR 0007](docs/adr/0007-heterogeneous-multi-agent-roles-and-acp.md)、[ADR 0008](docs/adr/0008-structured-event-stream-git-graph-and-delivery-workbench.md)。

## 快速开始

需要 Go 1.26 或更高版本（根模块遵循 ADR-0006 分级依赖白名单，仅直引官方 `golang.org/x/sys` 与零传递依赖的 `github.com/coder/acp-go-sdk`）：

```sh
go test ./...
cd desktop && go test -count=1 ./...
```

## 工作台模式（`wb` 与独立桌面端）

唯一 CLI 入口为 `dfs-flow wb <repo|agents|list|init|plan|confirm-plan|return-plan|step|diff|logs|deliver|return|inspect|unlock> [flags]`，由共享应用层 `internal/app` 与 `schema_version = 4`（`mode = "workbench"`）运行记录支撑：固定六阶段与四角色（Planner / Builder / Verifier / Reviewer，审查可跳过），包含人工闸门（`confirm_plan`、`review_delivery`、`review_rejection`）、排他目录锁 `run.lock` 与统一应用协议。

### 安全与验收边界

仅对**本人授权、可信的本地 Git 仓库**运行。需要本机 Git、可提交的身份，以及已注册且已登录的 Agent 执行器（内置 `claude-cli`、`codex-cli`、`opencode-acp`、`agy-acp`，也可注册自定义 CLI/ACP 配置）。工作树隔离不是执行沙箱。

- **统一子进程控制（`internal/proc`）**：Git、Agent 执行器、验收器与外部终端启动统一经由 `internal/proc` 运行，支持跨平台优雅取消与进程树彻底回收（Unix 进程组 / Windows Job Object），以及活动感知空闲超时（`idle_timeout`）和绝对上限（`ceiling_timeout`）。
- **独立验收与防篡改**：每个候选使用新的 detached 工作树，按任务 `verify` 配置执行检查（`go-test` 或显式 argv `command`）。保留原始任务、每轮 `attempts/N/result.json`、stdout/stderr 日志、阶段快照与最终 `run.json`。摘要可检出不一致，不是对抗整套记录伪造的数字签名。
- **本地审计与不自动合并**：`stream.local.jsonl`、`workspace.local.json`、`*-N.local.log` 与角色对话记录仅供本地审计，勿直接分享。不自动合并、推送或修改外部 Agent 全局配置。

### CLI 分步与人工闸门示例

```sh
# 0. 只读探测本机 Agent 与本地 Git 仓库（不调用执行器）
go run ./cmd/dfs-flow wb agents --json
go run ./cmd/dfs-flow wb repo --repo REPO --json

# 1. 初始化运行目录（省略 --out 时落入默认输出目录；停在 intake / 等待规划）
go run ./cmd/dfs-flow wb init --repo REPO \
  --brief "任务目标" --acceptance "验收标准" \
  --verify-cmd go --verify-cmd test --verify-cmd ./... --out NEW_DIR

# 2. 统一只读核验：阶段、闸门、动作位、锁状态与证据（支持传入运行目录或 run.json）
go run ./cmd/dfs-flow wb inspect --dir NEW_DIR --json

# 3. 生成方案并停在 confirm_plan 人工闸门（也可通过桌面端内联审阅）
go run ./cmd/dfs-flow wb plan --dir NEW_DIR --json
go run ./cmd/dfs-flow wb confirm-plan --dir NEW_DIR --note "同意" --json
# 或打回重规划：go run ./cmd/dfs-flow wb return-plan --dir NEW_DIR --reason "补充测试" --json

# 4. 在隔离工作树执行实现 + 独立验收 +（可选）审查（支持换手：--builder / --reviewer / --skip-reviewer）
go run ./cmd/dfs-flow wb step --dir NEW_DIR --builder codex-cli --json

# 5. 核对证据：候选 Diff、证据日志与执行器诊断日志
go run ./cmd/dfs-flow wb diff --dir NEW_DIR --json
go run ./cmd/dfs-flow wb diff --dir NEW_DIR --attempt 2 --against prev --stat-only --json
go run ./cmd/dfs-flow wb logs --dir NEW_DIR --attempt 2 --stream stdout --tail 4096 --json

# 6a. 核对候选 SHA 与证据后确认交付（不自动合并；旧候选 SHA 会被 stale_candidate 拒绝）
go run ./cmd/dfs-flow wb deliver --dir NEW_DIR --candidate CANDIDATE_SHA --json

# 6b. 或填写具体修改意见退回
go run ./cmd/dfs-flow wb return --dir NEW_DIR --reason "退回原因" --json
go run ./cmd/dfs-flow wb return --dir NEW_DIR --candidate CANDIDATE_SHA --reason "退回原因" --json
go run ./cmd/dfs-flow wb return --dir NEW_DIR --candidate CANDIDATE_SHA --reason "退回原因" --stop --json

# 7. 残留锁安全恢复与运行目录索引
go run ./cmd/dfs-flow wb unlock --dir NEW_DIR --json
go run ./cmd/dfs-flow wb list --json
```

`wb init` 也可通过 `--spec` 导入 v4 `task.json`，或用表单参数构造任务（常用参数见 `dfs-flow wb` 用法输出）。

### 统一 JSON 协议（Envelope v1）

所有 `wb <subcommand> --json` 在成功、业务拒绝、系统故障与取消路径都向 `stdout` 输出**单个**合法 JSON 封套，失败时进程退出码为 `1` 且不再往 `stderr` 重复打印错误文本；人类可读模式（不带 `--json`）保持成功写 `stdout`、失败写 `stderr` 并退出 `1`。

```json
{
  "protocol_version": 1,
  "ok": true,
  "command": "wb inspect",
  "data": { "...": "RunView / DiffView / LogChunk / UnlockResult / RepoInfo" }
}
```

`error.suggested_action` 为闭集枚举：`none`、`refresh`、`confirm_task`、`execute_step`、`review_gate`、`inspect_diff`、`inspect_logs`、`unlock_stale`、`fix_input`。错误码包括 `input`、`git`、`executor`、`timeout`、`idle_timeout`、`ceiling_timeout`、`process`、`build_error`、`incomplete`、`evidence`、`drift`、`attempt_limit`、`user_returned`、`cancelled`、`run_locked`、`lock_active`、`stale_candidate` 与 `stale_gate`。

### 独立桌面子模块（三栏交付工作台）

桌面端位于独立子模块 `desktop/`（Wails v3.0.0 + Vite/React/TypeScript），`desktop/bridge` 仅依赖 `internal/app` 与 `internal/workflow`。界面采用淡墨宣纸玻璃态浅色主题与三栏可拖拽布局：左栏为新建任务、Agents 管理与项目运行树（含设置浮层），中栏为六阶段进度、结构化执行事件流、方案交接卡与只读角色追问，右栏为 Git Graph / 改动 Diff / 文件与摘要 / 测试输出四个查看器。无现存运行目录时可点击「进入内置演示」预览完整交互。前端依赖仅使用经 ADR-0008 批准的 4 组轻量 MIT 库（`lucide-react`、`react-markdown` + `remark-gfm`、`prism-react-renderer`、`react-resizable-panels`）：

```sh
pnpm --dir desktop/frontend install
pnpm --dir desktop/frontend typecheck
pnpm --dir desktop/frontend build
cd desktop && go test -count=1 ./... && go build -o ../bin/dfs-flow-desktop.exe .
```

## 产品边界

- `dfs-flow` 负责角色、阶段、交接和退回。
- `dfs-cli` 是验收入口之一；它不负责派发，现有项目不改。
- 不自动合并，不给 Agent 写入全局技能、MCP 或 hooks。

先看 [产品立项和首个里程碑](docs/project.md)，再看 [ADR 0001](docs/adr/0001-go-and-desktop.md) 与 [ADR 0006](docs/adr/0006-modular-architecture-and-dependency-policy.md)。
