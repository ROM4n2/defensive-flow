package workflow

import (
	"encoding/json"
	"testing"
	"time"
)

func TestHasSlashCommandNormalizesNames(t *testing.T) {
	cmds := []SlashCommand{
		{Name: " /Compact "},
		{Name: "help"},
	}
	if !HasSlashCommand(cmds, "compact") || !HasSlashCommand(cmds, "/COMPACT") {
		t.Fatal("expected normalized slash command match")
	}
	if HasSlashCommand(cmds, "review") {
		t.Fatal("unexpected match for undeclared slash command")
	}
	if HasSlashCommand(nil, "compact") {
		t.Fatal("nil slash command list must not match")
	}
}

func TestCloneSessionControlsIsolationAndJSON(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	orig := SessionControlsSnapshot{
		SessionKey: "s1",
		LaneID:     "main",
		ProfileID:  "agy-acp",
		Connected:  true,
		Commands: []SlashCommand{
			{Name: "compact", Description: "压缩上下文", InputHint: "note", Source: "agent"},
		},
		ConfigOptions: []SessionConfigOption{
			{
				ID:           "model",
				Name:         "Model",
				Category:     "model",
				CurrentValue: "gemini-4-neon",
				Options: []ConfigOptionChoice{
					{Value: "gemini-4-neon", Name: "Gemini Neon", Group: "Gemini"},
				},
			},
		},
		CurrentMode: "default",
		AvailableModes: []ConfigOptionChoice{
			{Value: "default", Name: "Default"},
		},
		Usage:     &ContextWindowUsage{Used: 1200, Size: 1048576, UpdatedAt: now},
		UpdatedAt: now,
	}

	cp := CloneSessionControls(orig)
	cp.Commands[0].Name = "mutated"
	cp.ConfigOptions[0].Options[0].Name = "mutated"
	cp.AvailableModes[0].Name = "mutated"
	cp.Usage.Used = 9999

	if orig.Commands[0].Name != "compact" {
		t.Fatalf("commands mutated: %+v", orig.Commands)
	}
	if orig.ConfigOptions[0].Options[0].Name != "Gemini Neon" {
		t.Fatalf("config options mutated: %+v", orig.ConfigOptions)
	}
	if orig.AvailableModes[0].Name != "Default" {
		t.Fatalf("available modes mutated: %+v", orig.AvailableModes)
	}
	if orig.Usage.Used != 1200 {
		t.Fatalf("usage mutated: %+v", orig.Usage)
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded SessionControlsSnapshot
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if !decoded.Connected || decoded.Usage == nil || decoded.Usage.Size != 1048576 || decoded.Commands[0].InputHint != "note" {
		t.Fatalf("roundtrip mismatch: %+v", decoded)
	}
}
