package model

import (
	"fmt"
	"math"
	"sort"

	"vito/internal/geom"
	"vito/internal/spec"
)

// Interference is the check a drawing cannot do: put every part where it
// actually is — at rest, in travel mode, and at every point of every motion —
// and ask whether any two of them are in the same place at the same time.
//
// The static clearance checks answer "does this module fit in the van". This
// answers "does the build fit itself", which is a different question and the
// one that bites at the point of cutting timber.

// sweepSteps is how finely a motion is sampled. A hinge sweeps an arc: a panel
// can be clear at both ends of its travel and still hit something at 40
// degrees, and only sampling the path finds that.
const sweepSteps = 12

// clashTol is the overlap below which two parts are touching rather than
// clashing. Parts are MEANT to touch — a drawer sits on its runner, a mattress
// lies on the deck — and a checker that reports contact as a fault is a
// checker nobody reads.
const clashTol = 1.0

// state is one pose of the whole build: the motion parameter of every part that
// is not at rest, and a name for what the user was doing at the time.
type state struct {
	label string
	t     map[string]float64
	// endpoint marks a pose the build actually rests in — closed, deployed,
	// travel. A clash there cannot be worked around; a clash only part-way
	// through a motion is an order-of-operations problem, which is a different
	// severity because moving something else first can solve it.
	endpoint bool
}

// poser resolves module poses. Built once, because the parent/moves_with chain
// is walked for every part in every state.
type poser struct {
	byName map[string]spec.Module
	floorZ float64
}

func newPoser(s *spec.Spec) *poser {
	p := &poser{byName: map[string]spec.Module{}, floorZ: s.Interior.FloorTopZ.Value}
	for _, m := range s.Modules {
		p.byName[m.Name] = m
	}
	return p
}

// host is what carries this module: its parent if it is a fitting, otherwise
// whatever it moves with. Nothing carries anything else.
func host(m spec.Module) string {
	if m.Parent != "" {
		return m.Parent
	}
	return m.MovesWith
}

// offset accumulates the translations acting on a module: its own slide, plus
// every slide of everything carrying it. This mirrors the viewer exactly —
// translation composes along the chain, rotation does not — so what the checker
// tests is what you watch on screen.
func (p *poser) offset(m spec.Module, t map[string]float64) geom.Vec3 {
	return p.offsetFrom(m, t, true)
}

// offsetFrom optionally drops the module's own movement, which is what a
// runner's cabinet member needs: it goes out of the van with the galley that
// carries it, but it does not go anywhere when the drawer it holds is pulled.
// That is the difference you watch for — the box leaves, the rail stays.
func (p *poser) offsetFrom(m spec.Module, t map[string]float64, includeSelf bool) geom.Vec3 {
	var v geom.Vec3
	cur := m
	for guard := 0; guard < 8; guard++ {
		if mo := cur.Motion; mo != nil && (mo.Kind == "slide" || mo.Kind == "lift") &&
			(includeSelf || cur.Name != m.Name) {
			d := mo.Amount * t[cur.Name]
			switch mo.Axis {
			case "x":
				v.X += d
			case "y":
				v.Y += d
			case "z":
				v.Z += d
			}
		}
		next, ok := p.byName[host(cur)]
		if !ok {
			return v
		}
		cur = next
	}
	return v
}

// solid returns the module's outer envelope where it actually is in this state.
func (p *poser) solid(m spec.Module, t map[string]float64) geom.OBB {
	return p.place(m, t, geom.NewOBB(
		geom.Vec3{X: m.X[0], Y: m.Y[0], Z: p.floorZ + m.ZFromFloor[0]},
		geom.Vec3{X: m.X[1], Y: m.Y[1], Z: p.floorZ + m.ZFromFloor[1]},
	))
}

// piece is one solid lump of a module, with a name for the part of it this is.
// "The drawer fouls the locker" and "the drawer's left runner fouls the locker"
// are the same clash and different jobs.
type piece struct {
	obb  geom.OBB
	what string
}

