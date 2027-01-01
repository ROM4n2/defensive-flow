package main

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) forkSessionAsync(sessionID, upToMessageID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || w.ctrl == nil {
		return
	}
	w.runAsync(func() {
		res, err := w.ctrl.ForkSession(app.ForkSessionRequest{
			SessionID:     sid,
			UpToMessageID: strings.TrimSpace(upToMessageID),
		})
		if err != nil {
			return
		}
		if fn := w.actions().OnSelectSession; fn != nil {
			w.post(func() { fn(res.View.Session.ID) })
		}
	})
}

func (w *runtimeWiring) openACPSessionsAsync() {
	nav := w.st.Nav
	if nav == nil || w.ctrl == nil {
		return
	}
	repo := w.activeRepo()
	if repo == "" {
		w.st.StatusNotice.Set("请先选择项目仓库后再挂载 ACP 会话")
		return
	}
	nav.ACPSessionsOpen.Set(true)
	nav.ACPSessionsError.Set("")
	nav.ACPSessionsNote.Set("")
	nav.ACPSessionsManualID.Set("")
	w.refreshACPSessionsAsync()
}

func (w *runtimeWiring) refreshACPSessionsAsync() {
	nav := w.st.Nav
	if nav == nil || w.ctrl == nil {
		return
	}
	repo := w.activeRepo()
	if repo == "" {
		return
	}
	profileID := strings.TrimSpace(w.st.SelectedProfile.Peek())
	nav.ACPSessionsBusy.Set(true)
	nav.ACPSessionsError.Set("")
	nav.ACPSessionsNote.Set("")
	nav.ACPSessionsProfileID.Set(profileID)
	w.runAsync(func() {
		res, err := w.ctrl.ListRemoteACPSessions(context.Background(), app.ListRemoteACPSessionsRequest{
			Repo:      repo,
			ProfileID: profileID,
		})
		w.post(func() {
			nav.ACPSessionsBusy.Set(false)
			if err != nil {
				nav.ACPSessionsError.Set(err.Error())
				return
			}
			nav.ACPSessionsProfileID.Set(res.ProfileID)
			nav.ACPSessionsSupported.Set(res.Supported)
			nav.ACPSessionsList.Set(res.Sessions)
			nav.ACPSessionsNote.Set(res.Note)
		})
	})
}

func (w *runtimeWiring) attachACPSessionAsync(remoteSessionID, title string) {
	if w.ctrl == nil {
		return
	}
	repo := w.activeRepo()
	if repo == "" {
		w.st.StatusNotice.Set("请先选择项目仓库后再挂载 ACP 会话")
		return
	}
	profileID := strings.TrimSpace(w.st.SelectedProfile.Peek())
	w.runAsync(func() {
		v, err := w.ctrl.AttachRemoteACPSession(app.AttachRemoteACPSessionRequest{
			Repo:            repo,
			ProfileID:       profileID,
			RemoteSessionID: strings.TrimSpace(remoteSessionID),
			Title:           strings.TrimSpace(title),
		})
		if err != nil {
			return
		}
		if fn := w.actions().OnSelectSession; fn != nil {
			w.post(func() { fn(v.Session.ID) })
		}
	})
}

func (w *runtimeWiring) loadExternalSessionsAsync(repo string, pSeq uint64) {
	nav := w.st.Nav
	if nav == nil || w.ctrl == nil || strings.TrimSpace(repo) == "" {
		return
	}
	if strings.EqualFold(w.st.SelectedRepo.Peek(), repo) {
		nav.ExternalSessionsLoading.Set(true)
	}
	w.runAsync(func() {
		res, err := w.ctrl.ListExternalSessions(context.Background(), app.ListExternalSessionsRequest{
			Repo: repo,
		})
		w.post(func() {
			w.storeSidebarExternalSessions(repo, res.Sessions, err)
			if !strings.EqualFold(w.st.SelectedRepo.Peek(), repo) {
				// 已切换到其它项目：由新项目的扫描负责复位加载态与列表，避免旧结果覆盖。
				return
			}
			nav.ExternalSessionsLoading.Set(false)
			if w.projectSeq.Load() != pSeq {
				return
			}
			if err != nil {
				nav.ExternalSessions.Set(nil)
				return
			}
			nav.ExternalSessions.Set(res.Sessions)
		})
	})
}

func (w *runtimeWiring) attachExternalSessionAsync(repo, profileID, remoteSessionID, title string) {
	if w.ctrl == nil {
		return
	}
	targetRepo := strings.TrimSpace(repo)
	if targetRepo == "" {
		targetRepo = w.activeRepo()
	}
	if targetRepo == "" {
		w.st.StatusNotice.Set("请先选择项目仓库后再接力外部会话")
		return
	}
	prof := strings.TrimSpace(profileID)
	if prof == "" {
		prof = strings.TrimSpace(w.st.SelectedProfile.Peek())
	}
	w.runAsync(func() {
		v, err := w.ctrl.AttachRemoteACPSession(app.AttachRemoteACPSessionRequest{
			Repo:            targetRepo,
			ProfileID:       prof,
			RemoteSessionID: strings.TrimSpace(remoteSessionID),
			Title:           strings.TrimSpace(title),
		})
		if err != nil {
			return
		}
		if fn := w.actions().OnSelectSession; fn != nil {
			w.post(func() { fn(v.Session.ID) })
		}
	})
}
