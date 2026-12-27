package model

import (
	"math"
	"strings"
	"testing"

	"vito/internal/geom"
	"vito/internal/spec"
)

const specPath = "../../spec/vito_w447_l2_tourer_4x4.yaml"

func loadReal(t *testing.T) *spec.Spec {
	t.Helper()
	s, err := spec.Load(specPath)
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	return s
}

func find(t *testing.T, m *Model, name string) *Part {
	t.Helper()
	for i := range m.Parts {
		if m.Parts[i].Name == name {
			return &m.Parts[i]
		}
	}
	t.Fatalf("no part named %q", name)
	return nil
}

func bounds(p *Part) (min, max geom.Vec3) { return geom.BBox(p.Mesh) }

func TestEveryPartHasGeometryAndIdentity(t *testing.T) {
	m := Build(loadReal(t))
	if len(m.Parts) < 20 {
		t.Errorf("only %d parts — the detailed model should have many more", len(m.Parts))
	}
	seen := map[string]bool{}
	for _, p := range m.Parts {
		if p.Name == "" || p.Label == "" || p.Group == "" {
			t.Errorf("part %q is missing name, label or group", p.Name)
		}
		if seen[p.Name] {
			t.Errorf("duplicate part name %q — exporters key on this", p.Name)
		}
		seen[p.Name] = true
		if len(p.Mesh.Tris) == 0 && len(p.Lines) == 0 {
			t.Errorf("part %q has no geometry", p.Name)
		}
	}
}

func TestExpectedPartsExist(t *testing.T) {
	m := Build(loadReal(t))
	want := []string{
		"exterior_body", "wheel_front_left", "wheel_rear_right",
		"interior_shell", "floor", "build_volume",
		"wheel_arch_left", "wheel_arch_right",
		"pillar_B_left", "pillar_C_right", "pillar_D_left",
		"seat_row1_driver_cushion", "seat_row1_driver_backrest",
		"seat_row2_cushion", "seat_row2_backrest", "under_row2",
		"seat_row3_cushion", "glass_sliding_door_glass",
		"aperture_rear_doors", "aperture_sliding_door", "exterior_envelope",
	}
	have := map[string]bool{}
	for _, p := range m.Parts {
		have[p.Name] = true
	}
	for _, w := range want {
		if !have[w] {
			t.Errorf("missing part %q", w)
		}
	}
}

func TestNoDegenerateTrianglesSurvive(t *testing.T) {
	m := Build(loadReal(t))
	for _, p := range m.Parts {
		for i, tri := range p.Mesh.Tris {
			a, b, c := p.Mesh.Verts[tri[0]], p.Mesh.Verts[tri[1]], p.Mesh.Verts[tri[2]]
			if b.Sub(a).Cross(c.Sub(a)).Length() < 1e-9 {
				t.Errorf("part %q triangle %d is degenerate", p.Name, i)
			}
		}
	}
}

func TestGeometryStaysInsideTheVehicle(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	maxX := s.Exterior.Wheelbase.Value + s.Exterior.RearOverhang.Value
	minX := -s.Exterior.FrontOverhang.Value
	maxY := s.Exterior.WidthExclMirrors.Value / 2
	maxZ := s.Exterior.HeightOverall.Value

	for _, p := range m.Parts {
		if len(p.Mesh.Verts) == 0 {
			continue
		}
		lo, hi := bounds(&p)
		// The rear aperture marker deliberately hangs just outside the rear face.
		if hi.X > maxX+30 || lo.X < minX-1 {
			t.Errorf("part %q spans X %g..%g, outside %g..%g", p.Name, lo.X, hi.X, minX, maxX)
		}
		if math.Max(math.Abs(lo.Y), math.Abs(hi.Y)) > maxY+1 {
			t.Errorf("part %q spans Y %g..%g, outside half-width %g", p.Name, lo.Y, hi.Y, maxY)
		}
		if hi.Z > maxZ+1 || lo.Z < -1 {
			t.Errorf("part %q spans Z %g..%g, outside 0..%g", p.Name, lo.Z, hi.Z, maxZ)
		}
	}
}

