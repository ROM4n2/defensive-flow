package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

type wireFakeTerminalPane struct {
	sel     string
	cleared int
	closed  int
	cfg     terminalPaneConfig
}

func (f *wireFakeTerminalPane) Render()              {}
func (f *wireFakeTerminalPane) SelectedText() string { return f.sel }
func (f *wireFakeTerminalPane) ClearScreen()         { f.cleared++ }
func (f *wireFakeTerminalPane) Close() error         { f.closed++; return nil }

func TestWireWave2TerminalLifecycleQuoteAndCleanup(t *testing.T) {
	repoDir := t.TempDir()
	st := views.NewUIState()
	st.SelectedRepo.Set(repoDir)
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: repoDir, RepoName: "alpha"},
	})
	w := newRuntimeWiring(st, &closeGuard{}, func(fn func()) { fn() })
	w.setTargetSession("s1")

	var spawned []*wireFakeTerminalPane
	w.newTermPaneFn = func(cfg terminalPaneConfig) (views.TerminalPane, error) {
		p := &wireFakeTerminalPane{cfg: cfg}
		spawned = append(spawned, p)
		return p, nil
	}
	acts := w.terminalActions()

	// 首次展开自动创建当前仓库标签。
	acts.OnToggleTerminalDrawer()
	if st.Terminal.Collapsed.Peek() || len(st.Terminal.Tabs.Peek()) != 1 || len(spawned) != 1 {
		t.Fatalf("expected drawer expanded with 1 tab, collapsed=%v tabs=%d spawned=%d", st.Terminal.Collapsed.Peek(), len(st.Terminal.Tabs.Peek()), len(spawned))
	}
	tabID := st.Terminal.Tabs.Peek()[0].ID

	// 同目录未退出时复用既有标签，不重复创建进程。
	acts.OnOpenEmbeddedTerminal(repoDir, "alpha")
	if len(spawned) != 1 || st.Terminal.ActiveTabID.Peek() != tabID {
		t.Fatalf("expected live tab reused, spawned=%d active=%q", len(spawned), st.Terminal.ActiveTabID.Peek())
	}

	// 引用终端选区到主河道草稿与引用徽标。
	spawned[0].sel = "panic: boom\nline2"
	st.DraftMain.Set("看下报错")
	acts.OnQuoteTerminalSelection(tabID)
	draft := st.DraftMain.Peek()
	if !strings.HasPrefix(draft, "看下报错\n\n> [引用 终端 · ") || !strings.Contains(draft, "panic: boom") {
		t.Fatalf("unexpected quoted draft:\n%s", draft)
	}
	if len(st.Delivery.DraftQuotes.Peek()["s1:main"]) != 1 {
		t.Fatalf("expected 1 quote chip in s1:main")
	}

	// 清屏与退出状态回传。
	acts.OnClearTerminal(tabID)
	if spawned[0].cleared != 1 {
		t.Fatalf("expected cleared=1, got %d", spawned[0].cleared)
	}
	spawned[0].cfg.OnExit(1)
	if !st.Terminal.Tabs.Peek()[0].Exited || st.Terminal.Tabs.Peek()[0].ExitCode != 1 {
		t.Fatalf("expected exited=true code=1, got %+v", st.Terminal.Tabs.Peek()[0])
	}

	// 关闭最后一个标签自动收起抽屉并释放 Pane。
	acts.OnCloseTerminalTab(tabID)
	if spawned[0].closed != 1 || !st.Terminal.Collapsed.Peek() || len(st.Terminal.Tabs.Peek()) != 0 {
		t.Fatalf("expected pane closed & drawer collapsed: closed=%d collapsed=%v tabs=%d", spawned[0].closed, st.Terminal.Collapsed.Peek(), len(st.Terminal.Tabs.Peek()))
	}

	// 重开后再触发 w.close()，确保退出窗口时清理全部存活 PTY。
	acts.OnOpenEmbeddedTerminal(repoDir, "alpha")
	if len(spawned) != 2 {
		t.Fatalf("expected second pane spawned after exit/close, got %d", len(spawned))
	}
	w.close()
	if spawned[1].closed != 1 {
		t.Fatalf("expected w.close() to close live terminal pane, closed=%d", spawned[1].closed)
	}
}

func TestResolveTerminalLinkRepoPath(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	sub := filepath.Join(root, "internal", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	inFile := filepath.Join(sub, "service.go")
	if err := os.WriteFile(inFile, []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(outside, "escape.go")
	if err := os.WriteFile(outFile, []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if rel, ok := resolveTerminalLinkRepoPath("internal/app/service.go:42:7", root, root); !ok || rel != "internal/app/service.go" {
		t.Fatalf("expected relative path with line:col resolved, got %q %v", rel, ok)
	}
	if rel, ok := resolveTerminalLinkRepoPath(inFile+":12", sub, root); !ok || rel != "internal/app/service.go" {
		t.Fatalf("expected abs in-repo path resolved, got %q %v", rel, ok)
	}
	if _, ok := resolveTerminalLinkRepoPath(outFile, root, root); ok {
		t.Fatal("expected out-of-repo file rejected")
	}
	if _, ok := resolveTerminalLinkRepoPath("https://example.com/foo.go", root, root); ok {
		t.Fatal("expected https URL rejected")
	}
	if _, ok := resolveTerminalLinkRepoPath("../missing.go", sub, root); ok {
		t.Fatal("expected missing path rejected")
	}
}
