# dfs-flow

面向个人开发者的多 Agent 编码工作台。你只和龙头确认需求，流程把 ADR、计划、实现候选提交和独立验收串起来。最终形态是中文优先的独立桌面应用，并保留 CLI 给人和 Agent 操作。

**当前状态：M3-Arch 模块化架构重构已完成。** 已收敛为唯一工作台架构（`dfs-flow wb` + `schema_version = 3` + `Envelope v1`），移除未发版的 `demo`、`trial`、顶层 `status` 与 `internal/trial` 上帝包，并将底层能力拆解为正交插槽（`internal/proc`、`internal/workspace`、`internal/executor`、`internal/verifier`、`internal/evidence`），同时以 `internal/arch_test.go` 静态锁死单向依赖 DAG。进展见[阶段交付](docs/project.md#阶段交付)与 [ADR 0004](docs/adr/0004-desktop-workbench-and-shared-app.md)、[ADR 0005](docs/adr/0005-cli-agent-contract-and-lock-recovery.md)、[ADR 0006](docs/adr/0006-modular-architecture-and-dependency-policy.md)。

## 快速开始

需要 Go 1.26 或更高版本（根模块遵循 ADR-0006 分级依赖白名单，仅直引官方 `golang.org/x/sys`）：

```sh
go test ./...
cd desktop && go test -count=1 ./...
```

## 工作台模式（`wb` 与独立桌面端）

唯一 CLI 入口为 `dfs-flow wb <repo|init|inspect|confirm|step|diff|logs|deliver|return|unlock> [flags]`，由共享应用层 `internal/app` 与 `schema_version = 3`（`mode = "workbench"`）运行记录支撑：保持固定五阶段不变，包含正交人工闸门（`confirm_task`、`review_delivery`、`review_rejection`）、排他目录锁 `run.lock` 与统一应用协议。

### 安全与验收边界

仅对**本人授权、可信、无外部依赖的单模块 Go 练习仓库**运行。需要本机 Git、可提交的身份和已登录的执行器（默认 Claude Code，也可通过 `--builder codex` 指定）。工作树隔离不是执行沙箱。

- **统一子进程控制（`internal/proc`）**：Git、Claude、Codex 与验收器统一经由 `internal/proc` 运行，支持跨平台优雅取消与进程树彻底回收（Unix 进程组 / Windows Job Object），以及活动感知空闲超时（`idle_timeout`）和绝对上限（`ceiling_timeout`）。
- **独立验收与防篡改**：每个候选使用新的 detached 工作树执行 `go test -count=1 -json ./...`。保留原始任务、每轮 `attempts/N/result.json`、stdout/stderr 日志、阶段快照与最终 `run.json`。摘要可检出不一致，不是对抗整套记录伪造的数字签名。
- **本地审计与不自动合并**：`workspace.local.json`、`claude-N.local.log` / `codex-N.local.log` 仅供本地审计，勿直接分享。工作树留在用户目录下的 `.codex/worktrees/trial-<run_id>/`。不自动合并、推送或修改外部 Agent 全局配置。

### CLI 分步与人工闸门示例

```sh
# 0. 只读探测本地 Git 仓库（head_sha、clean 与可编辑文件）
go run ./cmd/dfs-flow wb repo --repo REPO --json

# 1. 初始化运行目录（停在 intake / confirm_task，不创建工作树也不调用执行器）
go run ./cmd/dfs-flow wb init --repo REPO --spec task.json --out NEW_DIR --builder claude

# 2. 统一只读核验：阶段、闸门、动作位、锁状态与证据（支持传入运行目录或 run.json）
go run ./cmd/dfs-flow wb inspect --dir NEW_DIR --json

# 3. 人工核对 task.json SHA-256 后确认任务（可加 --run 立即执行第 1 轮）
go run ./cmd/dfs-flow wb confirm --dir NEW_DIR --confirm CONFIRMED_SHA256

# 4. 执行受控单轮 Builder + 独立 Verifier（通过后停在 verify / review_delivery；Ctrl+C / SIGTERM 优雅取消）
go run ./cmd/dfs-flow wb step --dir NEW_DIR --builder claude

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

# 7. 残留锁安全恢复
go run ./cmd/dfs-flow wb unlock --dir NEW_DIR --json
```

`wb init` 也可省略 `--spec`，改用 `--brief`、`--acceptance`、`--adr`、`--plan`、`--edit-path`、`--package`、`--test`、`--base-sha` 等表单参数直接构造任务。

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

### 独立桌面子模块（Windows 实验壳）

桌面壳位于独立子模块 `desktop/`（Wails v3.0.0 + Vite/React/TypeScript），`desktop/bridge` 仅依赖 `internal/app` 与 `internal/workflow`：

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
