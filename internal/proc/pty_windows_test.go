//go:build windows

package proc

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPTYChildHelper(t *testing.T) {
	if os.Getenv("DFS_PTY_HELPER") != "1" {
		return
	}
	fmt.Printf("READY PID=%d\r\n", os.Getpid())
	sc := bufio.NewScanner(os.Stdin)
	if sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		fmt.Printf("ECHO=%s\r\n", line)
		if line == "sleep" {
			time.Sleep(10 * time.Second)
		}
	}
	os.Exit(0)
}

func TestPTYWindowsLifecycleAndIdlePause(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	starter := NewOSPTYStarter()

	// 1. 正常往返 + Resize + PauseIdle 防误杀。
	p, err := starter.StartPTY(t.Context(), PTYSpec{
		Path:           exe,
		Args:           []string{"-test.run=^TestPTYChildHelper$"},
		Dir:            t.TempDir(),
		Env:            append(os.Environ(), "DFS_PTY_HELPER=1"),
		Cols:           100,
		Rows:           30,
		IdleTimeout:    1500 * time.Millisecond,
		CeilingTimeout: 15 * time.Second,
	})
	if err != nil {
		t.Fatalf("StartPTY failed: %v", err)
	}
	if p.PID() <= 0 {
		t.Fatalf("expected positive PID, got %d", p.PID())
	}
	if err := p.Resize(120, 32); err != nil {
		t.Fatalf("Resize failed: %v", err)
	}

	readyCh := make(chan struct{}, 1)
	outCh := make(chan string, 1)
	go func() {
		var sb strings.Builder
		buf := make([]byte, 4096)
		readySent := false
		for {
			n, rErr := p.Read(buf)
			if n > 0 {
				sb.Write(buf[:n])
				if !readySent && strings.Contains(sb.String(), "READY PID=") {
					readySent = true
					readyCh <- struct{}{}
				}
			}
			if rErr != nil {
				break
			}
		}
		outCh <- sb.String()
	}()

	select {
	case <-readyCh:
	case <-time.After(5 * time.Second):
		_ = p.Terminate(time.Second)
		t.Fatal("timed out waiting for PTY child READY banner")
	}

	// 暂停空闲检测并静默超过 IdleTimeout（1.5s；留足 -race 子进程退出余量）。
	p.PauseIdle()
	time.Sleep(1800 * time.Millisecond)
	p.ResumeIdle()

	if _, err := io.WriteString(p, "ping\r\n"); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	res, err := p.Wait()
	out := <-outCh
	if err != nil || !res.Exited || res.ExitCode != 0 || res.Fault != FaultNone {
		t.Fatalf("unexpected PTY result: res=%+v err=%v out=%q", res, err, out)
	}
	if !strings.Contains(out, fmt.Sprintf("READY PID=%d", p.PID())) || !strings.Contains(out, "ECHO=ping") {
		t.Fatalf("unexpected PTY output:\n%s", out)
	}

	// 2. Terminate 立即终止并回收进程树。
	p2, err := starter.StartPTY(t.Context(), PTYSpec{
		Path:           exe,
		Args:           []string{"-test.run=^TestPTYChildHelper$"},
		Dir:            t.TempDir(),
		Env:            append(os.Environ(), "DFS_PTY_HELPER=1"),
		CeilingTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("StartPTY #2 failed: %v", err)
	}
	go func() { _, _ = io.Copy(io.Discard, p2) }()
	_, _ = io.WriteString(p2, "sleep\r\n")
	time.Sleep(150 * time.Millisecond)
	if err := p2.Terminate(2 * time.Second); err != nil {
		t.Fatalf("Terminate failed: %v", err)
	}
	res2, _ := p2.Wait()
	if res2.Fault != FaultCancelled {
		t.Fatalf("expected FaultCancelled, got %+v", res2)
	}
	if processAliveForTest(p2.PID()) {
		t.Fatalf("process %d still alive after Terminate", p2.PID())
	}
}
