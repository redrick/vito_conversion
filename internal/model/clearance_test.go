package model

import (
	"strings"
	"testing"

	"vito/internal/spec"
)

func withModule(t *testing.T, m spec.Module) []Finding {
	t.Helper()
	s := loadReal(t)
	s.Modules = []spec.Module{m}
	return Check(s)
}

func has(fs []Finding, sev Severity, againstSubstr string) *Finding {
	for i := range fs {
		if fs[i].Severity == sev && strings.Contains(fs[i].Against, againstSubstr) {
			return &fs[i]
		}
	}
	return nil
}

// The shipped spec must be internally consistent — no warnings about the van
// contradicting itself.
func TestShippedSpecHasNoBlockers(t *testing.T) {
	for _, f := range Check(loadReal(t)) {
		if f.Severity == Blocker {
			t.Errorf("shipped spec has a blocker: %s — %s", f.Against, f.Message)
		}
	}
}

func TestRowTwoStaysLevelWithTheSlidingDoor(t *testing.T) {
	if f := has(Check(loadReal(t)), Warning, "sliding door / row 2"); f != nil {
		t.Errorf("row 2 has drifted from the measured position: %s", f.Message)
	}
}

// If someone corrects the door position without moving row 2, the measured
// relationship must not vanish silently.
func TestDriftFromTheMeasuredRelationshipIsCaught(t *testing.T) {
	s := loadReal(t)
	s.Apertures.SlidingDoor.FrontEdgeX.Value = 1700
	f := has(Check(s), Warning, "sliding door / row 2")
	if f == nil {
		t.Fatal("moving the sliding door should flag row 2 as out of step")
	}
	if !strings.Contains(f.Message, "measured level") {
		t.Errorf("the warning should explain why it matters: %s", f.Message)
	}
}

// -----------------------------------------------------------------------------
// Module clearance
// -----------------------------------------------------------------------------

func TestFullWidthLowUnitFoulsTheArch(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "drawer", X: spec.Range{2900, 3500},
		Y: spec.Range{-800, 800}, ZFromFloor: spec.Range{0, 250},
	})
	f := has(fs, Blocker, "wheel arch")
	if f == nil {
		t.Fatal("a full-width unit through the arch zone must be blocked")
	}
	if f.Overlap <= 0 {
		t.Error("the finding should quantify the overlap")
	}
	if !strings.Contains(f.Message, "±635") {
		t.Errorf("the message should say what width would work: %s", f.Message)
	}
}

// The dome pays off here: the same unit shifted past the arch is fine.
func TestSameUnitClearsBeyondTheArch(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "drawer", X: spec.Range{3700, 4100},
		Y: spec.Range{-760, 760}, ZFromFloor: spec.Range{0, 250},
	})
	if f := has(fs, Blocker, "wheel arch"); f != nil {
		t.Errorf("past the arch this should clear: %s", f.Message)
	}
}

// A tall narrow unit between the arches is fine even over the axle.
func TestNarrowUnitBetweenTheArchesIsFine(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "tower", X: spec.Range{3000, 3400},
		Y: spec.Range{-600, 600}, ZFromFloor: spec.Range{0, 900},
	})
	if f := has(fs, Blocker, "wheel arch"); f != nil {
		t.Errorf("a unit inside the arch gap should clear: %s", f.Message)
	}
}

// A platform above the arch tops is fine at full width.
func TestPlatformAboveTheArchesIsFine(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "bed", X: spec.Range{2600, 4100},
		Y: spec.Range{-760, 760}, ZFromFloor: spec.Range{320, 700},
	})
	if f := has(fs, Blocker, "wheel arch"); f != nil {
		t.Errorf("above the arch apex this should clear: %s", f.Message)
	}
}

// The taper must actually catch something a constant-section model would pass.
func TestRearTaperCatchesAnOverwideUnitAtTheBack(t *testing.T) {
	s := loadReal(t)
	// 1660 wide: fits at the widest point (1685) but not at the rear doors.
	s.Modules = []spec.Module{{
		Name: "shelf", X: spec.Range{3900, 4150},
		Y: spec.Range{-830, 830}, ZFromFloor: spec.Range{400, 600},
	}}
	f := has(Check(s), Blocker, "interior shell")
	if f == nil {
		t.Fatal("a unit wider than the tapered rear must be blocked")
	}
	if !strings.Contains(f.Message, "tapers") {
		t.Errorf("the message should explain the taper: %s", f.Message)
	}
}

func TestTallUnitThroughTheRoofIsBlocked(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "wardrobe", X: spec.Range{3000, 3400},
		Y: spec.Range{-500, 500}, ZFromFloor: spec.Range{0, 1500},
	})
	if has(fs, Blocker, "headlining") == nil {
		t.Fatal("a unit taller than the interior must be blocked")
	}
}

