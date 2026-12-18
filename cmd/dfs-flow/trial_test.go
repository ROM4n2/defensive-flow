package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fake struct{}

func (fake) Edit(_ context.Context, d string, _ workflow.Task, _ string) error {
	return os.WriteFile(filepath.Join(d, "p.go"), []byte("package p\nconst X=1\n"), 0600)
}
func TestTrialCLI(t *testing.T) {
	var out bytes.Buffer
	for _, args := range [][]string{{"trial"}, {"trial", "--repo", "x", "extra"}, {"trial", "--command", "bad"}} {
		if execute(args, &out) == nil {
			t.Fatal(args)
		}
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	dir := filepath.Join(root, "repo")
	git := func(args ...string) string {
		bin, err := trial.GitPath()
		if err != nil {
			t.Fatalf("resolve git: %v", err)
		}
		c := exec.Command(bin, args...)
		c.Dir = dir
		data, e := c.CombinedOutput()
		if e != nil {
			t.Fatal(e, string(data))
		}
		return strings.TrimSpace(string(data))
	}
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	git("init", "-b", "main")
	git("config", "user.name", "trial")
	git("config", "user.email", "t@example.org")
	for path, s := range map[string]string{"p.go": "package p\nconst X=0\n", "p_test.go": "package p\nimport \"testing\"\nfunc TestX(t *testing.T){if X!=1{t.Fatal(X)}}\n", "go.mod": "module example.org/p\n\ngo 1.26\n"} {
		if e := os.WriteFile(filepath.Join(dir, path), []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
	}
	git("add", ".")
	git("commit", "-m", "base")
	data := fmt.Sprintf(`{"schema_version":1,"revision":"1","brief":"x","acceptance":"x","adr":"x","plan":"x","base_sha":"%s","package":"example.org/p","test":"TestX","edit_path":"p.go"}`, git("rev-parse", "HEAD"))
	spec := filepath.Join(root, "task.json")
	if e := os.WriteFile(spec, []byte(data), 0600); e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(root, "out")
	args := []string{"--repo", dir, "--spec", spec, "--confirm", fmt.Sprintf("%x", sha256.Sum256([]byte(data))), "--out", dest}
	var b trial.Builder = fake{}
	if e := runTrial(args, &out, b); e != nil {
		t.Fatal(e)
	}
	out.Reset()
	path := filepath.Join(dest, "run.json")
	if e := execute([]string{"status", "--json", path}, &out); e != nil || !strings.Contains(out.String(), `"stage":"complete"`) {
		t.Fatal(e, out.String())
	}
	if e := os.WriteFile(filepath.Join(dest, "attempts", "1", "stderr.log"), []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if execute([]string{"status", path}, &out) == nil {
		t.Fatal("tamper")
	}
}

func TestBuilderSelection(t *testing.T) {
	base := []string{"--repo", "repo", "--spec", "task", "--confirm", "digest", "--out", "out"}
	for _, name := range []string{"", "claude", "codex", "unknown"} {
		args := base
		if name != "" {
			args = append(args, "--builder", name)
		}
		_, b, e := parseTrial(args)
		if name == "unknown" {
			if e == nil {
				t.Fatal("unknown builder")
			}
			continue
		}
		if e != nil {
			t.Fatal(e)
		}
		if name == "" {
			name = "claude"
		}
		if b.Source() != name {
			t.Fatal(b.Source())
		}
	}
	if _, _, e := parseTrial(append(base, "--builder", "claude", "--builder", "codex")); e == nil {
		t.Fatal("duplicate builder")
	}
}
func (fake) Source() string { return "claude" }
