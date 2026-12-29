package speech

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeProcRunner struct {
	lastSpec proc.Spec
	stdout   string
	err      error
}

func (f *fakeProcRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	f.lastSpec = spec
	if f.err != nil {
		return proc.Result{}, f.err
	}
	if spec.Stdout != nil {
		_, _ = io.WriteString(spec.Stdout, f.stdout)
	}
	return proc.Result{Exited: true, ExitCode: 0}, nil
}

func TestOpenAICompatTranscriberMultipartAndRedaction(t *testing.T) {
	var gotAuth, gotLang, gotModel string
	tr := NewOpenAICompatTranscriber(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		gotModel = r.FormValue("model")
		gotLang = r.FormValue("language")
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(`{"text":"修复模型选择器"}`)),
			Header:     make(http.Header),
		}, nil
	}))

	cfg := workflow.SpeechConfig{OpenAIAPIKey: "sk-secret-123", OpenAIModel: "whisper-1", OpenAIBaseURL: "https://api.example.com/v1"}
	if ok, _ := tr.Ready(cfg); !ok {
		t.Fatal("expected Ready=true with API key")
	}
	if ok, _ := tr.Ready(workflow.SpeechConfig{}); ok {
		t.Fatal("expected Ready=false without API key or loopback URL")
	}

	text, err := tr.Transcribe(t.Context(), TranscribeRequest{Audio: []byte("wav"), Language: "auto", Config: cfg})
	if err != nil {
		t.Fatalf("Transcribe failed: %v", err)
	}
	if text != "修复模型选择器" || gotAuth != "Bearer sk-secret-123" || gotModel != "whisper-1" || gotLang != "" {
		t.Fatalf("unexpected request/response: text=%q auth=%q model=%q lang=%q", text, gotAuth, gotModel, gotLang)
	}

	// Error responses must redact API key.
	errTr := NewOpenAICompatTranscriber(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 401,
			Body:       io.NopCloser(strings.NewReader("bad key sk-secret-123")),
			Header:     make(http.Header),
		}, nil
	}))
	_, err = errTr.Transcribe(t.Context(), TranscribeRequest{Audio: []byte("wav"), Config: cfg})
	if err == nil || strings.Contains(err.Error(), "sk-secret-123") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}

func TestLocalWhisperAndCommandTranscribers(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "whisper-cli.exe")
	_ = os.WriteFile(bin, []byte("bin"), 0o600)
	modelFile := filepath.Join(dir, "ggml-base.bin")
	_ = os.WriteFile(modelFile, []byte("model"), 0o600)

	mm := NewModelManager(dir)
	runner := &fakeProcRunner{stdout: "本地识别结果\n"}
	wt := NewLocalWhisperTranscriber(runner, mm)
	cfg := workflow.SpeechConfig{LocalEngine: "whisper", LocalModelID: "base", LocalBinaryPath: bin}
	if ok, reason := wt.Ready(cfg); !ok {
		t.Fatalf("expected whisper ready, got %s", reason)
	}
	text, err := wt.Transcribe(t.Context(), TranscribeRequest{Audio: []byte("wav"), Language: "zh", Config: cfg})
	if err != nil || text != "本地识别结果" {
		t.Fatalf("whisper transcribe unexpected: text=%q err=%v", text, err)
	}
	if !slices.Contains(runner.lastSpec.Args, "-l") || !slices.Contains(runner.lastSpec.Args, "zh") {
		t.Fatalf("expected -l zh in args, got %v", runner.lastSpec.Args)
	}

	ct := NewLocalCommandTranscriber(runner)
	cmdCfg := workflow.SpeechConfig{LocalCommand: []string{bin, "--lang", "{lang}", "{file}"}}
	text, err = ct.Transcribe(t.Context(), TranscribeRequest{Audio: []byte("wav"), Language: "en", Config: cmdCfg})
	if err != nil || text != "本地识别结果" {
		t.Fatalf("command transcribe unexpected: text=%q err=%v", text, err)
	}
	if !slices.Contains(runner.lastSpec.Args, "en") {
		t.Fatalf("expected {lang} substituted, got %v", runner.lastSpec.Args)
	}
}

func TestModelManagerMirrorFallbackAndCleanup(t *testing.T) {
	dir := t.TempDir()
	mm := NewModelManager(dir)
	var tried []string
	mm.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		tried = append(tried, r.URL.Host)
		if r.URL.Host == "huggingface.co" {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("down")), Header: make(http.Header)}, nil
		}
		return &http.Response{
			StatusCode:    200,
			ContentLength: 5,
			Body:          io.NopCloser(bytes.NewReader([]byte("GGML!"))),
			Header:        make(http.Header),
		}, nil
	})

	var sawDone bool
	p, err := mm.DownloadModel(t.Context(), "tiny", "auto", func(pr workflow.SpeechDownloadProgress) {
		if pr.Done && pr.Source == "hf-mirror" {
			sawDone = true
		}
	})
	if err != nil {
		t.Fatalf("DownloadModel failed: %v", err)
	}
	if len(tried) != 2 || tried[0] != "huggingface.co" || tried[1] != "hf-mirror.com" || !sawDone {
		t.Fatalf("expected huggingface -> hf-mirror fallback, tried=%v done=%v", tried, sawDone)
	}
	if _, ok := mm.ModelPath("tiny"); !ok || p == "" {
		t.Fatal("expected tiny model present after download")
	}
	if _, err := mm.DownloadModel(t.Context(), "../evil", "auto", nil); err == nil {
		t.Fatal("expected path traversal model ID rejected")
	}
	if err := mm.DeleteModel("tiny"); err != nil {
		t.Fatalf("DeleteModel failed: %v", err)
	}
	if _, ok := mm.ModelPath("tiny"); ok {
		t.Fatal("expected tiny model removed after DeleteModel")
	}
}
