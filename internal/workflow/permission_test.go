package workflow

import (
	"encoding/json"
	"testing"
	"time"
)

func TestClonePermissionPromptAndJSON(t *testing.T) {
	orig := []PermissionPrompt{
		{
			RequestID:  "perm-1",
			SessionKey: "s1",
			LaneID:     "main",
			ProfileID:  "opencode-acp",
			ToolCallID: "tc-1",
			Title:      "编辑文件",
			Kind:       "edit",
			Paths:      []string{"a.go", "b.go"},
			Detail:     "diff",
			Options: []PermissionOption{
				{ID: "allow-once", Name: "允许一次", Kind: "allow_once"},
				{ID: "reject-once", Name: "拒绝", Kind: "reject_once"},
			},
			CreatedAt: time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC),
		},
	}

	cp := ClonePermissionPrompts(orig)
	cp[0].Paths[0] = "mutated.go"
	cp[0].Options[0].Name = "mutated"

	if orig[0].Paths[0] != "a.go" || orig[0].Options[0].Name != "允许一次" {
		t.Fatalf("original mutated: %+v", orig[0])
	}

	raw, err := json.Marshal(orig[0])
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded PermissionPrompt
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if decoded.RequestID != "perm-1" || len(decoded.Options) != 2 || len(decoded.Paths) != 2 {
		t.Fatalf("roundtrip mismatch: %+v", decoded)
	}
}
