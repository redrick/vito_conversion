package model

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"vito/internal/spec"
)

// What does it weigh, and where does the weight sit?
//
// A conversion is a payload problem long before it is a carpentry problem. The
// number that matters is not the total — it is what is left of the payload once
// the build, the water, the gear, the dog and the people are in, and how much
// of it is hanging behind the rear axle.
//
// Nothing here is guessed at the part level. The carcasses are drawn as the
// panels you would cut, so the volume of ply in this van is already known
// exactly; density turns it into kilograms. Anything bought rather than built
// carries its catalogue mass instead. Anything with neither is reported as
// unweighed rather than quietly counted as zero — a total that silently omits
// parts is worse than no total.

// Weighed is one part's contribution.
type Weighed struct {
	Name     string  `json:"name"`
	Kg       float64 `json:"kg"`
	PayloadK float64 `json:"payload_kg,omitempty"`
	Material string  `json:"material,omitempty"`
	// X is the centre of mass along the van, which is what decides the axle
	// split. Y and Z are carried for the centre of gravity.
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Z      float64 `json:"z"`
	Bought bool    `json:"bought,omitempty"`
	// Gear is carried, not built. It still weighs and still sits somewhere; it
	// simply is not part of what you cut and bolt in.
	Gear bool `json:"gear,omitempty"`
	// Van is a change to the van itself, such as a turning plate under a seat.
	// It stays when the build comes out.
	Van bool `json:"van,omitempty"`
}

// Weights is the whole picture.
type Weights struct {
	Parts     []Weighed `json:"parts"`
	Unweighed []string  `json:"unweighed,omitempty"`

	BuildKg   float64 `json:"build_kg"`   // what you cut, buy and bolt in
	GearKg    float64 `json:"gear_kg"`    // what you carry but do not build: crate, cooler, battery
	PayloadKg float64 `json:"payload_kg"` // what you pack into it
	VanKg     float64 `json:"van_kg"`     // what you change on the van itself
	TotalKg   float64 `json:"total_kg"`

	// CoG of build + payload, in vehicle coordinates.
	CoG [3]float64 `json:"cog"`

	// Axle split of the total, taking moments about the front axle.
	FrontKg float64 `json:"front_kg"`
	RearKg  float64 `json:"rear_kg"`

	// BehindRearAxleKg is the part of the load aft of the rear axle. It lifts
	// the front of the van, which is the bit that steers.
	BehindRearAxleKg float64 `json:"behind_rear_axle_kg"`

	ByMaterial map[string]float64 `json:"by_material"`
}

// solidFractionOf is how much of the envelope is really material, defaulting to
// solid. Unset means "what it looks like"; see spec.Module.SolidFraction.
func solidFractionOf(m spec.Module) float64 {
	if m.SolidFraction > 0 {
		return m.SolidFraction
	}
	return 1
}

// volumeOf returns the material volume of a module in m³ — panels for a
// carcass, the inscribed cylinder for a cylinder, the whole box otherwise.
func volumeOf(m spec.Module, floorZ float64) float64 {
	const mm3 = 1e9
	switch {
	case m.IsCarcass():
		v := 0.0
		for _, p := range carcassPanels(m, floorZ) {
			v += math.Abs(p.max.X-p.min.X) * math.Abs(p.max.Y-p.min.Y) * math.Abs(p.max.Z-p.min.Z)
		}
		return v / mm3
	case m.IsFrame():
		// The studs and the rail, not the box around them. This is the whole
		// point of the type: the volume is the timber, so there is no fraction
		// left to get wrong.
		v := 0.0
		for _, p := range framePanels(m, floorZ) {
			v += math.Abs(p.max.X-p.min.X) * math.Abs(p.max.Y-p.min.Y) * math.Abs(p.max.Z-p.min.Z)
		}
		return v / mm3
	case m.Type == "cylinder":
		a, b := m.CrossSpans()
		r := math.Min(a, b) / 2
		span := map[string]spec.Range{"x": m.X, "y": m.Y, "z": m.ZFromFloor}[m.Axis]
		return math.Pi * r * r * span.Len() / mm3
	default:
		return m.X.Len() * m.Y.Len() * m.ZFromFloor.Len() / mm3
	}
}

