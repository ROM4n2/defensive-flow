# 项目协作规则

## 项目概况

- 模块路径：`github.com/ROM4n2/defensive-flow`
- 语言：Go 1.26，根模块遵循 ADR-0009 务实分级依赖策略（标准库优先；官方 `golang.org/x/*` 与经评估的轻量 MIT/Apache-2.0/BSD/ISC 库可直引）；`desktop/` 为独立子模块
- 定位：面向个人开发者的**对话式协调者多 Agent 工作台**（见 ADR-0010/0011）。前台为形态甲「河道并行支流与分级汇流」（主河道 + 非阻塞隔离支流 + 静默 Verifier + L0/L1/L2 汇流），底层 `Project -> Session -> Workspace` 预留 ADE 扩展底座；旧硬状态机与防造假校验已降级退场。

## 常用命令

- 全量验收（自动覆盖根模块与 desktop 子模块，生成 Stop 回执；需 dfs-cli ≥ 4.3.3）：`dfs-cli run`
- 运行根模块测试：`go test ./...`
- 运行桌面桥接测试：`dfs-cli run ./desktop/bridge`（或 `cd desktop && go test -count=1 ./...`）
- 工作台流程：`go run ./cmd/dfs-flow wb <repo|init|inspect|confirm|step|diff|logs|deliver|return|unlock> ...`
- 统一协议入口：`go run ./cmd/dfs-flow wb inspect --dir <运行目录> --json`

## 目录职责

- `cmd/dfs-flow/`：CLI 唯一入口与 `wb` 子命令实现；`wb --json` 统一输出 Envelope v1。
- `internal/app/`：CLI 与桌面端共享的应用编排层（协议封套、`SuggestedAction`、会话/支流协调、项目注册 `projects.go`、草稿 `draft.go`、扩展插槽、诊断日志 `diaglog.go`、锁/Diff/Ports 注入与原子持久化）。
- `internal/workflow/`：（冻结待退场，ADR-0010）纯内存阶段与闸门状态机。
- `internal/evidence/`：（可选安全带，ADR-0010）任务契约解析与证据校验工具。
- `internal/proc/`：统一跨平台子进程运行时（裁剪移植 MIT `gastownhall/gascity`，进程组/Job Object 回收、活动感知空闲超时与绝对上限、`CachedLookPath`）。
- `internal/workspace/`：Git 仓库探测、工作树隔离、洁净提交与只读 `ReadCommitDiff` 适配器。
- `internal/executor/`：可插拔执行器接口、`Registry` 与内置 `claude`/`codex`/`acp` 适配器（按 ADR 0010 演进为有状态会话运行时：ACP 长连接复用 + CLI `resume` 与探测缓存）。
- `internal/verifier/`：可插拔独立验收器接口与 `GoTestVerifier` 适配器（可选触发，非前台阻塞门禁）。
- `internal/arch_test.go`：静态包依赖 DAG、`os/exec` 出口与 `go.mod` `replace` 护栏。
- `desktop/`：独立 Wails v3 桌面子模块与 `desktop/bridge` 薄适配层（仅导入 `internal/app` 与 `internal/workflow`）。
- `docs/adr/`：架构决策记录，按编号命名。
- `docs/specs/`：里程碑设计规格。
- `docs/research/`：业界多 Agent UI/UX、开源运行时与本项目「河流汇流」模型常驻调研知识库（入口路由表 `docs/research/README.md`）；涉及 UX/架构/选型决策先查路由表，避免重复调研。
- `docs/roadmap.md`：演进路线图与发散点子沉淀池（M5/M6 节奏、Backlog 与上游 `dfs-cli` Issue 跟踪）。
- `docs/project.md`：立项背景与阶段交付。

## 架构红线（渐进式披露与模块化插槽，见 ADR 0006 & ADR 0010）

