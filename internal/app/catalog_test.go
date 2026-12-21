package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestMain(m *testing.M) {
	cleanup := func() {}
	if os.Getenv("DFS_FLOW_CONFIG_DIR") == "" || os.Getenv("DFS_FLOW_RUNS_DIR") == "" {
		dir, err := os.MkdirTemp("", "dfs-app-test-home-*")
		if err != nil {
			panic(err)
		}
		if os.Getenv("DFS_FLOW_CONFIG_DIR") == "" {
			_ = os.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(dir, "config"))
		}
		if os.Getenv("DFS_FLOW_RUNS_DIR") == "" {
			_ = os.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(dir, "runs"))
		}
		cleanup = func() { _ = os.RemoveAll(dir) }
	}
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func newIsolatedCatalogService(t *testing.T) (*Service, string, string) {
	t.Helper()
	base := t.TempDir()
	cfgDir := filepath.Join(base, "config")
	runsDir := filepath.Join(base, "runs")
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
	t.Setenv("DFS_FLOW_RUNS_DIR", runsDir)
	return NewService(), cfgDir, runsDir
}

func TestCatalogInitDefaultAndParentDirAndBackwardCompat(t *testing.T) {
	repo, explicitOut, task := makeRepoFixture(t)
	svc, _, runsDir := newIsolatedCatalogService(t)
	ctx := t.Context()

	// 1. 省略 OutDir 自动落入默认根目录，并记录到最近索引。
	v1, err := svc.Init(ctx, InitRequest{Repo: repo, Task: &task})
	if err != nil {
		t.Fatalf("Init without OutDir failed: %v", err)
	}
	if !strings.HasPrefix(normalizeCatalogPath(v1.RunDir), normalizeCatalogPath(runsDir)) {
		t.Fatalf("expected run dir under default runsDir %q, got %q", runsDir, v1.RunDir)
	}

	// 2. 指定 ParentDir 时优先落入 ParentDir。
	parentDir := filepath.Join(t.TempDir(), "project-set")
	v2, err := svc.Init(ctx, InitRequest{Repo: repo, ParentDir: parentDir, Task: &task})
	if err != nil {
		t.Fatalf("Init with ParentDir failed: %v", err)
	}
	if !strings.HasPrefix(normalizeCatalogPath(v2.RunDir), normalizeCatalogPath(parentDir)) {
		t.Fatalf("expected run dir under ParentDir %q, got %q", parentDir, v2.RunDir)
	}

	// 3. 显式 OutDir 保持向后兼容。
	v3, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: explicitOut, Task: &task})
	if err != nil {
		t.Fatalf("Init with explicit OutDir failed: %v", err)
	}
	if normalizeCatalogPath(v3.RunDir) != normalizeCatalogPath(explicitOut) {
		t.Fatalf("expected explicit OutDir %q, got %q", explicitOut, v3.RunDir)
	}

	res, err := svc.ListRuns(ctx, ListRunsRequest{})
	if err != nil {
		t.Fatalf("ListRuns failed: %v", err)
	}
	if len(res.Runs) < 3 {
		t.Fatalf("expected at least 3 runs in catalog, got %d (%+v)", len(res.Runs), res.Runs)
	}
}

func TestCatalogRejectsOverlappingParentOrDefaultDir(t *testing.T) {
	repo, _, task := makeRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)
	ctx := t.Context()

	insideRepo := filepath.Join(repo, "nested-runs")
	if _, err := svc.SuggestRunDir(ctx, SuggestRunDirRequest{Repo: repo, ParentDir: insideRepo}); err == nil {
		t.Fatalf("expected SuggestRunDir to reject ParentDir inside repo")
	} else {
		var appE *AppError
		if !isAppError(err, &appE) || appE.Code != "input" || appE.SuggestedAction != ActionFixInput {
			t.Fatalf("unexpected error classification: %+v", err)
		}
	}

	if _, err := svc.UpdateSettings(UpdateSettingsRequest{DefaultRunsDir: &insideRepo}); err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}
	if _, err := svc.Init(ctx, InitRequest{Repo: repo, Task: &task}); err == nil {
		t.Fatalf("expected Init to reject overlapping DefaultRunsDir")
	} else {
		var appE *AppError
		if !isAppError(err, &appE) || appE.Code != "input" || appE.SuggestedAction != ActionFixInput {
			t.Fatalf("unexpected error classification: %+v", err)
		}
	}
}

