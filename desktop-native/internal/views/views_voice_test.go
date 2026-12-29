package views

import (
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestComposerVoiceControlVisibilityAndStates(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{
			ID:        "s-voice",
			Repo:      "D:/repo/alpha",
			Title:     "语音测试",
			ProfileID: "codex-acp",
			UpdatedAt: time.Now(),
		},
	})
	st.Agents.Set([]app.AgentAvailability{
		{Profile: app.AgentProfile{ID: "codex-acp", Roles: []workflow.Role{workflow.RolePlanner}}, Available: true},
	})
	st.SelectedProfile.Set("codex-acp")

	var toggled, canceled int
	sh := NewWorkbenchShell(st, Actions{
		ControlsActions: ControlsActions{
			OnToggleVoice: func() { toggled++ },
			OnCancelVoice: func() { canceled++ },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	// Hidden when VoiceAvailable is false (e.g., codex-acp without independent STT).
	if tt.HasText("语音听写") {
		t.Fatal("expected mic button hidden when VoiceAvailable=false")
	}

	// Visible when VoiceAvailable is true (e.g., agy-acp).
	st.Controls.VoiceAvailable.Set(true)
	st.Controls.VoiceProviderLabel.Set("agy-acp 原生音频")
	tt.Frame()
	if err := tt.Click("语音听写"); err != nil {
		t.Fatalf("click mic button failed: %v", err)
	}
	if toggled != 1 {
		t.Fatalf("expected toggled=1, got %d", toggled)
	}

	// Recording state renders elapsed timer, stop, and cancel buttons.
	st.Controls.VoicePhase.Set("recording")
	st.Controls.VoiceLevel.Set(0.65)
	st.Controls.VoiceElapsedSec.Set(7)
	tt.Frame()
	if !tt.HasText("00:07") {
		t.Fatalf("expected elapsed 00:07 in recording state, got %v", tt.Texts())
	}
	if err := tt.Click("停止录音并转写"); err != nil {
		t.Fatalf("click stop recording failed: %v", err)
	}
	if toggled != 2 {
		t.Fatalf("expected toggled=2 after stop, got %d", toggled)
	}
	if err := tt.Click("取消录音"); err != nil {
		t.Fatalf("click cancel recording failed: %v", err)
	}
	if canceled != 1 {
		t.Fatalf("expected canceled=1, got %d", canceled)
	}

	// Transcribing state renders busy label.
	st.Controls.VoicePhase.Set("transcribing")
	tt.Frame()
	if !tt.HasText("转写中…") {
		t.Fatalf("expected transcribing badge, got %v", tt.Texts())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) != 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}