// Weigh adds the build up.
func Weigh(s *spec.Spec) Weights {
	floorZ := s.Interior.FloorTopZ.Value
	w := Weights{ByMaterial: map[string]float64{}}

	for _, m := range s.Modules {
		var kg float64
		var material string
		bought := false

		switch {
		case m.MassKg != nil:
			kg, bought = *m.MassKg, true
			material = "bought"
		case m.Material != "":
			mat, ok := s.MaterialByName(m.Material)
			if !ok {
				w.Unweighed = append(w.Unweighed, m.Name+" (unknown material "+m.Material+")")
				continue
			}
			kg, material = volumeOf(m, floorZ)*solidFractionOf(m)*mat.Density, m.Material
		default:
			if m.PayloadKg <= 0 {
				w.Unweighed = append(w.Unweighed, m.Name)
				continue
			}
		}

		p := Weighed{
			Name: m.Name, Kg: kg, PayloadK: m.PayloadKg, Material: material, Bought: bought,
			Gear: m.Gear,
			X:    m.X.Mid(), Y: m.Y.Mid(), Z: floorZ + m.ZFromFloor.Mid(),
		}
		w.Parts = append(w.Parts, p)
		w.PayloadKg += m.PayloadKg
		if m.Gear {
			// Gear is deliberately kept out of ByMaterial: that table exists to
			// answer "what would this build weigh in a different sheet", and a
			// cooler weighs the same whatever you cut the drawers from.
			w.GearKg += kg
			continue
		}
		w.BuildKg += kg
		if material != "" {
			w.ByMaterial[material] += kg
		}
	}

	// The ironmongery is not free: a pair of heavy full-extension runners on a
	// 1350 drawer is several kilos, and there are seven pairs in here.
	for _, m := range s.Modules {
		if m.Motion == nil || m.Motion.Kind != "slide" {
			continue
		}
		sl := m.Motion.SlideOf()
		if sl.Mount == "none" {
			continue
		}
		kg := slidePairKg(m, sl)
		w.Parts = append(w.Parts, Weighed{
			Name: m.Name + " — runners", Kg: kg, Material: "steel", Bought: true,
			X: m.X.Mid(), Y: m.Y.Mid(), Z: floorZ + m.ZFromFloor[0],
		})
		w.BuildKg += kg
		w.ByMaterial["steel"] += kg
	}

	for _, r := range s.Seating.Rows() {
		st := r.Seat
		if st.Swivel == nil || !st.Keep {
			continue
		}
		for _, yc := range st.YCentres.Values {
			w.Parts = append(w.Parts, Weighed{
				Name: "turning plate, " + r.Key, Kg: st.Swivel.MassKg, Material: "bought", Bought: true, Van: true,
				X: (st.XFront.Value + st.CushionRearX()) / 2, Y: yc, Z: floorZ + st.UnderSeatClearHeight.Value,
			})
			w.VanKg += st.Swivel.MassKg
		}
	}

	if b := s.RoofBars; b != nil {
		xs := b.X()
		mid := 0.0
		for _, x := range xs {
			mid += x / float64(len(xs))
		}
		w.Parts = append(w.Parts, Weighed{
			Name: "roof bars", Kg: b.MassKg, Material: "bought", Bought: true, Van: true,
			X: mid, Z: s.Exterior.HeightOverall.Value,
		})
		w.VanKg += b.MassKg
	}

	if t := s.RoofTent; t != nil {
		w.Parts = append(w.Parts, Weighed{
			Name: "roof tent", Kg: t.MassKg, Material: "bought", Bought: true, Van: true,
			X: t.XFront + t.Closed[0]/2, Z: s.Exterior.HeightOverall.Value + t.BarsHeight + t.Closed[2]/2,
		})
		w.VanKg += t.MassKg
	}

	w.TotalKg = w.BuildKg + w.GearKg + w.PayloadKg + w.VanKg
	if w.TotalKg > 0 {
		var mx, my, mz float64
		for _, p := range w.Parts {
			m := p.Kg + p.PayloadK
			mx, my, mz = mx+m*p.X, my+m*p.Y, mz+m*p.Z
		}
		w.CoG = [3]float64{mx / w.TotalKg, my / w.TotalKg, mz / w.TotalKg}
	}

	// Moments about the front axle, which sits at X=0 by definition here.
	wb := s.Exterior.Wheelbase.Value
	for _, p := range w.Parts {
		m := p.Kg + p.PayloadK
		if wb > 0 {
			w.RearKg += m * p.X / wb
			w.FrontKg += m * (1 - p.X/wb)
			if p.X > wb {
				w.BehindRearAxleKg += m
			}
		}
	}

	sort.Slice(w.Parts, func(i, j int) bool {
		return w.Parts[i].Kg+w.Parts[i].PayloadK > w.Parts[j].Kg+w.Parts[j].PayloadK
	})
	sort.Strings(w.Unweighed)
	return w
}

