package workflow

import "testing"

func TestNormalizeSpeechConfigDefaultsAndTrimming(t *testing.T) {
	cfg := NormalizeSpeechConfig(SpeechConfig{})
	if cfg.Mode != SpeechModeAuto || cfg.Language != "auto" || cfg.LocalEngine != "whisper" || cfg.LocalModelID != "base" || cfg.MirrorPreference != "auto" || cfg.OpenAIModel != "whisper-1" || cfg.OpenAIAPIKeyEnv != "OPENAI_API_KEY" {
		t.Fatalf("unexpected default SpeechConfig: %+v", cfg)
	}

	custom := NormalizeSpeechConfig(SpeechConfig{
		Mode:             "  OPENAI_COMPATIBLE ",
		Language:         " zh ",
		LocalEngine:      "SHERPA",
		LocalModelID:     " sensevoice-small ",
		MirrorPreference: "hf-mirror",
		OpenAIBaseURL:    " https://api.example.com/v1/ ",
		OpenAIModel:      " whisper-large-v3 ",
		OpenAIAPIKey:     " sk-test ",
		LocalCommand:     []string{"whisper-cli", "-m", "m.bin"},
	})
	if custom.Mode != SpeechModeOpenAICompat || custom.Language != "zh" || custom.LocalEngine != "sherpa" || custom.MirrorPreference != "hf-mirror" || custom.OpenAIBaseURL != "https://api.example.com/v1" || custom.OpenAIModel != "whisper-large-v3" || custom.OpenAIAPIKey != "sk-test" {
		t.Fatalf("unexpected normalized custom SpeechConfig: %+v", custom)
	}

	// CloneSessionControls preserves AudioInputSupported.
	orig := SessionControlsSnapshot{Connected: true, AudioInputSupported: true}
	cloned := CloneSessionControls(orig)
	if !cloned.AudioInputSupported {
		t.Fatal("expected AudioInputSupported preserved by CloneSessionControls")
	}
}