// pieces returns everything the module is actually made of, posed for this
// state: its box or its panels, plus the ironmongery that comes with it.
//
// A carcass is its panels: the whole point of drawing a cupboard as panels is
// that the inside is a hole, and a hole is where things go. Testing the outer
// block instead would report every jerrycan against the cupboard holding it,
// which is not a clash, it is storage.
func (p *poser) pieces(m spec.Module, t map[string]float64) []piece {
	var out []piece
	if m.IsCarcass() {
		for _, pl := range carcassPanels(m, p.floorZ) {
			out = append(out, piece{p.place(m, t, geom.NewOBB(pl.min, pl.max)), ""})
		}
	} else {
		out = append(out, piece{p.solid(m, t), ""})
	}
	hw := runnersFor(m, p.floorZ)
	if h := handleFor(m, p.floorZ); h != nil {
		hw = append(hw, *h)
	}
	for _, r := range hw {
		b := geom.NewOBB(r.min, r.max)
		if r.moving {
			b = b.Translate(p.offset(m, t))
		} else {
			b = b.Translate(p.offsetFrom(m, t, false))
		}
		out = append(out, piece{b, r.label})
	}
	return out
}

// place applies the module's pose — its own hinge, then every translation
// carrying it — to a box given in the module's rest coordinates.
func (p *poser) place(m spec.Module, t map[string]float64, b geom.OBB) geom.OBB {
	if mo := m.Motion; mo != nil && mo.Kind == "hinge" {
		if u := t[m.Name]; u != 0 {
			pv := mo.PivotOf(m, p.floorZ)
			b = b.RotateAbout(geom.Vec3{X: pv[0], Y: pv[1], Z: pv[2]},
				axisOf(mo.Axis), mo.Amount*u)
		}
	}
	return b.Translate(p.offset(m, t))
}

func axisOf(a string) geom.Axis {
	switch a {
	case "y":
		return geom.AxisY
	case "z":
		return geom.AxisZ
	default:
		return geom.AxisX
	}
}

// carries reports whether a is carried by b, directly or through the chain. A
// fitting inside its parent overlaps it by design and is checked by
// checkFitting instead; reporting it here would bury everything else.
func (p *poser) carries(a, b spec.Module) bool {
	cur := a
	for guard := 0; guard < 8; guard++ {
		h := host(cur)
		if h == "" {
			return false
		}
		if h == b.Name {
			return true
		}
		next, ok := p.byName[h]
		if !ok {
			return false
		}
		cur = next
	}
	return false
}

// states enumerates the poses worth testing: everything shut, travel mode, and
// each motion swept on its own with whatever it requires already moved. That
// last one is the honest model of how a van is actually used — you pull one
// thing out at a time, and the rest of the build is where you left it.
func (p *poser) states(s *spec.Spec) []state {
	out := []state{{label: "as built", t: map[string]float64{}, endpoint: true}}

	travel := map[string]float64{}
	for _, m := range s.Modules {
		if m.Motion != nil && m.Motion.Travel != nil {
			travel[m.Name] = *m.Motion.Travel
		}
	}
	if len(travel) > 0 {
		out = append(out, state{label: "travel mode", t: travel, endpoint: true})
	}

	for _, m := range s.Modules {
		if m.Motion == nil {
			continue
		}
		label := m.Motion.Label
		if label == "" {
			label = m.Name
		}
		base := map[string]float64{}
		p.applyRequires(m, base, 0)
		// A LIFT IS NOT A PATH. `slide` is pulled out and `hinge` is swung, and
		// both sweep through everything between the two ends — but `lift` is the
		// spec's word for a part that is taken out and put somewhere, and the
		// straight line between where it was and where it ends up is not a
		// journey anything makes. Sampling it reports the tap passing through
		// the worktop it is standing on.
		first := 1
		if m.Motion.Kind == "lift" {
			first = sweepSteps
		}
		for k := first; k <= sweepSteps; k++ {
			u := float64(k) / sweepSteps
			t := map[string]float64{}
			for k2, v := range base {
				t[k2] = v
			}
			t[m.Name] = u
			out = append(out, state{
				label:    fmt.Sprintf("%s, %.0f%% of the way", label, u*100),
				t:        t,
				endpoint: k == sweepSteps,
			})
		}
	}
	return out
}

