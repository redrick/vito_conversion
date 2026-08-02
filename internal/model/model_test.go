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

// The seat must be a cushion and a leaning backrest, and the backrest's
// rearmost point must be exactly the measured x_rear.
func TestRowTwoBackrestRearmostPointIsTheMeasurement(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	br := find(t, m, "seat_row2_backrest")
	_, hi := bounds(br)
	if math.Abs(hi.X-s.Seating.Row2.XRear.Value) > 1e-6 {
		t.Errorf("backrest reaches X=%g, but the measured seatback position is %g",
			hi.X, s.Seating.Row2.XRear.Value)
	}
}

func TestBackrestActuallyLeans(t *testing.T) {
	s := loadReal(t)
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