// -----------------------------------------------------------------------------
// The precision claims
// -----------------------------------------------------------------------------

// The interior shell must actually taper, otherwise lofting bought us nothing.
func TestInteriorShellTapers(t *testing.T) {
	s := loadReal(t)
	z := s.Interior.FloorTopZ.Value + 800
	wide := s.InteriorHalfWidth(2100, z)
	rear := s.InteriorHalfWidth(s.Interior.RearInnerX.Value, z)
	if wide-rear < 20 {
		t.Errorf("shell taper is only %g mm from widest to rear", wide-rear)
	}
}

// The build volume must respect the arch DOME, not a bounding box: below the
// arch top it may only be full width where the dome has already fallen away.
func TestBuildVolumeFollowsTheArchDome(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	bv := find(t, m, "build_volume")

	floorZ := s.Interior.FloorTopZ.Value
	hwClear := s.Interior.WidthBetweenArch.Value / 2

	for _, v := range bv.Mesh.Verts {
		archTop := floorZ + s.WheelArches.HeightAt(v.X)
		if v.Z < archTop-1e-6 && math.Abs(v.Y) > hwClear+1e-6 {
			t.Fatalf("build volume is %g wide at X=%g, Z=%g, but the arch reaches %g there",
				math.Abs(v.Y)*2, v.X, v.Z, archTop)
		}
	}
}

// ...and conversely, it must reclaim the width where the arch is gone. A box
// model would leave the whole 900mm pinched.
func TestBuildVolumeReclaimsWidthBeyondTheArch(t *testing.T) {
	s := loadReal(t)
	floorZ := s.Interior.FloorTopZ.Value
	hwClear := s.Interior.WidthBetweenArch.Value / 2

	beyond := s.WheelArches.CentreX.Value + s.WheelArches.Length.Value/2 + 50
	prof := buildProfileAt(s, beyond, floorZ)
	widestLow := 0.0
	for _, p := range prof {
		if p.Z < floorZ+100 {
			widestLow = math.Max(widestLow, p.Y)
		}
	}
	if widestLow <= hwClear+1 {
		t.Errorf("at X=%g (past the arch) the free width at floor level is still pinched to %g",
			beyond, widestLow*2)
	}
}

func TestBuildVolumeStartsAtTheMeasuredRowTwo(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	bv := find(t, m, "build_volume")
	lo, _ := bounds(bv)
	if math.Abs(lo.X-s.Seating.Row2.XRear.Value) > 1 {
		t.Errorf("build volume starts at X=%g, want row2.x_rear %g", lo.X, s.Seating.Row2.XRear.Value)
	}
}

// loadUpright is the real spec with row 2 put back up. The shipped spec plans
// the van in camp mode, but the upright geometry still has to be right — it is
// what travel mode and every clearance decision falls back to.
func loadUpright(t *testing.T) *spec.Spec {
	t.Helper()
	s := loadReal(t)
	s.Seating.Row2.Folded = false
	return s
}

// The seat must be a cushion and a leaning backrest, and the backrest's
// rearmost point must be exactly the measured x_rear.
func TestRowTwoBackrestRearmostPointIsTheMeasurement(t *testing.T) {
	s := loadUpright(t)
	m := Build(s)
	br := find(t, m, "seat_row2_backrest")
	_, hi := bounds(br)
	if math.Abs(hi.X-s.Seating.Row2.XRear.Value) > 1e-6 {
		t.Errorf("backrest reaches X=%g, but the measured seatback position is %g",
			hi.X, s.Seating.Row2.XRear.Value)
	}
}

