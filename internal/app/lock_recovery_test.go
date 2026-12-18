package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRunLockRecoveryDoesNotDeleteReplacement(t *testing.T) {
	svc, dir, _ := newLockTestRun(t)
	dead := func(_ int) (bool, bool) { return false, true }
	svc.processAlive = dead
	first := NewService(nil)
	first.processAlive = dead
	writeLockRecord(t, dir, lockRecord{PID: 4321, Host: svc.currentHost(), LockID: "stale"})
	checked, resume, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	first.beforeLockUnlink = func() {
		close(checked)
		<-resume
	}
	go func() {
		_, err := first.Unlock(context.Background(), UnlockRequest{RunDir: dir})
		done <- err
	}()
	defer func() {
		select {
		case <-resume:
		default:
			close(resume)
		}
	}()
	select {
	case <-checked:
	case err := <-done:
		t.Fatalf("first recovery did not reach unlink: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("first recovery did not reach unlink")
	}

	second, err := svc.Unlock(context.Background(), UnlockRequest{RunDir: dir})
	if err == nil && second.Unlocked {
		// Old code lands here: B removes stale, a writer takes the now-free
		// path, then A resumes with an already-validated stale snapshot.
		release, err := svc.acquireRunLock(dir, "test", "replacement")
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		close(resume)
		<-done
		if _, err := os.Stat(filepath.Join(dir, "run.lock")); os.IsNotExist(err) {
			t.Fatal("first recovery deleted the replacement writer's lock")
		}
		t.Fatal("the second recovery entered the single-writer critical section")
	}
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Code != "run_locked" || !appErr.Retryable {
		t.Fatalf("second recovery must report contention: %+v, %v", second, err)
	}
	close(resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	release, err := svc.acquireRunLock(dir, "test", "replacement")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if got := svc.inspectLockFile(dir); got.Operation != "replacement" {
		t.Fatalf("replacement lock missing: %+v", got)
	}
}

func TestRunLockProcessExitReleasesGuard(t *testing.T) {
	svc, dir, _ := newLockTestRun(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, exe, "-test.run=^TestRunLockGuardChild$")
	child.Env = append(os.Environ(), "DFS_FLOW_LOCK_TEST_DIR="+dir)
	ready, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	child.Stderr = &stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})
	if scanner := bufio.NewScanner(ready); !scanner.Scan() || scanner.Text() != "locked" {
		_ = child.Wait()
		t.Fatalf("child never acquired lock: %s", stderr.String())
	}
	path := filepath.Join(dir, "run.lock")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Even if PID probing is wrong, force cannot break the live process's OS lock.
	svc.processAlive = func(_ int) (bool, bool) { return false, true }
	if _, err := svc.Unlock(ctx, UnlockRequest{RunDir: dir, Force: true, Reason: "test recovery"}); err == nil {
		t.Fatal("forced recovery interrupted the actual writer")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("active lock changed: %q, %v", after, err)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	svc.processAlive = nil
	if result, err := svc.Unlock(ctx, UnlockRequest{RunDir: dir}); err != nil || !result.Unlocked {
		t.Fatalf("cannot recover after process exit: %+v, %v", result, err)
	}
	release, err := svc.acquireRunLock(dir, "test", "replacement")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	payload, err := os.ReadFile(path)
	var rec lockRecord
	if err != nil || json.Unmarshal(payload, &rec) != nil || rec.PID != os.Getpid() {
		t.Fatalf("replacement lock invalid: %s, %v", payload, err)
	}
}

func TestRunLockGuardChild(t *testing.T) {
	dir := os.Getenv("DFS_FLOW_LOCK_TEST_DIR")
	if dir == "" {
		return
	}
	release, err := NewService(nil).acquireRunLock(dir, "test", "child")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	fmt.Println("locked")
	time.Sleep(time.Minute) // Parent kills this process after observing real contention.
}
