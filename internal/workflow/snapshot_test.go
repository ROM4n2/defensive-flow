package workflow

import "testing"

func TestShouldApplyStateDelta(t *testing.T) {
	cases := []struct {
		local uint64
		event uint64
		want  DeltaAction
	}{
		{local: 0, event: 0, want: DeltaDrop},
		{local: 5, event: 0, want: DeltaDrop},
		{local: 5, event: 4, want: DeltaDrop},
		{local: 5, event: 5, want: DeltaDrop},
		{local: 0, event: 1, want: DeltaApply},
		{local: 5, event: 6, want: DeltaApply},
		{local: 0, event: 2, want: DeltaResync},
		{local: 5, event: 7, want: DeltaResync},
	}
	for _, tc := range cases {
		if got := ShouldApplyStateDelta(tc.local, tc.event); got != tc.want {
			t.Fatalf("ShouldApplyStateDelta(%d, %d) = %q, want %q", tc.local, tc.event, got, tc.want)
		}
	}
}

func TestIsStaleAttemptEvent(t *testing.T) {
	if IsStaleAttemptEvent("", "att-001") {
		t.Fatal("empty current attempt must not mark event stale")
	}
	if IsStaleAttemptEvent("att-001", "") {
		t.Fatal("empty event attempt must not mark event stale")
	}
	if IsStaleAttemptEvent("att-001", "att-001") {
		t.Fatal("matching attempt must not be stale")
	}
	if !IsStaleAttemptEvent("att-002", "att-001") {
		t.Fatal("superseded attempt event must be marked stale")
	}
}

func TestUsageSummaryHasData(t *testing.T) {
	var nilUsage *UsageSummary
	if nilUsage.HasData() {
		t.Fatal("nil usage must report HasData() == false")
	}
	empty := &UsageSummary{}
	if empty.HasData() {
		t.Fatal("empty usage with all nil pointers must report HasData() == false")
	}
	zero := int64(0)
	explicitZero := &UsageSummary{InputTokens: &zero}
	if !explicitZero.HasData() {
		t.Fatal("explicit zero token count must report HasData() == true")
	}
	cost := 0.012
	withCost := &UsageSummary{CostUSD: &cost}
	if !withCost.HasData() {
		t.Fatal("explicit cost must report HasData() == true")
	}
}
