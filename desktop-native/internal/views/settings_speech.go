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

var speechLanguageOptions = []string{"auto", "zh", "en", "ja"}

func speechModeLabel(v string) string {
	switch workflow.SpeechProviderMode(v) {
	case workflow.SpeechModeACPAudio:
		return "使用当前 Agent 音频"
	case workflow.SpeechModeLocalWhisper:
		return "本地离线识别"
	case workflow.SpeechModeOpenAICompat:
		return "OpenAI 兼容接口"
	case workflow.SpeechModeLocalCommand:
		return "自定义本地命令"
	case workflow.SpeechModeOff:
		return "关闭"
	default:
		return "自动选择"
	}
}

func speechLanguageLabel(v string) string {
	switch v {
	case "auto":
		return "自动检测"
	case "zh":
		return "中文"
	case "en":
		return "英文"
	case "ja":
		return "日本语"
	default:
		return v
	}
}

func (sh *WorkbenchShell) renderSpeechSettingsSection() {
	sh.renderSpeechSettingsSectionWithState(ui.NewSignal(false))
}

func (sh *WorkbenchShell) renderSpeechSettingsSectionWithState(advancedOpen *ui.Signal[bool]) {
	sp := sh.state.Admin.Speech
	if sp == nil {
		return
	}
	btn := s.Of(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("语音输入").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Text("识别结果仅填入输入框，不会自动发送").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Text("识别方式").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.SelectNamed(sp.Mode, speechModeOptions, speechModeLabel).Label("语音转写模式")
			ui.Text("语言").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.SelectNamed(sp.Language, speechLanguageOptions, speechLanguageLabel).Label("语音语言")
		})

		ui.Dynamic(func() {
			mode := workflow.SpeechProviderMode(sp.Mode.Get())
			switch mode {
			case workflow.SpeechModeOpenAICompat:
				sh.renderOpenAISpeechFields(sp)
			case workflow.SpeechModeLocalCommand:
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text("命令（支持 {file} 和 {lang} 占位符）").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					ui.TextInput(sp.LocalCommandText).Placeholder("whisper-cli -m model.bin -f {file} -nt").Label("自定义语音命令").Style(s.Width(s.Fill))
				})
			case workflow.SpeechModeLocalWhisper:
				sh.renderLocalSpeechFields(sp, btn, advancedOpen)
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
			ui.Text("环境变量").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.TextInput(sp.OpenAIAPIKeyEnv).Placeholder("OPENAI_API_KEY").Label("STT Key 环境变量").Style(s.Width(130))
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("API Key").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Width(68), s.NoShrink(true))
				ui.TextInput(sp.OpenAIAPIKey).Password(true).Placeholder("留空则读取环境变量").Label("STT API Key").Style(s.Grow(1))
			})
			ui.Text("明文保存在本机设置文件，建议优先填写环境变量名").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (sh *WorkbenchShell) renderLocalSpeechFields(sp *SpeechSettingsState, btn s.Attr, advancedOpen *ui.Signal[bool]) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text("引擎").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.SelectNamed(sp.LocalEngine, []string{"whisper", "sherpa"}, func(v string) string {
					if v == "sherpa" {
						return "sherpa-onnx (SenseVoice)"
					}
					return "whisper.cpp"
				}).Label("本地语音引擎")
				ui.Button("刷新模型").Label("刷新语音模型").OnClick(func() {
					if sh.actions.OnRefreshSpeechModels != nil {
						sh.actions.OnRefreshSpeechModels()
					}
				}).Style(btn)
			})
			renderDisclosureToggle(advancedOpen, "高级", "收起高级")
		})
		ui.Dynamic(func() {
			if !advancedOpen.Get() {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(6, 8), s.Radius(6), s.Background(Semantic.SubtleBg)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("下载镜像").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Width(56), s.NoShrink(true))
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
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("程序路径").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.Width(56), s.NoShrink(true))
					ui.TextInput(sp.LocalBinaryPath).Placeholder("留空则自动查找本机已安装的识别程序").Label("本地转写程序路径").Style(s.Grow(1))
				})
			})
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
