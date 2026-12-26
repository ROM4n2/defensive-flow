package app

import (
	"errors"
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

func TestExternalTerminalWindowsArgsAndRepoValidation(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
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
	svc := newIsolatedTestService(t, Dependencies{Terminal: ext})

	caps := svc.GetTerminalCapabilities()
	if caps.Mode != "external" || !caps.Available || caps.SupportsInteractiveAttach {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}

	if _, err := svc.OpenWorktreeTerminal(t.Context(), OpenTerminalRequest{}); err == nil {
		t.Fatal("expected error for empty repo path")
	}

	resRepo, err := svc.OpenWorktreeTerminal(t.Context(), OpenTerminalRequest{Repo: repo})
	if err != nil {
		t.Fatalf("OpenWorktreeTerminal repo failed: %v", err)
	}
	if resRepo.Launcher != "wt.exe" || !slices.Equal(resRepo.Args, []string{"-d", resRepo.TargetDir}) || len(fakeLaunch.specs) != 1 {
		t.Fatalf("unexpected launch result: %+v", resRepo)
	}
}
