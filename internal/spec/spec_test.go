package spec

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const realSpec = "../../spec/vito_w447_l2_tourer_4x4.yaml"

func load(t *testing.T) *Spec {
	t.Helper()
	s, err := Load(realSpec)
	if err != nil {
		t.Fatalf("the shipped spec must be valid: %v", err)
	}
	return s
}

func TestLoadRealSpec(t *testing.T) {
	s := load(t)
	if s.Meta.Units != "mm" {
		t.Errorf("units = %q, want mm", s.Meta.Units)
	}
	if s.Meta.SpecVersion < 2 {
		t.Errorf("spec_version = %d, want >= 2", s.Meta.SpecVersion)
	}
	if got := len(s.Interior.Sections.Stations); got < 3 {
		t.Errorf("only %d interior stations — the loft cannot express a taper", got)
	}
}

func TestEveryDimensionHasConfidence(t *testing.T) {
	s := load(t)
	c := s.Counts()
	total := 0
	for _, n := range c {
		total += n
	}
	if total != len(s.dims()) {
		t.Errorf("counted %d dimensions but the spec has %d", total, len(s.dims()))
	}
	if c[Published] == 0 {
		t.Error("no published dimensions — the model would be entirely guesswork")
	}
}

// The owner's observation about row 2 must be recorded as measured, not silently
// folded into an estimate.
func TestRowTwoPositionIsMeasured(t *testing.T) {
	s := load(t)
	if got := s.Seating.Row2.XRear.Confidence; got != Measured {
		t.Errorf("row2.x_rear confidence = %q, want measured", got)
	}
	want := s.Apertures.SlidingDoor.RearEdgeX()
	if got := s.Seating.Row2.XRear.Value; math.Abs(got-want) > 1 {
		t.Errorf("row2.x_rear = %g but the sliding door rear edge is %g — "+
			"the owner measured these level", got, want)
	}
}

func TestBuildSpaceReflectsTheMeasuredRowTwo(t *testing.T) {
	s := load(t)
	if got := s.BuildSpaceLength(); math.Abs(got-1627) > 2 {
		t.Errorf("build space = %g mm, want ~1627", got)
	}
}

func TestEstimatesAreReportedWithPaths(t *testing.T) {
	s := load(t)
	est := s.Estimates()
	if len(est) == 0 {
		t.Fatal("expected estimated dimensions in the shipped spec")
	}
	for _, d := range est {
		if d.Path() == "" || !strings.Contains(d.Path(), ".") {
			t.Errorf("estimate %+v needs a dotted path — calibrate output depends on it", d)
		}
	}
	for _, path := range []string{"interior.floor_top_z", "interior.height_max"} {
		found := false
		for _, d := range est {
			if d.Path() == path {
				found = true
			}
		}
		if !found {
			t.Errorf("%s should be flagged estimated until measured", path)
		}
	}
}

// -----------------------------------------------------------------------------
// Geometry queries
// -----------------------------------------------------------------------------

func TestSectionAtInterpolatesBetweenStations(t *testing.T) {
	s := load(t)
	sts := s.Interior.Sections.Stations
	a, b := sts[0], sts[1]
	mid := (a.X + b.X) / 2
	got := s.SectionAt(mid)
	if len(got) != len(a.Points) {
		t.Fatalf("interpolated section has %d points, want %d", len(got), len(a.Points))
	}
	for i := range got {
		want := (a.Points[i].Y + b.Points[i].Y) / 2
		if math.Abs(got[i].Y-want) > 1e-6 {
			t.Errorf("point %d: y=%g, want midpoint %g", i, got[i].Y, want)
		}
	}
}

func TestSectionAtClampsOutsideTheStations(t *testing.T) {
	s := load(t)
	sts := s.Interior.Sections.Stations
	first, last := sts[0], sts[len(sts)-1]
	if got := s.SectionAt(first.X - 5000); got[1].Y != first.Points[1].Y {
		t.Error("section before the first station should clamp to it")
	}
	if got := s.SectionAt(last.X + 5000); got[1].Y != last.Points[1].Y {
		t.Error("section after the last station should clamp to it")
	}
}

// The whole reason for lofting: the rear must actually be narrower.
func TestBodyTapersTowardsTheRear(t *testing.T) {
	s := load(t)
	z := s.Interior.FloorTopZ.Value + 800
	wide := s.InteriorHalfWidth(2100, z)
	rear := s.InteriorHalfWidth(s.Interior.RearInnerX.Value, z)
	if rear >= wide {
		t.Errorf("rear half-width %g is not less than the widest %g — the loft is not tapering", rear, wide)
	}
	if wide-rear < 20 {
		t.Errorf("taper is only %g mm; expected the rear to pull in meaningfully", wide-rear)
	}
}

