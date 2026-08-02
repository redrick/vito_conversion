package geom

import (
	"math"
	"testing"
)

// signedVolume of a closed triangle mesh. Positive means the triangles are
// wound counter-clockwise seen from outside, i.e. normals point out. Getting
// this wrong makes a model that looks fine in the viewer and imports
// inside-out into CAD.
func signedVolume(m Mesh) float64 {
	v := 0.0
	for _, t := range m.Tris {
		a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		v += a.Cross(b).X*c.X + a.Cross(b).Y*c.Y + a.Cross(b).Z*c.Z
	}
	return v / 6
}

// isClosed reports whether every edge is shared by exactly two triangles.
func isClosed(m Mesh) bool {
	type edge struct{ a, b int }
	count := map[edge]int{}
	for _, t := range m.Tris {
		for i := 0; i < 3; i++ {
			x, y := t[i], t[(i+1)%3]
			if x > y {
				x, y = y, x
			}
			count[edge{x, y}]++
		}
	}
	for _, n := range count {
		if n != 2 {
			return false
		}
	}
	return true
}

func TestBoxIsClosedAndOutwardFacing(t *testing.T) {
	m := Box(Vec3{0, 0, 0}, Vec3{100, 200, 300})
	if !isClosed(m) {
		t.Fatal("box mesh is not closed")
	}
	want := 100.0 * 200 * 300
	if got := signedVolume(m); math.Abs(got-want) > 1e-6 {
		t.Errorf("box volume = %g, want %g (negative means inverted normals)", got, want)
	}
}

func TestBoxNormalsPointAway(t *testing.T) {
	min, max := Vec3{-10, -20, -30}, Vec3{10, 20, 30}
	m := Box(min, max)
	centre := min.Add(max).Scale(0.5)
	for i := range m.Tris {
		n := m.Normal(i)
		tri := m.Tris[i]
		face := m.Verts[tri[0]].Add(m.Verts[tri[1]]).Add(m.Verts[tri[2]]).Scale(1.0 / 3)
		out := face.Sub(centre).Normalise()
		if dot := n.X*out.X + n.Y*out.Y + n.Z*out.Z; dot < 0.5 {
			t.Errorf("triangle %d normal %v faces inward (dot=%.3f)", i, n, dot)
		}
	}
}

func TestMirrorHalfProfileClosesTheLoop(t *testing.T) {
	half := []Vec3{
		{Y: 0, Z: 0},
		{Y: 100, Z: 0},
		{Y: 120, Z: 50},
		{Y: 80, Z: 100},
		{Y: 0, Z: 100},
	}
	full := MirrorHalfProfile(half)

	if len(full) != 8 {
		t.Fatalf("got %d points, want 8 (5 half + 3 mirrored, centreline not duplicated)", len(full))
	}
	// Centreline points must appear exactly once each.
	onAxis := 0
	for _, p := range full {
		if p.Y == 0 {
			onAxis++
		}
	}
	if onAxis != 2 {
		t.Errorf("got %d points on the centreline, want exactly 2", onAxis)
	}
	// The mirrored half must be the negation of the original.
	for i, p := range full[5:] {
		want := half[3-i]
		if p.Y != -want.Y || p.Z != want.Z {
			t.Errorf("mirrored point %d = %v, want {%g %g}", i, p, -want.Y, want.Z)
		}
	}
}

func TestSweepXProducesClosedOutwardSolid(t *testing.T) {
	// A simple symmetric section: 200 wide, 100 tall.
	half := []Vec3{
		{Y: 0, Z: 0},
		{Y: 100, Z: 0},
		{Y: 100, Z: 100},
		{Y: 0, Z: 100},
	}
	m := SweepX(MirrorHalfProfile(half), 0, 500)

	if !isClosed(m) {
		t.Fatal("swept mesh is not closed — caps or walls are missing")
	}
	want := 200.0 * 100 * 500
	got := signedVolume(m)
	if math.Abs(got-want)/want > 1e-9 {
		t.Errorf("swept volume = %g, want %g", got, want)
	}
}

func TestSweepXHandlesTaperedSection(t *testing.T) {
	// Trapezoid: 200 wide at the base, 100 at the top, 100 tall.
	// Area = (200+100)/2 * 100 = 15000.
	half := []Vec3{
		{Y: 0, Z: 0},
		{Y: 100, Z: 0},
		{Y: 50, Z: 100},
		{Y: 0, Z: 100},
	}
	m := SweepX(MirrorHalfProfile(half), 0, 1000)
	if !isClosed(m) {
		t.Fatal("tapered sweep is not closed")
	}
	want := 15000.0 * 1000
	if got := signedVolume(m); math.Abs(got-want)/want > 1e-9 {
		t.Errorf("tapered volume = %g, want %g", got, want)
	}
}

