package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderDFSStatusBadge() {
	ui.Dynamic(func() {
		st := sh.state.DFS.Status.Get()
		if st == nil || !st.Installed {
			return
		}
		if !st.HasConfig {
			ui.ButtonBase().
				Label("初始化 .dfs.toml").
				Tooltip("检测到本机已安装 dfs-cli，点击预览并初始化 .dfs.toml").
				OnClick(func() {
					sh.state.DFS.ModalOpen.Set(true)
					if sh.actions.OnPreviewDFSToml != nil {
						sh.actions.OnPreviewDFSToml()
					}
				}).
				Style(
					styleRowHover, s.Padding(4, 9), s.Gap(4), s.Align(s.Center), s.Radius(6), s.NoShrink(true),
					s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					s.Cursor(s.CursorPointer),
				).
				Children(func() {
					ui.Icon(iconPlus).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
					ui.Text("初始化 .dfs.toml").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
				})
			return
		}

		label := "DFS · 未验证"
		bg := Semantic.SubtleBg
		fg := s.Palette.TextMuted
		border := s.Palette.Border
		switch st.Receipt.Status {
		case "current":
			label = "DFS · 回执有效"
			bg = Semantic.SuccessSoft
			fg = Semantic.Success
			border = Semantic.Success
		case "expired", "stale":
			label = "DFS · 回执过期"
			bg = Semantic.WarningSoft
			fg = Semantic.WarningText
			border = Semantic.WarningBorder
		case "unknown":
			label = "DFS · 状态未知"
			bg = Semantic.WarningSoft
			fg = Semantic.WarningText
			border = Semantic.WarningBorder
		case "no_evidence", "missing":
			label = "DFS · 未验证"
		}
		ui.ButtonBase().
			Label("DFS 状态徽章").
			Tooltip("打开 dfs-cli 回执、诊断与 .dfs.toml 工具面板").
			OnClick(func() {
				sh.state.DFS.ModalOpen.Set(true)
			}).
			Style(
				styleRowHover, s.Padding(4, 9), s.Gap(5), s.Align(s.Center), s.Radius(6), s.NoShrink(true),
				s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
				s.Cursor(s.CursorPointer),
			).
			Children(func() {
				ui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(fg), s.MaxLines(1))
			})
	})
}
