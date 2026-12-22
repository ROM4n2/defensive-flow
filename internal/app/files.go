package app

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// MaxWorkspaceFileEntries 限制单次文件树查询返回的最大条目数。
	MaxWorkspaceFileEntries = 500
	// MaxWorkspaceWalkDepth 限制仓库文件树递归最大深度。
	MaxWorkspaceWalkDepth = 6
	// MaxFilePreviewBytes 限制单次文本文件只读预览的最大字节数（256 KiB）。
	MaxFilePreviewBytes = 256 * 1024
	// MaxImagePreviewBytes 限制单次图片 base64 预览的最大字节数（4 MiB）。
	MaxImagePreviewBytes = 4 * 1024 * 1024
)

var skippedWorkspaceDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"vendor":       true,
	".worktrees":   true,
	"dist":         true,
	"bin":          true,
}

// WorkspaceFilesRequest 定义只读列出仓库文件的请求参数。
// Shallow=true 且 Query 为空时仅列出目标目录的直接子项（无递归截断，适合懒加载文件夹树）。
type WorkspaceFilesRequest struct {
	Repo    string `json:"repo"`
	Dir     string `json:"dir,omitempty"`
	Query   string `json:"query,omitempty"`
	Shallow bool   `json:"shallow,omitempty"`
}

// WorkspaceFileEntry 描述仓库文件树中的一个文件或目录条目。
type WorkspaceFileEntry struct {
	Path       string    `json:"path"`
	Name       string    `json:"name"`
	IsDir      bool      `json:"is_dir"`
	Size       int64     `json:"size"`
	Ext        string    `json:"ext,omitempty"`
	Kind       string    `json:"kind"`
	ModifiedAt time.Time `json:"modified_at,omitzero"`
}

// WorkspaceFilesResult 返回只读仓库文件列表与截断标记。
type WorkspaceFilesResult struct {
	Root      string               `json:"root"`
	Dir       string               `json:"dir,omitempty"`
	Entries   []WorkspaceFileEntry `json:"entries"`
	Truncated bool                 `json:"truncated"`
}

// WriteFileRequest 定义安全写回仓库内已有文本文件（如 Markdown）的请求参数。
type WriteFileRequest struct {
	Repo    string `json:"repo"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

// WriteWorkspaceFile 在严格路径边界与符号链接检查下原子写回仓库内文本文件，并返回刷新后的预览视图。
func (s *Service) WriteWorkspaceFile(req WriteFileRequest) (FileContentView, error) {
	repoRoot, err := s.resolveRepoRootForFiles(req.Repo)
	if err != nil {
		return FileContentView{}, err
	}
	segs, err := validateRelPathSegments(req.Path)
	if err != nil {
		return FileContentView{}, err
	}
	for _, seg := range segs {
		if strings.EqualFold(seg, ".git") {
			return FileContentView{}, appErr("input", "禁止直接修改 .git 目录内的文件", req.Path, "", false)
		}
	}
	if len(req.Content) > MaxFilePreviewBytes {
		return FileContentView{}, appErr("input", "文件内容超出单次写入上限（256 KiB）", req.Path, "", false)
	}
	canonTarget, _, err := resolveContainedRegularFile(repoRoot, req.Path)
	if err != nil {
		return FileContentView{}, err
	}
	if err := writeAtomicBytes(canonTarget, []byte(req.Content)); err != nil {
		return FileContentView{}, appErr("evidence", "写入文件失败", err.Error(), req.Path, false)
	}
	s.RecordDiagEvent(DiagLogEntry{
		Source:  "app",
		Level:   "info",
		Op:      "WriteWorkspaceFile",
		OK:      true,
		Message: req.Path,
		Meta:    map[string]string{"repo": repoRoot},
	})
	return s.ReadWorkspaceFile(ReadFileRequest{
		Repo: req.Repo,
		Path: req.Path,
	})
}

// ReadFileRequest 定义只读读取仓库中单个文件的请求参数。
type ReadFileRequest struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
}

// FileContentView 返回文件内容预览（文本代码/Markdown/JSON 或图片 base64）。
type FileContentView struct {
	Scope      string `json:"scope"`
	Path       string `json:"path"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Language   string `json:"language,omitempty"`
	MimeType   string `json:"mime_type,omitempty"`
	Content    string `json:"content,omitempty"`
	DataBase64 string `json:"data_base64,omitempty"`
	TotalBytes int64  `json:"total_bytes"`
	Truncated  bool   `json:"truncated"`
	Binary     bool   `json:"binary"`
}

