# 语音听写与模型选择器设计规约（对标 Alma）

> 日期：`2026-12-29`｜状态：**草案，待确认后启动 Wave 1**
>
> 前置约束：严格遵守 [docs/architecture.md](../architecture.md)（5 层单向依赖 DAG、`os/exec` 唯一出口、Zero-Patch Gate、UI Go 文件 `<= 250` 软预算 / `<= 350` 硬上限）与 [ADR-0014](../adr/0014-mygo-native-desktop-migration.md) / [ADR-0015](../adr/0015-acp-first-native-agent-shell.md)。

---

## 1. 背景、目标与非目标

**目标**
- 对标 `yetone/alma`（MIT，同为纯 Go MyGo 原生桌面工作台），在 **`CGO_ENABLED=0`、零 MyGo 补丁、零 OS 端口监听（不弹 Windows 防火墙）** 前提下，为 `desktop-native` 落地：
  1. **双插槽原生语音听写**：优先按 Agent `audio` 能力自动显隐（`agy-acp` 开箱即用）；同时提供独立本地离线（`whisper.cpp` / `sherpa-onnx` SenseVoice）与可选云端 OpenAI 兼容 STT 插槽，覆盖不支持音频的 `codex-acp` / `opencode-acp` / CLI。
  2. **可搜索、可收藏的模型选择器**：解决 `opencode-acp`（43 项）与 `codex-acp` 多模型下拉过长难选问题。

**非目标**
- 不逆向、不接入 ChatGPT 桌面端非公开 Realtime v3 语音网关（`voice_backend.rs`）。
- 不引入 CGO 音频库或 CGO 推理引擎，不给 MyGo 打补丁。
- 不修改外部 Agent 全局配置、不自动安装全局 CLI、不修改系统 `PATH`。
- 语音转写结果**仅追加到草稿、绝不自动发送**。

---

## 2. 本机实测能力基线与外部对标（证据驱动）

### 2.1 本机 ACP `promptCapabilities.audio` 实测矩阵

| Agent / 通道 | `promptCapabilities.audio` | 能否直接复用其自身能力做听写 |
| --- | --- | --- |
| **Antigravity (`agy acp` v1.6.1)** | **`true`（实测）** | **可以**：支持标准 ACP `AudioContent`（`audio/wav` base64），可开独立轻量转写会话返回纯文本 |
| **OpenCode (`opencode acp --pure` v1.19.6)** | **`false`（实测）** | 不能（仅声明 `image` / `embeddedContext`） |
| **Codex (`@agentclientprotocol/codex-acp` v2.18.0)** | **`false`（源码硬编码）** | 不能（桌面端语音走非公开 ChatGPT Realtime 网关） |

### 2.2 对标 `yetone/alma` 与 `NousResearch/hermes-agent` 的关键取舍

| 维度 | 外部做法 | `dfs-flow` 取舍 |
| --- | --- | --- |
| **录音采集** | Alma 在 `third_party/mygo.patch` 中扩了 `audio.OpenInput`（上游 `mygo v1.0.0-beta.16`–`beta.18` 无录音 API） | **零补丁开源复用**：引入纯 Go `github.com/moutend/go-wca`（MIT，Windows WASAPI，**零 CGO**）与 `github.com/go-audio/wav`（Apache-2.0，WAV 编码，**零 CGO**），不手搓底层指针/RIFF 头 |
| **Windows 静音/停帧坑** | Alma 实踩 `VoiceProcessing` DSP 在蓝牙/虚拟麦下吐全 0 静音或停帧，做了 1.5s 自动回退普通麦 | 增加 1.5s 全零静音/无帧守卫与清晰错误提示，避免提交空音频（`winmm.dll` 本身走普通采集路径，规避 DSP 死锁） |
| **并发防串台** | Alma `spState.gen` 代际计数丢弃过期回包 | 控制器维护单调 `gen`，取消录音或切换会话/泳道后丢弃所有迟到转写结果 |
| **STT 引擎** | Hermes：STT 仅走本地 Whisper 或 API Key（ChatGPT 订阅仅用于 `gpt_live` 双向通话）；Alma：`whisper.cpp`（`hf-mirror.com` 国内镜像回退）+ `cloudstt` | **双插槽统一路由**：未配独立 STT 时仅 `AudioInputSupported=true` 的 Agent（如 `agy-acp`）亮起麦克风；启用独立 STT 后全 Agent 通用 |
| **模型选择器** | Alma `composer_model.go`：分组 + 搜索 + 收藏置顶 + 去重 | Wave 3 直接落地，替换长 `ui.SelectNamed` |

