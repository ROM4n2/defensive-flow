package workflow

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidatePromptAttachmentsAndJSONOmitsData(t *testing.T) {
	raw := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	atts := []PromptAttachment{
		{ID: "a1", Kind: AttachmentKindImage, Name: "shot.png", MimeType: "image/png", Data: raw, SizeBytes: int64(len(raw))},
		{ID: "a2", Kind: AttachmentKindFile, Name: "main.go", Path: "cmd/main.go", SizeBytes: 120},
	}
	if err := ValidatePromptAttachments(atts); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	encoded, err := json.Marshal(atts[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(encoded), "data") {
		t.Fatalf("PromptAttachment JSON must omit Data field, got %s", encoded)
	}
	sums := SummarizeAttachments(atts)
	if len(sums) != 2 || sums[0].Kind != AttachmentKindImage || sums[1].Name != "main.go" {
		t.Fatalf("unexpected summaries: %+v", sums)
	}
}

func TestValidatePromptAttachmentsRejectsInvalidInputs(t *testing.T) {
	tooMany := make([]PromptAttachment, MaxAttachmentsPerTurn+1)
	for i := range tooMany {
		tooMany[i] = PromptAttachment{ID: "f", Kind: AttachmentKindFile, Name: "a.txt", Path: "a.txt"}
	}
	if err := ValidatePromptAttachments(tooMany); err == nil {
		t.Fatal("expected error for exceeding MaxAttachmentsPerTurn")
	}
	oversize := []PromptAttachment{{
		ID: "img", Kind: AttachmentKindImage, Name: "big.png", MimeType: "image/png",
		Data: make([]byte, MaxImageAttachmentBytes+1),
	}}
	if err := ValidatePromptAttachments(oversize); err == nil {
		t.Fatal("expected error for oversized image")
	}
	badMime := []PromptAttachment{{
		ID: "img", Kind: AttachmentKindImage, Name: "bad.png", MimeType: "text/plain",
		Data: []byte("abc"),
	}}
	if err := ValidatePromptAttachments(badMime); err == nil {
		t.Fatal("expected error for non-image mime")
	}
	missingPath := []PromptAttachment{{
		ID: "f", Kind: AttachmentKindFile, Name: "a.txt",
	}}
	if err := ValidatePromptAttachments(missingPath); err == nil {
		t.Fatal("expected error for file missing path")
	}
}
