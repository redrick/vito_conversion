package geom

import (
	"math"
	"testing"
)

func box(x0, y0, z0, x1, y1, z1 float64) OBB {
	return NewOBB(Vec3{x0, y0, z0}, Vec3{x1, y1, z1})
}

func TestBoxesApartDoNotPenetrate(t *testing.T) {
	a := box(0, 0, 0, 100, 100, 100)
	b := box(150, 0, 0, 250, 100, 100)
	if d := Penetration(a, b); d != 0 {
		t.Errorf("boxes 50 apart penetrate by %g", d)
	}
}

// Parts are MEANT to touch. A drawer sits on its runner and a mattress lies on
// the deck; if face contact reads as a clash the report is worthless.
func TestTouchingIsNotAClash(t *testing.T) {
	a := box(0, 0, 0, 100, 100, 100)
	b := box(100, 0, 0, 200, 100, 100)
	if d := Penetration(a, b); d != 0 {
		t.Errorf("face-to-face boxes penetrate by %g", d)
	}
}

func TestPenetrationIsTheShortestWayOut(t *testing.T) {
	// Overlaps 90 in X, 90 in Y and 10 in Z: the answer is 10, because that is
	// the direction you would move it to get them apart.
	a := box(0, 0, 0, 100, 100, 100)
	b := box(10, 10, 90, 110, 110, 190)
	if d := Penetration(a, b); math.Abs(d-10) > 1e-9 {
		t.Errorf("penetration = %g, want 10", d)
	}
}

// The reason for oriented boxes rather than bounding boxes: a panel swung up on
// a hinge has an axis-aligned envelope half again its own size, and everything
// inside that envelope would be reported as a clash it is not having.
func TestATurnedBoxIsTestedTurned(t *testing.T) {
	panel := box(0, -50, 0, 400, 50, 20)
	turned := panel.RotateAbout(Vec3{}, AxisZ, 45)

	// Well inside the axis-aligned envelope of the turned panel (which now runs
	// to about 318 in both X and Y), but 180 mm off the diagonal the panel
	// actually occupies.
	corner := box(280, 20, 0, 318, 60, 20)
	if d := Penetration(turned, corner); d != 0 {
		t.Errorf("the turned panel should miss the corner; penetrates %g", d)
	}
	// Something on the diagonal it now occupies must still be caught.
	onDiagonal := box(190, 190, 0, 220, 220, 20)
	if d := Penetration(turned, onDiagonal); d <= 0 {
		t.Error("the turned panel should hit something lying on its diagonal")
	}
}

func TestRotationMatchesTheViewersConvention(t *testing.T) {
	// A hinge at 180 degrees about Y maps a point to the far side of the pivot
	// in both X and Z. This is the fold the mattress does, and if the sign is
	// wrong here the checker tests a build that does not exist.
	p := RotateAbout(Vec3{100, 7, 50}, Vec3{200, 0, 100}, AxisY, 180)
	if math.Abs(p.X-300) > 1e-9 || math.Abs(p.Z-150) > 1e-9 || math.Abs(p.Y-7) > 1e-9 {
		t.Errorf("180 about Y gave %+v, want {300 7 150}", p)
	}
}

func TestRotatedBoxKeepsItsSize(t *testing.T) {
	b := box(0, 0, 0, 400, 100, 20).RotateAbout(Vec3{50, 50, 50}, AxisX, 37)
	if math.Abs(b.Half[0]-200) > 1e-9 || math.Abs(b.Half[1]-50) > 1e-9 || math.Abs(b.Half[2]-10) > 1e-9 {
		t.Errorf("turning a box changed its size: %+v", b.Half)
	}
	lo, hi := b.Bounds()
	if hi.X-lo.X < 399 {
		t.Errorf("bounds lost the length: %g", hi.X-lo.X)
	}
}