func TestWidestSectionMatchesPublishedWidth(t *testing.T) {
	s := load(t)
	best := 0.0
	for _, st := range s.Interior.Sections.Stations {
		for _, p := range st.Points {
			best = math.Max(best, p.Y)
		}
	}
	if math.Abs(best*2-s.Interior.WidthMax.Value) > 10 {
		t.Errorf("widest section gives %g, published width_max is %g", best*2, s.Interior.WidthMax.Value)
	}
}

// -----------------------------------------------------------------------------
// Wheel arch dome
// -----------------------------------------------------------------------------

func TestArchHeightFallsAwayFromTheApex(t *testing.T) {
	s := load(t)
	w := s.WheelArches
	cx := w.CentreX.Value

	if got := w.HeightAt(cx); math.Abs(got-w.HeightAboveFloor.Value) > 1 {
		t.Errorf("apex height = %g, want %g", got, w.HeightAboveFloor.Value)
	}
	prev := math.Inf(1)
	for dx := 0.0; dx <= w.Length.Value/2; dx += 50 {
		h := w.HeightAt(cx + dx)
		if h > prev+1e-9 {
			t.Errorf("arch height rises again at dx=%g (%g after %g)", dx, h, prev)
		}
		prev = h
	}
	if got := w.HeightAt(cx + w.Length.Value); got != 0 {
		t.Errorf("arch height beyond its length = %g, want 0", got)
	}
}

func TestArchIsSymmetric(t *testing.T) {
	s := load(t)
	w := s.WheelArches
	for dx := 0.0; dx <= 500; dx += 75 {
		f, r := w.HeightAt(w.CentreX.Value-dx), w.HeightAt(w.CentreX.Value+dx)
		if math.Abs(f-r) > 1e-9 {
			t.Errorf("asymmetric at dx=%g: forward %g, rear %g", dx, f, r)
		}
	}
}

// A box model would say the arch is full height everywhere. This is the number
// that changes what fits.
func TestDomeBeatsBoxByAMeaningfulMargin(t *testing.T) {
	s := load(t)
	w := s.WheelArches
	atThreeHundred := w.HeightAt(w.CentreX.Value + 300)
	if atThreeHundred >= w.HeightAboveFloor.Value-20 {
		t.Errorf("arch is still %g mm tall 300mm from the apex; the dome is barely doing anything",
			atThreeHundred)
	}
}

// -----------------------------------------------------------------------------
// Seats
// -----------------------------------------------------------------------------

func TestSeatGeometryIsSelfConsistent(t *testing.T) {
	s := load(t)
	for _, r := range s.Seating.Rows() {
		st := r.Seat
		lean := st.BackrestLean()
		if lean <= 0 {
			t.Errorf("%s: backrest lean = %g, expected a raked backrest", r.Key, lean)
		}
		// The rearmost point must be exactly x_rear: cushion junction + thickness + lean.
		got := st.CushionRearX() + st.BackrestThickness.Value + lean
		if math.Abs(got-st.XRear.Value) > 1e-6 {
			t.Errorf("%s: cushion+thickness+lean = %g but x_rear = %g", r.Key, got, st.XRear.Value)
		}
		if d := st.CushionDepth(); d < 300 || d > 700 {
			t.Errorf("%s: cushion depth %g mm is not plausible", r.Key, d)
		}
	}
}

func TestRowOneIsNotABench(t *testing.T) {
	s := load(t)
	if s.Seating.Row1.IsBench() {
		t.Error("row 1 should be individual seats with y_centres")
	}
	if !s.Seating.Row2.IsBench() {
		t.Error("row 2 should be a bench")
	}
}

// -----------------------------------------------------------------------------
// Validation
// -----------------------------------------------------------------------------

func mutate(t *testing.T, fn func(*Spec)) error {
	t.Helper()
	raw, err := os.ReadFile(realSpec)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "s.yaml")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	fn(s)
	return s.Validate()
}

func mustReject(t *testing.T, what string, fn func(*Spec), wantSubstr string) {
	t.Helper()
	err := mutate(t, fn)
	if err == nil {
		t.Fatalf("%s should have been rejected", what)
	}
	if wantSubstr != "" && !strings.Contains(err.Error(), wantSubstr) {
		t.Errorf("%s: unhelpful error %v (want %q)", what, err, wantSubstr)
	}
}

func TestValidateCatchesRoofThroughTheBodywork(t *testing.T) {
	mustReject(t, "an interior taller than the van",
		func(s *Spec) { s.Interior.HeightMax.Value = 3000 }, "exceeds exterior height")
}

func TestValidateCatchesLengthMismatch(t *testing.T) {
	mustReject(t, "wheelbase not matching overall length",
		func(s *Spec) { s.Exterior.Wheelbase.Value = 3500 }, "length_overall")
}