// applyRequires moves everything this motion depends on into position first,
// following the chain: a hatch needs the mattress folded, and the mattress fold
// may itself need something moved.
func (p *poser) applyRequires(m spec.Module, t map[string]float64, depth int) {
	if m.Motion == nil || depth > 4 {
		return
	}
	for _, r := range m.Motion.Requires {
		if _, seen := t[r.Part]; seen {
			continue
		}
		t[r.Part] = r.At
		if next, ok := p.byName[r.Part]; ok {
			p.applyRequires(next, t, depth+1)
		}
	}
}

// room is the upright block of space a part's pieces take up between them.
type room struct{ min, max [3]float64 }

func roomOf(pieces []piece) room {
	r := room{}
	for a := range r.min {
		r.min[a], r.max[a] = math.Inf(1), math.Inf(-1)
	}
	for i := range pieces {
		lo, hi := pieces[i].obb.Bounds()
		for a, v := range [3][2]float64{{lo.X, hi.X}, {lo.Y, hi.Y}, {lo.Z, hi.Z}} {
			r.min[a], r.max[a] = math.Min(r.min[a], v[0]), math.Max(r.max[a], v[1])
		}
	}
	return r
}

func (r *room) apart(o *room) bool {
	for a := range r.min {
		if r.max[a] <= o.min[a] || o.max[a] <= r.min[a] {
			return true
		}
	}
	return false
}

// deepest is the worst overlap between any piece of one part and any piece of
// another, and which pieces those were. A pair of panelled units clash where
// their timber meets, not where their bounding blocks do.
func deepest(a, b []piece) (float64, string, string) {
	worst := 0.0
	var whatA, whatB string
	for _, x := range a {
		for _, y := range b {
			if d := geom.Penetration(x.obb, y.obb); d > worst {
				worst, whatA, whatB = d, x.what, y.what
			}
		}
	}
	return worst, whatA, whatB
}

// of names the offending piece for a message: "the drawer" or "its left runner".
func of(name, what string) string {
	if what == "" {
		return name
	}
	return name + "'s " + what
}

type clash struct {
	a, b         string
	whatA, whatB string
	depth        float64
	where        string
	endpoint     bool
}

