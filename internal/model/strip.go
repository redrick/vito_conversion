package model

import (
	"fmt"
	"math"
	"sort"

	"vito/internal/spec"
)

// Can ONE PERSON get this out of the van, every two years, on their own?
//
// STK is not a design constraint you can defer. The third row goes back in for
// the inspection, so the whole build comes out, and it comes out alone — there
// is no second pair of hands scheduled for a Tuesday morning in a car park.
// That turns total mass from the headline number into the wrong number: 147 kg
// spread over fifteen pieces you can carry is a nuisance, and 40 kg welded into
// one 1737 mm frame is a job you cannot do.
//
// So this file weighs the strip-out the way the day actually goes: what has to
// be lifted, in what order, and how heavy each single lift is against what a
// person can safely handle at that size.

// Lift is one thing that has to leave the van in one movement.
type Lift struct {
	Name    string  `json:"name"`
	Kg      float64 `json:"kg"`
	LongMm  float64 `json:"long_mm"` // longest dimension — what makes it awkward
	Stage   int     `json:"stage"`
	LimitKg float64 `json:"limit_kg"`
	Parts   int     `json:"parts,omitempty"` // how many modules are bolted into this lift
}

// Solo reports whether one person can handle it at that size.
func (l Lift) Solo() bool { return l.Kg <= l.LimitKg }

// Strip is the whole job.
type Strip struct {
	Lifts     []Lift  `json:"lifts"`
	TotalKg   float64 `json:"total_kg"`
	WorstKg   float64 `json:"worst_kg"`
	OverLimit int     `json:"over_limit"`
}

// soloLimitKg is what one person should lift at a given longest dimension.
//
// The anchor is the HSE manual-handling filter figure: 25 kg for a man lifting
// at knuckle height with the load held CLOSE TO THE BODY, falling to about a
// third of that at full horizontal reach. Length is the proxy for reach — you
// cannot hold a 1.7 m panel against your chest, and you are lifting it over a
// sill and around a D pillar, which the filter figures do not even cover.
//
// Deliberately not a single number. "25 kg" applied to a 1737 mm platform is
// how people hurt their backs while technically obeying a guideline.
func soloLimitKg(longMm float64) float64 {
	switch {
	case longMm <= 700: // hugged against the body
		return 25
	case longMm <= 1200: // one end out, still controllable
		return 25 - 9*(longMm-700)/500
	case longMm <= 1800: // arms extended, no way to keep it close
		return 16 - 6*(longMm-1200)/600
	default:
		return 10
	}
}

// ridesOutOnItsOwnRunners reports whether a fitting leaves under its own steam
// rather than inside whatever it is parented to.
//
// The galley is the case that matters. Counted as one lift it is 35 kg, because
// the stove, the sink, the can and three sub-drawers are all parented to it —
// and nobody lifts it like that. You pull the sub-drawers off their runners
// first, exactly as you do the main drawers, and then the galley shell is a
// third of the weight. A plan that says "35 kg" is describing a mistake, not a
// method.
//
// A stove screwed into the worktop has no runners and no such option: it goes
// out with the galley, and its mass belongs there.
func ridesOutOnItsOwnRunners(m spec.Module) bool {
	return m.Motion != nil && m.Motion.Kind == "slide" && m.Motion.SlideOf().Mount != "none"
}

