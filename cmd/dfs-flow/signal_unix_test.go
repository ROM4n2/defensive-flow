//go:build !windows

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// TestWorkbenchStepCancelsOnSigterm 向本进程投递真实 SIGTERM，验证 wb step 经 signal.NotifyContext 取消并输出 cancelled 封套。
func TestWorkbenchStepCancelsOnSigterm(t *testing.T) {
	repo, specPath, digest := initCLITestRepo(t)
	root := filepath.Dir(specPath)

	var once sync.Once
	started := make(chan struct{})
	svc := app.NewService(func(string) (trial.Builder, error) {
		return wbScriptedBuilder{
			source: "claude",
			edit: func(ctx context.Context, _ string, _ workflow.Task, _ string) error {
				once.Do(func() { close(started) })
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

	// 父上下文只用于投递失败或超时的兜底取消；正常路径唯一取消源是真实 SIGTERM。
	parent, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()

	killErr := make(chan error, 1)
	go func() {
		<-started
		killErr <- syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()

	out.Reset()
	done := make(chan error, 1)
	go func() {
		done <- executeWithContext(parent, []string{"wb", "step", "--dir", runDir, "--json"}, &out, svc)
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected wb step cancelled by SIGTERM")
		}
	case <-time.After(60 * time.Second):
		cancelParent()
		t.Fatal("wb step did not return within 60s after SIGTERM")
	}
	if err := <-killErr; err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}

	env := decodeSingleEnvelope[app.RunView](t, out.Bytes())
	if env.OK || env.Error == nil || env.Error.Code != "cancelled" {
		t.Fatalf("unexpected SIGTERM envelope: %+v", env)
	}
	if env.Data == nil || env.Data.StopReason != "cancelled" {
		t.Fatalf("expected cancelled RunView after SIGTERM, got: %+v", env)
	}
}
