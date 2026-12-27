package model

import (
	"strings"
	"testing"

	"vito/internal/spec"
)

// Nothing in a 3D model falls over, which is why this has to be asked out loud.
func TestAFloatingModuleIsCaught(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "hovering_box", X: spec.Range{2600, 3000},
		Y: spec.Range{-400, 0}, ZFromFloor: spec.Range{300, 500},
	})
	f := has(fs, Blocker, "gravity")
	if f == nil {
		t.Fatal("a box 300mm above the floor with nothing under it should be reported")
	}
	if !strings.Contains(f.Message, "300") {
		t.Errorf("the finding should say how far it floats: %s", f.Message)
	}
}

func TestSomethingOnTheFloorIsNotFloating(t *testing.T) {
	fs := withModule(t, spec.Module{
		Name: "on_the_floor", X: spec.Range{2600, 3000},
		Y: spec.Range{-400, 0}, ZFromFloor: spec.Range{0, 500},
	})
	if f := has(fs, Blocker, "gravity"); f != nil {
		t.Errorf("a box standing on the floor is supported: %s", f.Message)
	}
}

// A drawer rides on two narrow strips of runner and that is a complete load
// path, not 15% of one.
func TestADrawerOnItsRunnersCountsAsHeldUp(t *testing.T) {
	drawer := spec.Module{
		Name: "drawer", X: spec.Range{2600, 3400},
		Y: spec.Range{-400, 0}, ZFromFloor: spec.Range{45, 500},
		Motion: &spec.Motion{Kind: "slide", Axis: "x", Amount: 700},
	}
	floor := spec.Module{
		Name: "platform", X: spec.Range{2500, 3500},
		Y: spec.Range{-500, 100}, ZFromFloor: spec.Range{0, 25},
	}
	s := loadReal(t)
	s.Modules = []spec.Module{floor, drawer}
	for _, f := range Check(s) {
		if f.Severity == Blocker && f.Against == "gravity" {
			t.Errorf("%s should be held up by its own runners: %s", f.Module, f.Message)
		}
	}
}

// Doors, hung bins and fittings need nothing underneath them.
func TestHungThingsAreNotExpectedToStandOnAnything(t *testing.T) {
	for _, m := range []spec.Module{
		{Name: "door", X: spec.Range{2600, 3000}, Y: spec.Range{-400, -390},
			ZFromFloor: spec.Range{300, 600},
			Motion:     &spec.Motion{Kind: "hinge", Axis: "z", Amount: 90, PivotEdge: "front-left"}},
		{Name: "hung_bin", X: spec.Range{2600, 3000}, Y: spec.Range{-700, -600},
			ZFromFloor: spec.Range{350, 550},
			Motion: &spec.Motion{Kind: "slide", Axis: "x", Amount: 380,
				Slide: &spec.Slide{Mount: "side"}}},
	} {
		if f := has(withModule(t, m), Blocker, "gravity"); f != nil {
			t.Errorf("%s hangs and does not need a floor: %s", m.Name, f.Message)
		}
	}
}
