package controller

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestPasteDeduplicatorWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	d := NewPasteDeduplicator(400*time.Millisecond, func() time.Time { return now })
	payload := []byte("fake-png-bytes")
	if d.IsDuplicate("s1:main", payload) {
		t.Fatal("first paste must not be duplicate")
	}
	now = now.Add(200 * time.Millisecond)
	if !d.IsDuplicate("s1:main", payload) {
		t.Fatal("second paste within 400ms must be deduped")
	}
	if d.IsDuplicate("s1:trib1", payload) {
		t.Fatal("different lane must not be deduped")
	}
	now = now.Add(300 * time.Millisecond)
	if d.IsDuplicate("s1:main", payload) {
		t.Fatal("paste after window must be accepted")
	}
}

func TestBuildAttachmentsFromBytesAndPath(t *testing.T) {
	// 最小合法 PNG 魔数头（足以被 http.DetectContentType 识别为 image/png）。
	pngHeader := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d}
	att, err := BuildImageAttachmentFromBytes(1, pngHeader, "")
	if err != nil {
		t.Fatalf("BuildImageAttachmentFromBytes: %v", err)
	}
	if att.Kind != workflow.AttachmentKindImage || att.MimeType != "image/png" || att.Name != "screenshot-1.png" {
		t.Fatalf("unexpected image attachment: %+v", att)
	}
	if _, err := BuildImageAttachmentFromBytes(2, []byte("plain text"), ""); err == nil {
		t.Fatal("expected error for non-image bytes")
	}

	dir := t.TempDir()
	if _, err := BuildAttachmentFromPath(3, dir); err == nil {
		t.Fatal("expected directory rejection")
	}
	txt := filepath.Join(dir, "error.log")
	if err := os.WriteFile(txt, []byte("boom"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileAtt, err := BuildAttachmentFromPath(4, txt)
	if err != nil || fileAtt.Kind != workflow.AttachmentKindFile || fileAtt.Name != "error.log" {
		t.Fatalf("unexpected file attachment: att=%+v err=%v", fileAtt, err)
	}
	img := filepath.Join(dir, "cap.png")
	if err := os.WriteFile(img, pngHeader, 0o644); err != nil {
		t.Fatal(err)
	}
	imgAtt, err := BuildAttachmentFromPath(5, img)
	if err != nil || imgAtt.Kind != workflow.AttachmentKindImage || len(imgAtt.Data) != len(pngHeader) {
		t.Fatalf("unexpected disk image attachment: att=%+v err=%v", imgAtt, err)
	}
}
