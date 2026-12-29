package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_PROC_HELPER") == "1" {
		runHelperProcess()
		return
	}
	os.Exit(m.Run())
}

func runHelperProcess() {
	mode := os.Getenv("PROC_HELPER_MODE")
	switch mode {
	case "echo_exit":
		code, _ := strconv.Atoi(os.Getenv("PROC_HELPER_CODE"))
		fmt.Fprint(os.Stdout, "hello-stdout")
		fmt.Fprint(os.Stderr, "hello-stderr")
		os.Exit(code)
	case "silent":
		time.Sleep(10 * time.Second)
	case "ticker":
		ticks, _ := strconv.Atoi(os.Getenv("PROC_HELPER_TICKS"))
		interval, _ := time.ParseDuration(os.Getenv("PROC_HELPER_INTERVAL"))
		if interval <= 0 {
			interval = 30 * time.Millisecond
		}
		for i := 0; i < ticks; i++ {
			fmt.Fprintf(os.Stdout, "tick-%d\n", i)
			time.Sleep(interval)
		}
	case "flood":
		for i := 0; ; i++ {
			fmt.Fprintf(os.Stdout, "flood-%d\n", i)
			time.Sleep(20 * time.Millisecond)
		}
	case "spawn_grandchild":
		pidFile := os.Getenv("PROC_HELPER_PIDFILE")
		gc := exec.Command(os.Args[0], "-test.run=^$")
		gc.Env = append(os.Environ(), "GO_WANT_PROC_HELPER=1", "PROC_HELPER_MODE=grandchild_sleep")
		if err := gc.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "start grandchild: %v\n", err)
			os.Exit(2)
		}
		if err := os.WriteFile(pidFile, []byte(strconv.Itoa(gc.Process.Pid)), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "write pidfile: %v\n", err)
			os.Exit(3)
		}
		fmt.Fprintf(os.Stdout, "ready:%d\n", gc.Process.Pid)
		time.Sleep(30 * time.Second)
	case "grandchild_sleep":
		time.Sleep(30 * time.Second)
	case "stdio_echo":
		buf, err := os.ReadFile(os.Stdin.Name())
		if err != nil {
			// On Windows/pipes os.Stdin.Name() may not be reopenable; read via stdin directly.
			data := make([]byte, 0, 128)
			tmp := make([]byte, 64)
			for {
				n, rerr := os.Stdin.Read(tmp)
				if n > 0 {
					data = append(data, tmp[:n]...)
				}
				if rerr != nil {
					break
				}
			}
			buf = data
		}
		fmt.Fprintf(os.Stdout, "echo:%s", string(buf))
		fmt.Fprint(os.Stderr, "stderr-ok")
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode: %q\n", mode)
		os.Exit(99)
	}
}

func helperSpec(mode string, extraEnv ...string) Spec {
	env := append(os.Environ(), "GO_WANT_PROC_HELPER=1", "PROC_HELPER_MODE="+mode)
	env = append(env, extraEnv...)
	return Spec{
		Path: os.Args[0],
		Args: []string{"-test.run=^$"},
		Env:  env,
	}
}

func TestOSRunnerNormalAndNonZeroExit(t *testing.T) {
	runner := NewOSRunner()

	var stdout, stderr bytes.Buffer
	spec := helperSpec("echo_exit", "PROC_HELPER_CODE=0")
	spec.Stdout = &stdout
	spec.Stderr = &stderr

	res, err := runner.Run(context.Background(), spec)
	if err != nil {
		t.Fatalf("expected nil error for exit 0, got %v", err)
	}
	if res.ExitCode != 0 || !res.Exited || res.Fault != FaultNone {
		t.Fatalf("unexpected result: %+v", res)
	}
	if stdout.String() != "hello-stdout" || stderr.String() != "hello-stderr" {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}

	spec = helperSpec("echo_exit", "PROC_HELPER_CODE=7")
	res, err = runner.Run(context.Background(), spec)
	if err == nil {
		t.Fatalf("expected non-nil error for exit 7")
	}
	if res.ExitCode != 7 || !res.Exited || res.Fault != FaultNone {
		t.Fatalf("expected exit 7 without fault, got %+v", res)
	}
}

