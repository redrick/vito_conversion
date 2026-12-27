package model

import (
	"strings"
	"testing"

	"vito/internal/spec"
)

// The owner's rule: the dog leaves by the side door, and the big drawer has
// nothing to do with it.
func TestTheDogLeavesByTheSideDoorWithoutTouchingTheDrawer(t *testing.T) {
	s := loadReal(t)
	if len(s.Routes.Items) != 2 {
		t.Fatalf("want the seat-tipped and the seat-removed route, got %d", len(s.Routes.Items))
	}
	for _, it := range s.Routes.Items {
		if hits := walkRoute(s, it); len(hits) > 0 {
			t.Errorf("route %q is blocked by %+v", it.Name, hits)
		}
		for _, r := range it.Requires {
			if strings.Contains(r.Part, "drawer") {
				t.Errorf("route %q moves %s", it.Name, r.Part)
			}
		}
		end := it.Waypoints[len(it.Waypoints)-1]
		if end.Y < 1000 || end.X > s.Apertures.SlidingDoor.RearEdgeX() {
			t.Errorf("route %q ends at X=%g Y=%g, which is not outside the sliding door", it.Name, end.X, end.Y)
		}
	}
}

// Folding the backrest alone leaves a block in the way. If this ever passes, the
// check has stopped seeing the seat.
func TestFoldingTheBackrestIsNotEnough(t *testing.T) {
	s := loadReal(t)
	it := s.Routes.Items[0]
	var kept []spec.Requires
	for _, r := range it.Requires {
		if r.Part != spec.RightSeat {
			kept = append(kept, r)
		}
	}
	it.Requires = kept
	for _, h := range walkRoute(s, it) {
		if h.against == "the right seat" {
			return
		}
	}
	t.Error("the dog walked through a seat that was folded but not tipped")
}

func TestSomethingInTheFootwellStopsTheSeatTipping(t *testing.T) {
	s := loadReal(t)
	if f := has(Check(s), Blocker, "right seat tipping"); f != nil {
		t.Fatalf("the shipped layout blocks the seat: %s %s", f.Module, f.Message)
	}
	s.Modules = append(s.Modules, spec.Module{
		Name: "cooler_in_the_way", Type: "box",
		X: spec.Range{1420, 1683}, Y: spec.Range{240, 640}, ZFromFloor: spec.Range{0, 328},
	})
	if has(Check(s), Blocker, "right seat tipping") == nil {
		t.Error("a cooler in front of the right seat should stop it tipping")
	}
}
