//go:build windows

package app

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestInteractiveFixtureHelper(t *testing.T) {
	if os.Getenv("DFS_INTERACTIVE_HELPER") != "1" {
		return
	}
	token := os.Getenv("DFS_INTERACTIVE_TOKEN")
	if token == "" {
		token = "default-token"
	}
	pid := os.Getpid()
	fmt.Printf("STARTUP_TOKEN=%s PID=%d\r\n", token, pid)
	fmt.Printf("STEP1_DONE\r\n")
	fmt.Printf("WAITING_FOR_HUMAN: type continue\r\n")

	sc := bufio.NewScanner(os.Stdin)
	if !sc.Scan() {
		fmt.Printf("ABORTED_EOF PID=%d\r\n", pid)
		os.Exit(2)
	}
	if strings.TrimSpace(sc.Text()) != "continue" {
		fmt.Printf("UNEXPECTED_HUMAN_INPUT PID=%d\r\n", pid)
		os.Exit(3)
	}
	fmt.Printf("HUMAN_ACK PID=%d\r\n", pid)
	fmt.Printf("STEP2_WAITING_AGENT\r\n")

	if !sc.Scan() {
		fmt.Printf("ABORTED_EOF_STEP2 PID=%d\r\n", pid)
		os.Exit(4)
	}
	if strings.TrimSpace(sc.Text()) != "agent-go" {
		fmt.Printf("UNEXPECTED_AGENT_INPUT=%s PID=%d\r\n", strings.TrimSpace(sc.Text()), pid)
		os.Exit(5)
	}
	fmt.Printf("RESUMED_OK PID=%d STARTUP_COUNT=1\r\n", pid)
	os.Exit(0)
}

func TestInteractiveTerminalWindowsSameProcessAndBounds(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helperCmd := []string{exe, "-test.run=^TestInteractiveFixtureHelper$"}
	svc := NewService()
	defer svc.CloseSessions(t.Context())

	// 1. 同一进程 + 单次启动标记 + 等待人工 PauseIdle 不误判卡死 + 双向互斥 + 交回继续。
	token := "tok-once-77"
	snap, err := svc.StartInteractiveCommand(t.Context(), StartInteractiveCommandRequest{
		SessionID:        "s-win",
		TributaryID:      "t-win",
		TaskTitle:        "FLOW-C2 Windows 同进程夹具",
		WorktreeDir:      t.TempDir(),
		Command:          helperCmd,
		Env:              append(os.Environ(), "DFS_INTERACTIVE_HELPER=1", "DFS_INTERACTIVE_TOKEN="+token),
		WaitPromptMarker: "WAITING_FOR_HUMAN",
		WaitReason:       "请输入 continue 完成人工步骤",
		IdleTimeout:      1500 * time.Millisecond,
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

	// 停在等待人工态超过 IdleTimeout（1500ms），不得误杀为超时。
	time.Sleep(1800 * time.Millisecond)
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
		Command:          helperCmd,
		Env:              append(os.Environ(), "DFS_INTERACTIVE_HELPER=1"),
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
		Command:        helperCmd,
		Env:            append(os.Environ(), "DFS_INTERACTIVE_HELPER=1"),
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
