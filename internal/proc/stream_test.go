package proc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestOSStarterBidirectionalStdio(t *testing.T) {
	starter := NewOSStarter()
	spec := helperSpec("stdio_echo")

	p, err := starter.Start(context.Background(), spec)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer p.Stdout().Close()
	defer p.Stderr().Close()

	if _, err := io.WriteString(p.Stdin(), "ping-acp"); err != nil {
		t.Fatalf("write stdin: %v", err)
	}
	if err := p.Stdin().Close(); err != nil {
		t.Fatalf("close stdin: %v", err)
	}

	var stdout, stderr bytes.Buffer
	outDone := make(chan error, 1)
	errDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(&stdout, p.Stdout())
		outDone <- err
	}()
	go func() {
		_, err := io.Copy(&stderr, p.Stderr())
		errDone <- err
	}()

	res, err := p.Wait()
	if err != nil {
		t.Fatalf("expected nil wait error, got %v (res=%+v)", err, res)
	}
	if res.ExitCode != 0 || !res.Exited || res.Fault != FaultNone {
		t.Fatalf("unexpected result: %+v", res)
	}
	if err := <-outDone; err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	if err := <-errDone; err != nil {
		t.Fatalf("read stderr: %v", err)
	}
	if stdout.String() != "echo:ping-acp" {
		t.Fatalf("stdout = %q, want %q", stdout.String(), "echo:ping-acp")
	}
	if stderr.String() != "stderr-ok" {
		t.Fatalf("stderr = %q, want %q", stderr.String(), "stderr-ok")
	}
}

func TestOSStarterTouchActivityAndIdleTimeoutReapsTree(t *testing.T) {
	starter := NewOSStarter()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")

	spec := helperSpec("spawn_grandchild", "PROC_HELPER_PIDFILE="+pidFile)
	spec.IdleTimeout = 200 * time.Millisecond
	spec.CeilingTimeout = 5 * time.Second
	spec.GracePeriod = 200 * time.Millisecond

	p, err := starter.Start(context.Background(), spec)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer p.Stdin().Close()
	defer p.Stdout().Close()
	defer p.Stderr().Close()

	gcPID := waitForReadyPID(t, p.Stdout())
	if !processAliveForTest(gcPID) {
		t.Fatalf("expected grandchild pid %d to be alive", gcPID)
	}

	// 持续调用 TouchActivity 超过 IdleTimeout（共 450ms），进程不应被误杀。
	ticker := time.NewTicker(50 * time.Millisecond)
	keepUntil := time.Now().Add(450 * time.Millisecond)
	for time.Now().Before(keepUntil) {
		<-ticker.C
		p.TouchActivity()
	}
	ticker.Stop()

	if !processAliveForTest(gcPID) {
		t.Fatalf("grandchild pid %d died despite active TouchActivity()", gcPID)
	}

	// 停止活动后应触发 FaultIdleTimeout 并回收整棵子/孙进程树。
	waitDone := make(chan struct {
		res Result
		err error
	}, 1)
	go func() {
		res, err := p.Wait()
		waitDone <- struct {
			res Result
			err error
		}{res: res, err: err}
	}()

	select {
	case out := <-waitDone:
		if !errors.Is(out.err, ErrIdle) {
			t.Fatalf("expected ErrIdle, got %v (res=%+v)", out.err, out.res)
		}
		if out.res.Fault != FaultIdleTimeout {
			t.Fatalf("expected FaultIdleTimeout, got %+v", out.res)
		}
	case <-time.After(3 * time.Second):
		_ = p.Terminate(100 * time.Millisecond)
		t.Fatalf("timed out waiting for idle timeout")
	}

	waitProcessDead(t, gcPID, 2*time.Second)
}

func TestOSStarterContextCancelReapsTree(t *testing.T) {
	starter := NewOSStarter()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spec := helperSpec("spawn_grandchild", "PROC_HELPER_PIDFILE="+pidFile)
	spec.GracePeriod = 200 * time.Millisecond

	p, err := starter.Start(ctx, spec)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer p.Stdin().Close()
	defer p.Stdout().Close()
	defer p.Stderr().Close()

	gcPID := waitForReadyPID(t, p.Stdout())
	if !processAliveForTest(gcPID) {
		t.Fatalf("expected grandchild pid %d to be alive", gcPID)
	}

	cancel()
	res, err := p.Wait()
	if res.Fault != FaultCancelled {
		t.Fatalf("expected FaultCancelled, got %+v (err=%v)", res, err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	waitProcessDead(t, gcPID, 2*time.Second)
}

func TestOSStarterTerminateReapsTreeAndIsIdempotent(t *testing.T) {
	starter := NewOSStarter()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")

	spec := helperSpec("spawn_grandchild", "PROC_HELPER_PIDFILE="+pidFile)
	spec.GracePeriod = 200 * time.Millisecond

	p, err := starter.Start(context.Background(), spec)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer p.Stdout().Close()
	defer p.Stderr().Close()

	gcPID := waitForReadyPID(t, p.Stdout())
	if !processAliveForTest(gcPID) {
		t.Fatalf("expected grandchild pid %d to be alive", gcPID)
	}

	if err := p.Terminate(150 * time.Millisecond); err != nil {
		t.Fatalf("Terminate failed: %v", err)
	}
	// 再次调用 Terminate 必须幂等且不报错。
	if err := p.Terminate(150 * time.Millisecond); err != nil {
		t.Fatalf("second Terminate failed: %v", err)
	}
	res, err := p.Wait()
	if res.Fault != FaultCancelled {
		t.Fatalf("expected FaultCancelled after Terminate, got %+v (err=%v)", res, err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled after Terminate, got %v", err)
	}
	waitProcessDead(t, gcPID, 2*time.Second)
}

func TestOSStarterRejectsInvalidSpecs(t *testing.T) {
	starter := NewOSStarter()
	if _, err := starter.Start(context.Background(), Spec{}); err == nil {
		t.Fatal("expected error for empty path")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := starter.Start(ctx, helperSpec("echo_exit")); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	spec := helperSpec("echo_exit")
	spec.Stdout = &bytes.Buffer{}
	if _, err := starter.Start(context.Background(), spec); err == nil {
		t.Fatal("expected error when Spec.Stdout is set for Start")
	}
}

func waitForReadyPID(t *testing.T, r io.Reader) int {
	t.Helper()
	lineCh := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		tmp := make([]byte, 64)
		for {
			n, err := r.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				if strings.Contains(buf.String(), "\n") {
					lineCh <- buf.String()
					return
				}
			}
			if err != nil {
				lineCh <- buf.String()
				return
			}
		}
	}()
	select {
	case text := <-lineCh:
		for _, line := range strings.Split(text, "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "ready:"); ok {
				if pid, err := strconv.Atoi(v); err == nil && pid > 0 {
					return pid
				}
			}
		}
		t.Fatalf("did not receive ready:<pid>, got %q", text)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for grandchild ready line")
	}
	return 0
}

func waitProcessDead(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAliveForTest(pid) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("grandchild pid %d is still alive after %s", pid, timeout)
}