// The folded mesh must be the upright mesh, rotated. Not a box that looks like
// it — rotated, so that turning it back by the hinge motion the viewer is given
// lands exactly on the upright geometry. If this drifts, the animation lies.
func TestFoldedBackrestIsTheUprightPanelRotated(t *testing.T) {
	s := loadReal(t)
	if !s.Seating.Row2.Folded {
		t.Skip("shipped spec no longer folds row 2")
	}
	r2 := s.Seating.Row2
	floorZ := s.Interior.FloorTopZ.Value
	folded := find(t, Build(s), "seat_row2_backrest")
	upright := find(t, Build(loadUpright(t)), "seat_row2_backrest")

	if len(folded.Mesh.Verts) != len(upright.Mesh.Verts) {
		t.Fatalf("folded has %d verts, upright %d — not the same panel",
			len(folded.Mesh.Verts), len(upright.Mesh.Verts))
	}
	// Turn the folded panel back up by the motion the viewer is handed.
	_, mo := foldMotion(r2, floorZ)
	back := rotateXZ(folded.Mesh.Verts, r2.FoldHingeX(), floorZ+r2.CushionTopAboveFloor.Value, mo.Amount)
	for i, v := range back {
		w := upright.Mesh.Verts[i]
		if math.Abs(v.X-w.X) > 1e-6 || math.Abs(v.Z-w.Z) > 1e-6 {
			t.Fatalf("vertex %d rotates back to (%.3f, %.3f), upright is (%.3f, %.3f)",
				i, v.X, v.Z, w.X, w.Z)
		}
	}

	lo, hi := bounds(folded)
	if math.Abs(hi.X-r2.FoldedRearX()) > 1e-6 {
		t.Errorf("folded reaches X=%g, want the hinge at %g", hi.X, r2.FoldedRearX())
	}
	if math.Abs(lo.Z-(floorZ+r2.CushionTopAboveFloor.Value)) > 1e-6 {
		t.Errorf("folded panel floats at Z=%g instead of resting on the cushion", lo.Z)
	}
	if math.Abs(hi.Z-(floorZ+r2.FoldedTopAboveFloor())) > 1e-6 {
		t.Errorf("folded panel tops out at %g, want %g", hi.Z, floorZ+r2.FoldedTopAboveFloor())
	}
}

func TestBackrestActuallyLeans(t *testing.T) {
	s := loadUpright(t)
	m := Build(s)
	br := find(t, m, "seat_row2_backrest")

	zc := s.Interior.FloorTopZ.Value + s.Seating.Row2.CushionTopAboveFloor.Value
	zt := s.Interior.FloorTopZ.Value + s.Seating.Row2.BackrestTopAboveFloor.Value

	maxAtBottom, maxAtTop := 0.0, 0.0
	for _, v := range br.Mesh.Verts {
		if math.Abs(v.Z-zc) < 1 {
			maxAtBottom = math.Max(maxAtBottom, v.X)
		}
		if math.Abs(v.Z-zt) < 1 {
			maxAtTop = math.Max(maxAtTop, v.X)
		}
	}
	lean := maxAtTop - maxAtBottom
	if math.Abs(lean-s.Seating.Row2.BackrestLean()) > 1 {
		t.Errorf("backrest leans %g mm in the mesh, spec says %g", lean, s.Seating.Row2.BackrestLean())
	}
	if lean < 50 {
		t.Errorf("backrest barely leans (%g mm) — it is effectively a box again", lean)
	}
}

func TestUnderSeatVolumeIsBelowTheCushion(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	u := find(t, m, "under_row2")
	_, hi := bounds(u)
	want := s.Interior.FloorTopZ.Value + s.Seating.Row2.UnderSeatClearHeight.Value
	if math.Abs(hi.Z-want) > 1e-6 {
		t.Errorf("under-seat volume tops out at %g, want %g", hi.Z, want)
	}
	if m.Metrics.UnderRow2VolumeL < 50 {
		t.Errorf("under-row-2 volume is only %.0f L; expected a usable amount", m.Metrics.UnderRow2VolumeL)
	}
}

