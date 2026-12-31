package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

const sampleMultiFilePatch = `diff --git a/foo.ts b/foo.ts
index 1111111..2222222 100644
--- a/foo.ts
+++ b/foo.ts
@@ -1,2 +1,3 @@
 export const a = 1;
+export const b = 2;
 export const c = 3;
diff --git a/foo.tsx b/foo.tsx
index 3333333..4444444 100644
--- a/foo.tsx
+++ b/foo.tsx
@@ -1,2 +1,3 @@
 export const X = () => null;
+export const Y = () => null;
 export const Z = () => null;
`

func TestM2RightInspectorTabsMaximizeCloseAndHygiene(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Inspector.Collapsed.Set(false)
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
		Repo:  "D:/repo/alpha",
		Files: []app.WorkingTreeFile{{Path: "foo.ts", Status: "M", Additions: 1}},
		Patch: sampleMultiFilePatch,
	})

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("Git Graph") || !tt.HasText("改动 Diff") || !tt.HasText("项目文件") {
		t.Fatalf("expected all 3 inspector tabs, got %v", tt.Texts())
	}

	// Switch tabs via Segmented.
	if err := tt.Click("改动 Diff"); err != nil {
		t.Fatalf("click diff tab failed: %v", err)
	}
	tt.Frame()
	if st.Inspector.ActiveTab.Peek() != 1 {
		t.Fatalf("expected ActiveTab=1, got %d", st.Inspector.ActiveTab.Peek())
	}
	if err := tt.Click("项目文件"); err != nil {
		t.Fatalf("click files tab failed: %v", err)
	}
	tt.Frame()
	if st.Inspector.ActiveTab.Peek() != 2 {
		t.Fatalf("expected ActiveTab=2, got %d", st.Inspector.ActiveTab.Peek())
	}

	// Maximize hides center pane (chat header disappears).
	if err := tt.Click("放大右侧面板"); err != nil {
		t.Fatalf("click maximize failed: %v", err)
	}
	tt.Frame()
	if !st.Inspector.Maximized.Peek() {
		t.Fatal("expected Maximized=true")
	}
	if tt.HasText("终端打开仓库") {
		t.Fatal("expected center pane hidden when right inspector maximized")
	}

	// Close collapses inspector AND resets Maximized.
	if err := tt.Click("收起右侧面板"); err != nil {
		t.Fatalf("click close inspector failed: %v", err)
	}
	tt.Frame()
	if !st.Inspector.Collapsed.Peek() || st.Inspector.Maximized.Peek() {
		t.Fatalf("expected Collapsed=true Maximized=false, got collapsed=%v max=%v", st.Inspector.Collapsed.Peek(), st.Inspector.Maximized.Peek())
	}
	if !tt.HasText("终端打开仓库") {
		t.Fatal("expected center pane restored after closing maximized inspector")
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM2DiffViewerModesDiscardConfirmAndQuote(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(1)
	st.Inspector.DiffSourceMode.Set("working")
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
		Repo: "D:/repo/alpha",
		Files: []app.WorkingTreeFile{
			{Path: "foo.ts", Status: "M", Additions: 1},
			{Path: "img.bin", Status: "M", Binary: true},
		},
		Patch:     sampleMultiFilePatch,
		Truncated: true,
	})
	st.Inspector.Diff.Set(&app.DiffView{
		FromSHA: "11111111aaaaaaaa",
		ToSHA:   "22222222bbbbbbbb",
		Files:   []app.DiffFileStat{{Path: "foo.ts", Status: "M", Additions: 1}},
		Patch:   sampleMultiFilePatch,
	})

	var discarded string
	var quoted []controller.EvidenceQuote
	var sent int
	sh := NewWorkbenchShell(st, Actions{
		OnSendMain: func(string, string) { sent++ },
		InspectorActions: InspectorActions{
			OnDiscardWorkingTreeFile: func(path string) { discarded = path },
			OnQuoteEvidence:          func(q controller.EvidenceQuote) { quoted = append(quoted, q) },
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	if !tt.HasText("已截断") && !tt.HasText("截断") {
		t.Fatalf("expected truncated notice in DiffViewerTab, got %v", tt.Texts())
	}
	if !tt.HasText("二进制文件") {
		t.Fatalf("expected binary file placeholder, got %v", tt.Texts())
	}

	// Switch Unified -> Split layout.
	if err := tt.Click("分栏"); err != nil {
		t.Fatalf("click Split layout failed: %v", err)
	}
	tt.Frame()
	if st.Inspector.DiffLayout.Peek() != 1 {
		t.Fatalf("expected DiffLayout=1 (Split), got %d", st.Inspector.DiffLayout.Peek())
	}

	// Quote button emits EvidenceQuote without sending.
	if err := tt.Click("引用:foo.ts"); err != nil {
		t.Fatalf("click quote button failed: %v", err)
	}
	tt.Frame()
	if len(quoted) != 1 || quoted[0].Path != "foo.ts" || quoted[0].Source != controller.QuoteSourceDiff {
		t.Fatalf("unexpected quoted evidence: %+v", quoted)
	}
	if sent != 0 {
		t.Fatalf("quoting evidence must never auto-send, sent=%d", sent)
	}

	// Working-tree discard requires AlertDialog confirmation with exact path.
	if err := tt.Click("回滚:foo.ts"); err != nil {
		t.Fatalf("click discard failed: %v", err)
	}
	tt.Frame()
	if !st.Inspector.DiscardDialogOpen.Peek() || discarded != "" {
		t.Fatalf("expected discard confirmation dialog open before calling backend")
	}
	if err := tt.Click("确认回滚"); err != nil {
		t.Fatalf("click confirm discard failed: %v", err)
	}
	tt.Frame()
	if discarded != "foo.ts" {
		t.Fatalf("expected discarded='foo.ts', got %q", discarded)
	}

	// Compare mode MUST NOT show discard buttons.
	if err := tt.Click("支流 / 提交"); err != nil {
		t.Fatalf("click compare mode failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("回滚") {
		t.Fatal("compare mode must not render discard buttons")
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM2GitGraphExactPatchFilterAndJumpCallbacks(t *testing.T) {
	// Unit check exact matching: foo.ts must NOT include foo.tsx hunk!
	filtered := filterPatchByExactFile(sampleMultiFilePatch, "foo.ts")
	if !strings.Contains(filtered, "export const b = 2;") || strings.Contains(filtered, "export const Y = () => null;") {
		t.Fatalf("filterPatchByExactFile leaked sibling prefix file:\n%s", filtered)
	}

	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(0)
	st.Inspector.Graph.Set(&app.GitGraphView{
		Repo:    "D:/repo/alpha",
		Branch:  "main",
		HeadSHA: "aaaa1111bbbb2222",
		Nodes: []app.GitGraphNode{
			{SHA: "aaaa1111bbbb2222", ShortSHA: "aaaa1111", Refs: []string{"HEAD", "main"}, Author: "dev", Subject: "fix exact filter"},
		},
	})
	st.Inspector.CommitDetailCache.Set(map[string]app.CommitDetail{
		"aaaa1111bbbb2222": {
			SHA:      "aaaa1111bbbb2222",
			ShortSHA: "aaaa1111",
			Subject:  "fix exact filter",
			Author:   "dev",
			Files: []app.DiffFileStat{
				{Path: "foo.ts", Status: "M", Additions: 1},
				{Path: "foo.tsx", Status: "M", Additions: 1},
			},
			Patch: sampleMultiFilePatch,
		},
	})

	var diffOpened, fileOpened string
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnOpenCommitInDiff: func(d app.CommitDetail) { diffOpened = d.SHA },
			OnOpenRepoFile:     func(p string) { fileOpened = p },
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	if err := tt.Click("提交:aaaa1111"); err != nil {
		t.Fatalf("click commit row failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("在改动 Diff 中查看"); err != nil {
		t.Fatalf("click open commit in diff failed: %v", err)
	}
	if diffOpened != "aaaa1111bbbb2222" {
		t.Fatalf("expected OnOpenCommitInDiff SHA, got %q", diffOpened)
	}
	if err := tt.Click("打开文件:foo.ts"); err != nil {
		t.Fatalf("click open repo file failed: %v", err)
	}
	if fileOpened != "foo.ts" {
		t.Fatalf("expected OnOpenRepoFile='foo.ts', got %q", fileOpened)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM2FilesRepoResetTruncatedReadOnlyAndDirtyGuard(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(2)
	st.Inspector.FilesRepo.Set("D:/repo/alpha")
	st.Inspector.OpenTabs.Set([]OpenFileTab{
		{Scope: "repo", Path: "README.md", Name: "README.md"},
		{Scope: "repo", Path: "BIG.md", Name: "BIG.md"},
	})
	st.Inspector.FileCache.Set(map[string]app.FileContentView{
		"repo:README.md": {Scope: "repo", Path: "README.md", Name: "README.md", Kind: "markdown", Content: "# Hello"},
		"repo:BIG.md":    {Scope: "repo", Path: "BIG.md", Name: "BIG.md", Kind: "markdown", Content: "# Truncated", Truncated: true},
	})
	st.Inspector.ActiveFileKey.Set("repo:BIG.md")
	st.Inspector.MdMode.Set(2) // attempt source mode on truncated file
	st.Inspector.MdDraft.Set("# Truncated")
	st.Inspector.MdDraftKey.Set("repo:BIG.md")

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	// Truncated markdown file must force read-only preview (no edit mode / no save button).
	if tt.HasText("源码") || tt.HasText("保存 (Ctrl+S)") {
		t.Fatalf("truncated markdown file must force read-only preview, texts=%v", tt.Texts())
	}

	// Switch to README.md, mark dirty, then try switching back to BIG.md -> dirty dialog opens!
	if err := tt.Click("标签:README.md"); err != nil {
		t.Fatalf("switch to README.md failed: %v", err)
	}
	tt.Frame()
	st.Inspector.MdDraft.Set("# Modified")
	st.Inspector.MdDirty.Set(true)
	tt.Frame()
	if err := tt.Click("标签:BIG.md"); err != nil {
		t.Fatalf("click BIG.md tab failed: %v", err)
	}
	tt.Frame()
	if !st.Inspector.DirtyDialogOpen.Peek() || st.Inspector.ActiveFileKey.Peek() != "repo:README.md" {
		t.Fatalf("expected dirty guard dialog to block silent tab switch, open=%v active=%q", st.Inspector.DirtyDialogOpen.Peek(), st.Inspector.ActiveFileKey.Peek())
	}

	// Switching repo resets open tabs and cache.
	st.Inspector.ResetForRepo("D:/repo/beta")
	tt.Frame()
	if len(st.Inspector.OpenTabs.Peek()) != 0 || st.Inspector.ActiveFileKey.Peek() != "" || len(st.Inspector.FileCache.Peek()) != 0 {
		t.Fatalf("expected ResetForRepo to clear open tabs and cache")
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