func TestCatalogListRunsDedupeProjectGroupsAndBuckets(t *testing.T) {
	repo, _, task := makeRepoFixture(t)
	svc, _, runsDir := newIsolatedCatalogService(t)
	ctx := t.Context()

	// 1. 默认目录创建一个（同时命中索引与扫描 -> source == "both"）。
	vBoth, err := svc.Init(ctx, InitRequest{Repo: repo, Task: &task})
	if err != nil {
		t.Fatalf("Init vBoth: %v", err)
	}

	// 2. 在扫描根目录直接构造一个未进索引的已完成运行，且含 1 轮失败尝试 + 1 轮通过。
	scanOnlyDir := filepath.Join(runsDir, "manual-done")
	if err := os.MkdirAll(scanOnlyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	taskBytes, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scanOnlyDir, "task.json"), taskBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	doneSnap := workbenchSnapshot{
		Run: workflow.Run{
			SchemaVersion: workflow.RunSchemaVersion,
			Mode:          "workbench",
			Stage:         workflow.Complete,
			Brief:         "manual completed run",
			Acceptance:    task.Acceptance,
			RunID:         "manual-id-1",
			SpecSHA256:    strings.Repeat("a", 64),
			BaseSHA:       task.BaseSHA,
			Roles:         task.Roles,
			MaxAttempts:   3,
			Attempts: []workflow.Attempt{
				{
					Key:            workflow.Key{Attempt: 1, Candidate: strings.Repeat("1", 40)},
					BuilderProfile: "opencode-acp",
					Report:         &workflow.Report{Outcome: "rejected", Reason: "test_failed"},
				},
				{
					Key:            workflow.Key{Attempt: 2, Candidate: strings.Repeat("2", 40)},
					BuilderProfile: "codex-cli",
					Report:         &workflow.Report{Outcome: "accepted"},
					Review:         &workflow.ReviewReport{Attempt: 2, Verdict: "approve", ReviewerProfile: "codex-cli"},
				},
			},
		},
		Repo:      repo,
		UpdatedAt: time.Now().UTC(),
	}
	if err := writeAtomicJSON(filepath.Join(scanOnlyDir, "run.json"), doneSnap); err != nil {
		t.Fatal(err)
	}

	// Windows 下验证大小写不敏感去重。
	extraScan := runsDir
	if runtime.GOOS == "windows" {
		extraScan = strings.ToUpper(runsDir)
	}
	res, err := svc.ListRuns(ctx, ListRunsRequest{ScanDirs: []string{extraScan}})
	if err != nil {
		t.Fatalf("ListRuns failed: %v", err)
	}

	var foundBoth, foundDone *RunSummary
	for i := range res.Runs {
		r := &res.Runs[i]
		if normalizeCatalogPath(r.RunDir) == normalizeCatalogPath(vBoth.RunDir) {
			foundBoth = r
		}
		if normalizeCatalogPath(r.RunDir) == normalizeCatalogPath(scanOnlyDir) {
			foundDone = r
		}
	}
	if foundBoth == nil || foundBoth.Source != "both" {
		t.Fatalf("expected vBoth with source=both, got %+v (all=%+v)", foundBoth, res.Runs)
	}
	if foundBoth.StatusBucket != BucketNeedsAttention {
		t.Fatalf("expected intake run bucket=%s, got %s", BucketNeedsAttention, foundBoth.StatusBucket)
	}
	if foundDone == nil || foundDone.Source != "scan" {
		t.Fatalf("expected scanOnlyDir with source=scan, got %+v", foundDone)
	}
	if foundDone.StatusBucket != BucketCompleted || foundDone.FailedAttempts != 1 || foundDone.AttemptCount != 2 {
		t.Fatalf("unexpected scanOnlyDir summary: %+v", foundDone)
	}
	if len(res.Projects) != 1 || len(res.Projects[0].Runs) != 2 || res.Projects[0].Completed != 1 || res.Projects[0].NeedsAttention != 1 {
		t.Fatalf("unexpected project grouping: %+v", res.Projects)
	}
}

