package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

type wireProjectFake struct {
	*wireFakeBackend
	mu           sync.Mutex
	projects     []app.ProjectGroup
	archived     []app.ProjectGroup
	extItems     map[string][]app.ExternalSessionItem
	removeErr    error
	attachReqs   []app.AttachRemoteACPSessionRequest
	settings     app.WorkbenchSettings
	externalReqs []string
}

func (f *wireProjectFake) ListProjects(context.Context, string) (app.ListProjectsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return app.ListProjectsResult{
		Projects:         append([]app.ProjectGroup(nil), f.projects...),
		ArchivedProjects: append([]app.ProjectGroup(nil), f.archived...),
		Settings:         f.settings,
	}, nil
}

func (f *wireProjectFake) RemoveProject(repo string) (app.WorkbenchSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.removeErr != nil {
		return app.WorkbenchSettings{}, f.removeErr
	}
	remain := make([]app.ProjectGroup, 0, len(f.projects))
	for _, g := range f.projects {
		if strings.EqualFold(g.Repo, repo) {
			cp := g
			cp.Registered = false
			f.archived = append(f.archived, cp)
			continue
		}
		remain = append(remain, g)
	}
	f.projects = remain
	return app.WorkbenchSettings{}, nil
}

func (f *wireProjectFake) ListSessions(string) (app.ListSessionsResult, error) {
	return app.ListSessionsResult{}, nil
}

func (f *wireProjectFake) ListExternalSessions(_ context.Context, req app.ListExternalSessionsRequest) (app.ListExternalSessionsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.externalReqs = append(f.externalReqs, req.Repo)
	return app.ListExternalSessionsResult{
		Repo:     req.Repo,
		Sessions: append([]app.ExternalSessionItem(nil), f.extItems[req.Repo]...),
	}, nil
}

func (f *wireProjectFake) AttachRemoteACPSession(_ context.Context, req app.AttachRemoteACPSessionRequest) (app.SessionView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attachReqs = append(f.attachReqs, req)
	return app.SessionView{
		Session: app.SessionRecord{
			ID:        "local-" + req.RemoteSessionID,
			Repo:      req.Repo,
			RepoName:  "alpha",
			Title:     req.Title,
			ProfileID: req.ProfileID,
		},
	}, nil
}

func (f *wireProjectFake) InspectSession(id string) (app.SessionView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.HasPrefix(id, "local-") {
		return app.SessionView{
			Session: app.SessionRecord{ID: id, Repo: "D:/repo/alpha", RepoName: "alpha", Title: "外部接力会话", ProfileID: "codex-acp"},
		}, nil
	}
	return app.SessionView{Session: app.SessionRecord{ID: id, Repo: "D:/repo/alpha", RepoName: "alpha", Title: "本地会话", ProfileID: "claude-code"}}, nil
}

func (f *wireProjectFake) GetSettings() (app.WorkbenchSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings, nil
}

func (f *wireProjectFake) UpdateSettings(req app.UpdateSettingsRequest) (app.WorkbenchSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.SidebarExternalSessions != nil {
		f.settings.SidebarExternalSessions = *req.SidebarExternalSessions
	}
	return f.settings, nil
}

func newWireProjectHarness(t *testing.T, fb *wireProjectFake) (*views.UIState, *runtimeWiring, func(func() bool)) {
	t.Helper()
	st := views.NewUIState()
	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) {
		qMu.Lock()
		queue = append(queue, fn)
		qMu.Unlock()
	}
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
	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(nil))
	t.Cleanup(w.close)
	waitUI := func(cond func() bool) {
		t.Helper()
		waitCond(t, func() bool {
			drain()
			return cond()
		})
	}
	return st, w, waitUI
}

func TestWireRemoveProjectArchivesAndClearsSelection(t *testing.T) {
	fb := &wireProjectFake{
		wireFakeBackend: newWireFakeBackend(),
		projects:        []app.ProjectGroup{{Repo: "D:/repo/alpha", RepoName: "alpha", Registered: true}},
		extItems: map[string][]app.ExternalSessionItem{
			"D:/repo/alpha": {{SourceLabel: "Codex", ProfileID: "codex-acp", RemoteSessionID: "ext-1", Title: "外部任务"}},
		},
	}
	st, w, waitUI := newWireProjectHarness(t, fb)
	st.Admin.SyncSettings(app.WorkbenchSettings{SidebarExternalSessions: true})
	_, _ = w.ctrl.RefreshProjects("")
	waitUI(func() bool {
		return len(st.Projects.Peek()) == 1 && len(st.SidebarExternalSessions.Peek()["D:/repo/alpha"]) == 1
	})

	acts := w.actions()
	acts.OnSelectProject("D:/repo/alpha")
	waitUI(func() bool {
		return strings.EqualFold(st.SelectedRepo.Peek(), "D:/repo/alpha") && len(st.Nav.ExternalSessions.Peek()) == 1
	})
	st.ActiveSession.Set(&app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "D:/repo/alpha", Title: "本地会话"}})

	acts.OnRemoveProject("D:/repo/alpha")
	waitUI(func() bool {
		return len(st.Projects.Peek()) == 0 && len(st.ArchivedProjects.Peek()) == 1 &&
			st.StatusNotice.Peek() == "已移出项目，历史会话已移入归档区"
	})
	if st.SelectedRepo.Peek() != "" {
		t.Fatalf("expected SelectedRepo cleared, got %q", st.SelectedRepo.Peek())
	}
	if st.ActiveSession.Peek() != nil {
		t.Fatalf("expected ActiveSession cleared after removing its repo")
	}
	if st.Nav.ExternalSessions.Peek() != nil && len(st.Nav.ExternalSessions.Peek()) != 0 {
		t.Fatalf("expected Nav.ExternalSessions cleared, got %+v", st.Nav.ExternalSessions.Peek())
	}
	if _, ok := st.SidebarExternalSessions.Peek()["D:/repo/alpha"]; ok {
		t.Fatalf("expected sidebar external cache dropped for removed repo")
	}
	if got := st.ArchivedProjects.Peek()[0]; got.Repo != "D:/repo/alpha" || got.RepoName != "alpha" {
		t.Fatalf("unexpected archived group %+v", got)
	}
}

