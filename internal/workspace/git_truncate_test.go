package workspace

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

type stderrFakeRunner struct {
	stderr string
	res    proc.Result
	err    error
}

func (r stderrFakeRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	if spec.Stderr != nil {
		_, _ = spec.Stderr.Write([]byte(r.stderr))
	}
	return r.res, r.err
}

func TestGitBytesWithStdinTruncatesMultibyteStderrUTF8Safe(t *testing.T) {
	longStderr := "HEAD错误:" + strings.Repeat("中文日志🚀", 60) + ":TAIL致命原因"
	mgr := NewGitManager(stderrFakeRunner{
		stderr: longStderr,
		res:    proc.Result{ExitCode: 128},
	})
	_, err := mgr.gitBytes(t.Context(), t.TempDir(), "status")
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !utf8.ValidString(msg) {
		t.Fatalf("git error message is invalid UTF-8: %q", msg)
	}
	if !strings.Contains(msg, "\n...[omitted ") || !strings.Contains(msg, " bytes]...\n") {
		t.Fatalf("expected omitted bytes marker, got %q", msg)
	}
	if !strings.Contains(msg, "HEAD错误:") || !strings.Contains(msg, ":TAIL致命原因") {
		t.Fatalf("expected head and tail preserved, got %q", msg)
	}
}
