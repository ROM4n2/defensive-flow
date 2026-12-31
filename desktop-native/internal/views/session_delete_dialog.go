package views

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderSessionDeleteDialog() {
	nav := sh.state.Nav
	if nav == nil {
		return
	}
	ui.AlertDialog(
		nav.DeleteDialogOpen,
		"确认删除对话",
		func() string {
			return fmt.Sprintf("将永久删除对话「%s」及其本地消息记录（不会删除 Git 仓库代码）。确认删除？", nav.DeleteSessionTitle.Get())
		},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label:       "确认删除",
			Destructive: true,
			OnClick: func() {
				sid := nav.DeleteSessionID.Peek()
				nav.DeleteSessionID.Set("")
				nav.DeleteSessionTitle.Set("")
				if sid != "" && sh.actions.OnDeleteSession != nil {
					sh.actions.OnDeleteSession(sid)
				}
			},
		},
	)
}
