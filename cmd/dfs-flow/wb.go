package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const wbUsage = "wb <repo|agents|list|init|plan|confirm-plan|return-plan|step|diff|logs|deliver|return|inspect|unlock> [flags]"

const repoQueryTimeout = 30 * time.Second

// silentExitError 标记 --json 模式下已向 stdout 输出结构化封套的失败，避免 main() 往 stderr 重复打印文本。
type silentExitError struct {
	err error
}

func (e silentExitError) Error() string {
	if e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e silentExitError) Unwrap() error {
	return e.err
}

type multiStringFlag []string

func (m *multiStringFlag) String() string { return strings.Join(*m, ",") }
func (m *multiStringFlag) Set(val string) error {
	*m = append(*m, val)
	return nil
}

func runWorkbenchCLI(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, "usage: dfs-flow "+wbUsage)
		return err
	}
	switch args[0] {
	case "repo":
		return wbRepo(ctx, args[1:], out, svc)
	case "agents":
		return wbAgents(ctx, args[1:], out, svc)
	case "list":
		return wbList(ctx, args[1:], out, svc)
	case "init":
		return wbInit(ctx, args[1:], out, svc)
	case "inspect":
		return wbInspect(args[1:], out, svc)
	case "plan":
		return wbPlan(ctx, args[1:], out, svc)
	case "confirm-plan":
		return wbConfirmPlan(ctx, args[1:], out, svc)
	case "return-plan":
		return wbReturnPlan(ctx, args[1:], out, svc)
	case "step":
		return wbStep(ctx, args[1:], out, svc)
	case "diff":
		return wbDiff(ctx, args[1:], out, svc)
	case "logs":
		return wbLogs(args[1:], out, svc)
	case "deliver":
		return wbDeliver(ctx, args[1:], out, svc)
	case "return":
		return wbReturn(ctx, args[1:], out, svc)
	case "unlock":
		return wbUnlock(ctx, args[1:], out, svc)
	default:
		return emitWorkbenchInputError(out, "wb", hasJSONFlag(args), errors.New("usage: dfs-flow "+wbUsage))
	}
}

func wbRepo(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb repo", flag.ContinueOnError)
	repo := fs.String("repo", "", "repository path")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb repo", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*repo) == "" {
		return emitWorkbenchInputError(out, "wb repo", wantJSON || *asJSON, errors.New("usage: dfs-flow wb repo --repo REPO [--json]"))
	}
	queryCtx, cancel := context.WithTimeout(ctx, repoQueryTimeout)
	defer cancel()
	info, err := svc.InspectRepo(queryCtx, *repo)
	return emitWorkbenchResult(out, "wb repo", *asJSON, info, false, err, writeRepoText)
}

func wbAgents(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb agents", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb agents", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 {
		return emitWorkbenchInputError(out, "wb agents", wantJSON || *asJSON, errors.New("usage: dfs-flow wb agents [--json]"))
	}
	avail := svc.ProbeAgents(ctx)
	return emitWorkbenchResult(out, "wb agents", *asJSON, avail, false, nil, writeAgentsText)
}

func wbList(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb list", flag.ContinueOnError)
	repo := fs.String("repo", "", "filter by repository path")
	var scanDirs multiStringFlag
	fs.Var(&scanDirs, "scan", "extra directory to scan for runs (repeatable)")
	includeMissing := fs.Bool("include-missing", false, "include missing entries from recent index")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb list", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 {
		return emitWorkbenchInputError(out, "wb list", wantJSON || *asJSON, errors.New("usage: dfs-flow wb list [--repo REPO] [--scan DIR]... [--include-missing] [--json]"))
	}
	res, err := svc.ListRuns(ctx, app.ListRunsRequest{
		Repo:           *repo,
		ScanDirs:       []string(scanDirs),
		IncludeMissing: *includeMissing,
	})
	return emitWorkbenchResult(out, "wb list", *asJSON, res, false, err, writeRunListText)
}

