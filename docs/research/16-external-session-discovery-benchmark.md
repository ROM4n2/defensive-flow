# L2 外部近期会话自动发现与接力：同行实现与依赖调研

> 基准日期：`2027-01-01` | 定位：为 Backlog #10（L2 外部近期会话发现与一键接力）固化同行实践、上游存储陷阱、Go 生态依赖核查与本次加固依据。

## 1. 同行实现与本机格式实测

| 对象 | 存储 / 发现方式 | 关键发现与上游坑点 |
| --- | --- | --- |
| **`yetone/alma`**（Go / MIT） | 内部 `pastsessions.go` / `pastagy.go` / `agyhistory.go` 自写薄解析器，**0 第三方会话解析依赖** | 将“只读发现/浏览”与“显式导入/接力”解耦；对 `cwd` 规范化与超长行做容错保护 |
| **Codex CLI**（本机 `~/.codex/`） | `sessions/YYYY/MM/DD/rollout-*.jsonl` + `session_index.jsonl`（`id`, `thread_name`, `updated_at`）+ `state_5.sqlite` | 1) Windows 上 `cwd` 常带 `\\?\` 长路径前缀；2) 头部常含超 64KB 的 `additional_tools` 大行；3) `session_index.jsonl` 标题比启发式扫前 32 行更稳定 |
| **Claude Code**（本机 `~/.claude/projects/`） | `<encoded-dir>/<uuid>.jsonl`（事件真源）+ 可选 `sessions-index.json` | 社区存在著名的 `sessions-index.json` **Ghost Session** 失步 bug（本机部分目录缺失该索引），应直接扫 `.jsonl`；单行常含超大 base64 图片/工具输出 |
| **CodeBuddy**（本机 `~/.codebuddy/projects/`） | `<encoded-dir>/<uuid>.jsonl`（含 `ai-title`）+ `*.file-rollback.ndjson` | 需跳过 `.file-rollback.ndjson`；之前探针已确认 `codebuddy --acp` 声明 `LoadSession: true` |
| **Copilot CLI**（本机 `~/.copilot/`） | `session-state/<uuid>/`（锁文件）+ `session-store.db` | 之前探针已确认 `copilot --acp` 原生声明 `SessionCapabilities: {List, Close}` 与 `LoadSession: true`，优先走已有 ACP `ListSessions` |

## 2. Go 生态依赖评估（结论：0 新增依赖）

| 候选依赖 | 协议 / 性质 | 结论 |
| --- | --- | --- |
| `github.com/randalmurphal/llmkit` | 个人综合工具箱（含 `fsnotify` 等） | **不引入**：传递依赖重、仅覆盖 Claude/Codex、不含 CodeBuddy/Copilot |
| `github.com/kylesnowschwartz/tail-claude` | MIT / ~150 stars（Bubble Tea TUI） | **不引入**：仅支持 Claude Code，为 ~100 行 JSONL 解析引入整棵 TUI 依赖树不划算 |
| `github.com/ezyyeah/codex-export` | 独立 CLI 工具 | **仅参考**：非库设计 |
| `modernc.org/sqlite` | BSD-3-Clause（纯 Go 无 CGO） | **暂不引入**：显著增大体积与编译耗时；当前 Codex/Claude/CodeBuddy 均可直读 JSONL，Copilot 可走 ACP `ListSessions`（仅未来需扫 Antigravity `conversations/*.db` 时再评估） |

## 3. 本次 L2 加固项（防踩坑）

1. **超长行不中断**：`internal/app/external_sessions.go` 将 `bufio.Scanner` 替换为有界 `bufio.Reader.ReadSlice('\n')`，遇到超过 64KB 的单行（如 `additional_tools` 或 base64 图片）时丢弃该行并继续扫描后续行。
2. **Windows `\\?\` 路径规范化**：`normalizeRepoCompareKey` 剥离 `\\?\` / `//?/` / `UNC` 前缀后再比较仓库根路径。
3. **优先读取 Codex 索引**：新增只读 `loadCodexSessionIndex`，优先用 `~/.codex/session_index.jsonl` 的 `thread_name` 与 `updated_at` 补齐标题与排序时间。
4. **非静默接力与回退告警**：
   - `AttachRemoteACPSession` 在本地会话初始化一条轻量的提示消息（标明绑定的 `ProfileID` 与 `ProviderSessionID`，提示不会修改外部全局配置或原文件）。
   - `internal/executor/acp_containment.go` `openOrResumeACPSession` 在 `ResumeSession` 失败且 `LoadSession` 可用时继续尝试 `LoadSession`；若仍失败回退 `NewSession`，则记录 `resumeWarning` 并在 `session_runtime_open.go` 写入诊断日志与发出 `EventWarning` 事件。