func TestWheelArchMeshIsADome(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	arch := find(t, m, "wheel_arch_right")
	floorZ := s.Interior.FloorTopZ.Value

	// Every vertex must sit on or under the outline, never above it.
	for _, v := range arch.Mesh.Verts {
		limit := floorZ + s.WheelArches.HeightAt(v.X) + 1e-6
		if v.Z > limit {
			t.Errorf("arch vertex at X=%g is %g high, but the outline allows %g", v.X, v.Z, limit)
		}
	}
	lo, hi := bounds(arch)
	wantLen := s.WheelArches.Length.Value
	if math.Abs((hi.X-lo.X)-wantLen) > 2 {
		t.Errorf("arch spans %g mm, want %g", hi.X-lo.X, wantLen)
	}
	if math.Abs((hi.Y-lo.Y)-s.WheelArches.IntrusionPerSide.Value) > 2 {
		t.Errorf("arch intrudes %g mm, want %g", hi.Y-lo.Y, s.WheelArches.IntrusionPerSide.Value)
	}
}

func TestWheelsSitOnTheGround(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	for _, name := range []string{"wheel_front_left", "wheel_rear_right"} {
		lo, hi := bounds(find(t, m, name))
		if lo.Z > 5 {
			t.Errorf("%s floats %g mm above the ground", name, lo.Z)
		}
		if math.Abs((hi.Z-lo.Z)-s.Exterior.Wheels.Diameter) > 5 {
			t.Errorf("%s is %g mm tall, want %g", name, hi.Z-lo.Z, s.Exterior.Wheels.Diameter)
		}
	}
}

func TestExteriorBodyMatchesOverallDimensions(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	lo, hi := bounds(find(t, m, "exterior_body"))

	if math.Abs((hi.X-lo.X)-s.Exterior.LengthOverall.Value) > 5 {
		t.Errorf("body is %g mm long, want %g", hi.X-lo.X, s.Exterior.LengthOverall.Value)
	}
	if math.Abs((hi.Y-lo.Y)-s.Exterior.WidthExclMirrors.Value) > 20 {
		t.Errorf("body is %g mm wide, want %g", hi.Y-lo.Y, s.Exterior.WidthExclMirrors.Value)
	}
	if math.Abs(hi.Z-s.Exterior.HeightOverall.Value) > 20 {
		t.Errorf("body is %g mm tall, want %g", hi.Z, s.Exterior.HeightOverall.Value)
	}
}

// The body must read as a van: low at the nose, tall over the load area.
func TestExteriorBodyHasABonnetAndARoof(t *testing.T) {
	s := loadReal(t)
	sts := s.Exterior.Shape.Stations
	nose := sts[0].ZTop
	roof := 0.0
	for _, st := range sts {
		roof = math.Max(roof, st.ZTop)
	}
	if roof-nose < 700 {
		t.Errorf("nose is %g and roof is %g — that silhouette is a brick, not a van", nose, roof)
	}
}

func TestExteriorBodyIsIllustrativeAndSaysSo(t *testing.T) {
	m := Build(loadReal(t))
	note := find(t, m, "exterior_body").Note
	if !strings.Contains(strings.ToUpper(note), "ILLUSTRATIVE") {
		t.Error("the body shell must declare that it is not survey data")
	}
}

// -----------------------------------------------------------------------------
// Metrics
// -----------------------------------------------------------------------------

func TestMetricsAreConsistentWithGeometry(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	mt := m.Metrics

	if mt.BuildLength != s.BuildSpaceLength() {
		t.Errorf("BuildLength %g != spec build space %g", mt.BuildLength, s.BuildSpaceLength())
	}
	if mt.BuildWidthAtRear >= mt.BuildWidthMax {
		t.Errorf("rear width %g should be less than max width %g", mt.BuildWidthAtRear, mt.BuildWidthMax)
	}
	box := mt.BuildLength * mt.BuildWidthMax * mt.BuildHeight / 1e9
	if mt.BuildVolumeM3 <= 0 || mt.BuildVolumeM3 > box {
		t.Errorf("free volume %.3f m³ is not in (0, %.3f]", mt.BuildVolumeM3, box)
	}
	if mt.Confidence["measured"] == 0 {
		t.Error("expected at least one measured dimension")
	}
	if mt.Confidence["estimated"] == 0 {
		t.Error("expected estimated dimensions — the calibration workflow depends on them")
	}
}

