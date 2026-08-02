// Package geom provides the minimal triangle-mesh kernel used to build the van.
//
// Everything is millimetres in the spec coordinate system:
//
//	X rearward, Y right, Z up, origin at the front axle centreline on the ground.
package geom

import "math"

// Vec3 is a point or direction in millimetres.
type Vec3 struct {
	X, Y, Z float64
}

func (v Vec3) Add(o Vec3) Vec3      { return Vec3{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec3) Sub(o Vec3) Vec3      { return Vec3{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec3) Scale(f float64) Vec3 { return Vec3{v.X * f, v.Y * f, v.Z * f} }

func (v Vec3) Cross(o Vec3) Vec3 {
	return Vec3{
		v.Y*o.Z - v.Z*o.Y,
		v.Z*o.X - v.X*o.Z,
		v.X*o.Y - v.Y*o.X,
	}
}

func (v Vec3) Length() float64 { return math.Sqrt(v.X*v.X + v.Y*v.Y + v.Z*v.Z) }

func (v Vec3) Normalise() Vec3 {
	l := v.Length()
	if l == 0 {
		return Vec3{}
	}
	return v.Scale(1 / l)
}

// Tri indexes three vertices, wound counter-clockwise when seen from outside.
type Tri [3]int

// Mesh is an indexed triangle mesh.
type Mesh struct {
	Verts []Vec3
	Tris  []Tri
}

// AddVert appends a vertex and returns its index.
func (m *Mesh) AddVert(v Vec3) int {
	m.Verts = append(m.Verts, v)
	return len(m.Verts) - 1
}

// AddTri appends one triangle.
func (m *Mesh) AddTri(a, b, c int) {
	m.Tris = append(m.Tris, Tri{a, b, c})
}

// AddQuad appends a quad as two triangles. Vertices must be given in order
// around the face.
func (m *Mesh) AddQuad(a, b, c, d int) {
	m.AddTri(a, b, c)
	m.AddTri(a, c, d)
}

// Merge appends another mesh, offsetting its indices.
func (m *Mesh) Merge(o Mesh) {
	base := len(m.Verts)
	m.Verts = append(m.Verts, o.Verts...)
	for _, t := range o.Tris {
		m.Tris = append(m.Tris, Tri{t[0] + base, t[1] + base, t[2] + base})
	}
}

// Normal returns the unit normal of triangle i, falling back to +Z for
// degenerate triangles so exporters never emit a NaN or zero normal.
func (m *Mesh) Normal(i int) Vec3 {
	t := m.Tris[i]
	a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
	n := b.Sub(a).Cross(c.Sub(a))
	if n.Length() < 1e-12 {
		return Vec3{0, 0, 1}
	}
	return n.Normalise()
}

// DropDegenerate removes zero-area triangles. Lofting through sections where a
// feature vanishes — a wheel arch running out, a profile pinching to the
// centreline — legitimately produces them, and they serve no purpose downstream
// beyond confusing CAD importers.
func (m *Mesh) DropDegenerate() {
	if len(m.Tris) == 0 {
		return
	}
	kept := m.Tris[:0]
	for _, t := range m.Tris {
		if t[0] == t[1] || t[1] == t[2] || t[0] == t[2] {
			continue
		}
		a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		if b.Sub(a).Cross(c.Sub(a)).Length() < 1e-9 {
			continue
		}
		kept = append(kept, t)
	}
	m.Tris = kept
}

// Box is an axis-aligned box from min to max corner.
func Box(min, max Vec3) Mesh {
	var m Mesh
	// Vertex order: bottom face 0-3 (CCW seen from above), top face 4-7.
	m.AddVert(Vec3{min.X, min.Y, min.Z}) // 0
	m.AddVert(Vec3{max.X, min.Y, min.Z}) // 1
	m.AddVert(Vec3{max.X, max.Y, min.Z}) // 2
	m.AddVert(Vec3{min.X, max.Y, min.Z}) // 3
	m.AddVert(Vec3{min.X, min.Y, max.Z}) // 4
	m.AddVert(Vec3{max.X, min.Y, max.Z}) // 5
	m.AddVert(Vec3{max.X, max.Y, max.Z}) // 6
	m.AddVert(Vec3{min.X, max.Y, max.Z}) // 7

	m.AddQuad(0, 3, 2, 1) // bottom, normal -Z
	m.AddQuad(4, 5, 6, 7) // top,    normal +Z
	m.AddQuad(0, 1, 5, 4) // front,  normal -Y
	m.AddQuad(2, 3, 7, 6) // back,   normal +Y
	m.AddQuad(1, 2, 6, 5) // right,  normal +X
	m.AddQuad(3, 0, 4, 7) // left,   normal -X
	return m
}

// BoxFrame returns the twelve edges of an axis-aligned box as line segments.
// Used for the translucent exterior envelope, where a wireframe is more honest
// than a solid surface we do not have real data for.
func BoxFrame(min, max Vec3) [][2]Vec3 {
	c := [8]Vec3{
		{min.X, min.Y, min.Z}, {max.X, min.Y, min.Z},
		{max.X, max.Y, min.Z}, {min.X, max.Y, min.Z},
		{min.X, min.Y, max.Z}, {max.X, min.Y, max.Z},
		{max.X, max.Y, max.Z}, {min.X, max.Y, max.Z},
	}
	idx := [12][2]int{
		{0, 1}, {1, 2}, {2, 3}, {3, 0},
		{4, 5}, {5, 6}, {6, 7}, {7, 4},
		{0, 4}, {1, 5}, {2, 6}, {3, 7},
	}
	out := make([][2]Vec3, 0, 12)
	for _, e := range idx {
		out = append(out, [2]Vec3{c[e[0]], c[e[1]]})
	}
	return out
}

// Axis identifies a sweep direction.
type Axis int

const (
	AxisX Axis = iota
	AxisY
	AxisZ
)

// uv returns the two in-plane components of v for a sweep along the axis,
// in right-handed order (X -> Y,Z; Y -> Z,X; Z -> X,Y).
func (a Axis) uv(v Vec3) (float64, float64) {
	switch a {
	case AxisY:
		return v.Z, v.X
	case AxisZ:
		return v.X, v.Y
	default:
		return v.Y, v.Z
	}
}

// at returns the component of v along the axis.
func (a Axis) at(v Vec3) float64 {
	switch a {
	case AxisY:
		return v.Y
	case AxisZ:
		return v.Z
	default:
		return v.X
	}
}

// with returns v with its axis component replaced.
func (a Axis) with(v Vec3, t float64) Vec3 {
	switch a {
	case AxisY:
		v.Y = t
	case AxisZ:
		v.Z = t
	default:
		v.X = t
	}
	return v
}

// signedArea2D is the shoelace area of a closed loop projected onto the plane
// perpendicular to the axis. Positive means counter-clockwise in that plane.
func signedArea2D(loop []Vec3, a Axis) float64 {
	s := 0.0
	for i := range loop {
		j := (i + 1) % len(loop)
		u0, v0 := a.uv(loop[i])
		u1, v1 := a.uv(loop[j])
		s += u0*v1 - u1*v0
	}
	return s / 2
}

// orient returns the loop wound counter-clockwise in the plane perpendicular to
// the axis, which is the winding that produces outward normals when swept in
// the positive axis direction.
//
// Callers used to have to get this right by hand. They no longer do — every
// sweep and loft normalises its input, so an inside-out solid is not a mistake
// that can be made from outside this package.
func orient(loop []Vec3, a Axis) []Vec3 {
	if signedArea2D(loop, a) >= 0 {
		return loop
	}
	out := make([]Vec3, len(loop))
	for i, p := range loop {
		out[len(loop)-1-i] = p
	}
	return out
}

// Profile is a 2D cross-section in the YZ plane, to be swept along X.
type Profile []struct{ Y, Z float64 }

// Sweep extrudes a closed planar loop along one axis from a to b, capping both
// ends. The loop's own component along that axis is ignored. Winding is
// corrected automatically, so the result always has outward-facing normals
// regardless of how the loop was given or whether b < a.
func Sweep(loop []Vec3, axis Axis, a, b float64) Mesh {
	var m Mesh
	n := len(loop)
	if n < 3 {
		return m
	}
	if b < a {
		a, b = b, a
	}
	loop = orient(loop, axis)

	front := make([]int, n)
	back := make([]int, n)
	for i, p := range loop {
		front[i] = m.AddVert(axis.with(p, a))
	}
	for i, p := range loop {
		back[i] = m.AddVert(axis.with(p, b))
	}

	// Side walls: front[i] -> front[j] -> back[j] -> back[i] puts the normal
	// on the outside of the loop.
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		m.AddQuad(front[i], front[j], back[j], back[i])
	}

	// Caps, as a triangle fan from the first vertex. Valid for the convex-ish
	// sections used here; none of them doubles back on itself.
	for i := 1; i < n-1; i++ {
		m.AddTri(front[0], front[i+1], front[i]) // low cap
		m.AddTri(back[0], back[i], back[i+1])    // high cap
	}
	return m
}

// SweepX extrudes a closed YZ loop along X. See Sweep.
func SweepX(profile []Vec3, x0, x1 float64) Mesh { return Sweep(profile, AxisX, x0, x1) }

// SweepY extrudes a closed XZ loop along Y. See Sweep.
func SweepY(profile []Vec3, y0, y1 float64) Mesh { return Sweep(profile, AxisY, y0, y1) }

// Station is one cross-section of a lofted solid: a closed loop at a position
// along the loft axis.
type Station struct {
	X    float64
	Loop []Vec3
}

// LoftX builds a solid through a series of YZ cross-sections along X.
//
// This is what makes the van's longitudinal taper real geometry rather than an
// assumption: the body narrows towards the rear doors, and a single swept
// section cannot express that. Every station must have the same number of
// points, and point i must mean the same landmark at every station — the loft
// connects them index to index.
func LoftX(stations []Station) Mesh {
	var m Mesh
	if len(stations) < 2 {
		return m
	}
	n := len(stations[0].Loop)
	if n < 3 {
		return m
	}
	for _, s := range stations {
		if len(s.Loop) != n {
			return m // caller validates; refuse to build a garbled solid
		}
	}

	rings := make([][]int, len(stations))
	for si, s := range stations {
		loop := orient(s.Loop, AxisX)
		ring := make([]int, n)
		for i, p := range loop {
			ring[i] = m.AddVert(Vec3{s.X, p.Y, p.Z})
		}
		rings[si] = ring
	}

	for si := 0; si+1 < len(rings); si++ {
		a, b := rings[si], rings[si+1]
		for i := 0; i < n; i++ {
			j := (i + 1) % n
			m.AddQuad(a[i], a[j], b[j], b[i])
		}
	}

	first, last := rings[0], rings[len(rings)-1]
	for i := 1; i < n-1; i++ {
		m.AddTri(first[0], first[i+1], first[i])
		m.AddTri(last[0], last[i], last[i+1])
	}
	return m
}

// Cylinder builds a capped cylinder of the given radius and length, centred on
// the axis at the given centre point and running along the named axis.
func Cylinder(centre Vec3, radius, length float64, axis Axis, segments int) Mesh {
	if segments < 3 {
		segments = 3
	}
	loop := make([]Vec3, segments)
	for i := 0; i < segments; i++ {
		th := 2 * math.Pi * float64(i) / float64(segments)
		var p Vec3
		switch axis {
		case AxisY:
			p = Vec3{centre.X + radius*math.Sin(th), 0, centre.Z + radius*math.Cos(th)}
		case AxisZ:
			p = Vec3{centre.X + radius*math.Cos(th), centre.Y + radius*math.Sin(th), 0}
		default:
			p = Vec3{0, centre.Y + radius*math.Cos(th), centre.Z + radius*math.Sin(th)}
		}
		loop[i] = p
	}
	c := axis.at(centre)
	return Sweep(loop, axis, c-length/2, c+length/2)
}

// MirrorHalfProfile takes a half cross-section running from the centreline out
// to the widest point and up to the roof centreline, and returns the full
// closed loop by mirroring it about Y=0.
//
// Input runs centreline-floor -> right side -> centreline-roof. The mirrored
// return trip supplies the left side, giving a single closed loop.
func MirrorHalfProfile(half []Vec3) []Vec3 {
	if len(half) < 2 {
		return nil
	}
	full := make([]Vec3, 0, len(half)*2)
	full = append(full, half...)
	// Walk back down the left side, skipping both centreline endpoints so they
	// are not duplicated in the loop.
	for i := len(half) - 2; i >= 1; i-- {
		p := half[i]
		full = append(full, Vec3{p.X, -p.Y, p.Z})
	}
	return full
}

// BBox returns the axis-aligned bounds of a mesh.
func BBox(m Mesh) (min, max Vec3) {
	if len(m.Verts) == 0 {
		return
	}
	min, max = m.Verts[0], m.Verts[0]
	for _, v := range m.Verts[1:] {
		min.X, max.X = math.Min(min.X, v.X), math.Max(max.X, v.X)
		min.Y, max.Y = math.Min(min.Y, v.Y), math.Max(max.Y, v.Y)
		min.Z, max.Z = math.Min(min.Z, v.Z), math.Max(max.Z, v.Z)
	}
	return
}