func wbInit(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb init", flag.ContinueOnError)
	repo := fs.String("repo", "", "repository")
	spec := fs.String("spec", "", "task.json path (schema_version=4)")
	outDir := fs.String("out", "", "new run directory (optional; defaults to configured runs root)")
	parentDir := fs.String("parent-dir", "", "optional parent directory when --out is omitted")
	brief := fs.String("brief", "", "task brief")
	acceptance := fs.String("acceptance", "", "acceptance criteria")
	baseSHA := fs.String("base-sha", "", "base commit SHA (default: repo HEAD)")
	revision := fs.String("revision", "1", "task revision")
	planner := fs.String("planner", "codex-cli", "planner agent profile ID")
	builder := fs.String("builder", "opencode-acp", "builder agent profile ID")
	reviewer := fs.String("reviewer", "", "optional reviewer agent profile ID (empty skips review)")
	verifyKind := fs.String("verify-kind", workflow.VerifyKindCommand, "command or go-test")
	var verifyCmd multiStringFlag
	fs.Var(&verifyCmd, "verify-cmd", "explicit verify argv element (repeatable)")
	pkg := fs.String("package", "", "target Go package (go-test mode)")
	testName := fs.String("test", "", "target Go test (go-test mode)")
	var scope multiStringFlag
	fs.Var(&scope, "scope", "allowed relative path prefix (repeatable)")
	maxAttempts := fs.Int("max-attempts", workflow.DefaultMaxAttempts, "max builder attempts")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb init", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *repo == "" {
		return emitWorkbenchInputError(out, "wb init", wantJSON || *asJSON, errors.New("usage: dfs-flow wb init --repo REPO [--out NEW_DIR | --parent-dir DIR] (--spec TASK | --brief ... --acceptance ... --planner ... --builder ... --verify-cmd ...) [--json]"))
	}
	req := app.InitRequest{
		Repo:      *repo,
		OutDir:    *outDir,
		ParentDir: *parentDir,
		Source:    "cli",
		SpecPath:  *spec,
	}
	if *spec == "" {
		req.Task = &workflow.Task{
			SchemaVersion: workflow.TaskSchemaVersion,
			Revision:      *revision,
			Brief:         *brief,
			Acceptance:    *acceptance,
			BaseSHA:       *baseSHA,
			Scope:         []string(scope),
			Verify: workflow.VerifySpec{
				Kind:    *verifyKind,
				Command: []string(verifyCmd),
				Package: *pkg,
				Test:    *testName,
			},
			Roles: workflow.RoleBindings{
				Planner:  *planner,
				Builder:  *builder,
				Reviewer: *reviewer,
			},
			MaxAttempts: *maxAttempts,
		}
	}
	view, err := svc.Init(ctx, req)
	return emitWorkbenchResult(out, "wb init", *asJSON, view, false, err, writeWorkbenchViewText)
}

func wbInspect(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb inspect", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb inspect", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" {
		return emitWorkbenchInputError(out, "wb inspect", wantJSON || *asJSON, errors.New("usage: dfs-flow wb inspect --dir RUN_DIR [--json]"))
	}
	view, err := svc.Inspect(*dir)
	return emitWorkbenchResult(out, "wb inspect", *asJSON, view, false, err, writeWorkbenchViewText)
}

func wbPlan(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb plan", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	planner := fs.String("planner", "", "optional override planner profile ID")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb plan", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" {
		return emitWorkbenchInputError(out, "wb plan", wantJSON || *asJSON, errors.New("usage: dfs-flow wb plan --dir RUN_DIR [--planner PROFILE] [--json]"))
	}
	planCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	view, err := svc.RunPlan(planCtx, app.PlanRequest{
		RunDir:          *dir,
		OverridePlanner: *planner,
		Source:          "cli",
	}, nil)
	return emitWorkbenchResult(out, "wb plan", *asJSON, view, view.RunDir != "", err, writeWorkbenchViewText)
}

func wbConfirmPlan(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb confirm-plan", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	note := fs.String("note", "", "optional human note")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb confirm-plan", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" {
		return emitWorkbenchInputError(out, "wb confirm-plan", wantJSON || *asJSON, errors.New("usage: dfs-flow wb confirm-plan --dir RUN_DIR [--note TEXT] [--json]"))
	}
	view, err := svc.ConfirmPlan(ctx, app.ConfirmPlanRequest{
		RunDir: *dir,
		Note:   *note,
		Source: "cli",
	})
	return emitWorkbenchResult(out, "wb confirm-plan", *asJSON, view, false, err, writeWorkbenchViewText)
}

