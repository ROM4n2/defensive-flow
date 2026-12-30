package workflow

import (
	"testing"
	"time"
)

func TestInteractiveTerminalHelpers(t *testing.T) {
	finalPhases := []InteractiveTerminalPhase{
		InteractivePhaseExited,
		InteractivePhaseCancelled,
		InteractivePhaseTimedOut,
		InteractivePhaseFailed,
	}
	for _, p := range finalPhases {
		if !IsInteractiveTerminalFinal(p) {
			t.Fatalf("expected %q to be final", p)
		}
	}
	activePhases := []InteractiveTerminalPhase{
		InteractivePhaseRunningAgent,
		InteractivePhaseAwaitingHuman,
		InteractivePhaseHumanActive,
		InteractivePhaseResumedAgent,
	}
	for _, p := range activePhases {
		if IsInteractiveTerminalFinal(p) {
			t.Fatalf("expected %q to be non-final", p)
		}
	}

	orig := InteractiveTerminalSnapshot{
		ID:        "it-1",
		Command:   []string{"fixture.exe", "--step"},
		Phase:     InteractivePhaseAwaitingHuman,
		Owner:     TerminalOwnerAgent,
		UpdatedAt: time.Now().UTC(),
	}
	cp := CloneInteractiveTerminalSnapshot(orig)
	cp.Command[0] = "mutated"
	if orig.Command[0] != "fixture.exe" {
		t.Fatalf("CloneInteractiveTerminalSnapshot did not isolate Command slice: %v", orig.Command)
	}
}