// The correction to row 2 must show up as more build length, not just a
// different-looking picture.
func TestMeasuredRowTwoGainsBuildLength(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	if m.Metrics.BuildLength < 1600 {
		t.Errorf("build length is %g; the measured row 2 position should give ~1627",
			m.Metrics.BuildLength)
	}
}

func TestModulesLandOnTheFloor(t *testing.T) {
	s := loadReal(t)
	s.Modules = []spec.Module{{
		Name: "bed", Type: "box",
		X: spec.Range{2757, 4157}, Y: spec.Range{-635, 635}, ZFromFloor: spec.Range{0, 400},
	}}
	m := Build(s)
	lo, hi := bounds(find(t, m, "module_bed"))
	if math.Abs(lo.Z-s.Interior.FloorTopZ.Value) > 1e-6 {
		t.Errorf("module base at Z=%g, want floor level %g", lo.Z, s.Interior.FloorTopZ.Value)
	}
	if math.Abs(hi.Z-(s.Interior.FloorTopZ.Value+400)) > 1e-6 {
		t.Errorf("module top at Z=%g, want %g", hi.Z, s.Interior.FloorTopZ.Value+400)
	}
}

// -----------------------------------------------------------------------------
// Motion, fittings and routes
// -----------------------------------------------------------------------------

// A hinge has to turn about a real edge of the part. The infill panel folds
// backwards onto the deck, and where it lands is the whole point — it is the
// difference between a panel you stow and a panel you carry.
func TestHingedPanelLandsOnTheDeck(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	panel := find(t, m, "module_bed_infill_left")
	if panel.Motion == nil || panel.Motion.Kind != "hinge" || panel.Pivot == nil {
		t.Fatal("the infill panel should hinge about a resolved pivot")
	}
	lo, hi := bounds(panel)
	floorZ := s.Interior.FloorTopZ.Value
	// Pivot must be the panel's own rear-top edge, not an arbitrary point.
	if math.Abs(panel.Pivot[0]-hi.X) > 1e-6 || math.Abs(panel.Pivot[2]-hi.Z) > 1e-6 {
		t.Errorf("pivot %v is not the rear-top edge (X=%g, Z=%g)", *panel.Pivot, hi.X, hi.Z)
	}
	// Swinging it through the motion must put it flat on top of the deck.
	rad := panel.Motion.Amount * math.Pi / 180
	c, sn := math.Cos(rad), math.Sin(rad)
	swung := func(x, z float64) (float64, float64) {
		dx, dz := x-panel.Pivot[0], z-panel.Pivot[2]
		return panel.Pivot[0] + dx*c + dz*sn, panel.Pivot[2] - dx*sn + dz*c
	}
	x0, z0 := swung(lo.X, lo.Z)
	x1, z1 := swung(hi.X, hi.Z)
	gotLoZ, gotHiZ := math.Min(z0, z1), math.Max(z0, z1)
	deck := find(t, m, "module_bed_deck")
	_, deckHi := bounds(deck)
	if math.Abs(gotLoZ-deckHi.Z) > 1e-6 {
		t.Errorf("folded panel sits at Z=%g, deck top is %g — it should land on it", gotLoZ-floorZ, deckHi.Z-floorZ)
	}
	if gotHiZ-gotLoZ < 1 {
		t.Error("folded panel has no thickness")
	}
	if math.Min(x0, x1) < deckHi.X-deck.Mesh.Verts[0].X && math.Max(x0, x1) > deckHi.X {
		t.Errorf("folded panel spans X %g..%g, past the rear of the deck at %g",
			math.Min(x0, x1), math.Max(x0, x1), deckHi.X)
	}
}

// A fitting moves with the thing it is fitted to. Any motion it declares is
// its OWN and composes on top — that is how a side drawer inside a slide-out
// kitchen ends up in the right place.
func TestFittingsFollowTheirParent(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	found := 0
	for _, mod := range s.Modules {
		if mod.Parent == "" && mod.MovesWith == "" {
			continue
		}
		found++
		child := find(t, m, "module_"+mod.Name)
		want := "module_" + mod.Parent + mod.MovesWith
		if child.Follows != want {
			t.Errorf("%s follows %q, want %q — it would be left hanging in mid-air",
				mod.Name, child.Follows, want)
		}
		if child.Motion != nil && child.Motion.Kind == "hinge" && child.Pivot == nil {
			t.Errorf("%s hinges inside its parent but has no resolved pivot", mod.Name)
		}
	}
	if found == 0 {
		t.Skip("no fittings in the shipped spec")
	}
}

