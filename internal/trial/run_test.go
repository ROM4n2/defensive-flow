package trial

import (
	"context"
	"encoding/json"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type edit func(context.Context, string, workflow.Task, string) error

func (f edit) Edit(c context.Context, d string, q workflow.Task, s string) error {
	return f(c, d, q, s)
}
func options(t *testing.T, seed bool) (Options, workflow.Task) {
	d, out, q := fixture(t)
	return optionsForRepo(t, d, out, q, seed)
}
func optionsForRepo(t *testing.T, d, out string, q workflow.Task, seed bool) (Options, workflow.Task) {
	t.Helper()
	if !seed {
		q.SeedSHA = ""
	}
	b, e := json.Marshal(q)
	must(t, e)
	path := filepath.Join(filepath.Dir(d), "task.json")
	must(t, os.WriteFile(path, b, 0600))
	return Options{Repo: d, Spec: path, Confirm: sum(b), Out: out}, q
}
func TestLoop(t *testing.T) {
	// Share only the immutable fixture template. Each scenario gets its own
	// repository (including object files), profile, task and run directory.
	template, _, task := fixture(t)
	for _, tc := range []struct {
		name string
		seed bool
	}{
		{name: "with-seed", seed: true},
		{name: "without-seed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("USERPROFILE", root)
			t.Setenv("HOME", root)
			d := filepath.Join(root, "repo")
			must(t, os.CopyFS(d, os.DirFS(template)))
			o, q := optionsForRepo(t, d, filepath.Join(root, "out"), task, tc.seed)
			calls := 0
			r, e := Run(t.Context(), o, edit(func(_ context.Context, dir string, task workflow.Task, msg string) error {
				calls++
				if q != task || tc.seed != strings.Contains(msg, "TestF") || strings.Contains(msg, o.Repo) {
					t.Fatal(task, msg)
				}
				put(t, dir, "p.go", fixed)
				return nil
			}))
			must(t, e)
			if r.Stage != workflow.Complete || calls != 1 {
				t.Fatal(r)
			}
			file := filepath.Join(o.Out, "run.json")
			loaded, e := Load(file)
			must(t, e)
			if loaded.Candidate != r.Candidate {
				t.Fatal(loaded)
			}
			if _, e = Run(t.Context(), o, nil); e == nil {
				t.Fatal("reuse")
			}
			put(t, o.Out, "attempts/1/result.json", "{}")
			if _, e = Load(file); e == nil {
				t.Fatal("history")
			}
		})
	}
}
func TestTwoFailures(t *testing.T) {
	o, _ := options(t, true)
	r, e := Run(t.Context(), o, edit(func(_ context.Context, dir string, _ workflow.Task, _ string) error {
		put(t, dir, "p.go", "package p\nfunc F()int{return 3}\n")
		return nil
	}))
	if e == nil || r.StopReason != "attempt_limit" {
		t.Fatal(r, e)
	}
	_, e = Load(filepath.Join(o.Out, "run.json"))
	must(t, e)
}
func TestNoDispatch(t *testing.T) {
	o, q := options(t, true)
	q.Test = "TestMissing"
	data, e := json.Marshal(q)
	must(t, e)
	put(t, filepath.Dir(o.Spec), "task.json", string(data))
	if _, e = Run(t.Context(), o, nil); e == nil {
		t.Fatal("digest")
	}
	if _, e = os.Stat(o.Out); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	o.Confirm = sum(data)
	r, e := Run(t.Context(), o, edit(func(context.Context, string, workflow.Task, string) error { t.Fatal("dispatch"); return nil }))
	if e == nil || r.StopReason != "incomplete" {
		t.Fatal(r, e)
	}
	put(t, o.Out, "run.json", "{")
	if _, e = Load(filepath.Join(o.Out, "run.json")); e == nil {
		t.Fatal("truncated")
	}
}
func TestTaskSyntax(t *testing.T) {
	_, q := options(t, true)
	b, e := json.Marshal(q)
	must(t, e)
	for _, s := range []string{string(b) + "{}", `{"brief":"x",` + string(b[1:]), `{"extra":1,` + string(b[1:]), strings.Replace(string(b), `"seed_sha"`, `"Seed_SHA"`, 1), strings.Replace(string(b), `"`+q.SeedSHA+`"`, "null", 1)} {
		if _, e := parseTask([]byte(s), sum([]byte(s))); e == nil {
			t.Fatal(s)
		}
	}
}

func (edit) Source() string { return "codex" }
