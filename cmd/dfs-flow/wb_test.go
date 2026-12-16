package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type wbFake struct{}

func (wbFake) Source() string { return "claude" }
func (wbFake) Edit(_ context.Context, d string, _ workflow.Task, _ string) error {
	return os.WriteFile(filepath.Join(d, "p.go"), []byte("package p\nconst X=1\n"), 0o600)
}

func TestWorkbenchCLIFlowAndStatusParity(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)

	repo := filepath.Join(root, "repo")
	git := func(args ...string) string {
		c := exec.Command("git", args...)
		c.Dir = repo
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	git("init", "-b", "main")
	git("config", "user.name", "wb")
	git("config", "user.email", "wb@example.org")
	for name, body := range map[string]string{
		"go.mod":    "module example.org/p\n\ngo 1.26\n",
		"p.go":      "package p\nconst X=0\n",
		"p_test.go": "package p\nimport \"testing\"\nfunc TestX(t *testing.T){if X!=1{t.Fatal(X)}}\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("commit", "-m", "base")

	task := workflow.Task{
		SchemaVersion: 1,
		Revision:      "1",
		Brief:         "set X=1",
		Acceptance:    "TestX passes",
		ADR:           "adr",
		Plan:          "plan",
		BaseSHA:       git("rev-parse", "HEAD"),
		EditPath:      "p.go",
		Package:       "example.org/p",
		Test:          "TestX",
	}
	taskBytes, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(root, "task.json")
	if err := os.WriteFile(specPath, taskBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := trial.TaskDigest(taskBytes)

	outDir := filepath.Join(root, "wb-run")
	svc := app.NewService(func(string) (trial.Builder, error) { return wbFake{}, nil })

	var out bytes.Buffer
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", outDir, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}

	inspectCLI := func() app.RunView {
		out.Reset()
		if err := executeWithService([]string{"status", "--json", outDir}, &out, svc); err != nil {
			t.Fatal(err)
		}
		var v app.RunView
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatal(err, out.String())
		}
		return v
	}

	v := inspectCLI()
	if v.Stage != workflow.Intake || v.Gate != workflow.GateConfirmTask || !v.Actions.CanConfirmTask {
		t.Fatalf("unexpected CLI init view: %+v", v)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "confirm", "--dir", outDir, "--confirm", digest}, &out, svc); err != nil {
		t.Fatal(err)
	}
	v = inspectCLI()
	if v.Stage != workflow.Build || v.Gate != workflow.GateNone || !v.Actions.CanExecuteStep {
		t.Fatalf("unexpected CLI confirm view: %+v", v)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", outDir, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	v = inspectCLI()
	if v.Stage != workflow.Verify || v.Gate != workflow.GateReviewDelivery || !v.Actions.CanConfirmDelivery || v.Progress.AttemptCount != 1 {
		t.Fatalf("unexpected CLI step view: %+v", v)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "deliver", "--dir", outDir, "--candidate", v.Candidate}, &out, svc); err != nil {
		t.Fatal(err)
	}
	v = inspectCLI()
	if v.Stage != workflow.Complete || v.Gate != workflow.GateNone || v.Actions.CanConfirmDelivery {
		t.Fatalf("unexpected CLI deliver view: %+v", v)
	}

	// 测试 wb return 在 confirm_task 闸门退回任务。
	outDir2 := filepath.Join(root, "wb-return-task")
	out.Reset()
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", outDir2, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := executeWithService([]string{"wb", "return", "--dir", outDir2, "--reason", "需求不完整"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	v2 := inspectCLI2(t, &out, outDir2, svc)
	if v2.StopReason != "user_returned" || v2.Stage != workflow.Intake {
		t.Fatalf("unexpected returned task CLI view: %+v", v2)
	}
}

func inspectCLI2(t *testing.T, out *bytes.Buffer, dir string, svc *app.Service) app.RunView {
	t.Helper()
	out.Reset()
	if err := executeWithService([]string{"status", "--json", filepath.Join(dir, "run.json")}, out, svc); err != nil {
		t.Fatal(err)
	}
	var v app.RunView
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}
