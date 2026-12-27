package model

import (
	"fmt"

	"vito/internal/geom"
	"vito/internal/spec"
)

// checkSwivel turns each front seat round and reports what it hits. It is a
// warning and not a blocker: the van still drives, the seat just does not turn.
func checkSwivel(s *spec.Spec) []Finding {
	st := &s.Seating.Row1
	if !st.Keep || st.Swivel == nil {
		return nil
	}
	floorZ := s.Interior.FloorTopZ.Value
	p := newPoser(s)
	// Parked with the build as it travels: nothing has to be opened first.
	t := map[string]float64{}
	for _, m := range s.Modules {
		if m.Motion != nil && m.Motion.Travel != nil {
			t[m.Name] = *m.Motion.Travel
		}
	}
	var out []Finding
	for i, yc := range st.YCentres.Values {
		name := "driver's seat"
		if i > 0 {
			name = "passenger's seat"
		}
		pivot, mo := turnMotion(*st, floorZ, yc, "")
		y := spec.Range{yc - st.HalfWidth(), yc + st.HalfWidth()}
		at := geom.Vec3{X: pivot[0], Y: pivot[1], Z: pivot[2]}
		for _, m := range s.Modules {
			if m.Parent != "" {
				continue
			}
			worst, deg := 0.0, 0.0
			for k := 0; k <= sweepSteps; k++ {
				d := mo.Amount * float64(k) / sweepSteps
				seat := seatPieces(st, floorZ, y, false, 0)
				for j := range seat {
					seat[j].obb = seat[j].obb.RotateAbout(at, geom.AxisZ, d)
				}
				if over, _, _ := deepest(seat, p.pieces(m, t)); over > worst {
					worst, deg = over, d
				}
			}
			if worst > clashTol {
				if deg < 0 {
					deg = -deg
				}
				when := fmt.Sprintf("when the %s has turned %.0f degrees", name, deg)
				if deg < 1 {
					when = fmt.Sprintf("of the %s before it even starts to turn", name)
				}
				out = append(out, Finding{
					Severity: Warning, Module: m.Name, Against: name + " turning round", Overlap: worst,
					Message: fmt.Sprintf("is %.0fmm in the way %s.", worst, when),
				})
			}
		}
	}
	return out
}
