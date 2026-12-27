package model

import (
	"fmt"
	"math"
	"sort"

	"vito/internal/spec"
)

// Support answers the question a 3D model never asks itself: what is holding
// this up?
//
// Nothing in a modelling program falls over. A cabinet floating 20 mm above the
// floor looks exactly like one standing on it, a shelf with no bearers looks
// like a shelf, and a drawer resting on air looks fine from every angle. In the
// van, one of those is a build and the other two are a bad afternoon.
//
// So: every part must either stand on something, hang off something, or be a
// fitting inside something. Anything else is reported.

// supportGap is how far under a part something can be and still be holding it
// up. Real work has shims and tolerances; 3 mm is a packer, 20 mm is a lie.
const supportGap = 3.0

// supportedFraction below this much of the footprint is not standing, it is
// balancing. A quarter is generous — it is enough to catch the parts resting on
// a single edge without complaining about a legitimate overhang.
const supportMinFraction = 0.25

// supportBearingEdge separates "spanning" from "floating". A panel sitting on a
// rail down one side is carried; a box touching nothing is not.
const supportBearingEdge = 0.05

// pad is a horizontal rectangle that something can rest on, with the height of
// its top surface.
type pad struct {
	x, y  spec.Range
	top   float64
	what  string
	owner string
	// hardware separates a part's ironmongery from its own timber. A carcass
	// does not hold ITSELF up — but a drawer is held up by exactly its own
	// runners, and refusing to count them reports every drawer in the van as
	// floating.
	hardware bool
}

func (p pad) overlapArea(x, y spec.Range) float64 {
	dx := math.Min(p.x[1], x[1]) - math.Max(p.x[0], x[0])
	dy := math.Min(p.y[1], y[1]) - math.Max(p.y[0], y[0])
	if dx <= 0 || dy <= 0 {
		return 0
	}
	return dx * dy
}

// supportPads collects every upward-facing surface in the van at rest: the
// floor, the seats, the wheel arches, and the top of every piece of every
// module including its ironmongery.
func supportPads(s *spec.Spec) []pad {
	floorZ := s.Interior.FloorTopZ.Value
	p := newPoser(s)
	rest := map[string]float64{}

	pads := []pad{{
		x:    spec.Range{s.Seating.Row2.XRear.Value - 2000, s.Interior.RearInnerX.Value},
		y:    spec.Range{-1000, 1000},
		top:  0,
		what: "the van floor",
	}}

	for _, m := range s.Modules {
		for _, pc := range p.pieces(m, rest) {
			min, max := pc.obb.Bounds()
			pads = append(pads, pad{
				x:        spec.Range{min.X, max.X},
				y:        spec.Range{min.Y, max.Y},
				top:      max.Z - floorZ,
				what:     of(m.Name, pc.what),
				owner:    m.Name,
				hardware: pc.what != "",
			})
		}
	}

	// A folded bench is a floor as far as anything standing on it is concerned,
	// and the infill panels do exactly that.
	for _, r := range s.Seating.Rows() {
		st := r.Seat
		if !st.Keep {
			continue
		}
		hw := st.HalfWidth()
		yr := spec.Range{-hw, hw}
		if !st.IsBench() && len(st.YCentres.Values) > 0 {
			yr = spec.Range{st.YCentres.Values[0] - hw, st.YCentres.Values[len(st.YCentres.Values)-1] + hw}
		}
		pads = append(pads, pad{
			x:    spec.Range{st.OccupiedFrontX(), st.OccupiedRearX()},
			y:    yr,
			top:  st.OccupiedTopAboveFloor(),
			what: r.Key,
		})
	}

	// The arch tops carry the side lockers in every van conversion ever built.
	arch := s.WheelArches
	if arch.Length.Value > 0 {
		hw := s.Interior.WidthBetweenArch.Value / 2
		for _, side := range []spec.Range{{-1000, -hw}, {hw, 1000}} {
			pads = append(pads, pad{
				x:    spec.Range{arch.CentreX.Value - arch.Length.Value/2, arch.CentreX.Value + arch.Length.Value/2},
				y:    side,
				top:  arch.HeightAboveFloor.Value,
				what: "the wheel arch",
			})
		}
	}
	return pads
}

// heldUpAnyway reports the reason a part needs nothing underneath it, or "".
// Not everything stands on the floor: a door hangs on its hinges, a bin hangs
// off side runners, a fitting is held by whatever it is fitted to.
func heldUpAnyway(m spec.Module) string {
	if m.Parent != "" {
		return "fitted inside " + m.Parent
	}
	if m.MovesWith != "" {
		return "carried by " + m.MovesWith
	}
	if m.Motion == nil {
		return ""
	}
	switch m.Motion.Kind {
	case "hinge":
		return "hung on its hinge"
	case "lift":
		return "lifted in and out by hand"
	case "slide":
		if m.Motion.SlideOf().Mount == "side" {
			return "hung on side-mounted runners"
		}
	}
	return ""
}

// checkSupport walks every module and asks what is under it.
func checkSupport(s *spec.Spec) []Finding {
	pads := supportPads(s)
	var out []Finding

	for _, m := range s.Modules {
		if why := heldUpAnyway(m); why != "" {
			continue
		}
		z0 := m.ZFromFloor[0]
		area := m.X.Len() * m.Y.Len()
		if area <= 0 {
			continue
		}

		covered, onItsOwnRunners := 0.0, false
		best, bestGap, bestWhat := 0.0, math.Inf(1), ""
		for _, p := range pads {
			if p.owner == m.Name && !p.hardware {
				continue // its own panels are not holding it up
			}
			a := p.overlapArea(m.X, m.Y)
			if a <= 0 {
				continue
			}
			gap := z0 - p.top
			if gap >= -0.5 && gap <= supportGap {
				covered += a
				if p.owner == m.Name && p.hardware {
					// A drawer rides on two narrow strips and that is the whole
					// load path — it is held completely, not fractionally.
					onItsOwnRunners = true
				}
				continue
			}
			// Not touching, but it is the nearest thing below — worth naming.
			if gap > supportGap && gap < bestGap && a > best/2 {
				best, bestGap, bestWhat = a, gap, p.what
			}
		}
		f := covered / area
		if onItsOwnRunners || f >= supportMinFraction {
			continue
		}
		// Nothing under it at all is a different fault from a panel bearing on
		// one edge. The first cannot be built; the second is a span, and a span
		// is an engineering decision you are allowed to make on purpose.
		sev, msg := Blocker, fmt.Sprintf("stands on nothing — only %.0f%% of its footprint has "+
			"anything under it. In the model it hangs there; in the van it falls.", f*100)
		switch {
		case f >= supportBearingEdge:
			sev = Warning
			msg = fmt.Sprintf("is carried on %.0f%% of its footprint — it is bearing on an edge "+
				"and spanning the rest. Fine if you meant it and sized the panel for it; check "+
				"the deflection before someone sleeps on it.", f*100)
		case bestWhat != "":
			msg = fmt.Sprintf("floats %.0fmm above %s, with %.0f%% of its footprint supported. "+
				"Either drop it onto what is under it, or draw the packers and bearers that "+
				"are really holding it up.", bestGap, bestWhat, f*100)
		}
		if bestWhat == "" {
			bestGap = 0 // nothing below to measure to
		}
		out = append(out, Finding{
			Severity: sev, Module: m.Name, Against: "gravity",
			Overlap: bestGap, Message: msg,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Module < out[j].Module })
	return out
}
