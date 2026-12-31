# `dfs-cli v5.5.0` 调研：跨会话缓存稳定性、CI 兼容性与窄 ACL 升级

> **基准日期**：`2026-12-31`
> **上游对象**：`ROM4n2/defensive-cli v5.5.0`（关闭 `#148`、`#149`）
> **相关 ADR**：[ADR-0016 外部 CLI 契约与窄 ACL](../adr/0016-external-cli-contract-and-acl.md)

## 1. 上游 `v5.5.0` 关键变更核查

通过 `gh api` 直接核对 `ROM4n2/defensive-cli@v5.5.0` 源码与本机实测：

| 议题 | 变更内容 | 本机实测验证 |
| --- | --- | --- |
| `#148` | `inspect --impact --json` 新增 `changed_env_keys`（仅键名）与 `removed_env_keys_count`；`[tests.cache]` 新增可选 `strict_env = true`，在哈希与测试子进程同时剥离未声明环境变量 | `dfs-cli inspect --impact --json` 返回 `schema_version: 1`、`modules: [".", "desktop-native"]`、`total_testable: 13`、`changed_env_keys: []`、`removed_env_keys_count: 0` |
| `#149` | 已存在 `.dfs.toml` 时，`dfs-cli inspect --toml` 输出 `# Advisory proposal only: existing .dfs.toml was preserved and not modified.` 只读建议且绝不覆写；新增 `dfs-cli version` 别名 | `dfs-cli version` → `dfs-cli 5.5.0`；`inspect --toml` 保留原 `.dfs.toml` 并给出检测结果与 `[BLOCK]`/`[NEXT]` 提示 |

## 2. GitHub CI `v4.2.1` 向后兼容性核查

`.github/workflows/ci.yml` 当前固定安装 Python 版 `defensive-cli@v4.2.1` 并运行 `dfs-cli check --mode ci`。直接核查 `ROM4n2/defensive-cli@v4.2.1` 的 `src/dfs_cli/config.py`：

- `load_config` 仅读取 `tests.command`、`tests.fast_command`、`gate.*`、`leak.extra_patterns`。
- **不会**因未知子表或键报错（未做 strict unknown-key reject）。
- 因此在 `.dfs.toml` 中新增 `[tests.cache]`（`strict_env = true`、`max_full_entries = 16`）对 CI `v4.2.1` **100% 向后兼容**，本次**无需**修改受保护的 `.github/workflows/ci.yml`（后续可单独立项评估是否将 CI 升至 Go `dfs-cli v5.5+`）。

## 3. Windows 下 `strict_env = true` 安全性审计

核查 `internal/reuse/strict_env.go` 与 `internal/reuse/env_fingerprint.go`（`v5.5.0`）：

1. **`MandatoryEnvKey`** 自动保留全部工具链与 CI 关键键：`GO*`、`CGO*`、`PYTHON*`、`PYTEST_*`、`CONDA_*`、`CC`、`CXX`、`CI`、`GITHUB_ACTIONS`、`TF_BUILD`、`BUILD_BUILDID`、`NODE_ENV`、`NODE_OPTIONS`、`NODE_PATH`、`VITEST`、`JEST_WORKER_ID`、`VIRTUAL_ENV`、`UV_PROJECT_ENVIRONMENT`、`TZ`、`LC_ALL`、`LANG`。
2. **`strictOSSafeKeys`** 自动保留 Windows/POSIX 基础运行键：`PATH`、`PATHEXT`、`HOME`、`USER`、`LOGNAME`、`USERNAME`、`TMP`、`TEMP`、`TMPDIR`、`XDG_*`、`SSL_CERT_*`、`SYSTEMROOT`、`WINDIR`、`SYSTEMDRIVE`、`COMSPEC`、`USERPROFILE`、`HOMEDRIVE`、`HOMEPATH`、`APPDATA`、`LOCALAPPDATA`、`PROGRAMDATA`、`PROGRAMFILES*`、`COMMONPROGRAMFILES*`、`OS`、`NUMBER_OF_PROCESSORS`、`PROCESSOR_ARCHITECTURE`。
3. **本仓测试环境变量排查**（`git grep os.Getenv`/`os.LookupEnv`）：
   - `DFS_EXEC_TEST_CHILD`、`GO_WANT_PROC_HELPER`、`PROC_HELPER_*`、`DFS_PTY_HELPER`、`DFS_INTERACTIVE_TOKEN` 均由测试代码自身注入子进程，不依赖宿主机外部环境。
   - `DFS_FLOW_CONFIG_DIR`、`DFS_FLOW_SESSIONS_DIR`、`OPENCODE_CONFIG_CONTENT` 在测试中按用例隔离。
   - 结论：启用 `strict_env = true` 无需额外声明 `env_keys` 即可覆盖本仓 Windows/Linux 全量测试，且能彻底消除 `ANTIGRAVITY_*`、`CLAUDE_*`、`WT_SESSION` 等会话噪声导致的 `agent_harness`/`other` 缓存失效回退。

## 4. 为何采用 `[tests.impact]` 自动模式而非 `[tests.scopes]`

- `dfs-cli inspect --schema` 明确 `[tests.scopes]` 会覆盖并**禁用**包级自动影响选择（`beats auto-impact`）。
- `dfs-cli v5.5.0` 在本仓已自动识别多模块 Go 联合图（`modules: [".", "desktop-native"]`，`total_testable: 13`）。
- 若手写 `[tests.scopes]` 将 `desktop-native/**` 拆开，修改根仓 `internal/app` 时反而需要额外维护 `shared_paths` 兜底规则。
- **决策**：本次 `.dfs.toml` 仅启用 `[tests.cache]`（`strict_env = true`、`max_full_entries = 16`），保留默认多模块 Go `auto` 影响图分析。

## 5. ADR-0016 窄 ACL 与原生 UI 扩展设计

- **L2 窄 ACL（`internal/app/dfs_cli_json.go`、`internal/app/dfs_cli.go`）**：
  - 新增包内未导出 wire struct `dfsImpactInspectJSONV1` 映射 `inspect --impact --json`（严格校验 `schema_version == 1`，不匹配 fail-closed 并不回退文本；老版本 CLI 不支持该 flag 时静默返回 `nil`）。
  - 映射为 Flow 自有 `DFSImpactInspectSummary` 挂到 `DFSRepoStatus.ImpactInspect`；`FallbackReason` 经 `redactHostPaths` 脱敏，`ChangedEnvKeys` 防御性剥离 `=` 后的值且最多保留 20 个键名。
  - `ExtractDFSTomlProposal` 识别并剥离 `v5.5.0` 的 `# Advisory proposal only:` 提示头至 `notice`。
  - `PreviewDFSToml` 在 `.dfs.toml` 已存在时保持默认不修改原文件（`ProposedContent == ExistingContent`），同时只读调用 `inspect --toml`（兼容多模块仓库退出码非零但输出有效建议块的场景），仅在内容不同时填充 `AdvisoryProposal`/`AdvisoryNotice`。
- **L4 原生 UI（`desktop-native/internal/views/`、`cmd/dfs-flow-native/wire_dfs.go`）**：
  - 在 DFS 弹窗新增「影响选择与缓存诊断」卡片，展示决策徽章（`全量缓存可复用` / `影响选择` / `回退全量`）、模式/模块/改动/选中统计、回退原因、变化环境键名及移除数量，以及启用 `strict_env = true` 提示。
  - 当 `.dfs.toml` 已存在且有只读建议模板时，提供「载入建议到草稿」（仍需用户显式点击「确认覆盖 .dfs.toml」）与「复制建议模板」。
