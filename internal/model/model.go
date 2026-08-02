// Package model turns a Spec into named, coloured geometry.
//
// Precision policy: geometry is as detailed as the underlying data supports,
// and no more.
//
//   - The interior shell is LOFTED between measured cross-sections, so the
//     body's longitudinal taper is real. This is the surface you plan against.
//   - The wheel arches are DOMES swept from a side-view outline, not boxes.
//     A box overstates the intrusion badly at any height below the apex.
//   - Seats are cushion + raked backrest, so under-bench volume is visible and
//     the wasted wedge in front of a backrest is not counted as usable.
//   - The exterior body is lofted too, but it is ILLUSTRATIVE. Overall length,
//     width and height are real; the silhouette between them is hand-built.
//     Do not measure against it.
package model

import (
	"fmt"
	"math"
	"sort"

	"vito/internal/geom"
	"vito/internal/spec"
)

// Group buckets parts for the viewer's layer tree.
type Group string

const (
	GroupVehicle     Group = "vehicle"
	GroupConstraints Group = "constraints"
	GroupSeating     Group = "seating"
	GroupBuild       Group = "build"
	GroupReference   Group = "reference"
)

// Part is one named piece of geometry.
type Part struct {
	Name    string         `json:"name"`
	Label   string         `json:"label"`
	Group   Group          `json:"group"`
	Colour  string         `json:"colour"`
	Opacity float64        `json:"opacity"`
	Visible bool           `json:"visible"`
	Mesh    geom.Mesh      `json:"-"`
	Lines   [][2]geom.Vec3 `json:"-"`
	Note    string         `json:"note,omitempty"`
}

// Model is the assembled van.
type Model struct {
	Spec    *spec.Spec `json:"spec"`
	Parts   []Part     `json:"parts"`
	Metrics Metrics    `json:"metrics"`
}

// Metrics are the numbers you actually plan against, all in millimetres unless
// stated. They are computed from the geometry, never hand-entered.
type Metrics struct {
	BuildLength        float64        `json:"build_length"`
	BuildWidthAtArches float64        `json:"build_width_at_arches"`
	BuildWidthMax      float64        `json:"build_width_max"`
	BuildWidthAtRear   float64        `json:"build_width_at_rear"`
	BuildHeight        float64        `json:"build_height"`
	ArchTopAboveFloor  float64        `json:"arch_top_above_floor"`
	FloorHeightGround  float64        `json:"floor_height_ground"`
	FloorAreaM2        float64        `json:"floor_area_m2"`
	BuildVolumeM3      float64        `json:"build_volume_m3"`
	SlidingDoorClearX  [2]float64     `json:"sliding_door_clear_x"`
	LongestFlatRun     float64        `json:"longest_flat_run"`
	UnderRow2VolumeL   float64        `json:"under_row2_volume_l"`
	Confidence         map[string]int `json:"confidence"`
	TotalDims          int            `json:"total_dims"`
}

// Palette. Muted, distinguishable, readable in the viewer's dark theme.
const (
	colBody     = "#8892a0"
	colFloor    = "#5b6470"
	colArch     = "#c0563f"
	colSeat     = "#4a6f8a"
	colGhost    = "#6b7280"
	colRail     = "#d4a343"
	colAperture = "#3f9c6d"
	colBuild    = "#7c5cbf"
	colModule   = "#c8a165"
	colEnvelope = "#aab3bf"
	colExterior = "#767f8d"
	colTyre     = "#23262b"
	colGlass    = "#2f4a5c"
	colPillar   = "#9a6b4f"
	colUnder    = "#4f9c8a"
)

// Build assembles the full model from a validated spec.
func Build(s *spec.Spec) *Model {
	m := &Model{Spec: s}

	floorZ := s.Interior.FloorTopZ.Value
	rearX := s.Interior.RearInnerX.Value

	m.addExteriorBody(s)
	m.addWheels(s)
	m.addInteriorShell(s)
	m.addFloor(s, floorZ, rearX)
	m.addGlass(s, floorZ)
	m.addWheelArches(s, floorZ)
	m.addPillars(s, floorZ)
	m.addSeating(s, floorZ)
	m.addSeatRails(s, floorZ)
	m.addApertures(s, floorZ)
	m.addBuildVolume(s, floorZ, rearX)
	m.addModules(s, floorZ)
	m.addExteriorEnvelope(s)

	m.Metrics = computeMetrics(s, floorZ, rearX)
	return m
}

