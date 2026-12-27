package model

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"vito/internal/spec"
)

// Severity ranks a clearance finding.
type Severity string

const (
	// Blocker means the module physically cannot exist as specified.
	Blocker Severity = "blocker"
	// Warning means it fits but costs you something — a door, a window, access.
	Warning Severity = "warning"
	// Note is an observation worth knowing before you cut.
	Note Severity = "note"
)

// Finding is one clearance result.
type Finding struct {
	Severity Severity `json:"severity"`
	Module   string   `json:"module,omitempty"`
	Against  string   `json:"against"`
	Message  string   `json:"message"`
	Overlap  float64  `json:"overlap_mm,omitempty"`
}

// Check validates every module against the vehicle, and the spec against
// itself. Ordered blockers first.
//
// This is the difference between a picture and a plan: the model can now say
// "that drawer fouls the arch by 40mm at its rear corner", which is the whole
// reason to have built the arch as a dome.
func Check(s *spec.Spec) []Finding {
	var out []Finding
	out = append(out, checkSpecConsistency(s)...)
	for _, m := range s.Modules {
		// A fitting claims to be inside its parent, so that is all it is checked
		// for. Something that only MOVES WITH a module makes no such claim, and
		// gets the full check against the van like anything else.
		if m.Parent != "" {
			out = append(out, checkFitting(s, m)...)
			continue
		}
		out = append(out, checkModule(s, m)...)
	}
	out = append(out, checkInterference(s)...)
	out = append(out, checkSwept(s)...)
	out = append(out, checkFixtureComesOut(s)...)
	out = append(out, checkSupport(s)...)
	out = append(out, checkSeatFold(s)...)
	out = append(out, checkRoutes(s)...)
	out = append(out, checkChildLegs(s)...)
	out = append(out, checkSwivel(s)...)
	out = append(out, checkWeight(s)...)
	out = append(out, checkSoloStrip(s)...)
	rank := map[Severity]int{Blocker: 0, Warning: 1, Note: 2}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Severity] < rank[out[j].Severity] })
	return out
}

// checkChildLegs reports anything standing on the floor in front of a place with
// child seat anchors. That is where the child's legs go, and where the support
// leg of many ISOFIX seats has to reach the floor.
func checkChildLegs(s *spec.Spec) []Finding {
	st := &s.Seating.Row2
	if !st.Keep || st.Isofix == nil {
		return nil
	}
	legs := spec.Range{s.Seating.Row1.XRear.Value, st.XFront.Value}
	var out []Finding
	for _, m := range s.Modules {
		if m.Parent != "" || !m.X.Overlaps(legs, 1) || m.ZFromFloor[0] >= st.CushionTopAboveFloor.Value {
			continue
		}
		for _, place := range st.Isofix.Places {
			y := st.PlaceY(place)
			if !m.Y.Overlaps(y, 1) {
				continue
			}
			over := math.Min(m.Y[1], y[1]) - math.Max(m.Y[0], y[0])
			out = append(out, Finding{
				Severity: Warning, Module: m.Name, Against: "child in the " + place + " seat", Overlap: over,
				Message: fmt.Sprintf("takes %.0fmm of the floor in front of the %s seat of row 2. "+
					"A child sits there: their legs need the room, and so does the support leg "+
					"of the child seat if it has one.", over, place),
			})
		}
	}
	return out
}

