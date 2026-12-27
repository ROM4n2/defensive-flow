package views

import (
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestM5InspectorShellAndDiffDualTheme(t *testing.T) {
	for _, mode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(mode, func(t *testing.T) {
			st := NewUIState()
			st.ThemeMode.Set(mode)
			st.ActiveSession.Set(sampleSessionView(t))
			st.Inspector.Collapsed.Set(false)
			st.Inspector.ActiveTab.Set(1)
			st.Inspector.DiffSourceMode.Set("working")
			st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
				Repo:    "D:/repo/alpha",
				HeadSHA: "aaaa1111",
				Files: []app.WorkingTreeFile{
					{Path: "add.go", Status: "A", Additions: 10},
					{Path: "mod.go", Status: "M", Additions: 2, Deletions: 1},
					{Path: "del.go", Status: "D", Deletions: 5},
					{Path: "ren.go", Status: "R", Additions: 1, Deletions: 1},
					{Path: "new.txt", Status: "?", Untracked: true},
				},
				Patch: sampleMultiFilePatch,
			})
			st.Inspector.Diff.Set(&app.DiffView{
				FromSHA: "1111aaaa",
				ToSHA:   "2222bbbb",
				Files:   []app.DiffFileStat{{Path: "foo.ts", Status: "M", Additions: 1}},
				Patch:   sampleMultiFilePatch,
			})
			st.Inspector.SelectedFromSHA.Set("1111aaaa")
			st.Inspector.SelectedToSHA.Set("2222bbbb")

			var refreshed, swapped bool
			sh := NewWorkbenchShell(st, Actions{
				InspectorActions: InspectorActions{
					OnRefreshInspector: func() { refreshed = true },
					OnCompareCommits: func(from, to string) {
						if from == "2222bbbb" && to == "1111aaaa" {
							swapped = true
						}
					},
				},
			})
			tt := ui.NewTester(sh.Render, 1360, 860)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.SetDark(mode == app.ThemeDark)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()

			for _, want := range []string{"A", "M", "D", "R", "?"} {
				if !tt.HasText(want) {
					t.Fatalf("expected diff status badge %q in %s theme", want, mode)
				}
			}
			if err := tt.Click("刷新当前面板"); err != nil {
				t.Fatalf("click refresh failed: %v", err)
			}
			if !refreshed {
				t.Fatal("expected OnRefreshInspector called")
			}
			if err := tt.Click("支流 / 提交"); err != nil {
				t.Fatalf("click compare mode failed: %v", err)
			}
			tt.Frame()
			if err := tt.Click("对调基准与目标"); err != nil {
				t.Fatalf("click swap compare failed: %v", err)
			}
			if !swapped {
				t.Fatal("expected OnCompareCommits called after swap")
			}
			if err := tt.Click("放大右侧面板"); err != nil {
				t.Fatalf("click maximize failed: %v", err)
			}
			tt.Frame()
			if err := tt.Click("恢复分屏"); err != nil {
				t.Fatalf("click restore split failed: %v", err)
			}
			tt.Frame()
			if st.Inspector.Maximized.Peek() {
				t.Fatal("expected Maximized=false after restore")
			}
			if err := tt.Click("收起右侧面板"); err != nil {
				t.Fatalf("click collapse inspector failed: %v", err)
			}
			tt.Frame()
			if !st.Inspector.Collapsed.Peek() {
				t.Fatal("expected inspector collapsed")
			}
			if u := tt.Untracked(); len(u) != 0 {
				t.Fatalf("unexpected untracked reads: %v", u)
			}
			if w := tt.OwnedWrites(); len(w) != 0 {
				t.Fatalf("unexpected owned writes: %v", w)
			}
		})
	}
}

