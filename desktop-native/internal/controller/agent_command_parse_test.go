package controller

import (
	"slices"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestParseAgentCommandLine(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantID    string
		wantLabel string
		wantProto app.Protocol
		wantDrv   string
		wantCmd   string
		wantArgs  []string
		wantErr   string
	}{
		{
			name:      "npx_scoped_acp",
			raw:       `npx @scope/my-agent --acp`,
			wantID:    "my-agent-acp",
			wantLabel: "My Agent (ACP)",
			wantProto: app.Protocol("acp"),
			wantDrv:   "acp",
			wantCmd:   "npx",
			wantArgs:  []string{"@scope/my-agent", "--acp"},
		},
		{
			name:      "opencode_acp",
			raw:       `opencode acp`,
			wantID:    "opencode-acp",
			wantLabel: "OpenCode (ACP)",
			wantProto: app.Protocol("acp"),
			wantDrv:   "acp",
			wantCmd:   "opencode",
			wantArgs:  []string{"acp"},
		},
		{
			name:      "codex_acp_binary_name",
			raw:       `codex-acp --model "gpt-5"`,
			wantID:    "codex-acp",
			wantLabel: "Codex (ACP)",
			wantProto: app.Protocol("acp"),
			wantDrv:   "acp",
			wantCmd:   "codex-acp",
			wantArgs:  []string{"--model", "gpt-5"},
		},
		{
			name:      "generic_cli_with_quoted_arg",
			raw:       `mytool --prompt "hello world"`,
			wantID:    "mytool",
			wantLabel: "Mytool",
			wantProto: app.Protocol("cli"),
			wantDrv:   "cli-template",
			wantCmd:   "mytool",
			wantArgs:  []string{"--prompt", "hello world"},
		},
		{
			name:    "empty_input",
			raw:     "   ",
			wantErr: "请粘贴完整启动命令",
		},
		{
			name:    "unclosed_quote",
			raw:     `mytool --name "broken`,
			wantErr: "未闭合的引号",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, errMsg := ParseAgentCommandLine(tc.raw)
			if tc.wantErr != "" {
				if !strings.Contains(errMsg, tc.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tc.wantErr, errMsg)
				}
				return
			}
			if errMsg != "" {
				t.Fatalf("unexpected error: %s", errMsg)
			}
			if got.ID != tc.wantID || got.Label != tc.wantLabel || got.Protocol != tc.wantProto || got.Driver != tc.wantDrv || got.Command != tc.wantCmd || !slices.Equal(got.Args, tc.wantArgs) {
				t.Fatalf("ParseAgentCommandLine(%q) = %+v, want id=%q label=%q proto=%q drv=%q cmd=%q args=%v",
					tc.raw, got, tc.wantID, tc.wantLabel, tc.wantProto, tc.wantDrv, tc.wantCmd, tc.wantArgs)
			}
			if !workflow.ValidProfileID(got.ID) {
				t.Fatalf("generated invalid profile id: %q", got.ID)
			}
		})
	}
}

func TestGroupAgentEntriesPrefersACPPrimaryAndFriendlyLabels(t *testing.T) {
	entries := []app.AgentEntry{
		{Profile: app.AgentProfile{ID: "codex-cli", Label: "Codex CLI", Protocol: "cli"}, Available: true},
		{Profile: app.AgentProfile{ID: "codex-acp", Label: "Codex (ACP)", Protocol: "acp"}, Available: true},
		{Profile: app.AgentProfile{ID: "claude-cli", Label: "Claude Code CLI", Protocol: "cli"}, Available: true},
		{Profile: app.AgentProfile{ID: "claude-agent-acp", Label: "Claude Code (ACP)", Protocol: "acp"}, Available: false},
		{Profile: app.AgentProfile{ID: "opencode-acp", Label: "OpenCode (ACP)", Protocol: "acp"}, Available: true},
		{Profile: app.AgentProfile{ID: "custom-tool", Label: "My Tool", Protocol: "cli"}, Available: true},
	}

	groups := GroupAgentEntries(entries)
	if len(groups) != 4 {
		t.Fatalf("expected 4 display groups, got %d: %+v", len(groups), groups)
	}
	if groups[0].Key != "codex" || groups[0].Primary.Profile.ID != "codex-acp" || len(groups[0].Fallbacks) != 1 || groups[0].Fallbacks[0].Profile.ID != "codex-cli" {
		t.Fatalf("unexpected codex group: %+v", groups[0])
	}
	if groups[1].Key != "claude" || groups[1].Primary.Profile.ID != "claude-cli" || len(groups[1].Fallbacks) != 1 || groups[1].Fallbacks[0].Profile.ID != "claude-agent-acp" {
		t.Fatalf("expected available claude-cli ahead of missing claude-agent-acp: %+v", groups[1])
	}
	if groups[2].Title != "OpenCode" || AgentChannelLabel(groups[2].Primary, false) != "ACP" {
		t.Fatalf("unexpected opencode group: %+v", groups[2])
	}
	if AgentChannelLabel(groups[0].Fallbacks[0], true) != "兼容 CLI" {
		t.Fatalf("expected fallback label '兼容 CLI'")
	}
	if FriendlyRoleLabel(workflow.RolePlanner) != "规划" || FriendlyRoleLabel(workflow.RoleBuilder) != "实现" || FriendlyRoleLabel(workflow.RoleReviewer) != "审查" {
		t.Fatal("unexpected friendly role labels")
	}
	if AgentModeLabel("acp") != "标准 ACP" || AgentModeLabel("cli") != "通用命令行" {
		t.Fatal("unexpected agent mode labels")
	}
}
