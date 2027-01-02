package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderMessageActionBar(sessionID, laneID string, m app.SessionMessage, isUser bool, retryPrompt string, onSideChat ...func(app.SessionMessage)) {
	hasCopy := m.Content != "" && sh.actions.OnCopyText != nil
	hasEdit := isUser && m.Content != ""
	hasFork := laneID == "main" && sessionID != "" && m.ID != "" && sh.actions.OnForkSession != nil
	hasRetry := !isUser && (m.Status == "error" || m.Status == "cancelled") && retryPrompt != "" && sh.actions.OnRetryMessage != nil
	hasSideChat := m.Content != "" && len(onSideChat) > 0 && onSideChat[0] != nil
	if !hasCopy && !hasEdit && !hasFork && !hasRetry && !hasSideChat {
		return
	}

	hasQuietActions := hasCopy || hasEdit || hasFork || hasSideChat
	ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		if hasQuietActions {
			ui.Row().Style(s.Gap(2), s.Align(s.Center), styleGroupActions).Children(func() {
				if hasCopy {
					ui.ButtonBase().
						Label("复制消息:"+m.ID).
						Tooltip("复制正文").
						OnClick(func() {
							sh.actions.OnCopyText(m.Content, "已复制消息内容")
						}).
						Style(styleRowHover, s.Padding(2, 6), s.Gap(3), s.Align(s.Center), s.Radius(5), s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Icon(iconCopy).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
							ui.Text("复制").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
						})
				}
				if hasEdit {
					ui.ButtonBase().
						Label("编辑重发:"+m.ID).
						Tooltip("回填到输入框重新编辑").
						OnClick(func() {
							if laneID == "main" {
								sh.state.DraftMain.Set(m.Content)
								return
							}
							sh.state.DraftTrib.Set(m.Content)
						}).
						Style(styleRowHover, s.Padding(2, 6), s.Gap(3), s.Align(s.Center), s.Radius(5), s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Icon(iconEdit).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
							ui.Text("编辑").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
						})
				}
				if hasFork {
					ui.ButtonBase().
						Label("分叉对话:"+m.ID).
						Tooltip("从此消息处分叉出新对话").
						OnClick(func() {
							sh.actions.OnForkSession(sessionID, m.ID)
						}).
						Style(styleRowHover, s.Padding(2, 6), s.Gap(3), s.Align(s.Center), s.Radius(5), s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Icon(iconGitBranch).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
							ui.Text("分叉").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
						})
				}
				if hasSideChat {
					askSide := onSideChat[0]
					ui.ButtonBase().
						Label("旁聊:"+m.ID).
						Tooltip("引用此消息到右侧只读旁聊").
						OnClick(func() {
							askSide(m)
						}).
						Style(styleRowHover, s.Padding(2, 6), s.Gap(3), s.Align(s.Center), s.Radius(5), s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Icon(iconCommand).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
							ui.Text("旁聊").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
						})
				}
			})
		}
		if hasRetry {
			ui.ButtonBase().
				Label("重试消息:"+m.ID).
				Tooltip("重新发送上一条用户指令").
				OnClick(func() {
					sh.actions.OnRetryMessage(laneID, retryPrompt)
				}).
				Style(styleSoftAccentBtn, s.Padding(2, 6), s.Gap(3), s.Align(s.Center), s.Radius(5)).
				Children(func() {
					ui.Icon(iconRefresh).Style(s.Width(11), s.Height(11))
					ui.Text("重试").Style(s.FontSize(11), s.MaxLines(1))
				})
		}
	})
}
