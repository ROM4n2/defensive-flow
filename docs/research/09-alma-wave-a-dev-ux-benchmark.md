# Alma 对标 Wave A：高频开发体感优化与零新增依赖复用核查

> 基准日期：`2026-12-31` | 定位：面向 `dfs-flow` 原生 MyGo 桌面工作台（[ADR-0014](../adr/0014-mygo-native-desktop-migration.md) / [ADR-0015](../adr/0015-acp-first-native-agent-shell.md)）的四项 P0 高频开发痛点对标与 OSS/仓内依赖复用核查。前置架构约束见 [docs/architecture.md](../architecture.md)。

## 1. 对标对象与版本核查（Tier A）

| 对象 | 版本 / 许可证 | 核查范围 |
| --- | --- | --- |
| `yetone/alma` (`desktop-native/`) | `main`（`2026-12-30` 快照），MIT | `hdc_queue_edit.go`、`cmp_paste_once.go`、`w5_codeblock.go`、`ux31_approval_notify.go`（仅借鉴交互语义与边界防护，零代码拷贝） |
| `egoist/mygo`（仓内 `desktop-native/go.mod`） | **`v1.0.0-beta.19`**（已为上游最新，MIT，零补丁） | `TextAreaElement.OnPaste`、`Clipboard.ReadImage`/`ReadFiles`、`Window.OnFileDrop`、`ui.DecodeImage`、`ui/markdown.Options`（`CodeLink`/`OnLink`/`LinkMenu`/`PreserveLineBreaks`/`DefaultCodeBlock`）、`mygo.NewNotification`、`Window.IsFocused`/`Restore`/`Focus`/`FlashFrame`/`SetProgressBar` |
| `coder/acp-go-sdk`（仓内根 `go.mod`） | **`v0.20.0`**（已为上游最新，MIT） | `acp.ImageBlock`、`acp.ResourceLinkBlock`、`PromptCapabilities.Image` |

**复用结论：Wave A 全部 4 项 P0 能力实现为 `0` 新增 Go 依赖（根 `go.mod` 与 `desktop-native/go.mod` 零变更）。**

## 2. 四项 P0 能力对标矩阵与踩坑吸收

### A1. 流式回复期间的「排队追问队列」（Follow-up Queue）

- **痛点**：当前 `composer.go` 在发送期间直接拦截回车并隐藏发送动作，跑长工具时想补充约束或衔接下一步只能干等或强行中止。
- **Alma 经验吸收**（`hdc_queue_edit.go`）：支持将待发消息回填编辑（「编辑」弹回草稿与附件，绝不丢失）；遇到上一轮出错、取消或待审批时**暂停自动出队**防误发。
- **落地契约**：纯 L3/L4 按 `sessionID:laneID` 隔离队列（单泳道上限 `8` 条），仅在本轮正常完成且无待审批权限请求时自动出队下一条；删除会话时同步清理对应队列。

### A2. 多模态输入：剪贴板截图粘贴（`Ctrl+V`）+ 文件/图片拖放

- **痛点**：目前 ACP `Prompt` 仅发送 `acp.TextBlock`，未监听 `win.OnFileDrop` 或 `ta.OnPaste`；报 UI 缺陷截图或贴日志只能手动存盘再粘路径。
- **Alma 经验吸收**（`cmp_paste_once.go`）：同内容粘贴在 `400ms` 窗口内按 **SHA-256 去重**，避免菜单 Paste 与快捷键双路由生成重复附件芯片。
- **落地契约**：
  - L0 定义 `PromptAttachment`（`Data []byte` 标记 `json:"-"`，严禁将 base64 写入会话 JSON）与轻量 `AttachmentSummary`（仅存种类、名、MIME、相对路径与大小）。
  - L1 探测 `PromptCapabilities.Image` 写入 `SessionControlsSnapshot.ImageInputSupported`；支持时发 `acp.ImageBlock`，不支持时降级为 `acp.ResourceLinkBlock` / 文本提示；普通文件统一发 ACP 基线 `acp.ResourceLinkBlock`；CLI 候补仅附路径与摘要文本。
  - L4 复用 MyGo `ta.OnPaste`、`mygo.Clipboard.ReadImage`/`ReadFiles`、`win.OnFileDrop` 与 `ui.DecodeImage`（按附件 ID 缓存缩略图），单轮上限 `6` 个附件、单图上限 `8 MiB`。

