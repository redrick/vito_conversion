package model

import (
	"fmt"
	"math"
	"sort"

	"vito/internal/geom"
	"vito/internal/spec"
)

// Can the dog walk it?
//
// Headroom along a line says nothing about shoulders. This drives a solid the
// width and height of the dog along the whole route, with everything the route
// says has to move already moved, and reports whatever it touches: furniture,
// seats, and the side of the van anywhere but through the open door.
//
// The solid is as long as it is wide, not as long as the dog. A dog bends in the
// middle and follows its own nose round a corner; a 700 mm rigid box does not,
// and testing one would call every turn in the van impossible.

const routeStep = 25.0

// seatPieces is one seat, posed: backrest folded or upright, then the whole
// thing tipped forward about its front feet.
func seatPieces(st *spec.Seat, floorZ float64, y spec.Range, folded bool, tipDeg float64) []piece {
	c := geom.NewOBB(
		geom.Vec3{X: st.XFront.Value, Y: y[0], Z: floorZ + st.UnderSeatClearHeight.Value},
		geom.Vec3{X: st.CushionRearX(), Y: y[1], Z: floorZ + st.CushionTopAboveFloor.Value})
	hinge := geom.Vec3{X: st.CushionRearX(), Z: floorZ + st.CushionTopAboveFloor.Value}
	thick := st.FoldedTopAboveFloor() - st.CushionTopAboveFloor.Value
	b := geom.NewOBB(
		geom.Vec3{X: hinge.X, Y: y[0], Z: hinge.Z},
		geom.Vec3{X: hinge.X + thick, Y: y[1], Z: hinge.Z + st.BackrestPanelLength()})
	deg := st.BackrestRakeDeg.Value
	if folded {
		deg = -90
	}
	b = b.RotateAbout(hinge, geom.AxisY, deg)
	if tipDeg != 0 {
		feet := geom.Vec3{X: st.XFront.Value, Z: floorZ}
		c = c.RotateAbout(feet, geom.AxisY, -tipDeg)
		b = b.RotateAbout(feet, geom.AxisY, -tipDeg)
	}
	return []piece{{c, "cushion"}, {b, "backrest"}}
}

type obstacle struct {
	name   string
	pieces []piece
}

// routeState is every module's position once the route's requirements are met.
func routeState(p *poser, it spec.RouteItem) map[string]float64 {
	t := map[string]float64{}
	for _, r := range it.Requires {
		t[r.Part] = r.At
		if m, ok := p.byName[r.Part]; ok {
			p.applyRequires(m, t, 0)
		}
	}
	return t
}

func frontSeats(s *spec.Spec) []obstacle {
	st := &s.Seating.Row1
	var out []obstacle
	if !st.Keep {
		return out
	}
	for _, yc := range st.YCentres.Values {
		y := spec.Range{yc - st.HalfWidth(), yc + st.HalfWidth()}
		out = append(out, obstacle{"row 1", seatPieces(st, s.Interior.FloorTopZ.Value, y, false, 0)})
	}
	return out
}

// routeObstacles is everything solid that is still in the way.
func routeObstacles(s *spec.Spec, it spec.RouteItem) []obstacle {
	p := newPoser(s)
	t := routeState(p, it)
	out := frontSeats(s)
	for _, m := range s.Modules {
		if m.Name == it.From {
			continue
		}
		out = append(out, obstacle{m.Name, p.pieces(m, t)})
	}
	st := &s.Seating.Row2
	if !st.Keep {
		return out
	}
	floorZ, hw := s.Interior.FloorTopZ.Value, st.HalfWidth()
	left := spec.Range{-hw, hw}
	if st.Split != nil {
		left[1] = st.Split.Y
		if !it.SeatRemoved {
			right := spec.Range{st.Split.Y, hw}
			out = append(out, obstacle{"the right seat", seatPieces(st, floorZ, right,
				t[spec.RightBackrest] < 0.5, st.Split.TipDeg*t[spec.RightSeat])})
		}
	}
	// Whoever sits on the rest of the bench stays sitting, or the bed is made
	// up. The way out has to work both ways.
	return append(out,
		obstacle{"the rest of row 2", seatPieces(st, floorZ, left, true, 0)},
		obstacle{"the rest of row 2", seatPieces(st, floorZ, left, false, 0)})
}

type routeHit struct {
	against string
	depth   float64
	x, y    float64
}

