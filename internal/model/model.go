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

	// Pivot is the point a part turns or is positioned about. Present on
	// anything that moves; the viewer re-anchors the geometry to it.
	Pivot  *[3]float64  `json:"pivot,omitempty"`
	Motion *spec.Motion `json:"motion,omitempty"`

	// Shape and Axis say how to draw the part in something that is not a 3D
	// scene — a cylinder is a circle in one projection and a rectangle in the
	// other two, and a drawing that does not know which is a drawing of boxes.
	Shape string `json:"shape,omitempty"`
	Axis  string `json:"axis,omitempty"`

	// Follows names a part whose movement this part inherits ON TOP of its own.
	// A carcass panel follows its drawer; a drawer inside the slide-out kitchen
	// follows the kitchen and still slides sideways itself.
	Follows string `json:"follows,omitempty"`

	// Removal is which pass of the strip-out this part leaves the van in, 0 for
	// anything that is not part of the build. The viewer plays them in order,
	// which turns "is it really reversible" from a claim into something you
	// watch happen.
	Removal int `json:"removal,omitempty"`

	// Material and Kg are what this piece is and what it weighs, carried all the
	// way to the viewer so the 3D can be coloured by material instead of by a
	// palette nobody can decode.
	//
	// Without these the model looked like it was made of one thing, because
	// every module picks a decorative colour and nothing on screen says whether
	// a panel is 12 mm poplar, a spruce post, a beech slat or a steel runner.
	// "It shows only wood everywhere" was a fair reading of a picture that never
	// mentioned its materials.
	Material string  `json:"material,omitempty"`
	Kg       float64 `json:"kg,omitempty"`

	// Module is the module this piece belongs to, and Look what that module is.
	Module string `json:"module,omitempty"`
	Look   string `json:"look,omitempty"`
}

// Route is one animated path for the route body, resolved to absolute
// coordinates so the viewer never has to know where the floor is.
type Route struct {
	Name      string          `json:"name"`
	Label     string          `json:"label"`
	Part      string          `json:"part"`
	Note      string          `json:"note,omitempty"`
	Points    [][3]float64    `json:"points"`
	Notes     []string        `json:"notes,omitempty"`
	Requires  []spec.Requires `json:"requires,omitempty"`
	Gates     []spec.Gate     `json:"gates,omitempty"`
	Hide      []string        `json:"hide,omitempty"` // parts taken out of the van for this route
	LengthMM  float64         `json:"length_mm"`
	Clearance float64         `json:"clearance"`

	// TightestGate is the smallest margin between the body and any opening on
	// the route, and the opening it happens at. Negative means it does not go
	// through, however much headroom the path has.
	TightestGate  float64 `json:"tightest_gate"`
	TightestGateA string  `json:"tightest_gate_at,omitempty"`
}

// Model is the assembled van.
type Model struct {
	Spec    *spec.Spec `json:"spec"`
	Parts   []Part     `json:"parts"`
	Routes  []Route    `json:"routes,omitempty"`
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
	TailgateCoverMM    float64        `json:"tailgate_cover_mm"`
	Confidence         map[string]int `json:"confidence"`
	TotalDims          int            `json:"total_dims"`

	// FixtureSize is the carcass with the drawers and the crate taken out —
	// length, width, height of the one piece that has to come back out of the
	// rear doors. A build you cannot remove is not a reversible build.
	FixtureSize [3]float64 `json:"fixture_size"`
}

