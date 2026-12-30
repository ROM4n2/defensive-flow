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
