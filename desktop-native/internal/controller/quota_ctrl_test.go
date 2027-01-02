package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type stubQuotaBackend struct {
	gotReq app.ReadLocalQuotasRequest
	ov     workflow.QuotaOverview
	err    error
}

func (s *stubQuotaBackend) ReadLocalQuotas(_ context.Context, req app.ReadLocalQuotasRequest) (workflow.QuotaOverview, error) {
	s.gotReq = req
	if s.err != nil {
		return workflow.QuotaOverview{}, s.err
	}
	return s.ov, nil
}

func TestReadLocalQuotasWithClonesAndNormalizesError(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	stub := &stubQuotaBackend{
		ov: workflow.QuotaOverview{
			UpdatedAt: now,
			Providers: []workflow.ProviderQuotaSnapshot{
				{
					Provider:    workflow.QuotaProviderCodex,
					DisplayName: "Codex",
					Status:      workflow.QuotaStatusOK,
					Source:      workflow.QuotaSourceLocalJSONL,
					Windows:     []workflow.QuotaWindow{{ID: "primary", Label: "5h", RemainingPct: 80, Available: true}},
				},
			},
		},
	}

	got, err := ReadLocalQuotasWith(context.Background(), stub, app.ReadLocalQuotasRequest{ForceRefresh: true})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !stub.gotReq.ForceRefresh || stub.gotReq.IncludeCLIProbe {
		t.Fatalf("unexpected forwarded request: %+v", stub.gotReq)
	}
	got.Providers[0].Windows[0].RemainingPct = 1
	if stub.ov.Providers[0].Windows[0].RemainingPct != 80 {
		t.Fatalf("expected overview cloned before returning")
	}

	stub.err = errors.New("probe boom")
	if _, err := ReadLocalQuotasWith(context.Background(), stub, app.ReadLocalQuotasRequest{}); err == nil {
		t.Fatal("expected normalized error")
	}
}

func TestWorkbenchControllerReadLocalQuotasThroughBackend(t *testing.T) {
	var errCount int
	ctrl := NewWorkbenchController(&fakeBackend{}, ControllerCallbacks{
		OnError: func(*app.AppError) { errCount++ },
	})
	defer ctrl.Close()

	// QuotaBackend 已并入 Backend，通过控制器读取应成功且不触发弹窗 OnError。
	if _, err := ctrl.ReadLocalQuotas(app.ReadLocalQuotasRequest{}); err != nil {
		t.Fatalf("expected ReadLocalQuotas via Backend to succeed, got %v", err)
	}
	if errCount != 0 {
		t.Fatalf("expected quota call not to emit modal OnError, got %d", errCount)
	}

	ctrl.Close()
	if _, err := ctrl.ReadLocalQuotas(app.ReadLocalQuotasRequest{}); err == nil {
		t.Fatal("expected canceled error after controller closed")
	}
	if errCount != 0 {
		t.Fatalf("expected closed quota failure not to emit modal OnError, got %d", errCount)
	}
}
