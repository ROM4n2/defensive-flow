package app

import (
	"context"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestPermissionApprovalHubAndExperimentalReadOnlySetting(t *testing.T) {
	runParallel(t)
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: t.TempDir(),
		IndexStore:  NewFileRunIndexStore(t.TempDir() + "/idx.json"),
		AgentStore:  NewFileAgentConfigStore(t.TempDir() + "/agents.json"),
	})

	// Default setting keeps main river as native shell.
	if got := svc.mainRiverPermission(); got != executor.PermNativeShell {
		t.Fatalf("expected default PermNativeShell, got %q", got)
	}
	ro := true
	ws, err := svc.UpdateSettings(UpdateSettingsRequest{ExperimentalMainReadOnly: &ro})
	if err != nil || !ws.ExperimentalMainReadOnly {
		t.Fatalf("UpdateSettings ExperimentalMainReadOnly failed: ws=%+v err=%v", ws, err)
	}
	if got := svc.mainRiverPermission(); got != executor.PermReadOnly {
		t.Fatalf("expected PermReadOnly when experimental toggle enabled, got %q", got)
	}
	ro = false
	if _, err := svc.UpdateSettings(UpdateSettingsRequest{ExperimentalMainReadOnly: &ro}); err != nil {
		t.Fatalf("reset toggle failed: %v", err)
	}

	// Interactive permission request + subscribe + respond.
	ch, unsub := svc.permHub.Subscribe("s-perm")
	defer unsub()

	decCh := make(chan workflow.PermissionDecision, 1)
	go func() {
		dec, _ := svc.permHub.Request(context.Background(), "s-perm", "main", workflow.PermissionPrompt{
			Title: "edit file",
			Paths: []string{"main.go"},
			Options: []workflow.PermissionOption{
				{ID: "allow-once", Name: "允许一次", Kind: "allow_once"},
			},
		})
		decCh <- dec
	}()

	var reqID string
	select {
	case list := <-ch:
		if len(list) != 1 || list[0].Title != "edit file" {
			t.Fatalf("unexpected pending list: %+v", list)
		}
		reqID = list[0].RequestID
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for permission prompt broadcast")
	}

	if err := svc.RespondPermission(reqID, "allow-once", false); err != nil {
		t.Fatalf("RespondPermission failed: %v", err)
	}
	select {
	case dec := <-decCh:
		if dec.Cancelled || dec.OptionID != "allow-once" || dec.RequestID != reqID {
			t.Fatalf("unexpected decision: %+v", dec)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for permission decision")
	}
	if pending := svc.ListPendingPermissions("s-perm"); len(pending) != 0 {
		t.Fatalf("expected pending cleared, got %+v", pending)
	}
}