func TestValidateCatchesOverlappingSeatRows(t *testing.T) {
	mustReject(t, "overlapping seat rows",
		func(s *Spec) { s.Seating.Row2.XFront.Value = 1000 }, "overlaps")
}

// The loft connects points index to index, so a station with a different point
// count would silently produce garbled geometry.
func TestValidateCatchesRaggedSections(t *testing.T) {
	mustReject(t, "a station with a different point count", func(s *Spec) {
		st := &s.Interior.Sections.Stations[1]
		st.Points = st.Points[:len(st.Points)-1]
	}, "index to index")
}

func TestValidateCatchesUnorderedStations(t *testing.T) {
	mustReject(t, "stations out of order", func(s *Spec) {
		s.Interior.Sections.Stations[1].X = 100
	}, "must increase")
}

func TestValidateCatchesOpenSection(t *testing.T) {
	mustReject(t, "a section not starting on the centreline", func(s *Spec) {
		s.Interior.Sections.Stations[0].Points[0].Y = 300
	}, "centreline")
}

func TestValidateCatchesSectionsDisagreeingWithWidthMax(t *testing.T) {
	mustReject(t, "sections narrower than the published width", func(s *Spec) {
		for i := range s.Interior.Sections.Stations {
			for j := range s.Interior.Sections.Stations[i].Points {
				s.Interior.Sections.Stations[i].Points[j].Y *= 0.5
			}
		}
	}, "width_max")
}

func TestValidateCatchesArchApexMismatch(t *testing.T) {
	mustReject(t, "an arch outline disagreeing with its stated height",
		func(s *Spec) { s.WheelArches.HeightAboveFloor.Value = 500 }, "outline apex")
}

func TestValidateCatchesArchNotReachingTheFloor(t *testing.T) {
	mustReject(t, "an arch outline that never meets the floor", func(s *Spec) {
		pts := s.WheelArches.OutlineHalf.Points
		pts[len(pts)-1].Z = 50
	}, "meet the floor")
}

func TestValidateCatchesImpossibleBackrest(t *testing.T) {
	mustReject(t, "a backrest thicker than the whole seat",
		func(s *Spec) { s.Seating.Row2.BackrestThickness.Value = 900 }, "eats the whole seat")
}

func TestValidateCatchesUnderSeatAboveTheCushion(t *testing.T) {
	mustReject(t, "under-seat clearance above the cushion top",
		func(s *Spec) { s.Seating.Row2.UnderSeatClearHeight.Value = 600 }, "cannot reach above")
}

func TestValidateCatchesBodyShapeDisagreeingWithWidth(t *testing.T) {
	mustReject(t, "a body shape narrower than the stated width", func(s *Spec) {
		for i := range s.Exterior.Shape.Stations {
			s.Exterior.Shape.Stations[i].HalfWidth *= 0.5
		}
	}, "width_excl_mirrors")
}

func TestValidateCatchesBodyShapeNotSpanningTheVehicle(t *testing.T) {
	mustReject(t, "a body shape that stops short of the rear bumper", func(s *Spec) {
		sts := s.Exterior.Shape.Stations
		s.Exterior.Shape.Stations = sts[:len(sts)-1]
	}, "rear bumper")
}

func TestValidateCatchesUnknownConfidence(t *testing.T) {
	mustReject(t, "an unrecognised confidence level",
		func(s *Spec) { s.Interior.FloorTopZ.Confidence = "vibes" }, "unknown confidence")
}

func TestValidateCatchesMissingConfidence(t *testing.T) {
	mustReject(t, "a dimension with no confidence",
		func(s *Spec) { s.Interior.FloorTopZ.Confidence = "" }, "missing confidence")
}

func TestValidateCatchesBadModule(t *testing.T) {
	mustReject(t, "an inverted module range", func(s *Spec) {
		s.Modules = []Module{{Name: "bad", X: Range{500, 100}, Y: Range{0, 10}, ZFromFloor: Range{0, 10}}}
	}, "min, max")
}

func TestLoadRejectsMissingFile(t *testing.T) {
	if _, err := Load("does/not/exist.yaml"); err == nil {
		t.Fatal("expected an error for a missing spec")
	}
}

func TestRangeHelpers(t *testing.T) {
	r := Range{100, 300}
	if r.Len() != 200 || r.Mid() != 200 || !r.Valid() {
		t.Errorf("Range basics wrong: len=%g mid=%g", r.Len(), r.Mid())
	}
	if !r.Overlaps(Range{250, 400}, 1) {
		t.Error("overlapping ranges reported as disjoint")
	}
	if r.Overlaps(Range{300, 400}, 1) {
		t.Error("ranges touching at a point should not count as overlapping")
	}
}