func (m *Model) add(p Part) {
	p.Mesh.DropDegenerate()
	m.Parts = append(m.Parts, p)
}

// -----------------------------------------------------------------------------
// Exterior
// -----------------------------------------------------------------------------

func (m *Model) addExteriorBody(s *spec.Spec) {
	sh := s.Exterior.Shape
	stations := make([]geom.Station, 0, len(sh.Stations))
	for _, st := range sh.Stations {
		half := make([]geom.Vec3, 0, len(sh.Profile))
		h := st.ZTop - st.ZBottom
		for _, p := range sh.Profile {
			half = append(half, geom.Vec3{Y: p.U * st.HalfWidth, Z: st.ZBottom + p.V*h})
		}
		stations = append(stations, geom.Station{X: st.X, Loop: geom.MirrorHalfProfile(half)})
	}
	m.add(Part{
		Name:    "exterior_body",
		Label:   "Body shell",
		Group:   GroupReference,
		Colour:  colExterior,
		Opacity: 0.13,
		Visible: true,
		Mesh:    geom.LoftX(stations),
		Note: fmt.Sprintf("ILLUSTRATIVE. %.0f x %.0f x %.0f mm overall is real; the silhouette between "+
			"is hand-built to read as a Vito. Measure against the interior sections, not this.",
			s.Exterior.LengthOverall.Value, s.Exterior.WidthExclMirrors.Value, s.Exterior.HeightOverall.Value),
	})
}

func (m *Model) addWheels(s *spec.Spec) {
	w := s.Exterior.Wheels
	r := w.Diameter / 2
	for _, ax := range w.AxleX {
		for _, sign := range []float64{-1, 1} {
			side := "right"
			if sign < 0 {
				side = "left"
			}
			pos := "front"
			if ax > 0 {
				pos = "rear"
			}
			centre := geom.Vec3{X: ax, Y: sign * w.YCentre, Z: r}
			m.add(Part{
				Name:    fmt.Sprintf("wheel_%s_%s", pos, side),
				Label:   fmt.Sprintf("Wheel (%s %s)", pos, side),
				Group:   GroupReference,
				Colour:  colTyre,
				Opacity: 1,
				Visible: true,
				Mesh:    geom.Cylinder(centre, r, w.Width, geom.AxisY, 28),
				Note:    fmt.Sprintf("%.0fmm rolling diameter. Tyre size sets ride height, which sets every Z in the spec.", w.Diameter),
			})
		}
	}
}

func (m *Model) addExteriorEnvelope(s *spec.Spec) {
	e := s.Exterior
	hw := e.WidthExclMirrors.Value / 2
	min := geom.Vec3{X: -e.FrontOverhang.Value, Y: -hw, Z: 0}
	max := geom.Vec3{X: e.Wheelbase.Value + e.RearOverhang.Value, Y: hw, Z: e.HeightOverall.Value}
	m.add(Part{
		Name:    "exterior_envelope",
		Label:   "Bounding box",
		Group:   GroupReference,
		Colour:  colEnvelope,
		Opacity: 1,
		Visible: false,
		Lines:   geom.BoxFrame(min, max),
		Note:    "Overall envelope for garage, ferry and parking checks.",
	})
}

// -----------------------------------------------------------------------------
// Interior shell
// -----------------------------------------------------------------------------

func (m *Model) addInteriorShell(s *spec.Spec) {
	sts := s.Interior.Sections.Stations
	stations := make([]geom.Station, 0, len(sts))
	for _, st := range sts {
		half := make([]geom.Vec3, 0, len(st.Points))
		for _, p := range st.Points {
			half = append(half, geom.Vec3{Y: p.Y, Z: p.Z})
		}
		stations = append(stations, geom.Station{X: st.X, Loop: geom.MirrorHalfProfile(half)})
	}
	first, last := sts[0].X, sts[len(sts)-1].X
	m.add(Part{
		Name:    "interior_shell",
		Label:   "Interior envelope",
		Group:   GroupVehicle,
		Colour:  colBody,
		Opacity: 0.16,
		Visible: true,
		Mesh:    geom.LoftX(stations),
		Note: fmt.Sprintf("Lofted through %d measured cross-sections from X=%.0f to X=%.0f. "+
			"The rear is %.0fmm narrower than the widest point — this is the surface to plan against.",
			len(sts), first, last,
			s.Interior.WidthMax.Value-2*maxHalfWidth(sts[len(sts)-1].Points)),
	})
}

