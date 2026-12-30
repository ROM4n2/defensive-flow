package executor

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestBuildACPPromptBlocksImageAndResourceLink(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	atts := []workflow.PromptAttachment{
		{ID: "i1", Kind: workflow.AttachmentKindImage, Name: "ui.png", MimeType: "image/png", Data: png},
		{ID: "f1", Kind: workflow.AttachmentKindFile, Name: "notes.md", Path: "docs/notes.md"},
	}

	blocks := buildACPPromptBlocks("看看这个布局", atts, true)
	if len(blocks) != 3 {
		t.Fatalf("expected 3 blocks (text + image + resource_link), got %d", len(blocks))
	}
	if blocks[0].Text == nil || blocks[0].Text.Text != "看看这个布局" {
		t.Fatalf("unexpected text block: %+v", blocks[0])
	}
	if blocks[1].Image == nil || blocks[1].Image.MimeType != "image/png" || blocks[1].Image.Data == "" {
		t.Fatalf("expected ImageBlock, got %+v", blocks[1])
	}
	if blocks[2].ResourceLink == nil || !strings.HasPrefix(blocks[2].ResourceLink.Uri, "file://") {
		t.Fatalf("expected ResourceLinkBlock with file:// URI, got %+v", blocks[2])
	}
}

func TestBuildACPPromptBlocksFallbackWhenImageUnsupported(t *testing.T) {
	diskPath := filepath.Join(t.TempDir(), "disk.png")
	atts := []workflow.PromptAttachment{
		{ID: "i1", Kind: workflow.AttachmentKindImage, Name: "clip.png", MimeType: "image/png", Data: []byte("abc")},
		{ID: "i2", Kind: workflow.AttachmentKindImage, Name: "disk.png", MimeType: "image/png", Path: diskPath, Data: []byte("abc")},
	}
	blocks := buildACPPromptBlocks("分析截图", atts, false)
	if len(blocks) != 2 {
		t.Fatalf("expected text + 1 resource_link fallback, got %d", len(blocks))
	}
	if blocks[0].Text == nil || !strings.Contains(blocks[0].Text.Text, "clip.png") || !strings.Contains(blocks[0].Text.Text, "不支持直接接收") {
		t.Fatalf("expected fallback hint in text block, got %+v", blocks[0])
	}
	if blocks[1].ResourceLink == nil || !strings.HasPrefix(blocks[1].ResourceLink.Uri, "file:///") || !strings.HasSuffix(blocks[1].ResourceLink.Uri, "/disk.png") {
		t.Fatalf("expected file:/// URI resource_link, got %+v", blocks[1])
	}
	note := buildCLIAttachmentNote(atts)
	if !strings.Contains(note, "clip.png") || !strings.Contains(note, "disk.png") {
		t.Fatalf("unexpected CLI attachment note: %q", note)
	}
}

func TestSeedControlsRecordsImageCapability(t *testing.T) {
	c := &acpClient{}
	c.seedControlsFromSetup(acpSessionSetupResult{}, "", true, true)
	snap := c.controlsSnapshot()
	if !snap.AudioInputSupported || !snap.ImageInputSupported {
		t.Fatalf("expected audio and image capabilities true, got audio=%v image=%v", snap.AudioInputSupported, snap.ImageInputSupported)
	}
}