// StripPlan works out what has to be carried, stage by stage.
//
// Everything marked `fixture: true` is ONE lift, not several: that is the whole
// point of a fixture, and it is why the frame stage is the one that bites.
func StripPlan(s *spec.Spec) Strip {
	floorZ := s.Interior.FloorTopZ.Value
	w := Weigh(s)

	kg := make(map[string]float64, len(w.Parts))
	for _, p := range w.Parts {
		kg[p.Name] += p.Kg
	}
	// Runners come out bolted to the drawer they carry, so their mass rides
	// with it rather than appearing as a lift of its own.
	for _, m := range s.Modules {
		if m.Motion == nil || m.Motion.Kind != "slide" {
			continue
		}
		if sl := m.Motion.SlideOf(); sl.Mount != "none" {
			kg[m.Name] += slidePairKg(m, sl)
		}
	}

	// A fitting leaves inside its host, so its mass rides with the host's lift.
	// This has to be a PASS OF ITS OWN, and resolve all the way to the root: a
	// tap parented to a cupboard parented to the galley is carried out by the
	// galley, and folding fittings in as they came would only catch the ones
	// that happened to be listed before the thing carrying them.
	root := func(m spec.Module) string {
		cur := m
		for guard := 0; guard < 8 && cur.Parent != ""; guard++ {
			next, ok := s.ModuleByName(cur.Parent)
			if !ok {
				break
			}
			cur = next
		}
		return cur.Name
	}
	for _, m := range s.Modules {
		if m.Parent == "" || ridesOutOnItsOwnRunners(m) {
			continue
		}
		if host := root(m); host != m.Name {
			kg[host] += kg[m.Name]
			kg[m.Name] = 0
		}
	}

	// Fixtures gather into sections. Everything sharing an `assembly:` name is
	// still bolted together when it goes out of the door, so it is ONE lift at
	// the size of the whole section — not several convenient ones.
	var out Strip
	type section struct {
		lift     Lift
		min, max [3]float64
		started  bool
	}
	sections := map[string]*section{}
	var order []string

	for _, m := range s.Modules {
		if m.Parent != "" && !ridesOutOnItsOwnRunners(m) {
			continue
		}
		mass := kg[m.Name]
		lo := [3]float64{m.X[0], m.Y[0], floorZ + m.ZFromFloor[0]}
		hi := [3]float64{m.X[1], m.Y[1], floorZ + m.ZFromFloor[1]}

		if m.Fixture {
			// No name means nobody has said it comes apart, so assume it does
			// not: one anonymous frame, the pessimistic reading.
			key := m.Assembly
			if key == "" {
				key = "the frame, in one piece"
			}
			sec, ok := sections[key]
			if !ok {
				sec = &section{lift: Lift{Name: key, Stage: spec.RemovalFrame}}
				sections[key], order = sec, append(order, key)
			}
			sec.lift.Kg += mass
			sec.lift.Parts++
			for i := range 3 {
				if !sec.started || lo[i] < sec.min[i] {
					sec.min[i] = lo[i]
				}
				if !sec.started || hi[i] > sec.max[i] {
					sec.max[i] = hi[i]
				}
			}
			sec.started = true
			continue
		}
		if mass <= 0 {
			continue
		}
		long := math.Max(hi[0]-lo[0], math.Max(hi[1]-lo[1], hi[2]-lo[2]))
		out.Lifts = append(out.Lifts, Lift{
			Name: m.Name, Kg: mass, LongMm: long,
			Stage: s.RemovalStageOf(m), LimitKg: soloLimitKg(long),
		})
	}

	for _, key := range order {
		sec := sections[key]
		sec.lift.LongMm = math.Max(sec.max[0]-sec.min[0],
			math.Max(sec.max[1]-sec.min[1], sec.max[2]-sec.min[2]))
		sec.lift.LimitKg = soloLimitKg(sec.lift.LongMm)
		out.Lifts = append(out.Lifts, sec.lift)
	}

	for _, l := range out.Lifts {
		out.TotalKg += l.Kg
		out.WorstKg = math.Max(out.WorstKg, l.Kg)
		if !l.Solo() {
			out.OverLimit++
		}
	}
	// Stage order is the order of the day; within a stage, worst first, because
	// that is the one to redesign.
	sort.SliceStable(out.Lifts, func(i, j int) bool {
		if out.Lifts[i].Stage != out.Lifts[j].Stage {
			return out.Lifts[i].Stage < out.Lifts[j].Stage
		}
		return out.Lifts[i].Kg > out.Lifts[j].Kg
	})
	return out
}

// StageName is what happens in each pass of the strip-out.
func StageName(stage int) string {
	switch stage {
	case spec.RemovalDrawers:
		return "drawers off their runners"
	case spec.RemovalBed:
		return "mattress, deck and bearers"
	case spec.RemovalLoose:
		return "everything that just stands there"
	case spec.RemovalFrame:
		return "the frame"
	}
	return "unclassified"
}

// checkSoloStrip reports anything one person cannot get out of the van alone.
func checkSoloStrip(s *spec.Spec) []Finding {
	st := StripPlan(s)
	if len(st.Lifts) == 0 {
		return nil
	}
	var out []Finding

	for _, l := range st.Lifts {
		if l.Solo() {
			continue
		}
		sev := Warning
		// A fixture that cannot be carried has no workaround on the day: the
		// drawers are already out and there is nothing left to lighten.
		if l.Parts > 1 {
			sev = Blocker
		}
		out = append(out, Finding{
			Severity: sev, Module: l.Name, Against: "one person, STK strip-out",
			Overlap: l.Kg - l.LimitKg,
			Message: fmt.Sprintf("%.0f kg in a single lift, %.0f mm at its longest — %.0f kg over "+
				"what one person should handle at that reach (%.0f kg). It has to come out every "+
				"two years so the third row can go back in, and there is nobody else there. "+
				"Split it, or give it a joint that undoes.",
				l.Kg, l.LongMm, l.Kg-l.LimitKg, l.LimitKg),
		})
	}

	if len(out) == 0 {
		out = append(out, Finding{
			Severity: Note, Against: "one person, STK strip-out",
			Overlap: st.WorstKg,
			Message: fmt.Sprintf("the whole build comes out in %d lifts, the worst of them %.0f kg. "+
				"One person can do the STK strip alone.", len(st.Lifts), st.WorstKg),
		})
	}
	return out
}
