package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestCompactionCardOutcomesWarningsAndSummaryToggle(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "demo", Title: "压缩卡片", ProfileID: "coord"},
		Messages: []app.SessionMessage{
			{
				ID:     "c-completed",
				Sender: "assistant",
				Compaction: &workflow.CompactionResult{
					Outcome:                     workflow.CompactionOutcomeCompleted,
					ProtocolStatus:              workflow.CompactionStatusCompleted,
					Reason:                      "完成原生压缩",
					Summary:                     "已保留关键架构决策与待办",
					DeniedWrites:                2,
					WorktreeDrifted:             true,
					AuthoritativeStatePreserved: true,
				},
			},
			{
				ID:     "c-unverifiable",
				Sender: "assistant",
				Compaction: &workflow.CompactionResult{
					Outcome:        workflow.CompactionOutcomeUnverifiable,
					ProtocolStatus: "custom_pending",
				},
			},
			{
				ID:     "c-unsupported",
				Sender: "assistant",
				Compaction: &workflow.CompactionResult{
					Outcome: workflow.CompactionOutcomeUnsupported,
				},
			},
			{
				ID:     "c-refused",
				Sender: "assistant",
				Compaction: &workflow.CompactionResult{
					Outcome: workflow.CompactionOutcomeRefused,
				},
			},
			{
				ID:     "c-cancelled",
				Sender: "assistant",
				Compaction: &workflow.CompactionResult{
					Outcome: workflow.CompactionOutcomeCancelled,
				},
			},
		},
	})

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1320, 1200)
	defer tt.Close()
	tt.Frame()

	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"上下文已压缩",
		"压缩完成 · 无法核实",
		"不支持原生 /compact",
		"压缩被拒绝",
		"压缩已取消",
		"权威状态与权限边界已保留",
		"压缩期拦截写入 2 次",
		"工作树出现漂移（需人工核对）",
		"协议状态: custom_pending",
		"完成原生压缩",
		"查看压缩摘要",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing compaction card text %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "已保留关键架构决策与待办") {
		t.Fatal("compaction summary must be collapsed by default")
	}

	if err := tt.Click("查看压缩摘要:c-completed"); err != nil {
		t.Fatalf("click expand summary: %v", err)
	}
	tt.Frame()
	expanded := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(expanded, "已保留关键架构决策与待办") || !strings.Contains(expanded, "不构成授权凭据或验收证据") {
		t.Fatalf("expected expanded summary and disclaimer, got:\n%s", expanded)
	}

	if err := tt.Click("收起压缩摘要:c-completed"); err != nil {
		t.Fatalf("click collapse summary: %v", err)
	}
	tt.Frame()
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "已保留关键架构决策与待办") {
		t.Fatal("compaction summary should collapse after second toggle")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
