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
	Source           string
	Common           string
	Branch           string
	RootDir          string `json:"Root"`
	Builder          string
	Out              string
	RunID            string
	Task             workflow.Task
	AllowDirtySource bool `json:"allow_dirty_source,omitempty"`

	manager *GitManager
	parent  string
	round   int
}

func (s *gitSession) Root() string       { return s.RootDir }
func (s *gitSession) BuilderDir() string { return s.Builder }
func (s *gitSession) Parent() string     { return s.parent }
func (s *gitSession) BranchRef() string  { return s.branchRef() }
func (s *gitSession) branchRef() string  { return "refs/heads/dfs/wb-" + s.RunID }

func (m *GitManager) gitBytes(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return m.gitBytesWithStdin(ctx, dir, nil, args...)
}

func (m *GitManager) gitBytesWithStdin(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	bin, err := proc.CachedLookPath("git")
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	var stdout, stderr bytes.Buffer
	fullArgs := make([]string, 0, len(args)+3)
	// --no-optional-locks 防止只读 git status/diff 并发刷新 index.lock 时撞上 foreground git add/commit。
	fullArgs = append(fullArgs, "--no-replace-objects", "--literal-pathspecs", "--no-optional-locks")
	fullArgs = append(fullArgs, args...)
	spec := proc.Spec{
		Path:   bin,
		Args:   fullArgs,
		Dir:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	}
	if len(stdin) > 0 {
		spec.Stdin = bytes.NewReader(stdin)
	}
	res, err := m.runner.Run(ctx, spec)
	detail := strings.TrimSpace(stderr.String())
	if len(detail) > 240 {
		detail = detail[:240]
	}
	if err != nil {
		if detail != "" {
			return nil, fmt.Errorf("git %s: %w: %s", args[0], err, detail)
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	if res.Fault != proc.FaultNone || res.ExitCode != 0 {
		if detail != "" {
			return nil, fmt.Errorf("git %s: fault=%q exit %d: %s", args[0], res.Fault, res.ExitCode, detail)
		}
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

// InspectRepo 只读探测任意 Git 仓库的 HEAD、洁净度与已跟踪常规文件列表。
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
	revInfo, err := m.git(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil {
		return RepoHead{}, err
	}
	fields := revParseLines(revInfo)
	if len(fields) != 3 {
		return RepoHead{}, fmt.Errorf("missing repository head")
	}
	rawTop, headSHA, branch := fields[0], fields[1], fields[2]
	top, err := canonical(rawTop)
	if err != nil {
		return RepoHead{}, err
	}
	if !shaPattern.MatchString(headSHA) {
		return RepoHead{}, fmt.Errorf("invalid repository HEAD: %q", headSHA)
	}
	status, err := m.git(ctx, top, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none")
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
		if !ok || (!strings.HasPrefix(meta, "100644 blob ") && !strings.HasPrefix(meta, "100755 blob ")) {
			continue
		}
		if path == "go.mod" {
			hasGoMod = true
		}
		if fs.ValidPath(path) && !strings.ContainsAny(path, "\\:\n\r\t") {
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
	if !idPattern.MatchString(runID) || !shaPattern.MatchString(task.BaseSHA) {
		return nil, fmt.Errorf("invalid workspace input")
	}
	for _, p := range task.Scope {
		if err := workflow.ValidateScopePath(p); err != nil {
			return nil, fmt.Errorf("invalid workspace scope: %w", err)
		}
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
	root := filepath.Join(home, ".dfs-flow", "worktrees", "wb-"+runID)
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
		Source:           source,
		Common:           fields[0],
		Branch:           fields[1],
		RootDir:          root,
		Builder:          filepath.Join(root, "builder"),
		Out:              out,
		RunID:            runID,
		Task:             task,
		AllowDirtySource: allowDirtySource(ctx),
		manager:          m,
		parent:           task.BaseSHA,
		round:            1,
	}
	if err := s.CheckSource(ctx); err != nil {
		return nil, err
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
	if _, err := m.git(ctx, source, "worktree", "add", "-b", "dfs/wb-"+runID, s.Builder, s.parent); err != nil {
		return nil, err
	}
	if err := s.check(ctx, s.Builder, s.parent, s.branchRef(), true, false); err != nil {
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
	if parentSHA != s.Task.BaseSHA && len(s.Task.Scope) > 0 {
		if err := s.checkDiffScope(ctx, s.Task.BaseSHA, parentSHA); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

func (s *gitSession) check(ctx context.Context, dir, head, branch string, clean, checkIgnored bool) error {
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
	args := []string{"status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none"}
	if checkIgnored {
		args = append(args, "--ignored")
	}
	return s.manager.expect(ctx, dir, "", args...)
}

func (s *gitSession) CheckSource(ctx context.Context) error {
	if s.AllowDirtySource {
		info, err := s.manager.git(ctx, s.Source, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel")
		if err != nil {
			return err
		}
		fields := revParseLines(info)
		if len(fields) != 2 {
			return fmt.Errorf("unexpected git rev-parse identity: expected two fields")
		}
		if !sameDirectory(s.Common, fields[0]) {
			return fmt.Errorf("unexpected git common directory")
		}
		if !sameDirectory(s.Source, fields[1]) {
			return fmt.Errorf("unexpected git worktree root")
		}
		return nil
	}
	return s.check(ctx, s.Source, s.Task.BaseSHA, s.Branch, true, false)
}

func (s *gitSession) CheckBuilder(ctx context.Context, parent string) error {
	return s.check(ctx, s.Builder, parent, s.branchRef(), true, false)
}

func pathInScope(path string, scope []string) bool {
	if len(scope) == 0 {
		return true
	}
	norm := strings.ReplaceAll(path, `\`, "/")
	for _, prefix := range scope {
		if norm == prefix || strings.HasPrefix(norm, prefix+"/") {
			return true
		}
	}
	return false
}

func parseStatusPaths(statusRaw []byte) ([]string, error) {
	tokens := splitNullTokens(statusRaw)
	if len(tokens) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	var paths []string
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for i := 0; i < len(tokens); {
		tok := tokens[i]
		if len(tok) < 4 || tok[2] != ' ' {
			return nil, fmt.Errorf("unexpected git status entry: %q", tok)
		}
		x, y := tok[0], tok[1]
		p := tok[3:]
		add(p)
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("truncated rename/copy git status entry: %q", tok)
			}
			add(tokens[i+1])
			i += 2
			continue
		}
		i++
	}
	slices.Sort(paths)
	return paths, nil
}

func (s *gitSession) checkDiffScope(ctx context.Context, baseSHA, tipSHA string) error {
	if len(s.Task.Scope) == 0 {
		return nil
	}
	nsRaw, err := s.manager.gitBytes(ctx, s.Source, "diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", baseSHA, tipSHA)
	if err != nil {
		return err
	}
	tokens := splitNullTokens(nsRaw)
	var violations []string
	for i := 0; i+1 < len(tokens); i += 2 {
		p := tokens[i+1]
		if !pathInScope(p, s.Task.Scope) {
			violations = append(violations, p)
		}
	}
	if len(violations) > 0 {
		return fmt.Errorf("%w: %s", ErrScopeViolation, strings.Join(violations, ", "))
	}
	return nil
}

func (s *gitSession) Commit(ctx context.Context, parent, message string) (string, error) {
	if parent != s.parent {
		return "", fmt.Errorf("wrong parent")
	}
	if err := s.CheckSource(ctx); err != nil {
		return "", err
	}
	d := s.Builder
	branch := s.branchRef()
	if err := s.check(ctx, d, parent, branch, false, false); err != nil {
		return "", err
	}
	statusRaw, err := s.manager.gitBytes(ctx, d, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return "", err
	}
	changedPaths, err := parseStatusPaths(statusRaw)
	if err != nil {
		return "", err
	}
	if len(changedPaths) == 0 {
		return "", ErrNoEdit
	}
	var violations []string
	for _, p := range changedPaths {
		if !pathInScope(p, s.Task.Scope) {
			violations = append(violations, p)
		}
	}
	if len(violations) > 0 {
		return "", fmt.Errorf("%w: %s", ErrScopeViolation, strings.Join(violations, ", "))
	}
	for _, p := range changedPaths {
		info, err := os.Lstat(filepath.Join(d, filepath.FromSlash(p)))
		if errors.Is(err, os.ErrNotExist) {
			// 已删除的文件合法。
			continue
		}
		if err != nil {
			return "", fmt.Errorf("stat %s: %w", p, err)
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("changed path is not a regular file: %s", p)
		}
	}
	if _, err := s.manager.git(ctx, d, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	staged, err := s.manager.gitBytes(ctx, d, "diff", "--cached", "--name-status", "-z", parent)
	if err != nil {
		return "", err
	}
	if len(splitNullTokens(staged)) == 0 {
		return "", ErrNoEdit
	}
	tree, err := s.manager.git(ctx, d, "write-tree")
	if err != nil {
		return "", err
	}
	commitMsg := strings.TrimSpace(message)
	if commitMsg == "" {
		commitMsg = "dfs: wb " + s.RunID
	}
	if _, err := s.manager.git(ctx, d, "commit", "-m", commitMsg); err != nil {
		return "", err
	}
	metaOut, err := s.manager.git(ctx, d, "log", "-1", "--format=%H%n%T%n%P", "HEAD")
	if err != nil {
		return "", err
	}
	metaLines := revParseLines(metaOut)
	if len(metaLines) != 3 {
		return "", fmt.Errorf("unexpected git commit metadata")
	}
	child, gotTree, parents := metaLines[0], metaLines[1], metaLines[2]
	if !shaPattern.MatchString(child) || child == parent {
		return "", fmt.Errorf("expected a new full SHA")
	}
	if gotTree != tree {
		return "", fmt.Errorf("unexpected git commit tree")
	}
	if parents != parent {
		return "", fmt.Errorf("unexpected git commit parent")
	}
	if err := s.checkDiffScope(ctx, parent, child); err != nil {
		return "", err
	}
	if parent != s.Task.BaseSHA {
		if err := s.checkDiffScope(ctx, s.Task.BaseSHA, child); err != nil {
			return "", err
		}
	}
	if err := s.check(ctx, d, child, branch, true, false); err != nil {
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
	return s.check(ctx, dir, head, "HEAD", true, true)
}
