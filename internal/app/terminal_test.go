package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

type fakeDetachedLauncher struct {
	specs []proc.DetachedSpec
}

func (f *fakeDetachedLauncher) LaunchDetached(spec proc.DetachedSpec) error {
	f.specs = append(f.specs, spec)
	return nil
}

func TestExternalTerminalWindowsArgsAndWorktreeValidation(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(t.TempDir(), "runs"))

	repo, outDir, task := makeRepoFixture(t)
	fakeLaunch := &fakeDetachedLauncher{}
	ext := &ExternalTerminal{
		launcher: fakeLaunch,
		goos:     "windows",
		lookPath: func(name string) (string, error) {
			if name == "wt.exe" {
				return `C:\Windows\wt.exe`, nil
			}
			return "", errors.New("not found")
		},
	}
	svc := NewServiceWithDeps(Dependencies{Terminal: ext})
	if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: outDir, Task: &task}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	caps := svc.GetTerminalCapabilities()
	if caps.Mode != "external" || !caps.Available || caps.SupportsInteractiveAttach {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	// 尚未创建隔离工作树时拒绝打开 worktree。
	if _, err := svc.OpenWorktreeTerminal(t.Context(), OpenTerminalRequest{RunDir: outDir, Target: "worktree"}); err == nil {
		t.Fatal("expected error when worktree does not exist yet")
	}

	// 打开源仓库使用安全显式 argv。
	resRepo, err := svc.OpenWorktreeTerminal(t.Context(), OpenTerminalRequest{RunDir: outDir, Target: "repo"})
	if err != nil {
		t.Fatalf("OpenWorktreeTerminal repo failed: %v", err)
	}
	if resRepo.Launcher != "wt.exe" || !slices.Equal(resRepo.Args, []string{"-d", resRepo.TargetDir}) {
		t.Fatalf("unexpected launch result: %+v", resRepo)
	}

	// 写入 workspace.local.json 后可打开隔离 worktree。
	wtDir := filepath.Join(t.TempDir(), "builder-wt")
	if err := os.MkdirAll(wtDir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]string{"Builder": wtDir})
	if err := os.WriteFile(filepath.Join(outDir, "workspace.local.json"), meta, 0o600); err != nil {
		t.Fatal(err)
	}
	resWT, err := svc.OpenWorktreeTerminal(t.Context(), OpenTerminalRequest{RunDir: outDir, Target: "worktree"})
	if err != nil || resWT.Launcher != "wt.exe" || len(fakeLaunch.specs) != 2 {
		t.Fatalf("OpenWorktreeTerminal worktree failed: res=%+v specs=%+v err=%v", resWT, fakeLaunch.specs, err)
	}
}
