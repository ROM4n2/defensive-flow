package verifier

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type captureEnvRunner struct {
	lastSpec proc.Spec
	stdout   string
	stderr   string
}

func (r *captureEnvRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	r.lastSpec = spec
	if spec.Stdout != nil && r.stdout != "" {
		_, _ = spec.Stdout.Write([]byte(r.stdout))
	}
	if spec.Stderr != nil && r.stderr != "" {
		_, _ = spec.Stderr.Write([]byte(r.stderr))
	}
	return proc.Result{ExitCode: 0, Exited: true}, nil
}

func TestCommandChecker_StripsCredentialsAndRedactsLogs(t *testing.T) {
	const secretKey = "SYNTHETIC_API_KEY"
	const secretVal = "sk-synthetic-verifier-secret-123456"
	t.Setenv(secretKey, secretVal)

	runner := &captureEnvRunner{
		stdout: "output leaked " + secretVal + " and Bearer eyJhbGciOiJIUzI1NiJ9.abcdef",
		stderr: "err leaked ghp_1234567890abcdefghijklmnop",
	}
	checker := NewCommandChecker(runner)
	root := t.TempDir()
	workDir := t.TempDir()
	spec := workflow.CriterionSpec{
		ID:      "c-env",
		Kind:    workflow.CriterionKindCommand,
		Command: []string{"echo", "ok"},
	}
	ev, err := checker.Check(context.Background(), spec, CriterionContext{
		Root:         root,
		WorktreeDir:  workDir,
		CandidateSHA: strings.Repeat("a", 40),
		SpecVersion:  1,
		SpecSHA256:   strings.Repeat("b", 64),
	})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if ev.Status != workflow.CriterionStatusPassed {
		t.Fatalf("expected passed, got %s (%s)", ev.Status, ev.Summary)
	}
	for _, entry := range runner.lastSpec.Env {
		if strings.HasPrefix(strings.ToUpper(entry), secretKey+"=") {
			t.Fatalf("expected %s to be stripped from verifier child env", secretKey)
		}
	}
	// 检查落盘日志已脱敏
	foundLog := false
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		if strings.HasSuffix(path, ".log") || strings.HasSuffix(path, ".json") {
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return rerr
			}
			txt := string(data)
			if strings.Contains(txt, secretVal) || strings.Contains(txt, "ghp_1234567890abcdefghijklmnop") || strings.Contains(txt, "eyJhbGciOiJIUzI1NiJ9.abcdef") {
				t.Errorf("secret leaked in persisted verifier artifact %s: %s", path, txt)
			}
			if strings.HasSuffix(path, ".log") {
				foundLog = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk verifier root: %v", err)
	}
	if !foundLog {
		t.Fatalf("expected at least one persisted .log file under %s", root)
	}
}
