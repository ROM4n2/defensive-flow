package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

const wbUsage = "wb <repo|agents|sessions|diff|acceptance|snapshot|checkpoint|guard|handoff> [flags]"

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
	case "sessions":
		return wbSessions(args[1:], out, svc)
	case "diff":
		return wbDiff(ctx, args[1:], out, svc)
	case "acceptance":
		return wbAcceptance(ctx, args[1:], out, svc)
	case "snapshot":
		return wbSnapshot(ctx, args[1:], out, svc)
	case "checkpoint":
		return wbCheckpoint(ctx, args[1:], out, svc)
	case "guard":
		return wbGuard(args[1:], out, svc)
	case "handoff":
		return wbHandoff(ctx, args[1:], out, svc)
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

func wbSessions(args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb sessions", flag.ContinueOnError)
	repo := fs.String("repo", "", "filter by repository path")
	id := fs.String("id", "", "inspect a specific session by ID")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb sessions", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 {
		return emitWorkbenchInputError(out, "wb sessions", wantJSON || *asJSON, errors.New("usage: dfs-flow wb sessions [--repo REPO] [--id SESSION_ID] [--json]"))
	}
	if strings.TrimSpace(*id) != "" {
		view, err := svc.InspectSession(strings.TrimSpace(*id))
		return emitWorkbenchResult(out, "wb sessions", *asJSON, view, false, err, writeSessionViewText)
	}
	res, err := svc.ListSessions(*repo)
	return emitWorkbenchResult(out, "wb sessions", *asJSON, res, false, err, writeSessionsListText)
}

func wbDiff(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	fs := flag.NewFlagSet("wb diff", flag.ContinueOnError)
	repo := fs.String("repo", "", "repository path")
	fromSHA := fs.String("from", "", "base commit SHA (requires --to)")
	toSHA := fs.String("to", "", "target commit SHA (requires --from)")
	path := fs.String("path", "", "optional file filter")
	statOnly := fs.Bool("stat-only", false, "only emit file stats")
	maxBytes := fs.Int64("max-bytes", 0, "max patch bytes")
	asJSON := fs.Bool("json", false, "emit JSON")
	wantJSON, err := parseWorkbenchFlags(fs, args)
	if err != nil {
		return emitWorkbenchInputError(out, "wb diff", wantJSON || *asJSON, err)
	}
	if fs.NArg() != 0 || strings.TrimSpace(*repo) == "" {
		return emitWorkbenchInputError(out, "wb diff", wantJSON || *asJSON, errors.New("usage: dfs-flow wb diff --repo REPO [--from SHA --to SHA] [--path P] [--stat-only] [--max-bytes N] [--json]"))
	}
	hasFrom := strings.TrimSpace(*fromSHA) != ""
	hasTo := strings.TrimSpace(*toSHA) != ""
	if hasFrom != hasTo {
		return emitWorkbenchInputError(out, "wb diff", wantJSON || *asJSON, errors.New("--from 和 --to 必须同时指定"))
	}
	if hasFrom && hasTo {
		diffView, err := svc.ReadRepoDiff(ctx, app.RepoDiffRequest{
			Repo:     *repo,
			FromSHA:  strings.TrimSpace(*fromSHA),
			ToSHA:    strings.TrimSpace(*toSHA),
			Path:     *path,
			StatOnly: *statOnly,
			MaxBytes: *maxBytes,
		})
		return emitWorkbenchResult(out, "wb diff", *asJSON, diffView, false, err, writeDiffText)
	}
	wt, err := svc.ReadWorkingTreeDiff(ctx, app.WorkingTreeDiffRequest{
		Repo:     *repo,
		Path:     *path,
		StatOnly: *statOnly,
		MaxBytes: *maxBytes,
	})
	return emitWorkbenchResult(out, "wb diff", *asJSON, wt, false, err, writeWorkingTreeDiffText)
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
		if a.Diagnostic != nil {
			diagSummary := string(a.Diagnostic.State)
			if a.Diagnostic.Version != "" {
				diagSummary += " (" + a.Diagnostic.Version + ")"
			} else if a.Diagnostic.ActionableReason != "" {
				diagSummary += " (" + a.Diagnostic.ActionableReason + ")"
			}
			if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\t%s\n", a.Profile.ID, a.Profile.Protocol, a.Profile.Driver, status, detail, diagSummary); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", a.Profile.ID, a.Profile.Protocol, a.Profile.Driver, status, detail); err != nil {
			return err
		}
	}
	return nil
}

func writeSessionsListText(out io.Writer, res app.ListSessionsResult) error {
	for _, s := range res.Sessions {
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", s.ID, s.ProfileID, s.Title, s.Repo); err != nil {
			return err
		}
	}
	return nil
}

func writeSessionViewText(out io.Writer, view app.SessionView) error {
	if _, err := fmt.Fprintf(out, "会话：%s | 标题：%s | 协调者：%s | 消息数：%d | 支流数：%d\n仓库：%s\n",
		view.Session.ID, view.Session.Title, view.Session.ProfileID, len(view.Messages), len(view.Tributaries), view.Session.Repo); err != nil {
		return err
	}
	for _, t := range view.Tributaries {
		label := "无验收规约 / 未验证"
		if t.Acceptance != nil && strings.TrimSpace(t.Acceptance.Label) != "" {
			label = t.Acceptance.Label
		}
		if _, err := fmt.Fprintf(out, "支流：%s | 标题：%s | 状态：%s | 层级：%s | 验收：%s\n",
			t.ID, t.Title, t.Status, orDash(t.ConfluenceTier), label); err != nil {
			return err
		}
	}
	return nil
}

func writeDiffText(out io.Writer, diff app.DiffView) error {
	if _, err := fmt.Fprintf(out, "对比：%s (%s..%s) | 文件：%d | 截断：%v | 总字节：%d\n",
		diff.Against, diff.FromSHA, diff.ToSHA, len(diff.Files), diff.Truncated, diff.TotalBytes); err != nil {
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

func writeWorkingTreeDiffText(out io.Writer, wt app.WorkingTreeDiffResult) error {
	if _, err := fmt.Fprintf(out, "工作区：%s | 分支：%s | 文件：%d | 截断：%v | 总字节：%d\n",
		wt.Repo, wt.Branch, len(wt.Files), wt.Truncated, wt.TotalBytes); err != nil {
		return err
	}
	for _, f := range wt.Files {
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
	if wt.Patch != "" {
		if _, err := io.WriteString(out, wt.Patch); err != nil {
			return err
		}
		if !strings.HasSuffix(wt.Patch, "\n") {
			if _, err := io.WriteString(out, "\n"); err != nil {
				return err
			}
		}
	}
	return nil
}
