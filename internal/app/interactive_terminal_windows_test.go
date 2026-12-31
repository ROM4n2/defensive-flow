//go:build windows

package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func buildInteractiveFixture(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "interactivefixture.exe")
	var diag bytes.Buffer
	res, err := proc.NewOSRunner().Run(t.Context(), proc.Spec{
		Path:           "go",
		Args:           []string{"build", "-o", bin, "./testdata/interactivefixture"},
		Stderr:         &diag,
		CeilingTimeout: time.Minute,
	})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("build interactivefixture failed: res=%+v err=%v\n%s", res, err, diag.String())
	}
	return bin
}

func TestInteractiveTerminalWindowsSameProcessAndBounds(t *testing.T) {
	bin := buildInteractiveFixture(t)
	svc := NewService()
	defer svc.CloseSessions(t.Context())

	// 1. 同一进程 + 单次启动标记 + 等待人工 PauseIdle 不误判卡死 + 双向互斥 + 交回继续。
	token := "tok-once-77"
	snap, err := svc.StartInteractiveCommand(t.Context(), StartInteractiveCommandRequest{
		SessionID:        "s-win",
		TributaryID:      "t-win",
		TaskTitle:        "FLOW-C2 Windows 同进程夹具",
		WorktreeDir:      t.TempDir(),
		Command:          []string{bin},
		Env:              append(os.Environ(), "DFS_INTERACTIVE_TOKEN="+token),
		WaitPromptMarker: "WAITING_FOR_HUMAN",
		WaitReason:       "请输入 continue 完成人工步骤",
		IdleTimeout:      1000 * time.Millisecond,
		HumanWaitTimeout: 10 * time.Second,
		CeilingTimeout:   15 * time.Second,
	})
	if err != nil {
		t.Fatalf("StartInteractiveCommand failed: %v", err)
	}
	pid := snap.PID
	if pid <= 0 {
		t.Fatalf("expected positive PID, got %d", pid)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := svc.InspectInteractiveTerminal(snap.ID)
		if cur.Phase == workflow.InteractivePhaseAwaitingHuman || cur.Exited {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	cur, _ := svc.InspectInteractiveTerminal(snap.ID)
	if cur.Phase != workflow.InteractivePhaseAwaitingHuman {
		out, _ := svc.AgentVisibleOutput(snap.ID)
		t.Fatalf("expected awaiting_human, got %+v output=%q", cur, out)
	}

	// 停在等待人工态超过 IdleTimeout（1000ms），不得误杀为超时。
	time.Sleep(1250 * time.Millisecond)
	cur, _ = svc.InspectInteractiveTerminal(snap.ID)
	if cur.Phase != workflow.InteractivePhaseAwaitingHuman || cur.PID != pid {
		t.Fatalf("expected still awaiting_human with same PID=%d, got %+v", pid, cur)
	}

	// 接管键盘期间阻断 Agent 写入；人工通过 viewer 输入 continue。
	viewer, _, err := svc.AttachInteractiveViewer(snap.ID)
	if err != nil {
		t.Fatalf("AttachInteractiveViewer failed: %v", err)
	}
	if _, err := svc.TakeOverInteractiveTerminal(snap.ID); err != nil {
		t.Fatalf("TakeOverInteractiveTerminal failed: %v", err)
	}
	if err := svc.AgentWriteInteractive(snap.ID, []byte("agent-go\r\n")); !errors.Is(err, ErrInputOwnedByHuman) {
		t.Fatalf("expected ErrInputOwnedByHuman, got %v", err)
	}
	if _, err := viewer.Write([]byte("continue\r\n")); err != nil {
		t.Fatalf("human viewer write failed: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	// 解绑 viewer 不得杀死原进程。
	_ = viewer.Close()

	// 交回 Agent 后继续同一进程完成第二步。
	if _, err := svc.HandBackInteractiveTerminal(snap.ID); err != nil {
		t.Fatalf("HandBackInteractiveTerminal failed: %v", err)
	}
	if err := svc.AgentWriteInteractive(snap.ID, []byte("agent-go\r\n")); err != nil {
		t.Fatalf("AgentWriteInteractive after handback failed: %v", err)
	}
	final, err := svc.WaitInteractiveTerminal(t.Context(), snap.ID)
	if err != nil || !final.Succeeded || final.ExitCode != 0 || final.Phase != workflow.InteractivePhaseExited || final.PID != pid {
		t.Fatalf("unexpected final snapshot: %+v err=%v", final, err)
	}
	agentOut, _ := svc.AgentVisibleOutput(snap.ID)
	wantToken := fmt.Sprintf("STARTUP_TOKEN=%s PID=%d", token, pid)
	if count := strings.Count(agentOut, wantToken); count != 1 {
		t.Fatalf("expected %q exactly once, got count=%d output:\n%s", wantToken, count, agentOut)
	}
	if !strings.Contains(agentOut, fmt.Sprintf("RESUMED_OK PID=%d STARTUP_COUNT=1", pid)) {
		t.Fatalf("expected RESUMED_OK with same PID=%d, got:\n%s", pid, agentOut)
	}

	// 2. 人工等待超时必须终止进程且不误报成功。
	tSnap, err := svc.StartInteractiveCommand(t.Context(), StartInteractiveCommandRequest{
		WorktreeDir:      t.TempDir(),
		Command:          []string{bin},
		InitialOwner:     workflow.TerminalOwnerHuman,
		HumanWaitTimeout: 250 * time.Millisecond,
		CeilingTimeout:   5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	tFinal, err := svc.WaitInteractiveTerminal(t.Context(), tSnap.ID)
	if err != nil || tFinal.Phase != workflow.InteractivePhaseTimedOut || tFinal.Succeeded {
		t.Fatalf("expected timed_out & Succeeded=false, got %+v err=%v", tFinal, err)
	}

	// 3. 显式取消必须终止进程且不误报成功。
	cSnap, err := svc.StartInteractiveCommand(t.Context(), StartInteractiveCommandRequest{
		WorktreeDir:    t.TempDir(),
		Command:        []string{bin},
		InitialOwner:   workflow.TerminalOwnerHuman,
		CeilingTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	cFinal, _ := svc.CancelInteractiveTerminal(cSnap.ID)
	if cFinal.Phase != workflow.InteractivePhaseCancelled || cFinal.Succeeded {
		t.Fatalf("expected cancelled & Succeeded=false, got %+v", cFinal)
	}
}
