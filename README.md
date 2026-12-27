# dfs-flow

面向个人开发者的**对话式协调者多 Agent 河道工作台**（ADR-0010 / ADR-0011 / ADR-0012）。主河道默认在能力级只读护栏下探讨规划，代码改动通过每会话临时 MCP 或 ```` ```dfs-branch ```` 派发到隔离 Git Worktree 并行支流执行，右侧实时查看 Git Graph、未提交改动（Working-Tree Diff）与 PR 式提交对比。

## 快速开始

需要 Go 1.27.3+（纯 Go 原生桌面端，无需 Node/pnpm）：

```sh
# 后端全量测试（或直接运行 dfs-cli run）
go test ./...

# 纯 Go MyGo 原生桌面端测试与打包（Windows，含 --self-test 自检）
cd desktop-native && go test -race -count=1 ./...
pwsh -NoProfile -File desktop-native/scripts/build-windows.ps1
```

## CLI 入口（`wb` · Envelope v1）

```sh
go run ./cmd/dfs-flow wb repo --repo REPO --json
go run ./cmd/dfs-flow wb agents --json
go run ./cmd/dfs-flow wb sessions [--repo REPO] [--id SESSION_ID] --json
go run ./cmd/dfs-flow wb diff --repo REPO [--from SHA --to SHA] [--path P] [--stat-only] --json
```

- 不带 `--from`/`--to` 时，`wb diff` 返回主工作区相对 `HEAD` 的未提交改动；同时指定 `--from` 与 `--to` 时返回两个提交的对比差异。
- 所有 `wb <subcommand> --json` 在成功与失败路径都向 `stdout` 输出单个合法 Envelope v1 JSON 对象，失败退出码为 `1`，`stderr` 不重复输出错误文本。

## 架构概览

- `cmd/dfs-flow/`：薄 CLI 入口（仅依赖 `internal/app`）。
- `desktop-native/`：独立纯 Go MyGo 原生桌面工作台（ADR-0014，零补丁 `github.com/egoist/mygo@v1.0.0-beta.16`，替代已退场的 Wails v3 + React 19 前端）。
- `internal/app/`：单一规则真源与共享编排层（会话、并行支流、临时 MCP 派工、项目注册、扩展注册表、生命周期钩子、诊断日志、Diff/Graph/Files/Terminal）。
- `internal/workflow/`：纯零 I/O 跨层值类型与校验规则。
- `internal/evidence/`、`internal/verifier/`：可选后台安全带（按需触发）。
- `internal/proc/`、`internal/workspace/`、`internal/executor/`：子进程运行时、Git Worktree 隔离、ACP/CLI 执行器与只读权限策略。
- `internal/arch_test.go`：静态包依赖 DAG、`os/exec` 出口、`go.mod` `replace` 与 M6 退场护栏。

更多设计文档见 [演进路线图](docs/roadmap.md)、[ADR 0010](docs/adr/0010-conversational-coordinator-architecture.md)、[ADR 0011](docs/adr/0011-river-flow-parallel-tributaries-and-confluence.md)、[ADR 0012](docs/adr/0012-coordinator-containment-ephemeral-mcp-and-working-tree-diff.md) 与 [ADR 0014](docs/adr/0014-mygo-native-desktop-migration.md)。