func wbReturnPlan(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb return-plan", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	reason := fs.String("reason", "", "return feedback for planner")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb return-plan", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" || strings.TrimSpace(*reason) == "" {
		return emitWorkbenchInputError(out, "wb return-plan", wantJSON || *asJSON, errors.New("usage: dfs-flow wb return-plan --dir RUN_DIR --reason TEXT [--json]"))
	}
	view, err := svc.ReturnPlan(ctx, app.ReturnPlanRequest{
		RunDir: *dir,
		Reason: *reason,
		Source: "cli",
	})
	return emitWorkbenchResult(out, "wb return-plan", *asJSON, view, false, err, writeWorkbenchViewText)
}

func wbStep(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb step", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	builder := fs.String("builder", "", "optional override builder profile ID")
	reviewer := fs.String("reviewer", "", "optional override reviewer profile ID")
	skipReviewer := fs.Bool("skip-reviewer", false, "skip reviewer for this attempt")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb step", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" {
		return emitWorkbenchInputError(out, "wb step", wantJSON || *asJSON, errors.New("usage: dfs-flow wb step --dir RUN_DIR [--builder PROFILE] [--reviewer PROFILE | --skip-reviewer] [--json]"))
	}
	stepCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	view, err := svc.ExecuteStep(stepCtx, app.StepRequest{
		RunDir:           *dir,
		OverrideBuilder:  *builder,
		OverrideReviewer: *reviewer,
		SkipReviewer:     *skipReviewer,
		Source:           "cli",
	}, nil)
	return emitWorkbenchResult(out, "wb step", *asJSON, view, view.RunDir != "", err, writeWorkbenchViewText)
}

func wbDiff(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb diff", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	attempt := fs.Int("attempt", 0, "attempt number")
	candidate := fs.String("candidate", "", "candidate commit SHA")
	against := fs.String("against", "base", "base or prev")
	path := fs.String("path", "", "optional file filter")
	statOnly := fs.Bool("stat-only", false, "only emit file stats")
	maxBytes := fs.Int64("max-bytes", 0, "max patch bytes")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb diff", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" {
		return emitWorkbenchInputError(out, "wb diff", wantJSON || *asJSON, errors.New("usage: dfs-flow wb diff --dir RUN_DIR [--attempt N | --candidate SHA] [--against base|prev] [--path P] [--stat-only] [--max-bytes N] [--json]"))
	}
	diffView, err := svc.ReadCandidateDiff(ctx, app.DiffRequest{
		RunDir:    *dir,
		Attempt:   *attempt,
		Candidate: *candidate,
		Against:   *against,
		Path:      *path,
		StatOnly:  *statOnly,
		MaxBytes:  *maxBytes,
	})
	return emitWorkbenchResult(out, "wb diff", *asJSON, diffView, false, err, writeDiffText)
}

func wbLogs(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb logs", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	attempt := fs.Int("attempt", 0, "attempt number (0 for latest)")
	stream := fs.String("stream", "", "stdout, stderr, or diagnostic")
	offset := fs.Int64("offset", 0, "byte offset")
	tail := fs.Int64("tail", 0, "tail bytes")
	limit := fs.Int64("limit", 0, "max bytes per read")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb logs", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" || *stream == "" {
		return emitWorkbenchInputError(out, "wb logs", wantJSON || *asJSON, errors.New("usage: dfs-flow wb logs --dir RUN_DIR [--attempt N] --stream stdout|stderr|diagnostic [--offset B | --tail B] [--limit B] [--json]"))
	}
	chunk, err := svc.ReadLog(app.LogRequest{
		RunDir:  *dir,
		Attempt: *attempt,
		Stream:  *stream,
		Offset:  *offset,
		Tail:    *tail,
		Limit:   *limit,
	})
	return emitWorkbenchResult(out, "wb logs", *asJSON, chunk, false, err, writeLogText)
}

func wbDeliver(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb deliver", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	candidate := fs.String("candidate", "", "candidate commit SHA")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb deliver", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" || *candidate == "" {
		return emitWorkbenchInputError(out, "wb deliver", wantJSON || *asJSON, errors.New("usage: dfs-flow wb deliver --dir RUN_DIR --candidate SHA [--json]"))
	}
	view, err := svc.ConfirmDelivery(ctx, *dir, *candidate)
	return emitWorkbenchResult(out, "wb deliver", *asJSON, view, false, err, writeWorkbenchViewText)
}