func maxHalfWidth(pts []spec.Point) float64 {
	best := 0.0
	for _, p := range pts {
		best = math.Max(best, p.Y)
	}
	return best
}

func (m *Model) addFloor(s *spec.Spec, floorZ, rearX float64) {
	const thickness = 6
	x0 := s.Seating.Row1.XRear.Value
	// Follow the shell's taper rather than assuming a constant-width slab.
	stations := []geom.Station{}
	for x := x0; x <= rearX+1e-6; x += (rearX - x0) / 12 {
		hw := s.InteriorHalfWidth(x, floorZ)
		half := []geom.Vec3{
			{Y: 0, Z: floorZ - thickness},
			{Y: hw, Z: floorZ - thickness},
			{Y: hw, Z: floorZ},
			{Y: 0, Z: floorZ},
		}
		stations = append(stations, geom.Station{X: x, Loop: geom.MirrorHalfProfile(half)})
	}
	m.add(Part{
		Name:    "floor",
		Label:   "Floor surface",
		Group:   GroupVehicle,
		Colour:  colFloor,
		Opacity: 1,
		Visible: true,
		Mesh:    geom.LoftX(stations),
		Note:    fmt.Sprintf("Top face at Z=%.0f above ground. All module heights measure from here.", floorZ),
	})
}

func (m *Model) addGlass(s *spec.Spec, floorZ float64) {
	for _, w := range s.Windows.Items {
		sign := 1.0
		if w.Side == "left" {
			sign = -1
		}
		zMid := floorZ + w.ZFromFloor.Mid()
		yWall := s.InteriorHalfWidth(w.X.Mid(), zMid) * sign
		m.add(Part{
			Name:    "glass_" + w.Name,
			Label:   "Glass — " + w.Name,
			Group:   GroupConstraints,
			Colour:  colGlass,
			Opacity: 0.45,
			Visible: true,
			Mesh: geom.Box(
				geom.Vec3{X: w.X[0], Y: math.Min(yWall, yWall+12*sign), Z: floorZ + w.ZFromFloor[0]},
				geom.Vec3{X: w.X[1], Y: math.Max(yWall, yWall+12*sign), Z: floorZ + w.ZFromFloor[1]},
			),
			Note: "You cannot mount to glass, and blocking it costs the light you bought a Tourer for.",
		})
	}
}

// -----------------------------------------------------------------------------
// Constraints
// -----------------------------------------------------------------------------

// archLoop builds the closed side-view outline of a wheel arch in the XZ plane.
func archLoop(s *spec.Spec, floorZ float64) []geom.Vec3 {
	pts := s.WheelArches.OutlineHalf.Points
	cx := s.WheelArches.CentreX.Value
	loop := make([]geom.Vec3, 0, len(pts)*2)
	// Forward side, running rearward from the leading edge up to the apex.
	for i := len(pts) - 1; i >= 0; i-- {
		loop = append(loop, geom.Vec3{X: cx - pts[i].DX, Z: floorZ + pts[i].Z})
	}
	// Rear side, apex down to the trailing edge. The loop closes along the floor.
	for i := 1; i < len(pts); i++ {
		loop = append(loop, geom.Vec3{X: cx + pts[i].DX, Z: floorZ + pts[i].Z})
	}
	return loop
}

