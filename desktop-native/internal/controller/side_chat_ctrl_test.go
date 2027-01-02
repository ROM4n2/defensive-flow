package controller

import (
	"context"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

type fakeSideChatBackend struct {
	lastReq   app.SendSideChatMessageRequest
	cancelled []string
	resetIDs  []string
}

func (f *fakeSideChatBackend) SendSideChatMessage(_ context.Context, req app.SendSideChatMessageRequest) (app.SendSideChatMessageResult, error) {
	f.lastReq = req
	if req.OnDelta != nil {
		req.OnDelta(app.SessionDeltaEvent{SessionID: req.SessionID, LaneID: "btw", MessageID: "b1", Kind: "text_delta", Delta: "你好"})
		req.OnDelta(app.SessionDeltaEvent{SessionID: req.SessionID, LaneID: "btw", MessageID: "b1", Kind: "text_delta", Delta: "世界"})
		req.OnDelta(app.SessionDeltaEvent{SessionID: req.SessionID, LaneID: "btw", MessageID: "b1", Kind: "done"})
	}
	return app.SendSideChatMessageResult{
		SessionID:  req.SessionID,
		RuntimeKey: req.SessionID + ":btw",
		Message:    app.SideChatMessage{ID: "b1", Sender: "assistant", Content: "你好世界", Status: "completed"},
	}, nil
}

func (f *fakeSideChatBackend) CancelSideChatTurn(sessionID string) bool {
	f.cancelled = append(f.cancelled, sessionID)
	return true
}

func (f *fakeSideChatBackend) ResetSideChat(_ context.Context, sessionID string) error {
	f.resetIDs = append(f.resetIDs, sessionID)
	return nil
}

func TestSideChatControllerStreamAndBringBack(t *testing.T) {
	fb := &fakeSideChatBackend{}
	var posted int
	ctrl := NewSideChatController(fb, func(fn func()) {
		posted++
		fn()
	})
	defer ctrl.Close()

	var states []LaneStreamState
	res, err := ctrl.Send(app.SendSideChatMessageRequest{
		SessionID: "s1",
		Message:   "追问",
		Quotes:    EvidenceQuotesToSideChat([]EvidenceQuote{{ID: "q1", Source: QuoteSourceSideChat, Label: "片段", Snippet: "abc"}}),
	}, func(ls LaneStreamState) {
		states = append(states, ls)
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if posted == 0 || len(states) != 3 || states[1].Text != "你好世界" || !states[2].Done {
		t.Fatalf("unexpected stream states: posted=%d states=%+v", posted, states)
	}

	if !ctrl.Cancel("s1") || len(fb.cancelled) != 1 || fb.cancelled[0] != "s1" {
		t.Fatalf("Cancel failed: %v", fb.cancelled)
	}
	if err := ctrl.Reset(t.Context(), "s1"); err != nil || len(fb.resetIDs) != 1 || fb.resetIDs[0] != "s1" {
		t.Fatalf("Reset failed: err=%v ids=%v", err, fb.resetIDs)
	}

	// Bring back 必须追加且保留非空主草稿。
	next := ApplyBringBackToMainDraft("主草稿内容", res.Message)
	if !strings.HasPrefix(next, "主草稿内容\n\n> [引用 旁聊") || !strings.Contains(next, "你好世界") {
		t.Fatalf("unexpected bring back draft:\n%s", next)
	}
	if got := ApplyBringBackToMainDraft("原样", app.SideChatMessage{Content: "   "}); got != "原样" {
		t.Fatalf("empty side chat message must not alter draft, got %q", got)
	}
}
