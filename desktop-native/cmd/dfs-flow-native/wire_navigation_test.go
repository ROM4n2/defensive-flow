package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type navExportFakeBackend struct {
	*wireFakeBackend
	mu        sync.Mutex
	sent      []string
	addedDirs []string
	exportRes app.ExportSessionMarkdownResult
}

func (f *navExportFakeBackend) AddProject(_ context.Context, repo string) (app.ProjectInfo, error) {
	f.mu.Lock()
	f.addedDirs = append(f.addedDirs, repo)
	f.mu.Unlock()
	return app.ProjectInfo{Repo: repo, Name: filepath.Base(repo)}, nil
}

func (f *navExportFakeBackend) InspectSession(sid string) (app.SessionView, error) {
	return app.SessionView{Session: app.SessionRecord{ID: sid, Repo: "repo", ProfileID: "coord"}}, nil
}

func (f *navExportFakeBackend) SendSessionMessage(_ context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
	f.mu.Lock()
	f.sent = append(f.sent, req.Message)
	f.mu.Unlock()
	return app.SendSessionMessageResult{Message: app.SessionMessage{Status: "completed"}}, nil
}

func (f *navExportFakeBackend) ExportSessionMarkdown(req app.ExportSessionMarkdownRequest) (app.ExportSessionMarkdownResult, error) {
	res := f.exportRes
	if res.Filename == "" {
		res = app.ExportSessionMarkdownResult{
			Filename:     "dfs-flow-demo.md",
			Title:        "demo",
			Format:       req.Format,
			Markdown:     "# demo\n\nhello\n",
			MessageCount: 2,
		}
	}
	return res, nil
}

func newNavExportWiring(t *testing.T, fb *navExportFakeBackend) (*runtimeWiring, *views.UIState, func(), func(func() bool)) {
	t.Helper()
	st := views.NewUIState()
	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) { qMu.Lock(); queue = append(queue, fn); qMu.Unlock() }
	drain := func() {
		for {
			qMu.Lock()
			if len(queue) == 0 {
				qMu.Unlock()
				return
			}
			fns := queue
			queue = nil
			qMu.Unlock()
			for _, fn := range fns {
				fn()
			}
		}
	}
	waitUI := func(cond func() bool) {
		t.Helper()
		waitCond(t, func() bool {
			drain()
			return cond()
		})
	}
	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	w.ctrl = controller.NewWorkbenchController(fb, controller.ControllerCallbacks{Post: postUI})
	return w, st, drain, waitUI
}

