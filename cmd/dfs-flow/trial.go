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

const trialUsage = "trial --repo REPO --spec TASK --confirm SHA256 --out NEW_DIR [--builder claude|codex] (default: claude)"

func parseTrial(args []string) (trial.Options, trial.Builder, error) {
	var o trial.Options
	flags := flag.NewFlagSet("trial", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := "claude"
	seen := false
	flags.Func("builder", "claude or codex", func(value string) error {
		if seen || (value != "claude" && value != "codex") {
			return errors.New("expected a single claude or codex selection")
		}
		seen = true
		name = value
		return nil
	})
	flags.StringVar(&o.Repo, "repo", "", "repository")
	flags.StringVar(&o.Spec, "spec", "", "confirmed task")
	flags.StringVar(&o.Confirm, "confirm", "", "task sha256")
	flags.StringVar(&o.Out, "out", "", "new directory")
	if e := flags.Parse(args); e != nil {
		return o, nil, e
	}
	if flags.NArg() != 0 || o.Repo == "" || o.Spec == "" || o.Confirm == "" || o.Out == "" {
		return o, nil, errors.New("usage: " + trialUsage)
	}
	if name == "codex" {
		return o, &trial.Codex{}, nil
	}
	return o, &trial.Claude{}, nil
}

func runTrial(args []string, out io.Writer, b trial.Builder) error {
	o, selected, err := parseTrial(args)
	if err != nil {
		return err
	}
	if b == nil {
		b = selected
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
