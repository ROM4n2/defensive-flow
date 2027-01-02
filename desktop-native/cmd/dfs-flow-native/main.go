package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type selfTestReport struct {
	OK            bool     `json:"ok"`
	StateVersion  uint64   `json:"state_version"`
	Untracked     []string `json:"untracked"`
	OwnedWrites   []string `json:"owned_writes"`
	ElapsedMs     int64    `json:"elapsed_ms"`
	SelfTestError string   `json:"error,omitempty"`
}

func runSelfTest(sh *views.WorkbenchShell, started time.Time, out, errOut io.Writer) int {
	return runSelfTestWithPost(sh, nil, started, out, errOut)
}

func runSelfTestWithPost(sh *views.WorkbenchShell, wrap func(func()), started time.Time, out, errOut io.Writer) int {
	render := sh.Render
	if wrap != nil {
		render = func() { wrap(sh.Render) }
	}
	tt := ui.NewTester(render, 1280, 860)
	defer tt.Close()

	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)

	sh.State().SyncThemeMode(app.ThemeLight)
	tt.Frame()
	untracked := tt.Untracked()
	owned := tt.OwnedWrites()
	ok := len(untracked) == 0 && len(owned) == 0 &&
		tt.HasText("dfs-flow") && tt.HasText("运行中支流") &&
		tt.HasText("改动 Diff") && tt.HasText("L2 · 需主河道共议")
	if img := tt.Image(); img == nil || img.RGBAAt(8, 8).R < 180 {
		ok = false
	}

	// Wave M5 双主题自检：切换深色主题并复核零泄漏与深色像素渲染。
	if ok {
		sh.State().SyncThemeMode(app.ThemeDark)
		tt.Frame()
		uDark, wDark := tt.Untracked(), tt.OwnedWrites()
		if len(uDark) > 0 {
			untracked = uDark
		}
		if len(wDark) > 0 {
			owned = wDark
		}
		ok = ok && len(uDark) == 0 && len(wDark) == 0 &&
			tt.HasText("dfs-flow") && tt.HasText("运行中支流") &&
			tt.HasText("改动 Diff") && tt.HasText("L2 · 需主河道共议")
		if img := tt.Image(); img == nil || img.RGBAAt(8, 8).R > 80 {
			ok = false
		}
	}

	// Wave M3 自检：验证 AgentsView、SettingsModal、CommandPalette 与 SafeRender 零泄漏。
	if ok {
		sh.State().Admin.ActiveView.Set("agents")
		tt.Frame()
		ok = ok && tt.HasText("已就绪") && tt.HasText("已安装 · 首次使用验证")
		sh.State().Admin.ActiveView.Set("workbench")
		sh.State().Admin.SettingsOpen.Set(true)
		tt.Frame()
		ok = ok && tt.HasText("设置")
		sh.State().Admin.SettingsOpen.Set(false)
		sh.State().Admin.PaletteOpen.Set(true)
		tt.Frame()
		ok = ok && tt.HasText("命令面板")
		sh.State().Admin.PaletteOpen.Set(false)
		tt.Frame()
		uModal, wModal := tt.Untracked(), tt.OwnedWrites()
		if len(uModal) > 0 {
			untracked = uModal
		}
		if len(wModal) > 0 {
			owned = wModal
		}
		ok = ok && len(uModal) == 0 && len(wModal) == 0
	}
	if ok {
		panicCaught := false
		panicTT := ui.NewTester(func() {
			views.SafeRender(sh.State(), func(_, _ string) { panicCaught = true }, func() {
				panic("selftest-panic")
			})
		}, 640, 400)
		panicTT.Frame()
		ok = panicCaught && panicTT.HasText("界面遇到渲染异常") && len(panicTT.Untracked()) == 0 && len(panicTT.OwnedWrites()) == 0
		panicTT.Close()
	}
	rep := selfTestReport{
		OK:           ok,
		StateVersion: sh.State().Snapshot.Peek().StateVersion,
		Untracked:    untracked,
		OwnedWrites:  owned,
		ElapsedMs:    time.Since(started).Milliseconds(),
	}
	if !ok {
		rep.SelfTestError = "untracked signal reads, owned writes, or missing shell content"
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		fmt.Fprintf(errOut, "encode self-test report failed: %v\n", err)
		return 1
	}
	if !ok {
		return 1
	}
	return 0
}

