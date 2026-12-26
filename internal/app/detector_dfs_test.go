package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestDFSCLIDetectorOptionalAndReceiptDoesNotBypassA1(t *testing.T) {
	runParallel(t)
	found := func(name string) (string, error) {
		if name == "dfs-cli" {
			return "/usr/local/bin/dfs-cli", nil
		}
		return "", os.ErrNotExist
	}
	missing := func(_ string) (string, error) {
		return "", os.ErrNotExist
	}

	// 1. 有 .dfs.toml 且找到 dfs-cli -> 推荐 dfs-cli run 与 check --mode ci。
	dfsRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(dfsRepo, ".dfs.toml"), []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dfsRepo, "go.mod"), []byte("module example.com/dfs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	det := DFSCLIDetector{LookPath: found}
	prof, ok := det.Detect(dfsRepo)
	if !ok || prof.Stack != "dfs" || !slices.Equal(prof.SuggestedVerify, []string{"dfs-cli", "run"}) {
		t.Fatalf("expected DFS profile suggesting dfs-cli run, got ok=%v prof=%+v", ok, prof)
	}
	if len(prof.CandidateCommands) < 2 || !slices.Equal(prof.CandidateCommands[1], []string{"dfs-cli", "check", "--mode", "ci"}) {
		t.Fatalf("expected check --mode ci candidate command, got %+v", prof.CandidateCommands)
	}

	// 2. 有 .dfs.toml 但缺失 dfs-cli -> 不命中，回退到 GoDetector。
	detMissing := DFSCLIDetector{LookPath: missing}
	if _, ok := detMissing.Detect(dfsRepo); ok {
		t.Fatal("DFSCLIDetector must not match when dfs-cli binary is unavailable")
	}
	svcFallback := newIsolatedTestService(t, Dependencies{
		RepoDetectors: []RepoDetector{detMissing, GoDetector{}},
	})
	if got := svcFallback.DetectRepoProfile(dfsRepo); got.Stack != "go" {
		t.Fatalf("expected fallback to GoDetector when dfs-cli absent, got %+v", got)
	}

	// 3. 无 .dfs.toml 即使存在 dfs-cli -> 不命中。
	plainGoRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(plainGoRepo, "go.mod"), []byte("module example.com/plain\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := det.Detect(plainGoRepo); ok {
		t.Fatal("DFSCLIDetector must not match repository without .dfs.toml")
	}
}

func TestDFSCLIReceiptNeverSubstitutesForA1Gate(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	// 在 .git/dfs-state.json 放入伪造本地“全绿回执”，绝不得替代 Flow A1 独立验收。
	if err := os.WriteFile(filepath.Join(repo, ".git", "dfs-state.json"), []byte(`{"status":"pass","verified":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	svc, _, _ := newIsolatedCatalogService(t)
	sess, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	tribID := "trib-dfs-receipt"
	tribDir, err := svc.tributaryDirPath(sess.Session.ID, tribID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rec := TributaryRecord{
		SchemaVersion:   TributarySchemaVersion,
		ID:              tribID,
		SessionID:       sess.Session.ID,
		Title:           "receipt-cannot-bypass",
		Brief:           "brief",
		WorkerProfile:   "codex-cli",
		Status:          "completed",
		BaseSHA:         "1111111111111111111111111111111111111111",
		LatestCommitSHA: "2222222222222222222222222222222222222222",
		CreatedAt:       svc.now(),
		UpdatedAt:       svc.now(),
	}
	if err := saveTributaryRecord(tribDir, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sess.Session.ID,
		TributaryID: tribID,
		Criteria:    []workflow.CriterionSpec{{ID: "req-check", Title: "Check", Required: true, Kind: workflow.CriterionKindManual}},
	}); err != nil {
		t.Fatal(err)
	}
	_, absorbErr := svc.AbsorbTributaryToMain(sess.Session.ID, tribID)
	if absorbErr == nil {
		t.Fatal("dfs-state.json local receipt must never unlock A1 absorb gate")
	}
}
