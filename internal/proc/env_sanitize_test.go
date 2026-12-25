package proc

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func envToMap(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		m[strings.ToUpper(k)] = v
	}
	return m
}

func TestFilterExecutorEnv(t *testing.T) {
	hostEnv := []string{
		"PATH=/usr/bin",
		"SYSTEMROOT=C:\\Windows",
		"TEMP=C:\\Temp",
		"USERPROFILE=" + filepath.Join("Users", "demo"),
		"HOME=/var/tmp/demo",
		"LC_ALL=en_US.UTF-8",
		"XDG_CONFIG_HOME=/var/tmp/demo/.config",
		"OPENAI_API_KEY=sk-synthetic-openai-1234567890",
		"GITHUB_TOKEN=ghp_synthetic1234567890abcdef",
		"AWS_SECRET_ACCESS_KEY=synthetic-aws-secret-value",
		"CUSTOM_SERVICE_TOKEN=synthetic-custom-token-9999",
		"ALLOWED_AUTH_KEY=allow-me-please",
		"RANDOM_HOST_VAR=drop-me",
	}

	got := envToMap(FilterExecutorEnv(hostEnv, []string{"ALLOWED_AUTH_KEY"}, map[string]string{"DFS_MODE": "strict"}))

	for _, mustKeep := range []string{"PATH", "SYSTEMROOT", "TEMP", "USERPROFILE", "HOME", "LC_ALL", "XDG_CONFIG_HOME", "ALLOWED_AUTH_KEY", "DFS_MODE"} {
		if _, ok := got[mustKeep]; !ok {
			t.Errorf("expected FilterExecutorEnv to retain %s, got map keys %v", mustKeep, got)
		}
	}
	if got["ALLOWED_AUTH_KEY"] != "allow-me-please" {
		t.Fatalf("unexpected ALLOWED_AUTH_KEY: %q", got["ALLOWED_AUTH_KEY"])
	}
	if got["DFS_MODE"] != "strict" {
		t.Fatalf("unexpected DFS_MODE: %q", got["DFS_MODE"])
	}
	for _, mustDrop := range []string{"OPENAI_API_KEY", "GITHUB_TOKEN", "AWS_SECRET_ACCESS_KEY", "CUSTOM_SERVICE_TOKEN", "RANDOM_HOST_VAR"} {
		if _, ok := got[mustDrop]; ok {
			t.Errorf("expected FilterExecutorEnv to strip %s", mustDrop)
		}
	}
}

func TestStripCredentialEnv_ChildAndGrandchild(t *testing.T) {
	const secretKey = "DFS_SYNTHETIC_CHILD_SECRET"
	const secretVal = "synthetic-secret-never-inherit-987654"
	t.Setenv(secretKey, secretVal)

	stripped := StripCredentialEnv(os.Environ(), []string{secretKey})
	gotMap := envToMap(stripped)
	if _, ok := gotMap[secretKey]; ok {
		t.Fatalf("StripCredentialEnv failed to remove %s", secretKey)
	}

	runner := NewOSRunner()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var stdout, stderr bytes.Buffer
	var spec Spec
	if runtime.GOOS == "windows" {
		spec = Spec{
			Path:   "pwsh",
			Args:   []string{"-NoProfile", "-Command", "Write-Output ('CHILD=' + [Environment]::GetEnvironmentVariable('" + secretKey + "')); pwsh -NoProfile -Command 'Write-Output (\"GRANDCHILD=\" + [Environment]::GetEnvironmentVariable(\"" + secretKey + "\"))'"},
			Env:    stripped,
			Stdout: &stdout,
			Stderr: &stderr,
		}
	} else {
		spec = Spec{
			Path:   "sh",
			Args:   []string{"-c", "echo CHILD=$" + secretKey + "; sh -c 'echo GRANDCHILD=$" + secretKey + "'"},
			Env:    stripped,
			Stdout: &stdout,
			Stderr: &stderr,
		}
	}
	res, err := runner.Run(ctx, spec)
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("subprocess failed: res=%+v err=%v stderr=%s", res, err, stderr.String())
	}
	out := stdout.String()
	if strings.Contains(out, secretVal) {
		t.Fatalf("secret leaked into child/grandchild output: %q", out)
	}
	if !strings.Contains(out, "CHILD=") || !strings.Contains(out, "GRANDCHILD=") {
		t.Fatalf("unexpected probe output: %q", out)
	}
}

func TestSecretRedactor(t *testing.T) {
	openAIKey := "sk-" + "proj1234567890abcdef1234"
	ghClassic := "ghp_" + "1234567890abcdefghijklmnop"
	ghOAuth := "gho_" + "1234567890abcdefghijklmnop"
	ghFine := "github_" + "pat_11ABCDEFG_0123456789abcdef"
	awsKey := "AKIA" + "IOSFODNN7EXAMPLE"
	bearerTok := "eyJhbGciOiJIUzI1NiJ9.abcdef"
	pemBody := "MIIEowIBAAKCAQEA"
	pemBlock := "-----BEGIN " + "RSA PRIVATE KEY-----\n" + pemBody + "\n-----END " + "RSA PRIVATE KEY-----"

	redactor := NewSecretRedactor("my-synth-secret-value", "short")
	input := strings.Join([]string{
		"normal short word stays intact",
		"known=my-synth-secret-value",
		"openai=" + openAIKey,
		"gh=" + ghClassic,
		"gho=" + ghOAuth,
		"pat=" + ghFine,
		"aws=" + awsKey,
		"auth: Bearer " + bearerTok,
		pemBlock,
	}, "\n")

	out := redactor.Redact(input)
	if !strings.Contains(out, "normal short word stays intact") {
		t.Fatalf("short word (< 8 bytes) must not be corrupted: %q", out)
	}
	for _, secret := range []string{
		"my-synth-secret-value",
		openAIKey,
		ghClassic,
		ghOAuth,
		ghFine,
		awsKey,
		bearerTok,
		pemBody,
	} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q was not redacted in output:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] placeholder in output: %q", out)
	}
}
