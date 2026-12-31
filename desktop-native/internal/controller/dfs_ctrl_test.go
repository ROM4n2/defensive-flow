package controller

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestDiffReviewCommentQueueAndBundleFormat(t *testing.T) {
	var list []DiffReviewComment
	// 空批注忽略。
	list = AddDiffReviewComment(list, DiffReviewComment{Path: "a.go", Comment: "   "})
	if len(list) != 0 {
		t.Fatalf("empty comment should be ignored, got %+v", list)
	}

	longSnippet := "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10"
	list = AddDiffReviewComment(list, DiffReviewComment{
		Path:         "internal/app/dfs_cli.go",
		StartLine:    12,
		EndLine:      18,
		CandidateSHA: "0123456789abcdef",
		Snippet:      longSnippet,
		Comment:      "请确认这里超时上限是否合理",
	})
	list = AddDiffReviewComment(list, DiffReviewComment{
		Path:      "docs/roadmap.md",
		StartLine: 5,
		Comment:   "补上 PR 编号",
	})
	if len(list) != 2 {
		t.Fatalf("expected 2 comments, got %d", len(list))
	}
	if strings.Contains(list[0].Snippet, "l9") {
		t.Fatalf("snippet should be truncated to 8 lines, got %q", list[0].Snippet)
	}

	bundle := FormatDiffReviewBundle(list)
	if !strings.Contains(bundle, "Diff 行内审阅批注（2 条）") ||
		!strings.Contains(bundle, "internal/app/dfs_cli.go:L12-L18") ||
		!strings.Contains(bundle, "01234567") ||
		!strings.Contains(bundle, "docs/roadmap.md:L5") {
		t.Fatalf("unexpected formatted bundle:\n%s", bundle)
	}

	list = RemoveDiffReviewComment(list, list[0].ID)
	if len(list) != 1 || list[0].Path != "docs/roadmap.md" {
		t.Fatalf("unexpected list after removal: %+v", list)
	}
}

func TestControllerDFSDelegation(t *testing.T) {
	ctrl := NewWorkbenchController(&fakeBackend{}, ControllerCallbacks{})
	defer ctrl.Close()

	if _, err := ctrl.InspectDFSStatus("repo"); err != nil {
		t.Fatalf("InspectDFSStatus failed: %v", err)
	}
	if _, err := ctrl.RunDFSCommand(app.RunDFSCommandRequest{Repo: "repo", Action: "run"}); err != nil {
		t.Fatalf("RunDFSCommand failed: %v", err)
	}
	if _, err := ctrl.PreviewDFSToml("repo"); err != nil {
		t.Fatalf("PreviewDFSToml failed: %v", err)
	}
	if _, err := ctrl.WriteDFSToml(app.WriteDFSTomlRequest{Repo: "repo", Content: "[tests]\n", Confirmed: true}); err != nil {
		t.Fatalf("WriteDFSToml failed: %v", err)
	}
}
