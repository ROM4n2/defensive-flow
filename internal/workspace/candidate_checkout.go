package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// WithCandidateCheckout 在一次性分离工作树内验证准确的候选提交，不依赖 Builder 的当前内容。
// 前后都校验 HEAD、仓库身份与洁净度；每次申请全新目录，并在正常、失败和取消路径清理。
func (m *GitManager) WithCandidateCheckout(ctx context.Context, repo, candidate string, run func(string) error) (err error) {
	if !shaPattern.MatchString(candidate) {
		return errors.New("expected full candidate SHA for verification")
	}
	if run == nil {
		return errors.New("missing candidate verification callback")
	}
	source, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	// 拒绝 tag/tree 之类恰好是合法 hex 的对象；传入值必须就是 commit SHA。
	if err := m.expect(ctx, source, candidate, "rev-parse", "--verify", candidate+"^{commit}"); err != nil {
		return fmt.Errorf("invalid candidate commit: %w", err)
	}
	commonRaw, err := m.git(ctx, source, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	common, err := canonical(commonRaw)
	if err != nil {
		return err
	}

	root, err := os.MkdirTemp("", "dfs-flow-verify-")
	if err != nil {
		return err
	}
	originalRoot := root
	root, err = canonical(root)
	if err != nil {
		_ = os.Remove(originalRoot)
		return err
	}
	dir := filepath.Join(root, "candidate")
	if overlap(source, root) {
		_ = os.Remove(root)
		return errors.New("verification worktree overlaps source repository")
	}
	// 复用现有分离工作树的身份及洁净度检查，而不要求 Builder 仍在候选上。
	session := &gitSession{Source: source, Common: common, RootDir: root, manager: m}
	added := false
	defer func() {
		// 即使父上下文已取消，也给 Git 一个有界的清理机会。
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if added {
			if _, cleanupErr := m.git(cleanupCtx, source, "worktree", "remove", "--force", dir); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("remove verification worktree: %w", cleanupErr))
				return
			}
		} else if _, statErr := os.Lstat(dir); statErr == nil {
			// worktree add 可能部分成功；仅尝试移除本次生成的路径，不 prune 其他工作树。
			if _, cleanupErr := m.git(cleanupCtx, source, "worktree", "remove", "--force", dir); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("remove incomplete verification worktree: %w", cleanupErr))
				return
			}
		}
		if cleanupErr := os.Remove(root); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove verification directory: %w", cleanupErr))
		}
	}()
	if _, err := m.git(ctx, source, "worktree", "add", "--detach", dir, candidate); err != nil {
		return fmt.Errorf("checkout candidate: %w", err)
	}
	added = true
	if err := session.CheckClean(ctx, dir, candidate); err != nil {
		return fmt.Errorf("candidate checkout not clean before verification: %w", err)
	}
	runErr := run(dir)
	if err := session.CheckClean(ctx, dir, candidate); err != nil {
		return errors.Join(runErr, fmt.Errorf("candidate checkout not clean after verification: %w", err))
	}
	return runErr
}