func run(args []string, stdout, stderr io.Writer) int {
	started := time.Now()
	fs := flag.NewFlagSet("dfs-flow-native", flag.ContinueOnError)
	fs.SetOutput(stderr)
	selfTest := fs.Bool("self-test", false, "无窗口运行完整 WorkbenchShell 自检后退出")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	initWindowsAUMID(*selfTest)

	if *selfTest {
		tmpDir, err := os.MkdirTemp("", "dfs-flow-native-selftest-*")
		if err != nil {
			fmt.Fprintf(stderr, "create self-test dir failed: %v\n", err)
			return 1
		}
		defer os.RemoveAll(tmpDir)
		cfgDir := filepath.Join(tmpDir, "cfg")
		svc := app.NewServiceWithDeps(app.Dependencies{
			SessionsDir: tmpDir,
			IndexStore:  app.NewFileRunIndexStore(filepath.Join(cfgDir, "workbench-index.json")),
			AgentStore:  app.NewFileAgentConfigStore(filepath.Join(cfgDir, "agents.json")),
			DiagLog:     app.NewFileDiagLogStore(filepath.Join(cfgDir, "logs", "diag.log")),
		})
		st := views.NewUIState()
		if err := seedSelfTestState(st); err != nil {
			fmt.Fprintf(stderr, "seed self-test state failed: %v\n", err)
			return 1
		}
		w := newRuntimeWiring(st, &closeGuard{}, func(fn func()) {})
		w.initSideChatWiring(svc, nil)
		w.setTargetSession("sess-selftest")
		w.ctrl = controller.NewWorkbenchController(svc, w.callbacks(nil))
		defer w.close()
		sh := views.NewWorkbenchShell(st, w.actions())
		var postOnce sync.Once
		return runSelfTestWithPost(sh, func(fn func()) {
			postOnce.Do(func() {
				if ctx := ui.Current(); ctx != nil {
					w.setPost(ctx.Post)
				}
			})
			fn()
		}, started, stdout, stderr)
	}

	svc := app.NewService()
	st := views.NewUIState()
	var winRef atomic.Pointer[mygo.Window]
	guard := &closeGuard{}
	w := newRuntimeWiring(st, guard, nil)
	openExternal := func(safeURL string) {
		if ctx := ui.Current(); ctx != nil {
			ctx.OpenURL(safeURL)
		}
	}
	w.openExternalURLFn = openExternal
	w.initSideChatWiring(svc, openExternal)
	w.copyTextFn = mygo.Clipboard.WriteText
	w.readClipboardImageFn = mygo.Clipboard.ReadImage
	w.readClipboardFilesFn = mygo.Clipboard.ReadFiles
	w.pickAttachmentsFn = func(title string) ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   winRef.Load(),
			Title:    title,
			Multiple: true,
		})
	}

	pickDir := func(title string) (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    winRef.Load(),
			Title:     title,
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}
	w.pickDirFn = pickDir
	w.saveFileFn = func(title, defaultName string) (string, error) {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      winRef.Load(),
			Title:       title,
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: "Markdown 文档", Extensions: []string{"md"}}},
		})
	}
	w.ctrl = controller.NewWorkbenchController(svc, w.callbacks(pickDir, func(title string) (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: winRef.Load(),
			Title:  title,
			Filters: []mygo.FileFilter{
				{Name: "JSON 交接信封", Extensions: []string{"json"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}))
	w.loadStartupTheme()
	var startupLayout workflow.WindowLayoutConfig
	if ws, err := svc.GetSettings(); err == nil {
		startupLayout = ws.WindowLayout
	}
	w.applyStartupLayout(startupLayout)
	guard.hasActive = w.ctrl.HasActiveSteps
	guard.openConfirm = func() { w.post(func() { st.CloseConfirmOpen.Set(true) }) }
	guard.cancelAndClose = w.ctrl.CancelAllAndWait
	guard.closeResources = w.close
	guard.quit = func() { mygo.App.Quit() }
	defer w.close()

	sh := views.NewWorkbenchShell(st, w.actions())

	var postOnce, loadOnce sync.Once
	rootRender := func() {
		postOnce.Do(func() {
			if ctx := ui.Current(); ctx != nil {
				w.setPost(ctx.Post)
			}
		})
		loadOnce.Do(func() {
			w.ctrl.StartGlobalPermissionSubscription()
			w.loadAgentsInitialAsync()
			w.quota.LoadInitialAsync()
			w.runAsync(func() {
				_, _ = w.ctrl.RefreshProjects("")
				_, _ = w.ctrl.RefreshSessions("")
				_, _ = w.ctrl.GetSettings()
				cat := w.ctrl.ListExtensions()
				w.post(func() {
					st.Inspector.Panels.Set(cat.Panels)
					st.Admin.Extensions.Set(cat)
					w.restoreLastContextAfterLoad(startupLayout)
				})
			})
		})
		views.SafeRender(st, w.actions().OnRenderPanic, sh.Render)
	}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:          "dfs-flow 工作台",
			Width:          1320,
			Height:         860,
			MinWidth:       980,
			MinHeight:      680,
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: 40,
			StateKey:       "main-workbench",
			Content:        ui.View(rootRender),
		})
		winRef.Store(win)
		w.notifier = newMyGoDesktopNotifier(win)
		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if e == nil || len(e.Paths) == 0 {
				return
			}
			paths := append([]string(nil), e.Paths...)
			w.post(func() { w.handleWindowFileDrop(paths) })
		})
		win.OnFocus(func() {
			w.post(func() {
				w.refreshTaskbarIndicator()
				w.refreshActiveRepoOnFocus()
				w.quota.MaybeRefreshOnFocus(time.Now())
			})
		})
		win.OnClose(func(e *mygo.CloseEvent) {
			w.persistCurrentLayout()
			guard.handleCloseRequest(e.PreventDefault)
		})
		win.OnClosed(w.close)
	})

	if err := mygo.App.Run(); err != nil {
		fmt.Fprintf(stderr, "mygo run failed: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
