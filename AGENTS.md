# 项目协作规则

## 项目概况

- 模块路径：`github.com/ROM4n2/defensive-flow`
- 语言：Go 1.26，根模块遵循 ADR-0009 务实分级依赖策略（标准库优先；官方 `golang.org/x/*` 与经评估的轻量 MIT/Apache-2.0/BSD/ISC 库可直引）；`desktop/` 为独立子模块
- 定位：面向个人开发者的多 Agent 编码工作台，核心是流程状态、角色交接和验收证据；已收敛为唯一工作台架构（`wb` + `internal/app` + 正交插槽 + 独立桌面壳），详见 `docs/project.md` 与 `docs/adr/`。

## 常用命令

- 全量验收（自动覆盖根模块与 desktop 子模块，生成 Stop 回执；需 dfs-cli ≥ 4.3.3）：`dfs-cli run`
- 运行根模块测试：`go test ./...`
- 运行桌面桥接测试：`dfs-cli run ./desktop/bridge`（或 `cd desktop && go test -count=1 ./...`）
- 工作台流程：`go run ./cmd/dfs-flow wb <repo|init|inspect|confirm|step|diff|logs|deliver|return|unlock> ...`
- 统一协议入口：`go run ./cmd/dfs-flow wb inspect --dir <运行目录> --json`

## 目录职责

- `cmd/dfs-flow/`：CLI 唯一入口与 `wb` 子命令实现；`wb --json` 统一输出 Envelope v1。
- `internal/app/`：CLI 与桌面端共享的应用编排层（协议封套与 `SuggestedAction`、工作台服务、项目注册 `projects.go`、草稿态与延迟冻结 `draft.go`、扩展插槽 `detector.go`/`extensions.go`/`hooks.go`、应用诊断日志 `diaglog.go`、锁探测/解锁、日志与候选 Diff、Ports 注入与原子持久化）。
- `internal/workflow/`：纯内存零 I/O 的阶段状态、人工闸门与转移状态机。
- `internal/evidence/`：任务契约解析（`ParseTask`/`TaskDigest`）、规范 JSON 与 `go test -json` 证据完整性校验。
- `internal/proc/`：统一跨平台子进程运行时（裁剪移植 MIT `gastownhall/gascity`，进程组/Job Object 回收、活动感知空闲超时与绝对上限、`CachedLookPath`）。
- `internal/workspace/`：Git 仓库探测、工作树隔离、洁净提交与只读 `ReadCommitDiff` 适配器。
- `internal/executor/`：可插拔无状态执行器接口、`Registry` 与内置 `claude`/`codex` 适配器。
- `internal/verifier/`：可插拔独立验收器接口与 `GoTestVerifier` 适配器。
- `internal/arch_test.go`：静态包依赖 DAG、`os/exec` 出口与 `go.mod` `replace` 护栏。
- `desktop/`：独立 Wails v3 桌面子模块与 `desktop/bridge` 薄适配层（仅导入 `internal/app` 与 `internal/workflow`）。
- `docs/adr/`：架构决策记录，按编号命名。
- `docs/specs/`：里程碑设计规格。
- `docs/project.md`：立项背景与阶段交付。

## 架构红线（渐进式披露与模块化插槽，见 ADR 0006）

- **禁止上帝包与双轨包袱**：严禁把工作树、执行器、验收器、进程控制、证据校验和主循环揉进单个包或超长函数；项目未发版前不保留已淘汰旧路径的双份执行逻辑，优先收敛为单一、干净、可维护的架构。
- **渐进式披露与单向依赖 DAG**：
  - 入口层（`cmd/dfs-flow`、`desktop/bridge`）只依赖 `internal/app` 及必要值类型，严禁穿透引用底层适配器包。
  - 编排层（`internal/app`）只依赖清晰接口（Ports）与纯领域状态机（`internal/workflow`），不硬编码具体执行器、验收器或 OS 细节。
  - 领域层（`internal/workflow`）保持纯内存零 I/O；叶子适配器包（`proc` / `workspace` / `executor` / `verifier` / `evidence`）职责单一、彼此正交、禁止反向依赖 `internal/app`。
  - 扩展新执行器、新验收器或新运行时能力时，必须通过插槽接口与注册表接入，不得直接修改核心编排主循环。
- **统一子进程出口**：重构落地后，所有外部子进程（Git / Agent CLI / Verifier）统一通过 `internal/proc` 启动，确保优雅取消、跨平台进程树回收与活动感知超时，业务包禁止散落裸调 `os/exec.Command`。
- **对标开源、不重复造脆弱轮子**：新增基础能力前先检索成熟开源方案；严禁从 AGPL-3.0 仓库复制代码。

## 依赖准入策略（务实分级评审制，见 ADR 0009，修订 ADR 0006）

1. **L1 标准库优先**：Go 标准库能清晰、简短表达且无脆弱底层绑定时优先使用标准库。
2. **L2 常规轻量库斟酌直引**：官方 `golang.org/x/*` 以及成熟小体量开源库（MIT / Apache-2.0 / BSD / ISC，维护活跃、传递依赖克制、无 CGO 或重型黑盒运行时）经人工评估性价比后可直接引入，不再在 `internal/arch_test.go` 硬编码模块名白名单。
3. **L3 重型或架构级依赖 ADR 审批**：引入重型框架、CGO 原生绑定、改变持久化/协议底座或带来显著传递依赖面的库，须先在 `docs/adr/` 论证必要性与替代方案。
4. **MIT 高内聚模块裁剪移植与红线**：若上游模块位于 `internal/` 或附带重型运行时，可裁剪移植并保留上游 MIT 声明与来源 commit SHA；严禁从 AGPL-3.0 仓库复制代码或使用未审视的 `replace` 指令。

## 编码与协作约定

- 流程阶段保持固定集合，不让模型决定任意转移。
- 验收以候选标识为准：只有对应标识的检查结果可以放行，标识变化必须重新验收。
- 不自动合并，不修改外部 Agent 的全局配置。
- 协议与规则单一真源在 `internal/app`：Envelope v1、`SuggestedAction`、日志/路径边界、Diff 构建与锁存活判定；CLI 与 `desktop/bridge` 只做参数解析与转发，不重复实现。
- `wb --json` 在成功与失败路径都向 `stdout` 输出单个合法 Envelope；`ok == false` 退出非 0，`stderr` 不重复打印错误文本。
- `internal/app.Service` 与全部叶子适配器不引入进程级全局可变状态（显式只读路径缓存除外），所有读写与锁按运行目录隔离。
- 文档与注释使用中文；代码标识符遵循 Go 惯例。
- 涉及架构方向的改动，先在 `docs/adr/` 增加或更新决策记录。
- 提交前运行 `dfs-cli run`（自动覆盖根模块与 desktop 子模块），不提交构建产物、运行输出目录或凭据文件。
