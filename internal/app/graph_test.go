package app

import (
	"slices"
	"testing"
)

func TestReadRepoGitGraphAndCommitDetail(t *testing.T) {
	runParallel(t)
	repo, headSHA := makeGitRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)

	gv, err := svc.ReadRepoGitGraph(t.Context(), repo, 20)
	if err != nil {
		t.Fatalf("ReadRepoGitGraph failed: %v", err)
	}
	if gv.HeadSHA != headSHA || len(gv.Nodes) == 0 {
		t.Fatalf("unexpected graph view: %+v", gv)
	}
	if !slices.ContainsFunc(gv.Nodes, func(n GitGraphNode) bool { return n.SHA == headSHA }) {
		t.Fatalf("expected head commit in graph: %+v", gv.Nodes)
	}

	detail, err := svc.ReadCommitDetail(t.Context(), repo, headSHA)
	if err != nil {
		t.Fatalf("ReadCommitDetail failed: %v", err)
	}
	if detail.SHA != headSHA || len(detail.Files) == 0 {
		t.Fatalf("unexpected commit detail: %+v", detail)
	}
}
