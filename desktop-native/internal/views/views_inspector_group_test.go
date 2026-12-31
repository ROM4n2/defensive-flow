package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestDiffGroupingFilterExpandCollapseAndFileQuote(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("repo")
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "demo", Title: "检查器分组", ProfileID: "coord"},
	})
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(1)
	st.Inspector.DiffSourceMode.Set("working")
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
		Repo:   "repo",
		Branch: "main",
		Files: []app.WorkingTreeFile{
			{Path: "internal/app/session.go", Status: "M", Staged: true, Additions: 3},
			{Path: "desktop-native/views/diff_tab.go", Status: "M", Staged: false, Additions: 5},
		},
		Patch: "diff --git a/internal/app/session.go b/internal/app/session.go\n--- a/internal/app/session.go\n+++ b/internal/app/session.go\n@@ -1,1 +1,2 @@\n+line1\n diff --git a/desktop-native/views/diff_tab.go b/desktop-native/views/diff_tab.go\n--- a/desktop-native/views/diff_tab.go\n+++ b/desktop-native/views/diff_tab.go\n@@ -1,1 +1,2 @@\n+line2\n",
	})

	var quoted controller.EvidenceQuote
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnQuoteEvidence: func(q controller.EvidenceQuote) { quoted = q },
		},
	})
	tt := ui.NewTester(sh.Render, 1320, 860)
	defer tt.Close()
	tt.Frame()

	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"已暂存 (1)", "未暂存 (1)", "全部展开", "全部折叠"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing diff group/filter text %q in:\n%s", want, joined)
		}
	}

	if err := tt.Click("全部折叠差异"); err != nil {
		t.Fatalf("click collapse all failed: %v", err)
	}
	if !st.Inspector.DiffClosedFiles.Peek()["internal/app/session.go"] {
		t.Fatal("expected collapse all to close diff cards")
	}
	if err := tt.Click("全部展开差异"); err != nil {
		t.Fatalf("click expand all failed: %v", err)
	}
	if st.Inspector.DiffClosedFiles.Peek()["internal/app/session.go"] {
		t.Fatal("expected expand all to open diff cards")
	}

	// 模糊过滤仅保留 diff_tab.go。
	st.Inspector.DiffFilterQuery.Set("dtab")
	tt.Frame()
	if tt.HasText("已暂存 (1)") || !tt.HasText("未暂存 (1)") {
		t.Fatalf("fuzzy filter dtab should keep only diff_tab.go, texts=%v", tt.Texts())
	}

	// 切到项目文件 Tab 并点击引用文件按钮。
	st.Inspector.ActiveTab.Set(2)
	key := "repo:internal/app/a.go"
	st.Inspector.ActiveFileKey.Set(key)
	st.Inspector.FileCache.Set(map[string]app.FileContentView{
		key: {Scope: "repo", Path: "internal/app/a.go", Kind: "code", Content: "package app\nfunc Hello() {}\n", TotalBytes: 28},
	})
	tt.Frame()
	if err := tt.Click("引用文件:internal/app/a.go"); err != nil {
		t.Fatalf("click quote file failed: %v", err)
	}
	if quoted.Source != controller.QuoteSourceFile || quoted.Path != "internal/app/a.go" || !strings.Contains(quoted.Snippet, "func Hello()") {
		t.Fatalf("unexpected file quote: %+v", quoted)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