// Every panel of a carcass must move with the carcass, or a drawer pulls out
// and leaves its own sides behind.
func TestCarcassPanelsFollowTheCarcass(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	found := 0
	for _, mod := range s.Modules {
		if !mod.IsCarcass() {
			continue
		}
		found++
		owner := find(t, m, "module_"+mod.Name)
		if mod.Motion != nil && owner.Motion == nil {
			t.Errorf("%s: the named part lost the module's motion", mod.Name)
		}
		// Match by the panel names this carcass actually generates. Prefix
		// matching would sweep up nested modules — kitchen_drawer_food is not
		// a panel of kitchen_drawer.
		spawned := carcassPanels(mod, s.Interior.FloorTopZ.Value)
		if len(spawned) < 2 {
			t.Errorf("%s is a carcass but produced %d panels", mod.Name, len(spawned))
		}
		for _, pl := range spawned[1:] {
			p := find(t, m, "module_"+mod.Name+"_"+pl.suffix)
			if p.Follows != "module_"+mod.Name {
				t.Errorf("%s follows %q, want the carcass it belongs to", p.Name, p.Follows)
			}
			if p.Motion != nil {
				t.Errorf("%s carries its own motion; it should inherit", p.Name)
			}
		}
	}
	if found == 0 {
		t.Skip("no carcasses in the shipped spec")
	}
}

// The panels have to be the box: nothing sticking out, and a real void inside.
func TestCarcassPanelsStayInsideTheirBoxAndLeaveAVoid(t *testing.T) {
	s := loadReal(t)
	floorZ := s.Interior.FloorTopZ.Value
	for _, mod := range s.Modules {
		if !mod.IsCarcass() {
			continue
		}
		panels := carcassPanels(mod, floorZ)
		if len(panels) == 0 {
			t.Errorf("%s produced no panels", mod.Name)
			continue
		}
		vol := 0.0
		for _, pl := range panels {
			if pl.min.X < mod.X[0]-1e-6 || pl.max.X > mod.X[1]+1e-6 ||
				pl.min.Y < mod.Y[0]-1e-6 || pl.max.Y > mod.Y[1]+1e-6 ||
				pl.min.Z < floorZ+mod.ZFromFloor[0]-1e-6 || pl.max.Z > floorZ+mod.ZFromFloor[1]+1e-6 {
				t.Errorf("%s panel %q escapes the module box", mod.Name, pl.suffix)
			}
			vol += (pl.max.X - pl.min.X) * (pl.max.Y - pl.min.Y) * (pl.max.Z - pl.min.Z)
		}
		box := mod.X.Len() * mod.Y.Len() * mod.ZFromFloor.Len()
		if vol >= box*0.9 {
			t.Errorf("%s panels fill %.0f%% of the box — that is a block, not a carcass",
				mod.Name, vol/box*100)
		}
		if mod.Divisions > 1 {
			want := len(panels)
			divs := 0
			for _, pl := range panels {
				if strings.HasPrefix(pl.suffix, "divider_") {
					divs++
				}
			}
			if divs != mod.Divisions-1 {
				t.Errorf("%s has %d dividers for %d compartments (of %d panels)",
					mod.Name, divs, mod.Divisions, want)
			}
		}
	}
}

