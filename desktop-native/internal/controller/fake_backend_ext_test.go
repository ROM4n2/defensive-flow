package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (f *fakeBackend) ReadLocalQuotas(context.Context, app.ReadLocalQuotasRequest) (workflow.QuotaOverview, error) {
	return workflow.QuotaOverview{}, nil
}

func (f *fakeBackend) SendSideChatMessage(_ context.Context, req app.SendSideChatMessageRequest) (app.SendSideChatMessageResult, error) {
	return app.SendSideChatMessageResult{
		SessionID:  req.SessionID,
		RuntimeKey: req.SessionID + ":btw",
	}, nil
}

func (f *fakeBackend) CancelSideChatTurn(string) bool { return false }

func (f *fakeBackend) ResetSideChat(context.Context, string) error { return nil }
