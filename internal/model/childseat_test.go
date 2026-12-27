package model

import (
	"strings"
	"testing"

	"vito/internal/spec"
)

// Both children sit left and middle, the only two places with ISOFIX, so
// nothing may stand where their legs go.
func TestTheChildrenHaveRoomForTheirLegs(t *testing.T) {
	s := loadReal(t)
	iso := s.Seating.Row2.Isofix
	if iso == nil || strings.Join(iso.Places, " ") != "left middle" {
		t.Fatalf("ISOFIX places are %+v, want left and middle", iso)
	}
	if f := has(Check(s), Warning, "child in the"); f != nil {
		t.Errorf("%s: %s", f.Module, f.Message)
	}
	s.Modules = append(s.Modules, spec.Module{
		Name: "box_at_their_feet", Type: "box",
		X: spec.Range{1420, 1683}, Y: spec.Range{-150, 150}, ZFromFloor: spec.Range{0, 300},
	})
	if has(Check(s), Warning, "child in the middle seat") == nil {
		t.Error("a box in front of the middle seat should be reported")
	}
}

// The gap between the front seats is usable; the seats themselves are not.
func TestTheGapBetweenTheFrontSeatsIsNotASeat(t *testing.T) {
	s := loadReal(t)
	m := spec.Module{Name: "box", Type: "box", X: spec.Range{770, 1372}, Y: spec.Range{-132, 131}, ZFromFloor: spec.Range{0, 328}}
	if f := has(checkModule(s, m), Blocker, "row1"); f != nil {
		t.Errorf("between the seats: %s", f.Message)
	}
	m.Y = spec.Range{200, 463}
	if has(checkModule(s, m), Blocker, "row1") == nil {
		t.Error("a box inside the passenger seat should be a blocker")
	}
}