func wbReturn(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb return", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	candidate := fs.String("candidate", "", "candidate commit SHA")
	reason := fs.String("reason", "", "return reason")
	stop := fs.Bool("stop", false, "stop run after returning")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb return", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" || strings.TrimSpace(*reason) == "" {
		return emitWorkbenchInputError(out, "wb return", wantJSON || *asJSON, errors.New("usage: dfs-flow wb return --dir RUN_DIR --reason REASON [--candidate SHA] [--stop] [--json]"))
	}
	current, err := svc.Inspect(*dir)
	if err != nil {
		return emitWorkbenchResult(out, "wb return", *asJSON, app.RunView{}, false, err, writeWorkbenchViewText)
	}
	var view app.RunView
	if current.Stage == workflow.Plan && current.Gate == workflow.GateConfirmPlan {
		if *candidate != "" {
			return emitWorkbenchInputError(out, "wb return", *asJSON, errors.New("方案确认闸门不接受 --candidate"))
		}
		view, err = svc.ReturnPlan(ctx, app.ReturnPlanRequest{RunDir: *dir, Reason: *reason, Source: "cli"})
	} else {
		view, err = svc.ReturnCandidate(ctx, app.ReturnRequest{
			RunDir:    *dir,
			Candidate: *candidate,
			Reason:    *reason,
			StopAfter: *stop,
			Source:    "cli",
		})
	}
	return emitWorkbenchResult(out, "wb return", *asJSON, view, false, err, writeWorkbenchViewText)
}

func wbUnlock(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb unlock", flag.ContinueOnError)
	dir := fs.String("dir", "", "run directory")
	force := fs.Bool("force", false, "unlock an unknown lock after verifying its owner has stopped")
	reason := fs.String("reason", "", "reason for force unlock")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb unlock", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || *dir == "" {
		return emitWorkbenchInputError(out, "wb unlock", wantJSON || *asJSON, errors.New("usage: dfs-flow wb unlock --dir RUN_DIR [--force --reason REASON] [--json]"))
	}
	res, err := svc.Unlock(ctx, app.UnlockRequest{
		RunDir: *dir,
		Force:  *force,
		Reason: *reason,
		Source: "cli",
	})
	return emitWorkbenchResult(out, "wb unlock", *asJSON, res, res.RunDir != "", err, writeUnlockText)
}

func parseWorkbenchFlags(fs *flag.FlagSet, args []string) (bool, error) {
	fs.SetOutput(io.Discard)
	return jsonFlagIntent(fs, args), fs.Parse(args)
}

func jsonFlagIntent(fs *flag.FlagSet, args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return false
		}
		if len(arg) < 2 || arg[0] != '-' {
			return hasJSONFlag(args[i+1:])
		}
		name := strings.TrimLeft(arg, "-")
		if strings.Contains(name, "=") {
			continue
		}
		def := fs.Lookup(name)
		if def == nil {
			return hasJSONFlag(args[i+1:])
		}
		if bf, ok := def.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		i++
	}
	return false
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--json" || a == "-json" || a == "--json=true" || a == "-json=true" {
			return true
		}
	}
	return false
}

func toAppError(err error) *app.AppError {
	if err == nil {
		return nil
	}
	var ae *app.AppError
	if errors.As(err, &ae) && ae != nil {
		return app.NormalizeAppError(ae)
	}
	return app.NormalizeAppError(&app.AppError{Code: "input", Message: err.Error()})
}

func emitWorkbenchInputError(out io.Writer, command string, asJSON bool, err error) error {
	if !asJSON {
		return err
	}
	if encErr := json.NewEncoder(out).Encode(app.NewErrorEnvelope[any](command, nil, toAppError(err))); encErr != nil {
		return encErr
	}
	return silentExitError{err: err}
}