func (s *Service) resolveRepoRootForFiles(repo string) (string, error) {
	trimmed := strings.TrimSpace(repo)
	if trimmed == "" {
		return "", appErr("input", "必须提供仓库路径 repo", "", "", false)
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", appErr("input", "无效仓库路径", err.Error(), trimmed, false)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", appErr("input", "仓库路径不可访问", err.Error(), trimmed, false)
	}
	return real, nil
}

func validateRelPathSegments(relPath string) ([]string, error) {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" {
		return nil, appErr("input", "必须提供相对文件路径", "", "", false)
	}
	if filepath.IsAbs(trimmed) || filepath.VolumeName(trimmed) != "" || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "\\") {
		return nil, appErr("input", "不允许访问绝对路径", trimmed, "", false)
	}
	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	rawSegs := strings.Split(normalized, "/")
	segs := make([]string, 0, len(rawSegs))
	for _, seg := range rawSegs {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return nil, appErr("input", "不允许使用 .. 越界访问", trimmed, "", false)
		}
		if strings.EqualFold(seg, ".git") {
			return nil, appErr("input", "不允许访问 .git 内部目录", trimmed, "", false)
		}
		segs = append(segs, seg)
	}
	if len(segs) == 0 {
		return nil, appErr("input", "必须提供相对文件路径", trimmed, "", false)
	}
	return segs, nil
}

func isWithinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && filepath.IsLocal(rel)
}

func resolveContainedDir(rootDir, relDir string) (string, string, error) {
	canonRoot, err := filepath.EvalSymlinks(rootDir)
	if err != nil {
		return "", "", appErr("evidence", "根目录不可访问", err.Error(), rootDir, false)
	}
	if strings.TrimSpace(relDir) == "" || strings.TrimSpace(relDir) == "." {
		return canonRoot, "", nil
	}
	segs, err := validateRelPathSegments(relDir)
	if err != nil {
		return "", "", err
	}
	cur := canonRoot
	for _, seg := range segs {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil {
			return "", "", appErr("input", "目标目录不存在", err.Error(), relDir, false)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", "", appErr("input", "拒绝穿越符号链接目录", relDir, "", false)
		}
		if !info.IsDir() {
			return "", "", appErr("input", "目标路径不是目录", relDir, "", false)
		}
	}
	canonTarget, err := filepath.EvalSymlinks(cur)
	if err != nil || !isWithinRoot(canonRoot, canonTarget) {
		return "", "", appErr("input", "目标目录越界", relDir, "", false)
	}
	return canonTarget, strings.Join(segs, "/"), nil
}

func resolveContainedRegularFile(rootDir, relPath string) (string, os.FileInfo, error) {
	canonRoot, err := filepath.EvalSymlinks(rootDir)
	if err != nil {
		return "", nil, appErr("evidence", "根目录不可访问", err.Error(), rootDir, false)
	}
	segs, err := validateRelPathSegments(relPath)
	if err != nil {
		return "", nil, err
	}
	cur := canonRoot
	var leafInfo os.FileInfo
	for i, seg := range segs {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil {
			return "", nil, appErr("input", "文件不存在", err.Error(), relPath, false)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", nil, appErr("input", "拒绝读取符号链接路径", relPath, "", false)
		}
		if i < len(segs)-1 {
			if !info.IsDir() {
				return "", nil, appErr("input", "路径父级不是目录", relPath, "", false)
			}
		} else {
			if !info.Mode().IsRegular() {
				return "", nil, appErr("input", "目标不是普通文件", relPath, "", false)
			}
			leafInfo = info
		}
	}
	canonTarget, err := filepath.EvalSymlinks(cur)
	if err != nil || !isWithinRoot(canonRoot, canonTarget) {
		return "", nil, appErr("input", "文件路径超出允许范围", relPath, "", false)
	}
	return canonTarget, leafInfo, nil
}

