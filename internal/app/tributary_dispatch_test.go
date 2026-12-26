package app

import (
	"context"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

func TestParseBranchProposalsSingleMultipleArrayAndMalformed(t *testing.T) {
	runParallel(t)
	raw := "先分析一下。\n\n" +
		"```dfs-branch\n" +
		`{"title":"支流A","worker":"codex-cli","brief":"完成模块A重构"}` + "\n" +
		"```\n\n" +
		"```dfs-branch\n" +
		`[{"title":"支流B","brief":"补充测试B"},{"brief":"核对文档C"}]` + "\n" +
		"```\n\n" +
		"```dfs-branch\n" +
		`{not-valid-json` + "\n" +
		"```\n"

	clean, props := ParseBranchProposals(raw)
	if len(props) != 3 {
		t.Fatalf("expected 3 parsed proposals, got %d: %+v", len(props), props)
	}
	if props[0].Title != "支流A" || props[0].WorkerProfile != "codex-cli" || props[0].Status != ProposalStatusProposed {
		t.Fatalf("unexpected prop[0]: %+v", props[0])
	}
	if props[1].Title != "支流B" || props[2].Title == "" {
		t.Fatalf("expected titles populated, got %+v %+v", props[1], props[2])
	}
	if strings.Contains(clean, "完成模块A重构") || strings.Contains(clean, "补充测试B") {
		t.Fatalf("expected valid dfs-branch blocks stripped from clean text, got:\n%s", clean)
	}
	if !strings.Contains(clean, "{not-valid-json") {
		t.Fatalf("expected malformed block preserved verbatim, got:\n%s", clean)
	}
}

func TestSendSessionMessageParsesProposalsAndUpdatesStatus(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
		return executor.InvokeResult{
			Text: "好的，我来拆分两条支流：\n```dfs-branch\n{\"title\":\"拆分app\",\"brief\":\"拆解internal/app职责\"}\n```",
		}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	sent, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "帮我并行拆分",
	})
	if err != nil {
		t.Fatalf("SendSessionMessage failed: %v", err)
	}
	if len(sent.Message.BranchProposals) != 1 {
		t.Fatalf("expected 1 branch proposal, got %+v", sent.Message.BranchProposals)
	}
	prop := sent.Message.BranchProposals[0]
	if strings.Contains(sent.Message.Content, "```dfs-branch") {
		t.Fatalf("expected fence stripped from assistant content, got: %s", sent.Message.Content)
	}

	updated, err := svc.UpdateBranchProposalStatus(
		created.Session.ID, sent.Message.ID, prop.ID, ProposalStatusLaunched, "trib-abc123",
	)
	if err != nil {
		t.Fatalf("UpdateBranchProposalStatus failed: %v", err)
	}
	last := updated.Messages[len(updated.Messages)-1]
	if last.BranchProposals[0].Status != ProposalStatusLaunched || last.BranchProposals[0].TributaryID != "trib-abc123" {
		t.Fatalf("unexpected updated proposal: %+v", last.BranchProposals[0])
	}
}

func TestSettingsBranchDispatchModeDefaultAndValidation(t *testing.T) {
	runParallel(t)
	rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
		return executor.InvokeResult{}, nil
	})
	svc, _ := newSessionTestService(t, rt)

	initial, err := svc.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if initial.BranchDispatchMode != BranchDispatchAuto {
		t.Fatalf("expected default branch_dispatch_mode=auto, got %q", initial.BranchDispatchMode)
	}

	confirm := BranchDispatchConfirm
	updated, err := svc.UpdateSettings(UpdateSettingsRequest{BranchDispatchMode: &confirm})
	if err != nil || updated.BranchDispatchMode != BranchDispatchConfirm {
		t.Fatalf("expected confirm mode saved, got err=%v settings=%+v", err, updated)
	}

	bad := "manual-invalid"
	if _, err := svc.UpdateSettings(UpdateSettingsRequest{BranchDispatchMode: &bad}); err == nil {
		t.Fatalf("expected error on invalid branch_dispatch_mode")
	}
}
