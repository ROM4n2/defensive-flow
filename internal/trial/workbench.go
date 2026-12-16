package trial

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// AttemptExecution 表示工作台单轮执行（Builder 编辑提交 + 独立 Verifier 验收）的结构化结果。
type AttemptExecution struct {
	Key           workflow.Key    `json:"key"`
	Source        string          `json:"source"`
	Candidate     string          `json:"candidate,omitempty"`
	Report        workflow.Report `json:"report,omitempty"`
	ResultHash    string          `json:"result_sha256,omitempty"`
	DiagnosticLog string          `json:"diagnostic_log,omitempty"`
	StopReason    string          `json:"stop_reason,omitempty"`
}

// RepoHead 表示对本地 Git 仓库当前 HEAD、洁净状态与可编辑普通 Go 文件的只读探测结果。
type RepoHead struct {
	Root      string   `json:"root"`
	Branch    string   `json:"branch"`
	HeadSHA   string   `json:"head_sha"`
	Clean     bool     `json:"clean"`
	EditPaths []string `json:"edit_paths"`
	HasGoMod  bool     `json:"has_go_mod"`
}

// InspectRepoHead 只读探测目标仓库的 HEAD、洁净度与已跟踪普通非测试 .go 文件列表。
func InspectRepoHead(ctx context.Context, repo string) (RepoHead, error) {
	if err := checkGitEnv(); err != nil {
		return RepoHead{}, err
	}
	dir, err := canonical(repo)
	if err != nil {
		return RepoHead{}, err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return RepoHead{}, fmt.Errorf("expected repository directory")
	}
	revInfo, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--symbolic-full-name", "HEAD")
	if err != nil {
		return RepoHead{}, err
	}
	rawTop, branch, ok := strings.Cut(revInfo, "\n")
	if !ok {
		return RepoHead{}, fmt.Errorf("missing repository head")
	}
	top, err := canonical(rawTop)
	if err != nil {
		return RepoHead{}, err
	}
	headSHA, err := git(ctx, top, "rev-parse", "HEAD")
	if err != nil || !sha.MatchString(headSHA) {
		return RepoHead{}, fmt.Errorf("invalid repository HEAD: %w", err)
	}
	status, err := git(ctx, top, "status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return RepoHead{}, err
	}
	tree, err := git(ctx, top, "ls-tree", "-r", "-z", headSHA)
	if err != nil {
		return RepoHead{}, err
	}
	var editPaths []string
	var hasGoMod bool
	for _, entry := range strings.Split(tree, "\x00") {
		if entry == "" {
			continue
		}
		meta, path, ok := strings.Cut(entry, "\t")
		if !ok || !strings.HasPrefix(meta, "100644 blob ") {
			continue
		}
		if path == "go.mod" {
			hasGoMod = true
			continue
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") && fs.ValidPath(path) && !strings.ContainsAny(path, "\\:\n\r\t") {
			editPaths = append(editPaths, path)
		}
	}
	slices.Sort(editPaths)
	return RepoHead{
		Root:      top,
		Branch:    branch,
		HeadSHA:   headSHA,
		Clean:     status == "",
		EditPaths: editPaths,
		HasGoMod:  hasGoMod,
	}, nil
}

// OpenWorkspace 跨进程/跨调用恢复工作树元数据，并严格校验源仓库与 Builder 分支洁净度。
func OpenWorkspace(ctx context.Context, out, parentSHA string, nextRound int) (*Workspace, error) {
	if err := checkGitEnv(); err != nil {
		return nil, err
	}
	if !sha.MatchString(parentSHA) || nextRound < 1 || nextRound > 2 {
		return nil, fmt.Errorf("invalid workspace resume parameters")
	}
	outDir, err := canonical(out)
	if err != nil {
		return nil, err
	}
	data, err := regular(outDir, "workspace.local.json")
	if err != nil {
		return nil, err
	}
	var w Workspace
	if err := decode(data, &w); err != nil {
		return nil, err
	}
	if !identifier.MatchString(w.RunID) || !sha.MatchString(w.Task.BaseSHA) || w.Out != outDir || w.Source == "" || w.Common == "" || w.Branch == "" || w.Root == "" || w.Builder == "" {
		return nil, fmt.Errorf("invalid workspace metadata")
	}
	if overlap(w.Root, w.Out) || overlap(w.Source, w.Out) || overlap(w.Source, w.Root) {
		return nil, fmt.Errorf("overlapping workspace paths")
	}
	w.parent = parentSHA
	w.round = nextRound
	if err := w.checkSource(ctx); err != nil {
		return nil, err
	}
	if err := w.check(ctx, w.Builder, w.parent, "refs/heads/codex/trial-"+w.RunID, true); err != nil {
		return nil, err
	}
	if parentSHA != w.Task.BaseSHA {
		if err := expect(ctx, w.Source, "M\x00"+w.Task.EditPath+"\x00", "diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", w.Task.BaseSHA, parentSHA); err != nil {
			return nil, err
		}
		if err := expect(ctx, w.Source, "", "diff", "--summary", w.Task.BaseSHA, parentSHA); err != nil {
			return nil, err
		}
	}
	return &w, nil
}