func TestM5GitGraphFilesAndMarkdownDualTheme(t *testing.T) {
	for _, mode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(mode, func(t *testing.T) {
			st := NewUIState()
			st.ThemeMode.Set(mode)
			st.ActiveSession.Set(sampleSessionView(t))
			st.Inspector.Collapsed.Set(false)
			st.Inspector.ActiveTab.Set(0)
			st.Inspector.Graph.Set(&app.GitGraphView{
				Repo:    "D:/repo/alpha",
				Branch:  "main",
				HeadSHA: "aaaa1111bbbb2222",
				Nodes: []app.GitGraphNode{
					{SHA: "aaaa1111bbbb2222", ShortSHA: "aaaa1111", Parents: []string{"cccc3333", "dddd4444"}, Refs: []string{"HEAD", "main"}, Author: "dev", Subject: "merge feature"},
					{SHA: "cccc3333", ShortSHA: "cccc3333", Parents: []string{"eeee5555"}, Author: "dev", Subject: "base commit"},
					{SHA: "dddd4444", ShortSHA: "dddd4444", Parents: []string{"eeee5555"}, Refs: []string{"feat/ui"}, Author: "dev", Subject: "branch commit"},
				},
			})
			st.Inspector.CommitDetailCache.Set(map[string]app.CommitDetail{
				"aaaa1111bbbb2222": {
					SHA: "aaaa1111bbbb2222", ShortSHA: "aaaa1111", Subject: "merge feature", Author: "dev",
					Files: []app.DiffFileStat{{Path: "foo.ts", Status: "M", Additions: 2, Deletions: 1}},
					Patch: sampleMultiFilePatch,
				},
			})

			var savedPath string
			sh := NewWorkbenchShell(st, Actions{
				InspectorActions: InspectorActions{
					OnSaveFile: func(_, path, _ string) { savedPath = path },
				},
			})
			tt := ui.NewTester(sh.Render, 1360, 860)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.SetDark(mode == app.ThemeDark)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()

			if !tt.HasText("aaaa1111") || !tt.HasText("feat/ui") {
				t.Fatalf("expected short SHA and branch ref in graph, got %v", tt.Texts())
			}
			if err := tt.Click("提交:aaaa1111"); err != nil {
				t.Fatalf("click commit failed: %v", err)
			}
			tt.Frame()
			if !st.Inspector.CommitDetailOpen.Peek() {
				t.Fatal("expected CommitDetailOpen=true")
			}
			if err := tt.Click("关闭提交详情"); err != nil {
				t.Fatalf("click close commit detail failed: %v", err)
			}
			tt.Frame()
			if st.Inspector.CommitDetailOpen.Peek() {
				t.Fatal("expected CommitDetailOpen=false")
			}

			// Switch to Files tab and exercise tree dir, markdown frontmatter, dirty save, and close tab.
			st.Inspector.FilesRepo.Set("D:/repo/alpha")
			st.Inspector.DirCache.Set(map[string][]app.WorkspaceFileEntry{
				"":    {{Path: "src", Name: "src", IsDir: true}, {Path: "README.md", Name: "README.md"}},
				"src": {{Path: "src/main.go", Name: "main.go"}},
			})
			st.Inspector.OpenTabs.Set([]OpenFileTab{{Scope: "repo", Path: "README.md", Name: "README.md"}})
			st.Inspector.FileCache.Set(map[string]app.FileContentView{
				"repo:README.md":   {Scope: "repo", Path: "README.md", Name: "README.md", Kind: "markdown", Content: "---\ntitle: Demo\n---\n# Hi"},
				"repo:src/main.go": {Scope: "repo", Path: "src/main.go", Name: "main.go", Kind: "code", Content: "package main\n"},
			})
			st.Inspector.ActiveFileKey.Set("repo:README.md")
			st.Inspector.MdDraftKey.Set("repo:README.md")
			st.Inspector.MdDraft.Set("---\ntitle: Demo\n---\n# Hi edited")
			st.Inspector.MdDirty.Set(true)
			if err := tt.Click("项目文件"); err != nil {
				t.Fatalf("click files tab failed: %v", err)
			}
			tt.Frame()

			if !tt.HasText("文档元信息（YAML Frontmatter）") || !tt.HasText("未保存") {
				t.Fatalf("expected frontmatter collapsible and dirty badge, got %v", tt.Texts())
			}
			if err := tt.Click("目录:src"); err != nil {
				t.Fatalf("click dir src failed: %v", err)
			}
			tt.Frame()
			if !tt.HasText("main.go") {
				t.Fatalf("expected expanded dir child main.go, got %v", tt.Texts())
			}
			if err := tt.Click("保存 (Ctrl+S)"); err != nil {
				t.Fatalf("click save failed: %v", err)
			}
			if savedPath != "README.md" {
				t.Fatalf("expected savedPath=README.md, got %q", savedPath)
			}
			st.Inspector.MdDirty.Set(false)
			tt.Frame()
			if err := tt.Click("关闭文件:README.md"); err != nil {
				t.Fatalf("click close file tab failed: %v", err)
			}
			tt.Frame()
			if len(st.Inspector.OpenTabs.Peek()) != 0 {
				t.Fatalf("expected README.md tab closed")
			}
			if u := tt.Untracked(); len(u) != 0 {
				t.Fatalf("unexpected untracked reads: %v", u)
			}
			if w := tt.OwnedWrites(); len(w) != 0 {
				t.Fatalf("unexpected owned writes: %v", w)
			}
		})
	}
}