// slidePairKg is a runner pair by rating class. The bands are anchored on a
// weighed product rather than a feel: a 250 kg 1200 mm pair is 7.95 kg, which
// is 6.6 kg per metre — two thirds heavier than this model used to assume for
// everything above 50 kg. Class is set by the steel, not the length: 45 mm x
// 1.2 mm sections for the 45 kg band, 53 mm for 100-120, 76 mm double-walled
// for 200-plus.
//
// Nothing in this van needs the 76 mm band. The heaviest drawer is the galley
// at about 55 kg loaded, so reaching for 250 kg runners would buy nothing and
// cost 3.5 kg over the pair.
func slidePairKg(m spec.Module, sl spec.Slide) float64 {
	length := m.X.Len()
	if m.Motion.Axis == "y" {
		length = m.Y.Len()
	}
	perMetre := 4.0 // 53 mm, 100-120 kg — the default this build runs on
	switch {
	case sl.Capacity > 0 && sl.Capacity <= 65:
		perMetre = 2.2 // 45 mm x 1.2 mm
	case sl.Capacity > 150:
		perMetre = 6.6 // 76 mm double-walled, measured
	}
	return perMetre * length / 1000
}

// Group buckets a part into the things worth arguing about separately. This
// exists because the instinct is always to redesign the frame, and the frame is
// never where the weight is.
func WeightGroup(name string) string {
	switch {
	case strings.HasPrefix(name, "platform_"), strings.HasPrefix(name, "upright_"),
		strings.HasPrefix(name, "frame_"), strings.HasPrefix(name, "alu_"),
		strings.HasPrefix(name, "bed_bearer"):
		return "skeleton"
	case strings.HasPrefix(name, "bed_"), strings.HasPrefix(name, "mattress"):
		return "bed"
	case strings.Contains(name, "drawer"), strings.Contains(name, "locker"),
		strings.Contains(name, "kitchen"), strings.Contains(name, "cupboard"):
		return "boxes"
	default:
		return "bought and loose"
	}
}

// ByGroup totals by what kind of thing it is. Gear gets its own bucket rather
// than falling into "bought and loose" with the stove and the tap: one of those
// you unbolt, the other you just carry out.
func (w Weights) ByGroup() map[string]float64 {
	out := map[string]float64{}
	for _, p := range w.Parts {
		if p.Gear {
			out["gear"] += p.Kg
			continue
		}
		if p.Van {
			out["the van itself"] += p.Kg
			continue
		}
		out[WeightGroup(p.Name)] += p.Kg
	}
	return out
}

// IfCarcassThickness reweighs the build with every drawer and cupboard carcass
// cut from a different sheet. The boxes are the biggest single lump of timber
// in the van and nobody ever thinks to change them.
func IfCarcassThickness(s *spec.Spec, t float64) float64 {
	swapped := *s
	mods := make([]spec.Module, len(s.Modules))
	copy(mods, s.Modules)
	for i := range mods {
		if !mods[i].IsCarcass() || mods[i].Thickness <= t {
			continue
		}
		mods[i].Thickness = t
		// A face already cut thinner than the sheet being tried stays where it
		// is — asking "what if the sides were 9" must not quietly thicken a
		// 6 mm bottom to 9 and report the increase as a saving.
		if len(mods[i].Panels) > 0 {
			p := make(map[string]float64, len(mods[i].Panels))
			for face, pt := range mods[i].Panels {
				p[face] = math.Min(pt, t)
			}
			mods[i].Panels = p
		}
	}
	swapped.Modules = mods
	return Weigh(&swapped).BuildKg
}

// checkWeight reports what has not been weighed, and what the load is doing to
// the axles.
func checkWeight(s *spec.Spec) []Finding {
	w := Weigh(s)
	var out []Finding

	if len(w.Unweighed) > 0 {
		show := w.Unweighed
		if len(show) > 6 {
			show = append(show[:6:6], fmt.Sprintf("and %d more", len(w.Unweighed)-6))
		}
		out = append(out, Finding{
			Severity: Warning, Against: "weight",
			Overlap: float64(len(w.Unweighed)),
			Message: fmt.Sprintf("%d parts have neither a material nor a mass, so the total is "+
				"missing them: %v. A weight that quietly leaves things out is worse than no "+
				"weight — give each one `material:` if you build it or `mass_kg:` if you buy it.",
				len(w.Unweighed), show),
		})
	}
	if w.TotalKg <= 0 {
		return out
	}

	out = append(out, Finding{
		Severity: Note, Against: "weight",
		Overlap: w.TotalKg,
		Message: fmt.Sprintf("the build weighs %.0f kg on its own, %.0f kg with the gear you carry "+
			"in it, and %.0f kg loaded, with its centre of gravity at X=%.0f, %.0fmm above the "+
			"floor. %.0f kg of that sits behind the rear axle, which lifts the front of the van "+
			"rather than pressing it down.",
			w.BuildKg, w.BuildKg+w.GearKg, w.TotalKg, w.CoG[0],
			w.CoG[2]-s.Interior.FloorTopZ.Value, w.BehindRearAxleKg),
	})
	return out
}
