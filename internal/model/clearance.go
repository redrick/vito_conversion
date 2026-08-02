package model

import (
	"fmt"
	"math"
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
		out = append(out, checkModule(s, m)...)
	}
	rank := map[Severity]int{Blocker: 0, Warning: 1, Note: 2}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Severity] < rank[out[j].Severity] })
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
		if !m.X.Overlaps(spec.Range{st.XFront.Value, st.XRear.Value}, 1) {
			continue
		}
		hw := st.HalfWidth()
		yr := spec.Range{-hw, hw}
		if !st.IsBench() && len(st.YCentres.Values) > 0 {
			yr = spec.Range{st.YCentres.Values[0] - hw, st.YCentres.Values[len(st.YCentres.Values)-1] + hw}
		}
		if !m.Y.Overlaps(yr, 1) {
			continue
		}
		// Below the under-seat clear height it is legitimate to be there.
		if m.ZFromFloor[1] <= st.UnderSeatClearHeight.Value+1 {
			add(Note, r.Key,
				fmt.Sprintf("sits in the clear space under %s — that is the good kind of overlap.", r.Key), 0)
			continue
		}
		add(Blocker, r.Key,
			fmt.Sprintf("collides with %s, which is staying in the van. Clear space under that seat "+
				"only goes up to %.0fmm from the floor.", r.Key, st.UnderSeatClearHeight.Value), 0)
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
