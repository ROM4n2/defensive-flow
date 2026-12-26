---
title: "ADR-0014: 迁往纯 Go MyGo 原生桌面工作台、Go 1.27 升级与 Wails 退场门禁"
date: 2026-12-26
status: accepted
decision-makers: ROM4n2
---

# ADR-0014：迁往纯 Go MyGo 原生桌面工作台、Go 1.27 升级与 Wails 退场门禁

> **演进关系**：本 ADR 承接 [FLOW-D1 / Issue #19](https://github.com/ROM4n2/defensive-flow/issues/19) 选型结论（**Go**），延续并演进 [ADR 0004](0004-desktop-workbench-and-shared-app.md)（桌面工作台与共享编排层）、[ADR 0009](0009-project-first-workbench-extensions-and-pragmatic-deps.md)（务实依赖分级）、[ADR 0011](0011-river-flow-parallel-tributaries-and-confluence.md)（形态甲河道并行支流与分级汇流）、[ADR 0012](0012-coordinator-containment-ephemeral-mcp-and-working-tree-diff.md)（协调者只读隔离、临时 MCP 与 Working-Tree Diff）及 [ADR 0013](0013-tiered-acceptance-checkpoint-and-authoritative-snapshot.md)（统一支流状态契约、分级验收与五层模块化红线）。分层与护栏见 [docs/architecture.md](../architecture.md)，选型实测见 [07-mygo-native-ui-feasibility.md](../research/07-mygo-native-ui-feasibility.md) 与 [2026-12-26-flow-d1-mygo-prototype-and-wails-baseline-design.md](../specs/2026-12-26-flow-d1-mygo-prototype-and-wails-baseline-design.md)。

## 1. 背景与问题陈述

`FLOW-D1 / #19` 已于 `2026-12-26` 在独立分支/工作树（`exp/mygo-proto` → `.worktrees/exp-mygo-proto`）完成 M1–M4 同机 Windows（`Microsoft Windows NT 10.0.26200.0`，`N=5`，`5/5 PASS`）发布构建对照与真窗人工验收（全部 Tier A 证据 `A = 13 | UNVERIFIED = 0`）：

| 维度 | Wails v3 + React 19（基线） | MyGo `v1.0.0-beta.16`（零补丁） | 实测结论 |
| --- | --- | --- | --- |
| 冷启动（至 `MainWindowHandle`） | `773.55 ms`（`745.35–850.46`） | **`93.83 ms`**（`92.38–106.55`） | 约 **8.2×** 提速 |
| 进程树（WebView2 计数） | `8` 进程（`6` 个 `msedgewebview2.exe`，`159.0.4402.78`） | **`1` 进程（`0` WebView2）** | 纯 Direct3D 11 零浏览器引擎 |
| Private Working Set | `109.38 MB`（`106.07–109.94`） | **`62.24 MB`**（`61.24–63.34`） | 显著降低 |
| Total Working Set | `404.15 MB`（`400.12–404.70`） | **`105.90 MB`**（`104.12–110.75`） | 约 **3.8×** 降低 |
| Commit | `412.53 MB`（`410.95–417.64`） | **`158.68 MB`**（`157.16–159.22`） | 约 **2.6×** 降低 |
| 构建耗时（暖 Go 缓存 / 增量） | `8,229 ms`（`vite` + `go build`）/ `893 ms` | `2,710 ms` / `898 ms`（完整 `mygo build -skip-installer` 冷 `12.2 s` / 暖 `4.5 s`） | 移除前端构建链路 |
| 前端 npm 依赖 | `18`（`13` runtime + `5` dev） | **`0`** | 消除 JS 生态维护面与 JSON IPC 镜像 |
| 体积参考（**非性能指标**） | `28,589,056 B`（~`27.3 MB`） | `20,716,032 B`（~`19.8 MB`） | 仅作记录 |

**口径披露**：Wails 采样时停留在加载了共享 `DFS_FLOW_CONFIG_DIR` 的默认首屏（尚未展开 2,324 行 Diff / 10,500 行日志 DOM），而 MyGo 启动即解析并挂载了全量 Diff 与万行日志，故 MyGo 的冷启动与内存优势为**保守下界**。

同时，无补丁 `v1.0.0-beta.16` 在 `CGO_ENABLED=0` 下打包成功，`go test -race ./...`（含 `ui.NewTester` 四视图与 `150%` DPI，`len(tt.Untracked()) == 0`、`len(tt.OwnedWrites()) == 0`）`12/12 PASS`，`--self-test` `PASS`（`70 ms`），Windows 真窗 HITL 验证中文 IME 组合/候选窗/提交取消与 OLE 粘贴（Alma `9506da8` 同类回归项）、冷启动流式 Markdown、多文件 Diff（`Split`⇄`Unified`）、万行日志、DPI 清晰度与整体交互手感均通过（唯一「重播流式」按钮无动态吐字现象已确认系原型 `chat_pane.go:33-42` 未重启定时器导致的 `prototype_bug`，非框架缺陷）。

基于上述实测，现有桌面架构存在三项可立即收敛的问题：
1. 持续维护 WebView2 运行时、18 个 npm 依赖与手写 TS 状态镜像（`sessionTypes.ts`、`hooks/snapshotReconciler.ts`）带来显著运行时开销与双实现漂移风险。
2. `FLOW-C1 / #11`（Diff/证据引用到草稿）与 `#26`（Agent 就绪/能力/配置来源诊断）的桌面 UI 已因 `#19` 选型而暂缓；若继续写在 Wails 上，迁往 MyGo 时必然返工重写。
3. 选型期实测暴露 [internal/workflow/snapshot.go](../../internal/workflow/snapshot.go#L168) 的 `StateDeltaEvent.PendingActions` 带 `omitempty`，导致显式空切片 `[]` 经 JSON 往返后会变成 `nil`。

## 2. 决策驱动因素

- **Zero-Patch Gate（零补丁铁律）**：严禁复刻 Alma（`v0.7.4`）维护 `2.62 MB` `third_party/mygo.patch` 的模式，确保升级可控。
- **单一真源（SSOT）与五层 DAG**：根 `go.mod` 保持零 GUI 依赖与零 `replace`；消除 TS/Go 双份状态调和逻辑与 `PendingActions` `omitempty` 线协议歧义。
- **禁止长期维护双正式 GUI**：迁移期 Wails 仅作 bugfix 冻结与兜底，新入口达到 100% 功能对等与验收后整块退场。
- **反上帝文件与渐进式披露**：新建 MyGo UI Go 文件执行软预算 `<= 250` 行、硬上限 `<= 350` 行，延续 `L0 → L1 → L2` 渐进式披露。
- **安全与人工闸门不变量**：严守不自动合并、`ExecutorExited != AcceptancePassed`、审批绑定当前 `candidate_sha`，且不在 UI 中自算验收通过或重派资格。

## 3. 备选方案

### 3.1 桌面模块隔离与演进方式

- **Option A（采纳）：独立 L3 子模块 `desktop-native/go.mod` 分波次迁移，Wails 冻结至 Wave M4 整块退场**
  - **优点**：MyGo 传递依赖（`purego`、`typesetting`、`circl`、`rpm`、`x/image` 等）完全隔离在 L3 子模块，根 `go.mod` 与 headless CLI 零污染；遵守 `internal/arch_test.go` 禁止根 `go.mod` `replace` 的护栏；`desktop/`（Wails）在迁移期保持生产可用与回退能力，至 Wave M4 一次性退场。
  - **缺点**：M1–M3 期间仓内短暂并存 `desktop/` 与 `desktop-native/` 两个桌面目录，需用 `PARITY.md` 与冻结纪律严格约束。
- **Option B（否决）：将 MyGo 直接引入根 `go.mod`（如 `cmd/dfs-flow-desktop`）**
  - **优点**：单模块构建，无需 `replace => ..`。
  - **缺点**：严重污染根模块与 CLI 的依赖图和构建体积，违背 ADR-0009 轻量分层原则。
- **Option C（否决）：永久保留 Wails v3 + React 19，或 fork/patch MyGo（Alma 模式）**
  - **优点**：保留 Wails 可免迁移成本；patch MyGo 可绕开任意上游问题。
  - **缺点**：维持 Wails 错失已实证的 8.2× 冷启动、~3.8× 总工作集下降与零 npm 收益；fork/patch MyGo 违反 Zero-Patch Gate 并引入高昂长期合并负担。

### 3.2 Go 工具链最低版本（`1.26.0` → `1.27.3`）

- **Option A（采纳）：Wave M0 全仓统一升级至 `go 1.27.3`**
  - **优点**：`go.mod`、`desktop/go.mod`（退场前）与 `desktop-native/go.mod` 工具链一致，直接复用 [.github/workflows/ci.yml](../../.github/workflows/ci.yml#L73) 既有 `go-version-file` 配置，避免标准库行为与编译器版本分叉（用户已于 `2026-12-26` 预批准）。
  - **缺点**：贡献者本机需安装 Go `1.27.3+`（本机已验证 `go1.27.4 windows/amd64`）。
- **Option B（否决）：根模块维持 `go 1.26.0`，仅 `desktop-native` 升至 `go 1.27.3`**
  - **优点**：根模块锁文件短期不变。
  - **缺点**：割裂 CI 与本地工具链，增加跨模块构建与测试矩阵复杂度。

### 3.3 权威快照增量调和（`ApplyStateDelta`）归属

- **Option A（采纳）：Wave M0 将纯函数 `ApplyStateDelta`、`CloneSnapshot` 与候选 SHA 审批失效逻辑收口至 L0 `internal/workflow/reconcile.go`，同步修复 `PendingActions` `omitempty`**
  - **优点**：消除 TS `snapshotReconciler.ts` 与 Go 原型 `internal/state/reconcile.go` 双实现漂移，L0 保持零 I/O，用共享 Golden Delta Vectors 同时约束 Go 与（退场前）TS 端。
  - **缺点**：Wave M0 需触及 L0 `internal/workflow` 并补齐回归测试。
- **Option B（否决）：继续将 `ApplyStateDelta` 留在 `desktop-native/internal/state`**
  - **优点**：不动根包。
  - **缺点**：延续双实现漂移风险，且 `StateDeltaEvent.PendingActions` 的 `omitempty` JSON 往返缺陷长期遗留。

## 4. 决策结论与分波次迁移路线（Wave M0–M4）

全面采纳 **3.1 Option A、3.2 Option A 与 3.3 Option A**；`.worktrees/exp-mygo-proto` 分支暂保留为实现参照直至 Wave M1 落地。迁移按 5 个可独立验收的波次推进（各波次动手前须另行 `dfs-plan` 锁定契约）：

| 波次 | 目标范围 | 退出门禁（Exit Gate） |
| --- | --- | --- |
| **Wave M0**（底座与护栏前置） | ① 全仓 `go 1.27.3` 升级（`go.mod`、`desktop/go.mod`、`desktop-native/go.mod`）并验证 CI `go-version-file`；② L0 `internal/workflow/reconcile.go` 收口纯函数 `ApplyStateDelta`、`CloneSnapshot` 与候选 SHA 失效逻辑，修复 [internal/workflow/snapshot.go](../../internal/workflow/snapshot.go#L168) `PendingActions` `omitempty` 歧义，并跑通共享 Golden Delta Vectors；③ 扩展 [internal/arch_test.go](../../internal/arch_test.go) 覆盖 `desktop-native`（禁穿透 L1 叶子包、禁 `os/exec`、**禁任何指向 MyGo 的 `replace`——机械化 Zero-Patch Gate**）；④ 脚手架 `desktop-native/go.mod`（固定 `github.com/egoist/mygo v1.0.0-beta.16`，`tool github.com/egoist/mygo/cmd/mygo`）与 `desktop-native/PARITY.md`。 | `dfs-cli run` 与 CI 三条泳道全绿；L0 单测覆盖 Golden Vectors 与空 `PendingActions` 往返；机械护栏生效。 |
| **Wave M1**（主河道与会话核心闭环） | 迁移 `Sidebar`、`ProjectHome`、`CoordinatorChat`、`RiverStreamMap`、`ComposerWithCompletion`、`ExecutionProcessBar`、`BranchProposalCards` 与窗口关闭确认弹窗（`desktop/main.go` 语义：活动步骤中止与 `CancelAllAndWait`）。规避原型瑕疵：流式重播须真正重启定时器并复位滚动位置；严禁在 `ui.Dynamic` 构建期内写信号。 | `ui.NewTester` + `-race` 全绿（`len(tt.Untracked()) == 0`、`len(tt.OwnedWrites()) == 0`）；新建 UI Go 文件 `<= 250` 行软预算（硬上限 `<= 350`）。 |
| **Wave M2**（检查器、Diff、独立验收、交接与 `#11`） | 迁移 `RightInspector`、`DiffViewerTab`（`editor.DiffView` `Split`⇄`Unified`、单文件安全回滚、PR 式对比）、`GitGraphTab`、`FilesSummaryTab`、`AcceptanceSpecCard` / `AcceptanceEvidenceDrawer`、`HandoffPreviewModal` / `TributaryHandoffAction`、`GuardApprovalBanner`、`RecoveryActionBanner`；选定万行日志组件（只读 `editor` 或支持多行拖选列表）；**直接在原生 UI 落地 `FLOW-C1 / #11`（Diff/证据引用到草稿）**。 | 对齐全部 A1/B1/B2/B3 语义；覆盖候选 SHA 失效、旧 `attempt_id` 丢弃、`ExecutorExited != AcceptancePassed` 与零自动合并。 |
| **Wave M3**（Agent 诊断 `#26`、命令面板、设置与发布打包） | 迁移 `AgentsView`（**直接在原生 UI 落地 `#26` Agent 就绪/能力/配置来源诊断**）、`SettingsModal`、`CommandPalette`、`TopBanners`；接通 `CGO_ENABLED=0 go tool mygo build`、`--self-test`、`windows-latest` CI 泳道并核销 `desktop-native/PARITY.md` 至 100%。 | `PARITY.md` 100% 勾选；Windows 打包与 `--self-test` 在 CI 稳定通过；真窗回归清单全绿。 |
| **Wave M4**（Wails 整块退场） | 硬退场门禁满足后，**单个 PR** 整块移除 Wails/React（`desktop/frontend/`、Wails 入口、`internal/frontend_css_test.go` 与对应 CI 步骤），收敛为唯一正式桌面入口，并在 [internal/arch_test.go](../../internal/arch_test.go) 增补 Wails 退场防回归护栏。 | `PARITY.md` 100% + Windows 真窗 HITL（IME/OLE/DPI/关闭取消/断线重同步/零自动合并）+ CI 全绿后执行退场。 |

**并行与范围关系**：`FLOW-C3 / #12` 与 `FLOW-C4 / #15` 与桌面框架解耦，可继续独立并行推进；`FLOW-C2 / #16` 仅在真实交互终端卡点时经 `TerminalPort` 触发；`FLOW-D2 / #20`（Android 伴侣）仍属 Wave 4 P3，不纳入本 ADR 范围。

## 5. 影响、权衡与机械合规护栏

- **正面影响**：
  - 实测冷启动提速约 8.2×、Total Working Set 降低约 3.8×、Commit 降低约 2.6×，彻底去除 `msedgewebview2.exe` 子进程树与 `18` 个 npm 依赖。
  - L3 进程内直调 L2 `internal/app` 与 L0 `internal/workflow`，消除 JSON IPC 胶水与 TS/Go 双份状态镜像。
  - `#11` 与 `#26` UI 直接在原生底座实现，避免在即将退场的 Wails 前端上写两遍界面。
- **负面影响与缓解**：
  1. **MyGo Beta 演进波动与已知开放 Issue**（`#4234` 跨屏混合 DPI、`#4132` 托盘隐藏未释放 SwapChain、`#4580` Windows UIA 角色英文硬编码、`#4487` `TabPanel` 嵌 `ui.Row` 闪退、`#1471` 虚拟列表长富文本回收丢选区、`#4386` 触控板待机后停摆）：
     - *缓解*：严格 Zero-Patch Gate + 固定版本号 + 继续用 `ui.Segmented` 规避 `#4487` + 每次依赖升级前强制通过 `ui.NewTester`（`len(tt.Untracked()) == 0`）与 Windows IME/Diff/Markdown 真窗回归；Wave M4 前保留 Wails 作兜底。
  2. **迁移期短暂双桌面目录并存（Wave M1–M3）**：
     - *缓解*：Wails 冻结为仅修阻断性 Bug（不接新 UI 需求），以 `PARITY.md` 100% 为唯一硬退出条件并在 Wave M4 整块删除。
  3. **当前实测仅覆盖 Windows**：
     - *缓解*：在 Fog of War 中明确隔离 macOS/Linux 原生验收，不将 Windows 小样夸大为全平台结论。
  4. **Go `1.27.3` 最低版本门槛提升**：
     - *缓解*：Wave M0 同步验证 CI `go-version-file` 全泳道可用性，避免本地/远端版本错位。
- **机械合规护栏**：
  - `internal/arch_test.go`：守护 `desktop-native` 零 L1 叶子穿透、零 `os/exec`、零 MyGo `replace`（机械化 Zero-Patch Gate），并在 Wave M4 后守护 Wails 退场。
  - `desktop-native` 测试套件：`go test -race ./...` + `ui.NewTester` 断言 `len(tt.Untracked()) == 0` 与 `len(tt.OwnedWrites()) == 0`。
  - 发布校验：`CGO_ENABLED=0 go tool mygo build` + `--self-test` + `desktop-native/PARITY.md` 核销 + `dfs-cli run`。

## 6. 六点模块化核查（`docs/architecture.md` §6）

1. **DAG 与叶子正交**：`desktop-native` 归属 L3 入口层，仅导入 L2 `internal/app` 与 L0 `internal/workflow`，禁穿透 L1；L1 零改动。
2. **反上帝文件预算**：UI 按面板/状态拆至 `desktop-native/internal/{state,views}/`，新建 Go 文件遵循 `<= 250` 行软预算、`<= 350` 行硬上限；不向现有监控清单文件堆新逻辑。
3. **扩展插槽复用**：仅消费现有 `internal/app` 服务端口（`SubscribeStateEvents`、`GetSessionSnapshot`、`WorkbenchExtensionRegistry`、`TerminalPort` 等），不新建并行工作流引擎。
4. **业务逻辑解耦**：`ApplyStateDelta` 收口至 L0，闸门/验收裁定保留在 L1/L2，UI 只做权威投影与意图派发。
5. **渐进式披露**：默认河道保持静默极简，按 `L0 汇总徽章 → L1 逐条清单/Diff → L2 日志/产物深钻` 展开。
6. **开源复用前置门禁**：复用 MyGo 内置 `ui.Split`、`ui.List`、`ui.Segmented`、`ui.Dynamic`、`ui/markdown.Stream`、`ui/editor.DiffView`、`ui.NewTester`，零额外第三方渲染库。

## 7. 四类已知缺陷前置核查（Known Defect Classes Pre-Check）

1. **错误分类宽度**：持久化与渲染错误明确区分 `framework_defect`（MyGo 本身缺陷，最小复现 + 上游查重）、`ui_bug`（如原型 `chat_pane.go` 重播缺陷）与 `env_gap`，保留原始错误与退出码，严禁吞错。
2. **取消上下文清理**：窗口关闭、订阅解除与流式喂入停止均采用独立非取消清理路径与幂等 `Close()`；全部后台事件更新严格经 `ui.Current().Post` 投递至 UI 主线程（遵守 MyGo `#4496` 约束）。
3. **进度语义**：流式进度、日志行数、`state_version` 与验收 `passed/total` 一律展示绝对权威值，断线重连/重开后读数准确。
4. **同一规则双实现**：Wave M0 立即将 `ApplyStateDelta` 与 `PendingActions` `omitempty` 语义收口至 L0 `internal/workflow`，消除 TS/Go 双实现漂移。

## 8. Fog of War 与非目标（Out of Scope）

- **Fog of War（待后续波次揭盲）**：
  - macOS / Linux 原生 UI、字体回退、IME 与打包验收表现；
  - NSIS 安装器与便携 `.exe` 的终端分发体验取舍；
  - MyGo `v1.0.0` GA 正式版相对 `beta.16` 的 API 变更幅度；
  - 万行日志最终选型（只读 `editor` 多行拖选 vs 可选虚拟列表）。
- **明确非目标（Out of Scope）**：
  - 不重写 L0–L2 后端编排、独立验收与权限守卫逻辑；
  - 不引入 Node sidecar、远程中继或自建 harness（Alma 模式）；
  - 不纳入 `FLOW-D2 / #20` Android 伴侣端；
  - 不 fork 或给 `egoist/mygo` 打任何源码补丁。

## 9. 参考与证据分级

- **Tier A（仓内源码与实测，`2026-12-26`）**：
  - [07-mygo-native-ui-feasibility.md](../research/07-mygo-native-ui-feasibility.md)（`A = 13 | UNVERIFIED = 0`）
  - [2026-12-26-flow-d1-mygo-prototype-and-wails-baseline-design.md](../specs/2026-12-26-flow-d1-mygo-prototype-and-wails-baseline-design.md)
  - [docs/architecture.md](../architecture.md)、[internal/arch_test.go](../../internal/arch_test.go)、[internal/workflow/snapshot.go](../../internal/workflow/snapshot.go#L160-L170)、[.github/workflows/ci.yml](../../.github/workflows/ci.yml#L73-L126)
  - [desktop/main.go](../../desktop/main.go)、[desktop/frontend/package.json](../../desktop/frontend/package.json)、[desktop/frontend/src/hooks/snapshotReconciler.ts](../../desktop/frontend/src/hooks/snapshotReconciler.ts#L31-L97)
  - 外部一手源：`github.com/egoist/mygo@v1.0.0-beta.16`（`2026-12-25`）、`github.com/yetone/alma` `desktop-native`（`2026-12-26`）
- **Tier B（路线与派工索引，`2026-12-26`）**：
  - [Issue #19](https://github.com/ROM4n2/defensive-flow/issues/19)、[Issue #21](https://github.com/ROM4n2/defensive-flow/issues/21)
