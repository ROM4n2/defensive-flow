package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

var (
	shaPattern = regexp.MustCompile("^[0-9a-f]{40}$")
	idPattern  = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
)

// GitManager 基于 proc.Runner 实现 Manager 接口。
type GitManager struct {
	runner proc.Runner
}

// NewGitManager 创建默认 GitManager；runner 为 nil 时使用 proc.NewOSRunner()。
func NewGitManager(runner proc.Runner) *GitManager {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &GitManager{runner: runner}
}

type gitSession struct {
	Source  string
	Common  string
	Branch  string
	RootDir string `json:"Root"`
	Builder string
	Out     string
	RunID   string
	Task    workflow.Task

	manager *GitManager
	parent  string
	round   int
}

func (s *gitSession) Root() string       { return s.RootDir }
func (s *gitSession) BuilderDir() string { return s.Builder }
func (s *gitSession) Parent() string     { return s.parent }

func (m *GitManager) gitBytes(ctx context.Context, dir string, args ...string) ([]byte, error) {
	bin, err := proc.CachedLookPath("git")
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	var stdout, stderr bytes.Buffer
	fullArgs := make([]string, 0, len(args)+2)
	fullArgs = append(fullArgs, "--no-replace-objects", "--literal-pathspecs")
	fullArgs = append(fullArgs, args...)
	res, err := m.runner.Run(ctx, proc.Spec{
		Path:   bin,
		Args:   fullArgs,
		Dir:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	if res.Fault != proc.FaultNone || res.ExitCode != 0 {
		return nil, fmt.Errorf("git %s: fault=%q exit %d", args[0], res.Fault, res.ExitCode)
	}
	return stdout.Bytes(), nil
}

func (m *GitManager) git(ctx context.Context, dir string, args ...string) (string, error) {
	data, err := m.gitBytes(ctx, dir, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(data), "\n"), nil
}

func (m *GitManager) expect(ctx context.Context, dir, want string, args ...string) error {
	v, err := m.git(ctx, dir, args...)
	if err != nil {
		return err
	}
	if v != want {
		return fmt.Errorf("unexpected git %s result", args[0])
	}
	return nil
}

func revParseLines(output string) []string {
	if runtime.GOOS == "windows" {
		output = strings.ReplaceAll(output, "\r\n", "\n")
		output = strings.TrimSuffix(output, "\r")
	}
	return strings.Split(output, "\n")
}

func sameDirectory(want, got string) bool {
	if !filepath.IsAbs(want) || !filepath.IsAbs(got) {
		return false
	}
	a, err := os.Stat(want)
	if err != nil || !a.IsDir() {
		return false
	}
	b, err := os.Stat(got)
	return err == nil && b.IsDir() && os.SameFile(a, b)
}

func canonical(path string) (string, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

func overlap(a, b string) bool {
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

// checkGitEnv 保留宿主传入的网络凭据配置，拒绝命令级钩子、配置文件和仓库重定向。
func checkGitEnv() error {
	for _, k := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
		"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE",
		"GIT_SHALLOW_FILE", "GIT_CONFIG", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM",
		"GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_PARAMETERS", "GIT_EXEC_PATH",
		"GIT_TEMPLATE_DIR", "GIT_GRAFT_FILE",
	} {
		if _, set := os.LookupEnv(k); set {
			return fmt.Errorf("unexpected %s", k)
		}
	}
	raw, set := os.LookupEnv("GIT_CONFIG_COUNT")
	if !set {
		return nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > 256 {
		return fmt.Errorf("invalid GIT_CONFIG_COUNT")
	}
	for i := 0; i < n; i++ {
		name := "GIT_CONFIG_KEY_" + strconv.Itoa(i)
		key := strings.ToLower(os.Getenv(name))
		if !strings.HasPrefix(key, "credential.") && !strings.HasPrefix(key, "http.") {
			return fmt.Errorf("unexpected %s", name)
		}
	}
	return nil
}

// InspectRepo 只读探测目标仓库的 HEAD、洁净度与已跟踪普通非测试 .go 文件列表。
func (m *GitManager) InspectRepo(ctx context.Context, repo string) (RepoHead, error) {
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
	revInfo, err := m.git(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--symbolic-full-name", "HEAD")
	if err != nil {
		return RepoHead{}, err
	}
	fields := revParseLines(revInfo)
	if len(fields) != 2 {
		return RepoHead{}, fmt.Errorf("missing repository head")
	}
	rawTop, branch := fields[0], fields[1]
	top, err := canonical(rawTop)
	if err != nil {
		return RepoHead{}, err
	}
	headSHA, err := m.git(ctx, top, "rev-parse", "HEAD")
	if err != nil || !shaPattern.MatchString(headSHA) {
		return RepoHead{}, fmt.Errorf("invalid repository HEAD: %w", err)
	}
	status, err := m.git(ctx, top, "status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return RepoHead{}, err
	}
	tree, err := m.git(ctx, top, "ls-tree", "-r", "-z", headSHA)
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

// Prepare 在已包含 task.json 的运行目录上创建隔离工作树并落盘 workspace.local.json。
func (m *GitManager) Prepare(ctx context.Context, repo, outDir, runID string, task workflow.Task) (Session, error) {
	if err := checkGitEnv(); err != nil {
		return nil, err
	}
	if !idPattern.MatchString(runID) || !shaPattern.MatchString(task.BaseSHA) ||
		!fs.ValidPath(task.EditPath) || strings.ContainsAny(task.EditPath, "\\:\n\r\t") ||
		!strings.HasSuffix(task.EditPath, ".go") || strings.HasSuffix(task.EditPath, "_test.go") {
		return nil, fmt.Errorf("invalid workspace input")
	}
	source, err := canonical(repo)
	if err != nil {
		return nil, err
	}
	info, lerr := os.Lstat(outDir)
	if lerr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("expected regular existing output directory")
	}
	out, err := canonical(outDir)
	if err != nil {
		return nil, err
	}
	if _, err := evidence.ReadRegular(out, "task.json"); err != nil {
		return nil, fmt.Errorf("existing output directory missing valid task.json: %w", err)
	}
	if _, err := os.Lstat(filepath.Join(out, "workspace.local.json")); !os.IsNotExist(err) {
		return nil, fmt.Errorf("workspace.local.json already exists")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, ".codex", "worktrees", "trial-"+runID)
	if overlap(root, out) || overlap(source, out) || overlap(source, root) {
		return nil, fmt.Errorf("overlapping paths")
	}
	revInfo, err := m.git(ctx, source, "rev-parse", "--path-format=absolute", "--git-common-dir", "--symbolic-full-name", "HEAD")
	if err != nil {
		return nil, err
	}
	fields := revParseLines(revInfo)
	if len(fields) != 2 || fields[1] == "" || !filepath.IsAbs(fields[0]) {
		return nil, fmt.Errorf("missing repo identity")
	}
	s := &gitSession{
		Source:  source,
		Common:  fields[0],
		Branch:  fields[1],
		RootDir: root,
		Builder: filepath.Join(root, "builder"),
		Out:     out,
		RunID:   runID,
		Task:    task,
		manager: m,
		parent:  task.BaseSHA,
		round:   1,
	}
	if err := s.CheckSource(ctx); err != nil {
		return nil, err
	}
	tree, err := m.git(ctx, source, "ls-tree", task.BaseSHA, "--", task.EditPath, "go.mod")
	if err != nil {
		return nil, err
	}
	lines := strings.Split(tree, "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "100644 blob ") || !strings.HasPrefix(lines[1], "100644 blob ") {
		return nil, fmt.Errorf("expected tracked regular Go file and go.mod")
	}
	if task.SeedSHA != "" {
		if err := s.validateCandidate(ctx, task.BaseSHA, task.SeedSHA); err != nil {
			return nil, err
		}
		s.parent = task.SeedSHA
	}
	trees, err := m.git(ctx, source, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(trees, "\x00") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok && (overlap(path, out) || overlap(path, root)) {
			return nil, fmt.Errorf("worktree overlap")
		}
	}
	if err := os.MkdirAll(filepath.Dir(root), 0o700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		return nil, err
	}
	if _, err := m.git(ctx, source, "worktree", "add", "-b", "codex/trial-"+runID, s.Builder, s.parent); err != nil {
		return nil, err
	}
	if err := s.check(ctx, s.Builder, s.parent, "refs/heads/codex/trial-"+runID, true); err != nil {
		return nil, err
	}
	if err := evidence.WriteCanonicalJSON(filepath.Join(out, "workspace.local.json"), s); err != nil {
		return nil, err
	}
	return s, nil
}

// Open 跨进程/跨调用恢复工作树元数据，并严格校验源仓库与 Builder 分支洁净度。
func (m *GitManager) Open(ctx context.Context, outDir, parentSHA string, nextRound int) (Session, error) {
	if err := checkGitEnv(); err != nil {
		return nil, err
	}
	if !shaPattern.MatchString(parentSHA) || nextRound < 1 {
		return nil, fmt.Errorf("invalid workspace resume parameters")
	}
	out, err := canonical(outDir)
	if err != nil {
		return nil, err
	}
	data, err := evidence.ReadRegular(out, "workspace.local.json")
	if err != nil {
		return nil, err
	}
	var s gitSession
	if err := evidence.DecodeCanonical(data, &s); err != nil {
		return nil, err
	}
	if !idPattern.MatchString(s.RunID) || !shaPattern.MatchString(s.Task.BaseSHA) ||
		s.Out != out || s.Source == "" || s.Common == "" || s.Branch == "" || s.RootDir == "" || s.Builder == "" {
		return nil, fmt.Errorf("invalid workspace metadata")
	}
	if overlap(s.RootDir, s.Out) || overlap(s.Source, s.Out) || overlap(s.Source, s.RootDir) {
		return nil, fmt.Errorf("overlapping workspace paths")
	}
	s.manager = m
	s.parent = parentSHA
	s.round = nextRound
	if err := s.CheckSource(ctx); err != nil {
		return nil, err
	}
	if err := s.CheckBuilder(ctx, s.parent); err != nil {
		return nil, err
	}
	if parentSHA != s.Task.BaseSHA {
		if err := m.expect(ctx, s.Source, "M\x00"+s.Task.EditPath+"\x00", "diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", s.Task.BaseSHA, parentSHA); err != nil {
			return nil, err
		}
		if err := m.expect(ctx, s.Source, "", "diff", "--summary", s.Task.BaseSHA, parentSHA); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

func (s *gitSession) check(ctx context.Context, dir, head, branch string, clean bool) error {
	info, err := s.manager.git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil {
		return err
	}
	fields := revParseLines(info)
	if len(fields) != 4 {
		return fmt.Errorf("unexpected git rev-parse identity: expected four fields")
	}
	switch {
	case !sameDirectory(s.Common, fields[0]):
		return fmt.Errorf("unexpected git common directory")
	case !sameDirectory(dir, fields[1]):
		return fmt.Errorf("unexpected git worktree root")
	case fields[2] != head:
		return fmt.Errorf("unexpected git HEAD commit")
	case fields[3] != branch:
		return fmt.Errorf("unexpected git symbolic HEAD")
	}
	if !clean {
		return nil
	}
	return s.manager.expect(ctx, dir, "", "status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all", "--ignore-submodules=none")
}

func (s *gitSession) CheckSource(ctx context.Context) error {
	return s.check(ctx, s.Source, s.Task.BaseSHA, s.Branch, true)
}

func (s *gitSession) CheckBuilder(ctx context.Context, parent string) error {
	return s.check(ctx, s.Builder, parent, "refs/heads/codex/trial-"+s.RunID, true)
}

func (s *gitSession) validateCandidate(ctx context.Context, parent, child string) error {
	if !shaPattern.MatchString(child) || child == parent {
		return fmt.Errorf("expected a new full SHA")
	}
	if err := s.manager.expect(ctx, s.Source, child+" "+parent, "rev-list", "--parents", "-1", child); err != nil {
		return err
	}
	for _, base := range []string{parent, s.Task.BaseSHA} {
		if err := s.manager.expect(ctx, s.Source, "M\x00"+s.Task.EditPath+"\x00", "diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", base, child); err != nil {
			return err
		}
		if err := s.manager.expect(ctx, s.Source, "", "diff", "--summary", base, child); err != nil {
			return err
		}
		if base == s.Task.BaseSHA {
			break
		}
	}
	return nil
}

func (s *gitSession) Commit(ctx context.Context, parent string) (string, error) {
	if parent != s.parent {
		return "", fmt.Errorf("wrong parent")
	}
	if err := s.CheckSource(ctx); err != nil {
		return "", err
	}
	d := s.Builder
	branch := "refs/heads/codex/trial-" + s.RunID
	if err := s.check(ctx, d, parent, branch, false); err != nil {
		return "", err
	}
	status, err := s.manager.git(ctx, d, "status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all")
	if err != nil {
		return "", err
	}
	if status == "" {
		return "", ErrNoEdit
	}
	if status != " M "+s.Task.EditPath+"\x00" {
		return "", errors.New("unexpected builder worktree changes")
	}
	info, err := os.Lstat(filepath.Join(d, s.Task.EditPath))
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("not regular file")
	}
	if _, err := s.manager.git(ctx, d, "add", "--", s.Task.EditPath); err != nil {
		return "", err
	}
	if err := s.manager.expect(ctx, d, "", "diff", "--cached", "--summary", parent); err != nil {
		return "", err
	}
	tree, err := s.manager.git(ctx, d, "write-tree")
	if err != nil {
		return "", err
	}
	if _, err := s.manager.git(ctx, d, "commit", "-m", "fix: trial "+s.RunID); err != nil {
		return "", err
	}
	child, err := s.manager.git(ctx, d, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if err := s.manager.expect(ctx, d, tree, "rev-parse", child+"^{tree}"); err != nil {
		return "", err
	}
	if err := s.validateCandidate(ctx, parent, child); err != nil {
		return "", err
	}
	if err := s.check(ctx, d, child, branch, true); err != nil {
		return "", err
	}
	if err := s.CheckSource(ctx); err != nil {
		return "", err
	}
	s.parent = child
	return child, nil
}

func (s *gitSession) Checkout(ctx context.Context, k workflow.Key) (string, error) {
	if k.RunID != s.RunID || k.Candidate != s.parent || k.Candidate == s.Task.BaseSHA || k.Attempt != s.round || k.Attempt < 1 {
		return "", fmt.Errorf("unexpected checkout key")
	}
	if err := s.CheckSource(ctx); err != nil {
		return "", err
	}
	dir := filepath.Join(s.RootDir, fmt.Sprintf("verify-%d", k.Attempt))
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		return "", fmt.Errorf("occupied checkout")
	}
	if _, err := s.manager.git(ctx, s.Source, "worktree", "add", "--detach", dir, k.Candidate); err != nil {
		return "", err
	}
	if err := s.CheckClean(ctx, dir, k.Candidate); err != nil {
		return "", err
	}
	s.round++
	return dir, nil
}

func (s *gitSession) CheckClean(ctx context.Context, dir, head string) error {
	if filepath.Dir(dir) != s.RootDir || !shaPattern.MatchString(head) {
		return fmt.Errorf("invalid checkout")
	}
	return s.check(ctx, dir, head, "HEAD", true)
}