// ListWorkspaceFiles 只读列出目标仓库下的目录与文件（跳过符号链接与常见生成目录）。
func (s *Service) ListWorkspaceFiles(req WorkspaceFilesRequest) (WorkspaceFilesResult, error) {
	repoRoot, err := s.resolveRepoRootForFiles(req.Repo)
	if err != nil {
		return WorkspaceFilesResult{}, err
	}
	startDir, cleanRelDir, err := resolveContainedDir(repoRoot, req.Dir)
	if err != nil {
		return WorkspaceFilesResult{}, err
	}
	query := strings.ToLower(strings.TrimSpace(req.Query))
	if req.Shallow && query == "" {
		dirEntries, readErr := os.ReadDir(startDir)
		if readErr != nil {
			return WorkspaceFilesResult{}, appErr("evidence", "读取目录失败", readErr.Error(), cleanRelDir, false)
		}
		entries := make([]WorkspaceFileEntry, 0, len(dirEntries))
		for _, d := range dirEntries {
			if d.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := d.Name()
			if d.IsDir() && skippedWorkspaceDirs[name] {
				continue
			}
			info, ierr := d.Info()
			if ierr != nil {
				continue
			}
			relPath := name
			if cleanRelDir != "" {
				relPath = cleanRelDir + "/" + name
			}
			ext := strings.ToLower(filepath.Ext(name))
			kind := "dir"
			if !d.IsDir() {
				kind, _, _ = classifyFileExt(ext)
			}
			entries = append(entries, WorkspaceFileEntry{
				Path:       relPath,
				Name:       name,
				IsDir:      d.IsDir(),
				Size:       info.Size(),
				Ext:        ext,
				Kind:       kind,
				ModifiedAt: info.ModTime().UTC(),
			})
		}
		slices.SortFunc(entries, func(a, b WorkspaceFileEntry) int {
			if a.IsDir != b.IsDir {
				if a.IsDir {
					return -1
				}
				return 1
			}
			return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		return WorkspaceFilesResult{
			Root:      repoRoot,
			Dir:       cleanRelDir,
			Entries:   entries,
			Truncated: false,
		}, nil
	}

	var entries []WorkspaceFileEntry
	truncated := false

	walkErr := filepath.WalkDir(startDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == startDir {
			return nil
		}
		relFromStart, relErr := filepath.Rel(startDir, path)
		if relErr != nil {
			return nil
		}
		depth := strings.Count(filepath.ToSlash(relFromStart), "/") + 1
		if depth > MaxWorkspaceWalkDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() && skippedWorkspaceDirs[d.Name()] {
			return filepath.SkipDir
		}
		relToRoot, relErr := filepath.Rel(repoRoot, path)
		if relErr != nil || !isWithinRoot(repoRoot, path) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		slashPath := filepath.ToSlash(relToRoot)
		if query != "" && !strings.Contains(strings.ToLower(slashPath), query) {
			return nil
		}
		if len(entries) >= MaxWorkspaceFileEntries {
			truncated = true
			return fs.SkipAll
		}
		info, infoErr := d.Info()
		var size int64
		var mod time.Time
		if infoErr == nil {
			size = info.Size()
			mod = info.ModTime().UTC()
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		kind, _, _ := classifyFileExt(ext)
		if d.IsDir() {
			kind = "dir"
		}
		entries = append(entries, WorkspaceFileEntry{
			Path:       slashPath,
			Name:       d.Name(),
			IsDir:      d.IsDir(),
			Size:       size,
			Ext:        ext,
			Kind:       kind,
			ModifiedAt: mod,
		})
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.SkipAll) {
		return WorkspaceFilesResult{}, appErr("evidence", "遍历仓库文件失败", walkErr.Error(), startDir, false)
	}
	slices.SortFunc(entries, func(a, b WorkspaceFileEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Path, b.Path)
	})
	return WorkspaceFilesResult{
		Root:      repoRoot,
		Dir:       cleanRelDir,
		Entries:   entries,
		Truncated: truncated,
	}, nil
}

// ReadWorkspaceFile 只读读取仓库中的文件预览内容。
func (s *Service) ReadWorkspaceFile(req ReadFileRequest) (FileContentView, error) {
	rootDir, err := s.resolveRepoRootForFiles(req.Repo)
	if err != nil {
		return FileContentView{}, err
	}
	target, info, err := resolveContainedRegularFile(rootDir, req.Path)
	if err != nil {
		return FileContentView{}, err
	}
	segs, _ := validateRelPathSegments(req.Path)
	cleanPath := strings.Join(segs, "/")
	name := filepath.Base(target)
	ext := strings.ToLower(filepath.Ext(name))
	kind, lang, mime := classifyFileExt(ext)
	total := info.Size()

	if kind == "image" && ext != ".svg" {
		if total > MaxImagePreviewBytes {
			return FileContentView{
				Scope: "repo", Path: cleanPath, Name: name, Kind: "binary",
				MimeType: mime, TotalBytes: total, Truncated: true, Binary: true,
			}, nil
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return FileContentView{}, appErr("evidence", "读取图片文件失败", err.Error(), cleanPath, false)
		}
		return FileContentView{
			Scope: "repo", Path: cleanPath, Name: name, Kind: "image",
			MimeType: mime, DataBase64: base64.StdEncoding.EncodeToString(data),
			TotalBytes: total, Binary: true,
		}, nil
	}

	if kind == "binary" {
		return FileContentView{
			Scope: "repo", Path: cleanPath, Name: name, Kind: "binary",
			MimeType: mime, TotalBytes: total, Binary: true,
		}, nil
	}

	f, err := os.Open(target)
	if err != nil {
		return FileContentView{}, appErr("evidence", "打开文件失败", err.Error(), cleanPath, false)
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, MaxFilePreviewBytes)
	n, readErr := io.ReadFull(f, buf)
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return FileContentView{}, appErr("evidence", "读取文件失败", readErr.Error(), cleanPath, false)
	}
	slice := buf[:n]
	if bytes.IndexByte(slice, 0) >= 0 {
		return FileContentView{
			Scope: "repo", Path: cleanPath, Name: name, Kind: "binary",
			TotalBytes: total, Binary: true,
		}, nil
	}
	return FileContentView{
		Scope:      "repo",
		Path:       cleanPath,
		Name:       name,
		Kind:       kind,
		Language:   lang,
		MimeType:   mime,
		Content:    string(slice),
		TotalBytes: total,
		Truncated:  total > int64(n),
	}, nil
}

func classifyFileExt(ext string) (kind, lang, mime string) {
	switch ext {
	case ".png":
		return "image", "", "image/png"
	case ".jpg", ".jpeg":
		return "image", "", "image/jpeg"
	case ".webp":
		return "image", "", "image/webp"
	case ".gif":
		return "image", "", "image/gif"
	case ".svg":
		return "image", "xml", "image/svg+xml"
	case ".md", ".markdown":
		return "markdown", "markdown", "text/markdown"
	case ".json":
		return "json", "json", "application/json"
	case ".go":
		return "code", "go", "text/plain"
	case ".ts", ".tsx":
		return "code", "typescript", "text/plain"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "code", "javascript", "text/plain"
	case ".css":
		return "code", "css", "text/css"
	case ".html", ".htm":
		return "code", "html", "text/html"
	case ".yaml", ".yml":
		return "code", "yaml", "text/yaml"
	case ".toml":
		return "code", "toml", "text/plain"
	case ".py":
		return "code", "python", "text/plain"
	case ".sh", ".ps1":
		return "code", "shell", "text/plain"
	case ".sql":
		return "code", "sql", "text/plain"
	case ".xml":
		return "code", "xml", "application/xml"
	case ".txt", ".log", ".env", ".gitignore":
		return "text", "text", "text/plain"
	case ".exe", ".dll", ".so", ".dylib", ".zip", ".tar", ".gz", ".pdf", ".woff", ".woff2", ".ico":
		return "binary", "", "application/octet-stream"
	default:
		return "text", "text", "text/plain"
	}
}
