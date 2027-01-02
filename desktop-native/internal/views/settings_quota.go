package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// renderQuotaGeneralToggle 在常规设置中渲染侧栏订阅额度显示开关。
func renderQuotaGeneralToggle(qs *QuotaState) {
	if qs == nil {
		return
	}
	ui.Checkbox(qs.SettingsShowQuotas, "在侧栏底部显示订阅额度").Label("在侧栏底部显示订阅额度")
}

// renderQuotaLabToggle 在实验室设置中渲染 Antigravity 命令行用量查询开关。
func renderQuotaLabToggle(qs *QuotaState) {
	if qs == nil {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		ui.Checkbox(qs.SettingsCLIProbe, "Antigravity 用量命令行查询").Label("启用 Antigravity agy usage 额度探针")
		ui.Text("默认关闭，开启后执行 agy usage 会写入其自身缓存与日志。").
			Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	})
}

// renderQuotaSettingsSection 保留旧调用入口，委托渲染拆分后的额度开关。
func (sh *WorkbenchShell) renderQuotaSettingsSection(qs *QuotaState) {
	renderQuotaSettingsSection(qs)
}

func renderQuotaSettingsSection(qs *QuotaState) {
	if qs == nil {
		return
	}
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(6)).Children(func() {
		ui.Text("订阅额度").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		renderQuotaGeneralToggle(qs)
		renderQuotaLabToggle(qs)
	})
}
