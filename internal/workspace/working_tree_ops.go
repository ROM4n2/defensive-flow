package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// CommitResult 描述在主工作区执行一次显式 git commit 后的结果摘要。
type CommitResult struct {
	SHA     string `json:"sha"`
	Short   string `json:"short"`
	Branch  string `json:"branch"`
	Message string `json:"message"`
}

func validateWorkingTreeTargetPath(relPath string) (string, error) {
	slashPath := filepath.ToSlash(strings.TrimSpace(relPath))
	if err := validateDiffPath(slashPath); err != nil {
		return "", err
	}
	lower := strings.ToLower(slashPath)
	if lower == ".git" || strings.HasPrefix(lower, ".git/") {
		return "", fmt.Errorf("refused to modify .git metadata: %s", slashPath)
	}
	return slashPath, nil
}

// StageWorkingTreeFile 暂存主工作区中的单个文件（支持新增、修改与删除）。
func (m *GitManager) StageWorkingTreeFile(ctx context.Context, repo, relPath string) error {
	slashPath, err := validateWorkingTreeTargetPath(relPath)
	if err != nil {
		return err
	}
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	_, err = m.gitBytes(ctx, top, "add", "-A", "--", slashPath)
	return err
}

// UnstageWorkingTreeFile 取消暂存主工作区中的单个文件（不丢弃工作区改动；兼容尚无 HEAD 的空仓库）。
func (m *GitManager) UnstageWorkingTreeFile(ctx context.Context, repo, relPath string) error {
	slashPath, err := validateWorkingTreeTargetPath(relPath)
	if err != nil {
		return err
	}
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	if _, headErr := m.git(ctx, top, "rev-parse", "--verify", "HEAD^{commit}"); headErr == nil {
		_, err = m.gitBytes(ctx, top, "restore", "--staged", "--", slashPath)
		return err
	}
	_, err = m.gitBytes(ctx, top, "rm", "--cached", "-f", "--", slashPath)
	return err
}

// StageAllWorkingTree 暂存主工作区全部已修改/未跟踪文件。
func (m *GitManager) StageAllWorkingTree(ctx context.Context, repo string) error {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	_, err = m.gitBytes(ctx, top, "add", "-A")
	return err
}

// UnstageAllWorkingTree 取消暂存主工作区全部已暂存条目（保留工作区改动）。
func (m *GitManager) UnstageAllWorkingTree(ctx context.Context, repo string) error {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	if _, headErr := m.git(ctx, top, "rev-parse", "--verify", "HEAD^{commit}"); headErr == nil {
		_, err = m.gitBytes(ctx, top, "restore", "--staged", "--", ".")
		return err
	}
	_, err = m.gitBytes(ctx, top, "rm", "--cached", "-r", "-f", "--", ".")
	return err
}

// CommitStagedChanges 使用显式提交说明提交当前已暂存改动（严禁 --no-verify、--amend 或自动推送）。
func (m *GitManager) CommitStagedChanges(ctx context.Context, repo, message string) (CommitResult, error) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return CommitResult{}, fmt.Errorf("commit message cannot be empty")
	}
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return CommitResult{}, err
	}
	files, err := m.ReadWorkingTreeStatus(ctx, top)
	if err != nil {
		return CommitResult{}, err
	}
	hasStaged := false
	for _, f := range files {
		if f.Staged {
			hasStaged = true
			break
		}
	}
	if !hasStaged {
		return CommitResult{}, fmt.Errorf("no staged changes to commit")
	}
	if _, err := m.gitBytes(ctx, top, "commit", "-m", msg); err != nil {
		return CommitResult{}, err
	}
	sha, err := m.git(ctx, top, "rev-parse", "HEAD")
	if err != nil {
		return CommitResult{}, err
	}
	branch, _ := m.git(ctx, top, "symbolic-ref", "--short", "HEAD")
	if branch == "" {
		branch = "DETACHED"
	}
	short := sha
	if len(short) > 7 {
		short = short[:7]
	}
	return CommitResult{
		SHA:     sha,
		Short:   short,
		Branch:  branch,
		Message: msg,
	}, nil
}

// WorkingTreePatchMode 表示 Hunk 级补丁应用模式。
type WorkingTreePatchMode string

const (
	PatchStage   WorkingTreePatchMode = "stage"
	PatchUnstage WorkingTreePatchMode = "unstage"
	PatchDiscard WorkingTreePatchMode = "discard"
)

const maxWorkingTreePatchBytes = 512 * 1024

func validatePatchTargetPaths(patch string) error {
	checked := 0
	for _, rawLine := range strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n") {
		var p string
		switch {
		case strings.HasPrefix(rawLine, "--- "):
			p = strings.TrimSpace(strings.TrimPrefix(rawLine, "--- "))
		case strings.HasPrefix(rawLine, "+++ "):
			p = strings.TrimSpace(strings.TrimPrefix(rawLine, "+++ "))
		case strings.HasPrefix(rawLine, "diff --git "):
			fields := strings.Fields(rawLine)
			if len(fields) >= 4 {
				p = fields[3]
			}
		default:
			continue
		}
		if p == "" || p == "/dev/null" {
			continue
		}
		p = strings.TrimPrefix(strings.TrimPrefix(p, "a/"), "b/")
		if _, err := validateWorkingTreeTargetPath(p); err != nil {
			return err
		}
		checked++
	}
	if checked == 0 {
		return fmt.Errorf("patch missing valid file header")
	}
	return nil
}

// ApplyWorkingTreePatch 对主工作区执行单块（Hunk）级暂存、取消暂存或回滚（严格拒绝 .git 越界路径）。
func (m *GitManager) ApplyWorkingTreePatch(ctx context.Context, repo, patch string, mode WorkingTreePatchMode) error {
	norm := strings.ReplaceAll(patch, "\r\n", "\n")
	if strings.TrimSpace(norm) == "" {
		return fmt.Errorf("patch cannot be empty")
	}
	if len(norm) > maxWorkingTreePatchBytes {
		return fmt.Errorf("patch exceeds %d bytes limit", maxWorkingTreePatchBytes)
	}
	if err := validatePatchTargetPaths(norm); err != nil {
		return err
	}
	if !strings.HasSuffix(norm, "\n") {
		norm += "\n"
	}
	var args []string
	switch mode {
	case PatchStage:
		args = []string{"apply", "--cached", "--whitespace=nowarn", "-"}
	case PatchUnstage:
		args = []string{"apply", "--cached", "--reverse", "--whitespace=nowarn", "-"}
	case PatchDiscard:
		args = []string{"apply", "--reverse", "--whitespace=nowarn", "-"}
	default:
		return fmt.Errorf("unsupported patch mode: %q", mode)
	}
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	_, err = m.gitBytesWithStdin(ctx, top, []byte(norm), args...)
	return err
}
