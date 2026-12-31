package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type composerMediaFakeBackend struct {
	*wireFakeBackend
	mu        sync.Mutex
	sentReqs  []app.SendSessionMessageRequest
	nextResp  []app.SendSessionMessageResult
	nextErr   []error
}

func (f *composerMediaFakeBackend) SendSessionMessage(_ context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
	f.mu.Lock()
	f.sentReqs = append(f.sentReqs, req)
	var res app.SendSessionMessageResult
	var err error
	if len(f.nextResp) > 0 {
		res = f.nextResp[0]
		f.nextResp = f.nextResp[1:]
	} else {
		res = app.SendSessionMessageResult{Message: app.SessionMessage{Status: "completed"}}
	}
	if len(f.nextErr) > 0 {
		err = f.nextErr[0]
		f.nextErr = f.nextErr[1:]
	}
	f.mu.Unlock()
	return res, err
}

func (f *composerMediaFakeBackend) recorded() []app.SendSessionMessageRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]app.SendSessionMessageRequest, len(f.sentReqs))
	copy(out, f.sentReqs)
	return out
}

type fakeNotifier struct {
	mu          sync.Mutex
	focused     bool
	focusCalls  int
	shown       []controller.NotifyEvent
	clickByID   map[string]func()
	dismissed   []string
	closedAll   bool
	taskbarStat string
	taskbarFlsh bool
}

func newFakeNotifier() *fakeNotifier {
	return &fakeNotifier{clickByID: make(map[string]func())}
}
func (n *fakeNotifier) Show(ev controller.NotifyEvent, onClick func()) {
	n.mu.Lock()
	n.shown = append(n.shown, ev)
	if onClick != nil {
		n.clickByID[ev.ID] = onClick
	}
	n.mu.Unlock()
}
func (n *fakeNotifier) Dismiss(id string) {
	n.mu.Lock()
	n.dismissed = append(n.dismissed, id)
	n.mu.Unlock()
}
func (n *fakeNotifier) CloseAll() {
	n.mu.Lock()
	n.closedAll = true
	n.mu.Unlock()
}
func (n *fakeNotifier) IsFocused() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.focused
}
func (n *fakeNotifier) FocusWindow() {
	n.mu.Lock()
	n.focusCalls++
	n.focused = true
	n.mu.Unlock()
}
func (n *fakeNotifier) SetTaskbar(state string, flash bool) {
	n.mu.Lock()
	n.taskbarStat = state
	n.taskbarFlsh = flash
	n.mu.Unlock()
}

func newComposerMediaWiring(t *testing.T, fb *composerMediaFakeBackend) (*runtimeWiring, *views.UIState, *sync.Mutex) {
	t.Helper()
	st := views.NewUIState()
	var uiMu sync.Mutex
	post := func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, post)
	w.ctrl = controller.NewWorkbenchController(fb, controller.ControllerCallbacks{Post: post})
	return w, st, &uiMu
}

func waitWiring(t *testing.T, mu *sync.Mutex, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ok := cond()
		mu.Unlock()
		if ok {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestWireComposerMediaQueueDrainPauseEditAndResume(t *testing.T) {
	fb := &composerMediaFakeBackend{wireFakeBackend: newWireFakeBackend()}
	w, st, uiMu := newComposerMediaWiring(t, fb)
	defer w.close()

	uiMu.Lock()
	st.ActiveSession.Set(&app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "repo"}})
	w.setTargetSession("s1")
	w.enqueuePrompt("s1:main", "第二条", "", nil)
	w.enqueuePrompt("s1:main", "第三条", "", nil)
	w.editQueuedPrompt("s1:main", "q-2")
	draft := st.DraftMain.Peek()
	rem := len(st.Media.QueueForLanePeek("s1:main").Items)
	uiMu.Unlock()
	if draft != "第三条" || rem != 1 {
		t.Fatalf("expected edit to pop q-2 into draft: draft=%q rem=%d", draft, rem)
	}

	// 正常完成 -> 自动出队发出第二条。
	uiMu.Lock()
	w.drainLaneQueue("s1", "main", true, "")
	uiMu.Unlock()
	waitWiring(t, uiMu, "queued item sent", func() bool {
		return len(fb.recorded()) == 1 && !st.MainSending.Peek()["s1"]
	})
	if fb.recorded()[0].Message != "第二条" {
		t.Fatalf("expected queued message sent, got %q", fb.recorded()[0].Message)
	}

	// 出错 -> 暂停队列绝不自动发出。
	uiMu.Lock()
	w.enqueuePrompt("s1:main", "第四条", "", nil)
	w.drainLaneQueue("s1", "main", false, "模拟失败")
	q := st.Media.QueueForLanePeek("s1:main")
	uiMu.Unlock()
	if !q.Paused || len(q.Items) != 1 || len(fb.recorded()) != 1 {
		t.Fatalf("expected paused queue without dispatch: q=%+v sent=%d", q, len(fb.recorded()))
	}

	// 手动继续发送 -> 发出第四条。
	uiMu.Lock()
	w.resumeLaneQueue("s1:main")
	uiMu.Unlock()
	waitWiring(t, uiMu, "resumed item sent", func() bool {
		return len(fb.recorded()) == 2 && !st.MainSending.Peek()["s1"]
	})
}

