package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// TrailerTributaryID 标识 Flow 提交所属支流 ID 的确定性 Git trailer 键。
	TrailerTributaryID = "DFS-Tributary-ID"
	// TrailerAttemptID 标识 Flow 提交所属尝试 ID 的确定性 Git trailer 键。
	TrailerAttemptID = "DFS-Attempt-ID"
)

// CommitTrailer 描述写入 Git 提交尾部的单个键值对。
type CommitTrailer struct {
	Key   string
	Value string
}

// OwnershipCheckRequest 描述只读工作树归属核对的预期边界与标识。
type OwnershipCheckRequest struct {
	Repo         string
	WorktreePath string
	BranchRef    string
	StartSHA     string
	TributaryID  string
	AttemptID    string
}

// WorktreeOwnership 描述从隔离 Worktree 中只读采集到的完整 Git 归属事实。
type WorktreeOwnership struct {
	Exists           bool     `json:"exists"`
	PathMatched      bool     `json:"path_matched"`
	CommonDirMatched bool     `json:"common_dir_matched"`
	ExpectedBranch   string   `json:"expected_branch"`
	BranchRef        string   `json:"branch_ref,omitempty"`
	DetachedHEAD     bool     `json:"detached_head"`
	Clean            bool     `json:"clean"`
	DirtyPaths       []string `json:"dirty_paths,omitempty"`
	StartSHA         string   `json:"start_sha"`
	HeadSHA          string   `json:"head_sha,omitempty"`
	StartIsAncestor  bool     `json:"start_is_ancestor"`
	AttemptIDMatched bool     `json:"attempt_id_matched"`
	TributaryMatched bool     `json:"tributary_matched"`
}

// ToProbeFacts 将 Git 探测结果转换为 L0 纯值裁决输入。
func (o WorktreeOwnership) ToProbeFacts() workflow.WorktreeProbeFacts {
	return workflow.WorktreeProbeFacts{
		Exists:           o.Exists,
		PathMatched:      o.PathMatched,
		CommonDirMatched: o.CommonDirMatched,
		ExpectedBranch:   o.ExpectedBranch,
		ActualBranch:     o.BranchRef,
		DetachedHEAD:     o.DetachedHEAD,
		Clean:            o.Clean,
		DirtyPaths:       o.DirtyPaths,
		StartSHA:         o.StartSHA,
		HeadSHA:          o.HeadSHA,
		StartIsAncestor:  o.StartIsAncestor,
		AttemptIDMatched: o.AttemptIDMatched,
		TributaryMatched: o.TributaryMatched,
	}
}

func sanitizeTrailerField(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

// FormatCommitMessageWithTrailers 将确定性 trailer 追加到提交信息尾部，并净化换行注入。
func FormatCommitMessageWithTrailers(subject string, trailers []CommitTrailer) string {
	msg := strings.TrimSpace(subject)
	var lines []string
	for _, tr := range trailers {
		k := sanitizeTrailerField(tr.Key)
		v := sanitizeTrailerField(tr.Value)
		if k == "" || v == "" {
			continue
		}
		lines = append(lines, k+": "+v)
	}
	if len(lines) == 0 {
		return msg
	}
	return msg + "\n\n" + strings.Join(lines, "\n")
}

func (m *GitManager) isAncestor(ctx context.Context, dir, ancestor, descendant string) (bool, error) {
	if !shaPattern.MatchString(ancestor) || !shaPattern.MatchString(descendant) {
		return false, nil
	}
	bin, err := proc.CachedLookPath("git")
	if err != nil {
		return false, fmt.Errorf("git merge-base: %w", err)
	}
	var stderr bytes.Buffer
	res, err := m.runner.Run(ctx, proc.Spec{
		Path:   bin,
		Args:   []string{"--no-replace-objects", "--literal-pathspecs", "merge-base", "--is-ancestor", ancestor, descendant},
		Dir:    dir,
		Stderr: &stderr,
	})
	if res.Fault != proc.FaultNone {
		return false, fmt.Errorf("git merge-base: fault=%q", res.Fault)
	}
	if res.Exited && res.ExitCode == 0 {
		return true, nil
	}
	if res.Exited && res.ExitCode == 1 {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("git merge-base: %w", err)
	}
	detail := strings.TrimSpace(stderr.String())
	if detail != "" {
		return false, fmt.Errorf("git merge-base: exit %d: %s", res.ExitCode, detail)
	}
	return false, fmt.Errorf("git merge-base: exit %d", res.ExitCode)
}

func uniqueTrailerMatch(raw, want string) bool {
	if strings.TrimSpace(want) == "" {
		return false
	}
	var vals []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		v := strings.TrimSpace(line)
		if v != "" {
			vals = append(vals, v)
		}
	}
	return len(vals) == 1 && vals[0] == want
}