---

## 3. 五层架构归属与六点模块化核查

严守 [docs/architecture.md](../architecture.md) 5 层单向依赖 DAG（新增 L1 叶子包同步登记进 `internal/arch_test.go` 的 `forbiddenEntryImports` 与 `leafPrefixes`）：

| 层级 / 包 | 新增 / 增量文件 | 职责与硬边界 |
| --- | --- | --- |
| **L0 `internal/workflow`** | `session_controls.go`（增量）<br>`speech.go`（新增） | `SessionControlsSnapshot` 增 `AudioInputSupported bool`；定义纯值类型 `SpeechProviderMode`（`auto` / `acp_audio` / `local_whisper` / `openai_compatible` / `local_command` / `off`）、`SpeechConfig`、`SpeechModelInfo`、`SpeechDownloadProgress`、`SpeechTranscribeResult`（零 I/O） |
| **L1 `internal/speech`**（新叶子包） | `capture.go`、`capture_windows.go`、`capture_other.go`、`wav.go`<br>`transcriber.go`<br>`openai_compat.go`<br>`local_whisper.go`、`local_command.go`<br>`models.go` | - 基于 `github.com/moutend/go-wca`（WASAPI）与 `github.com/go-audio/wav` 录音与编码，实时 RMS 音量回调、1.5s 静音/停帧守卫、上限 **180s（~5.7 MB）** 内存保护<br>- `Transcriber` 插槽接口与注册表（不在 `internal/app` 堆 `switch`）<br>- 出站 HTTPS multipart `POST /audio/transcriptions`（兼容 OpenAI / Groq / 硅基流动 SenseVoice / DashScope；**零监听端口**）<br>- 经 `internal/proc` 调度 `whisper-cli` / `sherpa-onnx` 或自定义命令（遵守 `os/exec` 唯一出口），临时 WAV 用毕即删<br>- GGML 模型管理（`%APPDATA%\dfs-flow\speech-models\`）、`huggingface.co` → `hf-mirror.com` 自动回退、进度回调与 `.tmp` 原子落盘 |
| **L1 `internal/executor`** | `acp.go`、`session_runtime.go`（增量） | 透出 `PromptCapabilities.Audio` 至 `AudioInputSupported`；提供窄方法 `TranscribeAudio`（仅 `audio=true` 时允许；通过**独立隔离 ACP 会话 + 只读拒权 + 严格纯转写提示词**发送 `AudioContent`，绝不污染当前主对话上下文） |
| **L2 `internal/app`** | `speech.go`、`speech_models.go`（新增）<br>`catalog.go`（增量） | 持久化 `SpeechConfig` 与 `FavoriteModels []string`；API Key 仅存本机配置或读环境变量，**诊断日志与交接信封强制脱敏**；实现下述 `auto` 路由契约 |
| **L3 `desktop-native`** | `internal/controller/speech_ctrl.go`<br>`cmd/dfs-flow-native/wire_speech.go` | `Idle -> Recording -> Transcribing -> Idle/Error` 状态机 + `gen` 防过期 + `ui.Current().Post` 投递；转写结果追加到当前泳道草稿并加空格，绝不自动发送 |
| **L4 `desktop-native/internal/views`** | `composer_voice.go`<br>`settings_speech.go`<br>`model_picker.go` | 每个 Go 文件严格 `<= 250` 行软预算 / `<= 350` 行硬上限：<br>- `composer_voice.go`：麦克风按钮 + `Ctrl+Shift+V` / 命令面板 + 实时音量条 + 计时 + 取消 + 错误红态 Tooltip<br>- `settings_speech.go`：独立拆分，避免撑爆 `settings_modal.go`<br>- `model_picker.go`：分组 + 搜索过滤 + 收藏置顶 + 去重 |

### 3.1 `auto` 模式路由契约（核心 UX 语义）

1. 用户设为 `off` → 全站隐藏麦克风按钮。
2. 用户设为 `auto`（默认）：
   - 若已就绪通用独立 STT（本地已下载模型且可执行程序可用 / 已配置 `openai_compatible` Base URL + Key / 已配置 `local_command`）→ **所有 Agent（含 Codex / OpenCode / Antigravity / CLI）** 统一显示麦克风并走该独立引擎。
   - 否则若当前活跃会话声明 `AudioInputSupported == true`（当前为 `agy-acp`）→ 显示麦克风并走 `acp_audio` 隔离转写。
   - 否则（当前为 `codex-acp` / `opencode-acp` / 不支持音频的 CLI）→ **自动隐藏麦克风按钮**，绝不强行复用其他 Agent。
3. 用户显式指定某一后端时，仅按所选后端执行；不可用时给出清晰原因与设置入口指引。

### 3.2 六点模块化核查

1. **DAG 与叶子正交**：`internal/speech` 为独立 L1 叶子包（仅依赖 L0 `internal/workflow` 与 L1 `internal/proc`），零反向依赖 `internal/app`，受 `internal/arch_test.go` 机械守护。
2. **反上帝文件预算**：新增逻辑全部落独立文件，不撑爆 `session.go`、`settings_modal.go`、`composer.go`；UI Go 文件守 `<= 250` 软预算 / `<= 350` 硬上限。
3. **扩展插槽复用**：经 `speech.Transcriber` 接口与注册表接入后端，子进程统一走 `internal/proc`。
4. **单一真源**：`auto` 路由判定与可用性计算唯一收口在 L2 `internal/app/speech.go`，L4 仅透传渲染。
5. **渐进式披露**：默认仅在输入框放一个静默麦克风按钮（不支持时隐藏）；录音中才展开音量条与计时；引擎与模型下载收在设置弹窗独立分区。
6. **开源复用门禁**：录音复用现有 `golang.org/x/sys/windows`（零新依赖）；离线引擎复用 `whisper.cpp` / `sherpa-onnx` 现成二进制与 GGML/SenseVoice 模型；不手造推理或音频编解码器。

---

## 4. 分波次交付计划与验收标准

| 波次 | 范围 | 自动化验收 | 真窗 HITL 验收 |
| --- | --- | --- | --- |
| **Wave 1**（零配置闭环） | `internal/workflow/speech.go`、`internal/speech`（录音/WAV/插槽骨架）、`internal/executor`（`AudioInputSupported` + 隔离 `TranscribeAudio`）、`internal/app/speech.go`、`desktop-native` `composer_voice.go` + `Ctrl+Shift+V` + `internal/arch_test.go` 登记 | 假 `Recorder` + 假 ACP（`audio=true/false`）验证：`agy` 亮起、`codex`/`opencode` 隐藏；1.5s 静音/停帧报错；180s 上限截断；取消与切会话丢弃迟到结果；绝不自动发送；`dfs-cli run` 与 `desktop-native` `-race` 全绿 | 在 `agy-acp` 真窗录一句中英混说回填草稿，确认不污染对话上下文、无防火墙弹窗；切到 `codex-acp` / `opencode-acp` 麦克风自动隐藏 |
| **Wave 2**（完整对标 Alma） | `openai_compat.go`、`local_whisper.go`、`local_command.go`、`models.go`、`settings_speech.go` | 自定义 `RoundTripper`（零 OS socket/防火墙）、假 `proc.Runner`、镜像回退与取消清理 `.tmp`、API Key 脱敏回归；全仓 `-race` 全绿 | 在 `codex-acp` / `opencode-acp` 真窗启用独立 STT（本地或云端）完成语音听写 |
| **Wave 3**（Alma 模型选择器） | `FavoriteModels` 持久化 + `model_picker.go` 替换长模型下拉 | 单测覆盖 43 项模型搜索过滤、收藏置顶、去重与切换回调；`-race` 与 `<= 350` 行预算全绿 | 真窗在 `opencode-acp` / `codex-acp` 快速搜索、收藏与切换模型 |

---

## 5. 主要风险与待确认边界

1. **`agy acp` 真实 `AudioContent` 耗时与遵循度**（Wave 1 首个真窗验证点）：若 `agy` 实际拒绝纯转写或延迟过高，可直接切入 Wave 2 独立 STT；Wave 1 录音底座、状态机与 UI 100% 复用。
2. **本地离线推理二进制获取策略**：遵循项目级依赖纪律，Wave 2 优先探测用户本机 `PATH` 或设置里指定的 `whisper-cli` / `sherpa-onnx` 可执行路径（或经用户批准放置于项目级 `tools/`），不私自全局安装或改 `PATH`。
3. **凭据隔离**：`openai_compatible` 的 API Key 不得写入仓库、不得出现在 `diag.log` 或 `handoff` 信封；若用户留空则回退读取环境变量（如 `OPENAI_API_KEY`）。
4. **跨平台编译**：非 Windows 平台由 `capture_other.go` 提供编译占位与清晰错误提示，确保 Ubuntu CI `go test ./...` 持续通过。
