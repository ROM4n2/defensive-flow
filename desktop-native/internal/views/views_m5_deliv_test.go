package views

import (
	"encoding/json"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestM5DelivCardsAndAcceptanceDualTheme(t *testing.T) {
	for _, mode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(mode, func(t *testing.T) {
			st := NewUIState()
			st.ThemeMode.Set(mode)
			sv := sampleSessionView(t)
			sv.Tributaries[0].LatestCommitSHA = "cand9999"
			sv.Messages = append(sv.Messages,
				app.SessionMessage{
					ID: "cf-l2", Sender: "assistant",
					Confluence: &app.ConfluenceCard{
						TributaryID: "t-auth", Title: "L2 汇流", Tier: "L2", Reason: "共享边界",
						CommitSHA: "abcdef123456", WorktreeDir: "D:/wt/t-auth", VerifyRan: true, VerifyPassed: true,
						SystemicSuggestion: "补充契约测试",
						Acceptance:         &app.AcceptanceSummary{HasSpec: true, AllRequiredPassed: true, Label: "必过项通过"},
					},
				},
				app.SessionMessage{
					ID: "cf-l1", Sender: "assistant",
					Confluence: &app.ConfluenceCard{TributaryID: "t-l1", Title: "L1 汇流", Tier: "L1", NoEdit: true},
				},
				app.SessionMessage{
					ID: "cf-l0", Sender: "assistant",
					Confluence: &app.ConfluenceCard{TributaryID: "t-l0", Title: "L0 汇流", Tier: "L0", Absorbed: true},
				},
			)
			var wkCard app.WorkerDispatchCard
			if err := json.Unmarshal([]byte(`{"profile_id":"codex-cli","brief":"补全单测","commit_sha":"cand9999","worktree_dir":"D:/wt/t-auth","files":[{"path":"auth.go","additions":10,"deletions":2}]}`), &wkCard); err != nil {
				t.Fatalf("unmarshal worker card: %v", err)
			}
			st.TributaryViews.Set(map[string]app.TributaryView{
				"t-auth": {
					Tributary: app.TributaryRecord{ID: "t-auth", SessionID: "s1", Title: "修复鉴权", LatestCommitSHA: "cand9999"},
					Messages: []app.SessionMessage{
						{ID: "wk1", Sender: "assistant", WorkerResult: &wkCard},
						{
							ID: "vf1", Sender: "assistant",
							VerifyResult: &app.SessionVerifyCard{
								Command: []string{"go", "test", "./..."}, CommitSHA: "cand9999",
								Passed: false, ExitCode: 1, DurationMs: 850, Output: "FAIL auth_test.go\n",
							},
						},
					},
				},
			})
			st.ActiveSession.Set(sv)

			var closedViaBtn bool
			var fedCard, draftCard *app.ConfluenceCard
			sh := NewWorkbenchShell(st, Actions{
				DeliveryActions: DeliveryActions{
					OnOpenAcceptance: func(sid, tid, title string) {
						st.Delivery.AcceptanceOpen.Set(true)
						st.Delivery.AcceptanceSessionID.Set(sid)
						st.Delivery.AcceptanceTribID.Set(tid)
						st.Delivery.AcceptanceTitle.Set(title)
					},
					OnFeedSystemicSuggestion: func(c app.ConfluenceCard) { cp := c; fedCard = &cp },
					OnCopySystemicIssueDraft: func(c app.ConfluenceCard) { cp := c; draftCard = &cp },
				},
			})
			tt := ui.NewTester(sh.Render, 1360, 900)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Frame()

			for _, want := range []string{"L2 · 需主河道共议", "L1 · 支流内消化", "L0 · 平静汇流", "补充契约测试", "已汇入主线", "回喂主河道处理", "复制脱敏 Issue 草稿"} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] missing confluence text %q in %v", mode, want, tt.Texts())
				}
			}
			if err := tt.Click("回喂主河道处理"); err != nil {
				t.Fatalf("[%s] click feed systemic failed: %v", mode, err)
			}
			if err := tt.Click("复制脱敏 Issue 草稿"); err != nil {
				t.Fatalf("[%s] click copy systemic draft failed: %v", mode, err)
			}
			if fedCard == nil || fedCard.TributaryID != "t-auth" || draftCard == nil || draftCard.TributaryID != "t-auth" {
				t.Fatalf("[%s] systemic callbacks did not fire: fed=%v draft=%v", mode, fedCard, draftCard)
			}

			// Switch to tributary lane and check Worker + Verify cards.
			st.ActiveLane.Set("t-auth")
			tt.Frame()
			if !tt.HasText("Worker · codex-cli") || !tt.HasText("退出码 1") || !tt.HasText("引用到对话") {
				t.Fatalf("[%s] expected worker & verify cards, got %v", mode, tt.Texts())
			}

			// Open acceptance drawer with spec + log and verify vector close button label works.
			st.Delivery.AcceptanceOpen.Set(true)
			st.Delivery.AcceptanceSessionID.Set("s1")
			st.Delivery.AcceptanceTribID.Set("t-auth")
			st.Delivery.AcceptanceTitle.Set("修复鉴权")
			st.Delivery.AcceptanceView.Set(&app.AcceptanceView{
				TributaryID: "t-auth", CandidateSHA: "cand9999", IsCurrent: true, HasSpec: true, HasEvidence: true,
				SpecVersion: 2, SpecSHA256: "specsha12345", Summary: "1/2 通过", GateReason: "待人工确认",
				Spec: &workflow.AcceptanceSpec{
					SpecVersion: 2,
					Criteria: []workflow.CriterionSpec{
						{ID: "c1", Title: "人工核对", Kind: workflow.CriterionKindManual, Required: true},
						{ID: "c2", Title: "单测", Kind: workflow.CriterionKindCommand, Required: true},
					},
				},
				Table: &workflow.AcceptanceEvidenceTable{
					Items: []workflow.CriterionEvidence{
						{CriterionID: "c1", Status: workflow.CriterionStatusPendingManual, EvidenceRef: "ev1"},
						{CriterionID: "c2", Status: workflow.CriterionStatusPassed, EvidenceRef: "ev2"},
					},
				},
				History: []app.AcceptanceVersionSummary{{SpecVersion: 1}},
			})
			st.Delivery.AcceptanceLog.Set(&app.AcceptanceCriterionLogView{
				CriterionID: "c2", Kind: workflow.CriterionKindCommand, Status: workflow.CriterionStatusPassed,
				CandidateSHA: "cand9999", SpecVersion: 2, Argv: []string{"go", "test"}, Stdout: "ok\n",
			})
			tt.Frame()
			if !tt.HasText("验收证据 · 修复鉴权") || !tt.HasText("人工核对") || !tt.HasText("引用验收日志") {
				t.Fatalf("[%s] expected acceptance drawer/spec/log content, got %v", mode, tt.Texts())
			}
			if err := tt.Click("关闭验收证据"); err != nil {
				t.Fatalf("[%s] click vector close iconButton failed: %v", mode, err)
			}
			tt.Frame()
			closedViaBtn = !st.Delivery.AcceptanceOpen.Peek()
			if !closedViaBtn {
				t.Fatalf("[%s] expected AcceptanceOpen=false after clicking 关闭验收证据", mode)
			}
			if u, w := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(w) != 0 {
				t.Fatalf("[%s] reactivity leak untracked=%v owned=%v", mode, u, w)
			}
		})
	}
}

