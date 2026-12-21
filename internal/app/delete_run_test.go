package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestForgetRunDoesNotResurrectAndDeleteRunRemovesDiskDir(t *testing.T) {
	repo, _, task := makeRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)
	ctx := t.Context()

	// 1. ForgetRun 对默认 runs 目录下的任务必须加入 hidden_runs，ListRuns 不得复活。
	r1, err := svc.Init(ctx, InitRequest{Repo: repo, Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ForgetRun(r1.RunDir); err != nil {
		t.Fatalf("ForgetRun failed: %v", err)
	}
	if _, err := os.Stat(r1.RunDir); err != nil {
		t.Fatalf("ForgetRun must keep disk dir: %v", err)
	}
	listed, err := svc.ListRuns(ctx, ListRunsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range listed.Runs {
		if normalizeCatalogPath(item.RunDir) == normalizeCatalogPath(r1.RunDir) {
			t.Fatalf("forgotten run resurrected in ListRuns: %+v", item)
		}
	}

	// 2. DeleteRun(dir, true) 必须真正删除磁盘目录并移出列表。
	r2, err := svc.Init(ctx, InitRequest{Repo: repo, Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteRun(ctx, r2.RunDir, true); err != nil {
		t.Fatalf("DeleteRun failed: %v", err)
	}
	if _, err := os.Stat(r2.RunDir); !os.IsNotExist(err) {
		t.Fatalf("expected run dir removed from disk, got err=%v", err)
	}

	// 3. 持有活锁时 DeleteRun 必须拒绝。
	r3, err := svc.Init(ctx, InitRequest{Repo: repo, Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	host, _ := os.Hostname()
	lockRaw, _ := json.Marshal(lockRecord{
		PID:       os.Getpid(),
		Host:      host,
		LockID:    "active-delete-test",
		Source:    "desktop",
		Operation: "step",
		StartedAt: time.Now().UTC(),
	})
	if err := os.WriteFile(filepath.Join(r3.RunDir, "run.lock"), lockRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteRun(ctx, r3.RunDir, true); err == nil {
		t.Fatalf("expected DeleteRun rejected when active lock is held")
	} else {
		var appE *AppError
		if !isAppError(err, &appE) || appE.Code != "run_locked" {
			t.Fatalf("expected run_locked error, got %+v", err)
		}
	}
}
