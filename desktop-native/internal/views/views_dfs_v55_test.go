package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestDFSImpactInspectCardAndTomlAdvisory(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("repo-v55")
	st.DFS.ModalOpen.Set(true)
	st.DFS.Status.Set(&app.DFSRepoStatus{
		Repo:      "repo-v55",
		Installed: true,
		Version:   "dfs-cli 5.5.0",
		HasConfig: true,
		ImpactInspect: &app.DFSImpactInspectSummary{
			Adapter:             "go",
			Mode:                "auto",
			Decision:            "fallback",
			Modules:             []string{".", "desktop-native"},
			ChangedFilesCount:   3,
			TotalTestable:       13,
			SelectedCount:       0,
			RunCount:            0,
			ReuseCount:          0,
			FallbackReason:      "env changed under full-env policy",
			ChangedEnvKeys:      []string{"ANTIGRAVITY_SESSION", "WT_SESSION"},
			RemovedEnvKeysCount: 2,
		},
		Receipt: app.DFSReceiptSummary{Status: "expired"},
	})
	st.DFS.TomlPreviewOpen.Set(true)
	st.DFS.TomlAlreadyExists.Set(true)
	original := "[tests]\ncommand = [\"go\", \"test\", \"./...\"]\n"
	advisory := "[tests]\ncommand = [\"go\", \"test\", \"./...\"]\n\n[tests.cache]\nstrict_env = true\n"
	st.DFS.TomlDraft.Set(original)
	st.DFS.TomlAdvisory.Set(advisory)
	st.DFS.TomlAdvisoryNotice.Set("Advisory proposal only: preserved")

	var copiedAdvisory string
	sh := NewWorkbenchShell(st, Actions{
		DFSActions: DFSActions{
			OnCopyDFSAdvisory: func(content string) { copiedAdvisory = content },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 900)
	defer tt.Close()
	tt.Frame()

	for _, want := range []string{
		"影响选择与缓存诊断",
		"回退全量",
		"模式 auto · 模块 ., desktop-native · 改动 3 文件 · 选中 0/13（执行 0 / 复用 0）",
		"回退原因：env changed under full-env policy",
		"变化环境键（仅键名）：ANTIGRAVITY_SESSION, WT_SESSION · 移除 2 个",
		"strict_env = true",
		"dfs-cli 只读建议模板（未修改原文件）",
		"Advisory proposal only: preserved",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in DFS modal", want)
		}
	}

	// 未点击载入前原草稿不得被覆盖。
	if st.DFS.TomlDraft.Peek() != original {
		t.Fatalf("draft must stay unchanged before user clicks load, got %q", st.DFS.TomlDraft.Peek())
	}
	if err := tt.Click("复制建议模板"); err != nil {
		t.Fatalf("click copy advisory failed: %v", err)
	}
	if copiedAdvisory != advisory {
		t.Fatalf("unexpected copied advisory: %q", copiedAdvisory)
	}
	if err := tt.Click("载入建议到草稿"); err != nil {
		t.Fatalf("click load advisory failed: %v", err)
	}
	if !strings.Contains(st.DFS.TomlDraft.Peek(), "strict_env = true") {
		t.Fatalf("expected draft updated with advisory, got %q", st.DFS.TomlDraft.Peek())
	}

	// 切换为 reuse_full 状态。
	st.DFS.Status.Set(&app.DFSRepoStatus{
		Repo:      "repo-v55",
		Installed: true,
		Version:   "dfs-cli 5.5.0",
		HasConfig: true,
		ImpactInspect: &app.DFSImpactInspectSummary{
			Mode:          "auto",
			Decision:      "reuse_full",
			Modules:       []string{".", "desktop-native"},
			TotalTestable: 13,
		},
		Receipt: app.DFSReceiptSummary{Status: "current"},
	})
	tt.Frame()
	if !tt.HasText("全量缓存可复用") {
		t.Fatal("expected 全量缓存可复用 badge")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
