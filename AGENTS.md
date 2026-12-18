# 项目协作规则

## 项目概况

- 模块路径：`github.com/ROM4n2/defensive-flow`
- 语言：Go 1.26，根模块无第三方 Go 依赖；`desktop/` 为独立子模块
- 定位：面向个人开发者的多 Agent 编码工作台，核心是流程状态、角色交接和验收证据；已实现 v1 模拟（`demo`）、v2 真实 Git 试点（`trial`）与 v3 工作台（`wb` + `internal/app` + 独立桌面壳），详见 `docs/project.md` 与 `docs/adr/`。

## 常用命令

- 运行根模块测试：`go test ./...`
- 运行桌面桥接测试：`cd desktop && go test -count=1 ./...`
- 运行演示：`go run ./cmd/dfs-flow demo`
- 查看运行状态：`go run ./cmd/dfs-flow status --json <run.json 或运行目录>`
- 工作台流程：`go run ./cmd/dfs-flow wb <repo|init|inspect|confirm|step|diff|logs|deliver|return|unlock> ...`
- 统一协议入口：`go run ./cmd/dfs-flow wb inspect --dir <运行目录> --json`

## 目录职责

- `cmd/dfs-flow/`：CLI 入口与 `demo`/`status`/`trial`/`wb` 命令实现；`wb --json` 统一输出 Envelope v1。
- `internal/workflow/`：阶段状态、人工闸门与转移的核心逻辑。
- `internal/trial/`：v2 真实 Git 试点、证据生成与只读 `ReadCommitDiff` 引擎。
- `internal/app/`：CLI 与桌面端共享的应用层（协议封套与 `SuggestedAction`、工作台服务、锁探测/解锁、日志与候选 Diff、持久化）。
- `desktop/`：独立 Wails v3 桌面子模块与 `desktop/bridge` 薄适配层。
- `docs/adr/`：架构决策记录，按编号命名。
- `docs/specs/`：里程碑设计规格。
- `docs/project.md`：立项背景与阶段交付。

## 编码与协作约定

- 优先使用 Go 标准库，不引入第三方 Go 依赖；如确需引入，先在 `docs/adr/` 记录决策。
- 流程阶段保持固定集合，不让模型决定任意转移。
- 验收以候选标识为准：只有对应标识的检查结果可以放行，标识变化必须重新验收。
- 不自动合并，不修改外部 Agent 的全局配置。
- 协议与规则单一真源在 `internal/app`：Envelope v1、`SuggestedAction`、日志/路径边界、Diff 构建与锁存活判定；CLI 与 `desktop/bridge` 只做参数解析与转发，不重复实现。
- `wb --json` 在成功与失败路径都向 `stdout` 输出单个合法 Envelope；`ok == false` 退出非 0，`stderr` 不重复打印错误文本；顶层 `status --json` 保持向后兼容。
- `internal/app.Service` 不引入进程级全局可变状态，所有读写与锁按运行目录隔离。
- 文档与注释使用中文；代码标识符遵循 Go 惯例。
- 涉及架构方向的改动，先在 `docs/adr/` 增加或更新决策记录。
- 提交前运行 `go test ./...`，不提交构建产物、运行输出目录或凭据文件。
