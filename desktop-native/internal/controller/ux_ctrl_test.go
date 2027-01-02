package controller

import (
	"fmt"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestExtractMentionQueryAndResolveCompletionWithFiles(t *testing.T) {
	if q, ok := ExtractMentionQuery("请查看 @main"); !ok || q != "main" {
		t.Fatalf("expected (main, true), got (%q, %v)", q, ok)
	}
	if q, ok := ExtractMentionQuery("@"); !ok || q != "" {
		t.Fatalf("expected ('', true), got (%q, %v)", q, ok)
	}
	if _, ok := ExtractMentionQuery("foo@bar.com"); ok {
		t.Fatal("email address should not trigger mention completion")
	}

	tribs := []app.TributarySummary{
		{ID: "t-auth", Title: "认证改造"},
	}
	files := []app.WorkspaceFileEntry{
		{Path: "internal/auth", Name: "auth", IsDir: true},
		{Path: "internal/auth/token.go", Name: "token.go", IsDir: false},
		{Path: "docs/auth.md", Name: "auth.md", IsDir: false},
	}

	// 主河道同时包含支流与仓库文件（过滤目录）。
	mainMenu := ResolveCompletionWithFiles("main", "请看 @auth", tribs, files)
	if mainMenu == nil || mainMenu.Kind != CompletionMention {
		t.Fatalf("expected mention menu, got %+v", mainMenu)
	}
	if len(mainMenu.Items) != 3 {
		t.Fatalf("expected 1 tributary + 2 files, got %d: %+v", len(mainMenu.Items), mainMenu.Items)
	}
	if mainMenu.Items[0].Source != "tributary" || mainMenu.Items[0].TributaryID != "t-auth" {
		t.Fatalf("unexpected first item: %+v", mainMenu.Items[0])
	}
	if mainMenu.Items[1].Source != "file" || mainMenu.Items[1].FilePath != "internal/auth/token.go" {
		t.Fatalf("unexpected second item: %+v", mainMenu.Items[1])
	}

	// 支流泳道仅补全仓库文件，不含支流引用。
	tribMenu := ResolveCompletionWithFiles("tributary", "参考 @auth", tribs, files)
	if tribMenu == nil || len(tribMenu.Items) != 2 {
		t.Fatalf("expected 2 file items in tributary mode, got %+v", tribMenu)
	}
	for _, it := range tribMenu.Items {
		if it.Source != "file" {
			t.Fatalf("expected only file items in tributary mode, got %+v", it)
		}
	}

	// 文件候选上限 12 条。
	many := make([]app.WorkspaceFileEntry, 0, 20)
	for i := range 20 {
		many = append(many, app.WorkspaceFileEntry{
			Path: fmt.Sprintf("pkg/file_%02d.go", i),
			Name: fmt.Sprintf("file_%02d.go", i),
		})
	}
	capped := ResolveCompletionWithFiles("tributary", "@file_", nil, many)
	if capped == nil || len(capped.Items) != 12 {
		t.Fatalf("expected file items capped at 12, got %+v", capped)
	}

	// ApplyFileMentionCompletion 替换末尾查询或追加。
	if got := ApplyFileMentionCompletion("请看 @auth", "internal/auth/token.go"); got != "请看 @internal/auth/token.go " {
		t.Fatalf("unexpected replaced draft: %q", got)
	}
	if got := ApplyFileMentionCompletion("请看", "docs/auth.md"); got != "请看 @docs/auth.md " {
		t.Fatalf("unexpected appended draft: %q", got)
	}
}

func TestComputeSessionAttentionPrecedence(t *testing.T) {
	active := &app.SessionView{
		Session:     app.SessionRecord{ID: "s1"},
		Tributaries: []app.TributarySummary{{ID: "t1", Status: "running"}},
	}
	// 运行中支流 -> working。
	if got := ComputeSessionAttention("s1", active, workflow.SessionSnapshot{}, nil, nil, nil, nil); got != AttentionWorking {
		t.Fatalf("expected working, got %q", got)
	}
	// 待审批权限优先于 working -> needs_input。
	perms := []workflow.PermissionPrompt{{RequestID: "p1"}}
	if got := ComputeSessionAttention("s1", active, workflow.SessionSnapshot{}, perms, map[string]bool{"s1": true}, nil, nil); got != AttentionNeedsInput {
		t.Fatalf("expected needs_input for pending perms, got %q", got)
	}
	// 快照 pending action -> needs_input。
	snap := workflow.SessionSnapshot{SessionID: "s2", PendingActions: []workflow.PendingAction{{ActionID: "a1"}}}
	if got := ComputeSessionAttention("s2", active, snap, nil, map[string]bool{"s2": true}, nil, nil); got != AttentionNeedsInput {
		t.Fatalf("expected needs_input for pending snapshot action, got %q", got)
	}
	// 支流 L2 阻断 -> needs_input。
	activeL2 := &app.SessionView{
		Session:     app.SessionRecord{ID: "s1"},
		Tributaries: []app.TributarySummary{{ID: "t1", ConfluenceTier: "L2"}},
	}
	if got := ComputeSessionAttention("s1", activeL2, workflow.SessionSnapshot{}, nil, nil, nil, nil); got != AttentionNeedsInput {
		t.Fatalf("expected needs_input for L2 tributary, got %q", got)
	}
	// 后台流式输出 -> working。
	streams := map[string]LaneStreamState{"s3:main": {MessageID: "m1", Done: false}}
	if got := ComputeSessionAttention("s3", active, workflow.SessionSnapshot{}, nil, nil, nil, streams); got != AttentionWorking {
		t.Fatalf("expected working for active stream, got %q", got)
	}
	// 后台支流发送中 -> working。
	if got := ComputeSessionAttention("s4", active, workflow.SessionSnapshot{}, nil, nil, map[string]bool{"s4:t1": true}, nil); got != AttentionWorking {
		t.Fatalf("expected working for trib sending, got %q", got)
	}
	// 无状态 -> idle。
	if got := ComputeSessionAttention("s5", active, workflow.SessionSnapshot{}, nil, nil, nil, nil); got != AttentionIdle {
		t.Fatalf("expected idle, got %q", got)
	}
}

func TestGlobalAttentionCollectAndArchiveFilters(t *testing.T) {
	active := &app.SessionView{
		Session:     app.SessionRecord{ID: "s1"},
		Tributaries: []app.TributarySummary{{ID: "t1", ConfluenceTier: "L2"}},
	}
	permsBy := map[string][]workflow.PermissionPrompt{
		"s2": {{RequestID: "perm-2", SessionKey: "s2", Title: "write"}},
	}
	bg := map[string]string{"s3": "后台执行失败"}
	if got := ComputeSessionAttentionGlobal("s2", active, workflow.SessionSnapshot{}, permsBy, bg, nil, nil, nil); got != AttentionNeedsInput {
		t.Fatalf("background pending permission must light up needs_input, got %q", got)
	}
	if got := ComputeSessionAttentionGlobal("s3", active, workflow.SessionSnapshot{}, permsBy, bg, nil, nil, nil); got != AttentionNeedsInput {
		t.Fatalf("background failure must light up needs_input, got %q", got)
	}

	sessions := []app.SessionSummary{
		{ID: "s1", Repo: "r", RepoName: "demo", Title: "活跃 L2"},
		{ID: "s2", Repo: "r", RepoName: "demo", Title: "后台审批"},
		{ID: "s3", Repo: "r", RepoName: "demo", Title: "后台失败"},
		{ID: "s4", Repo: "r", RepoName: "demo", Title: "已归档旧会话", Archived: true},
	}
	items := CollectAttentionItems(sessions, active, workflow.SessionSnapshot{}, permsBy, bg)
	if len(items) != 3 || items[0].SessionID != "s2" || items[1].SessionID != "s1" || items[2].SessionID != "s3" {
		t.Fatalf("unexpected attention priority order: %+v", items)
	}
	groups := FilterProjectSessions([]app.ProjectGroup{{Repo: "r", RepoName: "demo"}}, sessions, "", 0, nil)
	if len(groups) != 1 || len(groups[0].Sessions) != 3 {
		t.Fatalf("archived session must be excluded from active project tree: %+v", groups)
	}
	archived := FilterArchivedSessions(sessions, "旧会话")
	if len(archived) != 1 || archived[0].ID != "s4" {
		t.Fatalf("expected fuzzy match for archived session, got %+v", archived)
	}
}

func TestFilterProjectSessions(t *testing.T) {
	projects := []app.ProjectGroup{
		{Repo: "repo-a", RepoName: "alpha"},
		{Repo: "repo-b", RepoName: "beta"},
	}
	sessions := []app.SessionSummary{
		{ID: "s1", Repo: "repo-a", Title: "登录修复", ProfileID: "codex-acp"},
		{ID: "s2", Repo: "repo-a", Title: "空闲对话", ProfileID: "opencode-acp"},
		{ID: "s3", Repo: "repo-b", Title: "权限排查", ProfileID: "agy-acp"},
	}
	att := func(id string) SessionAttention {
		switch id {
		case "s1":
			return AttentionWorking
		case "s3":
			return AttentionNeedsInput
		default:
			return AttentionIdle
		}
	}

	all := FilterProjectSessions(projects, sessions, "", 0, att)
	if len(all) != 2 || len(all[0].Sessions) != 2 || len(all[1].Sessions) != 1 {
		t.Fatalf("unexpected unfiltered groups: %+v", all)
	}
	working := FilterProjectSessions(projects, sessions, "", 1, att)
	if len(working) != 1 || working[0].Group.Repo != "repo-a" || len(working[0].Sessions) != 1 || working[0].Sessions[0].ID != "s1" {
		t.Fatalf("unexpected working groups: %+v", working)
	}
	needs := FilterProjectSessions(projects, sessions, "", 2, att)
	if len(needs) != 1 || needs[0].Group.Repo != "repo-b" || needs[0].Sessions[0].ID != "s3" {
		t.Fatalf("unexpected needs_input groups: %+v", needs)
	}
	byProj := FilterProjectSessions(projects, sessions, "alpha", 0, att)
	if len(byProj) != 1 || len(byProj[0].Sessions) != 2 {
		t.Fatalf("project name match should retain all sessions, got %+v", byProj)
	}
	bySess := FilterProjectSessions(projects, sessions, "agy", 0, att)
	if len(bySess) != 1 || bySess[0].Sessions[0].ID != "s3" {
		t.Fatalf("profile match should retain matching session, got %+v", bySess)
	}
	byBoth := FilterProjectSessions(projects, sessions, "alpha", 2, att)
	if len(byBoth) != 0 {
		t.Fatalf("expected no groups when attention filter excludes alpha sessions, got %+v", byBoth)
	}
}
