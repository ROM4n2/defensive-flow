package controller

import "testing"

func TestNavHistoryBackForwardCycleAndPrune(t *testing.T) {
	h := NewNavHistory()
	if h.CanBack() || h.CanForward() {
		t.Fatal("empty history must not go back or forward")
	}
	h.Visit("s1", "main")
	h.Visit("s1", "") // normalized to main, no duplicate
	h.Visit("s1", "t1")
	h.Visit("s2", "main")

	if !h.CanBack() || h.CanForward() {
		t.Fatal("expected CanBack=true, CanForward=false")
	}
	ent, ok := h.Back()
	if !ok || ent != (NavEntry{SessionID: "s1", LaneID: "t1"}) {
		t.Fatalf("unexpected Back: ok=%v ent=%+v", ok, ent)
	}
	ent, ok = h.Back()
	if !ok || ent != (NavEntry{SessionID: "s1", LaneID: "main"}) {
		t.Fatalf("unexpected second Back: ok=%v ent=%+v", ok, ent)
	}
	if h.CanBack() || !h.CanForward() {
		t.Fatal("expected CanBack=false, CanForward=true at head")
	}
	ent, ok = h.Forward()
	if !ok || ent != (NavEntry{SessionID: "s1", LaneID: "t1"}) {
		t.Fatalf("unexpected Forward: ok=%v ent=%+v", ok, ent)
	}

	// Visiting a new entry truncates forward branch.
	h.Visit("s3", "main")
	if h.CanForward() {
		t.Fatal("new visit must clear forward stack")
	}

	// MRU order: s3, s1, s2 (since s3 visited last, s1 touched on Forward).
	next, ok := h.CycleSession([]string{"s1", "s2", "s3"}, "s3", 1)
	if !ok || next != "s1" {
		t.Fatalf("expected MRU next s1, got ok=%v next=%q", ok, next)
	}
	prev, ok := h.CycleSession([]string{"s1", "s2", "s3"}, "s3", -1)
	if !ok || prev != "s2" {
		t.Fatalf("expected MRU wrap prev s2, got ok=%v prev=%q", ok, prev)
	}

	// Pruning s1 collapses adjacent entries and removes from MRU.
	h.PruneSession("s1")
	if _, ok := h.Back(); ok {
		t.Fatal("after pruning s1, only s3 should remain")
	}
	if h.CanBack() || h.CanForward() {
		t.Fatal("single remaining entry must have no back/forward")
	}
}