func TestM5DelivGuardRecoveryAndHandoffDualTheme(t *testing.T) {
	for _, mode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(mode, func(t *testing.T) {
			st := NewUIState()
			st.ThemeMode.Set(mode)
			st.ActiveSession.Set(sampleSessionView(t))
			st.Agents.Set(sampleAgents(t))
			st.ActiveLane.Set("t-auth")
			st.Snapshot.Set(workflow.SessionSnapshot{
				SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "s1", StateVersion: 1,
				Tributaries: []workflow.TributarySnapshot{{
					TributaryID: "t-auth", Phase: workflow.PhasePausedGuard, GuardState: "paused_guard_failure",
					PolicyVersion: "pol-1", AttemptID: "att-1", CandidateSHA: "sha-1",
					ExecutorExited: true, ExecutorOutcome: "exit_1",
					Recovery: &workflow.RecoveryObservation{
						Disposition: workflow.RecoveryNeedsConfirmation, AttemptID: "att-1",
						WorktreePath: "D:/wt/t-auth", CanClaimCandidate: true, ExpectedBranch: "dfs/t-auth",
						DirtyPaths: []string{"main.go"},
					},
				}},
				PendingActions: []workflow.PendingAction{{
					ActionID: "g-1", Kind: workflow.PendingGuardApproval, TributaryID: "t-auth",
					AttemptID: "att-1", CandidateSHA: "sha-1", PolicyVersion: "pol-1", Title: "允许执行构建脚本",
				}},
			})

			var copiedDigest string
			var acceptedID string
			sh := NewWorkbenchShell(st, Actions{
				InspectorActions: InspectorActions{
					OnCopyText: func(text, _ string) { copiedDigest = text },
				},
				DeliveryActions: DeliveryActions{
					OnAcceptHandoff: func(_, _, hid, _, _ string, _ bool, _ string) { acceptedID = hid },
				},
			})
			tt := ui.NewTester(sh.Render, 1360, 900)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Frame()

			for _, want := range []string{"paused_guard_failure", "允许执行构建脚本", "执行器已退出（exit_1）", "尚未通过独立验收"} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] missing banner text %q in %v", mode, want, tt.Texts())
				}
			}
			if err := tt.Click("展开恢复现场"); err != nil {
				t.Fatalf("[%s] expand recovery failed: %v", mode, err)
			}
			tt.Frame()
			if !tt.HasText("预期分支：dfs/t-auth") {
				t.Fatalf("[%s] expected expanded recovery details, got %v", mode, tt.Texts())
			}

			// Open Handoff Menu -> verify list + revoke badge, then open Preview Modal.
			st.Delivery.HandoffEnvelopes.Set([]workflow.HandoffEnvelope{{
				HandoffID: "h-prev", Kind: "executor_switch", Goal: "交接测试",
			}})
			st.Delivery.HandoffLedger.Set(&workflow.HandoffLedger{
				Acceptances: []workflow.HandoffAcceptance{{HandoffID: "h-prev", Revoked: false}},
			})
			if err := tt.Click("支流交接:t-auth"); err != nil {
				t.Fatalf("[%s] open handoff menu failed: %v", mode, err)
			}
			tt.Frame()
			if !tt.HasText("跨 Agent 交接信封") || !tt.HasText("已接纳") {
				t.Fatalf("[%s] expected handoff menu contents, got %v", mode, tt.Texts())
			}
			if err := tt.Click("关闭交接菜单"); err != nil {
				t.Fatalf("[%s] close handoff menu failed: %v", mode, err)
			}

			st.Delivery.OpenHandoffPreview(HandoffPreviewState{
				SessionID: "s1", TribID: "t-auth",
				Envelope: &workflow.HandoffEnvelope{
					HandoffID: "h-99", Kind: "executor_switch", Goal: "接续实现",
					Source: workflow.HandoffSource{Role: "builder", ExecutorProfile: "codex-cli"},
					Target: workflow.HandoffTarget{Role: "builder", ExecutorProfile: "codex-cli"},
				},
				Preview: workflow.HandoffPreview{
					HandoffID: "h-99", Verdict: "allow", CanAccept: true, ContentSHA256: "digest998877",
					RiskFlags: []workflow.HandoffRiskFlag{workflow.HandoffRiskStaleCandidate, workflow.HandoffRiskUntrustedOrigin},
				},
			})
			tt.Frame()
			for _, want := range []string{"交接信封只读预览", "候选已过期", "来源不可信"} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] missing modal text %q in %v", mode, want, tt.Texts())
				}
			}
			if err := tt.Click("复制交接摘要"); err != nil {
				t.Fatalf("[%s] click copy digest iconButton failed: %v", mode, err)
			}
			if copiedDigest != "digest998877" {
				t.Fatalf("[%s] expected copiedDigest=digest998877, got %q", mode, copiedDigest)
			}
			if err := tt.Click("确认接续"); err != nil {
				t.Fatalf("[%s] click submit handoff failed: %v", mode, err)
			}
			if acceptedID != "h-99" {
				t.Fatalf("[%s] expected acceptedID=h-99, got %q", mode, acceptedID)
			}
			if err := tt.Click("关闭交接预览"); err != nil {
				t.Fatalf("[%s] click close preview iconButton failed: %v", mode, err)
			}
			tt.Frame()
			if st.Delivery.HandoffPreviewOpen.Peek() {
				t.Fatalf("[%s] expected HandoffPreviewOpen=false", mode)
			}
			if u, w := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(w) != 0 {
				t.Fatalf("[%s] reactivity leak untracked=%v owned=%v", mode, u, w)
			}
		})
	}
}