// FixtureEnvelope measures everything marked `fixture: true` as one solid.
func FixtureEnvelope(s *spec.Spec, floorZ float64) [3]float64 {
	var min, max geom.Vec3
	seen := false
	for _, m := range s.Modules {
		if !m.Fixture {
			continue
		}
		lo := geom.Vec3{X: m.X[0], Y: m.Y[0], Z: floorZ + m.ZFromFloor[0]}
		hi := geom.Vec3{X: m.X[1], Y: m.Y[1], Z: floorZ + m.ZFromFloor[1]}
		if !seen {
			min, max, seen = lo, hi, true
			continue
		}
		min = geom.Vec3{X: math.Min(min.X, lo.X), Y: math.Min(min.Y, lo.Y), Z: math.Min(min.Z, lo.Z)}
		max = geom.Vec3{X: math.Max(max.X, hi.X), Y: math.Max(max.Y, hi.Y), Z: math.Max(max.Z, hi.Z)}
	}
	if !seen {
		return [3]float64{}
	}
	return [3]float64{max.X - min.X, max.Y - min.Y, max.Z - min.Z}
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
	colRoute    = "#e0a458"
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
	m.addHardware(s, floorZ)
	m.addRoutes(s, floorZ)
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
		Name:  "aperture_rear_doors",
		Label: "Rear door opening",
		Group: GroupConstraints,
		// OFF BY DEFAULT. It is a hole, and the honest way to draw a hole is a
		// pane across it — but that pane sits in the one place you look through
		// most, right where the tailgate was, and a constraint you have to see
		// past every time is a constraint you end up hiding permanently. The
		// numbers do the work instead: `vito check` measures everything against
		// this opening whether it is drawn or not. Tick it on when you want to
		// see the shape.
		Colour:  colAperture,
		Opacity: 0.3,
		Visible: false,
		Mesh: geom.Box(
			geom.Vec3{X: rearX, Y: -hw, Z: rd.SillZ.Value},
			geom.Vec3{X: rearX + 20, Y: hw, Z: rd.SillZ.Value + rd.Height.Value},
		),
		Note: fmt.Sprintf("%.0f wide x %.0f high. Everything you build has to come in through this.",
			rd.Width.Value, rd.Height.Value),
	})

	// The tailgate is the van, not the build, but it is the only part of the van
	// that moves and it decides whether what you pull out of the back is under
	// cover. So it gets geometry and a hinge like anything else.
	if rd.Tailgate {
		back, height := s.TailgateReach()
		leafHW := hw + 100
		pivot := [3]float64{rearX + rd.LeafDepth.Value, 0, rd.HingeZ.Value}
		m.add(Part{
			Name:    "tailgate",
			Label:   "Tailgate",
			Group:   GroupVehicle,
			Colour:  colBody,
			Opacity: 0.55,
			Visible: true,
			Pivot:   &pivot,
			Mesh: geom.Box(
				geom.Vec3{X: rearX, Y: -leafHW, Z: rd.SillZ.Value},
				geom.Vec3{X: rearX + rd.LeafDepth.Value, Y: leafHW, Z: rd.HingeZ.Value},
			),
			Motion: &spec.Motion{
				Kind: "hinge", Axis: "y", Amount: -rd.OpenDeg.Value, PivotEdge: "rear-top",
				Label: "Tailgate",
				Note: fmt.Sprintf("Hinged at the roof, %.0fmm above the ground. Open at %.0f° it "+
					"reaches %.0fmm behind the rear face at %.0fmm above the ground — that is the "+
					"roof you get over whatever is pulled out of the back.",
					rd.HingeZ.Value, rd.OpenDeg.Value, back, height),
			},
			Note: fmt.Sprintf("One leaf, %.0f x %.0f, hinged at the roof. Open it covers %.0fmm "+
				"of whatever you have slid out.", 2*leafHW, rd.HingeZ.Value-rd.SillZ.Value, back),
		})
	}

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
		Visible: false, // same reason as the rear opening: it is a pane in a doorway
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
	// Folded: the SAME panel, rigidly rotated forward about its bottom-front
	// edge onto the cushion. Rotating rather than substituting a box is what
	// lets the viewer play the fold both ways and land exactly on the upright
	// geometry — and it keeps the folded volume honest, which is the volume a
	// bed platform has to clear.
	if st.Folded {
		loop = rotateXZ(loop, st.FoldHingeX(), zc, -st.FoldAngleDeg())
	}
	backrest = geom.SweepY(loop, yLo, yHi)
	return
}

