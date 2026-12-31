package app

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestBuildSessionMarkdownCleanFullAndRedaction(t *testing.T) {
	runParallel(t)
	longDetail := strings.Repeat("日志", 2600)
	homeRoot := "C:" + `\Users` + `\Alice`
	projRoot := "D:" + `\secret` + `\proj`
	tmpShot := "D:" + `\tmp` + `\shot.png`
	sv := SessionView{
		Session: SessionRecord{
			ID:        "sess-1",
			RepoName:  "demo-repo",
			Title:     "修复: " + projRoot + `\api?`,
			ProfileID: "claude-code",
		},
		Messages: []SessionMessage{
			{
				ID:          "m1",
				Sender:      "user",
				Content:     "请检查 " + homeRoot + `\proj\main.go 附带 sk-1234567890abcdef`,
				Attachments: []workflow.AttachmentSummary{{Name: tmpShot}},
			},
			{
				ID:        "m2",
				Sender:    "assistant",
				ProfileID: "claude-code",
				Thinking:  "先排查路径",
				Content:   "已定位问题。",
				Tools: []SessionToolEvent{
					{Kind: "read", Title: "读取文件", Status: "completed", Path: projRoot + `\main.go`, Detail: longDetail},
				},
				Confluence: &ConfluenceCard{
					Tier:               "L2",
					Reason:             "越界路径 " + homeRoot + `\x`,
					SystemicSuggestion: "补齐门禁",
				},
			},
		},
	}

	clean := BuildSessionMarkdown(sv, nil, SessionExportClean)
	if clean.Format != SessionExportClean || clean.MessageCount != 2 {
		t.Fatalf("unexpected clean result: %+v", clean)
	}
	if strings.Contains(clean.Markdown, "思考过程") || strings.Contains(clean.Markdown, "执行过程（1 项工具调用）") {
		t.Fatalf("clean export must omit thinking/tools:\n%s", clean.Markdown)
	}
	for _, secret := range []string{homeRoot, projRoot, tmpShot, "sk-1234567890abcdef"} {
		if strings.Contains(clean.Markdown, secret) {
			t.Fatalf("export leaked sensitive text %q:\n%s", secret, clean.Markdown)
		}
	}
	if strings.ContainsAny(clean.Filename, `<>:"/\|?*`) || !strings.HasSuffix(clean.Filename, ".md") {
		t.Fatalf("unsafe Windows filename: %q", clean.Filename)
	}

	full := BuildSessionMarkdown(sv, nil, SessionExportFull)
	if full.Format != SessionExportFull || !strings.HasSuffix(full.Filename, "-full.md") {
		t.Fatalf("unexpected full filename/format: %+v", full)
	}
	if !strings.Contains(full.Markdown, "思考过程") || !strings.Contains(full.Markdown, "执行过程（1 项工具调用）") || !strings.Contains(full.Markdown, "…（已截断）") {
		t.Fatalf("full export missing thinking/tools/truncation:\n%s", full.Markdown)
	}

	tv := &TributaryView{
		Tributary: TributaryRecord{ID: "t-1", Title: "支流任务", WorkerProfile: "codex-cli", WorktreeBranch: "feat/x", LatestCommitSHA: "abcdef1234567890"},
		Messages:  []SessionMessage{{ID: "tm1", Sender: "assistant", Content: "已完成改动"}},
	}
	tribRes := BuildSessionMarkdown(sv, tv, SessionExportClean)
	if !strings.Contains(tribRes.Title, "支流任务") || !strings.Contains(tribRes.Markdown, "abcdef12") || !strings.Contains(tribRes.Markdown, "codex-cli") || tribRes.MessageCount != 1 {
		t.Fatalf("unexpected tributary export: %+v", tribRes)
	}
}

func TestBuildSessionMarkdownCompactionBlockAndRedaction(t *testing.T) {
	runParallel(t)
	homeRoot := "C:" + `\Users` + `\Alice`
	sv := SessionView{
		Session: SessionRecord{ID: "sess-cmp", RepoName: "demo", Title: "压缩测试", ProfileID: "claude-code"},
		Messages: []SessionMessage{
			{
				ID:     "m-cmp",
				Sender: "assistant",
				Compaction: &workflow.CompactionResult{
					Outcome:                     workflow.CompactionOutcomeCompleted,
					Reason:                      "完成压缩 " + homeRoot + `\repo`,
					Summary:                     "保留决策 sk-abcdef1234567890",
					DeniedWrites:                1,
					WorktreeDrifted:             true,
					AuthoritativeStatePreserved: true,
				},
			},
		},
	}

	clean := BuildSessionMarkdown(sv, nil, SessionExportClean)
	if !strings.Contains(clean.Markdown, "上下文压缩") || !strings.Contains(clean.Markdown, "completed") || !strings.Contains(clean.Markdown, "权威状态已保留") {
		t.Fatalf("clean compaction export missing expected text:\n%s", clean.Markdown)
	}
	if strings.Contains(clean.Markdown, "压缩摘要（仅作可观测参考）") {
		t.Fatalf("clean export must omit compaction summary details:\n%s", clean.Markdown)
	}
	if strings.Contains(clean.Markdown, homeRoot) {
		t.Fatalf("clean compaction export leaked host path:\n%s", clean.Markdown)
	}

	full := BuildSessionMarkdown(sv, nil, SessionExportFull)
	if !strings.Contains(full.Markdown, "压缩摘要（仅作可观测参考）") || strings.Contains(full.Markdown, "sk-abcdef1234567890") {
		t.Fatalf("full compaction export missing summary or leaked secret:\n%s", full.Markdown)
	}
}
