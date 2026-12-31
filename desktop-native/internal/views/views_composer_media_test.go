package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestWaveAComposerQueueAndAttachmentChips(t *testing.T) {
	st := NewUIState()
	sess := &app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "demo", Title: "Wave A", ProfileID: "coord"},
		Messages: []app.SessionMessage{
			{
				ID:      "u1",
				Sender:  "user",
				Content: "看这张图",
				Attachments: []workflow.AttachmentSummary{
					{Kind: workflow.AttachmentKindImage, Name: "shot.png", MimeType: "image/png", SizeBytes: 2048},
				},
			},
		},
	}
	st.ActiveSession.Set(sess)
	st.ActiveLane.Set("main")
	st.SetMainSending("s1", true)
	st.DraftMain.Set("补充一条约束")
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{Connected: true, ImageInputSupported: false})
	st.Media.SetQueueForLane("s1:main", controller.LaneQueueState{
		Paused:      true,
		PauseReason: "上一轮出错",
		Items:       []controller.QueuedPrompt{{ID: "q1", Text: "下一步跑单测"}},
	})
	st.Media.SetAttachmentsForLane("s1:main", []workflow.PromptAttachment{
		{ID: "a1", Kind: workflow.AttachmentKindImage, Name: "ui.png", MimeType: "image/png", SizeBytes: 4096},
		{ID: "a2", Kind: workflow.AttachmentKindFile, Name: "app.log", Path: "app.log", SizeBytes: 1024},
	})

	var enqueuedMsg, resumedLane, editedID, removedAttID string
	var enqueuedAtts int
	sh := NewWorkbenchShell(st, Actions{
		ComposerMediaActions: ComposerMediaActions{
			OnEnqueuePrompt: func(_ string, msg, _ string, atts []workflow.PromptAttachment) {
				enqueuedMsg = msg
				enqueuedAtts = len(atts)
			},
			OnResumeQueue:      func(lk string) { resumedLane = lk },
			OnEditQueued:       func(_, id string) { editedID = id },
			OnRemoveAttachment: func(_, id string) { removedAttID = id },
			OnPickAttachments:  func(string) {},
		},
	})
	tt := ui.NewTester(sh.Render, 1320, 860)
	tt.SetScale(1.5)
	tt.Frame()

	allText := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"待发送队列 (1)", "下一步跑单测", "已暂停 · 上一轮出错", "继续发送", "ui.png", "app.log", "未声明图像直传", "图片 · shot.png"} {
		if !strings.Contains(allText, want) {
			t.Fatalf("missing expected Wave A text %q in:\n%s", want, allText)
		}
	}

	tt.Click("继续发送队列")
	tt.Click("编辑队列:q1")
	tt.Click("移除附件:a2")
	tt.Click("入队")
	tt.Frame()

	if resumedLane != "s1:main" || editedID != "q1" || removedAttID != "a2" {
		t.Fatalf("unexpected callbacks: resume=%q edit=%q removeAtt=%q", resumedLane, editedID, removedAttID)
	}
	if enqueuedMsg != "补充一条约束" || enqueuedAtts != 2 {
		t.Fatalf("unexpected enqueue: msg=%q atts=%d", enqueuedMsg, enqueuedAtts)
	}
	if ut := tt.Untracked(); len(ut) > 0 {
		t.Fatalf("unexpected untracked signal reads: %+v", ut)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("unexpected owned signal writes: %+v", ow)
	}
}