// checkSpecConsistency catches relationships that are known to hold on the real
// van but are stored as separate numbers that can drift apart.
func checkSpecConsistency(s *spec.Spec) []Finding {
	var out []Finding

	// The owner observed that row 2's seatback lines up with the rear edge of
	// the sliding door. If someone corrects the door position without moving
	// row 2, that measured relationship is silently lost.
	want := s.Apertures.SlidingDoor.RearEdgeX()
	got := s.Seating.Row2.XRear.Value
	if d := math.Abs(want - got); d > 5 {
		out = append(out, Finding{
			Severity: Warning,
			Against:  "sliding door / row 2",
			Overlap:  d,
			Message: fmt.Sprintf("row2.x_rear is %.0f but the sliding door's rear edge is %.0f (%.0fmm apart). "+
				"These were measured level on the actual van — update row2.x_rear to %.0f, "+
				"or drop the note in the spec if the observation has changed.", got, want, d, want),
		})
	}

	gap := s.Seating.Row2.XFront.Value - s.Seating.Row1.XRear.Value
	if gap < 450 {
		out = append(out, Finding{
			Severity: Note,
			Against:  "row 1 / row 2",
			Overlap:  gap,
			Message: fmt.Sprintf("only %.0fmm between the back of row 1 and the front of the row 2 cushion. "+
				"Tight even for a 3-row Tourer — one of the two row positions is probably out. "+
				"Measure before trusting row 1's position.", gap),
		})
	}

	arch := s.WheelArches
	if d := math.Abs(arch.CentreX.Value - s.Exterior.Wheelbase.Value); d > 50 {
		out = append(out, Finding{
			Severity: Note,
			Against:  "wheel arches",
			Overlap:  d,
			Message:  fmt.Sprintf("arch centre is %.0fmm from the rear axle; expected them to coincide.", d),
		})
	}
	return out
}

// checkFitting checks a divider or shelf against the box it lives in and
// nothing else. Its parent has already been checked against the van, so
// re-checking every compartment would bury the real findings in noise — but a
// fitting that escapes its parent is a genuine error, and only this can catch it.
func checkFitting(s *spec.Spec, m spec.Module) []Finding {
	var parent spec.Module
	for _, p := range s.Modules {
		if p.Name == m.Parent {
			parent = p
		}
	}
	escape := func(a, b spec.Range) float64 { return math.Max(b[0]-a[0], a[1]-b[1]) }
	var out []Finding
	for _, d := range []struct {
		axis string
		a, b spec.Range
	}{{"X", m.X, parent.X}, {"Y", m.Y, parent.Y}, {"Z", m.ZFromFloor, parent.ZFromFloor}} {
		if over := escape(d.a, d.b); over > 1 {
			out = append(out, Finding{
				Severity: Blocker, Module: m.Name, Against: m.Parent, Overlap: over,
				Message: fmt.Sprintf("sticks %.0fmm outside %s on %s. A fitting has to fit "+
					"inside the thing it is fitted to.", over, m.Parent, d.axis),
			})
		}
	}
	return out
}

