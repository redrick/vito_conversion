package model

import (
	"math"
	"testing"
)

// The tent is on the bill and on the scales, but it is not part of the build.
func TestTheRoofTentIsCountedButIsNotPartOfTheBuild(t *testing.T) {
	s := loadReal(t)
	tent := s.RoofTent
	if tent == nil {
		t.Fatal("the spec has no roof tent")
	}
	with, dear := Weigh(s), Cost(s)
	s.RoofTent = nil
	without, cheap := Weigh(s), Cost(s)

	if d := with.TotalKg - without.TotalKg; math.Abs(d-tent.MassKg) > 1e-6 {
		t.Errorf("the tent adds %.1f kg, want %.1f", d, tent.MassKg)
	}
	if with.BuildKg != without.BuildKg || dear.Build != cheap.Build {
		t.Error("the tent changed the weight or the price of the build")
	}
	if d := dear.Kit - cheap.Kit; d != tent.Price {
		t.Errorf("the tent adds %.0f to what is bought, want %.0f", d, tent.Price)
	}
	if with.CoG[2] <= without.CoG[2] {
		t.Error("79 kg on the roof has to raise the centre of gravity")
	}
}

// The tent lies on enough bars for what it weighs, and stays off the sloping front.
func TestTheRoofBarsCarryTheTent(t *testing.T) {
	s := loadReal(t)
	b, tent := s.RoofBars, s.RoofTent
	if b == nil || len(b.X()) != 4 {
		t.Fatal("the van has four roof bars")
	}
	n := b.Under(tent.XFront, tent.XFront+tent.Closed[0])
	limit, known := b.Limits[n]
	if !known {
		t.Fatalf("no limit is known for a tent on %d bars", n)
	}
	if kg := tent.MassKg + b.MassKg; kg > limit {
		t.Errorf("tent and bars are %.1f kg, %d bars may carry %.0f", kg, n, limit)
	}
	if end := tent.XFront + tent.Closed[0]; end > s.Exterior.Wheelbase.Value+s.Exterior.RearOverhang.Value {
		t.Errorf("the tent sticks out past the tailgate, to %.0f", end)
	}
}