func TestFittingThatEscapesItsParentIsABlocker(t *testing.T) {
	s := loadReal(t)
	var child, parent int = -1, -1
	for i, mod := range s.Modules {
		if mod.Parent != "" {
			child = i
			for j, p := range s.Modules {
				if p.Name == mod.Parent {
					parent = j
				}
			}
			break
		}
	}
	if child < 0 {
		t.Skip("no fittings in the shipped spec")
	}
	if got := len(checkFitting(s, s.Modules[child])); got != 0 {
		t.Fatalf("the shipped fitting already reports %d problems", got)
	}
	s.Modules[child].ZFromFloor[1] = s.Modules[parent].ZFromFloor[1] + 120
	f := checkFitting(s, s.Modules[child])
	if len(f) != 1 || f[0].Severity != Blocker {
		t.Fatalf("a fitting sticking out of its parent should be one blocker, got %+v", f)
	}
	if math.Abs(f[0].Overlap-120) > 1e-6 {
		t.Errorf("reported overlap %g, want 120", f[0].Overlap)
	}
}

// Headroom along a path says nothing about the hole at the end of it.
func TestRoutesReportTheirTightestOpening(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	if len(m.Routes) == 0 {
		t.Skip("no routes in the shipped spec")
	}
	body := s.Routes.Body
	for _, r := range m.Routes {
		if len(r.Gates) == 0 {
			t.Errorf("route %q declares no gates, so nothing checks whether the body fits through", r.Name)
			continue
		}
		want, wantAt := math.Inf(1), ""
		for _, g := range r.Gates {
			if v := math.Min(g.Width-body.Width, g.Height-body.Height); v < want {
				want, wantAt = v, g.Name
			}
		}
		if math.Abs(r.TightestGate-want) > 1e-6 || r.TightestGateA != wantAt {
			t.Errorf("route %q: tightest gate %g at %q, want %g at %q",
				r.Name, r.TightestGate, r.TightestGateA, want, wantAt)
		}
		if r.TightestGate < 0 {
			t.Errorf("route %q cannot pass its own %s — the body is %g x %g",
				r.Name, r.TightestGateA, body.Width, body.Height)
		}
	}
}

// A route that declares what it has to move must not then be judged against it.
func TestRouteHeadroomIgnoresWhatTheRouteMoves(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	for i, r := range m.Routes {
		if len(r.Requires) == 0 {
			continue
		}
		if r.Clearance <= 0 {
			t.Errorf("route %q has %g mm of headroom even after moving what it declares",
				r.Name, r.Clearance)
		}
		// Drop the requirements and the same route must become impossible —
		// otherwise declaring them was decoration.
		bare := s.Routes.Items[i]
		bare.Requires = nil
		if got := routeHeadroom(s, bare, s.Interior.FloorTopZ.Value, s.Routes.Body.Height); got >= 0 {
			t.Errorf("route %q clears by %g mm without moving anything, so its requires are not real",
				r.Name, got)
		}
	}
}

// An open face leaves no panel, so its neighbours must run out to the full
// extent. Otherwise an open-topped drawer measures one panel thickness
// shallower than it is, and every drawing downstream inherits the error.
func TestOpenFacesLetTheirNeighboursRunFull(t *testing.T) {
	s := loadReal(t)
	floorZ := s.Interior.FloorTopZ.Value
	checked := 0
	for _, mod := range s.Modules {
		if !mod.IsCarcass() || !mod.FaceOpen("top") {
			continue
		}
		checked++
		top := floorZ + mod.ZFromFloor[1]
		reach := 0.0
		for _, pl := range carcassPanels(mod, floorZ) {
			reach = math.Max(reach, pl.max.Z)
			if pl.suffix == "lid" {
				t.Errorf("%s is open-topped but still has a lid panel", mod.Name)
			}
		}
		if math.Abs(reach-top) > 1e-6 {
			t.Errorf("%s: panels reach %g but the module is %g tall — short by %g",
				mod.Name, reach-floorZ, mod.ZFromFloor[1], top-reach)
		}
	}
	if checked == 0 {
		t.Skip("no open-topped carcasses in the shipped spec")
	}
}