func TestBBox(t *testing.T) {
	m := Box(Vec3{-5, -10, 0}, Vec3{15, 10, 40})
	min, max := BBox(m)
	if min != (Vec3{-5, -10, 0}) || max != (Vec3{15, 10, 40}) {
		t.Errorf("BBox = %v..%v, want {-5 -10 0}..{15 10 40}", min, max)
	}
}

func TestBoxFrameHasTwelveEdges(t *testing.T) {
	if got := len(BoxFrame(Vec3{0, 0, 0}, Vec3{1, 1, 1})); got != 12 {
		t.Errorf("BoxFrame returned %d edges, want 12", got)
	}
}

// Winding is now corrected inside the package, so a caller cannot produce an
// inside-out solid by passing the loop the wrong way round.
func TestSweepCorrectsReversedWinding(t *testing.T) {
	half := []Vec3{{Y: 0, Z: 0}, {Y: 100, Z: 0}, {Y: 100, Z: 100}, {Y: 0, Z: 100}}
	loop := MirrorHalfProfile(half)

	reversed := make([]Vec3, len(loop))
	for i, p := range loop {
		reversed[len(loop)-1-i] = p
	}

	a := signedVolume(Sweep(loop, AxisX, 0, 500))
	b := signedVolume(Sweep(reversed, AxisX, 0, 500))
	want := 200.0 * 100 * 500
	for name, got := range map[string]float64{"forward": a, "reversed": b} {
		if math.Abs(got-want)/want > 1e-9 {
			t.Errorf("%s winding gave volume %g, want %g", name, got, want)
		}
	}
}

func TestSweepHandlesReversedBounds(t *testing.T) {
	half := []Vec3{{Y: 0, Z: 0}, {Y: 50, Z: 0}, {Y: 50, Z: 80}, {Y: 0, Z: 80}}
	loop := MirrorHalfProfile(half)
	want := 100.0 * 80 * 300
	if got := signedVolume(Sweep(loop, AxisX, 300, 0)); math.Abs(got-want)/want > 1e-9 {
		t.Errorf("sweeping from high to low gave %g, want %g", got, want)
	}
}

func TestSweepYProducesOutwardSolid(t *testing.T) {
	// A closed XZ loop: 400 long, 200 tall, swept 150 in Y.
	loop := []Vec3{{X: 0, Z: 0}, {X: 400, Z: 0}, {X: 400, Z: 200}, {X: 0, Z: 200}}
	m := SweepY(loop, 0, 150)
	if !isClosed(m) {
		t.Fatal("Y sweep is not closed")
	}
	want := 400.0 * 200 * 150
	if got := signedVolume(m); math.Abs(got-want)/want > 1e-9 {
		t.Errorf("Y sweep volume = %g, want %g", got, want)
	}
}

func TestSweepZProducesOutwardSolid(t *testing.T) {
	loop := []Vec3{{X: 0, Y: 0}, {X: 300, Y: 0}, {X: 300, Y: 100}, {X: 0, Y: 100}}
	m := Sweep(loop, AxisZ, 0, 90)
	if !isClosed(m) {
		t.Fatal("Z sweep is not closed")
	}
	want := 300.0 * 100 * 90
	if got := signedVolume(m); math.Abs(got-want)/want > 1e-9 {
		t.Errorf("Z sweep volume = %g, want %g", got, want)
	}
}

// A loft through identical sections must equal a plain extrusion.
func TestLoftMatchesSweepForConstantSections(t *testing.T) {
	half := []Vec3{{Y: 0, Z: 0}, {Y: 100, Z: 0}, {Y: 100, Z: 100}, {Y: 0, Z: 100}}
	loop := MirrorHalfProfile(half)

	swept := signedVolume(SweepX(loop, 0, 600))
	lofted := signedVolume(LoftX([]Station{
		{X: 0, Loop: loop}, {X: 300, Loop: loop}, {X: 600, Loop: loop},
	}))
	if math.Abs(swept-lofted)/swept > 1e-9 {
		t.Errorf("loft %g != sweep %g for constant sections", lofted, swept)
	}
}

