package controller

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestStepAndResetFontScale(t *testing.T) {
	if got := StepFontScale(0, 1); got != 1.05 {
		t.Fatalf("StepFontScale(0, 1) = %v, want 1.05", got)
	}
	if got := StepFontScale(1.0, -1); got != 0.95 {
		t.Fatalf("StepFontScale(1.0, -1) = %v, want 0.95", got)
	}
	if got := StepFontScale(workflow.MaxFontScale, 10); got != workflow.MaxFontScale {
		t.Fatalf("expected upper clamp %v, got %v", workflow.MaxFontScale, got)
	}
	if got := StepFontScale(workflow.MinFontScale, -10); got != workflow.MinFontScale {
		t.Fatalf("expected lower clamp %v, got %v", workflow.MinFontScale, got)
	}
	if got := ResetFontScale(); got != workflow.DefaultFontScale {
		t.Fatalf("ResetFontScale() = %v, want %v", got, workflow.DefaultFontScale)
	}
}
