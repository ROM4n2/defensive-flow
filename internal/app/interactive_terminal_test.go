package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakePTYProcess struct {
	pid int
	mu  sync.Mutex

	inWrites   []string
	paused     int
	resumed    int
	resized    [][2]int
	terminated bool
	outCh      chan []byte
	doneCh     chan struct{}
	closeOnce  sync.Once
	res        proc.Result
}

func newFakePTY(pid int) *fakePTYProcess {
	return &fakePTYProcess{
		pid:    pid,
		outCh:  make(chan []byte, 16),
		doneCh: make(chan struct{}),
	}
}

func (f *fakePTYProcess) PID() int { return f.pid }
func (f *fakePTYProcess) Write(p []byte) (int, error) {
	f.mu.Lock()
	f.inWrites = append(f.inWrites, string(p))
	f.mu.Unlock()
	return len(p), nil
}
func (f *fakePTYProcess) Read(p []byte) (int, error) {
	b, ok := <-f.outCh
	if !ok {
		return 0, io.EOF
	}
	return copy(p, b), nil
}
func (f *fakePTYProcess) Resize(cols, rows int) error {
	f.mu.Lock()
	f.resized = append(f.resized, [2]int{cols, rows})
	f.mu.Unlock()
	return nil
}
func (f *fakePTYProcess) PauseIdle() {
	f.mu.Lock()
	f.paused++
	f.mu.Unlock()
}
func (f *fakePTYProcess) ResumeIdle() {
	f.mu.Lock()
	f.resumed++
	f.mu.Unlock()
}
func (f *fakePTYProcess) TouchActivity() {}
func (f *fakePTYProcess) Wait() (proc.Result, error) {
	<-f.doneCh
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.res, nil
}
func (f *fakePTYProcess) Terminate(time.Duration) error {
	f.closeOnce.Do(func() {
		f.mu.Lock()
		f.terminated = true
		f.res = proc.Result{ExitCode: -1, Exited: false, Fault: proc.FaultCancelled}
		f.mu.Unlock()
		close(f.outCh)
		close(f.doneCh)
	})
	return nil
}
func (f *fakePTYProcess) finish(code int) {
	f.closeOnce.Do(func() {
		f.mu.Lock()
		f.res = proc.Result{ExitCode: code, Exited: true, Fault: proc.FaultNone}
		f.mu.Unlock()
		close(f.outCh)
		close(f.doneCh)
	})
}

type fakePTYStarter struct {
	next *fakePTYProcess
}

func (s *fakePTYStarter) StartPTY(context.Context, proc.PTYSpec) (proc.PTYProcess, error) {
	return s.next, nil
}

