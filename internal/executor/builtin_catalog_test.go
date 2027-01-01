package executor

import (
	"slices"
	"testing"
)

func TestDefaultProfilesIncludeCodeBuddyCopilotAndClaudeACP(t *testing.T) {
	defaults := DefaultProfiles()
	byID := make(map[string]AgentProfile, len(defaults))
	for _, p := range defaults {
		if err := ValidateProfile(p); err != nil {
			t.Fatalf("invalid builtin profile %s: %v", p.ID, err)
		}
		if _, dup := byID[p.ID]; dup {
			t.Fatalf("duplicate builtin profile id %s", p.ID)
		}
		byID[p.ID] = p
	}

	for _, tc := range []struct {
		id   string
		cmd  string
		args []string
	}{
		{id: "codebuddy-acp", cmd: "codebuddy", args: []string{"--acp"}},
		{id: "copilot-acp", cmd: "copilot", args: []string{"--acp"}},
		{id: "claude-agent-acp", cmd: "claude-agent-acp", args: nil},
	} {
		p, ok := byID[tc.id]
		if !ok {
			t.Fatalf("missing builtin profile %s", tc.id)
		}
		if p.Protocol != ProtocolACP || p.Driver != "acp" {
			t.Fatalf("profile %s expected acp/acp, got %s/%s", tc.id, p.Protocol, p.Driver)
		}
		if p.Command != tc.cmd || !slices.Equal(p.Args, tc.args) {
			t.Fatalf("profile %s expected %s %v, got %s %v", tc.id, tc.cmd, tc.args, p.Command, p.Args)
		}
	}

	preferred := PreferredDefaultProfileIDs()
	if len(preferred) == 0 {
		t.Fatal("PreferredDefaultProfileIDs must not be empty")
	}
	for _, id := range preferred {
		if _, ok := byID[id]; !ok {
			t.Fatalf("preferred id %s not found in DefaultProfiles", id)
		}
	}
	if byID[preferred[0]].Protocol != ProtocolACP {
		t.Fatalf("preferred default should be ACP first, got %s", preferred[0])
	}
}

func TestIsCopilotProfileAndCapabilitiesMeta(t *testing.T) {
	for _, tc := range []struct {
		p    AgentProfile
		want bool
	}{
		{AgentProfile{ID: "copilot-acp", Command: "copilot"}, true},
		{AgentProfile{ID: "custom", Command: `C:\Apps\copilot-shim\copilot.exe`}, true},
		{AgentProfile{ID: "custom", Command: "/usr/local/bin/copilot"}, true},
		{AgentProfile{ID: "codebuddy-acp", Command: "codebuddy"}, false},
		{AgentProfile{ID: "agy-acp", Command: "agy"}, false},
	} {
		if got := IsCopilotProfile(tc.p); got != tc.want {
			t.Errorf("IsCopilotProfile(%+v) = %v, want %v", tc.p, got, tc.want)
		}
	}

	caps := buildACPClientCapabilities(AgentProfile{ID: "copilot-acp", Command: "copilot"}, PermNativeShell)
	if !caps.Fs.ReadTextFile || !caps.Fs.WriteTextFile {
		t.Fatalf("expected fs capabilities enabled for native_shell, got %+v", caps.Fs)
	}
	var ghMeta map[string]any
	if err := caps.Meta.Get("github.com/copilot", &ghMeta); err != nil || ghMeta["interactive"] != true {
		t.Fatalf("expected copilot interactive=true meta, got %#v (err=%v)", caps.Meta, err)
	}

	other := buildACPClientCapabilities(AgentProfile{ID: "codebuddy-acp", Command: "codebuddy"}, PermReadOnly)
	if other.Fs.WriteTextFile {
		t.Fatalf("expected write disabled for read_only, got %+v", other.Fs)
	}
	if len(other.Meta) != 0 {
		t.Fatalf("unexpected meta for non-copilot profile: %#v", other.Meta)
	}
}