func (m *Model) addWheelArches(s *spec.Spec, floorZ float64) {
	wa := s.WheelArches
	loop := archLoop(s, floorZ)
	apex := wa.HeightAboveFloor.Value

	for _, side := range []struct {
		name string
		sign float64
	}{{"right", 1}, {"left", -1}} {
		yOuter := s.InteriorHalfWidth(wa.CentreX.Value, floorZ+apex/2) * side.sign
		yInner := yOuter - wa.IntrusionPerSide.Value*side.sign
		m.add(Part{
			Name:    "wheel_arch_" + side.name,
			Label:   "Wheel arch (" + side.name + ")",
			Group:   GroupConstraints,
			Colour:  colArch,
			Opacity: 0.9,
			Visible: true,
			Mesh:    geom.SweepY(loop, yInner, yOuter),
			Note: fmt.Sprintf("Dome, not a box: %.0fmm at the apex but only %.0fmm at 300mm forward, "+
				"and gone by %.0fmm. Intrudes %.0fmm; clear width between arches %.0fmm.",
				apex, wa.HeightAt(wa.CentreX.Value+300), wa.Length.Value/2,
				wa.IntrusionPerSide.Value, s.Interior.WidthBetweenArch.Value),
		})
	}
}

func (m *Model) addPillars(s *spec.Spec, floorZ float64) {
	p := s.Pillars
	top := floorZ + p.TopAboveFloor.Value
	for _, item := range p.Items {
		for _, side := range []struct {
			name string
			sign float64
		}{{"right", 1}, {"left", -1}} {
			yWall := s.InteriorHalfWidth(item.X.Mid(), (floorZ+top)/2) * side.sign
			yIn := yWall - p.Intrusion.Value*side.sign
			m.add(Part{
				Name:    fmt.Sprintf("pillar_%s_%s", item.Name, side.name),
				Label:   fmt.Sprintf("%s pillar (%s)", item.Name, side.name),
				Group:   GroupConstraints,
				Colour:  colPillar,
				Opacity: 0.9,
				Visible: true,
				Mesh: geom.Box(
					geom.Vec3{X: item.X[0], Y: math.Min(yIn, yWall), Z: floorZ},
					geom.Vec3{X: item.X[1], Y: math.Max(yIn, yWall), Z: top},
				),
				Note: fmt.Sprintf("Stands %.0fmm proud of the trim. %s A cabinet back that assumes a flat wall will rock on this.",
					p.Intrusion.Value, item.Note),
			})
		}
	}
}

func (m *Model) addSeatRails(s *spec.Spec, floorZ float64) {
	sr := s.SeatRails
	if !sr.Present {
		return
	}
	h := sr.Height
	if h <= 0 {
		h = 20
	}
	for i, yc := range sr.YCentres {
		side := "right"
		if yc < 0 {
			side = "left"
		}
		m.add(Part{
			Name:    fmt.Sprintf("seat_rail_%d_%s", i, side),
			Label:   "Seat rail (" + side + ")",
			Group:   GroupConstraints,
			Colour:  colRail,
			Opacity: 1,
			Visible: true,
			Mesh: geom.Box(
				geom.Vec3{X: sr.XStart, Y: yc - sr.Width/2, Z: floorZ},
				geom.Vec3{X: sr.XEnd, Y: yc + sr.Width/2, Z: floorZ + h},
			),
			Note: "Factory anchor point — bolt the build to these to keep it reversible.",
		})
	}
}

func (m *Model) addApertures(s *spec.Spec, floorZ float64) {
	rd := s.Apertures.RearDoors
	hw := rd.Width.Value / 2
	rearX := s.Interior.RearInnerX.Value
	m.add(Part{
		Name:    "aperture_rear_doors",
		Label:   "Rear door opening",
		Group:   GroupConstraints,
		Colour:  colAperture,
		Opacity: 0.3,
		Visible: true,
		Mesh: geom.Box(
			geom.Vec3{X: rearX, Y: -hw, Z: rd.SillZ.Value},
			geom.Vec3{X: rearX + 20, Y: hw, Z: rd.SillZ.Value + rd.Height.Value},
		),
		Note: fmt.Sprintf("%.0f wide x %.0f high. Everything you build has to come in through this.",
			rd.Width.Value, rd.Height.Value),
	})

	sd := s.Apertures.SlidingDoor
	sign := 1.0
	if sd.Side == "left" {
		sign = -1
	}
	x0, x1 := sd.FrontEdgeX.Value, sd.RearEdgeX()
	yWall := s.InteriorHalfWidth((x0+x1)/2, floorZ+sd.Height.Value/2) * sign
	m.add(Part{
		Name:    "aperture_sliding_door",
		Label:   "Sliding door opening",
		Group:   GroupConstraints,
		Colour:  colAperture,
		Opacity: 0.3,
		Visible: true,
		Mesh: geom.Box(
			geom.Vec3{X: x0, Y: math.Min(yWall, yWall-20*sign), Z: floorZ},
			geom.Vec3{X: x1, Y: math.Max(yWall, yWall-20*sign), Z: floorZ + sd.Height.Value},
		),
		Note: fmt.Sprintf("%s side, X %.0f to %.0f. Row 2's seatback lines up with the rear edge.",
			sd.Side, x0, x1),
	})
}

