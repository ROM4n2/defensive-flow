package trial

import (
	"context"
	"errors"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var argv = []string{"go", "test", "-count=1", "-json", "./..."}

func runTests(ctx context.Context, dir string, out, errout *os.File) (*int, string) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	bin := argv[0]
	if resolved, err := lookupCached(bin); err == nil {
		bin = resolved
	}
	c := exec.CommandContext(ctx, bin, argv[1:]...)
	c.Dir = dir
	c.Stdout = out
	c.Stderr = errout
	c.Env = append(c.Environ(), "GOWORK=off", "GOFLAGS=", "GOENV=off", "GOTOOLCHAIN=local", "GOPROXY=off")
	err := c.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, "timeout"
	}
	if ctx.Err() != nil || c.ProcessState == nil || !c.ProcessState.Exited() {
		return nil, "process"
	}
	code := c.ProcessState.ExitCode()
	if err != nil && code != 1 {
		return &code, "process"
	}
	return &code, ""
}

func (w *Workspace) Verify(ctx context.Context, k workflow.Key) (workflow.Report, error) {
	var zero workflow.Report
	path := fmt.Sprintf("attempts/%d/result.json", k.Attempt)
	dir := filepath.Dir(filepath.Join(w.Out, path))
	if e := os.MkdirAll(filepath.Join(w.Out, "attempts"), 0700); e != nil {
		return zero, e
	}
	if e := os.Mkdir(dir, 0700); e != nil {
		return zero, e
	}
	tree, e := w.Checkout(ctx, k)
	if e != nil {
		return zero, e
	}
	r := result{Key: k, Package: w.Task.Package, Test: w.Task.Test, Argv: argv, Tree: filepath.Base(tree), Before: k.Candidate, CleanBefore: true, Stdout: "stdout.log", Stderr: "stderr.log"}
	stdout, e := create(filepath.Join(dir, r.Stdout))
	if e != nil {
		return zero, e
	}
	stderr, e := create(filepath.Join(dir, r.Stderr))
	if e != nil {
		return zero, errors.Join(e, stdout.Close())
	}
	r.Start = time.Now().UTC()
	r.Code, r.Fault = runTests(ctx, tree, stdout, stderr)
	r.End = time.Now().UTC()
	if e = errors.Join(stdout.Sync(), stderr.Sync(), stdout.Close(), stderr.Close()); e != nil {
		return zero, e
	}
	r.After, e = git(ctx, tree, "rev-parse", "HEAD")
	r.CleanAfter = e == nil && w.CheckClean(ctx, tree, k.Candidate) == nil && w.checkSource(ctx) == nil
	if !r.CleanAfter && r.Fault == "" {
		r.Fault = "drift"
	}
	out, e := regular(dir, r.Stdout)
	if e != nil {
		return zero, e
	}
	errout, e := regular(dir, r.Stderr)
	if e != nil {
		return zero, e
	}
	r.OutHash = sum(out)
	r.ErrHash = sum(errout)
	r.Assessment = r.assess(out)
	if e = saveJSON(filepath.Join(dir, "result.json"), r); e != nil {
		return zero, e
	}
	report, _, e := readResult(w.Out, k, w.Task.Package, w.Task.Test)
	return report, e
}
