package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const wbUsage = "wb <init|confirm|step|deliver|return> [flags]"

func runWorkbenchCLI(args []string, out io.Writer, svc *app.Service) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, "usage: dfs-flow "+wbUsage)
		return err
	}
	ctx := context.Background()
	switch args[0] {
	case "init":
		return wbInit(ctx, args[1:], out, svc)
	case "confirm":
		return wbConfirm(ctx, args[1:], out, svc)
	case "step":
		return wbStep(ctx, args[1:], out, svc)
	case "deliver":
		return wbDeliver(ctx, args[1:], out, svc)
	case "return":
		return wbReturn(ctx, args[1:], out, svc)
	default:
		return errors.New("usage: dfs-flow " + wbUsage)
	}
}

func wbInit(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	repo := fs.String("repo", "", "repository")
	spec := fs.String("spec", "", "task.json path")
	outDir := fs.String("out", "", "new run directory")
	builder := fs.String("builder", "claude", "claude or codex")
	brief := fs.String("brief", "", "task brief")
	acceptance := fs.String("acceptance", "", "acceptance criteria")
	adr := fs.String("adr", "", "ADR reference")
	plan := fs.String("plan", "", "plan reference")
	editPath := fs.String("edit-path", "", "editable go file")
	pkg := fs.String("package", "", "target Go package")
	testName := fs.String("test", "", "target Go test")
	baseSHA := fs.String("base-sha", "", "base commit SHA")
	seedSHA := fs.String("seed-sha", "", "optional seed commit SHA")
	revision := fs.String("revision", "1", "task revision")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *repo == "" || *outDir == "" {
		return errors.New("usage: dfs-flow wb init --repo REPO (--spec TASK | --brief ... --acceptance ... --adr ... --plan ... --edit-path ... --package ... --test ... --base-sha ...) --out NEW_DIR [--builder claude|codex] [--json]")
	}
	req := app.InitRequest{
		Repo:     *repo,
		OutDir:   *outDir,
		Builder:  *builder,
		Source:   "cli",
		SpecPath: *spec,
	}
	if *spec == "" {
		req.Task = &workflow.Task{
			SchemaVersion: 1,
			Revision:      *revision,
			Brief:         *brief,
			Acceptance:    *acceptance,
			ADR:           *adr,
			Plan:          *plan,
			BaseSHA:       *baseSHA,
			SeedSHA:       *seedSHA,
			EditPath:      *editPath,
			Package:       *pkg,
			Test:          *testName,
		}
	}
	view, err := svc.Init(ctx, req)
	if err != nil {
		return err
	}
	return writeWorkbenchOutput(out, view, *asJSON)
}

func wbConfirm(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb confirm", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "run directory")
	confirmSHA := fs.String("confirm", "", "task spec sha256")
	runNow := fs.Bool("run", false, "execute first step after confirming")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *dir == "" || *confirmSHA == "" {
		return errors.New("usage: dfs-flow wb confirm --dir RUN_DIR --confirm SHA256 [--run] [--json]")
	}
	view, err := svc.ConfirmTask(ctx, *dir, *confirmSHA)
	if err != nil {
		return err
	}
	if *runNow {
		view, err = svc.ExecuteStep(ctx, app.StepRequest{RunDir: *dir, Source: "cli"}, nil)
		if err != nil {
			return err
		}
	}
	return writeWorkbenchOutput(out, view, *asJSON)
}

func wbStep(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb step", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "run directory")
	builder := fs.String("builder", "", "optional builder check (claude|codex)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *dir == "" {
		return errors.New("usage: dfs-flow wb step --dir RUN_DIR [--builder claude|codex] [--json]")
	}
	view, err := svc.ExecuteStep(ctx, app.StepRequest{RunDir: *dir, Builder: *builder, Source: "cli"}, nil)
	if err != nil {
		return err
	}
	return writeWorkbenchOutput(out, view, *asJSON)
}

func wbDeliver(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb deliver", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "run directory")
	candidate := fs.String("candidate", "", "candidate commit SHA")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *dir == "" || *candidate == "" {
		return errors.New("usage: dfs-flow wb deliver --dir RUN_DIR --candidate SHA [--json]")
	}
	view, err := svc.ConfirmDelivery(ctx, *dir, *candidate)
	if err != nil {
		return err
	}
	return writeWorkbenchOutput(out, view, *asJSON)
}

func wbReturn(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb return", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", "", "run directory")
	candidate := fs.String("candidate", "", "candidate commit SHA")
	reason := fs.String("reason", "", "return reason")
	stop := fs.Bool("stop", false, "stop run after returning")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *dir == "" || strings.TrimSpace(*reason) == "" {
		return errors.New("usage: dfs-flow wb return --dir RUN_DIR --reason REASON [--candidate SHA] [--stop] [--json]")
	}
	current, err := svc.Inspect(*dir)
	if err != nil {
		return err
	}
	var view app.RunView
	if current.Stage == workflow.Intake && current.Gate == workflow.GateConfirmTask {
		view, err = svc.ReturnTask(ctx, *dir, *reason)
	} else {
		view, err = svc.ReturnCandidate(ctx, app.ReturnRequest{
			RunDir:    *dir,
			Candidate: *candidate,
			Reason:    *reason,
			StopAfter: *stop,
			Source:    "cli",
		})
	}
	if err != nil {
		return err
	}
	return writeWorkbenchOutput(out, view, *asJSON)
}

func writeWorkbenchOutput(out io.Writer, view app.RunView, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(view)
	}
	_, err := fmt.Fprintf(out, "模式：工作台 | 阶段：%s | 闸门：%s | 候选：%s | 轮次：%d/%d | 停止原因：%s\n运行目录：%s\n任务摘要：%s\n",
		view.Stage, view.Gate, view.Candidate, view.Progress.AttemptCount, view.Progress.AttemptLimit, view.StopReason, view.RunDir, view.SpecSHA256)
	return err
}
