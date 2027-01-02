package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// renderQuotaSettingsSection 在工作台设置弹窗内渲染本地订阅额度开关分节。
func (sh *WorkbenchShell) renderQuotaSettingsSection(qs *QuotaState) {
	renderQuotaSettingsSection(qs)
}

func renderQuotaSettingsSection(qs *QuotaState) {
	if qs == nil {
		return
	}
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10), s.Gap(6)).Children(func() {
		ui.Text("订阅额度（零凭据只读）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		ui.Checkbox(qs.SettingsShowQuotas, "在侧栏底部显示订阅额度").Label("在侧栏底部显示订阅额度")
		ui.Checkbox(qs.SettingsCLIProbe, "启用 Antigravity agy usage 额度探针（默认关闭，会写 CLI 缓存/日志）").Label("启用 Antigravity agy usage 额度探针")
		ui.Text("Codex 仅只读扫描本地会话 JSONL，不读取 auth.json；Claude Code 可在 CLI 执行 /usage。").
			Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	})
}
