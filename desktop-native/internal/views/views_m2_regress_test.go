package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestM2SplitMarkdownTypingPreservesFocus(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(2)
	st.Inspector.FilesRepo.Set("D:/repo/alpha")
	st.Inspector.OpenTabs.Set([]OpenFileTab{{Scope: "repo", Path: "README.md", Name: "README.md"}})
	st.Inspector.FileCache.Set(map[string]app.FileContentView{
		"repo:README.md": {Scope: "repo", Path: "README.md", Name: "README.md", Kind: "markdown", Content: "# Hi"},
	})
	st.Inspector.ActiveFileKey.Set("repo:README.md")
	st.Inspector.MdDraftKey.Set("repo:README.md")
	st.Inspector.MdDraft.Set("# Hi")
	st.Inspector.MdMode.Set(1) // 分屏模式

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.Frame()

	if err := tt.Focus("Markdown 源码"); err != nil {
		t.Fatalf("focus markdown textarea failed: %v", err)
	}
	tt.Type("a")
	tt.Frame()
	tt.Type("b")
	tt.Frame()
	if got := st.Inspector.MdDraft.Peek(); !strings.Contains(got, "ab") {
		t.Fatalf("expected both typed characters preserved without focus loss, got %q", got)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM2MultiHunkDiffQuoteZeroBasedBufferAndOctopusMerge(t *testing.T) {
	rawPatch := strings.Join([]string{
		"diff --git a/auth.go b/auth.go",
		"--- a/auth.go",
		"+++ b/auth.go",
		"@@ -1,2 +1,2 @@",
		" package auth",
		" // top",
		"@@ -50,3 +50,4 @@",
		" func verify() {",
		"+    return true",
		"     return false",
		" }",
		"",
	}, "\n")
	patches, err := editor.ParsePatch(rawPatch)
	if err != nil || len(patches) != 1 {
		t.Fatalf("ParsePatch failed: %v len=%d", err, len(patches))
	}
	// In 0-based newBuf: hunk 1 has lines 0,1; hunk 2 has lines 2 (" func verify() {" -> L50), 3 ("+    return true" -> L51), 4 ("     return false" -> L52), 5 (" }" -> L53).
	q := buildDiffQuote("auth.go", "cand99887766", patches[0], editor.DiffLineRange{Side: editor.DiffNew, Start: 3, End: 4}, true)
	if q.StartLine != 51 || q.EndLine != 52 {
		t.Fatalf("expected real 1-based file lines 51-52, got L%d-L%d", q.StartLine, q.EndLine)
	}
	if !strings.Contains(q.Snippet, "+    return true") || !strings.Contains(q.Snippet, "return false") {
		t.Fatalf("unexpected hunk 2 diff snippet: %q", q.Snippet)
	}
	if !strings.Contains(q.ID, ":new:cand9988:51-52") {
		t.Fatalf("expected side & short SHA in quote ID, got %q", q.ID)
	}

	// Octopus 3-parent merge where 2nd parent is already active on rightmost lane must NOT panic.
	nodes := []app.GitGraphNode{
		{SHA: "tip", Parents: []string{"p1"}},
		{SHA: "M", Parents: []string{"p0", "p1", "p2"}},
	}
	rows := computeGraphLanes(nodes)
	if len(rows) != 2 {
		t.Fatalf("expected 2 graph rows, got %d", len(rows))
	}
}

func TestM2DirtyTreeOpenAndEscapeClearPendingSwitch(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(2)
	st.Inspector.FilesRepo.Set("D:/repo/alpha")
	st.Inspector.DirCache.Set(map[string][]app.WorkspaceFileEntry{
		"": {
			{Path: "guide.md", Name: "guide.md", IsDir: false},
			{Path: "cached.md", Name: "cached.md", IsDir: false},
		},
	})
	st.Inspector.OpenTabs.Set([]OpenFileTab{
		{Scope: "repo", Path: "README.md", Name: "README.md"},
		{Scope: "repo", Path: "BIG.md", Name: "BIG.md"},
	})
	st.Inspector.FileCache.Set(map[string]app.FileContentView{
		"repo:README.md": {Scope: "repo", Path: "README.md", Name: "README.md", Kind: "markdown", Content: "# R"},
		"repo:BIG.md":    {Scope: "repo", Path: "BIG.md", Name: "BIG.md", Kind: "markdown", Content: "# B"},
	})
	st.Inspector.ActiveFileKey.Set("repo:README.md")
	st.Inspector.MdDraftKey.Set("repo:README.md")
	st.Inspector.MdDraft.Set("# Modified")
	st.Inspector.MdDirty.Set(true)

	var openedPath string
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnOpenFile: func(_, path string) { openedPath = path },
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.Frame()

	// 1. Click BIG.md tab -> dirty dialog -> press Escape -> PendingFileSwitch MUST clear!
	if err := tt.Click("标签:BIG.md"); err != nil {
		t.Fatalf("click BIG.md failed: %v", err)
	}
	tt.Frame()
	if st.Inspector.PendingFileSwitch.Peek() != "repo:BIG.md" {
		t.Fatalf("expected PendingFileSwitch=repo:BIG.md")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.Inspector.PendingFileSwitch.Peek() != "" {
		t.Fatalf("Escape must clear PendingFileSwitch, got %q", st.Inspector.PendingFileSwitch.Peek())
	}

	// 2. Now click × on README.md and confirm -> closes README.md (not hijacked by BIG.md!).
	if err := tt.Click("关闭文件:README.md"); err != nil {
		t.Fatalf("click close README.md failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("放弃修改并切换"); err != nil {
		t.Fatalf("click discard failed: %v", err)
	}
	tt.Frame()
	if len(st.Inspector.OpenTabs.Peek()) != 1 || st.Inspector.OpenTabs.Peek()[0].Path != "BIG.md" {
		t.Fatalf("expected README.md closed leaving only BIG.md, got %+v", st.Inspector.OpenTabs.Peek())
	}

	// 3. Mark BIG.md dirty, click unopened tree file guide.md -> confirm -> calls OnOpenFile("guide.md")!
	st.Inspector.MdDirty.Set(true)
	if err := tt.Click("文件:guide.md"); err != nil {
		t.Fatalf("click tree file guide.md failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("放弃修改并切换"); err != nil {
		t.Fatalf("click discard for tree file failed: %v", err)
	}
	tt.Frame()
	if openedPath != "guide.md" || st.Inspector.ActiveFileKey.Peek() != "repo:guide.md" {
		t.Fatalf("expected guide.md opened after dirty confirm, opened=%q active=%q", openedPath, st.Inspector.ActiveFileKey.Peek())
	}

	// 4. Dirty switch to a closed-but-cached file must re-add its tab instead of leaving a ghost active file.
	cache := st.Inspector.FileCache.Peek()
	nextCache := make(map[string]app.FileContentView, len(cache)+1)
	for k, v := range cache {
		nextCache[k] = v
	}
	nextCache["repo:cached.md"] = app.FileContentView{Scope: "repo", Path: "cached.md", Name: "cached.md", Kind: "markdown", Content: "# C"}
	st.Inspector.FileCache.Set(nextCache)
	st.Inspector.MdDirty.Set(true)
	if err := tt.Click("文件:cached.md"); err != nil {
		t.Fatalf("click cached tree file failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("放弃修改并切换"); err != nil {
		t.Fatalf("click discard for cached tree file failed: %v", err)
	}
	tt.Frame()
	hasCachedTab := false
	for _, tab := range st.Inspector.OpenTabs.Peek() {
		if tab.Scope == "repo" && tab.Path == "cached.md" {
			hasCachedTab = true
			break
		}
	}
	if !hasCachedTab || st.Inspector.ActiveFileKey.Peek() != "repo:cached.md" {
		t.Fatalf("expected cached.md re-added to OpenTabs and active, tabs=%+v active=%q", st.Inspector.OpenTabs.Peek(), st.Inspector.ActiveFileKey.Peek())
	}

	// 5. Closing the last remaining tab must clear FileError.
	st.Inspector.OpenTabs.Set([]OpenFileTab{{Scope: "repo", Path: "cached.md", Name: "cached.md"}})
	st.Inspector.ActiveFileKey.Set("repo:cached.md")
	st.Inspector.FileError.Set("stale read error")
	st.Inspector.MdDirty.Set(false)
	tt.Frame()
	if err := tt.Click("关闭文件:cached.md"); err != nil {
		t.Fatalf("click close last tab failed: %v", err)
	}
	tt.Frame()
	if st.Inspector.FileError.Peek() != "" || st.Inspector.ActiveFileKey.Peek() != "" {
		t.Fatalf("closing last tab must clear FileError and ActiveFileKey, err=%q active=%q", st.Inspector.FileError.Peek(), st.Inspector.ActiveFileKey.Peek())
	}
}

func TestM2AcceptanceDrawerManualBusyEscapeLockAndSelectedQuote(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Delivery.AcceptanceOpen.Set(true)
	st.Delivery.AcceptanceBusy.Set("manual:c1")
	st.Delivery.AcceptanceView.Set(&app.AcceptanceView{
		HasSpec:      true,
		SpecVersion:  1,
		IsCurrent:    true,
		HasEvidence:  true,
		CandidateSHA: "sha1",
		Spec: &workflow.AcceptanceSpec{
			Criteria: []workflow.CriterionSpec{
				{ID: "c1", Title: "C1", Kind: workflow.CriterionKindManual, Required: true},
				{ID: "c2", Title: "C2", Kind: workflow.CriterionKindManual, Required: true},
			},
		},
		Table: &workflow.AcceptanceEvidenceTable{
			Items: []workflow.CriterionEvidence{
				{CriterionID: "c1", Status: workflow.CriterionStatusPendingManual},
				{CriterionID: "c2", Status: workflow.CriterionStatusPendingManual},
			},
		},
	})

	var confirmHits, refreshHits, verifyHits int
	sh := NewWorkbenchShell(st, Actions{
		DeliveryActions: DeliveryActions{
			OnConfirmManualCriterion: func(_, _, _, _ string, _ int) { confirmHits++ },
			OnRefreshAcceptance:      func(_, _ string, _ int) { refreshHits++ },
			OnVerifyAcceptance:       func(_, _ string) { verifyHits++ },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.Frame()

	for _, lbl := range []string{"确认:c2", "刷新", "独立检出核验"} {
		if err := tt.Click(lbl); err != nil {
			t.Fatalf("click %s failed: %v", lbl, err)
		}
	}
	tt.Frame()
	if confirmHits != 0 || refreshHits != 0 || verifyHits != 0 {
		t.Fatalf("expected all sibling acceptance actions disabled while manual:c1 busy, got confirm=%d refresh=%d verify=%d", confirmHits, refreshHits, verifyHits)
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !st.Delivery.AcceptanceOpen.Peek() {
		t.Fatal("Escape must be blocked while manual:* confirmation is in flight")
	}

	// Explicit editor selection extracts exact lines (and trailing newline doesn't inflate tail count).
	buf := editor.NewBuffer("line1\nline2\nline3\n")
	ed := &editor.State{Buffer: buf, ReadOnly: true}
	ed.Select(6, 11) // "line2"
	q := extractEditorQuote(ed, controller.QuoteSourceLog, "verify", "sha1", "line1\nline2\nline3\n", "log:c1")
	if q.Snippet != "line2" || q.StartLine != 2 || q.EndLine != 2 {
		t.Fatalf("unexpected selected quote: %+v", q)
	}
	ed.Select(0, 0)
	qt := extractEditorQuote(ed, controller.QuoteSourceLog, "verify", "sha1", "line1\nline2\nline3\n", "log:c1")
	if qt.EndLine != 3 {
		t.Fatalf("expected trailing newline trimmed so EndLine=3, got %d", qt.EndLine)
	}
}
