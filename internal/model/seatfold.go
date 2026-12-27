package model

import (
	"fmt"
	"math"

	"vito/internal/geom"
	"vito/internal/spec"
)

// Can the seats come back up?
//
// Every clearance check in this model has been run against the seats as they
// are MODELLED — row 2 folded flat, because that is the bed. But the promise
// the whole conversion rests on is that the van goes back to stock, and going
// back to stock means the bench standing up again through the arc it swings
// through. Nothing checked that arc. A build can clear a folded bench by
// hundreds of millimetres and still be unable to let it rise, because a raked
// backrest leans BACKWARDS as it goes up: the top of row 2's backrest ends up
// 192 mm further aft than its own hinge.
//
// This drives the backrest through the whole fold and reports what it hits.

// foldSteps samples the arc. A backrest sweeps about 108 degrees; the tightest
// point is rarely at either end of that.
const foldSteps = 18

// backrestAt returns the backrest panel as an oriented box at a given angle
// from vertical, positive leaning rearward. The panel hinges on the rear edge
// of the cushion, which is where a fold-flat bench actually hinges.
func backrestAt(st *spec.Seat, floorZ, deg float64) geom.OBB {
	hingeX := st.CushionRearX()
	hingeZ := floorZ + st.CushionTopAboveFloor.Value
	length := st.BackrestPanelLength()
	thick := st.FoldedTopAboveFloor() - st.CushionTopAboveFloor.Value
	if thick <= 0 {
		thick = 100
	}
	hw := st.HalfWidth()
	yr := [2]float64{-hw, hw}
	if !st.IsBench() && len(st.YCentres.Values) > 0 {
		yr = [2]float64{st.YCentres.Values[0] - hw, st.YCentres.Values[len(st.YCentres.Values)-1] + hw}
	}

	// Standing straight up on the hinge, thickness going aft.
	b := geom.NewOBB(
		geom.Vec3{X: hingeX, Y: yr[0], Z: hingeZ},
		geom.Vec3{X: hingeX + thick, Y: yr[1], Z: hingeZ + length},
	)
	return b.RotateAbout(geom.Vec3{X: hingeX, Y: 0, Z: hingeZ}, geom.AxisY, deg)
}

// cushionBox is the seat base, which does not move when the backrest folds.
func cushionBox(st *spec.Seat, floorZ float64) geom.OBB {
	hw := st.HalfWidth()
	yr := [2]float64{-hw, hw}
	if !st.IsBench() && len(st.YCentres.Values) > 0 {
		yr = [2]float64{st.YCentres.Values[0] - hw, st.YCentres.Values[len(st.YCentres.Values)-1] + hw}
	}
	return geom.NewOBB(
		geom.Vec3{X: st.XFront.Value, Y: yr[0], Z: floorZ + st.UnderSeatClearHeight.Value},
		geom.Vec3{X: st.CushionRearX(), Y: yr[1], Z: floorZ + st.CushionTopAboveFloor.Value},
	)
}

// checkSeatFold swings every folded seat back up and reports what stops it.
func checkSeatFold(s *spec.Spec) []Finding {
	p := newPoser(s)
	floorZ := s.Interior.FloorTopZ.Value
	rest := map[string]float64{}
	var out []Finding

	for _, r := range s.Seating.Rows() {
		st := r.Seat
		if !st.Keep || !st.Folded {
			continue // already upright, or not in the van
		}
		upright := st.BackrestRakeDeg.Value
		folded := upright - st.FoldAngleDeg()

		for _, m := range s.Modules {
			// The bed IS the folded bench; the parts that lie on it obviously
			// have to come off first, and they say so with `travel`.
			if m.Motion != nil && m.Motion.Travel != nil {
				continue
			}
			pieces := p.pieces(m, rest)
			worst, atDeg, atStep := 0.0, 0.0, 0
			for k := 0; k <= foldSteps; k++ {
				u := float64(k) / foldSteps
				deg := folded + (upright-folded)*u
				seat := []piece{{backrestAt(st, floorZ, deg), "backrest"}}
				if k == foldSteps {
					seat = append(seat, piece{cushionBox(st, floorZ), "cushion"})
				}
				if d, _, _ := deepest(pieces, seat); d > worst {
					worst, atDeg, atStep = d, deg, k
				}
			}
			if worst <= clashTol {
				continue
			}
			sev := Warning
			where := fmt.Sprintf("%.0f degrees through the swing", math.Abs(atDeg-folded))
			if atStep == foldSteps {
				sev = Blocker
				where = "with the seat fully upright"
			}
			out = append(out, Finding{
				Severity: sev, Module: m.Name, Against: r.Key + " coming back up",
				Overlap: worst,
				Message: fmt.Sprintf("stops %s standing up again — %.0fmm of overlap %s. "+
					"The backrest rakes AFT as it rises, so the top of it lands %.0fmm behind "+
					"its own hinge; clearing the folded bench says nothing about clearing the "+
					"raised one. If this build cannot let the seats up, it is not reversible.",
					r.Key, worst, where,
					st.BackrestPanelLength()*math.Sin(st.BackrestRakeDeg.Value*math.Pi/180)),
			})
		}

		// Nothing in this model has headrests, and headrests are the usual
		// reason a bench will not go flat or will not clear what is behind it.
		out = append(out, Finding{
			Severity: Note, Against: r.Key + " headrests",
			Message: fmt.Sprintf("the fold is modelled WITHOUT headrests. Raised, they add roughly "+
				"200mm above the backrest top at %.0fmm and sit aft of it, which is exactly where "+
				"the clearance is tightest. Measure yours, and plan on dropping or removing them "+
				"before the bench goes either way.",
				st.CushionTopAboveFloor.Value+st.BackrestPanelLength()*math.Cos(st.BackrestRakeDeg.Value*math.Pi/180)),
		})
	}
	return out
}
