package app

import (
	"strings"
	"testing"
)

func TestBuildSanitizedSystemicIssueDraft(t *testing.T) {
	winSecret := strings.Join([]string{"D:", "PrivateWork", "secret-repo", "pkg", "auth.go"}, `\`)
	posixHome := strings.Join([]string{"", "Users", "alice", "workspace", "token.txt"}, "/")

	card := ConfluenceCard{
		TributaryID:        "t-auth",
		Title:              "修复 " + winSecret + " 鉴权回归",
		Tier:               TierL2,
		WorkerProfile:      "codex-acp",
		CommitSHA:          "abcdef1234567890",
		Reason:             "触及共享边界 " + posixHome,
		SystemicSuggestion: "为 " + winSecret + " 增加契约测试，避免 " + posixHome + " 再次泄露",
		VerifyRan:          true,
		VerifyPassed:       false,
		VerifyExitCode:     1,
	}

	draft := BuildSanitizedSystemicIssueDraft(card)
	for _, want := range []string{
		"[Systemic]",
		"`L2`",
		"`t-auth`",
		"`codex-acp`",
		"`abcdef12`",
		"失败（exit 1）",
		"gh issue list",
		"<host-path>",
		"<home-path>",
	} {
		if !strings.Contains(draft, want) {
			t.Fatalf("expected draft to contain %q, got:\n%s", want, draft)
		}
	}
	if strings.Contains(draft, "alice") || strings.Contains(draft, "token.txt") || strings.Contains(draft, "secret-repo") {
		t.Fatalf("draft leaked host path:\n%s", draft)
	}
}
