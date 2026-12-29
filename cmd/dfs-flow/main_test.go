package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	tempRoot, err := os.MkdirTemp("", "dfs-flow-cli-test-*")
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

func TestLegacyCommandsRejectedWithUsage(t *testing.T) {
	for _, cmd := range []string{"demo", "trial", "status"} {
		var out bytes.Buffer
		err := execute([]string{cmd}, &out)
		if err == nil || !strings.Contains(err.Error(), "usage: dfs-flow wb ") {
			t.Fatalf("expected usage error for legacy command %q, got %v", cmd, err)
		}
	}
}
