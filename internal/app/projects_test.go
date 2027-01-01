package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectRegistryAddEmptyInspectListAndRemove(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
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

	// 空项目（零会话）必须出现在 ListProjectsResult.Projects 中。
	listed, err := svc.ListProjects(ctx, "")
	if err != nil {
		t.Fatalf("ListProjects failed: %v", err)
	}
	if len(listed.Projects) != 1 || !listed.Projects[0].Registered {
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
	after, err := svc.ListProjects(ctx, "")
	if err != nil {
		t.Fatalf("ListProjects after remove failed: %v", err)
	}
	if len(after.Projects) != 0 {
		t.Fatalf("expected 0 projects after remove, got %+v", after.Projects)
	}
}

func TestRemoveProjectArchivesSessionsUntilReAdded(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)
	ctx := t.Context()

	if _, err := svc.AddProject(ctx, repo); err != nil {
		t.Fatalf("AddProject failed: %v", err)
	}
	if _, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo}); err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if _, err := svc.RemoveProject(repo); err != nil {
		t.Fatalf("RemoveProject failed: %v", err)
	}

	archived, err := svc.ListProjects(ctx, "")
	if err != nil {
		t.Fatalf("ListProjects failed: %v", err)
	}
	if len(archived.Projects) != 0 {
		t.Fatalf("removed project must leave active list even with sessions, got %+v", archived.Projects)
	}
	if len(archived.ArchivedProjects) != 1 || !strings.EqualFold(archived.ArchivedProjects[0].Repo, repo) {
		t.Fatalf("expected archived project %q, got %+v", repo, archived.ArchivedProjects)
	}
	sessions, err := svc.ListSessions(repo)
	if err != nil || len(sessions.Sessions) != 1 {
		t.Fatalf("expected archived project sessions kept on disk, err=%v sessions=%+v", err, sessions.Sessions)
	}

	// 重复移出不得产生重复归档项。
	if _, err := svc.RemoveProject(repo); err != nil {
		t.Fatalf("second RemoveProject failed: %v", err)
	}
	again, err := svc.ListProjects(ctx, "")
	if err != nil {
		t.Fatalf("ListProjects after second remove failed: %v", err)
	}
	if len(again.ArchivedProjects) != 1 {
		t.Fatalf("expected idempotent archive single entry, got %+v", again.ArchivedProjects)
	}

	// 重新添加项目后恢复显示，历史会话仍在并归回项目分组。
	if _, err := svc.AddProject(ctx, repo); err != nil {
		t.Fatalf("re-AddProject failed: %v", err)
	}
	restored, err := svc.ListProjects(ctx, "")
	if err != nil {
		t.Fatalf("ListProjects after restore failed: %v", err)
	}
	if len(restored.ArchivedProjects) != 0 {
		t.Fatalf("expected archive cleared after re-add, got %+v", restored.ArchivedProjects)
	}
	if len(restored.Projects) != 1 || !strings.EqualFold(restored.Projects[0].Repo, repo) || !restored.Projects[0].Registered {
		t.Fatalf("expected restored registered project %q, got %+v", repo, restored.Projects)
	}
	restoredSessions, err := svc.ListSessions(repo)
	if err != nil || len(restoredSessions.Sessions) != 1 {
		t.Fatalf("expected session restored under project, err=%v sessions=%+v", err, restoredSessions.Sessions)
	}
}
