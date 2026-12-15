package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func main() {
	if err := execute(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func execute(args []string, out io.Writer) error {
	const usage = "usage: dfs-flow demo [--out NEW_DIR] | dfs-flow status [--json] RUN_JSON | dfs-flow trial --repo REPO --spec TASK --confirm SHA256 --out NEW_DIR"
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	switch args[0] {
	case "trial":
		return runTrial(args[1:], out, &trial.Codex{})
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
		return status(fs.Arg(0), *asJSON, out)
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

func status(path string, asJSON bool, out io.Writer) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var run workflow.Run
	if err := json.Unmarshal(content, &run); err != nil {
		return err
	}
	if run.SchemaVersion == 2 && run.Mode == "trial" {
		run, err = trial.Load(path)
		if err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(out).Encode(run)
		}
		_, err = fmt.Fprintf(out, "模式：试点 | 阶段：%s | 候选：%s | 轮次：%d | 停止原因：%s\n", run.Stage, run.Candidate, len(run.Attempts), run.StopReason)
		return err
	}
	if run.SchemaVersion != 1 || run.Mode != "simulation" {
		return errors.New("unsupported run record")
	}
	if asJSON {
		return json.NewEncoder(out).Encode(run)
	}
	_, err = fmt.Fprintf(out, "模式：模拟 | 阶段：%s | 候选：%s | 事件：%d\n", run.Stage, run.Candidate, len(run.Events))
	return err
}