// rotateXZ turns a profile about a point in the XZ plane. Positive is the
// direction the viewer's hinge motion uses, so the two cannot disagree.
func rotateXZ(loop []geom.Vec3, px, pz, deg float64) []geom.Vec3 {
	rad := deg * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	out := make([]geom.Vec3, len(loop))
	for i, v := range loop {
		dx, dz := v.X-px, v.Z-pz
		out[i] = geom.Vec3{X: px + dx*c + dz*s, Y: v.Y, Z: pz - dx*s + dz*c}
	}
	return out
}

// foldMotion describes tipping a folded backrest back up. The modelled pose is
// folded (t=0); t=1 stands it up again. The angle is 90° plus the rake, because
// the panel starts lying along -X and has to end up leaning back by the rake —
// derived, so it cannot drift out of step with the geometry.
func foldMotion(st spec.Seat, floorZ float64) (*[3]float64, *spec.Motion) {
	if !st.Folded {
		return nil, nil
	}
	pivot := [3]float64{st.FoldHingeX(), 0, floorZ + st.CushionTopAboveFloor.Value}
	up := 1.0
	return &pivot, &spec.Motion{
		Kind:   "hinge",
		Axis:   "y",
		Amount: st.FoldAngleDeg(),
		Travel: &up,
		Label:  "Row 2 backrest",
		Note: fmt.Sprintf("Hinges about X=%.0f at %.0fmm above the floor. Flat at 0° — the modelled "+
			"pose — and upright at %.0f°, which is 90 plus the %.0f° rake.",
			pivot[0], st.CushionTopAboveFloor.Value, st.FoldAngleDeg(), st.BackrestRakeDeg.Value),
	}
}

// tipMotion is the right-hand seat going forward as one piece, about its front
// feet, once its backrest is folded.
func tipMotion(s *spec.Spec, floorZ float64) (*[3]float64, *spec.Motion) {
	st := s.Seating.Row2
	pivot := [3]float64{st.XFront.Value, 0, floorZ}
	rest := 0.0
	mo := &spec.Motion{
		Kind: "hinge", Axis: "y", Amount: -st.Split.TipDeg, Travel: &rest,
		Label:    "Right seat - tip forward",
		Requires: []spec.Requires{{Part: spec.RightBackrest, At: 0}},
		Note:     st.Split.Note,
	}
	// The bed's foot end lies on this seat, so it has to be out of the way.
	for _, m := range s.Modules {
		if m.Motion != nil && m.Motion.Travel != nil && m.Motion.Kind == "hinge" &&
			m.X[0] < st.XRear.Value && m.X[1] > st.XFront.Value && m.Y[1] > st.Split.Y &&
			m.ZFromFloor[0] >= st.FoldedTopAboveFloor()-1 {
			mo.Requires = append(mo.Requires, spec.Requires{Part: "module_" + m.Name, At: *m.Motion.Travel})
		}
	}
	return &pivot, mo
}

// turnMotion is a front seat going round on its plate to face the back. The
// front of the seat goes past the door and the tall backrest through the middle
// of the van, which is the only way round that has room for both.
func turnMotion(st spec.Seat, floorZ, yCentre float64, label string) (*[3]float64, *spec.Motion) {
	pivot := [3]float64{st.SwivelX(), yCentre, floorZ}
	rest, amount := 0.0, 180.0
	if yCentre > 0 {
		amount = -180
	}
	return &pivot, &spec.Motion{
		Kind: "hinge", Axis: "z", Amount: amount, Travel: &rest,
		Label: "Turn the" + label + " seat round",
		Note: fmt.Sprintf("Slide the seat back %.0f mm, open the front door and turn it. Only when parked. "+
			"The front of the cushion swings out past the door.", st.Swivel.SlideBack),
	}
}

