package app

import (
	"testing"
)

func TestServiceInspectRepoAndProbeAgents(t *testing.T) {
	runParallel(t)
	repo, headSHA := makeGitRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)

	info, err := svc.InspectRepo(t.Context(), repo)
	if err != nil {
		t.Fatalf("InspectRepo failed: %v", err)
	}
	if info.HeadSHA != headSHA || !info.Clean {
		t.Fatalf("unexpected RepoInfo: %+v", info)
	}

	agents := svc.ProbeAgents(t.Context())
	if len(agents) == 0 {
		t.Fatal("expected non-empty builtin agent catalog")
	}
}
