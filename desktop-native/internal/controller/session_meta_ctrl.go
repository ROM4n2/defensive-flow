package controller

import "github.com/ROM4n2/defensive-flow/internal/app"

// UpdateSessionMeta 更新会话标题或置顶状态，并刷新会话列表与活跃会话视图。
func (c *WorkbenchController) UpdateSessionMeta(req app.UpdateSessionMetaRequest) (app.SessionView, error) {
	view, err := c.svc.UpdateSessionMeta(req)
	if err != nil {
		c.emitErr(toAppError("input", err))
		return app.SessionView{}, err
	}
	if c.cb.OnSessionUpdated != nil {
		cp := view
		c.post(func() { c.cb.OnSessionUpdated(cp) })
	}
	_, _ = c.RefreshSessions("")
	return view, nil
}

// ExportSessionMarkdown 生成主河道或指定支流的脱敏 Markdown 导出结果。
func (c *WorkbenchController) ExportSessionMarkdown(req app.ExportSessionMarkdownRequest) (app.ExportSessionMarkdownResult, error) {
	res, err := c.svc.ExportSessionMarkdown(req)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.ExportSessionMarkdownResult{}, ae
	}
	return res, nil
}
