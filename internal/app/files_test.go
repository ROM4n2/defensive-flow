package app

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

func TestWorkspaceFilesReadPreviewAndSecurityBoundaries(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(t.TempDir(), "runs"))

	repo, outDir, task := makeRepoFixture(t)
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "docs", "api.md"), []byte("# API\nGET /health\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 写一个合法的 1x1 PNG。
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err := os.WriteFile(filepath.Join(repo, "docs", "preview.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	// 写一个超长文本文件测试截断。
	bigContent := strings.Repeat("a", MaxFilePreviewBytes+128)
	if err := os.WriteFile(filepath.Join(repo, "big.txt"), []byte(bigContent), 0o600); err != nil {
		t.Fatal(err)
	}
	// 创建被跳过的 node_modules 目录。
	if err := os.MkdirAll(filepath.Join(repo, "node_modules", "pkg"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "node_modules", "pkg", "index.js"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewServiceWithDeps(Dependencies{
		Invoker: scriptedInvoker{fn: func(_ context.Context, _ executor.InvokeRequest) (executor.InvokeResult, error) {
			return executor.InvokeResult{Text: "# Plan v1\n- update p.go"}, nil
		}},
	})
	if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: outDir, Task: &task}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: outDir}, nil); err != nil {
		t.Fatalf("RunPlan failed: %v", err)
	}

	// 文件树过滤与跳过目录验证。
	listed, err := svc.ListWorkspaceFiles(WorkspaceFilesRequest{RunDir: outDir})
	if err != nil {
		t.Fatalf("ListWorkspaceFiles failed: %v", err)
	}
	if !slices.ContainsFunc(listed.Entries, func(e WorkspaceFileEntry) bool { return e.Path == "docs/api.md" }) {
		t.Fatalf("expected docs/api.md in file list: %+v", listed.Entries)
	}
	if slices.ContainsFunc(listed.Entries, func(e WorkspaceFileEntry) bool { return strings.Contains(e.Path, "node_modules") }) {
		t.Fatalf("node_modules must be skipped: %+v", listed.Entries)
	}
	filtered, err := svc.ListWorkspaceFiles(WorkspaceFilesRequest{RunDir: outDir, Query: "API"})
	if err != nil || len(filtered.Entries) != 1 || filtered.Entries[0].Path != "docs/api.md" {
		t.Fatalf("unexpected query result: %+v err=%v", filtered, err)
	}

	// Markdown / 代码 / 截断 / 图片 base64 读取。
	mdView, err := svc.ReadWorkspaceFile(ReadFileRequest{Scope: "repo", RunDir: outDir, Path: "docs/api.md"})
	if err != nil || mdView.Kind != "markdown" || !strings.Contains(mdView.Content, "GET /health") {
		t.Fatalf("unexpected md view: %+v err=%v", mdView, err)
	}
	bigView, err := svc.ReadWorkspaceFile(ReadFileRequest{Scope: "repo", RunDir: outDir, Path: "big.txt"})
	if err != nil || !bigView.Truncated || len(bigView.Content) != MaxFilePreviewBytes {
		t.Fatalf("expected truncated big file: truncated=%v len=%d err=%v", bigView.Truncated, len(bigView.Content), err)
	}
	imgView, err := svc.ReadWorkspaceFile(ReadFileRequest{Scope: "repo", RunDir: outDir, Path: "docs/preview.png"})
	if err != nil || imgView.Kind != "image" || imgView.MimeType != "image/png" || imgView.DataBase64 == "" {
		t.Fatalf("unexpected img view: %+v err=%v", imgView, err)
	}

	// 安全边界：拒绝 .. 越界、绝对路径和 .git。
	for _, bad := range []string{"../secret.txt", ".git/config", filepath.Join(repo, "p.go")} {
		if _, err := svc.ReadWorkspaceFile(ReadFileRequest{Scope: "repo", RunDir: outDir, Path: bad}); err == nil {
			t.Fatalf("expected security rejection for %q", bad)
		}
	}

	// 若系统允许创建符号链接，验证符号链接逃逸被拒绝。
	outsideFile := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err == nil {
		linkPath := filepath.Join(repo, "escape.txt")
		if err := os.Symlink(outsideFile, linkPath); err == nil {
			if _, rerr := svc.ReadWorkspaceFile(ReadFileRequest{Scope: "repo", RunDir: outDir, Path: "escape.txt"}); rerr == nil {
				t.Fatal("expected symlink escape rejected")
			}
		}
	}

	// 摘要与可预览产物清单。
	arts, err := svc.ListRunArtifacts(outDir)
	if err != nil {
		t.Fatalf("ListRunArtifacts failed: %v", err)
	}
	if arts.Summary.PlanRevision != 1 || arts.Summary.Brief != task.Brief {
		t.Fatalf("unexpected summary digest: %+v", arts.Summary)
	}
	hasPlan := slices.ContainsFunc(arts.Artifacts, func(a ArtifactItem) bool {
		return a.Scope == "run" && a.Path == "plan/rev-1.md" && a.Category == "plan"
	})
	hasDoc := slices.ContainsFunc(arts.Artifacts, func(a ArtifactItem) bool {
		return a.Scope == "repo" && a.Path == "docs/api.md" && a.Category == "doc"
	})
	hasImg := slices.ContainsFunc(arts.Artifacts, func(a ArtifactItem) bool {
		return a.Scope == "repo" && a.Path == "docs/preview.png" && a.Category == "image"
	})
	if !hasPlan || !hasDoc || !hasImg {
		t.Fatalf("expected plan/doc/img artifacts, got %+v", arts.Artifacts)
	}

	// WriteWorkspaceFile 安全写回与越界拦截。
	updated, err := svc.WriteWorkspaceFile(WriteFileRequest{
		Repo:    repo,
		Path:    "docs/api.md",
		Content: "# API Updated\n\n| Key | Val |\n| --- | --- |\n| a | b |\n",
	})
	if err != nil {
		t.Fatalf("WriteWorkspaceFile failed: %v", err)
	}
	if !strings.Contains(updated.Content, "# API Updated") {
		t.Fatalf("expected updated markdown content, got %q", updated.Content)
	}
	if _, err := svc.WriteWorkspaceFile(WriteFileRequest{Repo: repo, Path: ".git/config", Content: "bad"}); err == nil {
		t.Fatal("expected .git/config write rejected")
	}
	if _, err := svc.WriteWorkspaceFile(WriteFileRequest{Repo: repo, Path: "../escape.md", Content: "bad"}); err == nil {
		t.Fatal("expected traversal write rejected")
	}
}

func TestListWorkspaceFilesShallowReturnsAllTopLevel(t *testing.T) {
	root := t.TempDir()
	// 在 .agents 下塞入 520 个文件，确认旧递归 500 上限不再截断根目录兄弟项。
	deepDir := filepath.Join(root, ".agents", "many")
	if err := os.MkdirAll(deepDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 520; i++ {
		name := filepath.Join(deepDir, "f-"+itoa(i)+".md")
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"cmd", "internal"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# root"), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	res, err := svc.ListWorkspaceFiles(WorkspaceFilesRequest{Repo: root, Shallow: true})
	if err != nil {
		t.Fatalf("shallow ListWorkspaceFiles failed: %v", err)
	}
	if res.Truncated {
		t.Fatalf("shallow listing must not be truncated")
	}
	wantNames := map[string]bool{".agents": false, "cmd": false, "internal": false, "README.md": false}
	for _, e := range res.Entries {
		if _, ok := wantNames[e.Name]; ok {
			wantNames[e.Name] = true
		}
	}
	for name, seen := range wantNames {
		if !seen {
			t.Fatalf("expected top-level entry %q in shallow result: %+v", name, res.Entries)
		}
	}
}
