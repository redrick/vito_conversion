package api

import (
	"vito/internal/model"
	"vito/internal/spec"
)

// wirePart is a part flattened for the browser.
type wirePart struct {
	Name      string    `json:"name"`
	Label     string    `json:"label"`
	Group     string    `json:"group"`
	Colour    string    `json:"colour"`
	Opacity   float64   `json:"opacity"`
	Visible   bool      `json:"visible"`
	Note      string    `json:"note,omitempty"`
	Positions []float64 `json:"positions,omitempty"`
	Indices   []int     `json:"indices,omitempty"`
	Lines     []float64 `json:"lines,omitempty"`

	Pivot   *[3]float64  `json:"pivot,omitempty"`
	Motion  *spec.Motion `json:"motion,omitempty"`
	Follows string       `json:"follows,omitempty"`
	Shape   string       `json:"shape,omitempty"`
	Axis    string       `json:"axis,omitempty"`
	Removal int          `json:"removal,omitempty"`

	// What it is and what it weighs. The viewer colours by material and totals
	// the legend from these, so anything added to model.Part has to be forwarded
	// here too — this struct is a second, hand-maintained copy of that one, and
	// a field left out of it simply never reaches the browser.
	Material string  `json:"material,omitempty"`
	Kg       float64 `json:"kg,omitempty"`

	Module string `json:"module,omitempty"` // the module this piece belongs to
	Look   string `json:"look,omitempty"`
}

// wireSummary is the handful of numbers a layout is judged on.
type wireSummary struct {
	BuildKg   float64 `json:"build_kg"`
	GearKg    float64 `json:"gear_kg"`
	PayloadKg float64 `json:"payload_kg"`
	TotalKg   float64 `json:"total_kg"`
	WorstLift string  `json:"worst_lift"`
	WorstKg   float64 `json:"worst_kg"`
	TooHeavy  int     `json:"too_heavy"`
	Blockers  int     `json:"blockers"`
	Warnings  int     `json:"warnings"`
}

type wireEstimate struct {
	Path  string  `json:"path"`
	Value float64 `json:"value"`
	Note  string  `json:"note,omitempty"`
}

// wireProfile is a sampled table of the interior along X, so the viewer's
// section tool can show real numbers at the cut without asking the server.
type wireProfile struct {
	X            []float64 `json:"x"`
	WidthAtFloor []float64 `json:"width_at_floor"`
	WidthMax     []float64 `json:"width_max"`
	RoofZ        []float64 `json:"roof_z"`
	ArchTopZ     []float64 `json:"arch_top_z"`
}

type wireModel struct {
	Meta      spec.Meta       `json:"meta"`
	Variants  spec.Variants   `json:"variants"`
	Metrics   model.Metrics   `json:"metrics"`
	Parts     []wirePart      `json:"parts"`
	Estimates []wireEstimate  `json:"estimates"`
	Findings  []model.Finding `json:"findings"`
	Routes    []model.Route   `json:"routes,omitempty"`
	Profile   wireProfile     `json:"profile"`
	Layout    string          `json:"layout"`
	Layouts   []spec.Layout   `json:"layouts"`
	Modules   []spec.Module   `json:"modules"`
	Summary   wireSummary     `json:"summary"`
	Cost      model.Costs     `json:"cost"`
	Seats     wireSeats       `json:"seats"`
	RoofTent  *spec.RoofTent  `json:"roof_tent,omitempty"`
	RoofBars  *wireBars       `json:"roof_bars,omitempty"`
	FloorZ    float64         `json:"floor_z"`
	Bounds    struct {
		Min [3]float64 `json:"min"`
		Max [3]float64 `json:"max"`
	} `json:"bounds"`
}

// wireBars is where the roof bars go.
type wireBars struct {
	X         []float64 `json:"x"`
	HalfWidth float64   `json:"half_width"`
	Length    float64   `json:"length"`
}

// wireSeats is where people sit, for putting some there.
type wireSeats struct {
	Row1 wireSeat `json:"row1"`
	Row2 wireSeat `json:"row2"`
}

type wireSeat struct {
	XFront   float64   `json:"x_front"`
	XBack    float64   `json:"x_back"` // where the cushion meets the backrest
	Top      float64   `json:"top"`    // cushion top above the floor
	RakeDeg  float64   `json:"rake_deg"`
	YCentres []float64 `json:"y_centres"`
	Isofix   []string  `json:"isofix,omitempty"` // places that take a child seat
}

