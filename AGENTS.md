# 项目协作规则

## 项目概况

- 模块路径：`github.com/ROM4n2/defensive-flow`
- 语言：Go 1.26，无第三方 Go 依赖
- 定位：面向个人开发者的多 Agent 编码工作台，核心是流程状态、角色交接和验收证据；当前为立项与可运行模拟阶段，详见 `docs/project.md` 与 `docs/adr/`。

## 常用命令

- 运行测试：`go test ./...`
- 运行演示：`go run ./cmd/dfs-flow demo`
- 查看运行状态：`go run ./cmd/dfs-flow status --json <run.json 路径>`

## 目录职责

- `cmd/dfs-flow/`：CLI 入口与命令实现。
- `internal/workflow/`：阶段状态与转移的核心逻辑。
- `docs/adr/`：架构决策记录，按编号命名。
- `docs/project.md`：立项背景与里程碑。

## 编码与协作约定

- 优先使用 Go 标准库，不引入第三方 Go 依赖；如确需引入，先在 `docs/adr/` 记录决策。
- 流程阶段保持固定集合，不让模型决定任意转移。
- 验收以候选标识为准：只有对应标识的检查结果可以放行，标识变化必须重新验收。
- 不自动合并，不修改外部 Agent 的全局配置。
- 文档与注释使用中文；代码标识符遵循 Go 惯例。
- 涉及架构方向的改动，先在 `docs/adr/` 增加或更新决策记录。
- 提交前运行 `go test ./...`，不提交构建产物、运行输出目录或凭据文件。
