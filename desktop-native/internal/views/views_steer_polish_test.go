package views

import (
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestSteerStashOutlineDatesAndFontScale(t *testing.T) {
	st := NewUIState()
	now := time.Now()
	var steeredText string
	var stashed, tookID string
	sh := NewWorkbenchShell(st, Actions{
		ComposerMediaActions: ComposerMediaActions{
			OnSteerPrompt: func(_, msg, _ string, _ []workflow.PromptAttachment) {
				steeredText = msg
			},
			OnStashDraft:       func(lane string) { stashed = lane },
			OnTakeStashedDraft: func(_, id string) { tookID = id },
		},
	})

	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "sess-1", Repo: "D:/demo", RepoName: "demo", Title: "Demo", ProfileID: "coord"},
		Messages: []app.SessionMessage{
			{ID: "u1", Sender: "user", Content: "yesterday question", CreatedAt: now.AddDate(0, 0, -1)},
			{ID: "a1", Sender: "assistant", Content: "reply", Status: "completed", CreatedAt: now.AddDate(0, 0, -1)},
			{ID: "u2", Sender: "user", Content: "today question", CreatedAt: now},
		},
	})
	st.MainSending.Set(map[string]bool{"sess-1": true})
	st.DraftMain.Set("steer correction")
	st.Media.SetQueueForLane("sess-1:main", controller.LaneQueueState{
		Items: []controller.QueuedPrompt{{ID: "q-s1", Text: "queued steer", Mode: controller.QueueModeSteer}},
	})
	st.Media.SetStashedForLane("sess-1:main", []controller.StashedDraft{
		{ID: "st-1", Text: "saved idea", CreatedAt: now},
	})
	st.FontScale.Set(1.15)

	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	for _, want := range []string{"昨天", "今天", "纠偏", "大纲 (2)", "暂存 (1)"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q rendered, got %v", want, tt.Texts())
		}
	}
	if err := tt.Click("优先纠偏"); err != nil {
		t.Fatalf("click steer button failed: %v", err)
	}
	if steeredText != "steer correction" {
		t.Fatalf("expected steeredText='steer correction', got %q", steeredText)
	}
	if err := tt.Click("对话大纲"); err != nil {
		t.Fatalf("click outline popover failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("大纲跳转:u1"); err != nil {
		t.Fatalf("click outline item failed: %v", err)
	}
	if err := tt.Click("暂存草稿"); err != nil {
		t.Fatalf("click stash popover failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("暂存当前输入"); err != nil {
		t.Fatalf("click stash current input failed: %v", err)
	}
	if stashed != "sess-1:main" {
		t.Fatalf("expected stashed=sess-1:main, got %q", stashed)
	}
	if err := tt.Click("恢复暂存:st-1"); err != nil {
		t.Fatalf("click restore stash failed: %v", err)
	}
	if tookID != "st-1" {
		t.Fatalf("expected tookID=st-1, got %q", tookID)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("owned writes: %v", ow)
	}
}