// ExecuteAttempt 按严格顺序执行单轮工作台步骤：核对洁净 -> Builder 编辑提交 -> 独立 detached 验收 -> 复读证据。
func (w *Workspace) ExecuteAttempt(ctx context.Context, b Builder, key workflow.Key, source, feedback string) (AttemptExecution, error) {
	res := AttemptExecution{Key: key, Source: source}
	if err := checkGitEnv(); err != nil {
		res.StopReason = "git"
		return res, err
	}
	if key.RunID != w.RunID || len(key.SpecSHA256) != 64 || key.Attempt != w.round || key.Attempt < 1 || key.Attempt > 2 {
		res.StopReason = "input"
		return res, fmt.Errorf("invalid attempt key")
	}
	if source == "seed" {
		if key.Attempt != 1 || w.Task.SeedSHA == "" || w.parent != w.Task.SeedSHA {
			res.StopReason = "git"
			return res, fmt.Errorf("expected seed candidate for round 1")
		}
		if key.Candidate != "" && key.Candidate != w.parent {
			res.StopReason = "git"
			return res, fmt.Errorf("seed candidate mismatch")
		}
		key.Candidate = w.parent
	} else {
		if source != "claude" && source != "codex" {
			res.StopReason = "executor"
			return res, fmt.Errorf("unknown builder source: %q", source)
		}
		if b == nil || b.Source() != source {
			res.StopReason = "executor"
			return res, fmt.Errorf("missing or mismatched builder")
		}
		if err := w.checkSource(ctx); err != nil {
			res.StopReason = ctxStopReason(ctx, "git")
			return res, err
		}
		if err := w.check(ctx, w.Builder, w.parent, "refs/heads/codex/trial-"+w.RunID, true); err != nil {
			res.StopReason = ctxStopReason(ctx, "git")
			return res, err
		}
		var logFile *os.File
		c, logged := b.(diagnosticBuilder)
		if logged {
			logPath := filepath.Join(w.Out, fmt.Sprintf("%s-%d.local.log", source, key.Attempt))
			var err error
			logFile, err = create(logPath)
			if err != nil {
				res.StopReason = "evidence"
				return res, err
			}
			res.DiagnosticLog = logPath
			c.setDiagnostic(logFile)
		}
		editErr := b.Edit(ctx, w.Builder, w.Task, feedback)
		if logFile != nil {
			c.setDiagnostic(nil)
			if closeErr := errors.Join(logFile.Sync(), logFile.Close()); closeErr != nil {
				res.StopReason = "evidence"
				return res, errors.Join(closeErr, editErr)
			}
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			res.StopReason = "cancelled"
			return res, ctx.Err()
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			res.StopReason = "timeout"
			return res, ctx.Err()
		}
		if logged && c.version() != "" {
			if err := saveJSON(filepath.Join(w.Out, fmt.Sprintf("%s-%d.json", source, key.Attempt)), c.version()); err != nil {
				res.StopReason = "evidence"
				return res, errors.Join(err, editErr)
			}
		}
		if editErr != nil {
			res.StopReason = "executor"
			return res, editErr
		}
		status, err := git(ctx, w.Builder, "status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all")
		if err != nil {
			res.StopReason = ctxStopReason(ctx, "git")
			return res, err
		}
		if status == "" {
			res.StopReason = "executor"
			return res, fmt.Errorf("builder returned no edit")
		}
		candidate, err := w.Commit(ctx, w.parent)
		if err != nil {
			res.StopReason = ctxStopReason(ctx, "git")
			return res, err
		}
		key.Candidate = candidate
	}
	res.Key = key
	res.Candidate = key.Candidate

	report, verifyErr := w.Verify(ctx, key)
	if errors.Is(ctx.Err(), context.Canceled) {
		res.StopReason = "cancelled"
		return res, ctx.Err()
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && verifyErr != nil {
		res.StopReason = "timeout"
		return res, ctx.Err()
	}
	if verifyErr != nil {
		res.StopReason = "evidence"
		return res, verifyErr
	}
	checked, hash, err := readResult(w.Out, key, w.Task.Package, w.Task.Test)
	if err != nil || report != checked {
		res.StopReason = "evidence"
		return res, errors.Join(err, fmt.Errorf("report changed"))
	}
	res.Report = checked
	res.ResultHash = hash
	if checked.Outcome == "blocked" {
		res.StopReason = checked.Reason
	}
	return res, nil
}

func ctxStopReason(ctx context.Context, fallback string) string {
	if errors.Is(ctx.Err(), context.Canceled) {
		return "cancelled"
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout"
	}
	return fallback
}
