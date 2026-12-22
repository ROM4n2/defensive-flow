package main

import (
	"embed"
	"io/fs"
	"log"
	"sync/atomic"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop/bridge"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var embeddedFrontend embed.FS

func main() {
	assetsFS, err := fs.Sub(embeddedFrontend, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}

	wb := bridge.NewWorkbenchService(app.NewService())

	wailsApp := application.New(application.Options{
		Name:        "dfs-flow 工作台",
		Description: "面向个人开发者的多 Agent 编码工作台",
		Services: []application.Service{
			application.NewService(wb),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assetsFS),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	wb.SetEmitter(func(eventName string, data any) {
		wailsApp.Event.Emit(eventName, data)
	})
	wb.SetPickers(
		func(title string) (string, error) {
			return wailsApp.Dialog.OpenFile().
				SetTitle(title).
				CanChooseDirectories(true).
				CanChooseFiles(false).
				PromptForSingleSelection()
		},
		func(title, filterName, filterPattern string) (string, error) {
			return wailsApp.Dialog.OpenFile().
				SetTitle(title).
				AddFilter(filterName, filterPattern).
				CanChooseFiles(true).
				CanChooseDirectories(false).
				PromptForSingleSelection()
		},
	)

	win := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "dfs-flow 工作台",
		Width:     1320,
		Height:    860,
		MinWidth:  980,
		MinHeight: 680,
		URL:       "/",
	})

	var allowClose atomic.Bool
	var closingDialogOpen atomic.Bool

	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if allowClose.Load() || !wb.HasActiveSteps() {
			return
		}
		e.Cancel()
		if !closingDialogOpen.CompareAndSwap(false, true) {
			return
		}
		dialog := wailsApp.Dialog.Question().
			SetTitle("确认关闭工作台").
			SetMessage("当前有执行中的步骤，关闭窗口将中止本轮、保存停止状态并释放目录锁。确认关闭？")

		cancelBtn := dialog.AddButton("继续等待")
		cancelBtn.OnClick(func() {
			closingDialogOpen.Store(false)
		})

		confirmBtn := dialog.AddButton("中止并关闭")
		confirmBtn.OnClick(func() {
			go func() {
				wb.CancelAllAndWait(6 * time.Second)
				wb.CloseSessions()
				allowClose.Store(true)
				closingDialogOpen.Store(false)
				wailsApp.Quit()
			}()
		})

		dialog.SetDefaultButton(cancelBtn)
		dialog.SetCancelButton(cancelBtn)
		dialog.Show()
	})

	defer wb.CloseSessions()
	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
