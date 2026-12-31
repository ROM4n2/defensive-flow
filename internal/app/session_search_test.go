package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestSearchSessionsMainTributaryRedactionAndCancel(t *testing.T) {
	runParallel(t)
	svc := newIsolatedTestService(t, Dependencies{})
	base := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	repoA, _, _ := makeRepoFixture(t)
	repoB, _, _ := makeRepoFixture(t)
	sDirA := filepath.Join(svc.resolveSessionsDir(), "sess-a")
	sDirB := filepath.Join(svc.resolveSessionsDir(), "sess-b")
	secretPath := "C:" + `\Users` + `\Alice` + `\secret.env`

	recA := SessionRecord{SchemaVersion: SessionSchemaVersion, ID: "sess-a", Repo: repoA, RepoName: "alpha", Title: "认证排查", ProfileID: "coord", CreatedAt: base, UpdatedAt: base.Add(2 * time.Minute)}
	recB := SessionRecord{SchemaVersion: SessionSchemaVersion, ID: "sess-b", Repo: repoB, RepoName: "beta", Title: "性能优化", ProfileID: "coord", CreatedAt: base, UpdatedAt: base}
	if err := os.MkdirAll(sDirA, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sDirB, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := saveSessionRecord(sDirA, recA); err != nil {
		t.Fatal(err)
	}
	if err := saveSessionRecord(sDirB, recB); err != nil {
		t.Fatal(err)
	}
	if err := appendSessionMessage(sDirA, SessionMessage{
		ID:        "m-a1",
		Sender:    "assistant",
		Content:   "发现 timeout 根因在 " + secretPath + " 令牌 sk-1234567890abcdef",
		CreatedAt: base.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appendSessionMessage(sDirA, SessionMessage{
		ID:     "m-a2",
		Sender: "assistant",
		Compaction: &workflow.CompactionResult{
			Outcome: workflow.CompactionOutcomeCompleted,
			Summary: "压缩摘要包含 timeout 兜底策略",
		},
		CreatedAt: base.Add(2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	tribDir := filepath.Join(sDirA, tributariesDirName, "trib-1")
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := saveTributaryRecord(tribDir, TributaryRecord{
		SchemaVersion: TributarySchemaVersion, ID: "trib-1", SessionID: "sess-a", Title: "支流修复", Status: "completed", CreatedAt: base, UpdatedAt: base.Add(3 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appendSessionMessage(tribDir, SessionMessage{
		ID: "m-t1", Sender: "assistant", Content: "已在支流修复 timeout 竞态", CreatedAt: base.Add(3 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := appendSessionMessage(sDirB, SessionMessage{
		ID: "m-b1", Sender: "user", Content: "无关内容", CreatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}

	res, err := svc.SearchSessions(t.Context(), SearchSessionsRequest{Query: "timeout", IncludeTributaries: true})
	if err != nil {
		t.Fatalf("SearchSessions: %v", err)
	}
	if res.TotalSessionsScanned != 2 || len(res.Hits) != 3 {
		t.Fatalf("expected 2 scanned and 3 hits, got %+v", res)
	}
	for _, h := range res.Hits {
		if strings.Contains(h.Snippet, secretPath) || strings.Contains(h.Snippet, "sk-1234567890abcdef") {
			t.Fatalf("search snippet leaked secret/path: %q", h.Snippet)
		}
	}

	onlyMain, err := svc.SearchSessions(t.Context(), SearchSessionsRequest{Query: "timeout", RepoFilter: repoA, IncludeTributaries: false})
	if err != nil || len(onlyMain.Hits) != 2 {
		t.Fatalf("expected 2 main hits for repoA, got %+v err=%v", onlyMain, err)
	}

	cctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := svc.SearchSessions(cctx, SearchSessionsRequest{Query: "timeout"}); err == nil {
		t.Fatal("expected cancelled context error")
	}
}