func TestWireRemoveProjectFailureSurfacesNotice(t *testing.T) {
	fb := &wireProjectFake{
		wireFakeBackend: newWireFakeBackend(),
		projects:        []app.ProjectGroup{{Repo: "D:/repo/alpha", RepoName: "alpha", Registered: true}},
		removeErr:       errors.New("boom"),
	}
	st, w, waitUI := newWireProjectHarness(t, fb)
	_, _ = w.ctrl.RefreshProjects("")
	waitUI(func() bool { return len(st.Projects.Peek()) == 1 })

	w.actions().OnRemoveProject("D:/repo/alpha")
	waitUI(func() bool { return strings.Contains(st.StatusNotice.Peek(), "移出项目失败") })
	if len(st.Projects.Peek()) != 1 {
		t.Fatalf("failed removal must keep project list intact")
	}
}

func TestWireAddProjectScansSidebarExternalSessions(t *testing.T) {
	fb := &wireProjectFake{
		wireFakeBackend: newWireFakeBackend(),
		extItems: map[string][]app.ExternalSessionItem{
			"D:/repo/alpha": {{SourceLabel: "Codex", ProfileID: "codex-acp", RemoteSessionID: "ext-1", Title: "外部任务"}},
		},
	}
	st, w, waitUI := newWireProjectHarness(t, fb)
	st.Admin.SyncSettings(app.WorkbenchSettings{SidebarExternalSessions: true})

	w.addProjectByPathAsync("D:/repo/alpha")
	waitUI(func() bool {
		return strings.EqualFold(st.SelectedRepo.Peek(), "D:/repo/alpha") &&
			len(st.Nav.ExternalSessions.Peek()) == 1 &&
			len(st.SidebarExternalSessions.Peek()["D:/repo/alpha"]) == 1
	})
}

func TestWireAttachExternalSessionUsesExplicitRepo(t *testing.T) {
	fb := &wireProjectFake{wireFakeBackend: newWireFakeBackend()}
	st, w, waitUI := newWireProjectHarness(t, fb)
	if st.SelectedRepo.Peek() != "" {
		t.Fatalf("expected empty initial SelectedRepo")
	}

	w.actions().OnAttachExternalSession("D:/repo/beta", "codex-acp", "ext-9", "侧栏接力")
	waitUI(func() bool {
		cur := st.ActiveSession.Peek()
		return cur != nil && cur.Session.ID == "local-ext-9"
	})
	if len(fb.attachReqs) != 1 || fb.attachReqs[0].Repo != "D:/repo/beta" ||
		fb.attachReqs[0].ProfileID != "codex-acp" || fb.attachReqs[0].RemoteSessionID != "ext-9" {
		t.Fatalf("unexpected attach request(s): %+v", fb.attachReqs)
	}
}

func TestWireSettingsSidebarExternalToggleScansAndClears(t *testing.T) {
	fb := &wireProjectFake{
		wireFakeBackend: newWireFakeBackend(),
		projects:        []app.ProjectGroup{{Repo: "D:/repo/alpha", RepoName: "alpha", Registered: true}},
		extItems: map[string][]app.ExternalSessionItem{
			"D:/repo/alpha": {{SourceLabel: "Codex", ProfileID: "codex-acp", RemoteSessionID: "ext-1", Title: "外部任务"}},
		},
	}
	st, w, waitUI := newWireProjectHarness(t, fb)
	_, _ = w.ctrl.RefreshProjects("")
	waitUI(func() bool { return len(st.Projects.Peek()) == 1 })
	if len(st.SidebarExternalSessions.Peek()) != 0 {
		t.Fatalf("sidebar external sessions must stay empty while setting is off")
	}

	acts := w.actions()
	st.Admin.SettingsOpen.Set(true)
	on := true
	acts.OnSaveSettings(app.UpdateSettingsRequest{SidebarExternalSessions: &on})
	waitUI(func() bool {
		return st.Admin.SettingsSidebarExternal.Peek() && len(st.SidebarExternalSessions.Peek()["D:/repo/alpha"]) == 1
	})

	st.Admin.SettingsOpen.Set(true)
	off := false
	acts.OnSaveSettings(app.UpdateSettingsRequest{SidebarExternalSessions: &off})
	waitUI(func() bool {
		return !st.Admin.SettingsSidebarExternal.Peek() && len(st.SidebarExternalSessions.Peek()) == 0
	})
}