func backrestNote(st spec.Seat) string {
	if st.Folded {
		return fmt.Sprintf("FOLDED FLAT — %.0fmm thick, lying on the cushion, top %.0fmm above the floor. "+
			"Rearmost point X=%.0f, %.0fmm forward of where it sits upright.",
			st.BackrestThickness.Value, st.FoldedTopAboveFloor(),
			st.FoldedRearX(), st.XRear.Value-st.FoldedRearX())
	}
	return fmt.Sprintf("%.0fmm thick, raked %.0f°, so the top sits %.0fmm behind the foot. "+
		"Rearmost point X=%.0f.",
		st.BackrestThickness.Value, st.BackrestRakeDeg.Value, st.BackrestLean(), st.XRear.Value)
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
			if sp := st.Split; sp != nil && st.Keep {
				slots = []slot{{"", " (left and centre)", -hw, sp.Y}, {"_right", " right seat", sp.Y, hw}}
			}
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
			pivot, motion := foldMotion(*st, floorZ)
			var tipPivot *[3]float64
			var tip *spec.Motion
			follows := ""
			if sl.suffix == "_right" && st.Folded {
				tipPivot, tip = tipMotion(s, floorZ)
				follows = spec.RightSeat
			}
			if st.Swivel != nil && st.Keep {
				tipPivot, tip = turnMotion(*st, floorZ, (sl.yLo+sl.yHi)/2, sl.label)
				follows = "seat_" + r.Key + sl.suffix + "_cushion"
			}
			m.add(Part{
				Name:    "seat_" + r.Key + sl.suffix + "_cushion",
				Label:   rowLabel + sl.label + " — cushion",
				Group:   GroupSeating,
				Colour:  colour,
				Opacity: opacity,
				Visible: st.Keep,
				Mesh:    cushion,
				Pivot:   tipPivot,
				Motion:  tip,
				Note: fmt.Sprintf("Cushion top %.0fmm above the floor, %.0fmm deep.",
					st.CushionTopAboveFloor.Value, st.CushionDepth()),
			})
			m.add(Part{
				Name:    "seat_" + r.Key + sl.suffix + "_backrest",
				Follows: follows,
				Label:   rowLabel + sl.label + " — backrest",
				Group:   GroupSeating,
				Colour:  colour,
				Opacity: opacity,
				Visible: st.Keep,
				Mesh:    backrest,
				Note:    backrestNote(*st),
				Pivot:   pivot,
				Motion:  motion,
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
	byName := map[string]spec.Module{}
	for _, mod := range s.Modules {
		byName[mod.Name] = mod
	}
	for _, mod := range s.Modules {
		colour := mod.Colour
		if colour == "" {
			colour = colModule
		}
		// Whatever carries it, it travels with it AND keeps any motion of its own.
		follows := ""
		if host := mod.Parent + mod.MovesWith; host != "" {
			follows = "module_" + host
		}
		// Requirements name modules; parts are prefixed. Resolve once, here.
		if mod.Motion != nil && len(mod.Motion.Requires) > 0 {
			resolved := *mod.Motion
			resolved.Requires = nil
			for _, r := range mod.Motion.Requires {
				resolved.Requires = append(resolved.Requires,
					spec.Requires{Part: "module_" + r.Part, At: r.At})
			}
			mod.Motion = &resolved
		}
		var pivot *[3]float64
		if mod.Motion != nil && mod.Motion.Kind == "hinge" {
			p := mod.Motion.PivotOf(mod, floorZ)
			pivot = &p
		}
		// What it is made of. Something bought is reported as bought rather than
		// as a material: a cooler is not made of anything the cut list cares
		// about, and pretending otherwise would put it in the sheet-goods total.
		material := mod.Material
		if mod.MassKg != nil {
			material = "bought"
		}
		base := Part{
			Name:     "module_" + mod.Name,
			Label:    mod.Name,
			Group:    GroupBuild,
			Colour:   colour,
			Opacity:  1,
			Visible:  true,
			Note:     mod.Note,
			Motion:   mod.Motion,
			Pivot:    pivot,
			Follows:  follows,
			Shape:    mod.Type,
			Axis:     mod.Axis,
			Removal:  s.RemovalStageOf(mod),
			Material: material,
			Module:   mod.Name,
			Look:     mod.Look,
		}
		mat, hasMat := s.MaterialByName(mod.Material)
		solid := solidFractionOf(mod)
		if mod.MassKg != nil {
			base.Kg = *mod.MassKg
		} else if hasMat {
			base.Kg = volumeOf(mod, floorZ) * solid * mat.Density
		}
		switch mod.Type {
		case "frame":
			for i, pl := range framePanels(mod, floorZ) {
				part := base
				part.Mesh = geom.Box(pl.min, pl.max)
				part.Note = pl.note
				if hasMat {
					v := math.Abs(pl.max.X-pl.min.X) * math.Abs(pl.max.Y-pl.min.Y) *
						math.Abs(pl.max.Z-pl.min.Z) / 1e9
					part.Kg = v * solid * mat.Density
				}
				if i > 0 {
					part.Name = "module_" + mod.Name + "_" + pl.suffix
					part.Label = mod.Name + " — " + pl.label
					part.Motion, part.Pivot = nil, nil
					part.Follows = "module_" + mod.Name
				} else {
					part.Label = mod.Name + " — " + pl.label
					part.Note = mod.Note + "\n\n" + pl.note
				}
				m.add(part)
			}
			continue
		case "cylinder":
			axis := map[string]geom.Axis{"x": geom.AxisX, "y": geom.AxisY, "z": geom.AxisZ}[mod.Axis]
			span := map[string]spec.Range{"x": mod.X, "y": mod.Y, "z": mod.ZFromFloor}[mod.Axis]
			a, b := mod.CrossSpans()
			base.Mesh = geom.Cylinder(
				geom.Vec3{X: mod.X.Mid(), Y: mod.Y.Mid(), Z: floorZ + mod.ZFromFloor.Mid()},
				math.Min(a, b)/2, span.Len(), axis, 32)
			m.add(base)
			continue
		case "carcass":
		default:
			base.Mesh = geom.Box(
				geom.Vec3{X: mod.X[0], Y: mod.Y[0], Z: floorZ + mod.ZFromFloor[0]},
				geom.Vec3{X: mod.X[1], Y: mod.Y[1], Z: floorZ + mod.ZFromFloor[1]},
			)
			m.add(base)
			continue
		}
		// Drawn as the panels you would cut. The first panel keeps the module's
		// own name so anything referring to the module still finds it, and owns
		// the motion; the rest follow it.
		// Each panel carries its own mass rather than the module's. That is what
		// makes "which single piece of this is heavy" answerable by clicking it:
		// the two 1350 x 540 drawer sides are 2.9 kg each and the bottom next to
		// them is 0.7, and no palette was ever going to tell you that.
		for i, pl := range carcassPanels(mod, floorZ) {
			part := base
			part.Mesh = geom.Box(pl.min, pl.max)
			part.Note = pl.note
			if hasMat {
				v := math.Abs(pl.max.X-pl.min.X) * math.Abs(pl.max.Y-pl.min.Y) *
					math.Abs(pl.max.Z-pl.min.Z) / 1e9
				part.Kg = v * solid * mat.Density
			} else if i > 0 {
				// A bought carcass — a stove, a sink — has one catalogue mass and
				// no material to divide it by. Copying the module's Kg onto all
				// six of its panels counted a 1.5 kg stove as 9.
				part.Kg = 0
			}
			if i > 0 {
				part.Name = "module_" + mod.Name + "_" + pl.suffix
				part.Label = mod.Name + " — " + pl.label
				part.Motion, part.Pivot = nil, nil
				part.Follows = "module_" + mod.Name
			} else {
				part.Label = mod.Name + " — " + pl.label
				part.Note = mod.Note + "\n\n" + pl.note
			}
			m.add(part)
		}
	}
}

type carcassPanel struct {
	suffix, label, note string
	min, max            geom.Vec3
}

// carcassPanels turns a box into the panels you would actually cut. The point
// is not prettiness: a solid block hides whether anything fits inside it, and
// "where do the clothes go" is a question a block cannot answer.
func carcassPanels(mod spec.Module, floorZ float64) []carcassPanel {
	x0, x1 := mod.X[0], mod.X[1]
	y0, y1 := mod.Y[0], mod.Y[1]
	z0, z1 := floorZ+mod.ZFromFloor[0], floorZ+mod.ZFromFloor[1]
	// Bottom and top run the full plan; sides sit between them; ends sit
	// between the sides. Nothing overlaps, so the panel count is the cut list.
	//
	// Each face is cut from its own thickness, because a drawer is not one
	// sheet: 12 mm sides to hold the runner screws, a 6 mm bottom in a groove.
	// So the setbacks below ask each NEIGHBOUR what it is cut from rather than
	// assuming one number for the box — get that wrong and a thin bottom leaves
	// the sides floating 6 mm above where they actually land.
	//
	// An OPEN face leaves no panel, so its neighbours run out to the full
	// extent instead of stopping short of a lid that was never there. Without
	// this an open-topped drawer measures one panel thickness shallower than it
	// is, which is exactly the sort of quiet error a drawing inherits.
	off := func(face string) float64 {
		if mod.FaceOpen(face) {
			return 0
		}
		return mod.PanelThickness(face)
	}
	tb, tt := off("bottom"), off("top")
	tl, tr := off("left"), off("right")
	tf, tk := off("front"), off("rear")
	iz0, iz1 := z0+tb, z1-tt
	iy0, iy1 := y0+tl, y1-tr

	v := func(x, y, z float64) geom.Vec3 { return geom.Vec3{X: x, Y: y, Z: z} }
	var out []carcassPanel
	add := func(face, suffix, label, note string, a, b geom.Vec3) {
		if mod.FaceOpen(face) {
			return
		}
		out = append(out, carcassPanel{suffix, label, note, a, b})
	}

	inner := fmt.Sprintf("%.0f x %.0f x %.0f internal", x1-x0-tf-tk, y1-y0-tl-tr, z1-z0-tb-tt)
	add("bottom", "base", "base", t2(mod.PanelThickness("bottom"))+", "+inner,
		v(x0, y0, z0), v(x1, y1, z0+tb))
	add("top", "lid", "lid", t2(mod.PanelThickness("top")),
		v(x0, y0, z1-tt), v(x1, y1, z1))
	add("left", "side_left", "left side", t2(mod.PanelThickness("left")),
		v(x0, y0, iz0), v(x1, iy0, iz1))
	add("right", "side_right", "right side", t2(mod.PanelThickness("right")),
		v(x0, iy1, iz0), v(x1, y1, iz1))
	add("front", "end_front", "front end", t2(mod.PanelThickness("front")),
		v(x0, iy0, iz0), v(x0+tf, iy1, iz1))
	add("rear", "end_rear", "rear end", t2(mod.PanelThickness("rear")),
		v(x1-tk, iy0, iz0), v(x1, iy1, iz1))

	if mod.Divisions > 1 {
		td := mod.PanelThickness("divider")
		span := map[string]spec.Range{"x": mod.X, "y": mod.Y,
			"z": {floorZ + mod.ZFromFloor[0], floorZ + mod.ZFromFloor[1]}}[mod.DivideAxis]
		// A divider stands between the two panels facing it, so the bays are
		// measured off those two thicknesses, not off the carcass default.
		var loOff, hiOff float64
		switch mod.DivideAxis {
		case "x":
			loOff, hiOff = tf, tk
		case "y":
			loOff, hiOff = tl, tr
		case "z":
			loOff, hiOff = tb, tt
		}
		lo, hi := span[0]+loOff, span[1]-hiOff
		bay := (hi - lo - float64(mod.Divisions-1)*td) / float64(mod.Divisions)
		note := fmt.Sprintf("%d compartments of %.0fmm along %s.", mod.Divisions, bay, mod.DivideAxis)
		for i := 1; i < mod.Divisions; i++ {
			at := lo + float64(i)*bay + float64(i-1)*td
			a, b := v(x0+tf, iy0, iz0), v(x1-tk, iy1, iz1)
			switch mod.DivideAxis {
			case "x":
				a.X, b.X = at, at+td
			case "y":
				a.Y, b.Y = at, at+td
			case "z":
				a.Z, b.Z = at, at+td
			}
			out = append(out, carcassPanel{
				fmt.Sprintf("divider_%d", i), fmt.Sprintf("divider %d", i), note, a, b,
			})
		}
	}
	return out
}

func t2(t float64) string { return fmt.Sprintf("%.0fmm panel", t) }

// framePanels turns a wall into the studs and the rail you would cut. Same idea
// as carcassPanels and for the same reason: a slab cannot tell you whether it
// is a sheet of ply or five sticks and a lot of air, and this build's whole
// argument is that those weigh very different amounts.
func framePanels(mod spec.Module, floorZ float64) []carcassPanel {
	depth, thick := mod.Section[0], mod.Section[1]
	x0, x1 := mod.X[0], mod.X[1]
	y0, y1 := mod.Y[0], mod.Y[1]
	z0, z1 := floorZ+mod.ZFromFloor[0], floorZ+mod.ZFromFloor[1]
	v := func(x, y, z float64) geom.Vec3 { return geom.Vec3{X: x, Y: y, Z: z} }

	n := mod.Posts()
	// The rail caps the wall; the studs run up to it, so nothing overlaps and
	// the member count IS the cut list.
	railZ := z1 - depth
	var out []carcassPanel

	note := fmt.Sprintf("%.0f x %.0f, %d studs at %.0f centres plus the rail.",
		depth, thick, n, (x1-x0-depth)/float64(n-1))
	for i := 0; i < n; i++ {
		// Both ends flush with the wall, the rest spread evenly between them.
		at := x0 + (x1-x0-depth)*float64(i)/float64(n-1)
		out = append(out, carcassPanel{
			fmt.Sprintf("stud_%d", i+1), fmt.Sprintf("stud %d", i+1), note,
			v(at, y0, z0), v(at+depth, y1, railZ),
		})
	}
	out = append(out, carcassPanel{
		"rail", "top rail", note,
		v(x0, y0, railZ), v(x1, y1, z1),
	})
	return out
}

// addRoutes places the route body at the start of the first route and resolves
// every waypoint to absolute coordinates. The body carries a pivot so the
// viewer can turn it to face the way it is going.
func (m *Model) addRoutes(s *spec.Spec, floorZ float64) {
	r := s.Routes
	if len(r.Items) == 0 {
		return
	}
	start := r.Items[0].Waypoints[0]
	origin := [3]float64{start.X, start.Y, floorZ + start.ZFromFloor}

	b := r.Body
	colour := b.Colour
	if colour == "" {
		colour = colRoute
	}
	m.add(Part{
		Name:    "route_" + b.Name,
		Label:   b.Label,
		Group:   GroupBuild,
		Colour:  colour,
		Opacity: 0.95,
		Visible: false,
		Pivot:   &origin,
		Mesh: geom.Box(
			geom.Vec3{X: origin[0] - b.Length/2, Y: origin[1] - b.Width/2, Z: origin[2]},
			geom.Vec3{X: origin[0] + b.Length/2, Y: origin[1] + b.Width/2, Z: origin[2] + b.Height},
		),
		Note: fmt.Sprintf("%.0f x %.0f x %.0fmm. %s", b.Length, b.Width, b.Height, b.Note),
	})

	for _, it := range r.Items {
		route := Route{
			Name:  it.Name,
			Label: it.Label,
			Part:  "route_" + b.Name,
			Note:  it.Note,
		}
		for _, req := range it.Requires {
			route.Requires = append(route.Requires,
				spec.Requires{Part: spec.PartName(req.Part), At: req.At})
		}
		if it.SeatRemoved {
			route.Hide = []string{spec.RightSeat, spec.RightBackrest}
		}
		prev := geom.Vec3{}
		for i, w := range it.Waypoints {
			p := geom.Vec3{X: w.X, Y: w.Y, Z: floorZ + w.ZFromFloor}
			route.Points = append(route.Points, [3]float64{p.X, p.Y, p.Z})
			route.Notes = append(route.Notes, w.Note)
			if i > 0 {
				route.LengthMM += math.Sqrt((p.X-prev.X)*(p.X-prev.X) +
					(p.Y-prev.Y)*(p.Y-prev.Y) + (p.Z-prev.Z)*(p.Z-prev.Z))
			}
			prev = p
		}
		route.Clearance = routeHeadroom(s, it, floorZ, b.Height)
		route.Gates = it.Gates
		route.TightestGate, route.TightestGateA = tightestGate(it, b)
		m.Routes = append(m.Routes, route)
	}
}

// tightestGate is the smallest margin between the body and any opening the
// route passes through. Headroom along a path says nothing about the hole at
// the end of it.
func tightestGate(it spec.RouteItem, b spec.RouteBody) (float64, string) {
	worst, at := math.Inf(1), ""
	for _, g := range it.Gates {
		m := math.Min(g.Width-b.Width, g.Height-b.Height)
		if m < worst {
			worst, at = m, g.Name
		}
	}
	if math.IsInf(worst, 1) {
		return 0, ""
	}
	return worst, at
}

// routeHeadroom is the tightest gap between the top of the body and whatever is
// directly above it along the route. It is the number that decides whether an
// animal can actually walk the path or only a box can.
func routeHeadroom(s *spec.Spec, it spec.RouteItem, floorZ, bodyHeight float64) float64 {
	// Anything the route already declares it has to move is not an obstacle —
	// that is what declaring it was for.
	moved := map[string]bool{}
	for _, req := range it.Requires {
		moved[req.Part] = true
	}
	worst := math.Inf(1)
	for i := 0; i+1 < len(it.Waypoints); i++ {
		a, b := it.Waypoints[i], it.Waypoints[i+1]
		const steps = 12
		for k := 0; k <= steps; k++ {
			f := float64(k) / steps
			x := a.X + (b.X-a.X)*f
			y := a.Y + (b.Y-a.Y)*f
			z := a.ZFromFloor + (b.ZFromFloor-a.ZFromFloor)*f
			if z < 0 {
				continue // outside the van, nothing overhead
			}
			ceiling := math.Inf(1)
			for _, mod := range s.Modules {
				if moved[mod.Name] {
					continue
				}
				if x < mod.X[0] || x > mod.X[1] || y < mod.Y[0] || y > mod.Y[1] {
					continue
				}
				if mod.ZFromFloor[0] < z+1 {
					continue // not above us
				}
				ceiling = math.Min(ceiling, mod.ZFromFloor[0])
			}
			if math.IsInf(ceiling, 1) {
				sec := s.SectionAt(x)
				roofZ := 0.0
				for _, p := range sec {
					roofZ = math.Max(roofZ, p.Z)
				}
				ceiling = roofZ - floorZ
			}
			worst = math.Min(worst, ceiling-z-bodyHeight)
		}
	}
	if math.IsInf(worst, 1) {
		return 0
	}
	return worst
}

// -----------------------------------------------------------------------------
// Metrics
// -----------------------------------------------------------------------------

func computeMetrics(s *spec.Spec, floorZ, rearX float64) Metrics {
	tailgateCover, _ := s.TailgateReach()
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
	fixture := FixtureEnvelope(s, floorZ)
	return Metrics{
		FixtureSize:        fixture,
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
		TailgateCoverMM:    tailgateCover,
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
