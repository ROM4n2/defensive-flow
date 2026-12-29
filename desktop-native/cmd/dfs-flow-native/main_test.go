package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
)

func TestMain(m *testing.M) {
	tempRoot, err := os.MkdirTemp("", "dfs-flow-native-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create test temp root: %v\n", err)
		os.Exit(1)
	}
	testHome := filepath.Join(tempRoot, "home")
	if err := os.MkdirAll(testHome, 0o700); err != nil {
		_ = os.RemoveAll(tempRoot)
		fmt.Fprintf(os.Stderr, "create test home dir: %v\n", err)
		os.Exit(1)
	}
	for _, kv := range [][2]string{
		{"HOME", testHome},
		{"USERPROFILE", testHome},
		{"DFS_FLOW_CONFIG_DIR", filepath.Join(tempRoot, "default-cfg")},
	} {
		if err := os.Setenv(kv[0], kv[1]); err != nil {
			_ = os.RemoveAll(tempRoot)
			fmt.Fprintf(os.Stderr, "set %s: %v\n", kv[0], err)
			os.Exit(1)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(tempRoot)
	os.Exit(code)
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}

func TestCloseGuardDecisions(t *testing.T) {
	var active atomic.Bool
	var prevented, opened, cancelled, closed, quitted atomic.Int32
	g := &closeGuard{
		hasActive:      active.Load,
		openConfirm:    func() { opened.Add(1) },
		cancelAndClose: func(time.Duration) bool { cancelled.Add(1); return true },
		closeResources: func() { closed.Add(1) },
		quit:           func() { quitted.Add(1) },
	}

	// 无活动步骤直接放行。
	if !g.handleCloseRequest(func() { prevented.Add(1) }) {
		t.Fatal("expected close allowed when no active steps")
	}
	if prevented.Load() != 0 || opened.Load() != 0 {
		t.Fatalf("unexpected prevent/open calls: %d/%d", prevented.Load(), opened.Load())
	}

	// 有活动步骤阻止关闭并防重入弹窗。
	active.Store(true)
	if g.handleCloseRequest(func() { prevented.Add(1) }) {
		t.Fatal("expected close prevented with active steps")
	}
	if g.handleCloseRequest(func() { prevented.Add(1) }) {
		t.Fatal("expected duplicate close prevented")
	}
	if prevented.Load() != 2 || opened.Load() != 1 {
		t.Fatalf("expected prevented=2 opened=1, got %d/%d", prevented.Load(), opened.Load())
	}

	// 继续等待复位弹窗防重入状态。
	g.cancelWait()
	if g.handleCloseRequest(func() { prevented.Add(1) }) {
		t.Fatal("expected close still prevented after cancelWait")
	}
	if opened.Load() != 2 {
		t.Fatalf("expected dialog reopen after cancelWait, opened=%d", opened.Load())
	}

	// 确认中止并关闭后执行清理并放行退出。
	g.confirmAbortAndClose(100 * time.Millisecond)
	if cancelled.Load() != 1 || closed.Load() != 1 || quitted.Load() != 1 {
		t.Fatalf("expected cancel/close/quit called once, got %d/%d/%d", cancelled.Load(), closed.Load(), quitted.Load())
	}
	if !g.handleCloseRequest(func() { prevented.Add(1) }) {
		t.Fatal("expected close allowed after confirmAbortAndClose")
	}
}

func TestRunSelfTestFullShellAndCleansTempDir(t *testing.T) {
	isolatedTmp := t.TempDir()
	cfgGuard := t.TempDir()
	t.Setenv("TMP", isolatedTmp)
	t.Setenv("TEMP", isolatedTmp)
	t.Setenv("TMPDIR", isolatedTmp)
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgGuard)

	var stdout, stderr bytes.Buffer
	code := run([]string{"--self-test"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run(--self-test) exit=%d want 0, stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var rep selfTestReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("decode self-test report: %v\nraw=%s", err, stdout.String())
	}
	if !rep.OK || len(rep.Untracked) != 0 || len(rep.OwnedWrites) != 0 {
		t.Fatalf("unexpected self-test report: %+v", rep)
	}
	if rep.StateVersion != 1 {
		t.Fatalf("report state_version=%d want 1", rep.StateVersion)
	}
	entries, err := os.ReadDir(isolatedTmp)
	if err != nil {
		t.Fatalf("read isolated temp dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected isolated temp dir empty after --self-test, leaked: %v", entries)
	}
	cfgEntries, err := os.ReadDir(cfgGuard)
	if err != nil {
		t.Fatalf("read cfg guard dir: %v", err)
	}
	if len(cfgEntries) != 0 {
		t.Fatalf("expected --self-test not to touch DFS_FLOW_CONFIG_DIR, leaked: %v", cfgEntries)
	}
}

func TestRunSelfTestWriteErrorReturnsNonZero(t *testing.T) {
	st := views.NewUIState()
	if err := seedSelfTestState(st); err != nil {
		t.Fatalf("seed self-test state: %v", err)
	}
	sh := views.NewWorkbenchShell(st, views.Actions{})
	var errBuf bytes.Buffer
	code := runSelfTest(sh, time.Now(), errWriter{}, &errBuf)
	if code != 1 {
		t.Fatalf("runSelfTest write error exit=%d want 1", code)
	}
	if !strings.Contains(errBuf.String(), "encode self-test report failed") {
		t.Fatalf("expected encode error on stderr, got %q", errBuf.String())
	}
}