- **对话优先与零 Hook 污染（ADR-0010/0011）**：以流式对话与河道支流为主，不将后台审计暴露为强制打卡；交接用轻量摘要、`@<tribID>` 与隔离 Worktree，严禁 Hook/Skill 污染模型上下文。
- **前端流式与轻交互（ADR-0011）**：Markdown 用 `remend` + `marked.lexer`（`React.memo` 缓存）+ `react-markdown`；反馈用 `sonner`；`/` 与 `@` 复用 `cmdk`。禁用 Tailwind `streamdown` 与 JS 定时器打字机。
- **有状态会话优先（ADR 0010）**：优先复用长驻 ACP 会话或 CLI `resume` 与一次性探测缓存，避免每轮冷启动子进程与丢失上下文。
- **旧硬状态机冻结（ADR 0010）**：`internal/workflow` 硬闸门与 `task.json` / `spec_sha256` 冻结路径仅维持过渡期可编译，不再堆叠补丁；M6 整块清理。
- **禁止上帝包与双轨包袱**：严禁揉成单包或超长函数，未发版前优先收敛为单一架构。
- **渐进式披露与单向依赖 DAG**：
  - 入口层（`cmd/dfs-flow`、`desktop/bridge`）仅依赖 `internal/app` 及值类型，禁穿透底层包。
  - 编排层（`internal/app`）依赖接口（Ports）与纯领域层，不硬编码适配器或 OS 细节。
  - 领域层（`internal/workflow`）零 I/O；叶子包（`proc`/`workspace`/`executor`/`verifier`/`evidence`）职责单一、禁止反向依赖 `internal/app`。
  - 扩展新执行器、验收器或运行时能力须经插槽与注册表接入。
- **统一子进程出口**：外部子进程（Git/Agent/Verifier）统一经 `internal/proc` 启动，禁裸调 `os/exec.Command`。
- **开源复用前置门禁（OSS Reuse Gate）**：协议层（MCP/ACP/JSON-RPC/SSE）、解析与渲染（Diff/Markdown/高亮）及可复用 UI/运行时，动手前须经 `go list`/`pnpm view`/`context7` 核查并在 ADR/计划附**「开源依赖复用核查表」**；严禁借“标准库优先”手搓脆弱协议栈或正则解析器，严禁从 AGPL-3.0 复制代码。

## 依赖准入策略（ADR 0009）

1. **L1 标准库优先（仅限胶水与薄编排）**：标准协议与复杂解析/渲染组件优先复用成熟开源库。
2. **L2 常规轻量库直引**：官方 `golang.org/x/*` 与维护活跃、无 CGO、传递依赖克制的 MIT/Apache-2.0/BSD/ISC 库经评估后直引。
3. **L3 重型/架构级依赖 ADR 审批**：重型框架、CGO 原生绑定或变更底座须先在 `docs/adr/` 论证。
4. **MIT 裁剪与红线**：裁剪移植须保留 MIT 声明与来源 commit SHA；禁 AGPL-3.0 复制与未审视 `replace`。

## 编码与协作约定

- 默认轻量安全底线：写操作在隔离 Git Worktree 中进行、绝不自动合并、不修改外部 Agent 的全局配置。
- 能跑通优先：防造假、严格 commit SHA 验收与不可变证据链退居按需启用的后台安全带（待真实观察到 Agent 脱离沙箱或 Worktree 越界后再按需强化），不作为前台默认门槛。
- 协议与规则单一真源在 `internal/app`：Envelope v1、`SuggestedAction`、日志/路径边界、Diff 构建与锁存活判定；CLI 与 `desktop/bridge` 只做参数解析与转发，不重复实现。
- `wb --json` 在成功与失败路径都向 `stdout` 输出单个合法 Envelope；`ok == false` 退出非 0，`stderr` 不重复打印错误文本。
- `internal/app.Service` 与全部叶子适配器不引入进程级全局可变状态（显式只读路径缓存除外），所有读写与锁按运行目录隔离。
- 文档与注释使用中文；代码标识符遵循 Go 惯例。
- 调研先查表：开展 UI/UX、多 Agent 协作或运行时选型前先查阅 `docs/research/README.md`，仅对新增盲区或版本变动做增量调研并回填。
- 涉及架构方向的改动，先在 `docs/adr/` 增加或更新决策记录。
- 提交前运行 `dfs-cli run`（自动覆盖根模块与 desktop 子模块），不提交构建产物、运行输出目录或凭据文件。
