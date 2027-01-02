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

func TestPermissionApprovalHubSubscribeAllAcrossSessions(t *testing.T) {
	runParallel(t)
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: t.TempDir(),
		IndexStore:  NewFileRunIndexStore(t.TempDir() + "/idx.json"),
		AgentStore:  NewFileAgentConfigStore(t.TempDir() + "/agents.json"),
	})
	allCh, unsubAll := svc.SubscribeAllPermissionPrompts()
	defer unsubAll()

	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	done1 := make(chan workflow.PermissionDecision, 1)
	go func() {
		d, _ := svc.permHub.Request(ctx1, "sess-a", "main", workflow.PermissionPrompt{Title: "edit a"})
		done1 <- d
	}()
	waitCount := func(want int) []workflow.PermissionPrompt {
		t.Helper()
		deadline := time.After(time.Second)
		for {
			select {
			case list := <-allCh:
				if len(list) == want {
					return list
				}
			case <-deadline:
				t.Fatalf("timed out waiting for global permission list len=%d", want)
			}
		}
	}
	got1 := waitCount(1)
	if got1[0].SessionKey != "sess-a" {
		t.Fatalf("expected sess-a, got %+v", got1)
	}
	done2 := make(chan workflow.PermissionDecision, 1)
	go func() {
		d, _ := svc.permHub.Request(context.Background(), "sess-b", "main", workflow.PermissionPrompt{Title: "edit b"})
		done2 <- d
	}()
	got2 := waitCount(2)
	if len(svc.ListAllPendingPermissions()) != 2 {
		t.Fatalf("expected 2 global pending permissions, got %+v", svc.ListAllPendingPermissions())
	}
	var reqB string
	for _, p := range got2 {
		if p.SessionKey == "sess-b" {
			reqB = p.RequestID
		}
	}
	if err := svc.RespondPermission(reqB, "allow", false); err != nil {
		t.Fatal(err)
	}
	<-done2
	gotAfterRespond := waitCount(1)
	if gotAfterRespond[0].SessionKey != "sess-a" {
		t.Fatalf("expected only sess-a remaining, got %+v", gotAfterRespond)
	}
	cancel1()
	<-done1
	waitCount(0)
	unsubAll()
	if _, ok := svc.permHub.allSubs[1]; ok {
		t.Fatal("expected unsubscribed global listener removed")
	}
}
