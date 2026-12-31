package views

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestM3ConfluenceCardAndVerifyHistoricalLabel(t *testing.T) {
	st := NewUIState()
	sv := sampleSessionView(t)
	sv.Tributaries[0].LatestCommitSHA = "newcand9999"
	sv.Messages = append(sv.Messages,
		app.SessionMessage{
			ID:     "cf1",
			Sender: "assistant",
			Confluence: &app.ConfluenceCard{
				TributaryID:   "t-auth",
				Title:         "修复鉴权汇流",
				WorkerProfile: "codex-cli",
				Tier:          "L2",
				Reason:        "涉及共享鉴权边界",
				CommitSHA:     "abcdef1234567890",
				WorktreeDir:   "D:/wt/t-auth",
				Acceptance: &app.AcceptanceSummary{
					HasSpec:     true,
					HasEvidence: true,
					Label:       "规约 v1 · 2/3 通过",
					GateReason:  "1 条待人工确认",
				},
			},
		},
	)
	st.TributaryViews.Set(map[string]app.TributaryView{
		"t-auth": {
			Tributary: app.TributaryRecord{ID: "t-auth", SessionID: "s1", Title: "修复鉴权", LatestCommitSHA: "newcand9999"},
			Messages: []app.SessionMessage{
				{
					ID:     "vf1",
					Sender: "assistant",
					VerifyResult: &app.SessionVerifyCard{
						Command:    []string{"go", "test", "./..."},
						CommitSHA:  "oldsha1111",
						Passed:     true,
						DurationMs: 1200,
					},
				},
			},
		},
	})
	st.ActiveSession.Set(sv)
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion,
		SessionID:     "s1",
		StateVersion:  2,
		Tributaries: []workflow.TributarySnapshot{
			{TributaryID: "t-auth", CandidateSHA: "newcand9999"},
		},
		PendingActions: []workflow.PendingAction{},
	})

	var copiedText string
	var openedAccept string
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnCopyText: func(text, _ string) { copiedText = text },
		},
		DeliveryActions: DeliveryActions{
			OnOpenAcceptance: func(sid, tid, _ string) { openedAccept = sid + ":" + tid },
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 900)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	if !tt.HasText("L2 · 需主河道共议") || !tt.HasText("规约 v1 · 2/3 通过") {
		t.Fatalf("expected L2 confluence card and acceptance badge, got %v", tt.Texts())
	}
	if err := tt.Click("复制合并命令"); err != nil {
		t.Fatalf("click copy merge command failed: %v", err)
	}
	if copiedText != "git merge --ff-only abcdef1234567890" {
		t.Fatalf("unexpected merge command copied: %q", copiedText)
	}
	if err := tt.Click("验收详情"); err != nil {
		t.Fatalf("click open acceptance failed: %v", err)
	}
	if openedAccept != "s1:t-auth" {
		t.Fatalf("expected OnOpenAcceptance('s1:t-auth'), got %q", openedAccept)
	}

	// Switch to tributary lane to inspect VerifyResultCardView against authoritative CandidateSHA.
	st.ActiveLane.Set("t-auth")
	tt.Frame()
	if !tt.HasText("历史结果") {
		t.Fatalf("expected VerifyResultCardView historical badge when CommitSHA != currentSHA, got %v", tt.Texts())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM3AcceptanceSpecManualGateAndTenThousandLineLogQuote(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.DraftMain.Set("保留用户输入")

	// Build 10,500-line command log for read-only editor.View stress & quote test.
	var sb strings.Builder
	for i := 1; i <= 10500; i++ {
		fmt.Fprintf(&sb, "[line %05d] go test output detail\n", i)
	}
	bigLog := sb.String()

	st.Delivery.AcceptanceOpen.Set(true)
	st.Delivery.AcceptanceSessionID.Set("s1")
	st.Delivery.AcceptanceTribID.Set("t-auth")
	st.Delivery.AcceptanceTitle.Set("修复鉴权")
	st.Delivery.AcceptanceView.Set(&app.AcceptanceView{
		TributaryID:  "t-auth",
		CandidateSHA: "cand12345678",
		IsCurrent:    false,
		HasSpec:      true,
		HasEvidence:  true,
		SpecVersion:  1,
		SpecSHA256:   "specsha98765432",
		Summary:      "1/2 通过",
		Spec: &workflow.AcceptanceSpec{
			SpecVersion: 1,
			SpecSHA256:  "specsha98765432",
			Criteria: []workflow.CriterionSpec{
				{ID: "c-man", Title: "人工目视检查", Kind: workflow.CriterionKindManual, Required: true},
				{ID: "c-cmd", Title: "单测通过", Kind: workflow.CriterionKindCommand, Required: true},
			},
		},
		Table: &workflow.AcceptanceEvidenceTable{
			Items: []workflow.CriterionEvidence{
				{CriterionID: "c-man", Kind: workflow.CriterionKindManual, Status: workflow.CriterionStatusPendingManual, EvidenceRef: "ev-1"},
				{CriterionID: "c-cmd", Kind: workflow.CriterionKindCommand, Status: workflow.CriterionStatusFailed, EvidenceRef: "ev-2"},
			},
		},
	})
	st.Delivery.AcceptanceLog.Set(&app.AcceptanceCriterionLogView{
		TributaryID:  "t-auth",
		CriterionID:  "c-cmd",
		Kind:         workflow.CriterionKindCommand,
		Status:       workflow.CriterionStatusFailed,
		CandidateSHA: "cand12345678",
		SpecVersion:  1,
		EvidenceRef:  "ev-2",
		Argv:         []string{"go", "test", "./..."},
		Stdout:       bigLog,
	})

	var confirmed string
	var sent int
	sh := NewWorkbenchShell(st, Actions{
		OnSendMain: func(string, string) { sent++ },
		InspectorActions: InspectorActions{
			OnQuoteEvidence: func(q controller.EvidenceQuote) {
				laneKey := "s1:main"
				st.Delivery.AddQuote(laneKey, q)
				st.DraftMain.Set(controller.AppendQuoteToDraft(st.DraftMain.Peek(), q))
			},
		},
		DeliveryActions: DeliveryActions{
			OnConfirmManualCriterion: func(_, _, cid, sha string, ver int) {
				confirmed = fmt.Sprintf("%s@%s#v%d", cid, sha, ver)
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 900)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	// Historical spec version must show 历史版本 and disable/hide 人工确认.
	if !tt.HasText("历史版本") {
		t.Fatalf("expected 历史版本 badge for is_current=false, got %v", tt.Texts())
	}
	if tt.HasExactText("人工确认") {
		t.Fatal("manual confirmation button must be hidden/disabled for non-current spec version")
	}

	// Switch to current version -> manual confirm emits exact (criterionID, candidateSHA, specVersion).
	curView := *st.Delivery.AcceptanceView.Peek()
	curView.IsCurrent = true
	st.Delivery.AcceptanceView.Set(&curView)
	tt.Frame()
	if err := tt.Click("确认:c-man"); err != nil {
		t.Fatalf("click confirm manual criterion failed: %v", err)
	}
	if confirmed != "c-man@cand12345678#v1" {
		t.Fatalf("unexpected manual confirmation payload: %q", confirmed)
	}

	// Quote from 10,500-line log appends bounded quote without losing draft or sending.
	if err := tt.Click("引用验收日志"); err != nil {
		t.Fatalf("click quote acceptance log failed: %v", err)
	}
	tt.Frame()
	draft := st.DraftMain.Peek()
	if !strings.HasPrefix(draft, "保留用户输入\n\n> [引用 验收日志") {
		t.Fatalf("expected quote appended preserving user input, got:\n%q", draft[:min(len(draft), 120)])
	}
	if len([]rune(draft)) > controller.MaxQuoteChars+200 {
		t.Fatalf("expected bounded quote, got %d runes", len([]rune(draft)))
	}
	if sent != 0 {
		t.Fatalf("quoting log must never auto-send, sent=%d", sent)
	}

	// Close drawer before checking quote chip stale detection.
	st.Delivery.AcceptanceOpen.Set(false)
	tt.Frame()

	// Advance authoritative candidate_sha -> chip shows 旧候选 without rewriting original SHA.
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		SessionID:      "s1",
		StateVersion:   3,
		Tributaries:    []workflow.TributarySnapshot{{TributaryID: "t-auth", CandidateSHA: "newsha999999"}},
		PendingActions: []workflow.PendingAction{},
	})
	st.ActiveLane.Set("t-auth")
	st.Delivery.AddQuote("s1:t-auth", controller.EvidenceQuote{
		ID:           "q-old",
		Source:       controller.QuoteSourceDiff,
		Path:         "a.go",
		CandidateSHA: "cand12345678",
		Snippet:      "+x := 1",
	})
	tt.Frame()
	if !tt.HasText("旧候选 · cand1234") {
		t.Fatalf("expected stale quote warning badge, got %v", tt.Texts())
	}
	if gotSHA := st.Delivery.DraftQuotes.Peek()["s1:t-auth"][0].CandidateSHA; gotSHA != "cand12345678" {
		t.Fatalf("expected original CandidateSHA preserved, got %q", gotSHA)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
