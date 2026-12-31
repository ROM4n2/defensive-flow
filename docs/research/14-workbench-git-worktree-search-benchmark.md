# 工作台 Git 分支/Stash、Worktree 生命周期与跨会话检索对标调研（Wave D）

> 基准日期：`2026-12-31` | 定位：记录 `yetone/alma`（最新至 `401bc88`）、Conductor 与成熟 Go 开源库核查结论，支撑大文件拆解、`#62` 压缩结果卡片以及 Git 分支/Stash、Worktree 安全清理、跨会话全文搜索零新增依赖落地。前置宪章见 [docs/architecture.md](../architecture.md)。

## 1. 同类工程借鉴（Tier A，仅借语义与结构，零源码拷贝）

| 能力域 | 借鉴来源 | 采纳机制与防踩坑 |
| --- | --- | --- |
| 分支切换与新建（Find-or-Create） | `yetone/alma` `desktop-native/internal/app/artifacts_git_branch.go`（MIT） | 顶部胶囊展示当前分支 + `↑ahead ↓behind`；单一搜索输入框支持「匹配本地分支直接切换，否则创建新分支」；本地/远端分组过滤复用 `controller.FilterBranches`（`sahilm/fuzzy`） |
| 暂存栈（Stash） | Git 标准语义 + `workspace.GitManager` | 复用 `internal/proc` 唯一出口；严格校验 `^stash@\{\d+\}$` 防参数/引用注入；删除 (`drop`) 前弹 `ui.AlertDialog` 二次确认；无变动时拒绝空 push |
| Worktree 生命周期清理 | `yetone/alma` `desktop-native/internal/herdr/worktree_list.go`（MIT）+ Conductor | 结构化拒绝码（`main_worktree` / `active_tributary` / `locked` / `dirty` / `outside_repo`）；主工作区、运行中支流、锁定 Worktree 硬禁用清理；脏 Worktree 须经二次确认才 `--force`；仅对 `dfs/wb-*` 支流分支允许随强删清理，保护用户普通分支 |
| 跨会话全文检索 | `yetone/alma` `desktop-native/internal/app/palette.go`（MIT） | `searchSeq` + `context.CancelFunc` 取消过期扫描防竞态；命中显示仓库、会话、泳道（主河道/支流）、发送者、命中次数与 ~140 rune 脱敏摘要；跳转直达对应会话/泳道并联动 `Ctrl+F` |
| 原生压缩结果卡片（`#62`） | `yetone/alma` `desktop-native/internal/app/cp_inline.go`（MIT）+ `docs/research/13` | 在压缩轮回复内直接展示 5 终态徽章、`权威状态与权限边界已保留`、拦截写入次数、工作树漂移告警与默认折叠的摘要（明确提示仅作可观测参考，不构成授权凭据） |

## 2. Go 开源依赖准入审计（结论：`0` 新增依赖）

| 候选库 | 结论 | 原因 |
| --- | --- | --- |
| `go-git/go-git` | **拒绝** | 关联工作树（linked worktree）与 `git stash` 支持存在缺口且引入 ~35 个传递依赖；仓内 `internal/workspace.GitManager`（基于 `internal/proc` + `git --no-optional-locks`）已完整稳定 |
| `blevesearch/bleve` | **拒绝** | 个人本地百级会话量级下引入磁盘全文索引带来写锁、崩溃重建与包体积负担；采用可取消有界扫描（默认 50、上限 100）+ 既有 `sahilm/fuzzy@v0.1.3` 即可亚秒响应且零索引污染 |
| `internal/app/diaglog.go` 脱敏真源 | **复用** | 跨会话搜索摘要与导出 Markdown 压缩块全部复用 `redactHostPaths` + `RedactSensitiveText`，零规则复制 |
| `egoist/mygo@v1.0.0-beta.19` 原生控件 | **复用** | `ui.Popover`、`ui.Dialog`、`ui.AlertDialog`、`ui.ShortcutText`、`ui.TextInput`，零自造弹层 |

## 3. 立项前置六点模块化核查

| 核查项 | 落地设计 |
| --- | --- |
| 1. DAG 与叶子正交 | L1 `workspace/{git_branch_stash,worktree_manage}.go` → L2 `app/{git_branch_stash,worktree_manage,session_search}.go` → L3 `controller/{git_branch_stash_ctrl,session_search_ctrl}.go` → L4 `views/{compaction_card,diff_branch_popover,diff_stash_popover,worktree_modal,session_search_modal}.go` |
| 2. 反上帝文件预算 | 前置拆解 `acp.go`/`session_runtime.go`/`tributary_exec.go`/`session.go` 并锁死 Rule 13 棘轮；`desktop-native/**/*.go` 严守 `<= 350` 行 |
| 3. 扩展插槽复用 | 命令面板复用 `coreWorkbenchManifest().Commands`；分支过滤复用 `controller.FuzzyRankIndices`；安全脱敏复用 `sanitizeExportText` |
| 4. 业务逻辑解耦 | 拒绝码判定、支流活跃态交叉比对、脱敏摘要与排序全部收口在 L1/L2 纯函数与服务层 |
| 5. 渐进式披露 | 分支与 Stash 收在 Diff 顶栏 `Popover`；Worktree 与跨会话搜索收在 `Dialog`；压缩摘要默认折叠 |
| 6. 开源复用前置门禁 | **`0` 新增依赖**，根 `go.mod` 与 `desktop-native/go.mod` 保持零变更 |
