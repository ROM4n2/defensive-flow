# dfs-flow

面向个人开发者的多 Agent 编码工作台。你只和龙头确认需求，流程把 ADR、计划、实现候选提交和独立验收串起来。最终形态是中文优先的独立桌面应用，并保留 CLI 给人和 Agent 操作。

**当前状态：立项 + 可运行模拟，不是真实 Agent 集成。** 演示只使用本地假数据，不调用模型、启动 Agent、读写现有仓库或修改全局配置。

## 快速开始

需要 Go 1.26 或更高版本，无第三方 Go 依赖：

```sh
go test ./...
go run ./cmd/dfs-flow demo
```

演示会打印保存的 `run.json` 路径。用它查看状态，或让脚本读取 JSON：

```sh
go run ./cmd/dfs-flow status --json "<上一步打印的 run.json 路径>"
```

如需固定输出目录，给 `demo` 加 `--out <尚不存在的目录>`。已有目录不会被覆盖。`demo` 依次记录：需求确认 → ADR 与计划 → 第一份候选被拒 → 第二份候选通过。两份候选标识都是模拟值，不是 Git commit。

## 产品边界

- `dfs-flow` 负责角色、阶段、交接和退回。
- `dfs-cli` 是后续的验收入口之一；它不负责派发，现有项目不改。
- `agent-runtime` 暂时不作为依赖，也不改造。Agent 自带的账号、配置和订阅保持原状。
- 不自动合并，不给 Agent 写入全局技能、MCP 或 hooks。第一版不承诺多租户、分布式调度或通用 DAG。

先看 [产品立项和首个里程碑](docs/project.md)，再看 [ADR 0001](docs/adr/0001-go-and-desktop.md)。