func emitWorkbenchResult[T any](out io.Writer, command string, asJSON bool, data T, hasData bool, err error, human func(io.Writer, T) error) error {
	if asJSON {
		if err != nil {
			var dataPtr *T
			if hasData {
				dataPtr = &data
			}
			if encErr := json.NewEncoder(out).Encode(app.NewErrorEnvelope(command, dataPtr, toAppError(err))); encErr != nil {
				return encErr
			}
			return silentExitError{err: err}
		}
		return json.NewEncoder(out).Encode(app.NewSuccessEnvelope(command, data))
	}
	if err != nil {
		return err
	}
	return human(out, data)
}

func writeWorkbenchViewText(out io.Writer, view app.RunView) error {
	_, err := fmt.Fprintf(out, "模式：工作台(v%d) | 阶段：%s | 闸门：%s | 候选：%s | 方案：%d | 轮次：%d/%d | 锁：%s | 停止原因：%s\n角色：planner=%s builder=%s reviewer=%s\n运行目录：%s\n任务摘要：%s\n",
		view.SchemaVersion, view.Stage, view.Gate, view.Candidate, view.Progress.PlanRevision, view.Progress.AttemptCount, view.Progress.AttemptLimit, view.Lock.Status, view.StopReason,
		view.Roles.Planner, view.Roles.Builder, view.Roles.Reviewer, view.RunDir, view.SpecSHA256)
	return err
}

func writeRepoText(out io.Writer, info app.RepoInfo) error {
	_, err := fmt.Fprintf(out, "仓库：%s\n分支：%s | HEAD：%s | 洁净：%v | go.mod：%v | 已跟踪文件：%d\n",
		info.Root, info.Branch, info.HeadSHA, info.Clean, info.HasGoMod, len(info.EditPaths))
	return err
}

func writeAgentsText(out io.Writer, avail []app.AgentAvailability) error {
	for _, a := range avail {
		status := "missing"
		detail := a.Error
		if a.Available {
			status = "ok"
			detail = a.ResolvedPath
		}
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", a.Profile.ID, a.Profile.Protocol, a.Profile.Driver, status, detail); err != nil {
			return err
		}
	}
	return nil
}

func writeRunListText(out io.Writer, res app.ListRunsResult) error {
	for _, r := range res.Runs {
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\t%s\n",
			r.StatusBucket, r.Source, r.RepoName, r.Stage, r.Brief, r.RunDir); err != nil {
			return err
		}
	}
	return nil
}

func writeDiffText(out io.Writer, diff app.DiffView) error {
	if _, err := fmt.Fprintf(out, "轮次：%d | 对比：%s (%s..%s) | 文件：%d | 截断：%v | 总字节：%d\n",
		diff.Attempt, diff.Against, diff.FromSHA, diff.ToSHA, len(diff.Files), diff.Truncated, diff.TotalBytes); err != nil {
		return err
	}
	for _, f := range diff.Files {
		if f.Binary {
			if _, err := fmt.Fprintf(out, "%s\tbinary\t%s\n", f.Status, f.Path); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(out, "%s\t+%d/-%d\t%s\n", f.Status, f.Additions, f.Deletions, f.Path); err != nil {
			return err
		}
	}
	if diff.Patch != "" {
		if _, err := io.WriteString(out, diff.Patch); err != nil {
			return err
		}
		if !strings.HasSuffix(diff.Patch, "\n") {
			if _, err := io.WriteString(out, "\n"); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeLogText(out io.Writer, chunk app.LogChunk) error {
	if _, err := fmt.Fprintf(out, "路径：%s | 偏移：%d..%d / %d | EOF：%v\n",
		chunk.Path, chunk.Offset, chunk.Next, chunk.Total, chunk.EOF); err != nil {
		return err
	}
	if chunk.Content != "" {
		if _, err := io.WriteString(out, chunk.Content); err != nil {
			return err
		}
		if !strings.HasSuffix(chunk.Content, "\n") {
			if _, err := io.WriteString(out, "\n"); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeUnlockText(out io.Writer, res app.UnlockResult) error {
	_, err := fmt.Fprintf(out, "运行目录：%s | 已解锁：%v | 强制：%v | 原锁状态：%s | 当前阶段：%s | 当前闸门：%s\n审计日志：%s\n",
		res.RunDir, res.Unlocked, res.Forced, res.Previous.Status, res.CurrentView.Stage, res.CurrentView.Gate, res.AuditLog)
	return err
}