// walkRoute returns what the body touches on the way, worst first.
func walkRoute(s *spec.Spec, it spec.RouteItem) []routeHit {
	b := s.Routes.Body
	floorZ := s.Interior.FloorTopZ.Value
	obs := routeObstacles(s, it)
	worst := map[string]routeHit{}
	hit := func(name string, d, x, y float64) {
		if d > clashTol && d > worst[name].depth {
			worst[name] = routeHit{name, d, x, y}
		}
	}
	sd := s.Apertures.SlidingDoor
	for i := 0; i+1 < len(it.Waypoints); i++ {
		p, q := it.Waypoints[i], it.Waypoints[i+1]
		dx, dy, dz := q.X-p.X, q.Y-p.Y, q.ZFromFloor-p.ZFromFloor
		yaw := math.Atan2(dy, dx) * 180 / math.Pi
		n := int(math.Max(1, math.Ceil(math.Sqrt(dx*dx+dy*dy+dz*dz)/routeStep)))
		for k := 0; k <= n; k++ {
			f := float64(k) / float64(n)
			x, y, z := p.X+dx*f, p.Y+dy*f, floorZ+p.ZFromFloor+dz*f
			h := b.Width / 2
			body := geom.NewOBB(
				geom.Vec3{X: x - h, Y: y - h, Z: z},
				geom.Vec3{X: x + h, Y: y + h, Z: z + b.Height},
			).RotateAbout(geom.Vec3{X: x, Y: y, Z: z}, geom.AxisZ, yaw)
			for _, o := range obs {
				d, _, _ := deepest([]piece{{body, ""}}, o.pieces)
				hit(o.name, d, x, y)
			}
			lo, hi := body.Bounds()
			if lo.X >= s.Interior.RearInnerX.Value {
				continue
			}
			wall := s.InteriorHalfWidth(x, math.Max(z, floorZ)+b.Height/2)
			if over := math.Max(hi.Y, -lo.Y) - wall; over > 0 {
				throughDoor := lo.X >= sd.FrontEdgeX.Value-1 && hi.X <= sd.RearEdgeX()+1 &&
					((sd.Side == "right" && hi.Y > 0) || (sd.Side == "left" && lo.Y < 0))
				if !throughDoor {
					hit("the side of the van", over, x, y)
				}
			}
		}
	}
	out := make([]routeHit, 0, len(worst))
	for _, h := range worst {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].depth != out[j].depth {
			return out[i].depth > out[j].depth
		}
		return out[i].against < out[j].against
	})
	return out
}

// checkRoutes reports every route the body cannot walk, and a seat that cannot
// tip far enough to open one.
func checkRoutes(s *spec.Spec) []Finding {
	var out []Finding
	b := s.Routes.Body
	tips := false
	for _, it := range s.Routes.Items {
		// No crate, no dog: a layout without the thing the route starts in has
		// no route to check.
		if _, ok := s.ModuleByName(it.From); it.From != "" && !ok {
			continue
		}
		for _, r := range it.Requires {
			tips = tips || (r.Part == spec.RightSeat && r.At > 0)
		}
		hits := walkRoute(s, it)
		for _, h := range hits {
			out = append(out, Finding{
				Severity: Blocker, Module: it.Label, Against: h.against, Overlap: h.depth,
				Message: fmt.Sprintf("the %s cannot get past %s: %.0fmm too tight at X=%.0f, Y=%.0f, "+
					"with everything the route moves already moved.", b.Name, h.against, h.depth, h.x, h.y),
			})
		}
		if gap, at := tightestGate(it, b); at != "" && gap < 0 {
			out = append(out, Finding{
				Severity: Blocker, Module: it.Label, Against: at, Overlap: -gap,
				Message: fmt.Sprintf("the %s is %.0fmm too big for the %s.", b.Name, -gap, at),
			})
		} else if len(hits) == 0 {
			out = append(out, Finding{
				Severity: Note, Module: it.Label, Against: at, Overlap: gap,
				Message: fmt.Sprintf("the %s (%.0f wide, %.0f tall) walks the whole way out. "+
					"The tightest opening is the %s, with %.0fmm to spare.", b.Name, b.Width, b.Height, at, gap),
			})
		}
	}
	if tips {
		out = append(out, checkSeatTip(s)...)
	}
	return out
}

// checkSeatTip swings the right seat forward and reports what stops it.
func checkSeatTip(s *spec.Spec) []Finding {
	st := &s.Seating.Row2
	if !st.Keep || st.Split == nil {
		return nil
	}
	p := newPoser(s)
	t := map[string]float64{}
	_, mo := tipMotion(s, 0)
	for _, r := range mo.Requires {
		for _, m := range s.Modules {
			if "module_"+m.Name == r.Part {
				t[m.Name] = r.At
				p.applyRequires(m, t, 0)
			}
		}
	}
	obs := frontSeats(s)
	for _, m := range s.Modules {
		obs = append(obs, obstacle{m.Name, p.pieces(m, t)})
	}
	y := spec.Range{st.Split.Y, st.HalfWidth()}
	var out []Finding
	for _, o := range obs {
		worst, at := 0.0, 0.0
		for k := 0; k <= sweepSteps; k++ {
			deg := st.Split.TipDeg * float64(k) / sweepSteps
			if d, _, _ := deepest(seatPieces(st, s.Interior.FloorTopZ.Value, y, true, deg), o.pieces); d > worst {
				worst, at = d, deg
			}
		}
		if worst > clashTol {
			out = append(out, Finding{
				Severity: Blocker, Module: o.name, Against: "the right seat tipping forward", Overlap: worst,
				Message: fmt.Sprintf("is %.0fmm in the way when the right seat has tipped %.0f degrees. "+
					"That seat is the dog's way out of the side door.", worst, at),
			})
		}
	}
	return out
}