// -----------------------------------------------------------------------------
// Seating
// -----------------------------------------------------------------------------

// seatMeshes returns the cushion and the raked backrest for one seat position.
func seatMeshes(st spec.Seat, floorZ, yLo, yHi float64) (cushion, backrest geom.Mesh) {
	zc := floorZ + st.CushionTopAboveFloor.Value
	zt := floorZ + st.BackrestTopAboveFloor.Value
	crx := st.CushionRearX()
	lean := st.BackrestLean()
	t := st.BackrestThickness.Value

	cushion = geom.Box(
		geom.Vec3{X: st.XFront.Value, Y: yLo, Z: floorZ + st.UnderSeatClearHeight.Value},
		geom.Vec3{X: crx, Y: yHi, Z: zc},
	)

	// Backrest as a parallelogram in XZ, swept across the seat width.
	loop := []geom.Vec3{
		{X: crx, Z: zc},
		{X: crx + t, Z: zc},
		{X: crx + t + lean, Z: zt},
		{X: crx + lean, Z: zt},
	}
	backrest = geom.SweepY(loop, yLo, yHi)
	return
}

func (m *Model) addSeating(s *spec.Spec, floorZ float64) {
	for _, r := range s.Seating.Rows() {
		st := r.Seat
		colour, opacity := colSeat, 0.92
		if !st.Keep {
			colour, opacity = colGhost, 0.22
		}

		type slot struct {
			suffix string
			label  string
			yLo    float64
			yHi    float64
		}
		var slots []slot
		if st.IsBench() {
			hw := st.HalfWidth()
			slots = []slot{{"", "", -hw, hw}}
		} else {
			names := []string{"driver", "passenger"}
			hw := st.HalfWidth()
			for i, yc := range st.YCentres.Values {
				n := fmt.Sprintf("seat%d", i+1)
				if i < len(names) {
					n = names[i]
				}
				slots = append(slots, slot{"_" + n, " " + n, yc - hw, yc + hw})
			}
		}

		rowLabel := map[string]string{"row1": "Row 1", "row2": "Row 2", "row3": "Row 3 (removed)"}[r.Key]

		for _, sl := range slots {
			cushion, backrest := seatMeshes(*st, floorZ, sl.yLo, sl.yHi)
			m.add(Part{
				Name:    "seat_" + r.Key + sl.suffix + "_cushion",
				Label:   rowLabel + sl.label + " — cushion",
				Group:   GroupSeating,
				Colour:  colour,
				Opacity: opacity,
				Visible: st.Keep,
				Mesh:    cushion,
				Note: fmt.Sprintf("Cushion top %.0fmm above the floor, %.0fmm deep.",
					st.CushionTopAboveFloor.Value, st.CushionDepth()),
			})
			m.add(Part{
				Name:    "seat_" + r.Key + sl.suffix + "_backrest",
				Label:   rowLabel + sl.label + " — backrest",
				Group:   GroupSeating,
				Colour:  colour,
				Opacity: opacity,
				Visible: st.Keep,
				Mesh:    backrest,
				Note: fmt.Sprintf("%.0fmm thick, raked %.0f°, so the top sits %.0fmm behind the foot. "+
					"Rearmost point X=%.0f.",
					st.BackrestThickness.Value, st.BackrestRakeDeg.Value, st.BackrestLean(), st.XRear.Value),
			})
		}

		// Under-seat clear volume: real, usable, and invisible in a box model.
		if st.Keep && st.UnderSeatClearHeight.Value > 0 {
			hw := st.HalfWidth()
			yLo, yHi := -hw, hw
			if !st.IsBench() && len(st.YCentres.Values) > 0 {
				yLo, yHi = st.YCentres.Values[0]-hw, st.YCentres.Values[len(st.YCentres.Values)-1]+hw
			}
			vol := (st.CushionRearX() - st.XFront.Value) * (yHi - yLo) * st.UnderSeatClearHeight.Value / 1e6
			m.add(Part{
				Name:    "under_" + r.Key,
				Label:   rowLabel + " — space underneath",
				Group:   GroupBuild,
				Colour:  colUnder,
				Opacity: 0.3,
				Visible: r.Key == "row2",
				Mesh: geom.Box(
					geom.Vec3{X: st.XFront.Value, Y: yLo, Z: floorZ},
					geom.Vec3{X: st.CushionRearX(), Y: yHi, Z: floorZ + st.UnderSeatClearHeight.Value},
				),
				Note: fmt.Sprintf("%.0f x %.0f x %.0fmm = %.0f litres of usable volume under the seat. "+
					"A slide-out here is often the cheapest storage in the van.",
					st.CushionRearX()-st.XFront.Value, yHi-yLo, st.UnderSeatClearHeight.Value, vol),
			})
		}
	}
}

