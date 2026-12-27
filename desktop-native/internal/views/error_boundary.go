package views

import (
	"fmt"
	"regexp"
	"runtime/debug"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type secretPatternRule struct {
	re   *regexp.Regexp
	repl string
}

var panicSecretPatterns = []secretPatternRule{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`), "[REDACTED]"},
	{regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._\-+/=]{8,}`), "${1}[REDACTED]"},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}`), "[REDACTED]"},
	{regexp.MustCompile(`\bghp_[A-Za-z0-9]{12,}`), "[REDACTED]"},
	{regexp.MustCompile(`\bgho_[A-Za-z0-9]{12,}`), "[REDACTED]"},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{12,}`), "[REDACTED]"},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), "[REDACTED]"},
	{regexp.MustCompile(`(?i)(--(?:token|api[-_]?key|secret|password)\s*[= ]\s*)("[^"]*"|'[^']*'|[^\s"']+)`), "${1}[REDACTED]"},
}

// RedactSensitiveText 对崩溃消息与堆栈执行确定性脱敏，避免泄露 Token 或私钥。
func RedactSensitiveText(raw string) string {
	out := raw
	for _, rule := range panicSecretPatterns {
		out = rule.re.ReplaceAllString(out, rule.repl)
	}
	return out
}

// SafeRender 捕获子树渲染 panic，脱敏上报诊断日志并渲染可恢复降级面板（零构建期信号写入）。
func SafeRender(st *UIState, onPanic func(message, stack string), fn func()) {
	if st == nil || st.Admin == nil {
		if fn != nil {
			fn()
		}
		return
	}
	admin := st.Admin
	ui.Dynamic(func() {
		_ = admin.PanicSeq.Get()
		if admin.PanicActive.Get() {
			renderPanicFallback(admin.PanicMessage.Get(), func() {
				admin.PanicActive.Set(false)
				admin.PanicMessage.Set("")
				admin.PanicStack.Set("")
				admin.PanicSeq.Set(admin.PanicSeq.Peek() + 1)
			})
			return
		}

		var recovered bool
		var safeMsg string
		func() {
			defer func() {
				if r := recover(); r != nil {
					recovered = true
					safeMsg = RedactSensitiveText(fmt.Sprint(r))
					safeStack := RedactSensitiveText(string(debug.Stack()))
					if onPanic != nil {
						onPanic(safeMsg, safeStack)
					}
				}
			}()
			if fn != nil {
				fn()
			}
		}()

		if recovered {
			renderPanicFallback(safeMsg, func() {
				admin.PanicActive.Set(false)
				admin.PanicMessage.Set("")
				admin.PanicStack.Set("")
				admin.PanicSeq.Set(admin.PanicSeq.Peek() + 1)
			})
		}
	})
}

func renderPanicFallback(message string, onRecover func()) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(28),
		s.Justify(s.Center),
		s.Align(s.Center),
		s.Background(s.Palette.Background),
	).Children(func() {
		ui.Column().Style(styleCardRaised, s.Width(480), s.MaxWidth(560), s.Padding(24), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Row().Style(
				s.Padding(10), s.Radius(999),
				s.Background(Semantic.DangerSoft), s.BorderWidth(1), s.BorderColor(Semantic.DangerBorder),
			).Children(func() {
				ui.Icon(iconAlert).Style(s.Width(22), s.Height(22), s.TextColor(Semantic.Danger))
			})
			ui.Text("界面遇到渲染异常").Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(Semantic.Danger))
			if message != "" {
				ui.Column().Style(
					s.Width(s.Fill), s.Padding(8, 12), s.Radius(6),
					s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Text(message).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(4))
				})
			}
			ui.Text("错误堆栈已写入诊断日志，可点击下方按钮恢复界面。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Button("恢复界面").OnClick(func() {
				if onRecover != nil {
					onRecover()
				}
			}).Style(stylePrimaryBtn, s.Padding(7, 18), s.FontSize(12))
		})
	})
}
