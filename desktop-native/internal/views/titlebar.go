package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const studioHeaderHeight float32 = 40

func headerTitleBarStyle(padV, padLeft, padRight float32, leftInset, rightInset func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		var b ui.TitleBar
		if ctx := ui.Current(); ctx != nil {
			b = ctx.TitleBar().Get()
		}
		pl := padLeft
		if leftInset != nil && leftInset() {
			pl += b.Left
		}
		pr := padRight
		if rightInset != nil && rightInset() {
			pr += b.Right
		}
		h := studioHeaderHeight
		if b.Height > h {
			h = b.Height
		}
		return s.Of(s.MinHeight(h), s.Padding(padV, pr, padV, pl))
	})
}

func alwaysTrue() bool  { return true }
func alwaysFalse() bool { return false }