func TestWireComposerMediaClipboardPasteDedupFileDropAndMarkdownLinks(t *testing.T) {
	repo := t.TempDir()
	docPath := filepath.Join(repo, "README.md")
	if err := os.WriteFile(docPath, []byte("# hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pngHeader := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d}
	fb := &composerMediaFakeBackend{wireFakeBackend: newWireFakeBackend()}
	w, st, uiMu := newComposerMediaWiring(t, fb)
	defer w.close()

	now := time.Unix(2000, 0)
	w.pasteDedup = controller.NewPasteDeduplicator(400*time.Millisecond, func() time.Time { return now })
	w.readClipboardImageFn = func() []byte { return pngHeader }

	uiMu.Lock()
	st.SelectedRepo.Set(repo)
	st.ActiveSession.Set(&app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: repo}})
	st.ActiveLane.Set("main")
	w.setTargetSession("s1")

	if w.handleClipboardPaste("s1:main", "plain text") {
		t.Fatal("text paste must not be intercepted")
	}
	if !w.handleClipboardPaste("s1:main", "") {
		t.Fatal("image paste should be intercepted")
	}
	// 窗口内重复粘贴应被去重。
	now = now.Add(100 * time.Millisecond)
	if !w.handleClipboardPaste("s1:main", "") {
		t.Fatal("deduped image paste should still consume paste event")
	}
	if got := len(st.Media.AttachmentsForLanePeek("s1:main")); got != 1 {
		t.Fatalf("expected 1 image attachment after dedup, got %d", got)
	}

	// 拖入文件应追加到当前泳道。
	w.handleWindowFileDrop([]string{docPath})
	if got := len(st.Media.AttachmentsForLanePeek("s1:main")); got != 2 {
		t.Fatalf("expected 2 attachments after drop, got %d", got)
	}

	// 发送时附件透传至 SendSessionMessageRequest 且清空输入框附件。
	w.sendMainAsync("s1", "请看附件", "")
	uiMu.Unlock()
	waitWiring(t, uiMu, "send with attachments", func() bool {
		return len(fb.recorded()) == 1 && !st.MainSending.Peek()["s1"]
	})
	if got := len(fb.recorded()[0].Attachments); got != 2 {
		t.Fatalf("expected 2 forwarded attachments, got %d", got)
	}
	uiMu.Lock()
	remAtts := len(st.Media.AttachmentsForLanePeek("s1:main"))
	uiMu.Unlock()
	if remAtts != 0 {
		t.Fatalf("expected lane attachments cleared after send, got %d", remAtts)
	}

	// Markdown 行内代码路径解析与点击跳转右侧检查器。
	dest, ok := st.MDOptions.CodeLink("README.md:12")
	if !ok || dest == "" {
		t.Fatalf("expected CodeLink to resolve README.md:12, got dest=%q ok=%v", dest, ok)
	}
	if _, ok := st.MDOptions.CodeLink("nonexistent.go:3"); ok {
		t.Fatal("missing file must not turn into CodeLink")
	}
	if !st.MDOptions.OnLink(dest) {
		t.Fatal("expected OnLink to handle dfsfile:// link")
	}
	uiMu.Lock()
	activeTab := st.Inspector.ActiveTab.Peek()
	inspCollapsed := st.Inspector.Collapsed.Peek()
	uiMu.Unlock()
	if activeTab != 2 || inspCollapsed {
		t.Fatalf("expected inspector opened on Files tab (2), got tab=%d collapsed=%v", activeTab, inspCollapsed)
	}
}

func TestWireComposerMediaNotificationBaselineFocusSettleAndTaskbar(t *testing.T) {
	fb := &composerMediaFakeBackend{wireFakeBackend: newWireFakeBackend()}
	w, st, uiMu := newComposerMediaWiring(t, fb)
	defer w.close()

	nf := newFakeNotifier()
	w.notifier = nf

	uiMu.Lock()
	w.setTargetSession("s1")
	st.ActiveSession.Set(&app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "repo"}})
	st.ActiveLane.Set("main")
	// 首次加载基线 -> 不弹通知。
	w.applyPermissionsUpdate("s1", []workflow.PermissionPrompt{{RequestID: "old-1", Title: "ls"}})
	uiMu.Unlock()
	if len(nf.shown) != 0 {
		t.Fatalf("baseline permission must not notify, got %+v", nf.shown)
	}

	// 窗口聚焦在同一会话主河道 -> 抑制通知。
	nf.focused = true
	uiMu.Lock()
	w.applyPermissionsUpdate("s1", []workflow.PermissionPrompt{{RequestID: "old-1"}, {RequestID: "focused-2", Title: "git diff"}})
	uiMu.Unlock()
	if len(nf.shown) != 0 {
		t.Fatalf("focused lane must suppress notification, got %+v", nf.shown)
	}

	// 窗口失焦 -> 弹出通知并触发任务栏暂停/闪烁。
	nf.focused = false
	uiMu.Lock()
	w.applyPermissionsUpdate("s1", []workflow.PermissionPrompt{{RequestID: "bg-3", Title: "rm temp"}})
	uiMu.Unlock()
	if len(nf.shown) != 1 || nf.shown[0].ID != "perm:s1:bg-3" {
		t.Fatalf("expected unfocused permission notification, got %+v", nf.shown)
	}
	if nf.taskbarStat != "paused" || !nf.taskbarFlsh {
		t.Fatalf("expected taskbar paused+flash, got state=%q flash=%v", nf.taskbarStat, nf.taskbarFlsh)
	}

	// 点击通知 -> 唤醒窗口；审批处理完 -> 自动撤回。
	nf.clickByID["perm:s1:bg-3"]()
	if nf.focusCalls != 1 {
		t.Fatalf("expected FocusWindow called once, got %d", nf.focusCalls)
	}
	uiMu.Lock()
	w.applyPermissionsUpdate("s1", nil)
	uiMu.Unlock()
	if len(nf.dismissed) != 1 || nf.dismissed[0] != "perm:s1:bg-3" {
		t.Fatalf("expected settled notification dismissed, got %+v", nf.dismissed)
	}
}
