package workspace

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

var (
	stashRefPattern   = regexp.MustCompile(`^stash@\{\d+\}$`)
	aheadNumPattern   = regexp.MustCompile(`ahead (\d+)`)
	behindNumPattern  = regexp.MustCompile(`behind (\d+)`)
	stashIndexPattern = regexp.MustCompile(`^stash@\{(\d+)\}$`)
)

// BranchEntry 描述本地或远端 Git 分支的只读摘要与跟踪领先/落后计数。
type BranchEntry struct {
	Name     string `json:"name"`
	ShortSHA string `json:"short_sha,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Current  bool   `json:"current,omitempty"`
	Remote   bool   `json:"remote,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Behind   int    `json:"behind,omitempty"`
}

// StashEntry 描述 Git 暂存栈中的单条记录。
type StashEntry struct {
	Ref      string `json:"ref"`
	Message  string `json:"message,omitempty"`
	ShortSHA string `json:"short_sha,omitempty"`
	Index    int    `json:"index"`
}

func isValidStashRef(ref string) bool {
	return stashRefPattern.MatchString(strings.TrimSpace(ref))
}

func (m *GitManager) validateBranchName(ctx context.Context, dir, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("branch name cannot be empty")
	}
	if strings.HasPrefix(name, "-") || strings.Contains(name, "..") || strings.ContainsRune(name, '\x00') {
		return "", fmt.Errorf("invalid branch name: %s", name)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("invalid control char in branch name: %s", name)
		}
	}
	if _, err := m.gitBytes(ctx, dir, "check-ref-format", "--branch", name); err != nil {
		return "", fmt.Errorf("invalid branch name %q: %w", name, err)
	}
	return name, nil
}

func parseTrackCounts(track string) (ahead, behind int) {
	if m := aheadNumPattern.FindStringSubmatch(track); len(m) == 2 {
		ahead, _ = strconv.Atoi(m[1])
	}
	if m := behindNumPattern.FindStringSubmatch(track); len(m) == 2 {
		behind, _ = strconv.Atoi(m[1])
	}
	return ahead, behind
}

// ListBranches 列出仓库的本地与远端分支（跳过 symbolic */HEAD），顺序为当前分支 -> 本地 -> 远端。
func (m *GitManager) ListBranches(ctx context.Context, repo string) ([]BranchEntry, error) {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return nil, err
	}
	raw, err := m.gitBytes(
		ctx, top, "for-each-ref",
		"--format=%(HEAD)%00%(refname)%00%(refname:short)%00%(objectname:short)%00%(upstream:short)%00%(upstream:track,nobracket)%00%(subject)",
		"refs/heads", "refs/remotes",
	)
	if err != nil {
		return nil, err
	}
	out := parseBranchEntries(string(raw))
	return out, nil
}

