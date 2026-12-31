package controller

import (
	"fmt"
	"testing"
	"time"
)

func TestDraftStashPushCapTakeSwapAndDelete(t *testing.T) {
	var stash []StashedDraft
	if _, ok := PushDraftStash(stash, StashedDraft{ID: "empty", Text: "   "}); ok {
		t.Fatal("blank draft must be rejected")
	}
	for i := range MaxDraftStashPerLane + 2 {
		var ok bool
		stash, ok = PushDraftStash(stash, StashedDraft{ID: fmt.Sprintf("d-%d", i), Text: fmt.Sprintf("draft %d", i)})
		if !ok {
			t.Fatalf("push %d failed", i)
		}
	}
	if len(stash) != MaxDraftStashPerLane || stash[0].ID != fmt.Sprintf("d-%d", MaxDraftStashPerLane+1) {
		t.Fatalf("expected capped LIFO stack, got len=%d head=%+v", len(stash), stash[0])
	}

	// Take with non-empty current draft swaps it into stash top.
	next, restored, swapped, ok := TakeDraftStash(stash, "d-10", "working text", "swap-1", time.Now())
	if !ok || !swapped || restored != "draft 10" || next[0].ID != "swap-1" || next[0].Text != "working text" {
		t.Fatalf("unexpected swap take: ok=%v swapped=%v restored=%q head=%+v", ok, swapped, restored, next[0])
	}

	afterDel, removed := DeleteDraftStash(next, "swap-1")
	if !removed || len(afterDel) != len(next)-1 {
		t.Fatalf("unexpected delete: removed=%v len=%d", removed, len(afterDel))
	}
}
