package app

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestReadGitGraphOverlaysBaseMarker(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(t.TempDir(), "runs"))

	repo, outDir, task := makeRepoFixture(t)
	svc := NewService()
	if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: outDir, Task: &task}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	gv, err := svc.ReadGitGraph(t.Context(), outDir, 20)
	if err != nil {
		t.Fatalf("ReadGitGraph failed: %v", err)
	}
	if gv.BaseSHA != task.BaseSHA || len(gv.Nodes) == 0 {
		t.Fatalf("unexpected graph view: %+v", gv)
	}
	hasBase := slices.ContainsFunc(gv.Nodes, func(n GitGraphNode) bool {
		return n.SHA == task.BaseSHA && n.IsBase
	})
	if !hasBase {
		t.Fatalf("expected base commit marked in graph: %+v", gv.Nodes)
	}
}