// checkInterference drives every part through every state and reports the pairs
// that end up inside one another.
func checkInterference(s *spec.Spec) []Finding {
	p := newPoser(s)
	states := p.states(s)
	mods := s.Modules

	// Worst overlap per pair. A pair that fouls through half a drawer's travel
	// is one problem, not six.
	worst := map[string]*clash{}
	solids := make([][]piece, len(mods))
	rooms := make([]room, len(mods))

	for _, st := range states {
		for i, m := range mods {
			solids[i] = p.pieces(m, st.t)
			rooms[i] = roomOf(solids[i])
		}
		for i := 0; i < len(mods); i++ {
			for j := i + 1; j < len(mods); j++ {
				// Most parts are nowhere near each other, and that is quick to
				// see. This runs on every step of a drag.
				if rooms[i].apart(&rooms[j]) {
					continue
				}
				d, whatA, whatB := deepest(solids[i], solids[j])
				if d <= clashTol {
					continue
				}
				a, b := mods[i], mods[j]
				if p.carries(a, b) || p.carries(b, a) {
					continue
				}
				key := a.Name + "\x00" + b.Name
				c, ok := worst[key]
				// Prefer a resting clash over a deeper mid-motion one: it is the
				// more damning of the two, and it is the one you fix first.
				if !ok || (st.endpoint && !c.endpoint) ||
					(st.endpoint == c.endpoint && d > c.depth) {
					worst[key] = &clash{a.Name, b.Name, whatA, whatB, d, st.label, st.endpoint}
				}
			}
		}
	}

	out := make([]Finding, 0, len(worst))
	for _, c := range worst {
		sev := Warning
		msg := fmt.Sprintf("%s passes %.0fmm through %s part-way through the movement (%s). "+
			"Both ends of the travel are clear, so this is an order-of-operations problem: "+
			"either give the motion a `requires:` that moves %s first, or reroute it.",
			of(c.a, c.whatA), c.depth, of(c.b, c.whatB), c.where, c.b)
		if c.endpoint {
			sev = Blocker
			msg = fmt.Sprintf("%s occupies the same space as %s — %.0fmm of overlap (%s). "+
				"Two solid things cannot share a volume; move one, shrink one, or admit "+
				"that only one of them exists.", of(c.a, c.whatA), of(c.b, c.whatB), c.depth, c.where)
		}
		out = append(out, Finding{
			Severity: sev, Module: c.a, Against: c.b, Overlap: c.depth, Message: msg,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Severity != out[j].Severity {
			return out[i].Severity == Blocker
		}
		if out[i].Overlap != out[j].Overlap {
			return out[i].Overlap > out[j].Overlap
		}
		return out[i].Module < out[j].Module
	})
	return out
}

// checkSwept tests a moving module against the van along its whole travel, not
// just where it sits at rest. The body tapers towards the rear doors, so a unit
// that clears the wall where it is parked can still catch it on the way out —
// and until now nothing looked.
func checkSwept(s *spec.Spec) []Finding {
	p := newPoser(s)
	var out []Finding
	rearX := s.Interior.RearInnerX.Value

	for _, m := range s.Modules {
		if m.Motion == nil || m.Parent != "" {
			continue
		}
		worstY, atX, atZ, worstAt, worstWhat := 0.0, 0.0, 0.0, 0.0, ""
		archOver, archAt, archWhat := 0.0, 0.0, ""
		reach := 0.0

		for k := 0; k <= sweepSteps; k++ {
			u := float64(k) / sweepSteps
			for _, pc := range p.pieces(m, map[string]float64{m.Name: u}) {
				for _, pt := range samplePoints(pc.obb) {
					if pt.X > rearX {
						continue // out of the back of the van; the shell has nothing to say
					}
					limit := s.InteriorHalfWidth(pt.X, pt.Z)
					if limit <= 0 {
						continue // above the headlining or forward of the modelled sections
					}
					if over := math.Abs(pt.Y) - limit; over > worstY {
						worstY, atX, atZ, worstAt, worstWhat = over, pt.X, pt.Z, u, pc.what
					}
					// Only the ironmongery is tested against the arch here; the
					// module's own box has already been done properly, dome and
					// all, and repeating it would say everything twice.
					if pc.what == "" {
						continue
					}
					archTop := p.floorZ + s.WheelArches.HeightAt(pt.X)
					if math.Abs(pt.Y) > s.Interior.WidthBetweenArch.Value/2 &&
						pt.Z < archTop && archTop-pt.Z > archOver {
						archOver, archAt, archWhat = archTop-pt.Z, pt.X, pc.what
					}
				}
				if mx, _ := boundsMax(pc.obb); mx > reach {
					reach = mx
				}
			}
		}
		if worstY > 1 {
			out = append(out, Finding{
				Severity: Warning, Module: m.Name, Against: "interior shell (in motion)",
				Overlap: worstY,
				Message: fmt.Sprintf("%s catches the wall %.0fmm at %.0f%% of its travel, at "+
					"X=%.0f, Z=%.0f above the floor. The body narrows towards the rear doors — "+
					"a slide-out has to fit the section it passes through, not the one it sits in.",
					of(m.Name, worstWhat), worstY, worstAt*100, atX, atZ-p.floorZ),
			})
		}
		if archOver > 1 {
			out = append(out, Finding{
				Severity: Blocker, Module: m.Name, Against: "wheel arch",
				Overlap: archOver,
				Message: fmt.Sprintf("%s is %.0fmm inside the arch dome at X=%.0f. The hardware has "+
					"to fit where the box does — move the runners inboard, or hang it a different way.",
					of(m.Name, archWhat), archOver, archAt),
			})
		}
		if past := reach - rearX; past > 1 && m.Motion.Kind == "slide" &&
			m.Motion.Axis == "x" && m.Motion.Amount > 0 {
			out = append(out, Finding{
				Severity: Note, Module: m.Name, Against: "behind the van",
				Overlap: past,
				Message: fmt.Sprintf("reaches %.0fmm past the rear door line when fully out. That is "+
					"%.0fmm of clear ground you need behind the van before this opens, with the "+
					"tailgate up over it.", past, math.Ceil(past/10)*10),
			})
		}
	}
	return out
}

// checkFixtureComesOut asks the question a platform build has to answer before
// anything is glued: with the drawers pulled and the crate lifted out, does the
// thing that is left go back through the rear doors in one piece?
//
// It is not the same question as "did each part get in". Each part got in on
// its own; the carcass leaves as one.
func checkFixtureComesOut(s *spec.Spec) []Finding {
	size := FixtureEnvelope(s, s.Interior.FloorTopZ.Value)
	if size == ([3]float64{}) {
		return nil
	}
	rd := s.Apertures.RearDoors
	dims := []float64{size[0], size[1], size[2]}
	sort.Float64s(dims)

	// The two smallest faces are what has to pass the opening; the long
	// dimension goes through it lengthways.
	if dims[0] > rd.Height.Value || dims[1] > rd.Width.Value {
		return []Finding{{
			Severity: Blocker, Module: "the carcass", Against: "rear door aperture",
			Overlap: math.Max(dims[0]-rd.Height.Value, dims[1]-rd.Width.Value),
			Message: fmt.Sprintf("assembled it is %.0f x %.0f x %.0f, so the smallest way through "+
				"is %.0f x %.0f — and the rear opening is %.0f wide by %.0f high. It goes in as "+
				"sections or it does not go in.",
				size[0], size[1], size[2], dims[0], dims[1], rd.Width.Value, rd.Height.Value),
		}}
	}
	return []Finding{{
		Severity: Note, Module: "the carcass", Against: "rear door aperture",
		Message: fmt.Sprintf("comes out in one piece: %.0f long x %.0f wide x %.0f high through a "+
			"%.0f x %.0f opening, with %.0fmm to spare on the width. Drawers out first, then the "+
			"crate, then the whole platform slides out on its own base.",
			size[0], size[1], size[2], rd.Width.Value, rd.Height.Value, rd.Width.Value-dims[1]),
	}}
}

// samplePoints returns a grid over the box's surface, stepped at about 50 mm
// along each axis.
//
// Corners alone are not enough and it is worth knowing why: a wheel arch is a
// dome, so the tightest point of a 1350 mm runner passing over it is in the
// MIDDLE of the runner, where nothing has a corner. Sampled at the ends only,
// the model cheerfully reported clearance over the peak of the arch.
func samplePoints(b geom.OBB) []geom.Vec3 {
	const step = 50.0
	n := func(half float64) int {
		k := int(2*half/step) + 1
		if k < 2 {
			return 2
		}
		if k > 40 {
			return 40
		}
		return k
	}
	na, nb, nc := n(b.Half[0]), n(b.Half[1]), n(b.Half[2])
	frac := func(i, k int) float64 { return -1 + 2*float64(i)/float64(k-1) }

	var out []geom.Vec3
	for i := 0; i < na; i++ {
		for j := 0; j < nb; j++ {
			for k := 0; k < nc; k++ {
				// Surface only: an interior point tells you nothing a face
				// point has not already said.
				if i > 0 && i < na-1 && j > 0 && j < nb-1 && k > 0 && k < nc-1 {
					continue
				}
				out = append(out, b.Centre.
					Add(b.Axes[0].Scale(frac(i, na)*b.Half[0])).
					Add(b.Axes[1].Scale(frac(j, nb)*b.Half[1])).
					Add(b.Axes[2].Scale(frac(k, nc)*b.Half[2])))
			}
		}
	}
	return out
}

func boundsMax(b geom.OBB) (x float64, z float64) {
	_, max := b.Bounds()
	return max.X, max.Z
}
