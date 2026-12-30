package controller

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestLaneQueueEnqueuePauseShiftAndEdit(t *testing.T) {
	var q LaneQueueState
	var ok bool
	if _, ok = EnqueuePrompt(q, QueuedPrompt{ID: "empty"}); ok {
		t.Fatal("empty prompt must be rejected")
	}
	q, ok = EnqueuePrompt(q, QueuedPrompt{
		ID:          "q1",
		Text:        "  补充单测  ",
		Attachments: []workflow.PromptAttachment{{ID: "a1", Kind: workflow.AttachmentKindImage, Name: "s.png", MimeType: "image/png", Data: []byte{1, 2}}},
	})
	if !ok || len(q.Items) != 1 || q.Items[0].Text != "补充单测" {
		t.Fatalf("unexpected enqueue result: ok=%v q=%+v", ok, q)
	}
	q, ok = EnqueuePrompt(q, QueuedPrompt{ID: "q2", Text: "再检查边界"})
	if !ok || len(q.Items) != 2 {
		t.Fatalf("expected 2 queued items, got %d", len(q.Items))
	}

	paused := PauseLaneQueue(q, "上一轮出错")
	if !paused.Paused {
		t.Fatal("expected paused")
	}
	if _, _, shifted := ShiftNextQueuedPrompt(paused); shifted {
		t.Fatal("paused queue must not auto-shift")
	}

	resumed := ResumeLaneQueue(paused)
	afterShift, head, shifted := ShiftNextQueuedPrompt(resumed)
	if !shifted || head.ID != "q1" || len(head.Attachments) != 1 || len(afterShift.Items) != 1 {
		t.Fatalf("unexpected shift: shifted=%v head=%+v rem=%d", shifted, head, len(afterShift.Items))
	}

	emptied, popped, removed := RemoveQueuedPrompt(afterShift, "q2")
	if !removed || popped.ID != "q2" || len(emptied.Items) != 0 || emptied.Paused {
		t.Fatalf("unexpected remove: removed=%v popped=%+v q=%+v", removed, popped, emptied)
	}
}

func TestLaneQueueRespectsCap(t *testing.T) {
	var q LaneQueueState
	for i := range MaxQueuedPerLane {
		var ok bool
		q, ok = EnqueuePrompt(q, QueuedPrompt{ID: string(rune('a' + i)), Text: "msg"})
		if !ok {
			t.Fatalf("enqueue %d failed unexpectedly", i)
		}
	}
	if _, ok := EnqueuePrompt(q, QueuedPrompt{ID: "overflow", Text: "msg"}); ok {
		t.Fatal("expected overflow enqueue rejected")
	}
}
