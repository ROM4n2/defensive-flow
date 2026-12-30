package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

const focusRefreshCooldown = 2 * time.Second

func (w *runtimeWiring) waveBActions() views.WaveBActions {
	return views.WaveBActions{
		OnStageFile: func(path string) {
			w.runWorkingTreeGitOp("暂存 "+path, func(repo string) (app.WorkingTreeDiffResult, error) {
				return w.ctrl.StageWorkingTreeFile(app.WorkingTreeFileActionRequest{Repo: repo, Path: path})
			})
		},
		OnUnstageFile: func(path string) {
			w.runWorkingTreeGitOp("取消暂存 "+path, func(repo string) (app.WorkingTreeDiffResult, error) {
				return w.ctrl.UnstageWorkingTreeFile(app.WorkingTreeFileActionRequest{Repo: repo, Path: path})
			})
		},
		OnStageAll: func() {
			w.runWorkingTreeGitOp("全部暂存", func(repo string) (app.WorkingTreeDiffResult, error) {
				return w.ctrl.StageAllWorkingTree(repo)
			})
		},
		OnUnstageAll: func() {
			w.runWorkingTreeGitOp("全部取消暂存", func(repo string) (app.WorkingTreeDiffResult, error) {
				return w.ctrl.UnstageAllWorkingTree(repo)
			})
		},
		OnCommitStaged: func(msg string) {
			w.commitStagedAsync(msg)
		},
		OnTogglePinSession: func(sessionID string, pinned bool) {
			w.updateSessionMetaAsync(app.UpdateSessionMetaRequest{SessionID: sessionID, Pinned: &pinned})
		},
		OnRenameSession: func(sessionID, title string) {
			w.updateSessionMetaAsync(app.UpdateSessionMetaRequest{SessionID: sessionID, Title: &title})
		},
		OnStepInputHistory: func(laneKey string, isUp bool, text string, selStart, selEnd int) (string, bool) {
			if w.inputHistory == nil {
				return "", false
			}
			return w.inputHistory.Step(laneKey, isUp, text, selStart, selEnd)
		},
		OnStartInteractiveCommand: func(dir, rawCmd string) {
			w.startInteractiveCommandAsync(dir, rawCmd)
		},
	}
}

func (w *runtimeWiring) runWorkingTreeGitOp(_ string, fn func(repo string) (app.WorkingTreeDiffResult, error)) {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.WaveB.GitOpBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.WaveB.GitOpBusy.Set(false) })
		wt, err := fn(repo)
		if err != nil {
			return
		}
		cp := wt
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.Inspector.WTDiff.Set(&cp)
				w.st.Inspector.LastRefreshedAt.Set(w.stampRefreshed())
			}
		})
	})
}

func (w *runtimeWiring) commitStagedAsync(msg string) {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.WaveB.GitOpBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.WaveB.GitOpBusy.Set(false) })
		_, wt, err := w.ctrl.CommitStagedChanges(app.CommitWorkingTreeRequest{Repo: repo, Message: msg})
		if err != nil {
			return
		}
		cp := wt
		w.post(func() {
			w.st.WaveB.CommitMessage.Set("")
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.Inspector.WTDiff.Set(&cp)
				w.st.Inspector.LastRefreshedAt.Set(w.stampRefreshed())
			}
		})
		w.loadGraphAsync(repo)
	})
}

func (w *runtimeWiring) updateSessionMetaAsync(req app.UpdateSessionMetaRequest) {
	if w.ctrl == nil || req.SessionID == "" {
		return
	}
	w.runAsync(func() {
		_, _ = w.ctrl.UpdateSessionMeta(req)
	})
}

func (w *runtimeWiring) refreshActiveRepoOnFocus() {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	now := time.Now().UnixNano()
	prev := w.lastFocusRefreshNs.Load()
	if prev > 0 && time.Duration(now-prev) < focusRefreshCooldown {
		return
	}
	if !w.lastFocusRefreshNs.CompareAndSwap(prev, now) {
		return
	}
	w.loadWTDiffAsync(repo)
	w.loadGraphAsync(repo)
}

func (w *runtimeWiring) startInteractiveCommandAsync(dir, rawCmd string) {
	if w.ctrl == nil {
		return
	}
	argv, err := controller.SplitCommandArgs(rawCmd)
	if err != nil {
		w.post(func() {
			w.st.Terminal.Error.Set("受控命令解析失败：" + err.Error())
			w.st.Terminal.Collapsed.Set(false)
		})
		return
	}
	targetDir := strings.TrimSpace(dir)
	if targetDir == "" {
		targetDir = w.activeRepo()
	}
	if targetDir == "" {
		w.post(func() {
			w.st.Terminal.Error.Set("请先打开一个项目仓库后再启动受控终端")
			w.st.Terminal.Collapsed.Set(false)
		})
		return
	}
	w.post(func() {
		w.st.WaveB.TermRunBusy.Set(true)
		w.st.Terminal.Error.Set("")
		w.st.Terminal.Collapsed.Set(false)
	})
	w.runAsync(func() {
		defer w.post(func() { w.st.WaveB.TermRunBusy.Set(false) })
		title := argv[0]
		if len(argv) > 1 {
			title = fmt.Sprintf("%s %s", argv[0], argv[1])
		}
		snap, err := w.ctrl.StartInteractiveCommand(app.StartInteractiveCommandRequest{
			WorktreeDir: targetDir,
			TaskTitle:   title,
			Command:     argv,
		})
		if err != nil {
			w.post(func() {
				w.st.Terminal.Error.Set("启动受控终端失败：" + err.Error())
			})
			return
		}
		w.post(func() {
			w.attachInteractiveTerminalTab(snap.ID)
		})
	})
}
