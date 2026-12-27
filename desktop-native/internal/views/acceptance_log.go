package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (sh *WorkbenchShell) renderAcceptanceLogPanelView(logView app.AcceptanceCriterionLogView) {
	deliv := sh.state.Delivery
	var combined strings.Builder
	if logView.Stdout != "" {
		combined.WriteString(logView.Stdout)
	}
	if logView.Stderr != "" {
		if combined.Len() > 0 && !strings.HasSuffix(logView.Stdout, "\n") {
			combined.WriteByte('\n')
		}
		combined.WriteString("[stderr]\n")
		combined.WriteString(logView.Stderr)
	}
	fullText := combined.String()
	ed := deliv.LogEditorFor(fullText, "验收日志:"+logView.CriterionID)

	exitText := "-"
	if logView.ExitCode != nil {
		exitText = fmt.Sprintf("%d", *logView.ExitCode)
	}

	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(logView.CriterionID).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				stLabel, stBg, stFg := criterionStatusLabel(logView.Status)
				ui.Badge(stLabel).Style(s.Background(stBg), s.TextColor(stFg))
				ui.Badge(string(logView.Kind)).Style(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Button("引用到对话").
					Label("引用验收日志").
					OnClick(func() {
						if sh.actions.OnQuoteEvidence == nil {
							return
						}
						q := extractEditorQuote(ed, controller.QuoteSourceLog, logView.CriterionID, logView.CandidateSHA, fullText, "log:"+logView.CriterionID)
						sh.actions.OnQuoteEvidence(q)
					}).Style(styleSoftAccentBtn, s.Padding(3, 8), s.FontSize(11))
				ui.Button("收起日志").OnClick(func() {
					deliv.AcceptanceLog.Set(nil)
				}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
			})
		})

		meta := fmt.Sprintf("候选 %s · 规约 v%d · 退出码 %s", shortAcceptSHA(logView.CandidateSHA), logView.SpecVersion, exitText)
		if logView.Truncated {
			meta += " · 输出已截断"
		}
		ui.Text(meta).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		if len(logView.Argv) > 0 {
			ui.Text(strings.Join(logView.Argv, " ")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}

		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.TextInput(deliv.AcceptanceLogQuery).
				Placeholder("查找日志内容…").
				OnSubmit(func() { ed.Find(deliv.AcceptanceLogQuery.Peek()) }).
				Label("查找验收日志").
				Style(s.Grow(1))
			ui.Button("查找").OnClick(func() {
				ed.Find(deliv.AcceptanceLogQuery.Peek())
			}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
		})

		// 只读 editor.View 承载万行日志：原生虚拟化、多行拖选、Ctrl+C 与 Find()，规避 #1471。
		editor.View(ed).Style(s.Width(s.Fill), s.Height(260))
	})
}