### A3. 对话区 Markdown 工程交互：路径一键跳右侧检查器 + 代码块复制

- **痛点**：当前 `UIState.MDOptions` 为空值，回复里的 `` `internal/app/session.go:142` `` 不可点击定位，软换行/链接菜单未接入，代码块未充分利用 MyGo 原生默认渲染。
- **复用结论**：直接启用 MyGo `v1.0.0-beta.19` 内置 `markdown.Options`（`PreserveLineBreaks: true`、`CodeLink`、`OnLink`、`LinkMenu`），并保持 `CodeBlock: nil` 直接复用内置 `markdown.DefaultCodeBlock`（含语法高亮、语言标签与复制按钮），不自造代码块 UI。
- **路径安全**：在 L3 统一 `controller.ResolveRepoFileLink`（支持 `path:line` / `path:line:col` / `path#Lline`、保留 Windows 盘符、拦 `http/https/mailto`、防越界遍历仓库外、校验常规文件存在），`wire_terminal_pane.go` 一并复用以消除重复逻辑。

### A4. 后台完成 / 待审批 / 待人工接管的 OS 原生通知 + 任务栏提醒

- **痛点**：并行支流运行期间切到 IDE/浏览器时，仅有应用内侧栏徽章，窗口在后台感知不到待审批、L2 阻断或交互终端等待接管。
- **Alma 经验吸收**（`ux31_approval_notify.go`）：
  1. **基线抑制**：首次连接/加载会话时将已有待处理项记为 silent baseline，绝不重放轰炸。
  2. **聚焦抑制**：窗口已聚焦且正停留在对应 `sessionID + laneID` 时不弹窗。
  3. **自动撤回**：审批或等待项在其他地方处理后，自动调用 `Dismiss` 清理通知。
- **落地契约**：复用 MyGo `mygo.NewNotification`（`OnClick` 唤醒并直达目标会话/支流/交互终端标签）、`win.IsFocused()`、`win.FlashFrame(true)` 与 `win.SetProgressBar(...)`。无头测试与 `--self-test` 注入空实现/桩，零系统副作用。

## 3. 明确不跟进项（防过度工程）

- IM 机器人（Telegram/Discord/微信）、群聊、定时 Bot、TTS、Strudel 音频、内置完整浏览器 / Computer Use、手机远控投屏（`#20` 维持 P3）。
- 递归多窗格分屏树（`chatview_split.go`）与自定义 MyGo patch（`2.62 MB` 补丁）。
- 自建 LLM Provider / Harness 层（坚持 [ADR-0015](../adr/0015-acp-first-native-agent-shell.md) ACP 优先外壳定位）。

## 4. 立项前置六点模块化核查

| 核查项 | Wave A 落地设计 |
| --- | --- |
| 1. DAG 与叶子正交 | L0 `workflow/attachments.go`（零 I/O）→ L1 `executor/acp_attachments.go` → L2 `app/attachments.go` → L3 `controller/`（`message_queue.go` / `attachments.go` / `markdown_links.go` / `desktop_notify.go`，零 MyGo UI）→ L4 `views/` 与 `cmd/dfs-flow-native/`；严守单向依赖 |
| 2. 反上帝文件预算 | 拆分 `composer_toolbar.go` 使 `composer.go` 回落至 `~220` 行；`desktop-native/**/*.go` 全部 `<= 350` 行；新增独立 `*_wave_a_test.go`，不膨胀既有接近上限的测试文件 |
| 3. 扩展插槽复用 | 复用 `SessionControlsSnapshot`、`UIState.MDOptions`、`openRepoFileFromGraph`、`applyPermissionsUpdate`、`OnTributaryUpdated`、`resolveTerminalLinkRepoPath` 收敛至 `controller.ResolveRepoFileLink` |
| 4. 业务逻辑解耦 | 队列状态机、SHA-256 去重、链接校验、通知抑制/任务栏计算均沉淀于 L3 纯函数/可测协调器，视图层只渲染与派发动作 |
| 5. 渐进式披露 | 忙碌期仅显示「入队」+「中止」，队列条与附件条按需出现（空态零占位），原生通知仅后台未聚焦时打扰 |
| 6. 开源复用前置门禁 | **`0` 新增依赖**：全面复用已锁最新的 `egoist/mygo@v1.0.0-beta.19` 与 `coder/acp-go-sdk@v0.20.0`（均 MIT） |
