package model

import (
	"strings"
	"testing"

	"vito/internal/spec"
)

// The build clears the folded bench by hundreds of millimetres and still has
// only about 10 mm at the top of the backrest when it stands up. That margin is
// the reason the build front is at 2420, and nothing was watching it.
func TestTheSeatsCanStillComeUp(t *testing.T) {
	for _, f := range Check(loadReal(t)) {
		if f.Severity == Blocker && strings.Contains(f.Against, "coming back up") {
			t.Errorf("the build blocks the seats: %s — %s", f.Module, f.Message)
		}
	}
}

// Move the build forward and the raised backrest has nowhere to go.
func TestSomethingTooFarForwardBlocksTheSeat(t *testing.T) {
	s := loadReal(t)
	s.Modules = []spec.Module{{
		Name: "greedy_locker", Type: "box",
		X: spec.Range{2300, 3000}, Y: spec.Range{-600, 0}, ZFromFloor: spec.Range{0, 900},
	}}
	f := has(Check(s), Blocker, "coming back up")
	if f == nil {
		t.Fatal("a unit at 2300 should stop row 2 standing up")
	}
	if !strings.Contains(f.Message, "reversible") {
		t.Errorf("the finding should say what is actually lost: %s", f.Message)
	}
}

// A raked backrest leans aft as it rises: something that clears it at cushion
// height can still be hit at the top. The check has to sweep, not sample twice.
func TestTheSweepCatchesTheRakeNotJustTheEnds(t *testing.T) {
	s := loadReal(t)
	// Sits above the folded bench and below the raised one's top corner.
	s.Modules = []spec.Module{{
		Name: "low_shelf", Type: "box",
		X: spec.Range{2300, 2600}, Y: spec.Range{-600, 0}, ZFromFloor: spec.Range{600, 700},
	}}
	if f := has(Check(s), Blocker, "coming back up"); f == nil {
		t.Error("a shelf in the arc of the rising backrest should be reported")
	}
}