// -----------------------------------------------------------------------------
// Build volume
// -----------------------------------------------------------------------------

// buildProfileAt returns the free half-section at x: the interior section with
// the wheel arch carved out of it, as a fixed-length point list so the result
// can be lofted.
func buildProfileAt(s *spec.Spec, x, floorZ float64) []geom.Vec3 {
	const upperSamples = 6
	sec := s.SectionAt(x)
	roofZ := 0.0
	for _, p := range sec {
		roofZ = math.Max(roofZ, p.Z)
	}
	archH := s.WheelArches.HeightAt(x)
	archTopZ := floorZ + archH
	hwClear := s.Interior.WidthBetweenArch.Value / 2

	clipped := func(z float64) float64 {
		w := spec.HalfWidthAt(sec, z)
		if z < archTopZ-1e-9 {
			return math.Min(w, hwClear)
		}
		return w
	}

	out := []geom.Vec3{
		{Y: 0, Z: floorZ},
		{Y: clipped(floorZ), Z: floorZ},
		{Y: clipped(floorZ), Z: archTopZ},
		{Y: spec.HalfWidthAt(sec, archTopZ), Z: archTopZ},
	}
	for i := 1; i <= upperSamples; i++ {
		z := archTopZ + (roofZ-archTopZ)*float64(i)/float64(upperSamples)
		out = append(out, geom.Vec3{Y: spec.HalfWidthAt(sec, z), Z: z})
	}
	out = append(out, geom.Vec3{Y: 0, Z: roofZ})
	return out
}

func (m *Model) addBuildVolume(s *spec.Spec, floorZ, rearX float64) {
	x0 := s.Seating.Row2.XRear.Value
	const steps = 48
	stations := make([]geom.Station, 0, steps+1)
	for i := 0; i <= steps; i++ {
		x := x0 + (rearX-x0)*float64(i)/steps
		stations = append(stations, geom.Station{
			X:    x,
			Loop: geom.MirrorHalfProfile(buildProfileAt(s, x, floorZ)),
		})
	}
	wa := s.WheelArches
	m.add(Part{
		Name:    "build_volume",
		Label:   "Free build volume",
		Group:   GroupBuild,
		Colour:  colBuild,
		Opacity: 0.2,
		Visible: true,
		Mesh:    geom.LoftX(stations),
		Note: fmt.Sprintf("Everything actually free behind row 2: %.0fmm long, with the arch domes and "+
			"the rear taper carved out. Sampled at %.0fmm intervals so the arch shape is real, "+
			"not a %0.fmm-tall box.", rearX-x0, (rearX-x0)/steps, wa.HeightAboveFloor.Value),
	})
}

func (m *Model) addModules(s *spec.Spec, floorZ float64) {
	for _, mod := range s.Modules {
		colour := mod.Colour
		if colour == "" {
			colour = colModule
		}
		m.add(Part{
			Name:    "module_" + mod.Name,
			Label:   mod.Name,
			Group:   GroupBuild,
			Colour:  colour,
			Opacity: 1,
			Visible: true,
			Mesh: geom.Box(
				geom.Vec3{X: mod.X[0], Y: mod.Y[0], Z: floorZ + mod.ZFromFloor[0]},
				geom.Vec3{X: mod.X[1], Y: mod.Y[1], Z: floorZ + mod.ZFromFloor[1]},
			),
			Note: mod.Note,
		})
	}
}

