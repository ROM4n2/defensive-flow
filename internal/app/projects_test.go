package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectRegistryAddEmptyInspectListAndRemove(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)
	ctx := t.Context()

	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	info, err := svc.AddProject(ctx, repo)
	if err != nil {
		t.Fatalf("AddProject failed: %v", err)
	}
	if !info.Registered || info.Profile.Stack != "go" {
		t.Fatalf("unexpected ProjectInfo: %+v", info)
	}

	// 空项目（零运行记录）必须出现在 ListRunsResult.Projects 中。
	listed, err := svc.ListRuns(ctx, ListRunsRequest{})
	if err != nil {
		t.Fatalf("ListRuns failed: %v", err)
	}
	if len(listed.Projects) != 1 || !listed.Projects[0].Registered || len(listed.Projects[0].Runs) != 0 {
		t.Fatalf("expected 1 registered empty project, got %+v", listed.Projects)
	}

	// 项目级 Git Graph 无需先建任务即可读取。
	gv, err := svc.ReadRepoGitGraph(ctx, repo, 20)
	if err != nil {
		t.Fatalf("ReadRepoGitGraph failed: %v", err)
	}
	if len(gv.Nodes) == 0 || gv.HeadSHA == "" {
		t.Fatalf("expected non-empty repo git graph, got %+v", gv)
	}

	// RemoveProject 仅移除注册，绝不删除磁盘仓库。
	if _, err := svc.RemoveProject(repo); err != nil {
		t.Fatalf("RemoveProject failed: %v", err)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatalf("RemoveProject must not delete repo dir: %v", err)
	}
	after, err := svc.ListRuns(ctx, ListRunsRequest{})
	if err != nil {
		t.Fatalf("ListRuns after remove failed: %v", err)
	}
	if len(after.Projects) != 0 {
		t.Fatalf("expected 0 projects after remove, got %+v", after.Projects)
	}
}