func TestLoftIsClosedAndOutwardFacing(t *testing.T) {
	mk := func(hw, h float64) []Vec3 {
		return MirrorHalfProfile([]Vec3{{Y: 0, Z: 0}, {Y: hw, Z: 0}, {Y: hw, Z: h}, {Y: 0, Z: h}})
	}
	m := LoftX([]Station{
		{X: 0, Loop: mk(100, 100)},
		{X: 500, Loop: mk(120, 140)},
		{X: 900, Loop: mk(80, 110)},
	})
	if !isClosed(m) {
		t.Fatal("tapered loft is not closed")
	}
	if got := signedVolume(m); got <= 0 {
		t.Errorf("loft volume = %g; negative means the normals are inverted", got)
	}
}

// A truncated pyramid has a known volume: h/3 * (A1 + A2 + sqrt(A1*A2)).
func TestLoftVolumeMatchesTheFrustumFormula(t *testing.T) {
	mk := func(hw, h float64) []Vec3 {
		return MirrorHalfProfile([]Vec3{{Y: 0, Z: 0}, {Y: hw, Z: 0}, {Y: hw, Z: h}, {Y: 0, Z: h}})
	}
	// Rectangles 200x100 and 100x50, 600 apart. Linear interpolation of the
	// corners makes this an exact frustum.
	a1, a2 := 200.0*100, 100.0*50
	length := 600.0
	want := length / 3 * (a1 + a2 + math.Sqrt(a1*a2))

	got := signedVolume(LoftX([]Station{
		{X: 0, Loop: mk(100, 100)},
		{X: length, Loop: mk(50, 50)},
	}))
	if math.Abs(got-want)/want > 1e-6 {
		t.Errorf("frustum volume = %g, want %g", got, want)
	}
}

func TestLoftRefusesRaggedStations(t *testing.T) {
	a := MirrorHalfProfile([]Vec3{{Y: 0, Z: 0}, {Y: 10, Z: 0}, {Y: 10, Z: 10}, {Y: 0, Z: 10}})
	b := MirrorHalfProfile([]Vec3{{Y: 0, Z: 0}, {Y: 10, Z: 0}, {Y: 0, Z: 10}})
	if m := LoftX([]Station{{X: 0, Loop: a}, {X: 100, Loop: b}}); len(m.Tris) != 0 {
		t.Error("lofting mismatched stations should produce nothing, not garbled geometry")
	}
}

func TestCylinderVolumeAndExtent(t *testing.T) {
	const r, l, seg = 300.0, 200.0, 64
	m := Cylinder(Vec3{X: 1000, Y: 500, Z: r}, r, l, AxisY, seg)
	if !isClosed(m) {
		t.Fatal("cylinder is not closed")
	}
	// A regular n-gon prism, so compare against the polygon area, not pi r^2.
	want := 0.5 * float64(seg) * math.Sin(2*math.Pi/seg) * r * r * l
	if got := signedVolume(m); math.Abs(got-want)/want > 1e-9 {
		t.Errorf("cylinder volume = %g, want %g", got, want)
	}
	min, max := BBox(m)
	if math.Abs((max.Y-min.Y)-l) > 1e-9 {
		t.Errorf("cylinder is %g long along its axis, want %g", max.Y-min.Y, l)
	}
	if math.Abs(min.Z) > 1e-9 {
		t.Errorf("cylinder placed at z=r should touch the ground, got min z = %g", min.Z)
	}
}

func TestDropDegenerateRemovesZeroAreaTriangles(t *testing.T) {
	var m Mesh
	a := m.AddVert(Vec3{0, 0, 0})
	b := m.AddVert(Vec3{10, 0, 0})
	c := m.AddVert(Vec3{0, 10, 0})
	d := m.AddVert(Vec3{20, 0, 0})
	m.AddTri(a, b, c) // real
	m.AddTri(a, b, b) // repeated index
	m.AddTri(a, b, d) // collinear
	m.DropDegenerate()
	if len(m.Tris) != 1 {
		t.Errorf("kept %d triangles, want 1", len(m.Tris))
	}
}

func TestNormalOfDegenerateTriangleIsFinite(t *testing.T) {
	var m Mesh
	a := m.AddVert(Vec3{0, 0, 0})
	b := m.AddVert(Vec3{10, 0, 0})
	m.AddTri(a, b, b)
	n := m.Normal(0)
	if math.IsNaN(n.X) || math.IsNaN(n.Y) || math.IsNaN(n.Z) || n.Length() == 0 {
		t.Errorf("degenerate triangle produced normal %v", n)
	}
}