// -----------------------------------------------------------------------------
// Metrics
// -----------------------------------------------------------------------------

func computeMetrics(s *spec.Spec, floorZ, rearX float64) Metrics {
	x0 := s.Seating.Row2.XRear.Value
	length := rearX - x0

	// Integrate the true free cross-section along the build zone.
	const xSteps, zSteps = 120, 120
	volume, floorArea := 0.0, 0.0
	dx := length / xSteps
	for i := 0; i < xSteps; i++ {
		x := x0 + (float64(i)+0.5)*dx
		sec := s.SectionAt(x)
		roofZ := 0.0
		for _, p := range sec {
			roofZ = math.Max(roofZ, p.Z)
		}
		archTopZ := floorZ + s.WheelArches.HeightAt(x)
		hwClear := s.Interior.WidthBetweenArch.Value / 2

		dz := (roofZ - floorZ) / zSteps
		for j := 0; j < zSteps; j++ {
			z := floorZ + (float64(j)+0.5)*dz
			hw := spec.HalfWidthAt(sec, z)
			if z < archTopZ {
				hw = math.Min(hw, hwClear)
			}
			volume += 2 * hw * dz * dx
		}
		hwFloor := math.Min(spec.HalfWidthAt(sec, floorZ), hwClear)
		if archTopZ <= floorZ+1e-9 {
			hwFloor = spec.HalfWidthAt(sec, floorZ)
		}
		floorArea += 2 * hwFloor * dx
	}

	archFront := s.WheelArches.CentreX.Value - s.WheelArches.Length.Value/2
	archRear := s.WheelArches.CentreX.Value + s.WheelArches.Length.Value/2
	runBefore := math.Max(0, archFront-x0)
	runAfter := math.Max(0, rearX-archRear)

	r2 := s.Seating.Row2
	underVol := 0.0
	if r2.Keep {
		underVol = (r2.CushionRearX() - r2.XFront.Value) * r2.Width.Value * r2.UnderSeatClearHeight.Value / 1e6
	}

	counts := s.Counts()
	conf := map[string]int{}
	total := 0
	for k, v := range counts {
		conf[string(k)] = v
		total += v
	}

	sd := s.Apertures.SlidingDoor
	return Metrics{
		BuildLength:        length,
		BuildWidthAtArches: s.Interior.WidthBetweenArch.Value,
		BuildWidthMax:      s.Interior.WidthMax.Value,
		BuildWidthAtRear:   2 * s.InteriorHalfWidth(rearX, floorZ+800),
		BuildHeight:        s.RoofZAt(rearX-length/2) - floorZ,
		ArchTopAboveFloor:  s.WheelArches.HeightAboveFloor.Value,
		FloorHeightGround:  floorZ,
		FloorAreaM2:        floorArea / 1e6,
		BuildVolumeM3:      volume / 1e9,
		SlidingDoorClearX:  [2]float64{sd.FrontEdgeX.Value, sd.RearEdgeX()},
		LongestFlatRun:     math.Max(runBefore, runAfter),
		UnderRow2VolumeL:   underVol,
		Confidence:         conf,
		TotalDims:          total,
	}
}

// PartsByGroup returns parts bucketed by group, groups in display order.
func (m *Model) PartsByGroup() ([]Group, map[Group][]Part) {
	order := []Group{GroupBuild, GroupConstraints, GroupSeating, GroupVehicle, GroupReference}
	byGroup := map[Group][]Part{}
	for _, p := range m.Parts {
		byGroup[p.Group] = append(byGroup[p.Group], p)
	}
	present := make([]Group, 0, len(order))
	for _, g := range order {
		if len(byGroup[g]) > 0 {
			present = append(present, g)
		}
	}
	for _, ps := range byGroup {
		sort.SliceStable(ps, func(i, j int) bool { return ps[i].Label < ps[j].Label })
	}
	return present, byGroup
}