func checkModule(s *spec.Spec, m spec.Module) []Finding {
	var out []Finding
	floorZ := s.Interior.FloorTopZ.Value
	z0 := floorZ + m.ZFromFloor[0]
	z1 := floorZ + m.ZFromFloor[1]

	add := func(sev Severity, against, msg string, overlap float64) {
		out = append(out, Finding{Severity: sev, Module: m.Name, Against: against, Message: msg, Overlap: overlap})
	}

	// --- interior shell ------------------------------------------------------
	// Sample the module's footprint against the lofted shell. A constant-section
	// model would miss the rear taper entirely; this is where it bites.
	worst, worstX, worstZ := 0.0, 0.0, 0.0
	for i := 0; i <= 24; i++ {
		x := m.X[0] + m.X.Len()*float64(i)/24
		for j := 0; j <= 12; j++ {
			z := z0 + (z1-z0)*float64(j)/12
			limit := s.InteriorHalfWidth(x, z)
			reach := math.Max(math.Abs(m.Y[0]), math.Abs(m.Y[1]))
			if over := reach - limit; over > worst {
				worst, worstX, worstZ = over, x, z
			}
		}
	}
	if worst > 1 {
		add(Blocker, "interior shell",
			fmt.Sprintf("sticks %.0fmm through the wall at X=%.0f, Z=%.0f above the floor. "+
				"The body tapers towards the rear — check the widest point of the module against "+
				"the section at its rearmost X, not at the middle.", worst, worstX, worstZ-floorZ),
			worst)
	}

	if z1 > s.RoofZAt(m.X.Mid()) {
		over := z1 - s.RoofZAt(m.X.Mid())
		add(Blocker, "headlining", fmt.Sprintf("stands %.0fmm above the headlining.", over), over)
	}

	// --- wheel arches --------------------------------------------------------
	// Sample the dome rather than testing a bounding box: the point of modelling
	// the arch properly is that a low unit can overlap the arch's footprint
	// without touching it.
	hwClear := s.Interior.WidthBetweenArch.Value / 2
	reachesOverArch := math.Max(math.Abs(m.Y[0]), math.Abs(m.Y[1])) > hwClear
	if reachesOverArch {
		worstArch, atX := 0.0, 0.0
		for i := 0; i <= 48; i++ {
			x := m.X[0] + m.X.Len()*float64(i)/48
			archTop := floorZ + s.WheelArches.HeightAt(x)
			if archTop <= floorZ {
				continue
			}
			if over := math.Min(z1, archTop) - z0; over > worstArch {
				worstArch, atX = over, x
			}
		}
		if worstArch > 1 {
			add(Blocker, "wheel arch",
				fmt.Sprintf("overlaps the arch dome by %.0fmm at X=%.0f. Either keep the full-width part "+
					"above %.0fmm from the floor, or pull it inside ±%.0fmm.",
					worstArch, atX, s.WheelArches.HeightAboveFloor.Value, hwClear),
				worstArch)
		}
	}

	// --- pillars -------------------------------------------------------------
	for _, p := range s.Pillars.Items {
		if !m.X.Overlaps(p.X, 1) {
			continue
		}
		if z0 > floorZ+s.Pillars.TopAboveFloor.Value {
			continue
		}
		limit := s.InteriorHalfWidth(p.X.Mid(), (z0+z1)/2) - s.Pillars.Intrusion.Value
		if reach := math.Max(math.Abs(m.Y[0]), math.Abs(m.Y[1])); reach > limit {
			add(Warning, p.Name+" pillar",
				fmt.Sprintf("reaches %.0fmm but the %s pillar leaves only %.0fmm there. "+
					"Either scribe around it or pack the cabinet back out to it.", reach, p.Name, limit),
				reach-limit)
		}
	}

	// --- apertures -----------------------------------------------------------
	sd := s.Apertures.SlidingDoor
	sdRange := spec.Range{sd.FrontEdgeX.Value, sd.RearEdgeX()}
	if m.X.Overlaps(sdRange, 1) {
		onDoorSide := (sd.Side == "right" && m.Y[1] > 200) || (sd.Side == "left" && m.Y[0] < -200)
		if onDoorSide && z0 < floorZ+sd.Height.Value {
			add(Warning, "sliding door",
				fmt.Sprintf("crosses the sliding door opening (X %.0f..%.0f) on the %s side. "+
					"This is how you lose the side door.", sdRange[0], sdRange[1], sd.Side),
				math.Min(m.X[1], sdRange[1])-math.Max(m.X[0], sdRange[0]))
		}
	}

	rd := s.Apertures.RearDoors
	if m.X[1] > s.Interior.RearInnerX.Value-1 {
		add(Warning, "rear doors",
			"reaches the rear door line — check the doors still close on it.", 0)
	}
	// Can it even get in?
	dims := []float64{m.X.Len(), m.Y.Len(), z1 - z0}
	sort.Float64s(dims)
	if dims[0] > rd.Height.Value || dims[1] > rd.Width.Value {
		add(Warning, "rear door aperture",
			fmt.Sprintf("its two smallest faces are %.0f x %.0fmm but the rear opening is %.0f x %.0fmm. "+
				"Build it in place or in sections.", dims[0], dims[1], rd.Width.Value, rd.Height.Value), 0)
	}

	// --- windows -------------------------------------------------------------
	for _, w := range s.Windows.Items {
		if !m.X.Overlaps(w.X, 1) {
			continue
		}
		zr := spec.Range{m.ZFromFloor[0], m.ZFromFloor[1]}
		if !zr.Overlaps(w.ZFromFloor, 1) {
			continue
		}
		onSide := (w.Side == "right" && m.Y[1] > 300) || (w.Side == "left" && m.Y[0] < -300)
		if onSide {
			add(Note, "window "+w.Name,
				fmt.Sprintf("blocks part of %s. Fine if deliberate — it is a Tourer, the glass is why.", w.Name), 0)
		}
	}

	// --- seats ---------------------------------------------------------------
	for _, r := range s.Seating.Rows() {
		st := r.Seat
		if !st.Keep {
			continue
		}
		if !m.X.Overlaps(spec.Range{st.OccupiedFrontX(), st.OccupiedRearX()}, 1) {
			continue
		}
		// Separate seats have a gap between them, and the gap is not a seat.
		hw := st.HalfWidth()
		centres := st.YCentres.Values
		if st.IsBench() {
			centres = []float64{0}
		}
		if !slices.ContainsFunc(centres, func(yc float64) bool {
			return m.Y.Overlaps(spec.Range{yc - hw, yc + hw}, 1)
		}) {
			continue
		}
		top := st.OccupiedTopAboveFloor()
		// Clear over the top. For a folded row that is the whole point of
		// folding it, and it is a dependency worth seeing stated.
		if m.ZFromFloor[0] >= top-1 {
			if st.Folded {
				add(Note, r.Key,
					fmt.Sprintf("rests on %s folded flat (top %.0fmm from the floor). Only fits with that "+
						"row down — check what it costs you in travel mode.", r.Key, top), 0)
			} else {
				add(Note, r.Key,
					fmt.Sprintf("passes over %s, which tops out at %.0fmm from the floor.", r.Key, top), 0)
			}
			continue
		}
		// A folded panel CANTILEVERS forward over the footwell: at row 2 it
		// reaches 177mm past the cushion front, but only as a 114mm-thick band
		// at panel height. Below it there is nothing but air, and that air is
		// the best-shaped hole left in this van. Treating the whole column as
		// solid would throw it away.
		if st.Folded && m.X[1] <= st.XFront.Value+1 {
			lo, hi := st.CushionTopAboveFloor.Value, st.FoldedTopAboveFloor()
			if m.ZFromFloor[1] <= lo+1 || m.ZFromFloor[0] >= hi-1 {
				add(Note, r.Key,
					fmt.Sprintf("passes the folded %s where it cantilevers over the footwell. "+
						"The panel is only there between %.0f and %.0fmm from the floor; "+
						"everything else in that column is air.", r.Key, lo, hi), 0)
				continue
			}
			add(Blocker, r.Key,
				fmt.Sprintf("hits the folded %s where it overhangs the footwell, between %.0f and "+
					"%.0fmm from the floor.", r.Key, lo, hi), 0)
			continue
		}
		// Below the under-seat clear height it is legitimate to be there.
		if m.ZFromFloor[1] <= st.UnderSeatClearHeight.Value+1 {
			add(Note, r.Key,
				fmt.Sprintf("sits in the clear space under %s — that is the good kind of overlap.", r.Key), 0)
			continue
		}
		// Behind the seat's real rear face at every height it occupies. A raked
		// backrest leans away from the load area as it rises, so the bounding
		// box lies here by up to a full backrest lean.
		if rear := st.RearFaceAt(math.Min(m.ZFromFloor[1], top)); m.X[0] >= rear-1 {
			add(Note, r.Key,
				fmt.Sprintf("clears %s: its rear face is at X=%.0f at %.0fmm from the floor, %.0fmm "+
					"in front of this. The rake is doing the work — do not lose it.",
					r.Key, rear, math.Min(m.ZFromFloor[1], top), m.X[0]-rear), 0)
			continue
		}
		state, clear := "which is staying in the van", st.UnderSeatClearHeight.Value
		if st.Folded {
			state, clear = "even folded flat", st.FoldedTopAboveFloor()
		}
		add(Blocker, r.Key,
			fmt.Sprintf("collides with %s, %s. Clear space there only goes up to %.0fmm from the floor.",
				r.Key, state, clear), 0)
	}

	// --- rails ---------------------------------------------------------------
	if s.SeatRails.Present && m.ZFromFloor[0] < 1 {
		railRange := spec.Range{s.SeatRails.XStart, s.SeatRails.XEnd}
		if m.X.Overlaps(railRange, 1) {
			add(Note, "seat rails",
				fmt.Sprintf("sits over the seat rails (X %.0f..%.0f) — bolt to them and the build stays "+
					"reversible and load-rated.", railRange[0], railRange[1]), 0)
		}
	}
	return out
}
