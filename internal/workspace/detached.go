package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var detachedTagPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// DetachedCheckout 表示一次绑定候选 SHA 的只读分离检出及其清理句柄。
type DetachedCheckout struct {
	Dir       string
	Candidate string

	manager *GitManager
	common  string
	source  string
}

// CheckoutDetached 在 worktreesRoot/<tag> 创建只读分离检出，允许同一候选 SHA 以不同 tag 重复检出。
func (m *GitManager) CheckoutDetached(ctx context.Context, repo, worktreesRoot, tag, candidateSHA string) (DetachedCheckout, error) {
	if err := checkGitEnv(); err != nil {
		return DetachedCheckout{}, err
	}
	if !shaPattern.MatchString(candidateSHA) || !detachedTagPattern.MatchString(tag) {
		return DetachedCheckout{}, fmt.Errorf("invalid detached checkout parameters")
	}
	source, err := canonical(repo)
	if err != nil {
		return DetachedCheckout{}, err
	}
	info, err := os.Stat(source)
	if err != nil || !info.IsDir() {
		return DetachedCheckout{}, fmt.Errorf("expected repository directory")
	}
	if err := os.MkdirAll(worktreesRoot, 0o700); err != nil {
		return DetachedCheckout{}, err
	}
	root, err := canonical(worktreesRoot)
	if err != nil {
		return DetachedCheckout{}, err
	}
	if overlap(source, root) {
		return DetachedCheckout{}, fmt.Errorf("overlapping paths")
	}
	if _, err := m.git(ctx, source, "rev-parse", "--verify", candidateSHA+"^{commit}"); err != nil {
		return DetachedCheckout{}, err
	}
	revInfo, err := m.git(ctx, source, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return DetachedCheckout{}, err
	}
	commonFields := revParseLines(revInfo)
	if len(commonFields) != 1 || commonFields[0] == "" {
		return DetachedCheckout{}, fmt.Errorf("missing git common directory")
	}
	common := commonFields[0]
	dir := filepath.Join(root, tag)
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		return DetachedCheckout{}, fmt.Errorf("occupied detached checkout")
	}
	if _, err := m.git(ctx, source, "worktree", "add", "--detach", dir, candidateSHA); err != nil {
		return DetachedCheckout{}, err
	}
	co := DetachedCheckout{Dir: dir, Candidate: candidateSHA, manager: m, common: common, source: source}
	if err := co.CheckClean(ctx); err != nil {
		_ = co.Cleanup(ctx)
		return DetachedCheckout{}, err
	}
	return co, nil
}

// CheckClean 校验分离检出仍绑定候选 SHA、处于 detached HEAD 且工作树（含 ignored）洁净。
func (c DetachedCheckout) CheckClean(ctx context.Context) error {
	if c.manager == nil || c.Dir == "" || !shaPattern.MatchString(c.Candidate) {
		return fmt.Errorf("invalid detached checkout")
	}
	info, err := c.manager.git(ctx, c.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil {
		return err
	}
	fields := revParseLines(info)
	if len(fields) != 4 {
		return fmt.Errorf("unexpected git rev-parse identity: expected four fields")
	}
	if !sameDirectory(c.common, fields[0]) || !sameDirectory(c.Dir, fields[1]) || fields[2] != c.Candidate || fields[3] != "HEAD" {
		return fmt.Errorf("detached checkout identity mismatch")
	}
	return c.manager.expect(ctx, c.Dir, "", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none", "--ignored")
}

// Cleanup 使用 context.WithoutCancel 与有界超时强制注销并移除分离检出目录。
func (c DetachedCheckout) Cleanup(ctx context.Context) error {
	if c.manager == nil || c.Dir == "" || c.source == "" {
		return fmt.Errorf("invalid detached checkout")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if _, err := os.Lstat(c.Dir); os.IsNotExist(err) {
		_, _ = c.manager.git(cleanupCtx, c.source, "worktree", "prune")
		return nil
	}
	if _, err := c.manager.git(cleanupCtx, c.source, "worktree", "remove", "--force", c.Dir); err != nil {
		return err
	}
	_, _ = c.manager.git(cleanupCtx, c.source, "worktree", "prune")
	return nil
}
