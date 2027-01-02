package controller

import (
	"context"
	"errors"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// QuotaBackend 收窄本地订阅额度只读快照端口，供集成员统一并入 Backend。
type QuotaBackend interface {
	ReadLocalQuotas(ctx context.Context, req app.ReadLocalQuotasRequest) (workflow.QuotaOverview, error)
}

var _ QuotaBackend = (*app.Service)(nil)

// ReadLocalQuotas 通过窄接口读取本地订阅额度概览；失败仅返回归一化错误，不弹窗打断主工作台。
func (c *WorkbenchController) ReadLocalQuotas(req app.ReadLocalQuotasRequest) (workflow.QuotaOverview, error) {
	if c == nil || c.isClosed() {
		return workflow.QuotaOverview{}, toAppError("env", context.Canceled)
	}
	qb, ok := c.svc.(QuotaBackend)
	if !ok {
		return workflow.QuotaOverview{}, toAppError("env", errors.New("当前后端不支持本地订阅额度查询"))
	}
	return ReadLocalQuotasWith(c.ctx, qb, req)
}

// ReadLocalQuotasWith 直接调用窄接口读取额度快照，便于单测与解耦挂接。
func ReadLocalQuotasWith(ctx context.Context, backend QuotaBackend, req app.ReadLocalQuotasRequest) (workflow.QuotaOverview, error) {
	if backend == nil {
		return workflow.QuotaOverview{}, toAppError("env", errors.New("额度后端未初始化"))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ov, err := backend.ReadLocalQuotas(ctx, req)
	if err != nil {
		return workflow.QuotaOverview{}, toAppError("env", err)
	}
	return workflow.CloneQuotaOverview(ov), nil
}