func seatOf(st spec.Seat) wireSeat {
	w := wireSeat{XFront: st.XFront.Value, XBack: st.CushionRearX(), Top: st.CushionTopAboveFloor.Value,
		RakeDeg: st.BackrestRakeDeg.Value, YCentres: st.YCentres.Values}
	if st.IsBench() {
		third := st.Width.Value / 3
		w.YCentres = []float64{-third, 0, third}
	}
	if st.Isofix != nil {
		w.Isofix = st.Isofix.Places
	}
	return w
}

func summarise(s *spec.Spec, findings []model.Finding) wireSummary {
	w, p := model.Weigh(s), model.StripPlan(s)
	out := wireSummary{BuildKg: w.BuildKg, GearKg: w.GearKg, PayloadKg: w.PayloadKg, TotalKg: w.TotalKg,
		TooHeavy: p.OverLimit}
	for _, l := range p.Lifts {
		if l.Kg > out.WorstKg {
			out.WorstKg, out.WorstLift = l.Kg, l.Name
		}
	}
	for _, f := range findings {
		switch f.Severity {
		case model.Blocker:
			out.Blockers++
		case model.Warning:
			out.Warnings++
		}
	}
	return out
}

func buildProfile(s *spec.Spec) wireProfile {
	sts := s.Interior.Sections.Stations
	if len(sts) == 0 {
		return wireProfile{}
	}
	x0, x1 := sts[0].X, sts[len(sts)-1].X
	floorZ := s.Interior.FloorTopZ.Value
	const step = 25.0

	var p wireProfile
	for x := x0; x <= x1+1e-6; x += step {
		sec := s.SectionAt(x)
		widest := 0.0
		roof := 0.0
		for _, pt := range sec {
			if pt.Y > widest {
				widest = pt.Y
			}
			if pt.Z > roof {
				roof = pt.Z
			}
		}
		p.X = append(p.X, x)
		p.WidthAtFloor = append(p.WidthAtFloor, 2*spec.HalfWidthAt(sec, floorZ))
		p.WidthMax = append(p.WidthMax, 2*widest)
		p.RoofZ = append(p.RoofZ, roof)
		p.ArchTopZ = append(p.ArchTopZ, floorZ+s.WheelArches.HeightAt(x))
	}
	return p
}

func toWire(m *model.Model) wireModel {
	findings := model.Check(m.Spec)
	w := wireModel{
		Layout:   m.Spec.LayoutName,
		Modules:  m.Spec.Modules,
		Summary:  summarise(m.Spec, findings),
		Cost:     model.Cost(m.Spec),
		Seats:    wireSeats{seatOf(m.Spec.Seating.Row1), seatOf(m.Spec.Seating.Row2)},
		RoofTent: m.Spec.RoofTent,
		Meta:     m.Spec.Meta,
		Variants: m.Spec.Variants,
		Metrics:  m.Metrics,
		FloorZ:   m.Spec.Interior.FloorTopZ.Value,
		Findings: findings,
		Profile:  buildProfile(m.Spec),
		Routes:   m.Routes,
	}
	if b := m.Spec.RoofBars; b != nil {
		w.RoofBars = &wireBars{X: b.X(), HalfWidth: b.HalfWidth, Length: b.Length}
	}
	e := m.Spec.Exterior
	w.Bounds.Min = [3]float64{-e.FrontOverhang.Value, -e.WidthExclMirrors.Value / 2, 0}
	w.Bounds.Max = [3]float64{
		e.Wheelbase.Value + e.RearOverhang.Value,
		e.WidthExclMirrors.Value / 2,
		e.HeightOverall.Value,
	}
	for _, p := range m.Parts {
		wp := wirePart{
			Name: p.Name, Label: p.Label, Group: string(p.Group),
			Colour: p.Colour, Opacity: p.Opacity, Visible: p.Visible, Note: p.Note,
			Pivot: p.Pivot, Motion: p.Motion, Follows: p.Follows,
			Shape: p.Shape, Axis: p.Axis, Removal: p.Removal,
			Material: p.Material, Kg: p.Kg, Module: p.Module, Look: p.Look,
		}
		for _, v := range p.Mesh.Verts {
			wp.Positions = append(wp.Positions, v.X, v.Y, v.Z)
		}
		for _, t := range p.Mesh.Tris {
			wp.Indices = append(wp.Indices, t[0], t[1], t[2])
		}
		for _, seg := range p.Lines {
			wp.Lines = append(wp.Lines,
				seg[0].X, seg[0].Y, seg[0].Z,
				seg[1].X, seg[1].Y, seg[1].Z)
		}
		w.Parts = append(w.Parts, wp)
	}
	for _, d := range m.Spec.Estimates() {
		w.Estimates = append(w.Estimates, wireEstimate{Path: d.Path(), Value: d.Value, Note: d.Note})
	}
	return w
}
