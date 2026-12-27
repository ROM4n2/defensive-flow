package controller

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
)

// GetSettings 读取当前工作台偏好设置。
func (c *WorkbenchController) GetSettings() (app.WorkbenchSettings, error) {
	res, err := c.svc.GetSettings()
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.WorkbenchSettings{}, ae
	}
	c.post(func() {
		if c.cb.OnSettings != nil {
			c.cb.OnSettings(res)
		}
	})
	return res, nil
}

// UpdateSettings 原子更新工作台偏好设置并回传最新视图。
func (c *WorkbenchController) UpdateSettings(req app.UpdateSettingsRequest) (app.WorkbenchSettings, error) {
	res, err := c.svc.UpdateSettings(req)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.WorkbenchSettings{}, ae
	}
	c.post(func() {
		if c.cb.OnSettings != nil {
			c.cb.OnSettings(res)
		}
	})
	c.emitNotice("已保存工作台设置")
	return res, nil
}

// ReadDiagLog 只读读取最近 limit 条应用级诊断日志。
func (c *WorkbenchController) ReadDiagLog(limit int) (app.DiagLogView, error) {
	res, err := c.svc.ReadDiagLog(app.DiagLogReadRequest{Limit: limit})
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.DiagLogView{}, ae
	}
	return res, nil
}

// ExportDiagLog 将当前应用级诊断日志导出为独立快照文件。
func (c *WorkbenchController) ExportDiagLog(destPath string) (app.DiagLogExportResult, error) {
	res, err := c.svc.ExportDiagLog(destPath)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.DiagLogExportResult{}, ae
	}
	c.emitNotice("已导出诊断日志快照")
	return res, nil
}

// RecordClientDiag 向应用级诊断日志写入一条原生桌面端异常事件（不弹窗阻塞主流程）。
func (c *WorkbenchController) RecordClientDiag(op, code, message, detail string) {
	c.svc.RecordDiagEvent(app.DiagLogEntry{
		Source:  "desktop-native",
		Level:   "error",
		Op:      op,
		OK:      false,
		Code:    code,
		Message: message,
		Detail:  detail,
	})
}
