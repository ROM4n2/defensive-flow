# 项目协作规则

## 项目概况

- 模块路径：`github.com/ROM4n2/defensive-flow`
- 语言：Go 1.27.3；`desktop-native/` 为纯 Go MyGo 原生桌面工作台（ADR-0014）
- 定位：面向个人开发者的 **ACP 优先原生 Agent GUI 外壳 + 河道并行支流工作台**（ADR-0010/0011/0015）。主河道透出原生 Agent 能力（斜杠命令、模型/模式切换、上下文用量、交互式权限审批），只读/计划模式为默认关闭的试验开关；并行支流在隔离 Worktree 中执行，分级汇流、绝不自动合并。

## 按需阅读路由（Progressive Disclosure）

动手做方案取舍、改跨模块结构或写新能力前，按需直达对应真源，无需通读全仓文档：

- **技术取舍与默认判断**：[docs/DECISIONS.md](docs/DECISIONS.md)（自主分诊、8 域默认选择、已失效 ADR 与一次性选择清单）
- **架构分层与仓内复用真源**：[docs/architecture.md](docs/architecture.md)（五层单向 DAG、§2.5 公共能力真源、§3 扩展插槽、§4 反上帝文件预算）
- **调研沉淀、路线与决策记录**：[docs/research/README.md](docs/research/README.md)、[docs/roadmap.md](docs/roadmap.md)、[docs/adr/](docs/adr/)（起草 ADR/SPEC 或调研前先查）

## 常用命令

- 全量验收（生成 Stop 回执）：`dfs-cli run`
- 根模块测试：`go test ./...`
- 原生桌面测试：`Push-Location desktop-native; go test -race -count=1 ./...; Pop-Location`
- 原生桌面打包与自检：`pwsh -NoProfile -File desktop-native/scripts/build-windows.ps1`
- 统一 CLI 入口：`go run ./cmd/dfs-flow wb <repo|agents|sessions|diff> [--json]`

## 不可机械化红线与边界

- **ACP 优先与隔离（ADR-0010/0015）**：主河道以 ACP 为主、CLI 候补，严禁 Hook/Skill 污染模型上下文；主河道依赖交互式权限审批与 Working-Tree Diff（只读/计划模式为可选试验开关）；并行支流写操作一律走隔离 Git Worktree、绝不自动合并、绝不修改外部 Agent 全局配置。
- **原生桌面规范（ADR-0014）**：优先用 `go doc` 复用 `egoist/mygo` 内置控件，后台信号经 `ui.Current().Post` 投递；UI Go 文件守 `<= 250` 行软预算、`<= 350` 行硬上限。
- **依赖与仓内真源**：编码前按 [docs/architecture.md](docs/architecture.md) §2.5 核查仓内公共能力（模糊检索/脱敏/证据引用/导航历史）；新增重型/CGO 依赖须记入 `docs/adr/`，禁 AGPL-3.0，修改 `replace` 须经评审。
- **机械架构门禁**：`internal/arch_test.go`、`internal/arch_hygiene_test.go` 与 `views_guardrails_test.go` 在 `go test` / `dfs-cli run` / CI 自动阻断分层 DAG、唯一 `os/exec` 出口、域命名、子包导入、统一检索与大文件棘轮（报错自带替代指引，禁止绕过）。
- **协作与提交**：文档与注释使用中文，Go 标识符遵循惯例；提交前运行 `dfs-cli run`，不提交构建产物、运行输出目录或凭据文件。