func TestWireNavigationHistoryCycleDropAndExport(t *testing.T) {
	fb := &navExportFakeBackend{wireFakeBackend: newWireFakeBackend()}
	w, st, drain, waitUI := newNavExportWiring(t, fb)
	defer w.close()

	// 1. 导航后退/前进（重放不产生重复记录）与删除剪枝。
	w.recordNavVisit("s1", "main")
	w.recordNavVisit("s2", "main")
	st.Sessions.Set([]app.SessionSummary{{ID: "s1"}, {ID: "s2"}})
	st.ActiveSession.Set(&app.SessionView{Session: app.SessionRecord{ID: "s2", Repo: "repo"}})
	w.setTargetSession("s2")
	navActs := w.navigationActions()
	navActs.OnNavBack()
	waitUI(func() bool {
		cur := st.ActiveSession.Peek()
		return cur != nil && cur.Session.ID == "s1" && st.Nav.CanNavForward.Peek()
	})
	w.pruneNavSession("s1")
	drain()
	canBack, canFwd := st.Nav.CanNavBack.Peek(), st.Nav.CanNavForward.Peek()
	if canBack || canFwd {
		t.Fatalf("expected history pruned after removing s1: back=%v fwd=%v", canBack, canFwd)
	}

	// 2. 侧栏拖入目录（无活跃会话时同样直接添加项目）。
	projDir := t.TempDir()
	st.ActiveSession.Set(nil)
	navActs.OnDropProjectDirs([]string{projDir})
	waitUI(func() bool {
		fb.mu.Lock()
		defer fb.mu.Unlock()
		return len(fb.addedDirs) == 1 && fb.addedDirs[0] == projDir
	})

	// 3. 导出脱敏 Markdown（复制 + 写盘）。
	var copiedMu sync.Mutex
	var copied string
	w.copyTextFn = func(s string) {
		copiedMu.Lock()
		copied = s
		copiedMu.Unlock()
	}
	savePath := filepath.Join(t.TempDir(), "exported.md")
	w.saveFileFn = func(_, _ string) (string, error) { return savePath, nil }

	navActs.OnExportSessionMarkdown("s2", "main", app.SessionExportClean, false)
	waitUI(func() bool {
		copiedMu.Lock()
		got := copied
		copiedMu.Unlock()
		return got != "" && !st.Nav.ExportBusy.Peek()
	})
	copiedMu.Lock()
	gotCopied := copied
	copiedMu.Unlock()
	if !strings.Contains(gotCopied, "# demo") {
		t.Fatalf("unexpected copied markdown: %q", gotCopied)
	}

	navActs.OnExportSessionMarkdown("s2", "main", app.SessionExportFull, true)
	waitUI(func() bool {
		_, err := os.Stat(savePath)
		return err == nil && !st.Nav.ExportBusy.Peek()
	})
	raw, err := os.ReadFile(savePath)
	if err != nil || !strings.Contains(string(raw), "# demo") {
		t.Fatalf("unexpected exported file: err=%v body=%q", err, string(raw))
	}
}

func TestWireQueueSendNowSafetyGuards(t *testing.T) {
	fb := &navExportFakeBackend{wireFakeBackend: newWireFakeBackend()}
	w, st, drain, waitUI := newNavExportWiring(t, fb)
	defer w.close()

	w.setTargetSession("s1")
	w.enqueuePrompt("s1:main", "先等等", "", nil)
	w.enqueuePrompt("s1:main", "优先发我", "", nil)
	w.composerMediaActions().OnMoveQueued("s1:main", "q-2", -1)
	drain()
	if first := st.Media.QueueForLanePeek("s1:main").Items[0].ID; first != "q-2" {
		t.Fatalf("expected q-2 moved first, got %q", first)
	}

	// 忙碌时拒绝立即发送。
	st.SetMainSending("s1", true)
	w.sendQueuedNow("s1:main", "q-2")
	drain()
	if len(st.Media.QueueForLanePeek("s1:main").Items) != 2 {
		t.Fatal("busy lane must refuse immediate send")
	}

	// 存在待审批权限时同样拒绝立即发送。
	st.SetMainSending("s1", false)
	st.Controls.PendingPermissions.Set([]workflow.PermissionPrompt{{RequestID: "p1"}})
	w.sendQueuedNow("s1:main", "q-2")
	drain()
	if len(st.Media.QueueForLanePeek("s1:main").Items) != 2 {
		t.Fatal("pending permission must refuse immediate send")
	}

	// 空闲且无审批 -> 立即发出 q-2，本轮完成后自动排空队列中的 q-1。
	st.Controls.PendingPermissions.Set(nil)
	w.sendQueuedNow("s1:main", "q-2")
	waitUI(func() bool {
		fb.mu.Lock()
		defer fb.mu.Unlock()
		return len(fb.sent) == 2 && !st.MainSending.Peek()["s1"]
	})
	fb.mu.Lock()
	sent := append([]string(nil), fb.sent...)
	fb.mu.Unlock()
	if sent[0] != "优先发我" || sent[1] != "先等等" || len(st.Media.QueueForLanePeek("s1:main").Items) != 0 {
		t.Fatalf("unexpected send-now outcome: sent=%q rem=%+v", sent, st.Media.QueueForLanePeek("s1:main").Items)
	}
}