func parseBranchEntries(raw string) []BranchEntry {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]BranchEntry, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\x00")
		if len(parts) < 7 {
			continue
		}
		refName := strings.TrimSpace(parts[1])
		shortName := strings.TrimSpace(parts[2])
		if refName == "" || shortName == "" || strings.HasSuffix(refName, "/HEAD") || strings.HasSuffix(shortName, "/HEAD") {
			continue
		}
		ahead, behind := parseTrackCounts(parts[5])
		out = append(out, BranchEntry{
			Name:     shortName,
			ShortSHA: strings.TrimSpace(parts[3]),
			Upstream: strings.TrimSpace(parts[4]),
			Subject:  strings.TrimSpace(parts[6]),
			Current:  strings.TrimSpace(parts[0]) == "*",
			Remote:   strings.HasPrefix(refName, "refs/remotes/"),
			Ahead:    ahead,
			Behind:   behind,
		})
	}
	slices.SortFunc(out, func(a, b BranchEntry) int {
		if a.Current != b.Current {
			if a.Current {
				return -1
			}
			return 1
		}
		if a.Remote != b.Remote {
			if !a.Remote {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out
}

// SwitchBranch 切换到已存在分支（严禁 --force，存在冲突时由 Git 安全拒绝）。
func (m *GitManager) SwitchBranch(ctx context.Context, repo, branch string) error {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	name, err := m.validateBranchName(ctx, top, branch)
	if err != nil {
		return err
	}
	_, err = m.gitBytes(ctx, top, "switch", "--", name)
	return err
}

// CreateBranch 基于当前 HEAD 或指定起点创建并切换新分支（严禁 --force）。
func (m *GitManager) CreateBranch(ctx context.Context, repo, name, startPoint string) error {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	validName, err := m.validateBranchName(ctx, top, name)
	if err != nil {
		return err
	}
	sp := strings.TrimSpace(startPoint)
	if sp == "" {
		_, err = m.gitBytes(ctx, top, "switch", "-c", validName)
		return err
	}
	if strings.HasPrefix(sp, "-") || strings.Contains(sp, "..") || strings.ContainsRune(sp, '\x00') {
		return fmt.Errorf("invalid start point: %s", sp)
	}
	_, err = m.gitBytes(ctx, top, "switch", "-c", validName, sp, "--")
	return err
}

// ListStashes 返回当前仓库的暂存栈条目列表。
func (m *GitManager) ListStashes(ctx context.Context, repo string) ([]StashEntry, error) {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return nil, err
	}
	raw, err := m.gitBytes(ctx, top, "stash", "list", "--format=%gd%x00%h%x00%gs")
	if err != nil {
		return nil, err
	}
	return parseStashEntries(string(raw)), nil
}

func parseStashEntries(raw string) []StashEntry {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]StashEntry, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\x00", 3)
		if len(parts) < 3 {
			continue
		}
		ref := strings.TrimSpace(parts[0])
		idx := 0
		if m := stashIndexPattern.FindStringSubmatch(ref); len(m) == 2 {
			idx, _ = strconv.Atoi(m[1])
		}
		out = append(out, StashEntry{
			Ref:      ref,
			ShortSHA: strings.TrimSpace(parts[1]),
			Message:  strings.TrimSpace(parts[2]),
			Index:    idx,
		})
	}
	return out
}

// PushStash 将当前未提交改动压入暂存栈；干净工作区明确报错防空操作。
func (m *GitManager) PushStash(ctx context.Context, repo, message string, includeUntracked bool) error {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	files, err := m.ReadWorkingTreeStatus(ctx, top)
	if err != nil {
		return err
	}
	hasEligible := false
	for _, f := range files {
		if includeUntracked || !f.Untracked {
			hasEligible = true
			break
		}
	}
	if !hasEligible {
		return fmt.Errorf("no changes to stash")
	}
	args := []string{"--no-replace-objects", "stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if msg := strings.TrimSpace(message); msg != "" {
		args = append(args, "-m", msg)
	}
	// git stash push -u 遇 --literal-pathspecs 会静默跳过删除未跟踪文件，因此此处不传 --literal-pathspecs。
	bin, err := proc.CachedLookPath("git")
	if err != nil {
		return fmt.Errorf("git stash: %w", err)
	}
	var stdout, stderr bytes.Buffer
	res, err := m.runner.Run(ctx, proc.Spec{
		Path:   bin,
		Args:   args,
		Dir:    top,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if err != nil {
		return fmt.Errorf("git stash: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if res.Fault != proc.FaultNone || res.ExitCode != 0 {
		return fmt.Errorf("git stash: fault=%q exit %d: %s", res.Fault, res.ExitCode, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// ApplyStash 应用或弹出指定的 stash@{N} 引用。
func (m *GitManager) ApplyStash(ctx context.Context, repo, ref string, pop bool) error {
	cleanRef := strings.TrimSpace(ref)
	if !isValidStashRef(cleanRef) {
		return fmt.Errorf("invalid stash ref: %s", ref)
	}
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	action := "apply"
	if pop {
		action = "pop"
	}
	_, err = m.gitBytes(ctx, top, "stash", action, "--", cleanRef)
	return err
}

// DropStash 删除指定的 stash@{N} 引用。
func (m *GitManager) DropStash(ctx context.Context, repo, ref string) error {
	cleanRef := strings.TrimSpace(ref)
	if !isValidStashRef(cleanRef) {
		return fmt.Errorf("invalid stash ref: %s", ref)
	}
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	_, err = m.gitBytes(ctx, top, "stash", "drop", "--", cleanRef)
	return err
}