func TestUnitBlockingTheSlidingDoorIsWarned(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "galley", X: spec.Range{1800, 2400},
		Y: spec.Range{400, 800}, ZFromFloor: spec.Range{0, 900},
	})
	f := has(fs, Warning, "sliding door")
	if f == nil {
		t.Fatal("blocking the sliding door must be warned about")
	}
	if !strings.Contains(f.Message, "lose the side door") {
		t.Errorf("the warning should say what it costs: %s", f.Message)
	}
}

func TestUnitCollidingWithRowTwoIsBlocked(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "box", X: spec.Range{2000, 2400},
		Y: spec.Range{-400, 400}, ZFromFloor: spec.Range{0, 800},
	})
	if has(fs, Blocker, "row2") == nil {
		t.Fatal("a unit through the row 2 bench must be blocked")
	}
}

// ...but the space under the bench is legitimately usable.
func TestSlideOutUnderRowTwoIsAllowed(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "slideout", X: spec.Range{1800, 2200},
		Y: spec.Range{-600, 600}, ZFromFloor: spec.Range{0, 250},
	})
	if f := has(fs, Blocker, "row2"); f != nil {
		t.Errorf("under-bench storage should not be blocked: %s", f.Message)
	}
	if has(fs, Note, "row2") == nil {
		t.Error("using the under-bench space should be noted as the good kind of overlap")
	}
}

func TestPillarClashIsWarned(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "cabinet", X: spec.Range{2550, 2900},
		Y: spec.Range{500, 830}, ZFromFloor: spec.Range{0, 900},
	})
	f := has(fs, Warning, "C pillar")
	if f == nil {
		t.Fatal("a cabinet back against the C pillar must be warned about")
	}
	if !strings.Contains(f.Message, "scribe") {
		t.Errorf("the warning should suggest a fix: %s", f.Message)
	}
}

// Fitting through the rear doors is about the two SMALLEST faces — a long thin
// unit goes in end-on. Only when all three dimensions are big does it fail.
func TestLongThinUnitStillFitsThroughTheDoors(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "bench", X: spec.Range{2600, 4100}, // 1500 long, but only...
		Y: spec.Range{-300, 300}, ZFromFloor: spec.Range{0, 400}, // ...600 x 400
	})
	if f := has(fs, Warning, "rear door aperture"); f != nil {
		t.Errorf("a long thin unit goes in end-on: %s", f.Message)
	}
}

func TestOversizedUnitCannotFitThroughTheDoors(t *testing.T) {
	// 1500 x 1280 x 1280: every face is bigger than the 1300 x 1258 opening.
	fs := withModule(t, spec.Module{
		Name: "monolith", X: spec.Range{2600, 4100},
		Y: spec.Range{-640, 640}, ZFromFloor: spec.Range{10, 1290},
	})
	f := has(fs, Warning, "rear door aperture")
	if f == nil {
		t.Fatal("something bigger than the rear opening must be flagged as build-in-place")
	}
	if !strings.Contains(f.Message, "in sections") {
		t.Errorf("the warning should suggest how to deal with it: %s", f.Message)
	}
}

func TestBlockingAWindowIsOnlyANote(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "unit", X: spec.Range{2900, 3600},
		Y: spec.Range{400, 620}, ZFromFloor: spec.Range{500, 900},
	})
	if has(fs, Note, "window") == nil {
		t.Error("covering a window should be noted")
	}
	if f := has(fs, Blocker, "window"); f != nil {
		t.Error("covering a window is a choice, not a blocker")
	}
}

func TestFindingsAreOrderedBlockersFirst(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "everything", X: spec.Range{1800, 4150},
		Y: spec.Range{-830, 830}, ZFromFloor: spec.Range{0, 1500},
	})
	seenNonBlocker := false
	for _, f := range fs {
		if f.Severity != Blocker {
			seenNonBlocker = true
		} else if seenNonBlocker {
			t.Fatal("blockers must come first")
		}
	}
}

func TestCleanModuleProducesNoBlockers(t *testing.T) {
	// Standing on the floor, not hovering 320 above it. A module in mid-air used
	// to pass everything, because nothing in a 3D model falls over.
	fs := withModule(t, spec.Module{
		Name: "bed_platform", X: spec.Range{2600, 4100},
		Y: spec.Range{-600, 600}, ZFromFloor: spec.Range{0, 500},
	})
	for _, f := range fs {
		if f.Severity == Blocker {
			t.Errorf("a sensible bed platform should not be blocked: %s — %s", f.Against, f.Message)
		}
	}
}
