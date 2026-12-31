package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) exportSessionMarkdownAsync(sessionID, laneID, format string, saveToFile bool) {
	if w.ctrl == nil {
		return
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		if cur := w.st.ActiveSession.Peek(); cur != nil {
			sid = cur.Session.ID
		}
	}
	if sid == "" {
		w.st.StatusNotice.Set("请先打开一个对话再导出")
		return
	}
	lane := strings.TrimSpace(laneID)
	if lane == "" {
		lane = w.st.ActiveLane.Peek()
		if lane == "" {
			lane = "main"
		}
	}
	if w.st.Nav != nil && w.st.Nav.ExportBusy.Peek() {
		return
	}
	if w.st.Nav != nil {
		w.st.Nav.ExportBusy.Set(true)
	}
	w.runAsync(func() {
		defer w.post(func() {
			if w.st.Nav != nil {
				w.st.Nav.ExportBusy.Set(false)
			}
		})
		res, err := w.ctrl.ExportSessionMarkdown(app.ExportSessionMarkdownRequest{
			SessionID: sid,
			LaneID:    lane,
			Format:    format,
		})
		if err != nil {
			return
		}
		if !saveToFile || w.saveFileFn == nil {
			if w.copyTextFn != nil {
				w.copyTextFn(res.Markdown)
			}
			w.post(func() {
				w.st.StatusNotice.Set(fmt.Sprintf("已复制脱敏 Markdown（%d 条消息）", res.MessageCount))
			})
			return
		}
		dest, serr := w.saveFileFn("导出对话为 Markdown", res.Filename)
		if serr != nil {
			w.post(func() {
				w.st.StatusNotice.Set("导出对话失败：" + serr.Error())
			})
			return
		}
		if strings.TrimSpace(dest) == "" {
			return
		}
		if werr := os.WriteFile(dest, []byte(res.Markdown), 0o600); werr != nil {
			w.post(func() {
				w.st.StatusNotice.Set("写入导出文件失败：" + werr.Error())
			})
			return
		}
		w.post(func() {
			w.st.StatusNotice.Set("已导出 Markdown：" + filepath.Base(dest))
		})
	})
}
