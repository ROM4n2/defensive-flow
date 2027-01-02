package main

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

type navRuntime struct {
	nav       *controller.NavHistory
	navReplay atomic.Bool
}

func (w *runtimeWiring) navigationActions() views.NavigationActions {
	return views.NavigationActions{
		OnNavBack: func() {
			if w.navRT.nav == nil {
				return
			}
			ent, ok := w.navRT.nav.Back()
			w.syncNavButtons()
			if ok {
				w.navigateToEntry(ent)
			}
		},
		OnNavForward: func() {
			if w.navRT.nav == nil {
				return
			}
			ent, ok := w.navRT.nav.Forward()
			w.syncNavButtons()
			if ok {
				w.navigateToEntry(ent)
			}
		},
		OnCycleSession: func(delta int) {
			w.cycleSession(delta)
		},
		OnTogglePinSession: func(sessionID string, pinned bool) {
			w.updateSessionMetaAsync(app.UpdateSessionMetaRequest{SessionID: sessionID, Pinned: &pinned})
		},
		OnToggleArchiveSession: func(sessionID string, archived bool) {
			w.toggleArchiveSession(sessionID, archived)
		},
		OnJumpNextAttention: func() {
			w.jumpNextAttention()
		},
		OnRenameSession: func(sessionID, title string) {
			w.updateSessionMetaAsync(app.UpdateSessionMetaRequest{SessionID: sessionID, Title: &title})
		},
		OnDropProjectDirs: func(paths []string) {
			w.handleDroppedProjectDirs(paths)
		},
		OnExportSessionMarkdown: func(sessionID, laneID, format string, saveToFile bool) {
			w.exportSessionMarkdownAsync(sessionID, laneID, format, saveToFile)
		},
		OnOpenSessionSearch: func() {
			w.openSessionSearch()
		},
		OnSearchSessions: func(query string, repoOnly bool) {
			w.searchSessionsAsync(query, repoOnly)
		},
		OnJumpSearchHit: func(hit app.SessionSearchHit) {
			w.jumpToSearchHit(hit)
		},
		OnForkSession: func(sessionID, upToMessageID string) {
			w.forkSessionAsync(sessionID, upToMessageID)
		},
		OnOpenACPSessions: func() {
			w.openACPSessionsAsync()
		},
		OnRefreshACPSessions: func() {
			w.refreshACPSessionsAsync()
		},
		OnAttachACPSession: func(remoteSessionID, title string) {
			w.attachACPSessionAsync(remoteSessionID, title)
		},
		OnRefreshExternalSessions: func(repo string) {
			target := strings.TrimSpace(repo)
			if target == "" {
				target = w.st.SelectedRepo.Peek()
			}
			w.loadExternalSessionsAsync(target, w.projectSeq.Load())
		},
		OnAttachExternalSession: func(repo, profileID, remoteSessionID, title string) {
			w.attachExternalSessionAsync(repo, profileID, remoteSessionID, title)
		},
	}
}

func (w *runtimeWiring) toggleArchiveSession(sessionID string, archived bool) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	w.updateSessionMetaAsync(app.UpdateSessionMetaRequest{SessionID: sessionID, Archived: &archived})
	if !archived {
		w.st.StatusNotice.Set("已恢复对话至项目列表")
		return
	}
	if cur := w.st.ActiveSession.Peek(); cur != nil && cur.Session.ID == sessionID {
		repo := cur.Session.Repo
		if _, cleared := w.clearTargetIfMatch(sessionID); cleared {
			w.st.ActiveSession.Set(nil)
			w.st.SelectedRepo.Set(repo)
			w.resetPerSessionUI("main")
		}
	}
	w.st.StatusNotice.Set("已归档对话（可在左侧已归档区随时恢复）")
}

func (w *runtimeWiring) jumpNextAttention() {
	active := w.st.ActiveSession.Peek()
	activeID := ""
	if active != nil {
		activeID = active.Session.ID
	}
	items := controller.CollectAttentionItems(
		w.st.Sessions.Peek(),
		active,
		w.st.Snapshot.Peek(),
		w.st.Controls.PendingPermsBySession.Peek(),
		w.st.ChatFlow.BackgroundAttention.Peek(),
	)
	if len(items) == 0 {
		w.st.StatusNotice.Set("当前没有待处理对话")
		return
	}
	chosen := items[0]
	for _, it := range items {
		if it.SessionID != activeID {
			chosen = it
			break
		}
	}
	if fn := w.actions().OnSelectSession; fn != nil {
		fn(chosen.SessionID)
	}
}

func (w *runtimeWiring) syncNavButtons() {
	if w.st.Nav == nil || w.navRT.nav == nil {
		return
	}
	w.st.Nav.CanNavBack.Set(w.navRT.nav.CanBack())
	w.st.Nav.CanNavForward.Set(w.navRT.nav.CanForward())
}

func (w *runtimeWiring) recordNavVisit(sessionID, laneID string) {
	if w.navRT.nav == nil || w.navRT.navReplay.Load() || strings.TrimSpace(sessionID) == "" {
		return
	}
	w.navRT.nav.Visit(sessionID, laneID)
	w.syncNavButtons()
}

