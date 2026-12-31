package app

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/speech"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeSpeechRecorder struct {
	wav      []byte
	stopErr  error
	canceled atomic.Int32
}

func (r *fakeSpeechRecorder) Start(_ context.Context, onLevel func(float32)) (speech.RecordingSession, error) {
	if onLevel != nil {
		onLevel(0.6)
	}
	return &fakeRecordingSession{parent: r}, nil
}

type fakeRecordingSession struct{ parent *fakeSpeechRecorder }

func (s *fakeRecordingSession) Stop() ([]byte, error) {
	if s.parent.stopErr != nil {
		return nil, s.parent.stopErr
	}
	return s.parent.wav, nil
}
func (s *fakeRecordingSession) Cancel() { s.parent.canceled.Add(1) }

type fakeAudioSessionRT struct {
	fakeControlsSessionRT
	audioSupported bool
	transcript     string
	gotAudioLen    int
}

func (f *fakeAudioSessionRT) EnsureSession(_ context.Context, req executor.SessionTurnRequest, onCtrl func(workflow.SessionControlsSnapshot)) (workflow.SessionControlsSnapshot, error) {
	f.lastReq = req
	snap := workflow.SessionControlsSnapshot{
		SessionKey:          req.SessionKey,
		ProfileID:           req.Profile.ID,
		Connected:           true,
		AudioInputSupported: f.audioSupported,
	}
	if onCtrl != nil {
		onCtrl(snap)
	}
	return snap, nil
}

func (f *fakeAudioSessionRT) TranscribeAudio(_ context.Context, _ executor.SessionTurnRequest, audio []byte, _, _ string) (string, error) {
	f.gotAudioLen = len(audio)
	return f.transcript, nil
}

func TestSpeechAvailabilityRoutingAndACPAudioFlow(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rec := &fakeSpeechRecorder{wav: []byte("RIFFmockWAVE")}
	rt := &fakeAudioSessionRT{audioSupported: true, transcript: "打开 diff 面板并对比"}
	reg := executor.NewProfileRegistry(
		executor.AgentProfile{ID: "agy-acp", Protocol: executor.ProtocolACP, Driver: "acp", Command: "fake", Roles: []workflow.Role{workflow.RolePlanner}},
		executor.AgentProfile{ID: "codex-acp", Protocol: executor.ProtocolACP, Driver: "acp", Command: "fake", Roles: []workflow.Role{workflow.RolePlanner}},
	)
	svc := NewServiceWithDeps(Dependencies{
		Sessions:       rt,
		Profiles:       reg,
		SessionsDir:    t.TempDir(),
		IndexStore:     NewFileRunIndexStore(t.TempDir() + "/idx.json"),
		AgentStore:     NewFileAgentConfigStore(t.TempDir() + "/agents.json"),
		SpeechRecorder: rec,
	})

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "agy-acp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.WarmSessionControls(t.Context(), created.Session.ID, "main", ""); err != nil {
		t.Fatal(err)
	}

	// agy-acp declares audio=true -> auto selects acp_audio.
	st := svc.SpeechAvailability(created.Session.ID, "main")
	if !st.Available || st.ActiveProvider != workflow.SpeechModeACPAudio {
		t.Fatalf("expected acp_audio available, got %+v", st)
	}

	var gotLevel float32
	recID, err := svc.StartVoiceRecording(t.Context(), created.Session.ID, "main", func(l float32) { gotLevel = l })
	if err != nil || recID == "" || gotLevel != 0.6 {
		t.Fatalf("StartVoiceRecording unexpected: id=%q level=%v err=%v", recID, gotLevel, err)
	}
	res, err := svc.StopVoiceRecordingAndTranscribe(t.Context(), recID)
	if err != nil {
		t.Fatalf("StopVoiceRecordingAndTranscribe failed: %v", err)
	}
	if res.Text != "打开 diff 面板并对比" || res.Provider != workflow.SpeechModeACPAudio || rt.gotAudioLen != len(rec.wav) {
		t.Fatalf("unexpected transcribe result: %+v gotAudioLen=%d", res, rt.gotAudioLen)
	}

	// Cancel path drops recording cleanly without calling TranscribeAudio.
	rt.gotAudioLen = 0
	recID2, err := svc.StartVoiceRecording(t.Context(), created.Session.ID, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.CancelVoiceRecording(recID2)
	if rec.canceled.Load() != 1 {
		t.Fatalf("expected canceled=1, got %d", rec.canceled.Load())
	}
	if _, err := svc.StopVoiceRecordingAndTranscribe(t.Context(), recID2); err == nil {
		t.Fatal("expected error stopping canceled recording")
	}

	// Switching to agent without audio capability hides voice dictation in auto mode.
	rt.audioSupported = false
	if _, err := svc.WarmSessionControls(t.Context(), created.Session.ID, "main", "codex-acp"); err != nil {
		t.Fatal(err)
	}
	stOff := svc.SpeechAvailability(created.Session.ID, "main")
	if stOff.Available {
		t.Fatalf("expected speech unavailable for non-audio agent in auto mode, got %+v", stOff)
	}

	// Enabling a ready independent STT makes voice dictation available even on codex-acp (auto prefers independent STT).
	regTr := speech.NewRegistry(&fakeIndependentTranscriber{id: workflow.SpeechModeOpenAICompat, label: "OpenAI 兼容 STT", ready: true, text: "来自独立STT"})
	svc.speechTranscribers = regTr
	stInd := svc.SpeechAvailability(created.Session.ID, "main")
	if !stInd.Available || stInd.ActiveProvider != workflow.SpeechModeOpenAICompat {
		t.Fatalf("expected auto to prefer ready independent STT on non-audio agent, got %+v", stInd)
	}
	recID3, err := svc.StartVoiceRecording(t.Context(), created.Session.ID, "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	res3, err := svc.StopVoiceRecordingAndTranscribe(t.Context(), recID3)
	if err != nil || res3.Text != "来自独立STT" || res3.Provider != workflow.SpeechModeOpenAICompat {
		t.Fatalf("unexpected independent STT result: res=%+v err=%v", res3, err)
	}
}

type fakeIndependentTranscriber struct {
	id    workflow.SpeechProviderMode
	label string
	ready bool
	text  string
}

func (f *fakeIndependentTranscriber) ID() workflow.SpeechProviderMode        { return f.id }
func (f *fakeIndependentTranscriber) Label() string                          { return f.label }
func (f *fakeIndependentTranscriber) Ready(workflow.SpeechConfig) (bool, string) { return f.ready, "" }
func (f *fakeIndependentTranscriber) Transcribe(context.Context, speech.TranscribeRequest) (string, error) {
	return f.text, nil
}