func TestCatalogMissingCorruptAndForgetRun(t *testing.T) {
	repo, _, task := makeRepoFixture(t)
	svc, _, runsDir := newIsolatedCatalogService(t)
	ctx := t.Context()

	keep, err := svc.Init(ctx, InitRequest{Repo: repo, Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := svc.Init(ctx, InitRequest{Repo: repo, Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone.RunDir); err != nil {
		t.Fatal(err)
	}

	// 放一个损坏的 run.json，确认不会拖垮整个 ListRuns。
	corruptDir := filepath.Join(runsDir, "corrupt-run")
	if err := os.MkdirAll(corruptDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corruptDir, "run.json"), []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := svc.ListRuns(ctx, ListRunsRequest{IncludeMissing: true})
	if err != nil {
		t.Fatalf("ListRuns should tolerate missing/corrupt runs, got err: %v", err)
	}
	var sawMissing, sawCorrupt bool
	for _, r := range res.Runs {
		if normalizeCatalogPath(r.RunDir) == normalizeCatalogPath(gone.RunDir) {
			if !r.Missing || r.StatusBucket != BucketMissing {
				t.Fatalf("expected missing run summary, got %+v", r)
			}
			sawMissing = true
		}
		if normalizeCatalogPath(r.RunDir) == normalizeCatalogPath(corruptDir) {
			if r.Error == nil {
				t.Fatalf("expected error field on corrupt run, got %+v", r)
			}
			sawCorrupt = true
		}
	}
	if !sawMissing || !sawCorrupt {
		t.Fatalf("missing=%v corrupt=%v in %+v", sawMissing, sawCorrupt, res.Runs)
	}

	// ForgetRun 仅从索引移除，不删磁盘目录。
	if _, err := svc.ForgetRun(keep.RunDir); err != nil {
		t.Fatalf("ForgetRun failed: %v", err)
	}
	if _, err := os.Stat(keep.RunDir); err != nil {
		t.Fatalf("ForgetRun must not delete run directory on disk: %v", err)
	}
}

func TestCatalogDirScanRespectsDepthWorktreeAndSymlink(t *testing.T) {
	svc, _, runsDir := newIsolatedCatalogService(t)
	ctx := t.Context()

	// 1. 深度 1 有效运行 + 内部 worktree 含假 run.json（绝不能被递归发现）。
	validDir := filepath.Join(runsDir, "top-run")
	nestedWorktree := filepath.Join(validDir, "worktree", "sub")
	if err := os.MkdirAll(nestedWorktree, 0o700); err != nil {
		t.Fatal(err)
	}
	validSnap := workbenchSnapshot{
		Run: workflow.Run{SchemaVersion: workflow.RunSchemaVersion, Mode: "workbench", Stage: workflow.Intake, Brief: "top"},
	}
	_ = writeAtomicJSON(filepath.Join(validDir, "run.json"), validSnap)
	_ = writeAtomicJSON(filepath.Join(nestedWorktree, "run.json"), validSnap)

	// 2. 深度 3（超限，不应发现）。
	deepDir := filepath.Join(runsDir, "a", "b", "c-deep")
	if err := os.MkdirAll(deepDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = writeAtomicJSON(filepath.Join(deepDir, "run.json"), validSnap)

	// 3. 符号链接目录（环境允许时测试必须跳过）。
	outside := t.TempDir()
	_ = writeAtomicJSON(filepath.Join(outside, "run.json"), validSnap)
	linkPath := filepath.Join(runsDir, "sym-run")
	_ = os.Symlink(outside, linkPath)

	src := DirScanSource{RootsFn: func(ListRunsRequest) []string { return []string{runsDir} }}
	found, err := src.Discover(ctx, ListRunsRequest{})
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}
	if len(found) != 1 || normalizeCatalogPath(found[0].RunDir) != normalizeCatalogPath(validDir) {
		t.Fatalf("expected only top-run, got %+v", found)
	}
	_ = svc
}

func TestCatalogCorruptIndexReturnsEvidenceErrorWithoutOverwrite(t *testing.T) {
	svc, cfgDir, _ := newIsolatedCatalogService(t)
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	idxPath := filepath.Join(cfgDir, runIndexFileName)
	badRaw := []byte("{corrupt-index-content")
	if err := os.WriteFile(idxPath, badRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.GetSettings(); err == nil {
		t.Fatalf("expected GetSettings to fail on corrupt index")
	} else {
		var appE *AppError
		if !isAppError(err, &appE) || appE.Code != "evidence" {
			t.Fatalf("expected evidence error, got %+v", err)
		}
	}
	if _, err := svc.ListRuns(context.Background(), ListRunsRequest{}); err == nil {
		t.Fatalf("expected ListRuns to fail on corrupt index")
	}
	after, err := os.ReadFile(idxPath)
	if err != nil || string(after) != string(badRaw) {
		t.Fatalf("corrupt index must not be silently overwritten: got %q err=%v", string(after), err)
	}
}

func TestSuggestRunDirFeedsInitDirectlyAndNestedExplicitOutDir(t *testing.T) {
	repo, _, task := makeRepoFixture(t)
	svc, _, runsDir := newIsolatedCatalogService(t)
	ctx := t.Context()

	// 确保默认运行根目录及仓库子目录均不存在，复现首次对新仓库新建任务的真实场景。
	if _, err := os.Stat(runsDir); !os.IsNotExist(err) {
		t.Fatalf("expected fresh non-existent runsDir %q, got err=%v", runsDir, err)
	}

	// Case A: SuggestRunDir 返回的建议路径直接传给 Init.OutDir 必须成功。
	sugg, err := svc.SuggestRunDir(ctx, SuggestRunDirRequest{Repo: repo})
	if err != nil {
		t.Fatalf("SuggestRunDir failed: %v", err)
	}
	v1, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: sugg.RunDir, Task: &task})
	if err != nil {
		t.Fatalf("Init with SuggestRunDir.RunDir (%q) failed: %v", sugg.RunDir, err)
	}
	if normalizeCatalogPath(v1.RunDir) != normalizeCatalogPath(sugg.RunDir) {
		t.Fatalf("expected run dir %q, got %q", sugg.RunDir, v1.RunDir)
	}

	// Case B: 显式传入多层不存在的父目录也应自动创建。
	nestedOut := filepath.Join(t.TempDir(), "lvl1", "lvl2", "run-a")
	v2, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: nestedOut, Task: &task})
	if err != nil {
		t.Fatalf("Init with nested non-existent OutDir (%q) failed: %v", nestedOut, err)
	}
	if normalizeCatalogPath(v2.RunDir) != normalizeCatalogPath(nestedOut) {
		t.Fatalf("expected nested run dir %q, got %q", nestedOut, v2.RunDir)
	}

	// Case C: 安全边界 —— 指向源仓库内部的不存在多层目录必须被拒绝，且绝不能在仓库内建目录。
	ghostParent := filepath.Join(repo, "ghost-parent")
	insideOut := filepath.Join(ghostParent, "run-inside")
	if _, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: insideOut, Task: &task}); err == nil {
		t.Fatalf("expected Init to reject OutDir inside repo %q", insideOut)
	} else {
		var appE *AppError
		if !isAppError(err, &appE) || appE.Code != "input" || appE.SuggestedAction != ActionFixInput {
			t.Fatalf("unexpected error classification: %+v", err)
		}
	}
	if _, err := os.Stat(ghostParent); !os.IsNotExist(err) {
		t.Fatalf("must not create directory inside repo before overlap check, got stat err=%v", err)
	}

	// Case D: 祖先路径是普通文件时必须返回 input 错误。
	tmpFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(tmpFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileAncestorOut := filepath.Join(tmpFile, "sub", "run")
	if _, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: fileAncestorOut, Task: &task}); err == nil {
		t.Fatalf("expected Init to reject OutDir under regular file %q", fileAncestorOut)
	} else {
		var appE *AppError
		if !isAppError(err, &appE) || appE.Code != "input" {
			t.Fatalf("unexpected error classification for file ancestor: %+v", err)
		}
	}
}

func isAppError(err error, target **AppError) bool {
	appE, ok := err.(*AppError)
	if ok && target != nil {
		*target = appE
	}
	return ok
}
