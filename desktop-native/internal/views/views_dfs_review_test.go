package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestWave2DFSBadgeAndModalInteractions(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("repo-a")
	st.DFS.Status.Set(&app.DFSRepoStatus{
		Repo:      "repo-a",
		Installed: true,
		Version:   "dfs-cli 5.4.0",
		HasConfig: false,
	})

	var previewed, ranAction, wroteContent, copiedMD, copiedDraft string
	var wroteOverwrite bool
	sh := NewWorkbenchShell(st, Actions{
		DFSActions: DFSActions{
			OnPreviewDFSToml: func() {
				previewed = "yes"
				st.DFS.TomlDraft.Set("[tests]\ncommand = [\"go\", \"test\", \"./...\"]\n")
				st.DFS.TomlNotice.Set("确认后写入 .dfs.toml")
				st.DFS.TomlPreviewOpen.Set(true)
			},
			OnWriteDFSToml: func(content string, overwrite bool) {
				wroteContent = content
				wroteOverwrite = overwrite
			},
			OnRunDFSCommand:     func(action string) { ranAction = action },
			OnCopyDFSMarkdown:   func(md string) { copiedMD = md },
			OnCopyDFSIssueDraft: func(draft string) { copiedDraft = draft },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	// 未配置时显示初始化 .dfs.toml 按钮。
	if err := tt.Click("初始化 .dfs.toml"); err != nil {
		t.Fatalf("click init toml failed: %v", err)
	}
	tt.Frame()
	if previewed != "yes" || !st.DFS.ModalOpen.Peek() {
		t.Fatalf("expected modal opened & preview triggered, got previewed=%q open=%v", previewed, st.DFS.ModalOpen.Peek())
	}
	if err := tt.Click("确认写入 .dfs.toml"); err != nil {
		t.Fatalf("click write toml failed: %v", err)
	}
	if !strings.Contains(wroteContent, "[tests]") || wroteOverwrite {
		t.Fatalf("unexpected write args: %q overwrite=%v", wroteContent, wroteOverwrite)
	}

	// 切换为已配置 + 回执有效 + 有异常事件，校验操作按钮。
	st.DFS.Status.Set(&app.DFSRepoStatus{
		Repo:       "repo-a",
		Installed:  true,
		Version:    "dfs-cli 5.4.0",
		HasConfig:  true,
		EventCount: 1,
		StatsRaw:   "Totals: runs=1 passed=1",
		EventsRaw:  "- [warn] sample",
		IssueDraft: "### 脱敏草稿",
		Receipt: app.DFSReceiptSummary{
			Status:   "current",
			RawText:  "receipt: current",
			Markdown: "## dfs-cli receipt",
		},
	})
	tt.Frame()
	if !tt.HasText("DFS · 回执有效") {
		t.Fatal("expected DFS · 回执有效 badge")
	}
	if err := tt.Click("运行 dfs-cli run"); err != nil {
		t.Fatalf("click run failed: %v", err)
	}
	if ranAction != "run" {
		t.Fatalf("expected run action, got %q", ranAction)
	}
	if err := tt.Click("复制 PR Markdown 证据"); err != nil {
		t.Fatalf("click copy md failed: %v", err)
	}
	if copiedMD != "## dfs-cli receipt" {
		t.Fatalf("unexpected copied markdown: %q", copiedMD)
	}
	if err := tt.Click("复制脱敏上游 Issue 草稿"); err != nil {
		t.Fatalf("click copy draft failed: %v", err)
	}
	if copiedDraft != "### 脱敏草稿" {
		t.Fatalf("unexpected copied draft: %q", copiedDraft)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestWave2DFSStructuredStatesAndSchemaNotice(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("repo-a")
	st.DFS.ModalOpen.Set(true)
	reuse := 0.5
	impact := 0.25
	st.DFS.Status.Set(&app.DFSRepoStatus{
		Repo:         "repo-a",
		Installed:    true,
		Version:      "dfs-cli 5.4.0",
		HasConfig:    true,
		EventCount:   1,
		SchemaNotice: "schema_version=2 未支持，已 fail-closed",
		Receipt: app.DFSReceiptSummary{
			Status:           "unknown",
			StopEvidenceNote: "receipt expired note",
			Impact:           &app.DFSImpactSummary{Ran: 2, Reused: 4, Total: 6, UnitsCount: 6, TriggersCount: 3},
		},
		Stats: &app.DFSStatsSummary{
			Status:     "ok",
			Runs:       6,
			Passed:     5,
			Blocked:    1,
			ReuseRate:  &reuse,
			ImpactRate: &impact,
			Fallbacks:  map[string]int{"env_changed": 1},
		},
		Events: []app.DFSEventSummary{
			{Timestamp: "2026-12-30T01:02:03Z", Severity: "warn", Kind: "impact_fallback", Detail: "env changed"},
		},
	})
	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	for _, want := range []string{
		"DFS · 状态未知",
		"schema_version=2 未支持，已 fail-closed",
		"影响选择：运行 2 · 复用 4 · 共 6 · 单元 6 · 触发 3",
		"receipt expired note",
		"运行 6 / 通过 5 / 阻断 1",
		"复用率 50%",
		"影响率 25%",
		"回退分布：env_changed=1",
		"impact_fallback",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected structured text %q in DFS modal/badge", want)
		}
	}

	st.DFS.Status.Set(&app.DFSRepoStatus{
		Repo:      "repo-a",
		Installed: true,
		HasConfig: true,
		Receipt:   app.DFSReceiptSummary{Status: "expired"},
	})
	tt.Frame()
	if !tt.HasText("DFS · 回执过期") {
		t.Fatal("expected expired receipt to render DFS · 回执过期 badge")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestWave2DiffInlineReviewCommentQueue(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("repo-a")
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(1)
	st.Inspector.DiffSourceMode.Set("working")
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
		HeadSHA: "abcdef123456",
		Files: []app.WorkingTreeFile{
			{Path: "main.go", Status: "M", Additions: 1, Deletions: 0},
		},
		Patch: "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,2 +1,3 @@\n package main\n+// hello\n func main() {}\n",
	})

	var filled, sent string
	sh := NewWorkbenchShell(st, Actions{
		ReviewQueueActions: ReviewQueueActions{
			OnFillReviewToComposer: func(b string) { filled = b },
			OnSendReviewBundle:     func(b string) { sent = b },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("批注:main.go"); err != nil {
		t.Fatalf("click add comment failed: %v", err)
	}
	tt.Frame()
	st.ReviewQueue.ComposerText.Set("这里需要补错误日志")
	tt.Frame()
	if err := tt.Click("提交批注:main.go"); err != nil {
		t.Fatalf("click submit comment failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Diff 批注队列 (1)") {
		t.Fatal("expected queue header with 1 item")
	}
	if err := tt.Click("回填批注队列"); err != nil {
		t.Fatalf("click fill failed: %v", err)
	}
	if !strings.Contains(filled, "这里需要补错误日志") {
		t.Fatalf("unexpected filled bundle: %q", filled)
	}
	if err := tt.Click("一键发送批注队列"); err != nil {
		t.Fatalf("click send failed: %v", err)
	}
	if !strings.Contains(sent, "main.go") {
		t.Fatalf("unexpected sent bundle: %q", sent)
	}

	cid := st.ReviewQueue.Comments.Peek()[0].ID
	if err := tt.Click("移除批注:" + cid); err != nil {
		t.Fatalf("click remove failed: %v", err)
	}
	tt.Frame()
	if len(st.ReviewQueue.Comments.Peek()) != 0 {
		t.Fatal("expected queue empty after remove")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
