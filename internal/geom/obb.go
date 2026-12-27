package geom

import "math"

// Dot is the scalar product.
func (v Vec3) Dot(o Vec3) float64 { return v.X*o.X + v.Y*o.Y + v.Z*o.Z }

// OBB is an oriented box: a centre, three unit axes and a half extent along
// each. Every module in the build starts as an axis-aligned box, but a hinged
// one does not stay that way, and a hinged panel tested as its axis-aligned
// bounds is tested as something half again its own size. That over-report is
// the difference between a clash report you act on and one you learn to ignore.
type OBB struct {
	Centre Vec3
	Axes   [3]Vec3
	Half   [3]float64
}

// NewOBB builds an axis-aligned box from its min and max corners.
func NewOBB(min, max Vec3) OBB {
	return OBB{
		Centre: min.Add(max).Scale(0.5),
		Axes:   [3]Vec3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}},
		Half: [3]float64{
			math.Abs(max.X-min.X) / 2,
			math.Abs(max.Y-min.Y) / 2,
			math.Abs(max.Z-min.Z) / 2,
		},
	}
}

// Translate moves the box.
func (b OBB) Translate(v Vec3) OBB {
	b.Centre = b.Centre.Add(v)
	return b
}

// Rotate turns a direction about an axis through the origin, right-handed and
// in degrees — the same convention the viewer's three.js scene uses, so what
// the checker tests is what you watch move.
func Rotate(v Vec3, axis Axis, deg float64) Vec3 {
	r := deg * math.Pi / 180
	c, s := math.Cos(r), math.Sin(r)
	switch axis {
	case AxisX:
		return Vec3{v.X, v.Y*c - v.Z*s, v.Y*s + v.Z*c}
	case AxisY:
		return Vec3{v.X*c + v.Z*s, v.Y, -v.X*s + v.Z*c}
	default:
		return Vec3{v.X*c - v.Y*s, v.X*s + v.Y*c, v.Z}
	}
}

// RotateAbout turns a point about an axis through the given pivot.
func RotateAbout(v, pivot Vec3, axis Axis, deg float64) Vec3 {
	return pivot.Add(Rotate(v.Sub(pivot), axis, deg))
}

// RotateAbout turns the whole box about a pivot, keeping it a box.
func (b OBB) RotateAbout(pivot Vec3, axis Axis, deg float64) OBB {
	b.Centre = RotateAbout(b.Centre, pivot, axis, deg)
	for i := range b.Axes {
		b.Axes[i] = Rotate(b.Axes[i], axis, deg)
	}
	return b
}

// Corners returns the eight corners in world space.
func (b OBB) Corners() [8]Vec3 {
	var out [8]Vec3
	n := 0
	for _, sx := range []float64{-1, 1} {
		for _, sy := range []float64{-1, 1} {
			for _, sz := range []float64{-1, 1} {
				out[n] = b.Centre.
					Add(b.Axes[0].Scale(sx * b.Half[0])).
					Add(b.Axes[1].Scale(sy * b.Half[1])).
					Add(b.Axes[2].Scale(sz * b.Half[2]))
				n++
			}
		}
	}
	return out
}

// Bounds returns the axis-aligned bounds of the oriented box.
func (b OBB) Bounds() (min, max Vec3) {
	c := b.Corners()
	min, max = c[0], c[0]
	for _, p := range c[1:] {
		min.X, max.X = math.Min(min.X, p.X), math.Max(max.X, p.X)
		min.Y, max.Y = math.Min(min.Y, p.Y), math.Max(max.Y, p.Y)
		min.Z, max.Z = math.Min(min.Z, p.Z), math.Max(max.Z, p.Z)
	}
	return
}

// radius is the box's extent along a unit direction, measured from its centre.
func (b OBB) radius(l Vec3) float64 {
	return math.Abs(b.Axes[0].Dot(l))*b.Half[0] +
		math.Abs(b.Axes[1].Dot(l))*b.Half[1] +
		math.Abs(b.Axes[2].Dot(l))*b.Half[2]
}

// Penetration returns how far two boxes overlap, in millimetres, measured along
// the direction that separates them soonest — the distance you would have to
// move one of them to get them apart. Zero means they are apart, or exactly
// touching: a drawer resting on a rail is not a clash, and a checker that says
// it is will be switched off within a day.
//
// Separating Axis Theorem over the fifteen candidate axes: three faces each,
// and the nine edge-edge cross products.
func Penetration(a, b OBB) float64 {
	t := b.Centre.Sub(a.Centre)
	best := math.Inf(1)

	test := func(l Vec3) bool {
		n := l.Length()
		if n < 1e-6 {
			return true // parallel edges; the face axes already cover this
		}
		l = l.Scale(1 / n)
		over := a.radius(l) + b.radius(l) - math.Abs(t.Dot(l))
		if over <= 0 {
			return false
		}
		if over < best {
			best = over
		}
		return true
	}

	for i := 0; i < 3; i++ {
		if !test(a.Axes[i]) || !test(b.Axes[i]) {
			return 0
		}
	}
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			if !test(a.Axes[i].Cross(b.Axes[j])) {
				return 0
			}
		}
	}
	if math.IsInf(best, 1) {
		return 0
	}
	return best
}