func TestInteractiveTerminalOwnershipSecretIsolationAndDetach(t *testing.T) {
	fp := newFakePTY(4242)
	svc := NewServiceWithDeps(Dependencies{PTYStarter: &fakePTYStarter{next: fp}})
	defer svc.CloseSessions(t.Context())

	snap, err := svc.StartInteractiveCommand(t.Context(), StartInteractiveCommandRequest{
		SessionID:        "s1",
		TributaryID:      "t1",
		TaskTitle:        "人工登录校验",
		WorktreeDir:      t.TempDir(),
		Command:          []string{"fixture.exe"},
		WaitPromptMarker: "WAITING_FOR_HUMAN",
		HumanWaitTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("StartInteractiveCommand failed: %v", err)
	}
	if snap.Owner != workflow.TerminalOwnerAgent || snap.Phase != workflow.InteractivePhaseRunningAgent {
		t.Fatalf("unexpected initial snap: %+v", snap)
	}

	// Agent 控制期：UI viewer 写入应被阻断。
	viewer, _, err := svc.AttachInteractiveViewer(snap.ID)
	if err != nil {
		t.Fatalf("AttachInteractiveViewer failed: %v", err)
	}
	if _, err := viewer.Write([]byte("should-block\n")); err != nil {
		t.Fatalf("readonly viewer write returned err: %v", err)
	}
	fp.mu.Lock()
	if len(fp.inWrites) != 0 {
		t.Fatalf("human viewer bypassed readonly gate: %v", fp.inWrites)
	}
	fp.mu.Unlock()

	// 触发等待人工提示标记 -> 自动 PauseIdle 并切换 awaiting_human。
	fp.outCh <- []byte("STEP1\nWAITING_FOR_HUMAN: type continue\n")
	waitDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitDeadline) {
		cur, _ := svc.InspectInteractiveTerminal(snap.ID)
		if cur.Phase == workflow.InteractivePhaseAwaitingHuman {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cur, _ := svc.InspectInteractiveTerminal(snap.ID)
	if cur.Phase != workflow.InteractivePhaseAwaitingHuman {
		t.Fatalf("expected awaiting_human after marker, got %+v", cur)
	}

	// 人工接管：Agent 写入必须被拒；人工击键不得进入 AgentVisibleOutput。
	if _, err := svc.TakeOverInteractiveTerminal(snap.ID); err != nil {
		t.Fatalf("TakeOverInteractiveTerminal failed: %v", err)
	}
	if err := svc.AgentWriteInteractive(snap.ID, []byte("agent-illegal\n")); !errors.Is(err, ErrInputOwnedByHuman) {
		t.Fatalf("expected ErrInputOwnedByHuman, got %v", err)
	}
	if _, err := viewer.Write([]byte("SUPER_SECRET_PIN_9999\n")); err != nil {
		t.Fatalf("human write failed: %v", err)
	}
	fp.outCh <- []byte("ECHO_WHILE_HUMAN_SUPER_SECRET_PIN_9999\n")
	time.Sleep(30 * time.Millisecond)

	// 关闭 UI viewer 绝不能杀死底层进程。
	if err := viewer.Close(); err != nil {
		t.Fatalf("viewer.Close failed: %v", err)
	}
	fp.mu.Lock()
	if fp.terminated {
		t.Fatal("closing UI viewer must not terminate underlying PTY process")
	}
	fp.mu.Unlock()

	// 明确交回 Agent 后恢复运行并验证秘密未泄露进 AgentVisibleOutput。
	resumed, err := svc.HandBackInteractiveTerminal(snap.ID)
	if err != nil || resumed.Owner != workflow.TerminalOwnerAgent || resumed.Phase != workflow.InteractivePhaseResumedAgent {
		t.Fatalf("HandBackInteractiveTerminal failed: snap=%+v err=%v", resumed, err)
	}
	agentOut, _ := svc.AgentVisibleOutput(snap.ID)
	if strings.Contains(agentOut, "SUPER_SECRET_PIN_9999") {
		t.Fatalf("human input leaked into AgentVisibleOutput: %s", agentOut)
	}
	if !strings.Contains(agentOut, "人工接管已完成") {
		t.Fatalf("expected non-sensitive handback notice in AgentVisibleOutput: %s", agentOut)
	}
	if err := svc.AgentWriteInteractive(snap.ID, []byte("agent-go\n")); err != nil {
		t.Fatalf("Agent write after handback failed: %v", err)
	}
	fp.finish(0)
	final, err := svc.WaitInteractiveTerminal(t.Context(), snap.ID)
	if err != nil || !final.Succeeded || final.Phase != workflow.InteractivePhaseExited {
		t.Fatalf("unexpected final snap: %+v err=%v", final, err)
	}
}

func TestInteractiveTerminalCancelAndHumanWaitTimeoutNeverSucceed(t *testing.T) {
	// 1. 显式取消永不误报成功。
	fp1 := newFakePTY(1001)
	svc1 := NewServiceWithDeps(Dependencies{PTYStarter: &fakePTYStarter{next: fp1}})
	snap1, err := svc1.StartInteractiveCommand(t.Context(), StartInteractiveCommandRequest{
		WorktreeDir: t.TempDir(),
		Command:     []string{"fixture.exe"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cancelled, _ := svc1.CancelInteractiveTerminal(snap1.ID)
	if cancelled.Phase != workflow.InteractivePhaseCancelled || cancelled.Succeeded {
		t.Fatalf("cancel must yield cancelled & Succeeded=false, got %+v", cancelled)
	}

	// 2. 有界人工等待超时终止进程且不误报成功。
	fp2 := newFakePTY(1002)
	svc2 := NewServiceWithDeps(Dependencies{PTYStarter: &fakePTYStarter{next: fp2}})
	snap2, err := svc2.StartInteractiveCommand(t.Context(), StartInteractiveCommandRequest{
		WorktreeDir:      t.TempDir(),
		Command:          []string{"fixture.exe"},
		InitialOwner:     workflow.TerminalOwnerHuman,
		HumanWaitTimeout: 60 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	final2, err := svc2.WaitInteractiveTerminal(t.Context(), snap2.ID)
	if err != nil || final2.Phase != workflow.InteractivePhaseTimedOut || final2.Succeeded {
		t.Fatalf("human wait timeout must yield timed_out & Succeeded=false, got %+v err=%v", final2, err)
	}
}
