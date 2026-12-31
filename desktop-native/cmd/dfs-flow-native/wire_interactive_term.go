package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// attachInteractiveTerminalTab 将后台托管的受控交互 ConPTY 终端以只读/可接管标签挂载至底部抽屉。
// 关闭此 UI 标签仅调用 viewer.Close() 解绑观察者，绝不杀死底层进程。
func (w *runtimeWiring) attachInteractiveTerminalTab(termID string) {
	if w.ctrl == nil || termID == "" {
		return
	}
	tabID := "interactive:" + termID
	w.termMu.Lock()
	for _, t := range w.st.Terminal.Tabs.Peek() {
		if t.ID == tabID {
			w.st.Terminal.ActiveTabID.Set(tabID)
			w.st.Terminal.Collapsed.Set(false)
			w.termMu.Unlock()
			return
		}
	}
	w.termMu.Unlock()

	conn, snap, err := w.ctrl.AttachInteractiveViewer(termID)
	if err != nil {
		w.post(func() {
			w.st.Terminal.Error.Set("挂载交互终端失败：" + err.Error())
			w.st.Terminal.Collapsed.Set(false)
		})
		return
	}
	factory := w.newConnTermPaneFn
	if factory == nil {
		factory = defaultNewConnTerminalPane
	}
	pane, err := factory(conn, func() {
		w.post(func() { w.toggleTerminalDrawer() })
	})
	if err != nil {
		if conn != nil {
			_ = conn.Close()
		}
		w.post(func() {
			w.st.Terminal.Error.Set("初始化交互终端视图失败：" + err.Error())
			w.st.Terminal.Collapsed.Set(false)
		})
		return
	}

	subCh, unsub, subErr := w.ctrl.SubscribeInteractiveTerminal(termID)
	label := snap.TaskTitle
	if label == "" {
		label = filepath.Base(snap.WorktreeDir)
	}
	if label == "" {
		label = termID
	}
	snapCopy := workflow.CloneInteractiveTerminalSnapshot(snap)

	w.termMu.Lock()
	tabs := slices.Clone(w.st.Terminal.Tabs.Peek())
	tabs = append(tabs, views.TerminalTab{
		ID:          tabID,
		Label:       label,
		Dir:         snap.WorktreeDir,
		Exited:      snap.Exited,
		ExitCode:    snap.ExitCode,
		Interactive: &snapCopy,
		Pane:        pane,
	})
	if w.termUnsubs == nil {
		w.termUnsubs = make(map[string]func())
	}
	var stopCh chan struct{}
	if subErr == nil && subCh != nil {
		stopCh = make(chan struct{})
		var stopOnce sync.Once
		origUnsub := unsub
		w.termUnsubs[tabID] = func() {
			stopOnce.Do(func() { close(stopCh) })
			if origUnsub != nil {
				origUnsub()
			}
		}
	} else if subErr == nil && unsub != nil {
		w.termUnsubs[tabID] = unsub
	}
	w.st.Terminal.Tabs.Set(tabs)
	w.st.Terminal.ActiveTabID.Set(tabID)
	w.st.Terminal.Error.Set("")
	w.st.Terminal.Collapsed.Set(false)
	w.termMu.Unlock()

	if stopCh != nil {
		w.runAsync(func() {
			for {
				select {
				case <-stopCh:
					return
				case upd, ok := <-subCh:
					if !ok {
						return
					}
					cp := workflow.CloneInteractiveTerminalSnapshot(upd)
					w.post(func() {
						w.updateTerminalTab(tabID, func(t *views.TerminalTab) {
							t.Interactive = &cp
							t.Exited = cp.Exited
							t.ExitCode = cp.ExitCode
						})
						w.notifyInteractiveAwaitingHuman(termID, cp)
					})
					if workflow.IsInteractiveTerminalFinal(cp.Phase) {
						return
					}
				}
			}
		})
	}
}

func (w *runtimeWiring) applyInteractiveSnapshot(termID string, snap workflow.InteractiveTerminalSnapshot) {
	tabID := "interactive:" + termID
	cp := workflow.CloneInteractiveTerminalSnapshot(snap)
	w.updateTerminalTab(tabID, func(t *views.TerminalTab) {
		t.Interactive = &cp
		t.Exited = cp.Exited
		t.ExitCode = cp.ExitCode
	})
}

func (w *runtimeWiring) takeOverInteractiveTerminal(termID string) {
	if w.ctrl == nil || termID == "" {
		return
	}
	w.runAsync(func() {
		snap, err := w.ctrl.TakeOverInteractiveTerminal(termID)
		if err != nil {
			w.post(func() { w.st.Terminal.Error.Set("接管键盘失败：" + err.Error()) })
			return
		}
		w.post(func() {
			w.st.Terminal.Error.Set("")
			w.applyInteractiveSnapshot(termID, snap)
		})
	})
}

func (w *runtimeWiring) handBackInteractiveTerminal(termID string) {
	if w.ctrl == nil || termID == "" {
		return
	}
	w.runAsync(func() {
		snap, err := w.ctrl.HandBackInteractiveTerminal(termID)
		if err != nil {
			w.post(func() { w.st.Terminal.Error.Set("交回控制权失败：" + err.Error()) })
			return
		}
		w.post(func() {
			w.st.Terminal.Error.Set("")
			w.applyInteractiveSnapshot(termID, snap)
		})
	})
}

func (w *runtimeWiring) cancelInteractiveTerminal(termID string) {
	if w.ctrl == nil || termID == "" {
		return
	}
	w.runAsync(func() {
		snap, err := w.ctrl.CancelInteractiveTerminal(termID)
		if err != nil {
			w.post(func() { w.st.Terminal.Error.Set("中止交互进程失败：" + err.Error()) })
			return
		}
		w.post(func() {
			w.applyInteractiveSnapshot(termID, snap)
		})
	})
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
		w.st.Terminal.TermRunBusy.Set(true)
		w.st.Terminal.Error.Set("")
		w.st.Terminal.Collapsed.Set(false)
	})
	w.runAsync(func() {
		defer w.post(func() { w.st.Terminal.TermRunBusy.Set(false) })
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