func TestOSRunnerEmptyPath(t *testing.T) {
	runner := NewOSRunner()
	res, err := runner.Run(context.Background(), Spec{})
	if err == nil {
		t.Fatalf("expected error for empty path")
	}
	if res.Fault != FaultProcess {
		t.Fatalf("expected FaultProcess, got %+v", res)
	}
}

func TestOSRunnerIdleTimeout(t *testing.T) {
	runner := NewOSRunner()

	// 静默进程超过空闲窗口应被取消并标记 FaultIdleTimeout + ErrIdle。
	spec := helperSpec("silent")
	spec.IdleTimeout = 150 * time.Millisecond
	spec.CeilingTimeout = 3 * time.Second
	spec.GracePeriod = 200 * time.Millisecond

	start := time.Now()
	res, err := runner.Run(context.Background(), spec)
	elapsed := time.Since(start)
	if !errors.Is(err, ErrIdle) {
		t.Fatalf("expected ErrIdle, got %v (res=%+v)", err, res)
	}
	if res.Fault != FaultIdleTimeout {
		t.Fatalf("expected FaultIdleTimeout, got %+v", res)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("idle timeout took too long: %s", elapsed)
	}

	// 持续输出的慢命令不应被空闲超时误杀：
	// 总时长约 4.8s 大于空闲窗口 3s，只有空闲计时被持续输出不断重置时才会成功；
	// 空闲窗口预留余量以吸收 Windows 下 -race helper 子进程约 1–2s 的冷启动耗时。
	var out bytes.Buffer
	spec = helperSpec("ticker", "PROC_HELPER_TICKS=12", "PROC_HELPER_INTERVAL=400ms")
	spec.Stdout = &out
	spec.IdleTimeout = 3 * time.Second
	spec.CeilingTimeout = 20 * time.Second

	res, err = runner.Run(context.Background(), spec)
	if err != nil {
		t.Fatalf("expected slow outputting command to succeed, got %v (res=%+v)", err, res)
	}
	if res.ExitCode != 0 || !res.Exited || res.Fault != FaultNone {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !strings.Contains(out.String(), "tick-11") {
		t.Fatalf("expected tick-11 in output, got %q", out.String())
	}
}

func TestOSRunnerCeilingTimeout(t *testing.T) {
	runner := NewOSRunner()
	var out bytes.Buffer
	spec := helperSpec("flood")
	spec.Stdout = &out
	spec.IdleTimeout = 500 * time.Millisecond
	spec.CeilingTimeout = 220 * time.Millisecond
	spec.GracePeriod = 200 * time.Millisecond

	start := time.Now()
	res, err := runner.Run(context.Background(), spec)
	elapsed := time.Since(start)
	if !errors.Is(err, ErrCeiling) {
		t.Fatalf("expected ErrCeiling, got %v (res=%+v)", err, res)
	}
	if res.Fault != FaultCeilingTimeout {
		t.Fatalf("expected FaultCeilingTimeout, got %+v", res)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("ceiling timeout took too long: %s", elapsed)
	}
	if out.Len() == 0 {
		t.Fatalf("expected flood output before ceiling timeout")
	}
}

func TestOSRunnerCancelReapsGrandchildTree(t *testing.T) {
	runner := NewOSRunner()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")

	ready := make(chan int, 1)
	pr := &notifyWriter{onWrite: func(p []byte) {
		if strings.Contains(string(p), "ready:") {
			for _, line := range strings.Split(string(p), "\n") {
				if v, ok := strings.CutPrefix(strings.TrimSpace(line), "ready:"); ok {
					if pid, err := strconv.Atoi(v); err == nil {
						select {
						case ready <- pid:
						default:
						}
					}
				}
			}
		}
	}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spec := helperSpec("spawn_grandchild", "PROC_HELPER_PIDFILE="+pidFile)
	spec.Stdout = pr
	spec.GracePeriod = 200 * time.Millisecond

	type runOutcome struct {
		res Result
		err error
	}
	done := make(chan runOutcome, 1)
	go func() {
		res, err := runner.Run(ctx, spec)
		done <- runOutcome{res: res, err: err}
	}()

	var gcPID int
	select {
	case gcPID = <-ready:
	case outcome := <-done:
		t.Fatalf("command exited before grandchild ready: %+v", outcome)
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatalf("timed out waiting for grandchild ready")
	}

	if !processAliveForTest(gcPID) {
		t.Fatalf("expected grandchild pid %d to be alive before cancel", gcPID)
	}

	cancel()

	select {
	case outcome := <-done:
		if outcome.res.Fault != FaultCancelled {
			t.Fatalf("expected FaultCancelled, got %+v (err=%v)", outcome.res, outcome.err)
		}
		if !errors.Is(outcome.err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", outcome.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for cancelled command to exit")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processAliveForTest(gcPID) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("grandchild pid %d is still alive after parent cancellation", gcPID)
}

func TestOSRunnerPreCancelledContext(t *testing.T) {
	runner := NewOSRunner()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res, err := runner.Run(ctx, helperSpec("echo_exit", "PROC_HELPER_CODE=0"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if res.Fault != FaultCancelled || res.Exited {
		t.Fatalf("unexpected result for pre-cancelled ctx: %+v", res)
	}
}

func TestCachedLookPathInvalidatesOnEnvChange(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	exeName := "dfs-proc-probe-bin"
	fileName := exeName
	if runtime.GOOS == "windows" {
		fileName = exeName + ".exe"
	}
	bin1 := filepath.Join(dir1, fileName)
	bin2 := filepath.Join(dir2, fileName)
	if err := os.WriteFile(bin1, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin2, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	calls := 0
	prevLook := lookPathFunc
	lookPathFunc = func(name string) (string, error) {
		calls++
		return exec.LookPath(name)
	}
	t.Cleanup(func() {
		lookPathFunc = prevLook
		resetLookupCache()
	})
	resetLookupCache()

	t.Setenv("PATH", dir1)
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".EXE;.CMD;.BAT")
	}

	p1, err := CachedLookPath(exeName)
	if err != nil {
		t.Fatalf("first CachedLookPath failed: %v", err)
	}
	if !samePath(p1, bin1) {
		t.Fatalf("got %q, want %q", p1, bin1)
	}
	if calls != 1 {
		t.Fatalf("expected 1 lookup call, got %d", calls)
	}

	p2, err := CachedLookPath(exeName)
	if err != nil {
		t.Fatalf("second CachedLookPath failed: %v", err)
	}
	if !samePath(p2, bin1) || calls != 1 {
		t.Fatalf("expected cache hit (calls=1, path=%q), got calls=%d path=%q", bin1, calls, p2)
	}

	t.Setenv("PATH", dir2)
	p3, err := CachedLookPath(exeName)
	if err != nil {
		t.Fatalf("third CachedLookPath after PATH change failed: %v", err)
	}
	if !samePath(p3, bin2) || calls != 2 {
		t.Fatalf("expected cache miss after PATH change (calls=2, path=%q), got calls=%d path=%q", bin2, calls, p3)
	}

	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".EXE")
		if _, err := CachedLookPath(exeName); err != nil {
			t.Fatalf("fourth CachedLookPath after PATHEXT change failed: %v", err)
		}
		if calls != 3 {
			t.Fatalf("expected cache miss after PATHEXT change, got calls=%d", calls)
		}
	}
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

type notifyWriter struct {
	buf     bytes.Buffer
	onWrite func([]byte)
}

func (w *notifyWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	if w.onWrite != nil {
		w.onWrite(w.buf.Bytes())
	}
	return len(p), nil
}
