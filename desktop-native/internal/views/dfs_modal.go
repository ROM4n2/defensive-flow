package views

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderDFSModal() {
	dfs := sh.state.DFS
	closeModal := func() {
		if dfs.RunningAction.Peek() != "" || dfs.TomlSaving.Peek() {
			return
		}
		dfs.ModalOpen.Set(false)
	}

	ui.Dialog(dfs.ModalOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(700), s.MaxWidth(840), s.MaxHeight(820), s.Padding(14), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.TextColor(Semantic.Accent))
				ui.Text("dfs-cli 回执与诊断").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			iconButton(iconClose, "关闭 DFS 面板", closeModal).Disabled(func() bool {
				return dfs.RunningAction.Get() != "" || dfs.TomlSaving.Get()
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				// A1 安全边界提示。
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(7, 10), s.Gap(6), s.Align(s.Center), s.Radius(6),
					s.Background(Semantic.WarningSoft), s.BorderWidth(1), s.BorderColor(Semantic.WarningBorder),
				).Children(func() {
					ui.Icon(iconAlert).Style(s.Width(13), s.Height(13), s.TextColor(Semantic.WarningText), s.NoShrink(true))
					ui.Text("dfs-cli 本地回执与统计仅供观测和门禁参考，绝不替代 Flow 对支流候选 SHA 的独立验收（A1）。").
						Style(s.FontSize(11), s.TextColor(Semantic.WarningText))
				})

				ui.Dynamic(func() {
					if errMsg := dfs.Error.Get(); errMsg != "" {
						ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(Semantic.Danger))
					}
					st := dfs.Status.Get()
					loading := dfs.Loading.Get()
					running := dfs.RunningAction.Get()
					btn := s.Of(s.Padding(4, 10), s.FontSize(11), s.Radius(6))

					// 回执与快捷操作卡片。
					ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
							ver := "未探测"
							if st != nil && st.Version != "" {
								ver = st.Version
							}
							ui.Text("本地回执状态 · "+ver).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							if st != nil {
								badge := "未验证"
								bg, fg := Semantic.SubtleBg, s.Palette.TextMuted
								switch st.Receipt.Status {
								case "current":
									badge, bg, fg = "current", Semantic.SuccessSoft, Semantic.Success
								case "stale":
									badge, bg, fg = "stale", Semantic.WarningSoft, Semantic.WarningText
								case "missing":
									badge = "missing"
								}
								ui.Badge(badge).Style(s.Background(bg), s.TextColor(fg))
							}
						})
						if st != nil && st.Receipt.RawText != "" {
							ui.Text(st.Receipt.RawText).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						} else if loading {
							ui.Text("正在读取 dfs-cli 状态…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						} else {
							ui.Text("暂无本地回执记录。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						}
						ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
							ui.Button("刷新").Label("刷新 DFS 状态").Disabled(loading || running != "").OnClick(func() {
								if sh.actions.OnRefreshDFSStatus != nil {
									sh.actions.OnRefreshDFSStatus()
								}
							}).Style(btn)
							runLabel := "运行 dfs-cli run"
							if running == "run" {
								runLabel = "执行 run 中…"
							}
							ui.Button(runLabel).Label("运行 dfs-cli run").Disabled(running != "").OnClick(func() {
								if sh.actions.OnRunDFSCommand != nil {
									sh.actions.OnRunDFSCommand("run")
								}
							}).Style(styleSoftAccentBtn, s.Padding(4, 10), s.FontSize(11))
							ciLabel := "运行 check --mode ci"
							if running == "check-ci" {
								ciLabel = "执行 CI 快检中…"
							}
							ui.Button(ciLabel).Label("运行 check --mode ci").Disabled(running != "").OnClick(func() {
								if sh.actions.OnRunDFSCommand != nil {
									sh.actions.OnRunDFSCommand("check-ci")
								}
							}).Style(btn)
							if st != nil && st.Receipt.Markdown != "" {
								md := st.Receipt.Markdown
								ui.Button("复制 PR Markdown 证据").Label("复制 PR Markdown 证据").OnClick(func() {
									if sh.actions.OnCopyDFSMarkdown != nil {
										sh.actions.OnCopyDFSMarkdown(md)
									}
								}).Style(btn)
							}
						})
					})

					// 最近一次命令执行输出。
					if res := dfs.LastResult.Get(); res != nil {
						resTitle := fmt.Sprintf("最近执行：%s · 退出码 %d · %dms", res.Action, res.ExitCode, res.DurationMs)
						fg := Semantic.Success
						if !res.Passed {
							fg = Semantic.Danger
						}
						ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10), s.Gap(6)).Children(func() {
							ui.Text(resTitle).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(fg))
							if res.Output != "" {
								ui.Text(res.Output).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(12))
							}
						})
					}

					// .dfs.toml 初始化/预览卡片。
					ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
							ui.Text(".dfs.toml 配置").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							tomlBtn := "预览 .dfs.toml 提案"
							if dfs.TomlLoading.Get() {
								tomlBtn = "生成提案中…"
							}
							ui.Button(tomlBtn).Label("预览 .dfs.toml 提案").Disabled(dfs.TomlLoading.Get()).OnClick(func() {
								if sh.actions.OnPreviewDFSToml != nil {
									sh.actions.OnPreviewDFSToml()
								}
							}).Style(btn)
						})
						if dfs.TomlPreviewOpen.Get() {
							if notice := dfs.TomlNotice.Get(); notice != "" {
								ui.Text(notice).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
							ui.TextArea(dfs.TomlDraft).Lines(4, 10).Label(".dfs.toml 内容").Style(s.Width(s.Fill))
							already := dfs.TomlAlreadyExists.Get()
							saveLabel := "确认写入 .dfs.toml"
							if already {
								saveLabel = "确认覆盖 .dfs.toml"
							}
							if dfs.TomlSaving.Get() {
								saveLabel = "写入中…"
							}
							ui.Row().Style(s.Gap(6), s.Justify(s.End)).Children(func() {
								ui.Button(saveLabel).Label("确认写入 .dfs.toml").Disabled(dfs.TomlSaving.Get()).OnClick(func() {
									if sh.actions.OnWriteDFSToml != nil {
										sh.actions.OnWriteDFSToml(dfs.TomlDraft.Peek(), already)
									}
								}).Style(stylePrimaryBtn, s.Padding(5, 12), s.FontSize(11))
							})
						}
					})

					// inspect --stats / --events 诊断卡片。
					if st != nil && (st.StatsRaw != "" || st.EventsRaw != "") {
						ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
								ui.Text(fmt.Sprintf("只读诊断（统计与摩擦事件 · %d 条）", st.EventCount)).
									Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
								if st.IssueDraft != "" {
									draft := st.IssueDraft
									ui.Button("复制脱敏上游 Issue 草稿").Label("复制脱敏上游 Issue 草稿").OnClick(func() {
										if sh.actions.OnCopyDFSIssueDraft != nil {
											sh.actions.OnCopyDFSIssueDraft(draft)
										}
									}).Style(styleSoftAccentBtn, s.Padding(3, 9), s.FontSize(11))
								}
							})
							if st.StatsRaw != "" {
								ui.Text(st.StatsRaw).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(10))
							}
							if st.EventsRaw != "" {
								ui.Text(st.EventsRaw).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(12))
							}
						})
					}
				})
			})
		})
	})

	ui.Watch(dfs.ModalOpen.Get, func(open, prev bool) {
		if !open && prev && (dfs.RunningAction.Peek() != "" || dfs.TomlSaving.Peek()) {
			dfs.ModalOpen.Set(true)
		}
	})
}