func (w *runtimeWiring) pruneNavSession(sessionID string) {
	if w.navRT.nav == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	w.navRT.nav.PruneSession(sessionID)
	w.syncNavButtons()
}

func (w *runtimeWiring) navigateToEntry(ent controller.NavEntry) {
	if ent.SessionID == "" {
		return
	}
	lane := ent.LaneID
	if lane == "" {
		lane = "main"
	}
	cur := w.st.ActiveSession.Peek()
	if cur != nil && cur.Session.ID == ent.SessionID {
		w.st.SwitchLane(lane)
		w.warmControlsAsync(ent.SessionID, lane, "")
		return
	}
	w.navRT.navReplay.Store(true)
	seq := w.beginSelect(ent.SessionID)
	w.resetPerSessionUI(lane)
	w.runAsync(func() {
		defer w.navRT.navReplay.Store(false)
		v, err := w.ctrl.InspectSession(ent.SessionID)
		if err != nil || !w.isCurrentSeq(seq) {
			return
		}
		cp := v
		w.post(func() {
			if !w.isCurrentSeq(seq) {
				return
			}
			if !strings.EqualFold(w.st.SelectedRepo.Peek(), cp.Session.Repo) || !strings.EqualFold(w.st.Inspector.FilesRepo.Peek(), cp.Session.Repo) {
				w.projectSeq.Add(1)
				w.st.ProjectInfo.Set(nil)
				w.resetInspectorForRepo(cp.Session.Repo)
			}
			w.st.SelectedRepo.Set(cp.Session.Repo)
			w.st.SelectedProfile.Set(cp.Session.ProfileID)
			w.switchSessionDraft(cp.Session.ID)
			w.st.ActiveSession.Set(&cp)
			w.st.SwitchLane(lane)
			w.loadGraphAsync(cp.Session.Repo)
			w.loadWTDiffAsync(cp.Session.Repo)
			w.loadDFSStatusAsync(cp.Session.Repo)
		})
		if w.isCurrentSeq(seq) {
			_, _ = w.ctrl.LoadSessionSnapshot(ent.SessionID)
			w.warmControlsAsync(ent.SessionID, lane, "")
		}
	})
}

func (w *runtimeWiring) cycleSession(delta int) {
	if w.navRT.nav == nil {
		return
	}
	sessions := w.st.Sessions.Peek()
	ids := make([]string, 0, len(sessions))
	for _, s := range sessions {
		ids = append(ids, s.ID)
	}
	curID := ""
	if cur := w.st.ActiveSession.Peek(); cur != nil {
		curID = cur.Session.ID
	}
	nextID, ok := w.navRT.nav.CycleSession(ids, curID, delta)
	if !ok || nextID == "" {
		return
	}
	if fn := w.actions().OnSelectSession; fn != nil {
		fn(nextID)
	}
}

func (w *runtimeWiring) updateSessionMetaAsync(req app.UpdateSessionMetaRequest) {
	if w.ctrl == nil || req.SessionID == "" {
		return
	}
	w.runAsync(func() {
		_, _ = w.ctrl.UpdateSessionMeta(req)
	})
}

func (w *runtimeWiring) addProjectByPathAsync(repoPath string) {
	w.runAsync(func() {
		info, err := w.ctrl.AddProject(repoPath)
		if err != nil {
			msg := "添加项目失败：" + views.RedactSensitiveText(err.Error())
			w.post(func() { w.st.StatusNotice.Set(msg) })
			return
		}
		if info.Repo == "" {
			return
		}
		seq := w.beginSelect("")
		pSeq := w.projectSeq.Add(1)
		cp := info
		w.post(func() {
			if !w.isCurrentSeq(seq) || w.projectSeq.Load() != pSeq {
				return
			}
			if !strings.EqualFold(w.st.SelectedRepo.Peek(), cp.Repo) || !strings.EqualFold(w.st.Inspector.FilesRepo.Peek(), cp.Repo) {
				w.resetInspectorForRepo(cp.Repo)
			}
			w.st.SelectedRepo.Set(cp.Repo)
			w.st.ProjectInfo.Set(&cp)
			w.switchSessionDraft("")
			w.st.ActiveSession.Set(nil)
			w.resetPerSessionUI("main")
			w.loadGraphAsync(cp.Repo)
			w.loadWTDiffAsync(cp.Repo)
			w.loadDFSStatusAsync(cp.Repo)
			if w.st.Nav != nil {
				w.st.Nav.ExternalSessions.Set(nil)
			}
			w.loadExternalSessionsAsync(cp.Repo, pSeq)
		})
	})
}

func (w *runtimeWiring) handleDroppedProjectDirs(paths []string) {
	var dirs []string
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			dirs = append(dirs, p)
		}
	}
	if len(dirs) == 0 {
		w.st.StatusNotice.Set("拖入侧栏的条目不是文件夹，请拖入 Git 项目目录")
		return
	}
	if len(dirs) > 1 {
		w.st.StatusNotice.Set(fmt.Sprintf("已选择首个文件夹添加（共拖入 %d 个）", len(dirs)))
	}
	w.addProjectByPathAsync(dirs[0])
}
