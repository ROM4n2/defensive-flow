package app

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestSendSessionMessageAttachmentsOnlyAndNoRawPersistence(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	inRepoFile := filepath.Join(repo, "README.md")
	if err := os.WriteFile(inRepoFile, []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(t.TempDir(), "outside-log.txt")
	if err := os.WriteFile(outsideFile, []byte("err"), 0o644); err != nil {
		t.Fatal(err)
	}

	var gotReq executor.SessionTurnRequest
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		gotReq = req
		return executor.InvokeResult{Text: "收到附件", SessionID: "s-att"}, nil
	})
	svc, sessDir := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	rawPNG := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3, 4}
	res, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "",
		Attachments: []workflow.PromptAttachment{
			{ID: "i1", Kind: workflow.AttachmentKindImage, Name: "shot.png", MimeType: "image/png", Data: rawPNG},
			{ID: "f1", Kind: workflow.AttachmentKindFile, Name: "README.md", Path: inRepoFile, SizeBytes: 7},
			{ID: "f2", Kind: workflow.AttachmentKindFile, Name: "outside-log.txt", Path: outsideFile, SizeBytes: 3},
		},
	})
	if err != nil {
		t.Fatalf("SendSessionMessage attachment-only failed: %v", err)
	}
	if len(gotReq.Attachments) != 3 || len(gotReq.Attachments[0].Data) != len(rawPNG) {
		t.Fatalf("expected raw attachments forwarded to runtime, got %+v", gotReq.Attachments)
	}
	if res.User.Content != defaultAttachmentPrompt {
		t.Fatalf("expected default prompt %q, got %q", defaultAttachmentPrompt, res.User.Content)
	}
	if len(res.User.Attachments) != 3 || res.User.Attachments[1].RelPath != "README.md" || res.User.Attachments[2].RelPath != "outside-log.txt" {
		t.Fatalf("unexpected summaries: %+v", res.User.Attachments)
	}

	msgPath := filepath.Join(sessDir, created.Session.ID, sessionMessagesFileName)
	data, err := os.ReadFile(msgPath)
	if err != nil {
		t.Fatalf("read persisted messages: %v", err)
	}
	b64 := base64.StdEncoding.EncodeToString(rawPNG)
	if strings.Contains(string(data), b64) || strings.Contains(string(data), outsideFile) {
		t.Fatalf("persisted session JSON must not contain raw base64 or outside absolute path: %s", string(data))
	}
}
