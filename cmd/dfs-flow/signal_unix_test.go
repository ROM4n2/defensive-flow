//go:build !windows

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// TestWorkbenchStepCancelsOnSigterm 向本进程投递真实 SIGTERM，验证 wb step 经 signal.NotifyContext 取消并输出 cancelled 封套。
func TestWorkbenchStepCancelsOnSigterm(t *testing.T) {
	repo, specPath, digest := initCLITestRepo(t)
	root := filepath.Dir(specPath)

	started := make(chan struct{})
	svc := app.NewService(func(string) (trial.Builder, error) {
		return wbScriptedBuilder{
			source: "claude",
			edit: func(ctx context.Context, _ string, _ workflow.Task, _ string) error {
				close(started)
				<-ctx.Done()
				return ctx.Err()
			},
		}, nil
	})

	runDir := filepath.Join(root, "wb-sigterm")
	var out bytes.Buffer
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--out", runDir, "--builder", "claude"}, &out, svc); err != nil {
		t.Fatal(err)
	}
	if err := executeWithService([]string{"wb", "confirm", "--dir", runDir, "--confirm", digest}, &out, svc); err != nil {
		t.Fatal(err)
	}

	// 执行器已在 signal.NotifyContext 注册之后进入，此时投递 SIGTERM 不会触发进程默认终止。
	go func() {
		<-started
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Errorf("send SIGTERM: %v", err)
		}
	}()

	out.Reset()
	if err := executeWithService([]string{"wb", "step", "--dir", runDir, "--json"}, &out, svc); err == nil {
		t.Fatal("expected wb step cancelled by SIGTERM")
	}
	env := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if env.OK || env.Error == nil || env.Error.Code != "cancelled" {
		t.Fatalf("unexpected SIGTERM envelope: %+v", env)
	}
	if env.Data == nil || env.Data.StopReason != "cancelled" {
		t.Fatalf("expected cancelled RunView after SIGTERM, got: %+v", env)
	}
}
