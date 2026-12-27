package model

import (
	"math"
	"testing"

	"vito/internal/spec"
)

// Turning plates cost money and weigh something, but nobody builds them: they
// belong in the shopping list and on the axles, not in the build.
func TestTurningPlatesArePricedAndWeighedOutsideTheBuild(t *testing.T) {
	s := loadReal(t)
	sw := s.Seating.Row1.Swivel
	if sw == nil {
		t.Fatal("the front seats have no turning plates")
	}
	w, c := Weigh(s), Cost(s)
	s.Seating.Row1.Swivel = nil
	w0, c0 := Weigh(s), Cost(s)
	want := 2 * sw.Price
	for _, e := range sw.Extras {
		want += e.Price
	}
	if d := c.Kit - c0.Kit; math.Abs(d-want) > 1e-6 || c.Build != c0.Build {
		t.Errorf("two plates add %.0f to the bought things and %.0f to the build", d, c.Build-c0.Build)
	}
	if d := w.TotalKg - w0.TotalKg; math.Abs(d-2*sw.MassKg) > 1e-6 || w.BuildKg != w0.BuildKg {
		t.Errorf("two plates add %.1f kg in total and %.1f to the build", d, w.BuildKg-w0.BuildKg)
	}
}

func TestTheFrontSeatsTurnRoundWithoutHittingTheCooler(t *testing.T) {
	s := loadReal(t)
	if f := has(Check(s), Warning, "turning round"); f != nil {
		t.Errorf("%s %s", f.Module, f.Message)
	}
	s.Modules = append(s.Modules, spec.Module{
		Name: "tall_box", Type: "box",
		X: spec.Range{800, 1000}, Y: spec.Range{-130, 130}, ZFromFloor: spec.Range{0, 900},
	})
	if has(Check(s), Warning, "turning round") == nil {
		t.Error("a tall box between the seats should stop a backrest coming round")
	}
}

// Turned, the seat faces the children and has not ended up in their laps.
func TestATurnedSeatLeavesTheFootwellFree(t *testing.T) {
	s := loadReal(t)
	st := s.Seating.Row1
	front := 2*st.SwivelX() - st.XFront.Value
	if front >= st.XRear.Value {
		t.Errorf("the turned cushion reaches X=%.0f, behind where the backrest was (%.0f)", front, st.XRear.Value)
	}
}
