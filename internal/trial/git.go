package trial

import (
	"context"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

type Workspace struct {
	Source, Common, Branch, Root, Builder, Out, RunID string
	Task                                              workflow.Task
	parent                                            string
	round                                             int
}

var sha = regexp.MustCompile("^[0-9a-f]{40}$")
var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

type lookupEntry struct {
	pathEnv    string
	pathextEnv string
	resolved   string
}

var (
	lookupMu     sync.Mutex
	lookupCache  = map[string]lookupEntry{}
	lookPathFunc = exec.LookPath
)

// lookupCached 按当前 PATH/PATHEXT 缓存成功解析的绝对路径，避免 Windows 下重复扫描 PATH 污染 go test 的 testlog。
func lookupCached(name string) (string, error) {
	pathEnv := os.Getenv("PATH")
	pathextEnv := os.Getenv("PATHEXT")
	lookupMu.Lock()
	if entry, ok := lookupCache[name]; ok && entry.pathEnv == pathEnv && entry.pathextEnv == pathextEnv {
		lookupMu.Unlock()
		return entry.resolved, nil
	}
	fn := lookPathFunc
	lookupMu.Unlock()

	resolved, err := fn(name)
	if err != nil || !filepath.IsAbs(resolved) {
		return resolved, err
	}
	lookupMu.Lock()
	lookupCache[name] = lookupEntry{
		pathEnv:    pathEnv,
		pathextEnv: pathextEnv,
		resolved:   resolved,
	}
	lookupMu.Unlock()
	return resolved, nil
}

// GitPath 返回缓存解析后的 git 可执行文件路径。
func GitPath() (string, error) {
	return lookupCached("git")
}

func gitBytes(ctx context.Context, d string, args ...string) ([]byte, error) {
	bin, err := GitPath()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	c := exec.CommandContext(ctx, bin, append([]string{"--no-replace-objects", "--literal-pathspecs"}, args...)...)
	c.Dir = d
	data, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return data, nil
}
func git(ctx context.Context, d string, args ...string) (string, error) {
	data, err := gitBytes(ctx, d, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(data), "\n"), nil
}
func expect(ctx context.Context, d, want string, args ...string) error {
	v, e := git(ctx, d, args...)
	if e != nil {
		return e
	}
	if v != want {
		return fmt.Errorf("unexpected git %s result", args[0])
	}
	return nil
}

// revParseLines parses only the line-oriented rev-parse identity query.
// Do not normalize byte-oriented Git responses such as porcelain -z.
func revParseLines(output string) []string {
	if runtime.GOOS == "windows" {
		output = strings.ReplaceAll(output, "\r\n", "\n")
		output = strings.TrimSuffix(output, "\r")
	}
	return strings.Split(output, "\n")
}

// sameDirectory compares filesystem identity rather than presentation. Git
// for Windows may return a long name, a different case, or slash spelling.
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
	p, e := filepath.Abs(path)
	if e != nil {
		return "", e
	}
	return filepath.EvalSymlinks(p)
}
func overlap(a, b string) bool {
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, e := filepath.Rel(pair[0], pair[1])
		if e == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

// 保留宿主传入的网络凭据配置；拒绝命令级钩子、配置文件和仓库重定向。
func checkGitEnv() error {
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_SHALLOW_FILE", "GIT_CONFIG", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_PARAMETERS", "GIT_EXEC_PATH", "GIT_TEMPLATE_DIR", "GIT_GRAFT_FILE"} {
		if _, set := os.LookupEnv(k); set {
			return fmt.Errorf("unexpected %s", k)
		}
	}
	raw, set := os.LookupEnv("GIT_CONFIG_COUNT")
	if !set {
		return nil
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 0 || n > 256 {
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

func Prepare(ctx context.Context, repo, out, id string, t workflow.Task) (*Workspace, error) {
	return prepareWorkspace(ctx, repo, out, id, t, false)
}

// PrepareExistingOut 在已包含 task.json 的运行目录上初始化独立工作树并落盘 workspace.local.json。
func PrepareExistingOut(ctx context.Context, repo, out, id string, t workflow.Task) (*Workspace, error) {
	return prepareWorkspace(ctx, repo, out, id, t, true)
}

func prepareWorkspace(ctx context.Context, repo, out, id string, t workflow.Task, existingOut bool) (*Workspace, error) {
	if err := checkGitEnv(); err != nil {
		return nil, err
	}
	if !identifier.MatchString(id) || !sha.MatchString(t.BaseSHA) || !fs.ValidPath(t.EditPath) || strings.ContainsAny(t.EditPath, "\\:\n\r\t") || !strings.HasSuffix(t.EditPath, ".go") || strings.HasSuffix(t.EditPath, "_test.go") {
		return nil, fmt.Errorf("invalid trial input")
	}
	source, e := canonical(repo)
	if e != nil {
		return nil, e
	}
	if existingOut {
		info, lerr := os.Lstat(out)
		if lerr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("expected regular existing output directory")
		}
		out, e = canonical(out)
		if e != nil {
			return nil, e
		}
		if _, err := regular(out, "task.json"); err != nil {
			return nil, fmt.Errorf("existing output directory missing valid task.json: %w", err)
		}
		if _, err := os.Lstat(filepath.Join(out, "workspace.local.json")); !os.IsNotExist(err) {
			return nil, fmt.Errorf("workspace.local.json already exists")
		}
	} else {
		parent, e := canonical(filepath.Dir(out))
		if e != nil {
			return nil, e
		}
		out = filepath.Join(parent, filepath.Base(out))
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return nil, e
	}
	root := filepath.Join(home, ".codex", "worktrees", "trial-"+id)
	if overlap(root, out) || overlap(source, out) || overlap(source, root) {
		return nil, fmt.Errorf("overlapping paths")
	}
	info, e := git(ctx, source, "rev-parse", "--path-format=absolute", "--git-common-dir", "--symbolic-full-name", "HEAD")
	if e != nil {
		return nil, e
	}
	fields := revParseLines(info)
	if len(fields) != 2 || fields[1] == "" || !filepath.IsAbs(fields[0]) {
		return nil, fmt.Errorf("missing repo identity")
	}
	common, branch := fields[0], fields[1]
	w := &Workspace{Source: source, Common: common, Branch: branch, Root: root, Builder: filepath.Join(root, "builder"), Out: out, RunID: id, Task: t, parent: t.BaseSHA, round: 1}
	if e = w.checkSource(ctx); e != nil {
		return nil, e
	}
	tree, e := git(ctx, source, "ls-tree", t.BaseSHA, "--", t.EditPath, "go.mod")
	if e != nil {
		return nil, e
	}
	lines := strings.Split(tree, "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "100644 blob ") || !strings.HasPrefix(lines[1], "100644 blob ") {
		return nil, fmt.Errorf("expected tracked regular Go file and go.mod")
	}
	if t.SeedSHA != "" {
		if e = w.candidate(ctx, t.BaseSHA, t.SeedSHA); e != nil {
			return nil, e
		}
		w.parent = t.SeedSHA
	}
	trees, e := git(ctx, source, "worktree", "list", "--porcelain", "-z")
	if e != nil {
		return nil, e
	}
	for _, line := range strings.Split(trees, "\x00") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok && (overlap(path, out) || overlap(path, root)) {
			return nil, fmt.Errorf("worktree overlap")
		}
	}
	if !existingOut {
		if e = os.Mkdir(out, 0700); e != nil {
			return nil, e
		}
	}
	if e = os.MkdirAll(filepath.Dir(root), 0700); e != nil {
		return nil, e
	}
	if e = os.Mkdir(root, 0700); e != nil {
		return nil, e
	}
	if _, e = git(ctx, source, "worktree", "add", "-b", "codex/trial-"+id, w.Builder, w.parent); e != nil {
		return nil, e
	}
	if e = w.check(ctx, w.Builder, w.parent, "refs/heads/codex/trial-"+id, true); e != nil {
		return nil, e
	}
	if existingOut {
		if e = saveJSON(filepath.Join(out, "workspace.local.json"), w); e != nil {
			return nil, e
		}
	}
	return w, nil
}

// Parent 返回当前工作树预期父提交 SHA。
func (w *Workspace) Parent() string {
	return w.parent
}

func (w *Workspace) check(ctx context.Context, dir, head, branch string, clean bool) error {
	info, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel", "HEAD", "--symbolic-full-name", "HEAD")
	if err != nil {
		return err
	}
	fields := revParseLines(info)
	if len(fields) != 4 {
		return fmt.Errorf("unexpected git rev-parse identity: expected four fields")
	}
	switch {
	case !sameDirectory(w.Common, fields[0]):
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
	return expect(ctx, dir, "", "status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all", "--ignore-submodules=none")
}
func (w *Workspace) checkSource(ctx context.Context) error {
	return w.check(ctx, w.Source, w.Task.BaseSHA, w.Branch, true)
}
func (w *Workspace) candidate(ctx context.Context, parent, child string) error {
	if !sha.MatchString(child) || child == parent {
		return fmt.Errorf("expected a new full SHA")
	}
	if e := expect(ctx, w.Source, child+" "+parent, "rev-list", "--parents", "-1", child); e != nil {
		return e
	}
	for _, base := range []string{parent, w.Task.BaseSHA} {
		if e := expect(ctx, w.Source, "M\x00"+w.Task.EditPath+"\x00", "diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", base, child); e != nil {
			return e
		}
		if e := expect(ctx, w.Source, "", "diff", "--summary", base, child); e != nil {
			return e
		}
		if base == w.Task.BaseSHA {
			break
		}
	}
	return nil
}
func (w *Workspace) Commit(ctx context.Context, parent string) (string, error) {
	if parent != w.parent {
		return "", fmt.Errorf("wrong parent")
	}
	if e := w.checkSource(ctx); e != nil {
		return "", e
	}
	d := w.Builder
	branch := "refs/heads/codex/trial-" + w.RunID
	if e := w.check(ctx, d, parent, branch, false); e != nil {
		return "", e
	}
	if e := expect(ctx, d, " M "+w.Task.EditPath+"\x00", "status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all"); e != nil {
		return "", e
	}
	info, e := os.Lstat(filepath.Join(d, w.Task.EditPath))
	if e != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("not regular file")
	}
	if _, e = git(ctx, d, "add", "--", w.Task.EditPath); e != nil {
		return "", e
	}
	if e = expect(ctx, d, "", "diff", "--cached", "--summary", parent); e != nil {
		return "", e
	}
	tree, e := git(ctx, d, "write-tree")
	if e != nil {
		return "", e
	}
	if _, e = git(ctx, d, "commit", "-m", "fix: trial "+w.RunID); e != nil {
		return "", e
	}
	child, e := git(ctx, d, "rev-parse", "HEAD")
	if e != nil {
		return "", e
	}
	if e = expect(ctx, d, tree, "rev-parse", child+"^{tree}"); e != nil {
		return "", e
	}
	if e = w.candidate(ctx, parent, child); e != nil {
		return "", e
	}
	if e = w.check(ctx, d, child, branch, true); e != nil {
		return "", e
	}
	if e = w.checkSource(ctx); e != nil {
		return "", e
	}
	w.parent = child
	return child, nil
}
func (w *Workspace) Checkout(ctx context.Context, k workflow.Key) (string, error) {
	if k.RunID != w.RunID || k.Candidate != w.parent || k.Candidate == w.Task.BaseSHA || k.Attempt != w.round || k.Attempt > 2 {
		return "", fmt.Errorf("unexpected checkout key")
	}
	if e := w.checkSource(ctx); e != nil {
		return "", e
	}
	dir := filepath.Join(w.Root, fmt.Sprintf("verify-%d", k.Attempt))
	if _, e := os.Lstat(dir); !os.IsNotExist(e) {
		return "", fmt.Errorf("occupied checkout")
	}
	if _, e := git(ctx, w.Source, "worktree", "add", "--detach", dir, k.Candidate); e != nil {
		return "", e
	}
	if e := w.CheckClean(ctx, dir, k.Candidate); e != nil {
		return "", e
	}
	w.round++
	return dir, nil
}
func (w *Workspace) CheckClean(ctx context.Context, dir, head string) error {
	if filepath.Dir(dir) != w.Root || !sha.MatchString(head) {
		return fmt.Errorf("invalid checkout")
	}
	return w.check(ctx, dir, head, "HEAD", true)
}
