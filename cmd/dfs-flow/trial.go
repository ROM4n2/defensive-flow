package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/trial"
	"io"
	"os"
	"path/filepath"
)

func runTrial(args []string, out io.Writer, b trial.Builder) error {
	var o trial.Options
	flags := flag.NewFlagSet("trial", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&o.Repo, "repo", "", "repository")
	flags.StringVar(&o.Spec, "spec", "", "confirmed task")
	flags.StringVar(&o.Confirm, "confirm", "", "task sha256")
	flags.StringVar(&o.Out, "out", "", "new directory")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if flags.NArg() != 0 || flags.NFlag() != 4 || o.Repo == "" || o.Spec == "" || o.Confirm == "" || o.Out == "" {
		return errors.New("usage: trial --repo REPO --spec TASK --confirm SHA256 --out NEW_DIR")
	}
	r, e := trial.Run(context.Background(), o, b)
	if r.RunID == "" {
		return e
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return errors.Join(e, err)
	}
	_, err = fmt.Fprintf(out, "阶段：%s | 停止原因：%s | 候选：%s\n运行记录：%s\n保留工作树：%s\n验收日志：%s\n", r.Stage, r.StopReason, r.Candidate, filepath.Join(o.Out, "run.json"), filepath.Join(home, ".codex", "worktrees", "trial-"+r.RunID), filepath.Join(o.Out, "attempts"))
	return errors.Join(e, err)
}
