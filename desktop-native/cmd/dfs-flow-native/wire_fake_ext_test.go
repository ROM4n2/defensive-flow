package main

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (f *wireFakeBackend) ReadLocalQuotas(context.Context, app.ReadLocalQuotasRequest) (workflow.QuotaOverview, error) {
	return workflow.QuotaOverview{}, nil
}

func (f *wireFakeBackend) SendSideChatMessage(_ context.Context, req app.SendSideChatMessageRequest) (app.SendSideChatMessageResult, error) {
	return app.SendSideChatMessageResult{
		SessionID:  req.SessionID,
		RuntimeKey: req.SessionID + ":btw",
	}, nil
}

func (f *wireFakeBackend) CancelSideChatTurn(string) bool { return false }

func (f *wireFakeBackend) ResetSideChat(context.Context, string) error { return nil }
