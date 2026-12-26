package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

type smokeShell struct {
	svc       *app.Service
	snapshot  *ui.Signal[workflow.SessionSnapshot]
	closeOnce sync.Once
}

func newSmokeShell(svc *app.Service, initial workflow.SessionSnapshot) *smokeShell {
	return &smokeShell{
		svc:      svc,
		snapshot: ui.NewSignalFunc(initial, nil),
	}
}

func (sh *smokeShell) render() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(20, 24),
		s.Gap(12),
		s.Background(s.Palette.Background),
	).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("dfs-flow 工作台").Style(
				s.FontSize(18),
				s.FontWeight(s.Bold),
				s.TextColor(s.Palette.Text),
			)
			ui.Badge(func() string {
				return fmt.Sprintf("v%d", sh.snapshot.Get().StateVersion)
			})
			ui.Badge("desktop-native · Wave M0")
		})
		ui.Text("Zero-Patch MyGo 脚手架已就绪；仅导入 internal/app 与 internal/workflow。").Style(
			s.FontSize(13),
			s.TextColor(s.Palette.TextMuted),
		)
	})
}

func (sh *smokeShell) close() {
	sh.closeOnce.Do(func() {
		if sh.svc != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			sh.svc.CloseSessions(ctx)
		}
	})
}

func runSelfTest(sh *smokeShell, started time.Time, out, errOut io.Writer) int {
	tt := ui.NewTester(sh.render, 1200, 800)
	defer tt.Close()

	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	untracked := tt.Untracked()
	owned := tt.OwnedWrites()
	ok := len(untracked) == 0 && len(owned) == 0
	rep := selfTestReport{
		OK:           ok,
		StateVersion: sh.snapshot.Peek().StateVersion,
		Untracked:    untracked,
		OwnedWrites:  owned,
		ElapsedMs:    time.Since(started).Milliseconds(),
	}
	if !ok {
		rep.SelfTestError = "untracked signal reads or owned writes detected"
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
	selfTest := fs.Bool("self-test", false, "无窗口运行基础 UI 与信号追踪自检后退出")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	initial := workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	}

	if *selfTest {
		tmpDir, err := os.MkdirTemp("", "dfs-flow-native-selftest-*")
		if err != nil {
			fmt.Fprintf(stderr, "create self-test dir failed: %v\n", err)
			return 1
		}
		defer os.RemoveAll(tmpDir)
		svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: tmpDir})
		sh := newSmokeShell(svc, initial)
		defer sh.close()
		return runSelfTest(sh, started, stdout, stderr)
	}

	svc := app.NewService()
	sh := newSmokeShell(svc, initial)
	defer sh.close()

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "dfs-flow 工作台",
			Width:     1320,
			Height:    860,
			MinWidth:  980,
			MinHeight: 680,
			Content:   ui.View(sh.render),
		})
		win.OnClosed(sh.close)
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
