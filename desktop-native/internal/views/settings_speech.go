package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var speechModeOptions = []string{
	string(workflow.SpeechModeAuto),
	string(workflow.SpeechModeACPAudio),
	string(workflow.SpeechModeLocalWhisper),
	string(workflow.SpeechModeOpenAICompat),
	string(workflow.SpeechModeLocalCommand),
	string(workflow.SpeechModeOff),
}

func speechModeLabel(v string) string {
	switch workflow.SpeechProviderMode(v) {
	case workflow.SpeechModeACPAudio:
		return "仅支持音频的 ACP（如 agy-acp）"
	case workflow.SpeechModeLocalWhisper:
		return "本地离线 Whisper / Sherpa"
	case workflow.SpeechModeOpenAICompat:
		return "OpenAI 兼容 HTTPS STT"
	case workflow.SpeechModeLocalCommand:
		return "自定义本地命令"
	case workflow.SpeechModeOff:
		return "关闭语音听写"
	default:
		return "自动（优先独立 STT，否则 ACP 音频）"
	}
}

func (sh *WorkbenchShell) renderSpeechSettingsSection() {
	sp := sh.state.Admin.Speech
	if sp == nil {
		return
	}
	btn := s.Of(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("语音听写（对标 Alma）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Text("结果仅填入草稿，绝不自动发送").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Text("转写引擎").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.SelectNamed(sp.Mode, speechModeOptions, speechModeLabel).Label("语音转写模式")
			ui.Text("语言").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.TextInput(sp.Language).Placeholder("auto / zh / en").Label("语音语言").Style(s.Width(100))
		})

		ui.Dynamic(func() {
			mode := workflow.SpeechProviderMode(sp.Mode.Get())
			switch mode {
			case workflow.SpeechModeOpenAICompat:
				sh.renderOpenAISpeechFields(sp)
			case workflow.SpeechModeLocalCommand:
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text("命令（支持 {file} 与 {lang} 占位符）").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					ui.TextInput(sp.LocalCommandText).Placeholder("whisper-cli -m model.bin -f {file} -nt").Label("自定义语音命令").Style(s.Width(s.Fill))
				})
			case workflow.SpeechModeLocalWhisper:
				sh.renderLocalSpeechFields(sp, btn)
			}
		})
	})
}

func (sh *WorkbenchShell) renderOpenAISpeechFields(sp *SpeechSettingsState) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("Base URL").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Width(68), s.NoShrink(true))
			ui.TextInput(sp.OpenAIBaseURL).Placeholder("https://api.openai.com/v1").Label("STT Base URL").Style(s.Grow(1))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("模型").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Width(68), s.NoShrink(true))
			ui.TextInput(sp.OpenAIModel).Placeholder("whisper-1").Label("STT 模型").Style(s.Grow(1))
			ui.Text("Key 变量").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.TextInput(sp.OpenAIAPIKeyEnv).Placeholder("OPENAI_API_KEY").Label("STT Key 环境变量").Style(s.Width(130))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("API Key").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Width(68), s.NoShrink(true))
			ui.TextInput(sp.OpenAIAPIKey).Placeholder("留空则读取环境变量（仅存本机）").Label("STT API Key").Style(s.Grow(1))
		})
	})
}

func (sh *WorkbenchShell) renderLocalSpeechFields(sp *SpeechSettingsState, btn s.Attr) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Text("引擎").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.SelectNamed(sp.LocalEngine, []string{"whisper", "sherpa"}, func(v string) string {
				if v == "sherpa" {
					return "sherpa-onnx (SenseVoice)"
				}
				return "whisper.cpp"
			}).Label("本地语音引擎")
			ui.Text("镜像").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.SelectNamed(sp.MirrorPreference, []string{"auto", "direct", "hf-mirror"}, func(v string) string {
				switch v {
				case "direct":
					return "HuggingFace 直连"
				case "hf-mirror":
					return "hf-mirror 国内镜像"
				default:
					return "自动回退"
				}
			}).Label("模型下载镜像")
			ui.Button("刷新模型").Label("刷新语音模型").OnClick(func() {
				if sh.actions.OnRefreshSpeechModels != nil {
					sh.actions.OnRefreshSpeechModels()
				}
			}).Style(btn)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("程序路径").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Width(54), s.NoShrink(true))
			ui.TextInput(sp.LocalBinaryPath).Placeholder("留空自动探测 PATH 中的 whisper-cli / sherpa-onnx-offline").Label("本地转写程序路径").Style(s.Grow(1))
		})
		ui.Dynamic(func() {
			if errMsg := sp.DownloadError.Get(); errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(10), s.TextColor(Semantic.Danger))
			}
			if status := sp.DownloadStatus.Get(); status != "" {
				ui.Text(status).Style(s.FontSize(10), s.TextColor(Semantic.Accent))
			}
			models := sp.Models.Get()
			downloading := sp.DownloadingID.Get()
			selected := sp.LocalModelID.Get()
			for _, m := range models {
				item := m
				sizeMB := fmt.Sprintf("%.0f MB", float64(item.SizeBytes)/(1024*1024))
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(5, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.SpaceBetween),
					s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text(item.Name).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
						ui.Text(sizeMB).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						if item.Downloaded {
							ui.Badge("已下载").Style(s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success))
						}
						if selected == item.ID {
							ui.Badge("当前").Style(s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent))
						}
					})
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						if downloading == item.ID {
							ui.Button("取消").Label("取消下载模型:" + item.ID).OnClick(func() {
								if sh.actions.OnCancelSpeechDownload != nil {
									sh.actions.OnCancelSpeechDownload()
								}
							}).Style(styleSoftDangerBtn, btn)
							return
						}
						if item.Downloaded {
							if selected != item.ID {
								ui.Button("选用").Label("选用模型:" + item.ID).OnClick(func() {
									sp.LocalModelID.Set(item.ID)
								}).Style(styleSoftAccentBtn, btn)
							}
							ui.Button("删除").Label("删除模型:" + item.ID).OnClick(func() {
								if sh.actions.OnDeleteSpeechModel != nil {
									sh.actions.OnDeleteSpeechModel(item.ID)
								}
							}).Style(styleSoftDangerBtn, btn)
							return
						}
						ui.Button("下载").Label("下载模型:" + item.ID).Disabled(downloading != "").OnClick(func() {
							if sh.actions.OnDownloadSpeechModel != nil {
								sh.actions.OnDownloadSpeechModel(item.ID)
							}
						}).Style(styleSoftAccentBtn, btn)
					})
				})
			}
		})
	})
}