func (m *GitManager) matchUniqueTrailers(ctx context.Context, dir, headSHA, keyA, wantA, keyB, wantB string) (bool, bool, error) {
	if strings.TrimSpace(wantA) == "" && strings.TrimSpace(wantB) == "" {
		return false, false, nil
	}
	format := fmt.Sprintf("%%(trailers:key=%s,valueonly)%%x00%%(trailers:key=%s,valueonly)", keyA, keyB)
	out, err := m.git(ctx, dir, "log", "-1", "--format="+format, headSHA)
	if err != nil {
		return false, false, err
	}
	partA, partB, ok := strings.Cut(out, "\x00")
	if !ok {
		return false, false, fmt.Errorf("unexpected trailer probe output")
	}
	return uniqueTrailerMatch(partA, wantA), uniqueTrailerMatch(partB, wantB), nil
}

// InspectWorktreeOwnership 对指定隔离 Worktree 执行纯只读 Git 归属核对，绝不改动任何文件或 Git 状态。
func (m *GitManager) InspectWorktreeOwnership(ctx context.Context, req OwnershipCheckRequest) (WorktreeOwnership, error) {
	if err := checkGitEnv(); err != nil {
		return WorktreeOwnership{}, err
	}
	own := WorktreeOwnership{
		ExpectedBranch: req.BranchRef,
		StartSHA:       req.StartSHA,
	}
	if strings.TrimSpace(req.WorktreePath) == "" {
		return own, nil
	}
	info, err := os.Stat(req.WorktreePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return own, nil
		}
		return own, err
	}
	if !info.IsDir() {
		return own, nil
	}
	own.Exists = true

	repoCommon := ""
	if strings.TrimSpace(req.Repo) != "" {
		if repoDir, rErr := canonical(req.Repo); rErr == nil {
			if rc, gErr := m.git(ctx, repoDir, "rev-parse", "--path-format=absolute", "--git-common-dir"); gErr == nil {
				repoCommon = strings.TrimSpace(rc)
			}
		}
	}

	wtDir, err := canonical(req.WorktreePath)
	if err != nil {
		return own, nil
	}
	revInfo, err := m.git(ctx, wtDir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil {
		return own, nil
	}
	fields := revParseLines(revInfo)
	if len(fields) != 4 {
		return own, nil
	}
	own.CommonDirMatched = repoCommon != "" && sameDirectory(repoCommon, fields[0])
	own.PathMatched = sameDirectory(wtDir, fields[1])
	own.HeadSHA = fields[2]
	own.BranchRef = fields[3]
	own.DetachedHEAD = fields[3] == "HEAD"

	statusRaw, err := m.gitBytes(ctx, wtDir, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return own, err
	}
	dirty, err := parseStatusPaths(statusRaw)
	if err != nil {
		return own, err
	}
	own.DirtyPaths = dirty
	own.Clean = len(dirty) == 0

	if shaPattern.MatchString(req.StartSHA) && shaPattern.MatchString(own.HeadSHA) {
		if req.StartSHA == own.HeadSHA {
			own.StartIsAncestor = true
		} else {
			anc, aErr := m.isAncestor(ctx, wtDir, req.StartSHA, own.HeadSHA)
			if aErr != nil {
				return own, aErr
			}
			own.StartIsAncestor = anc
		}
	}
	if own.HeadSHA != "" && own.HeadSHA != req.StartSHA && shaPattern.MatchString(own.HeadSHA) {
		attOK, tribOK, tErr := m.matchUniqueTrailers(ctx, wtDir, own.HeadSHA, TrailerAttemptID, req.AttemptID, TrailerTributaryID, req.TributaryID)
		if tErr != nil {
			return own, tErr
		}
		own.AttemptIDMatched = attOK
		own.TributaryMatched = tribOK
	}
	return own, nil
}
