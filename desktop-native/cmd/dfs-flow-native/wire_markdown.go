package main

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/egoist/mygo/ui"
)

// initMarkdownOptions 复用 MyGo v1.0.0-beta.19 内置 markdown.Options（保留 DefaultCodeBlock 语法高亮与复制按钮），
// 接入行内代码路径与链接跳转右侧检查器「项目文件」。
func (w *runtimeWiring) initMarkdownOptions() {
	if w.st == nil {
		return
	}
	w.st.MDOptions.PreserveLineBreaks = true
	w.st.MDOptions.CodeLink = func(code string) (string, bool) {
		repo := w.activeRepo()
		if repo == "" {
			return "", false
		}
		rel, line, ok := controller.ResolveRepoFileLink(code, repo, repo)
		if !ok {
			return "", false
		}
		return controller.EncodeDFSFileLink(rel, line), true
	}
	w.st.MDOptions.OnLink = func(dest string) bool {
		if rel, _, ok := controller.DecodeDFSFileLink(dest); ok {
			w.openRepoFileFromGraph(rel)
			return true
		}
		repo := w.activeRepo()
		if repo == "" {
			return false
		}
		if rel, _, ok := controller.ResolveRepoFileLink(dest, repo, repo); ok {
			w.openRepoFileFromGraph(rel)
			return true
		}
		return false
	}
	w.st.MDOptions.LinkMenu = func(m *ui.Menu, dest string) {
		rel, _, ok := controller.DecodeDFSFileLink(dest)
		if !ok {
			return
		}
		m.Item("在右侧打开文件").OnClick(func() {
			w.openRepoFileFromGraph(rel)
		})
		m.Item("复制相对路径").OnClick(func() {
			if w.copyTextFn != nil {
				w.copyTextFn(rel)
			}
			w.st.StatusNotice.Set("已复制路径：" + rel)
		})
		m.Separator()
		m.EditItems()
	}
}
