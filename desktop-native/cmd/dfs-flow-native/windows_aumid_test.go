package main

import "testing"

func TestInitWindowsAUMIDSkippedUnderTestsAndEnv(t *testing.T) {
	if initWindowsAUMID(true) {
		t.Fatal("expected AUMID skipped when selfTest=true")
	}
	if initWindowsAUMID(false) {
		t.Fatal("expected AUMID skipped under go test")
	}
	t.Setenv("DFS_FLOW_DISABLE_AUMID", "1")
	if !shouldSkipWindowsAUMID(false) {
		t.Fatal("expected shouldSkipWindowsAUMID=true when env disabled")
	}
}
