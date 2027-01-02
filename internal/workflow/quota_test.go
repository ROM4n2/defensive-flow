package workflow

import (
	"math"
	"testing"
	"time"
)

func TestClampRemainingPct(t *testing.T) {
	cases := []struct {
		name string
		in   float64
		want float64
	}{
		{name: "nan", in: math.NaN(), want: 0},
		{name: "neg_inf", in: math.Inf(-1), want: 0},
		{name: "pos_inf", in: math.Inf(1), want: 100},
		{name: "below_zero", in: -12.5, want: 0},
		{name: "above_hundred", in: 108, want: 100},
		{name: "normal", in: 42.5, want: 42.5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClampRemainingPct(tc.in); got != tc.want {
				t.Fatalf("ClampRemainingPct(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestFormatResetCountdown(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		at   time.Time
		want string
	}{
		{name: "zero", at: time.Time{}, want: ""},
		{name: "epoch_1970", at: time.Unix(0, 0).UTC(), want: ""},
		{name: "epoch_late_1970", at: time.Date(1970, 6, 1, 0, 0, 0, 0, time.UTC), want: ""},
		{name: "past_no_negative", at: now.Add(-15 * time.Minute), want: "即将重置"},
		{name: "equal_now", at: now, want: "即将重置"},
		{name: "under_one_minute", at: now.Add(30 * time.Second), want: "<1m"},
		{name: "minutes", at: now.Add(45 * time.Minute), want: "45m"},
		{name: "exact_hours", at: now.Add(3 * time.Hour), want: "3h"},
		{name: "hours_and_minutes", at: now.Add(2*time.Hour + 15*time.Minute), want: "2h15m"},
		{name: "exact_days", at: now.Add(48 * time.Hour), want: "2d"},
		{name: "days_and_hours", at: now.Add(52 * time.Hour), want: "2d4h"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatResetCountdown(tc.at, now); got != tc.want {
				t.Fatalf("FormatResetCountdown(%v) = %q, want %q", tc.at, got, tc.want)
			}
		})
	}
}

func TestCloneQuotaOverviewDeepCopy(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	orig := QuotaOverview{
		UpdatedAt: now,
		Providers: []ProviderQuotaSnapshot{
			{
				Provider:    QuotaProviderCodex,
				DisplayName: "Codex",
				Status:      QuotaStatusOK,
				Source:      QuotaSourceLocalJSONL,
				Windows: []QuotaWindow{
					{ID: "primary", Label: "5h", WindowKind: QuotaWindow5h, RemainingPct: 75, Available: true},
				},
			},
		},
	}

	cp := CloneQuotaOverview(orig)
	cp.Providers[0].Windows[0].RemainingPct = 10
	cp.Providers[0].DisplayName = "Changed"

	if orig.Providers[0].DisplayName != "Codex" {
		t.Fatalf("expected original DisplayName unchanged, got %q", orig.Providers[0].DisplayName)
	}
	if orig.Providers[0].Windows[0].RemainingPct != 75 {
		t.Fatalf("expected original RemainingPct unchanged, got %v", orig.Providers[0].Windows[0].RemainingPct)
	}
}
