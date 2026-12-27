package spec

import (
	"math"
	"os"
	"path/filepath"
	"sort"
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

func TestValidateCatchesFoldingASeatThatIsNotThere(t *testing.T) {
	mustReject(t, "folding a seat that has been removed",
		func(s *Spec) { s.Seating.Row3.Folded = true }, "cannot be folded")
}

// Every folded number is derived from the upright panel by one rigid rotation,
// so none of them can drift away from the geometry they came from.
func TestFoldIsARigidRotation(t *testing.T) {
	s := load(t)
	r2 := s.Seating.Row2
	if !r2.Folded {
		t.Skip("shipped spec no longer folds row 2")
	}

	// Folding buys back the thickness as well as the lean: the panel swings
	// about its bottom-FRONT edge, so its whole thickness comes forward too.
	want := r2.BackrestLean() + r2.BackrestThickness.Value
	if got := r2.XRear.Value - r2.FoldedRearX(); math.Abs(got-want) > 1e-9 {
		t.Errorf("folding reclaims %g mm, want lean+thickness %g", got, want)
	}
	if r2.FoldedRearX() != r2.FoldHingeX() {
		t.Errorf("folded rearmost %g is not the hinge %g", r2.FoldedRearX(), r2.FoldHingeX())
	}
	if got, want := r2.FoldAngleDeg(), 90+r2.BackrestRakeDeg.Value; math.Abs(got-want) > 1e-9 {
		t.Errorf("fold angle %g, want 90 plus the %g rake", got, r2.BackrestRakeDeg.Value)
	}

	// A panel lying flat is thinner than its own thickness, by cos(rake).
	top := r2.FoldedTopAboveFloor()
	if top <= r2.CushionTopAboveFloor.Value {
		t.Errorf("folded top %g is not above the cushion %g", top, r2.CushionTopAboveFloor.Value)
	}
	if top >= r2.CushionTopAboveFloor.Value+r2.BackrestThickness.Value {
		t.Errorf("folded top %g ignores the rake — it should be thinner than %g thick",
			top, r2.BackrestThickness.Value)
	}
	if r2.OccupiedTopAboveFloor() != top || r2.OccupiedRearX() != r2.FoldedRearX() {
		t.Error("occupied extents disagree with the folded extents")
	}
	if r2.FoldedFrontX() >= r2.FoldedRearX() {
		t.Errorf("folded pack runs backwards: %g to %g", r2.FoldedFrontX(), r2.FoldedRearX())
	}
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

// -----------------------------------------------------------------------------
// Motion and fittings
// -----------------------------------------------------------------------------

func TestPivotEdgeResolvesAgainstTheModuleBox(t *testing.T) {
	m := Module{X: Range{100, 500}, Y: Range{-200, 200}, ZFromFloor: Range{10, 90}}
	cases := []struct {
		edge, axis string
		want       [3]float64
	}{
		{"rear-top", "y", [3]float64{500, 0, 1090}},
		{"front-bottom", "y", [3]float64{100, 0, 1010}},
		{"right-top", "x", [3]float64{300, 200, 1090}},
		{"left-bottom", "x", [3]float64{300, -200, 1010}},
		// A vertical hinge does not care about Z, so it stays at the middle.
		{"front-right", "z", [3]float64{100, 200, 1050}},
		{"rear-left", "z", [3]float64{500, -200, 1050}},
	}
	for _, c := range cases {
		mo := Motion{Kind: "hinge", Axis: c.axis, Amount: 90, PivotEdge: c.edge}
		if got := mo.PivotOf(m, 1000); got != c.want {
			t.Errorf("%s about %s resolved to %v, want %v", c.edge, c.axis, got, c.want)
		}
	}
}

func TestValidateCatchesAHingeAxisThatCannotUseThatEdge(t *testing.T) {
	mo := &Motion{Kind: "hinge", Axis: "y", Amount: 180, PivotEdge: "left-top"}
	err := mo.validate("m.motion")
	if err == nil || !strings.Contains(err.Error(), "not one of its words") {
		t.Errorf("a Y hinge on a left edge should be rejected, got %v", err)
	}
	// A vertical hinge takes the other pair of words: a door, not a lid.
	if err := (&Motion{Kind: "hinge", Axis: "z", Amount: 100, PivotEdge: "front-right"}).
		validate("m.motion"); err != nil {
		t.Errorf("a Z hinge on a front-right corner is a door: %v", err)
	}
	if err := (&Motion{Kind: "hinge", Axis: "z", Amount: 100, PivotEdge: "front-top"}).
		validate("m.motion"); err == nil {
		t.Error("a Z hinge cannot turn on a horizontal edge")
	}
}

func TestValidateCatchesAHingeWithNoPivotEdge(t *testing.T) {
	mo := &Motion{Kind: "hinge", Axis: "y", Amount: 180}
	if err := mo.validate("m.motion"); err == nil || !strings.Contains(err.Error(), "pivot_edge") {
		t.Errorf("a hinge without a pivot edge should be rejected, got %v", err)
	}
}

// A fitting may slide or hinge inside a sliding parent: the translations add
// and the hinge line is carried along. What does not compose is a rotation
// inside a rotation.
func TestValidateCatchesMotionInsideAHingedCarrier(t *testing.T) {
	mustReject(t, "a fitting inside something that hinges", func(s *Spec) {
		var hinged string
		for _, m := range s.Modules {
			if m.Parent == "" && m.MovesWith == "" && m.Motion != nil && m.Motion.Kind == "hinge" {
				hinged = m.Name
			}
		}
		if hinged == "" {
			return
		}
		s.Modules = append(s.Modules, Module{
			Name: "impossible", Type: "box", Parent: hinged,
			X: Range{2000, 2100}, Y: Range{-10, 10}, ZFromFloor: Range{560, 580},
			Motion: &Motion{Kind: "slide", Axis: "x", Amount: 50},
		})
	}, "nothing carried by it")
}

func TestFittingsMayHingeInsideASlidingParent(t *testing.T) {
	s := load(t)
	for _, m := range s.Modules {
		if m.Parent == "" || m.Motion == nil || m.Motion.Kind != "hinge" {
			continue
		}
		if m.Motion.PivotEdge == "" {
			t.Errorf("%s hinges inside a parent but names no edge", m.Name)
		}
		return
	}
	t.Skip("nothing in the shipped spec hinges inside a parent")
}

// moves_with carries a part without claiming it is inside anything, which is
// what a tap standing ON the worktop needs.
func TestMovesWithIsNotContainment(t *testing.T) {
	s := load(t)
	found := false
	for _, m := range s.Modules {
		if m.MovesWith == "" {
			continue
		}
		found = true
		if m.Parent != "" {
			t.Errorf("%s has both parent and moves_with", m.Name)
		}
		var host Module
		for _, c := range s.Modules {
			if c.Name == m.MovesWith {
				host = c
			}
		}
		if host.Name == "" {
			t.Fatalf("%s moves with %q, which does not exist", m.Name, m.MovesWith)
		}
		// The real invariant: if it were wholly inside its host, `parent` would
		// be the right word and containment would be worth checking. Sitting on
		// top of the host, or beside it, is what moves_with is for.
		inside := m.X[0] >= host.X[0]-1 && m.X[1] <= host.X[1]+1 &&
			m.Y[0] >= host.Y[0]-1 && m.Y[1] <= host.Y[1]+1 &&
			m.ZFromFloor[0] >= host.ZFromFloor[0]-1 && m.ZFromFloor[1] <= host.ZFromFloor[1]+1
		if inside {
			t.Errorf("%s is wholly inside %s, so it should be a parent, not moves_with",
				m.Name, host.Name)
		}
	}
	if !found {
		t.Skip("nothing in the shipped spec uses moves_with")
	}
}

func TestValidateCatchesBothParentAndMovesWith(t *testing.T) {
	mustReject(t, "a module claiming both relationships", func(s *Spec) {
		for i := range s.Modules {
			if s.Modules[i].Parent != "" {
				s.Modules[i].MovesWith = s.Modules[i].Parent
				return
			}
		}
	}, "pick one")
}

func TestValidateCatchesAnOrphanFitting(t *testing.T) {
	mustReject(t, "a fitting whose parent does not exist", func(s *Spec) {
		for i := range s.Modules {
			if s.Modules[i].Parent != "" {
				s.Modules[i].Parent = "no_such_drawer"
				return
			}
		}
	}, "does not exist")
}

// -----------------------------------------------------------------------------
// Carcasses
// -----------------------------------------------------------------------------

func TestValidateCatchesACarcassWithNoThickness(t *testing.T) {
	mustReject(t, "a carcass with no panel thickness", func(s *Spec) {
		for i := range s.Modules {
			if s.Modules[i].IsCarcass() {
				s.Modules[i].Thickness = 0
				return
			}
		}
	}, "thickness")
}

func TestValidateCatchesTooManyDivisions(t *testing.T) {
	mustReject(t, "more divider than compartment", func(s *Spec) {
		for i := range s.Modules {
			if s.Modules[i].IsCarcass() && s.Modules[i].Divisions > 1 {
				s.Modules[i].Divisions = 200
				return
			}
		}
	}, "more divider than compartment")
}

func TestValidateCatchesAnUnknownOpenFace(t *testing.T) {
	mustReject(t, "an open face that is not a face", func(s *Spec) {
		for i := range s.Modules {
			if s.Modules[i].IsCarcass() {
				s.Modules[i].Open = []string{"sideways"}
				return
			}
		}
	}, "is not a face")
}

func TestValidateCatchesAnUnknownModuleType(t *testing.T) {
	mustReject(t, "an unknown module type",
		func(s *Spec) { s.Modules[0].Type = "blob" }, "unknown type")
}

// A drawer runs on rails, so it cannot travel further than it is long. This is
// the rule that catches the class of error where a 830 mm drawer is given
// 1300 mm of travel and floats out of its own carcass in the animation.
func TestValidateCatchesADrawerLongerOnTravelThanOnLength(t *testing.T) {
	mustReject(t, "a drawer that runs out further than itself", func(s *Spec) {
		for i := range s.Modules {
			m := &s.Modules[i]
			if m.Motion != nil && m.Motion.Kind == "slide" {
				m.Motion.Amount = m.X.Len() + m.Y.Len() + m.ZFromFloor.Len() + 100
				return
			}
		}
	}, "cannot run out further than itself")
}

// ...but a lift has no rails and no such limit.
func TestLiftMayTravelFurtherThanItsOwnThickness(t *testing.T) {
	s := load(t)
	found := false
	for _, m := range s.Modules {
		if m.Motion == nil || m.Motion.Kind != "lift" {
			continue
		}
		found = true
		span := map[string]Range{"x": m.X, "y": m.Y, "z": m.ZFromFloor}[m.Motion.Axis]
		if math.Abs(m.Motion.Amount) <= span.Len() {
			t.Errorf("%s is a lift but does not out-travel itself; it could just be a slide", m.Name)
		}
	}
	if !found {
		t.Skip("nothing in the shipped spec is lifted out")
	}
}

// Every DRAWER should clear its carcass, or the compartments at the far end are
// unreachable however the animation looks. Scoped to carcasses: those are the
// boxes you build and reach into. Other things slide for other reasons — a
// folded mattress stack gets shoved 300 mm off a hatch and that is not a
// drawer failing to open.
// Drawers used to be required to run their whole length, on the theory that
// anything less is storage you cannot reach. The hardware market disagrees:
// the longest full-extension pair anyone sells at a sane price is 1200 mm, so
// a 1350 unit keeps 150 inside whatever the drawing says. What matters now is
// that the shortfall is small enough to reach past, and that no drawer claims
// travel its own slides could not deliver.
func TestDrawersRunAsFarAsTheirSlidesAllow(t *testing.T) {
	const catalogueMax = 1200.0
	s := load(t)
	for _, m := range s.Modules {
		if m.Motion == nil || m.Motion.Kind != "slide" || !m.IsCarcass() {
			continue
		}
		span := map[string]Range{"x": m.X, "y": m.Y, "z": m.ZFromFloor}[m.Motion.Axis]
		got := math.Abs(m.Motion.Amount)
		if got > span.Len()+1 {
			t.Errorf("%s runs %.0f but is only %.0f long — a drawer cannot run out further "+
				"than itself", m.Name, got, span.Len())
		}
		if got > catalogueMax+1 {
			t.Errorf("%s wants %.0fmm of travel; nobody sells a full-extension pair past %.0f "+
				"without going industrial", m.Name, got, catalogueMax)
		}
		if reach := got / span.Len(); reach < 0.85 {
			t.Errorf("%s only comes out %.0f%% of its own length — that is a bin at the back "+
				"you will never empty", m.Name, reach*100)
		}
	}
}

// An open face needs no panel, so it needs no room for one. A ladder frame is
// 45 mm tall and made of 45 mm timber, and that is not a mistake.
func TestCarcassWithOpenFacesNeedsNoRoomForThem(t *testing.T) {
	m := Module{
		Name: "frame", Type: "carcass", Thickness: 45,
		Open: []string{"top", "bottom"},
		X:    Range{0, 1000}, Y: Range{0, 500}, ZFromFloor: Range{0, 45},
	}
	if err := validateCarcass(m); err != nil {
		t.Errorf("an open-topped, open-bottomed frame should be legal: %v", err)
	}
	m.Open = nil
	if err := validateCarcass(m); err == nil {
		t.Error("with a top and a bottom, 90mm of panel does not fit in 45mm")
	}
}

// pivot_offset shifts the hinge line off the named edge. It has to survive
// being returned — a deferred write to an unnamed result is discarded, which
// is exactly how this went wrong the first time and why the offset silently
// did nothing.
func TestPivotOffsetIsActuallyApplied(t *testing.T) {
	m := Module{X: Range{100, 500}, Y: Range{-200, 200}, ZFromFloor: Range{10, 90}}
	plain := Motion{Kind: "hinge", Axis: "y", Amount: 180, PivotEdge: "front-top"}
	offset := plain
	offset.PivotOffset = [3]float64{5, -7, 40}

	a, b := plain.PivotOf(m, 1000), offset.PivotOf(m, 1000)
	want := [3]float64{a[0] + 5, a[1] - 7, a[2] + 40}
	if b != want {
		t.Errorf("pivot with offset = %v, want %v (plain was %v)", b, want, a)
	}
}

// The mattress tri-fold only works if the second flap hinges about the top of
// the first, which is the whole reason pivot_offset exists. Assert the stack
// really is three layers and not two sections in the same place.
func TestFoldedSectionsStackRatherThanCollide(t *testing.T) {
	s := load(t)
	floorZ := s.Interior.FloorTopZ.Value
	tops := map[float64]int{}
	base := 0.0
	for _, m := range s.Modules {
		if !strings.HasPrefix(m.Name, "mattress_left_") {
			continue
		}
		if m.Motion == nil {
			base = m.ZFromFloor[1]
			continue
		}
		p := m.Motion.PivotOf(m, floorZ)
		lo := 2*p[2] - (floorZ + m.ZFromFloor[1]) - floorZ
		tops[math.Round(lo)]++
	}
	if base == 0 {
		t.Skip("no static mattress section in the shipped spec")
	}
	for z, n := range tops {
		if n > 1 {
			t.Errorf("%d folded sections all land at %g — they are inside each other", n, z)
		}
	}
	if len(tops) != 2 {
		t.Fatalf("expected two folding sections, got %d", len(tops))
	}
	var zs []float64
	for z := range tops {
		zs = append(zs, z)
	}
	sort.Float64s(zs)
	if zs[0] != base || zs[1] != base+80 {
		t.Errorf("stack lands at %v; want %g then %g — three layers of 80", zs, base, base+80)
	}
}

// A motion that declares what has to move first must name things that exist,
// and must not name itself.
func TestValidateCatchesAMotionRequiringNothingReal(t *testing.T) {
	mustReject(t, "a motion requiring a module that does not exist", func(s *Spec) {
		for i := range s.Modules {
			if s.Modules[i].Motion != nil {
				s.Modules[i].Motion.Requires = []Requires{{Part: "no_such_thing", At: 1}}
				return
			}
		}
	}, "requires unknown module")
}

func TestValidateCatchesAMotionRequiringItself(t *testing.T) {
	mustReject(t, "a motion requiring itself", func(s *Spec) {
		for i := range s.Modules {
			if s.Modules[i].Motion != nil {
				s.Modules[i].Motion.Requires = []Requires{{Part: s.Modules[i].Name, At: 1}}
				return
			}
		}
	}, "requires itself")
}

// The bed hatch is the case this exists for: folded, the mattress stack still
// covers part of it, so the hatch has to move the stack as well as the flaps.
func TestHatchRequiresEverythingThatCoversIt(t *testing.T) {
	s := load(t)
	var hatch Module
	for _, m := range s.Modules {
		if m.Name == "bed_hatch" {
			hatch = m
		}
	}
	if hatch.Name == "" {
		t.Skip("no bed hatch in the shipped spec")
	}
	required := map[string]bool{}
	for _, r := range hatch.Motion.Requires {
		required[r.Part] = true
	}
	for _, m := range s.Modules {
		if !strings.HasPrefix(m.Name, "mattress_") {
			continue
		}
		// Only the sections that actually sit over the hatch in plan.
		if m.X.Overlaps(hatch.X, 1) && m.Y.Overlaps(hatch.Y, 1) && !required[m.Name] {
			t.Errorf("%s covers the hatch but the hatch does not move it", m.Name)
		}
	}
	if len(required) == 0 {
		t.Error("the hatch requires nothing, so pressing it would lift the mattress with it")
	}
}
