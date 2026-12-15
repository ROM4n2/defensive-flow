package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestDemoAndStatus(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new-run")
	var out bytes.Buffer
	if err := execute([]string{"demo", "--out", dir}, &out); err != nil {
		t.Fatal(err)
	}
	if err := execute([]string{"demo", "--out", dir}, &out); err == nil {
		t.Fatal("existing run was overwritten")
	}
	out.Reset()
	if err := execute([]string{"status", "--json", filepath.Join(dir, "run.json")}, &out); err != nil {
		t.Fatal(err)
	}
	var run workflow.Run
	if err := json.Unmarshal(out.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	if run.Mode != "simulation" || run.Stage != workflow.Complete || run.Candidate != "demo-candidate-2" {
		t.Fatalf("unexpected run: %+v", run)
	}
}
