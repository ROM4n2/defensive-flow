package executor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestParseReviewOutput(t *testing.T) {
	cand := strings.Repeat("a", 40)

	t.Run("raw_json_approve", func(t *testing.T) {
		rep, err := ParseReviewOutput(`{"verdict":"approve","summary":"looks good","issues":[]}`, 1, cand, "codex-cli")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Verdict != "approve" || rep.Attempt != 1 || rep.Candidate != cand || rep.ReviewerProfile != "codex-cli" {
			t.Fatalf("unexpected report: %+v", rep)
		}
	})

	t.Run("fenced_json_reject", func(t *testing.T) {
		raw := "Here is my review:\n```json\n{\"verdict\":\"reject\",\"summary\":\"missing guard\",\"issues\":[{\"severity\":\"high\",\"file\":\"a.go\",\"message\":\"check nil\"}]}\n```\nDone."
		rep, err := ParseReviewOutput(raw, 2, cand, "agy-acp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Verdict != "reject" || len(rep.Issues) != 1 || rep.Issues[0].File != "a.go" {
			t.Fatalf("unexpected report: %+v", rep)
		}
	})

	t.Run("invalid_outputs_rejected", func(t *testing.T) {
		bad := []string{
			"",
			"looks good to me!",
			`{"verdict":"maybe","summary":"unsure"}`,
			`{"verdict":"approve","summary":""}`,
			`{"verdict":"approve","summary":"ok","extra":true}`,
		}
		for _, raw := range bad {
			if _, err := ParseReviewOutput(raw, 1, cand, "codex-cli"); err == nil {
				t.Fatalf("expected error for invalid review output %q", raw)
			}
		}
	})
}

func TestProfileRegistryAndExtraLoad(t *testing.T) {
	reg := DefaultProfileRegistry()
	profiles := reg.List()
	if len(profiles) < 4 {
		t.Fatalf("expected at least 4 default profiles, got %d", len(profiles))
	}
	for _, id := range []string{"agy-acp", "opencode-acp", "codebuddy-acp", "copilot-acp", "claude-agent-acp", "codex-cli", "claude-cli"} {
		if _, err := reg.Get(id); err != nil {
			t.Fatalf("missing default profile %q: %v", id, err)
		}
	}

	// 验证自定义扩展配置文件可加载新 Profile。
	dir := t.TempDir()
	extraPath := filepath.Join(dir, "agents.json")
	raw := `[{"id":"custom-extra-acp","label":"Custom Extra ACP","protocol":"acp","driver":"acp","command":"custom-extra-nonexistent","args":["--acp"],"roles":["planner","builder","reviewer"]}]`
	if err := os.WriteFile(extraPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reg.LoadExtraProfiles(extraPath); err != nil {
		t.Fatalf("LoadExtraProfiles failed: %v", err)
	}
	cb, err := reg.Get("custom-extra-acp")
	if err != nil || cb.Protocol != ProtocolACP || len(cb.Roles) != 3 || cb.Roles[0] != workflow.RolePlanner {
		t.Fatalf("unexpected loaded profile: %+v err=%v", cb, err)
	}

	avail := reg.Probe(t.Context())
	foundExtra := false
	for _, a := range avail {
		if a.Profile.ID == "custom-extra-acp" {
			foundExtra = true
			if a.Available {
				t.Fatalf("expected nonexistent command to be unavailable: %+v", a)
			}
		}
	}
	if !foundExtra {
		t.Fatal("custom-extra-acp missing from Probe result")
	}
}
