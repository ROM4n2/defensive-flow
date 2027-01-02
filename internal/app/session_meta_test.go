package app

import (
	"strings"
	"testing"
	"time"
)

func TestUpdateSessionMetaAndPinnedSort(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(nil)
	svc, _ := newSessionTestService(t, rt)

	s1, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	s2, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}

	blank := "   "
	if _, err := svc.UpdateSessionMeta(UpdateSessionMetaRequest{SessionID: s1.Session.ID, Title: &blank}); err == nil {
		t.Fatal("expected error for blank title")
	}
	tooLong := strings.Repeat("a", maxSessionTitleRunes+1)
	if _, err := svc.UpdateSessionMeta(UpdateSessionMetaRequest{SessionID: s1.Session.ID, Title: &tooLong}); err == nil {
		t.Fatal("expected error for overly long title")
	}

	title := "核心重构主线"
	pinned := true
	updated, err := svc.UpdateSessionMeta(UpdateSessionMetaRequest{SessionID: s1.Session.ID, Title: &title, Pinned: &pinned})
	if err != nil {
		t.Fatalf("UpdateSessionMeta: %v", err)
	}
	if updated.Session.Title != title || !updated.Session.Pinned {
		t.Fatalf("unexpected updated session: %+v", updated.Session)
	}

	list, err := svc.ListSessions(repo)
	if err != nil || len(list.Sessions) < 2 {
		t.Fatalf("ListSessions failed: len=%d err=%v", len(list.Sessions), err)
	}
	if list.Sessions[0].ID != s1.Session.ID || !list.Sessions[0].Pinned {
		t.Fatalf("expected pinned session %s sorted first, got %+v", s1.Session.ID, list.Sessions)
	}

	// 新会话即使更新更晚，置顶会话仍排第一。
	laterTitle := "晚更新但未置顶"
	if _, err := svc.UpdateSessionMeta(UpdateSessionMetaRequest{SessionID: s2.Session.ID, Title: &laterTitle}); err != nil {
		t.Fatal(err)
	}
	list2, err := svc.ListSessions(repo)
	if err != nil || list2.Sessions[0].ID != s1.Session.ID {
		t.Fatalf("pinned session must stay first: %+v err=%v", list2.Sessions, err)
	}

	// 归档置顶会话会自动取消置顶并持久化 Archived=true；取消归档可恢复可见。
	archived := true
	archRes, err := svc.UpdateSessionMeta(UpdateSessionMetaRequest{SessionID: s1.Session.ID, Archived: &archived})
	if err != nil {
		t.Fatalf("archive session: %v", err)
	}
	if !archRes.Session.Archived || archRes.Session.Pinned {
		t.Fatalf("expected archived=true and pinned=false, got %+v", archRes.Session)
	}
	listArch, err := svc.ListSessions(repo)
	if err != nil {
		t.Fatal(err)
	}
	foundArchived := false
	for _, s := range listArch.Sessions {
		if s.ID == s1.Session.ID {
			foundArchived = s.Archived && !s.Pinned
		}
	}
	if !foundArchived {
		t.Fatalf("expected archived session metadata in ListSessions, got %+v", listArch.Sessions)
	}
	archived = false
	restored, err := svc.UpdateSessionMeta(UpdateSessionMetaRequest{SessionID: s1.Session.ID, Archived: &archived})
	if err != nil || restored.Session.Archived {
		t.Fatalf("unarchive failed: err=%v rec=%+v", err, restored.Session)
	}
}
