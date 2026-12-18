package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func main() {
	if err := execute(os.Args[1:], os.Stdout); err != nil {
		var silent silentExitError
		if !errors.As(err, &silent) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

func execute(args []string, out io.Writer) error {
	return executeWithService(args, out, app.NewService(nil))
}

func executeWithService(args []string, out io.Writer, svc *app.Service) error {
	return executeWithContext(context.Background(), args, out, svc)
}

func executeWithContext(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	const usage = "usage: dfs-flow demo [--out NEW_DIR] | dfs-flow status [--json] RUN_PATH | dfs-flow " + trialUsage + " | dfs-flow " + wbUsage
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if svc == nil {
		svc = app.NewService(nil)
	}
	switch args[0] {
	case "trial":
		return runTrial(args[1:], out, nil)
	case "wb":
		return runWorkbenchCLI(ctx, args[1:], out, svc)
	case "demo":
		fs := flag.NewFlagSet("demo", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		dir := fs.String("out", "", "new output directory")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New(usage)
		}
		return demo(*dir, out)
	case "status":
		fs := flag.NewFlagSet("status", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		asJSON := fs.Bool("json", false, "emit JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(usage)
		}
		return status(fs.Arg(0), *asJSON, out, svc)
	default:
		return errors.New(usage)
	}
}

func demo(dir string, out io.Writer) error {
	r := workflow.NewDemo("完善排序函数", "空输入保留空结果")
	steps := []func() error{
		r.Confirm,
		func() error { return r.RecordPlan("使用稳定排序", "覆盖空输入并独立验收候选") },
		func() error { return r.Submit("demo-candidate-1") },
		func() error { return r.Verdict("demo-candidate-1", false, "模拟：空输入用例未通过") },
		func() error { return r.Submit("demo-candidate-2") },
		func() error { return r.Verdict("demo-candidate-2", true, "模拟：空输入用例通过") },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}

	var err error
	if dir == "" {
		dir, err = os.MkdirTemp("", "dfs-flow-demo-")
	} else {
		dir, err = filepath.Abs(dir)
		if err == nil {
			err = os.Mkdir(dir, 0o700)
		}
	}
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "run.json")
	content, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(content, '\n'), 0o600); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "模拟流程：第一份候选被拒，第二份候选通过。\n运行记录：%s\n", path)
	return err
}

func status(path string, asJSON bool, out io.Writer, svc *app.Service) error {
	view, err := svc.Inspect(path)
	if err != nil {
		return err
	}
	switch {
	case view.SchemaVersion == 3 && view.Mode == "workbench":
		if asJSON {
			return json.NewEncoder(out).Encode(view)
		}
		_, err = fmt.Fprintf(out, "模式：工作台 | 阶段：%s | 闸门：%s | 候选：%s | 轮次：%d/%d | 锁：%v | 停止原因：%s\n",
			view.Stage, view.Gate, view.Candidate, view.Progress.AttemptCount, view.Progress.AttemptLimit, view.Lock.Held, view.StopReason)
		return err
	case view.SchemaVersion == 2 && view.Mode == "trial":
		if asJSON {
			return json.NewEncoder(out).Encode(view.Run)
		}
		_, err = fmt.Fprintf(out, "模式：试点 | 阶段：%s | 候选：%s | 轮次：%d | 停止原因：%s\n", view.Stage, view.Candidate, len(view.Attempts), view.StopReason)
		return err
	case view.SchemaVersion == 1 && view.Mode == "simulation":
		if asJSON {
			return json.NewEncoder(out).Encode(view.Run)
		}
		_, err = fmt.Fprintf(out, "模式：模拟 | 阶段：%s | 候选：%s | 事件：%d\n", view.Stage, view.Candidate, len(view.Events))
		return err
	default:
		return errors.New("unsupported run record")
	}
}