// A cylinder is inscribed in its box, so the box stays the honest envelope the
// clearance checker uses.
func TestCylindersAreInscribedInTheirBox(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	found := 0
	for _, mod := range s.Modules {
		if mod.Type != "cylinder" {
			continue
		}
		found++
		lo, hi := bounds(find(t, m, "module_"+mod.Name))
		floorZ := s.Interior.FloorTopZ.Value
		if lo.X < mod.X[0]-1 || hi.X > mod.X[1]+1 ||
			lo.Y < mod.Y[0]-1 || hi.Y > mod.Y[1]+1 ||
			lo.Z < floorZ+mod.ZFromFloor[0]-1 || hi.Z > floorZ+mod.ZFromFloor[1]+1 {
			t.Errorf("%s escapes its own box", mod.Name)
		}
		a, b := mod.CrossSpans()
		if math.Abs(a-b) > 1 {
			t.Errorf("%s has a %g by %g cross section; a cylinder needs it square", mod.Name, a, b)
		}
	}
	if found == 0 {
		t.Skip("no cylinders in the shipped spec")
	}
}

// A door has to open. Swinging it by the motion the viewer is handed, about the
// pivot the model resolved, must take it clear of the thing it closes —
// otherwise the hinge is on the wrong edge or the angle has the wrong sign, and
// the animation will cheerfully drive it through its own carcass.
func TestHingedDoorsSwingClearOfWhatTheyClose(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	byName := map[string]spec.Module{}
	for _, mod := range s.Modules {
		byName[mod.Name] = mod
	}
	found := 0
	for _, mod := range s.Modules {
		if mod.Motion == nil || mod.Motion.Kind != "hinge" || mod.Motion.Axis != "z" {
			continue
		}
		found++
		part := find(t, m, "module_"+mod.Name)
		if part.Pivot == nil {
			t.Fatalf("%s has no pivot", mod.Name)
		}
		rad := mod.Motion.Amount * math.Pi / 180
		c, sn := math.Cos(rad), math.Sin(rad)
		reach := 0.0
		for _, x := range mod.X {
			for _, y := range mod.Y {
				dx, dy := x-part.Pivot[0], y-part.Pivot[1]
				reach = math.Max(reach, part.Pivot[1]+dx*sn+dy*c)
			}
		}
		host := byName[mod.Parent]
		if host.Name == "" {
			host = byName[mod.MovesWith]
		}
		if reach <= host.Y[1]+1 {
			t.Errorf("%s swings to Y=%.0f, still inside %s which ends at %.0f — "+
				"it opens into its own cupboard", mod.Name, reach, host.Name, host.Y[1])
		}
	}
	if found == 0 {
		t.Skip("no vertical hinges in the shipped spec")
	}
}

// The folded panel cantilevers forward over the footwell as a band at panel
// height. What is under it is air, and the checker has to say so — otherwise
// the best-shaped hole left in the van reads as solid seat.
func TestFootwellUnderTheFoldedCantileverIsUsable(t *testing.T) {
	s := loadReal(t)
	r2 := s.Seating.Row2
	if !r2.Folded {
		t.Skip("shipped spec no longer folds row 2")
	}
	if r2.FoldedFrontX() >= r2.XFront.Value {
		t.Skip("this seat's panel does not overhang its own cushion")
	}

	probe := func(z spec.Range) []Finding {
		c := *s
		c.Modules = []spec.Module{{
			Name: "probe", Type: "box",
			X:          spec.Range{r2.FoldedFrontX() + 20, r2.XFront.Value - 10},
			Y:          spec.Range{100, 400},
			ZFromFloor: z,
		}}
		var out []Finding
		for _, f := range Check(&c) {
			if f.Module == "probe" && f.Severity == Blocker {
				out = append(out, f)
			}
		}
		return out
	}
	// Under the panel: clear, even though it is well above the under-seat height.
	under := spec.Range{0, r2.CushionTopAboveFloor.Value - 10}
	if under[1] <= r2.UnderSeatClearHeight.Value {
		t.Fatal("test probe is not above the under-seat clearance, so it proves nothing")
	}
	if f := probe(under); len(f) > 0 {
		t.Errorf("the footwell under the cantilever reads as blocked: %+v", f)
	}
	// Through the panel itself: blocked.
	if f := probe(spec.Range{r2.CushionTopAboveFloor.Value + 10, r2.FoldedTopAboveFloor() - 10}); len(f) == 0 {
		t.Error("driving something through the folded panel should be a blocker")
	}
}
