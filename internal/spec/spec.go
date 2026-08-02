// Package spec loads and validates the vehicle specification.
//
// The YAML spec is the single source of truth for the whole project: the Go
// geometry builder, the exporters and the SketchUp Ruby script all read it.
// Change a number there and every output follows.
package spec

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Confidence records how much a dimension can be trusted.
type Confidence string

const (
	// Measured is an observation from the actual vehicle. It outranks
	// published data, which describes the model range rather than this van.
	Measured  Confidence = "measured"
	Published Confidence = "published"
	Derived   Confidence = "derived"
	Estimated Confidence = "estimated"
)

// Known reports whether c is a recognised confidence level.
func (c Confidence) Known() bool {
	switch c {
	case Measured, Published, Derived, Estimated:
		return true
	}
	return false
}

// Dim is a single dimension in millimetres, carrying its provenance.
type Dim struct {
	Value      float64    `yaml:"value" json:"value"`
	Confidence Confidence `yaml:"confidence" json:"confidence"`
	Note       string     `yaml:"note,omitempty" json:"note,omitempty"`

	path string
}

func (d Dim) Path() string { return d.path }

// Point is a 2D point in an interior cross-section (lateral, vertical).
type Point struct {
	Y float64 `yaml:"y" json:"y"`
	Z float64 `yaml:"z" json:"z"`
}

// ArchPoint is a point on the wheel arch side-view outline: dx forward of the
// arch centre, z above the floor surface.
type ArchPoint struct {
	DX float64 `yaml:"dx" json:"dx"`
	Z  float64 `yaml:"z" json:"z"`
}

// ShapePoint is a normalised point on the exterior body profile.
type ShapePoint struct {
	U float64 `yaml:"u" json:"u"`
	V float64 `yaml:"v" json:"v"`
}

// Range is an inclusive [min, max] pair.
type Range [2]float64

func (r Range) Len() float64       { return r[1] - r[0] }
func (r Range) Mid() float64       { return (r[0] + r[1]) / 2 }
func (r Range) Valid() bool        { return r[1] > r[0] }
func (r Range) Has(v float64) bool { return v >= r[0] && v <= r[1] }

// Overlaps reports whether two ranges intersect with more than tol of overlap.
func (r Range) Overlaps(o Range, tol float64) bool {
	return math.Min(r[1], o[1])-math.Max(r[0], o[0]) > tol
}

type Meta struct {
	Model             string `yaml:"model" json:"model"`
	Variant           string `yaml:"variant" json:"variant"`
	LengthVariant     string `yaml:"length_variant" json:"length_variant"`
	LengthVariantName string `yaml:"length_variant_name" json:"length_variant_name"`
	Drivetrain        string `yaml:"drivetrain" json:"drivetrain"`
	ModelYear         string `yaml:"model_year" json:"model_year"`
	HandOfDrive       string `yaml:"hand_of_drive" json:"hand_of_drive"`
	Units             string `yaml:"units" json:"units"`
	SpecVersion       int    `yaml:"spec_version" json:"spec_version"`
}

// -----------------------------------------------------------------------------
// Exterior
// -----------------------------------------------------------------------------

// BodyStation is the body's vertical extent and half-width at one X position.
type BodyStation struct {
	X         float64 `yaml:"x" json:"x"`
	ZBottom   float64 `yaml:"z_bottom" json:"z_bottom"`
	ZTop      float64 `yaml:"z_top" json:"z_top"`
	HalfWidth float64 `yaml:"half_width" json:"half_width"`
}

// BodyShape is the illustrative exterior silhouette.
type BodyShape struct {
	Confidence Confidence    `yaml:"confidence" json:"confidence"`
	Profile    []ShapePoint  `yaml:"profile" json:"profile"`
	Stations   []BodyStation `yaml:"stations" json:"stations"`
}

type Wheels struct {
	Confidence Confidence `yaml:"confidence" json:"confidence"`
	Note       string     `yaml:"note,omitempty" json:"note,omitempty"`
	Diameter   float64    `yaml:"diameter" json:"diameter"`
	Width      float64    `yaml:"width" json:"width"`
	YCentre    float64    `yaml:"y_centre" json:"y_centre"`
	AxleX      []float64  `yaml:"axle_x" json:"axle_x"`
}

type Exterior struct {
	LengthOverall    Dim       `yaml:"length_overall" json:"length_overall"`
	Wheelbase        Dim       `yaml:"wheelbase" json:"wheelbase"`
	FrontOverhang    Dim       `yaml:"front_overhang" json:"front_overhang"`
	RearOverhang     Dim       `yaml:"rear_overhang" json:"rear_overhang"`
	WidthExclMirrors Dim       `yaml:"width_excl_mirrors" json:"width_excl_mirrors"`
	WidthInclMirrors Dim       `yaml:"width_incl_mirrors" json:"width_incl_mirrors"`
	HeightOverall    Dim       `yaml:"height_overall" json:"height_overall"`
	TrackRear        Dim       `yaml:"track_rear" json:"track_rear"`
	Shape            BodyShape `yaml:"shape" json:"shape"`
	Wheels           Wheels    `yaml:"wheels" json:"wheels"`
}

// -----------------------------------------------------------------------------
// Interior
// -----------------------------------------------------------------------------

// Station is one interior cross-section at a longitudinal position.
type Station struct {
	X      float64 `yaml:"x" json:"x"`
	Points []Point `yaml:"points" json:"points"`
}

// Sections is the lofted interior envelope.
type Sections struct {
	Confidence Confidence `yaml:"confidence" json:"confidence"`
	Note       string     `yaml:"note,omitempty" json:"note,omitempty"`
	Landmarks  []string   `yaml:"landmarks" json:"landmarks"`
	Stations   []Station  `yaml:"stations" json:"stations"`
}

type Interior struct {
	FloorTopZ         Dim      `yaml:"floor_top_z" json:"floor_top_z"`
	HeightMax         Dim      `yaml:"height_max" json:"height_max"`
	WidthMax          Dim      `yaml:"width_max" json:"width_max"`
	WidthBetweenArch  Dim      `yaml:"width_between_arches" json:"width_between_arches"`
	RearInnerX        Dim      `yaml:"rear_inner_x" json:"rear_inner_x"`
	RearBodyThickness Dim      `yaml:"rear_body_thickness" json:"rear_body_thickness"`
	Sections          Sections `yaml:"sections" json:"sections"`
}

// -----------------------------------------------------------------------------
// Wheel arches
// -----------------------------------------------------------------------------

// ArchOutline is the side-view dome profile of a wheel arch.
type ArchOutline struct {
	Confidence Confidence  `yaml:"confidence" json:"confidence"`
	Note       string      `yaml:"note,omitempty" json:"note,omitempty"`
	Points     []ArchPoint `yaml:"points" json:"points"`
}

type WheelArches struct {
	IntrusionPerSide Dim         `yaml:"intrusion_per_side" json:"intrusion_per_side"`
	CentreX          Dim         `yaml:"centre_x" json:"centre_x"`
	HeightAboveFloor Dim         `yaml:"height_above_floor" json:"height_above_floor"`
	Length           Dim         `yaml:"length" json:"length"`
	OutlineHalf      ArchOutline `yaml:"outline_half" json:"outline_half"`
}

// HeightAt returns the arch height above the floor at absolute position x,
// interpolated along the outline. Returns 0 outside the arch.
//
// This is the whole point of modelling the arch as a dome: a box says the arch
// is 310mm tall for its entire 900mm length, so a 250mm platform must span all
// of it. In reality the arch has already fallen to 250mm by 350mm from the
// apex, so that platform clears far more floor than a box model admits.
func (w WheelArches) HeightAt(x float64) float64 {
	dx := math.Abs(x - w.CentreX.Value)
	pts := w.OutlineHalf.Points
	if len(pts) == 0 {
		return 0
	}
	if dx >= pts[len(pts)-1].DX {
		return 0
	}
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		if dx < a.DX || dx > b.DX {
			continue
		}
		if b.DX-a.DX < 1e-9 {
			return math.Max(a.Z, b.Z)
		}
		t := (dx - a.DX) / (b.DX - a.DX)
		return a.Z + t*(b.Z-a.Z)
	}
	return 0
}

// -----------------------------------------------------------------------------
// Apertures, pillars, windows
// -----------------------------------------------------------------------------

type RearDoors struct {
	// Tailgate: one leaf hinged at the roof rather than two barn doors. It
	// matters more than it sounds — open, it is a roof over whatever you have
	// pulled out of the back.
	Tailgate  bool `yaml:"tailgate" json:"tailgate"`
	HingeZ    Dim  `yaml:"hinge_z,omitempty" json:"hinge_z,omitempty"`
	OpenDeg   Dim  `yaml:"open_deg,omitempty" json:"open_deg,omitempty"`
	LeafDepth Dim  `yaml:"leaf_depth,omitempty" json:"leaf_depth,omitempty"`

	Width  Dim `yaml:"width" json:"width"`
	Height Dim `yaml:"height" json:"height"`
	SillZ  Dim `yaml:"sill_z" json:"sill_z"`
}

type SlidingDoor struct {
	Side       string `yaml:"side" json:"side"`
	Width      Dim    `yaml:"width" json:"width"`
	Height     Dim    `yaml:"height" json:"height"`
	FrontEdgeX Dim    `yaml:"front_edge_x" json:"front_edge_x"`
}

// RearEdgeX is where the sliding door aperture ends.
func (s SlidingDoor) RearEdgeX() float64 { return s.FrontEdgeX.Value + s.Width.Value }

type Apertures struct {
	RearDoors   RearDoors   `yaml:"rear_doors" json:"rear_doors"`
	SlidingDoor SlidingDoor `yaml:"sliding_door" json:"sliding_door"`
}

type PillarItem struct {
	Name string `yaml:"name" json:"name"`
	X    Range  `yaml:"x" json:"x"`
	Note string `yaml:"note,omitempty" json:"note,omitempty"`
}

type Pillars struct {
	Confidence    Confidence   `yaml:"confidence" json:"confidence"`
	Intrusion     Dim          `yaml:"intrusion" json:"intrusion"`
	TopAboveFloor Dim          `yaml:"top_above_floor" json:"top_above_floor"`
	Items         []PillarItem `yaml:"items" json:"items"`
}

type WindowItem struct {
	Name       string `yaml:"name" json:"name"`
	Side       string `yaml:"side" json:"side"`
	X          Range  `yaml:"x" json:"x"`
	ZFromFloor Range  `yaml:"z_from_floor" json:"z_from_floor"`
}

type Windows struct {
	Confidence Confidence   `yaml:"confidence" json:"confidence"`
	Note       string       `yaml:"note,omitempty" json:"note,omitempty"`
	Items      []WindowItem `yaml:"items" json:"items"`
}

// -----------------------------------------------------------------------------
// Seating
// -----------------------------------------------------------------------------

// YCentres is a list of lateral seat centres with its own confidence.
type YCentres struct {
	Confidence Confidence `yaml:"confidence" json:"confidence"`
	Values     []float64  `yaml:"values" json:"values"`
}

// Seat is one row, modelled as cushion plus raked backrest rather than a single
// block. The space under a bench is usable volume and the space in front of a
// raked backrest is not; one box gets both wrong.
type Seat struct {
	Keep      bool `yaml:"keep" json:"keep"`
	Removable bool `yaml:"removable" json:"removable"`

	XFront                Dim `yaml:"x_front" json:"x_front"`
	XRear                 Dim `yaml:"x_rear" json:"x_rear"`
	CushionTopAboveFloor  Dim `yaml:"cushion_top_above_floor" json:"cushion_top_above_floor"`
	BackrestTopAboveFloor Dim `yaml:"backrest_top_above_floor" json:"backrest_top_above_floor"`
	BackrestThickness     Dim `yaml:"backrest_thickness" json:"backrest_thickness"`
	BackrestRakeDeg       Dim `yaml:"backrest_rake_deg" json:"backrest_rake_deg"`
	UnderSeatClearHeight  Dim `yaml:"under_seat_clear_height" json:"under_seat_clear_height"`

	// Folded means the backrest is tumbled forward onto the cushion. A folded row
	// occupies a low flat box instead of a raked backrest, which is the whole
	// point of a fold-flat bench: it is what you build a bed over.
	Folded bool `yaml:"folded,omitempty" json:"folded"`

	// Bench rows use Width; row 1 uses SeatWidth with YCentres.
	Width     Dim      `yaml:"width" json:"width"`
	SeatWidth Dim      `yaml:"seat_width" json:"seat_width"`
	YCentres  YCentres `yaml:"y_centres" json:"y_centres"`

	Note string `yaml:"note,omitempty" json:"note,omitempty"`
}

// IsBench reports whether this row is a single full-width bench.
func (s Seat) IsBench() bool { return len(s.YCentres.Values) == 0 }

// BackrestLean is how far the top of the backrest sits behind its bottom.
func (s Seat) BackrestLean() float64 {
	h := s.BackrestTopAboveFloor.Value - s.CushionTopAboveFloor.Value
	return h * math.Tan(s.BackrestRakeDeg.Value*math.Pi/180)
}

// CushionRearX is where the cushion meets the foot of the backrest. Computed
// rather than stored, so the rake, the backrest thickness and the seat's
// rearmost point can never contradict each other in the spec.
func (s Seat) CushionRearX() float64 {
	return s.XRear.Value - s.BackrestThickness.Value - s.BackrestLean()
}

// CushionDepth is the usable seat-base depth.
func (s Seat) CushionDepth() float64 { return s.CushionRearX() - s.XFront.Value }

// BackrestPanelLength is the backrest measured along its own face — how far
// forward it reaches once it is folded flat.
func (s Seat) BackrestPanelLength() float64 {
	h := s.BackrestTopAboveFloor.Value - s.CushionTopAboveFloor.Value
	return h / math.Cos(s.BackrestRakeDeg.Value*math.Pi/180)
}

// The fold is a RIGID ROTATION of the upright backrest about the bottom-front
// edge of the panel, which is the only hinge a forward fold can have — hinging
// at the rear edge would drive the panel through its own cushion. Everything
// below falls out of that one decision, so the folded pose and the upright pose
// can never contradict each other and the viewer's animation is exact rather
// than approximately right.

// FoldHingeX is the longitudinal position of the hinge line.
func (s Seat) FoldHingeX() float64 { return s.CushionRearX() }

// FoldAngleDeg is how far the panel swings from upright to flat: 90° plus the
// rake it was already leaning at.
func (s Seat) FoldAngleDeg() float64 { return 90 + s.BackrestRakeDeg.Value }

func (s Seat) rakeRad() float64 { return s.BackrestRakeDeg.Value * math.Pi / 180 }

// FoldedTopAboveFloor is the height of a folded row: the backrest lying on the
// cushion. DERIVED, not stored — a panel lying flat is thickness × cos(rake)
// tall, not thickness, and storing a guess would only let the two drift apart.
func (s Seat) FoldedTopAboveFloor() float64 {
	return s.CushionTopAboveFloor.Value + s.BackrestThickness.Value*math.Cos(s.rakeRad())
}

// FoldedRearX is the rearmost point of a folded row — the hinge itself.
// Folding therefore buys back the backrest thickness AND the lean, all of which
// the upright x_rear was hiding.
func (s Seat) FoldedRearX() float64 { return s.FoldHingeX() }

// FoldedFrontX is how far forward the folded panel reaches.
func (s Seat) FoldedFrontX() float64 {
	return s.FoldHingeX() - (s.BackrestPanelLength() + s.BackrestThickness.Value*math.Sin(s.rakeRad()))
}

// OccupiedRearX is the rearmost point of the seat in its CURRENT state.
func (s Seat) OccupiedRearX() float64 {
	if s.Folded {
		return s.FoldedRearX()
	}
	return s.XRear.Value
}

// OccupiedFrontX is the foremost point of the seat in its current state.
func (s Seat) OccupiedFrontX() float64 {
	if s.Folded {
		return s.FoldedFrontX()
	}
	return s.XFront.Value
}

// RearFaceAt is the seat's rearmost point at one height above the floor. A
// raked backrest is not a box: at 585 above the floor row 2's rear face is
// 138mm forward of its own x_rear. Checking a build against the bounding box
// instead throws that away, and it is exactly the space a bed platform needs.
//
// Below the cushion top it returns the backrest foot rather than the cushion
// rear — conservative, because that is where the seat frame lives.
func (s Seat) RearFaceAt(zFromFloor float64) float64 {
	if s.Folded {
		return s.FoldedRearX()
	}
	zc := s.CushionTopAboveFloor.Value
	zt := s.BackrestTopAboveFloor.Value
	foot := s.CushionRearX() + s.BackrestThickness.Value
	switch {
	case zFromFloor <= zc:
		return foot
	case zFromFloor >= zt:
		return s.XRear.Value
	default:
		return foot + s.BackrestLean()*(zFromFloor-zc)/(zt-zc)
	}
}

// OccupiedTopAboveFloor is how high the seat reaches in its current state.
func (s Seat) OccupiedTopAboveFloor() float64 {
	if s.Folded {
		return s.FoldedTopAboveFloor()
	}
	return s.BackrestTopAboveFloor.Value
}

// HalfWidth is the seat's half-width, whichever way the row is specified.
func (s Seat) HalfWidth() float64 {
	if s.IsBench() {
		return s.Width.Value / 2
	}
	return s.SeatWidth.Value / 2
}

type Seating struct {
	Row1 Seat `yaml:"row1" json:"row1"`
	Row2 Seat `yaml:"row2" json:"row2"`
	Row3 Seat `yaml:"row3" json:"row3"`
}

// Rows returns the rows in order with their keys.
func (s *Seating) Rows() []struct {
	Key  string
	Seat *Seat
} {
	return []struct {
		Key  string
		Seat *Seat
	}{
		{"row1", &s.Row1}, {"row2", &s.Row2}, {"row3", &s.Row3},
	}
}

type SeatRails struct {
	Present    bool       `yaml:"present" json:"present"`
	Confidence Confidence `yaml:"confidence" json:"confidence"`
	Note       string     `yaml:"note,omitempty" json:"note,omitempty"`
	YCentres   []float64  `yaml:"y_centres" json:"y_centres"`
	XStart     float64    `yaml:"x_start" json:"x_start"`
	XEnd       float64    `yaml:"x_end" json:"x_end"`
	Width      float64    `yaml:"width" json:"width"`
	Height     float64    `yaml:"height" json:"height"`
}

// Module is a piece of the conversion build.
type Module struct {
	Name       string  `yaml:"name" json:"name"`
	Type       string  `yaml:"type" json:"type"`
	X          Range   `yaml:"x" json:"x"`
	Y          Range   `yaml:"y" json:"y"`
	ZFromFloor Range   `yaml:"z_from_floor" json:"z_from_floor"`
	Colour     string  `yaml:"colour" json:"colour"`
	Note       string  `yaml:"note,omitempty" json:"note,omitempty"`
	Motion     *Motion `yaml:"motion,omitempty" json:"motion,omitempty"`

	// Parent makes this module a fitting INSIDE another one — a divider, a
	// shelf, a sink. It must stay inside its parent, and it moves with it, so
	// pulling a drawer out brings its contents with it instead of leaving them
	// hanging in mid-air. A fitting may still have a motion of its own; the two
	// compose, which is how a side drawer inside a slide-out kitchen works.
	Parent string `yaml:"parent,omitempty" json:"parent,omitempty"`

	// MovesWith is the weaker relationship: this travels with the named module
	// but makes no claim to be inside it. A tap standing ON the worktop moves
	// with the galley; it is not in it, and checking containment would be wrong.
	MovesWith string `yaml:"moves_with,omitempty" json:"moves_with,omitempty"`

	// --- type: carcass ------------------------------------------------------
	// A carcass is drawn as the panels you would actually cut rather than as a
	// solid block, so the compartments are visible holes you could put
	// something in. Clearance checking still uses the outer box.
	Thickness  float64  `yaml:"thickness,omitempty" json:"thickness,omitempty"`
	Open       []string `yaml:"open,omitempty" json:"open,omitempty"` // faces to leave off
	Divisions  int      `yaml:"divisions,omitempty" json:"divisions,omitempty"`
	DivideAxis string   `yaml:"divide_axis,omitempty" json:"divide_axis,omitempty"`

	// --- type: cylinder -----------------------------------------------------
	// Inscribed in the module's box, so the box stays the honest envelope and
	// the clearance checker needs to know nothing about round things.
	Axis string `yaml:"axis,omitempty" json:"axis,omitempty"`
}

// IsCarcass reports whether this module is drawn as panels rather than a solid.
func (m Module) IsCarcass() bool { return m.Type == "carcass" }

// FaceOpen reports whether a named face is left off.
func (m Module) FaceOpen(face string) bool {
	for _, f := range m.Open {
		if f == face {
			return true
		}
	}
	return false
}

// Motion is how a part moves in the viewer. Static geometry cannot answer
// "does that drawer actually clear the door" — you have to watch it move.
//
// The part's modelled pose is ALWAYS the rest state (t=0). Amount is where it
// gets to at t=1: millimetres along Axis for a slide, degrees about Axis for a
// hinge. A hinge turns about the part's Pivot, which the model computes.
type Motion struct {
	Kind   string  `yaml:"kind" json:"kind"`     // slide | lift | hinge
	Axis   string  `yaml:"axis" json:"axis"`     // x | y | z
	Amount float64 `yaml:"amount" json:"amount"` // mm for slide, degrees for hinge
	Label  string  `yaml:"label,omitempty" json:"label,omitempty"`
	Note   string  `yaml:"note,omitempty" json:"note,omitempty"`

	// PivotEdge names the edge of the module a hinge turns about. Which pair of
	// words is legal depends on the axis, because an edge has to run ALONG it:
	//   y : <front|rear>-<bottom|top>   a lid or a flap
	//   x : <left|right>-<bottom|top>   a lid hinged the other way
	//   z : <front|rear>-<left|right>   a door, hinged on a vertical corner
	// Derived from the module's own box rather than given as a point, so it
	// cannot drift when the box moves.
	PivotEdge string `yaml:"pivot_edge,omitempty" json:"pivot_edge,omitempty"`

	// PivotOffset shifts the hinge line off that edge. Real hinges are offset —
	// a piano hinge sits on its knuckle, not on the arris — and a panel folding
	// onto a stack hinges about the top of what is already there.
	PivotOffset [3]float64 `yaml:"pivot_offset,omitempty" json:"pivot_offset,omitempty"`

	// Requires names other parts that have to move out of the way first, with
	// where they have to get to. A hatch in the bed cannot open until the
	// mattress over it has folded and shifted; saying so here means the button
	// does the whole job instead of leaving you to remember the order.
	Requires []Requires `yaml:"requires,omitempty" json:"requires,omitempty"`

	// Travel is where this part has to be for the van to be driven with the
	// seats up: 0 = as modelled, 1 = fully moved. Absent means it does not
	// care. This is what makes "can it go back to stock" a button rather than
	// a thing you have to remember.
	Travel *float64 `yaml:"travel,omitempty" json:"travel,omitempty"`
}

// -----------------------------------------------------------------------------
// Routes — a body walking a path through the build.
// -----------------------------------------------------------------------------

// Routes is a moving body plus the paths it takes. It exists because the only
// honest way to check "can the dog get out of there" is to drive a dog-sized
// solid along the route and watch what it hits.
type Routes struct {
	Confidence Confidence  `yaml:"confidence" json:"confidence"`
	Note       string      `yaml:"note,omitempty" json:"note,omitempty"`
	Body       RouteBody   `yaml:"body" json:"body"`
	Items      []RouteItem `yaml:"items" json:"items"`
}

// RouteBody is the solid that walks the route, given as its bounding size. The
// reference point is the centre in X and Y and the UNDERSIDE in Z — its feet.
type RouteBody struct {
	Name   string  `yaml:"name" json:"name"`
	Label  string  `yaml:"label" json:"label"`
	Length float64 `yaml:"length" json:"length"`
	Width  float64 `yaml:"width" json:"width"`
	Height float64 `yaml:"height" json:"height"`
	Colour string  `yaml:"colour,omitempty" json:"colour,omitempty"`
	Note   string  `yaml:"note,omitempty" json:"note,omitempty"`
}

type RouteItem struct {
	Name      string     `yaml:"name" json:"name"`
	Label     string     `yaml:"label" json:"label"`
	Note      string     `yaml:"note,omitempty" json:"note,omitempty"`
	Waypoints []Waypoint `yaml:"waypoints" json:"waypoints"`
	Requires  []Requires `yaml:"requires,omitempty" json:"requires,omitempty"`

	// Gates are the openings the route passes through. Headroom along a path
	// says nothing about the hole at the end of it — a crate 580 tall has a
	// door only 430 tall, and that is the number that decides whether the
	// animal can actually get out.
	Gates []Gate `yaml:"gates,omitempty" json:"gates,omitempty"`
}

// Gate is a rectangular opening on a route.
type Gate struct {
	Name   string  `yaml:"name" json:"name"`
	Width  float64 `yaml:"width" json:"width"`
	Height float64 `yaml:"height" json:"height"`
	Note   string  `yaml:"note,omitempty" json:"note,omitempty"`
}

// Requires is a part that has to be moved out of the way first. The viewer
// plays these before the body sets off, which is the point: it shows you the
// dependency instead of letting you forget it.
type Requires struct {
	Part string  `yaml:"part" json:"part"`
	At   float64 `yaml:"at" json:"at"` // motion position 0..1
}

// Waypoint is a point on a route. ZFromFloor may be negative — the ground is
// 535mm below the floor, and getting down there is most of the question.
type Waypoint struct {
	X          float64 `yaml:"x" json:"x"`
	Y          float64 `yaml:"y" json:"y"`
	ZFromFloor float64 `yaml:"z_from_floor" json:"z_from_floor"`
	Note       string  `yaml:"note,omitempty" json:"note,omitempty"`
}

// Spec is the complete vehicle specification.
type Spec struct {
	Meta        Meta        `yaml:"meta" json:"meta"`
	Exterior    Exterior    `yaml:"exterior" json:"exterior"`
	Interior    Interior    `yaml:"interior" json:"interior"`
	WheelArches WheelArches `yaml:"wheel_arches" json:"wheel_arches"`
	Apertures   Apertures   `yaml:"apertures" json:"apertures"`
	Pillars     Pillars     `yaml:"pillars" json:"pillars"`
	Windows     Windows     `yaml:"windows" json:"windows"`
	Seating     Seating     `yaml:"seating" json:"seating"`
	SeatRails   SeatRails   `yaml:"seat_rails" json:"seat_rails"`
	Modules     []Module    `yaml:"modules" json:"modules"`
	Routes      Routes      `yaml:"routes" json:"routes"`

	SourcePath string `yaml:"-" json:"source_path"`
}

// Load reads and validates a spec file.
func Load(path string) (*Spec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read spec: %w", err)
	}
	var s Spec
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("parse spec %s: %w", path, err)
	}
	s.SourcePath = path
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("invalid spec %s: %w", path, err)
	}
	return &s, nil
}

// dims walks every Dim in the spec, tagging each with its dotted path.
func (s *Spec) dims() []*Dim {
	out := []*Dim{}
	add := func(path string, d *Dim) {
		d.path = path
		out = append(out, d)
	}
	add("exterior.length_overall", &s.Exterior.LengthOverall)
	add("exterior.wheelbase", &s.Exterior.Wheelbase)
	add("exterior.front_overhang", &s.Exterior.FrontOverhang)
	add("exterior.rear_overhang", &s.Exterior.RearOverhang)
	add("exterior.width_excl_mirrors", &s.Exterior.WidthExclMirrors)
	add("exterior.width_incl_mirrors", &s.Exterior.WidthInclMirrors)
	add("exterior.height_overall", &s.Exterior.HeightOverall)
	add("exterior.track_rear", &s.Exterior.TrackRear)

	add("interior.floor_top_z", &s.Interior.FloorTopZ)
	add("interior.height_max", &s.Interior.HeightMax)
	add("interior.width_max", &s.Interior.WidthMax)
	add("interior.width_between_arches", &s.Interior.WidthBetweenArch)
	add("interior.rear_inner_x", &s.Interior.RearInnerX)
	add("interior.rear_body_thickness", &s.Interior.RearBodyThickness)

	add("wheel_arches.intrusion_per_side", &s.WheelArches.IntrusionPerSide)
	add("wheel_arches.centre_x", &s.WheelArches.CentreX)
	add("wheel_arches.height_above_floor", &s.WheelArches.HeightAboveFloor)
	add("wheel_arches.length", &s.WheelArches.Length)

	add("apertures.rear_doors.width", &s.Apertures.RearDoors.Width)
	add("apertures.rear_doors.height", &s.Apertures.RearDoors.Height)
	add("apertures.rear_doors.sill_z", &s.Apertures.RearDoors.SillZ)
	if s.Apertures.RearDoors.Tailgate {
		add("apertures.rear_doors.hinge_z", &s.Apertures.RearDoors.HingeZ)
		add("apertures.rear_doors.open_deg", &s.Apertures.RearDoors.OpenDeg)
		add("apertures.rear_doors.leaf_depth", &s.Apertures.RearDoors.LeafDepth)
	}
	add("apertures.sliding_door.width", &s.Apertures.SlidingDoor.Width)
	add("apertures.sliding_door.height", &s.Apertures.SlidingDoor.Height)
	add("apertures.sliding_door.front_edge_x", &s.Apertures.SlidingDoor.FrontEdgeX)

	add("pillars.intrusion", &s.Pillars.Intrusion)
	add("pillars.top_above_floor", &s.Pillars.TopAboveFloor)

	for _, r := range s.Seating.Rows() {
		p := "seating." + r.Key + "."
		add(p+"x_front", &r.Seat.XFront)
		add(p+"x_rear", &r.Seat.XRear)
		add(p+"cushion_top_above_floor", &r.Seat.CushionTopAboveFloor)
		add(p+"backrest_top_above_floor", &r.Seat.BackrestTopAboveFloor)
		add(p+"backrest_thickness", &r.Seat.BackrestThickness)
		add(p+"backrest_rake_deg", &r.Seat.BackrestRakeDeg)
		add(p+"under_seat_clear_height", &r.Seat.UnderSeatClearHeight)
		if r.Seat.IsBench() {
			add(p+"width", &r.Seat.Width)
		} else {
			add(p+"seat_width", &r.Seat.SeatWidth)
		}
	}
	return out
}

// Validate checks internal consistency. It catches the mistakes that produce a
// model which looks fine but is quietly wrong.
func (s *Spec) Validate() error {
	for _, d := range s.dims() {
		if d.Value <= 0 {
			return fmt.Errorf("%s: must be > 0, got %g", d.path, d.Value)
		}
		if d.Confidence == "" {
			return fmt.Errorf("%s: missing confidence", d.path)
		}
		if !d.Confidence.Known() {
			return fmt.Errorf("%s: unknown confidence %q (want measured, published, derived or estimated)",
				d.path, d.Confidence)
		}
	}

	if err := s.validateExterior(); err != nil {
		return err
	}
	if err := s.validateInterior(); err != nil {
		return err
	}
	if err := s.validateArches(); err != nil {
		return err
	}
	if err := s.validateSeating(); err != nil {
		return err
	}
	if err := s.validateModules(); err != nil {
		return err
	}
	return s.validateRoutes()
}

func (s *Spec) validateExterior() error {
	e := s.Exterior
	got := e.Wheelbase.Value + e.FrontOverhang.Value + e.RearOverhang.Value
	if math.Abs(got-e.LengthOverall.Value) > 1 {
		return fmt.Errorf("exterior: wheelbase+overhangs = %g but length_overall = %g", got, e.LengthOverall.Value)
	}

	sh := e.Shape
	if len(sh.Profile) < 3 {
		return fmt.Errorf("exterior.shape.profile: need at least 3 points, got %d", len(sh.Profile))
	}
	if sh.Profile[0].U != 0 || sh.Profile[len(sh.Profile)-1].U != 0 {
		return fmt.Errorf("exterior.shape.profile: must start and end on the centreline (u=0)")
	}
	for i, p := range sh.Profile {
		if p.U < 0 || p.U > 1 || p.V < 0 || p.V > 1 {
			return fmt.Errorf("exterior.shape.profile[%d]: u and v must be in 0..1, got u=%g v=%g", i, p.U, p.V)
		}
	}
	if len(sh.Stations) < 2 {
		return fmt.Errorf("exterior.shape.stations: need at least 2, got %d", len(sh.Stations))
	}
	prevX := math.Inf(-1)
	maxHW, maxTop := 0.0, 0.0
	for i, st := range sh.Stations {
		if st.X <= prevX {
			return fmt.Errorf("exterior.shape.stations[%d]: x=%g must increase (previous %g)", i, st.X, prevX)
		}
		prevX = st.X
		if st.ZTop <= st.ZBottom {
			return fmt.Errorf("exterior.shape.stations[%d]: z_top %g must exceed z_bottom %g", i, st.ZTop, st.ZBottom)
		}
		if st.HalfWidth <= 0 {
			return fmt.Errorf("exterior.shape.stations[%d]: half_width must be > 0", i)
		}
		maxHW = math.Max(maxHW, st.HalfWidth)
		maxTop = math.Max(maxTop, st.ZTop)
	}
	first, last := sh.Stations[0].X, sh.Stations[len(sh.Stations)-1].X
	if math.Abs(first-(-e.FrontOverhang.Value)) > 30 {
		return fmt.Errorf("exterior.shape: first station x=%g should be at the front bumper %g",
			first, -e.FrontOverhang.Value)
	}
	wantRear := e.Wheelbase.Value + e.RearOverhang.Value
	if math.Abs(last-wantRear) > 30 {
		return fmt.Errorf("exterior.shape: last station x=%g should be at the rear bumper %g", last, wantRear)
	}
	if math.Abs(maxHW*2-e.WidthExclMirrors.Value) > 20 {
		return fmt.Errorf("exterior.shape: widest station is %g wide but width_excl_mirrors is %g",
			maxHW*2, e.WidthExclMirrors.Value)
	}
	if math.Abs(maxTop-e.HeightOverall.Value) > 20 {
		return fmt.Errorf("exterior.shape: tallest station is %g but height_overall is %g",
			maxTop, e.HeightOverall.Value)
	}

	w := e.Wheels
	if w.Diameter <= 0 || w.Width <= 0 || w.YCentre <= 0 {
		return fmt.Errorf("exterior.wheels: diameter, width and y_centre must all be > 0")
	}
	if len(w.AxleX) == 0 {
		return fmt.Errorf("exterior.wheels.axle_x: at least one axle required")
	}
	return nil
}

func (s *Spec) validateInterior() error {
	in := s.Interior
	e := s.Exterior
	roofZ := in.FloorTopZ.Value + in.HeightMax.Value
	if roofZ > e.HeightOverall.Value {
		return fmt.Errorf("interior: floor_top_z+height_max = %g exceeds exterior height %g "+
			"(the roof would poke through the bodywork)", roofZ, e.HeightOverall.Value)
	}
	if in.WidthMax.Value > e.WidthExclMirrors.Value {
		return fmt.Errorf("interior: width_max %g exceeds exterior width %g", in.WidthMax.Value, e.WidthExclMirrors.Value)
	}
	if in.WidthBetweenArch.Value >= in.WidthMax.Value {
		return fmt.Errorf("interior: width_between_arches %g must be less than width_max %g",
			in.WidthBetweenArch.Value, in.WidthMax.Value)
	}

	sec := in.Sections
	if len(sec.Stations) < 2 {
		return fmt.Errorf("interior.sections: need at least 2 stations, got %d", len(sec.Stations))
	}
	n := len(sec.Stations[0].Points)
	if n < 3 {
		return fmt.Errorf("interior.sections: each station needs at least 3 points, got %d", n)
	}
	if len(sec.Landmarks) > 0 && len(sec.Landmarks) != n {
		return fmt.Errorf("interior.sections: %d landmarks named but stations have %d points",
			len(sec.Landmarks), n)
	}

	prevX := math.Inf(-1)
	widest, tallest := 0.0, 0.0
	for i, st := range sec.Stations {
		if len(st.Points) != n {
			return fmt.Errorf("interior.sections.stations[%d] (x=%g): has %d points, but station 0 has %d — "+
				"the loft connects points index to index, so every station must have the same landmarks",
				i, st.X, len(st.Points), n)
		}
		if st.X <= prevX {
			return fmt.Errorf("interior.sections.stations[%d]: x=%g must increase (previous %g)", i, st.X, prevX)
		}
		prevX = st.X
		if st.Points[0].Y != 0 || st.Points[n-1].Y != 0 {
			return fmt.Errorf("interior.sections.stations[%d] (x=%g): must start and end on the centreline (y=0)", i, st.X)
		}
		for j, p := range st.Points {
			if p.Y < 0 {
				return fmt.Errorf("interior.sections.stations[%d].points[%d]: y must be >= 0 (half-section), got %g", i, j, p.Y)
			}
			if p.Z < in.FloorTopZ.Value-1 || p.Z > roofZ+1 {
				return fmt.Errorf("interior.sections.stations[%d].points[%d]: z=%g outside floor..roof %g..%g",
					i, j, p.Z, in.FloorTopZ.Value, roofZ)
			}
			widest = math.Max(widest, p.Y)
			tallest = math.Max(tallest, p.Z)
		}
	}
	if math.Abs(widest*2-in.WidthMax.Value) > 10 {
		return fmt.Errorf("interior: widest section point gives %g but width_max says %g — "+
			"the sections and the reference dimension disagree", widest*2, in.WidthMax.Value)
	}
	if math.Abs((tallest-in.FloorTopZ.Value)-in.HeightMax.Value) > 10 {
		return fmt.Errorf("interior: tallest section gives %g of headroom but height_max says %g",
			tallest-in.FloorTopZ.Value, in.HeightMax.Value)
	}

	front, back := sec.Stations[0].X, sec.Stations[len(sec.Stations)-1].X
	if math.Abs(back-in.RearInnerX.Value) > 1 {
		return fmt.Errorf("interior.sections: last station x=%g should be the rear inner face %g",
			back, in.RearInnerX.Value)
	}
	if front >= back {
		return fmt.Errorf("interior.sections: stations do not span a length")
	}
	return nil
}

func (s *Spec) validateArches() error {
	w := s.WheelArches
	pts := w.OutlineHalf.Points
	if len(pts) < 2 {
		return fmt.Errorf("wheel_arches.outline_half: need at least 2 points, got %d", len(pts))
	}
	if pts[0].DX != 0 {
		return fmt.Errorf("wheel_arches.outline_half: first point must be the apex at dx=0, got dx=%g", pts[0].DX)
	}
	if pts[len(pts)-1].Z != 0 {
		return fmt.Errorf("wheel_arches.outline_half: last point must meet the floor at z=0, got z=%g", pts[len(pts)-1].Z)
	}
	prev := math.Inf(-1)
	for i, p := range pts {
		if p.DX <= prev {
			return fmt.Errorf("wheel_arches.outline_half[%d]: dx=%g must increase (previous %g)", i, p.DX, prev)
		}
		prev = p.DX
		if p.Z < 0 {
			return fmt.Errorf("wheel_arches.outline_half[%d]: z must be >= 0, got %g", i, p.Z)
		}
	}
	if math.Abs(pts[0].Z-w.HeightAboveFloor.Value) > 1 {
		return fmt.Errorf("wheel_arches: outline apex is %g but height_above_floor says %g",
			pts[0].Z, w.HeightAboveFloor.Value)
	}
	if math.Abs(pts[len(pts)-1].DX*2-w.Length.Value) > 2 {
		return fmt.Errorf("wheel_arches: outline spans %g but length says %g",
			pts[len(pts)-1].DX*2, w.Length.Value)
	}
	return nil
}

func (s *Spec) validateSeating() error {
	for _, r := range s.Seating.Rows() {
		st := r.Seat
		p := "seating." + r.Key
		if st.XRear.Value <= st.XFront.Value {
			return fmt.Errorf("%s: x_rear %g must be greater than x_front %g", p, st.XRear.Value, st.XFront.Value)
		}
		if crx := st.CushionRearX(); crx <= st.XFront.Value {
			return fmt.Errorf("%s: the backrest (%gmm thick, leaning %.0fmm) eats the whole seat — "+
				"cushion would end at %g, in front of x_front %g",
				p, st.BackrestThickness.Value, st.BackrestLean(), crx, st.XFront.Value)
		}
		if st.BackrestTopAboveFloor.Value <= st.CushionTopAboveFloor.Value {
			return fmt.Errorf("%s: backrest_top %g must be above cushion_top %g",
				p, st.BackrestTopAboveFloor.Value, st.CushionTopAboveFloor.Value)
		}
		if st.UnderSeatClearHeight.Value >= st.CushionTopAboveFloor.Value {
			return fmt.Errorf("%s: under_seat_clear_height %g cannot reach above the cushion top %g",
				p, st.UnderSeatClearHeight.Value, st.CushionTopAboveFloor.Value)
		}
		if st.BackrestRakeDeg.Value < 0 || st.BackrestRakeDeg.Value > 60 {
			return fmt.Errorf("%s: backrest_rake_deg %g is out of range 0..60", p, st.BackrestRakeDeg.Value)
		}
		if st.Folded {
			if !st.Keep {
				return fmt.Errorf("%s: folded but keep is false — a seat that is not in the van cannot be folded", p)
			}
			if ft := st.FoldedTopAboveFloor(); ft >= st.BackrestTopAboveFloor.Value {
				return fmt.Errorf("%s: folded height %g is not below the upright backrest top %g — "+
					"folding it down has to make it lower", p, ft, st.BackrestTopAboveFloor.Value)
			}
		}
	}

	sg := s.Seating
	if sg.Row1.XRear.Value >= sg.Row2.XFront.Value {
		return fmt.Errorf("seating: row1 (ends %g) overlaps row2 (starts %g)",
			sg.Row1.XRear.Value, sg.Row2.XFront.Value)
	}
	if sg.Row2.XRear.Value >= sg.Row3.XFront.Value {
		return fmt.Errorf("seating: row2 (ends %g) overlaps row3 (starts %g)",
			sg.Row2.XRear.Value, sg.Row3.XFront.Value)
	}
	if s.Interior.RearInnerX.Value <= sg.Row2.XRear.Value {
		return fmt.Errorf("interior.rear_inner_x %g must be behind row2.x_rear %g",
			s.Interior.RearInnerX.Value, sg.Row2.XRear.Value)
	}
	return nil
}

func (s *Spec) validateModules() error {
	for i, m := range s.Modules {
		if m.Name == "" {
			return fmt.Errorf("modules[%d]: name is required", i)
		}
		if !m.X.Valid() || !m.Y.Valid() || !m.ZFromFloor.Valid() {
			return fmt.Errorf("modules[%d] %q: each range must be [min, max] with max > min", i, m.Name)
		}
		switch m.Type {
		case "box":
		case "carcass":
			if err := validateCarcass(m); err != nil {
				return err
			}
		case "cylinder":
			if err := validateCylinder(m); err != nil {
				return err
			}
		default:
			return fmt.Errorf("modules[%d] %q: unknown type %q (want box, carcass or cylinder)",
				i, m.Name, m.Type)
		}
		if err := m.Motion.validate("modules[" + m.Name + "].motion"); err != nil {
			return err
		}
		// A drawer runs on rails, so it cannot travel further than it is long:
		// past that there is nothing left in the carcass to hold it up. Things
		// that are lifted out rather than run out use kind: lift, which has no
		// such limit.
		if mo := m.Motion; mo != nil && mo.Kind == "slide" {
			span := map[string]Range{"x": m.X, "y": m.Y, "z": m.ZFromFloor}[mo.Axis]
			if travel := math.Abs(mo.Amount); travel > span.Len()+1 {
				return fmt.Errorf("modules[%s].motion: slides %.0fmm but is only %.0fmm long on %s. "+
					"A drawer cannot run out further than itself — use kind: lift if it is "+
					"taken out rather than pulled out.", m.Name, travel, span.Len(), mo.Axis)
			}
		}
	}
	byName := map[string]Module{}
	for _, m := range s.Modules {
		byName[m.Name] = m
	}
	for _, m := range s.Modules {
		if m.Motion == nil {
			continue
		}
		for _, r := range m.Motion.Requires {
			if _, ok := byName[r.Part]; !ok {
				return fmt.Errorf("modules[%s].motion: requires unknown module %q", m.Name, r.Part)
			}
			if r.Part == m.Name {
				return fmt.Errorf("modules[%s].motion: requires itself", m.Name)
			}
		}
	}
	for _, m := range s.Modules {
		if m.Parent != "" && m.MovesWith != "" {
			return fmt.Errorf("modules[%s]: pick one of parent and moves_with — parent already "+
				"means it moves with", m.Name)
		}
		host := m.Parent
		if host == "" {
			host = m.MovesWith
		}
		if host == "" {
			continue
		}
		carrier, ok := byName[host]
		if !ok {
			return fmt.Errorf("modules[%s]: %q does not exist", m.Name, host)
		}
		if carrier.Parent != "" || carrier.MovesWith != "" {
			return fmt.Errorf("modules[%s]: %q is itself carried by something — one level only",
				m.Name, host)
		}
		// The two motions compose. Translations add; a hinge is fine too,
		// because its pivot is carried along with everything else. What does
		// not compose is a rotation inside a rotation.
		if m.Motion != nil && carrier.Motion != nil && carrier.Motion.Kind == "hinge" {
			return fmt.Errorf("modules[%s]: %q hinges, so nothing carried by it can move "+
				"independently", m.Name, host)
		}
	}
	return nil
}

var carcassFaces = map[string]bool{
	"top": true, "bottom": true, "front": true, "rear": true, "left": true, "right": true,
}

func validateCarcass(m Module) error {
	p := "modules[" + m.Name + "]"
	if m.Thickness <= 0 {
		return fmt.Errorf("%s: a carcass needs a thickness — that is what makes it panels and not a block", p)
	}
	for _, f := range m.Open {
		if !carcassFaces[f] {
			return fmt.Errorf("%s: %q is not a face (want top, bottom, front, rear, left or right)", p, f)
		}
	}
	if m.Divisions < 0 {
		return fmt.Errorf("%s: divisions %d must not be negative", p, m.Divisions)
	}
	if m.Divisions > 1 {
		switch m.DivideAxis {
		case "x", "y", "z":
		default:
			return fmt.Errorf("%s: divide_axis %q must be x, y or z when divisions > 1", p, m.DivideAxis)
		}
		span := map[string]Range{"x": m.X, "y": m.Y, "z": m.ZFromFloor}[m.DivideAxis]
		inner := span.Len() - 2*m.Thickness
		bay := (inner - float64(m.Divisions-1)*m.Thickness) / float64(m.Divisions)
		if bay <= m.Thickness {
			return fmt.Errorf("%s: %d divisions leave bays of %.0fmm in a %.0fmm carcass — "+
				"that is more divider than compartment", p, m.Divisions, bay, span.Len())
		}
	}
	// Only count the panels that are actually there. A frame with no top and no
	// bottom is 45mm tall and made of 45mm timber, and that is not a mistake.
	for _, d := range []struct {
		span     Range
		lo, hi   string
		axisName string
	}{
		{m.X, "front", "rear", "X"}, {m.Y, "left", "right", "Y"}, {m.ZFromFloor, "bottom", "top", "Z"},
	} {
		need := 0.0
		for _, f := range []string{d.lo, d.hi} {
			if !m.FaceOpen(f) {
				need += m.Thickness
			}
		}
		if need > 0 && d.span.Len() <= need {
			return fmt.Errorf("%s: %.0fmm of panel does not fit in a %.0fmm span on %s",
				p, need, d.span.Len(), d.axisName)
		}
	}
	return nil
}

// CrossSpans returns the two spans perpendicular to a cylinder's axis.
func (m Module) CrossSpans() (float64, float64) {
	switch m.Axis {
	case "x":
		return m.Y.Len(), m.ZFromFloor.Len()
	case "y":
		return m.X.Len(), m.ZFromFloor.Len()
	default:
		return m.X.Len(), m.Y.Len()
	}
}

func validateCylinder(m Module) error {
	p := "modules[" + m.Name + "]"
	switch m.Axis {
	case "x", "y", "z":
	default:
		return fmt.Errorf("%s: a cylinder needs axis x, y or z, got %q", p, m.Axis)
	}
	a, b := m.CrossSpans()
	if math.Abs(a-b) > 1 {
		return fmt.Errorf("%s: a cylinder about %s needs a square cross section, but its box is "+
			"%.0f by %.0f. Either make them equal or use a box.", p, m.Axis, a, b)
	}
	return nil
}

func (mo *Motion) validate(path string) error {
	if mo == nil {
		return nil
	}
	switch mo.Kind {
	case "slide", "lift", "hinge":
	default:
		return fmt.Errorf("%s: unknown kind %q (want slide, lift or hinge)", path, mo.Kind)
	}
	switch mo.Axis {
	case "x", "y", "z":
	default:
		return fmt.Errorf("%s: unknown axis %q (want x, y or z)", path, mo.Axis)
	}
	if mo.Kind == "hinge" {
		if mo.PivotEdge == "" {
			return fmt.Errorf("%s: a hinge needs a pivot_edge — otherwise it turns about the front axle", path)
		}
		if _, _, err := mo.edgeParts(path); err != nil {
			return err
		}
	} else if mo.PivotEdge != "" {
		return fmt.Errorf("%s: pivot_edge only means something on a hinge", path)
	}
	if mo.Amount == 0 {
		return fmt.Errorf("%s: amount must be non-zero — a motion that goes nowhere is not a motion", path)
	}
	if mo.Travel != nil && (*mo.Travel < 0 || *mo.Travel > 1) {
		return fmt.Errorf("%s: travel %g is outside 0..1", path, *mo.Travel)
	}
	for _, r := range mo.Requires {
		if r.At < 0 || r.At > 1 {
			return fmt.Errorf("%s: requires[%s].at %g is outside 0..1", path, r.Part, r.At)
		}
	}
	return nil
}

// AxisIndex is 0, 1 or 2 for x, y, z.
func (mo Motion) AxisIndex() int {
	return map[string]int{"x": 0, "y": 1, "z": 2}[mo.Axis]
}

// edgeParts splits pivot_edge into its side and its height, checking both
// against the hinge axis: a hinge about Y can only run along Y, so it has to
// sit on a front or rear edge, never a left or right one.
func (mo Motion) edgeParts(path string) (side, height string, err error) {
	parts := strings.Split(mo.PivotEdge, "-")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("%s: pivot_edge %q should be <front|rear|left|right>-<bottom|top>",
			path, mo.PivotEdge)
	}
	side, height = parts[0], parts[1]
	legal := map[string][2][2]string{
		"y": {{"front", "rear"}, {"bottom", "top"}},
		"x": {{"left", "right"}, {"bottom", "top"}},
		"z": {{"front", "rear"}, {"left", "right"}},
	}[mo.Axis]
	if legal[0][0] == "" {
		return "", "", fmt.Errorf("%s: a hinge about %s has no edge to turn on", path, mo.Axis)
	}
	for i, tok := range []string{side, height} {
		if tok != legal[i][0] && tok != legal[i][1] {
			return "", "", fmt.Errorf("%s: a hinge about %s turns on a %s-%s style edge, "+
				"so %q is not one of its words", path, mo.Axis, legal[0][0], legal[1][0], tok)
		}
	}
	return side, height, nil
}

// PivotOf resolves pivot_edge against a module's box. Front/rear are the low
// and high X faces, left/right the low and high Y faces, bottom/top the Z ones.
// Whatever the edge does not name stays at the middle, which is the only
// coordinate a rotation about that axis does not care about.
func (mo Motion) PivotOf(m Module, floorZ float64) (p [3]float64) {
	p = [3]float64{m.X.Mid(), m.Y.Mid(), floorZ + m.ZFromFloor.Mid()}
	a, b, err := mo.edgeParts("")
	if err != nil {
		return p
	}
	defer func() {
		for i := range p {
			p[i] += mo.PivotOffset[i]
		}
	}()
	for _, tok := range []string{a, b} {
		switch tok {
		case "front":
			p[0] = m.X[0]
		case "rear":
			p[0] = m.X[1]
		case "left":
			p[1] = m.Y[0]
		case "right":
			p[1] = m.Y[1]
		case "bottom":
			p[2] = floorZ + m.ZFromFloor[0]
		case "top":
			p[2] = floorZ + m.ZFromFloor[1]
		}
	}
	return p
}

func (s *Spec) validateRoutes() error {
	r := s.Routes
	if len(r.Items) == 0 {
		return nil
	}
	if r.Body.Name == "" {
		return fmt.Errorf("routes.body: name is required once any route exists")
	}
	if r.Body.Length <= 0 || r.Body.Width <= 0 || r.Body.Height <= 0 {
		return fmt.Errorf("routes.body %q: length, width and height must all be > 0", r.Body.Name)
	}
	if !r.Confidence.Known() {
		return fmt.Errorf("routes: missing or unknown confidence %q", r.Confidence)
	}
	byName := map[string]bool{}
	for _, m := range s.Modules {
		byName[m.Name] = true
	}
	for i, it := range r.Items {
		if it.Name == "" {
			return fmt.Errorf("routes.items[%d]: name is required", i)
		}
		if len(it.Waypoints) < 2 {
			return fmt.Errorf("routes.items[%d] %q: need at least 2 waypoints, got %d",
				i, it.Name, len(it.Waypoints))
		}
		for _, req := range it.Requires {
			if !byName[req.Part] {
				return fmt.Errorf("routes.items[%d] %q: requires unknown module %q",
					i, it.Name, req.Part)
			}
			if req.At < 0 || req.At > 1 {
				return fmt.Errorf("routes.items[%d] %q: requires[%s].at %g is outside 0..1",
					i, it.Name, req.Part, req.At)
			}
		}
	}
	return nil
}

// TailgateReach is how far behind the rear face the open leaf's bottom edge
// ends up, and how high it is there. Open, a tailgate is a roof; this says how
// much of it there is, which is the difference between cooking in the rain and
// not.
func (s *Spec) TailgateReach() (back, height float64) {
	d := s.Apertures.RearDoors
	if !d.Tailgate {
		return 0, 0
	}
	leaf := d.HingeZ.Value - d.SillZ.Value
	rad := d.OpenDeg.Value * math.Pi / 180
	// The bottom edge starts straight below the hinge and swings back and up.
	return leaf * math.Sin(rad), d.HingeZ.Value - leaf*math.Cos(rad)
}

// -----------------------------------------------------------------------------
// Queries
// -----------------------------------------------------------------------------

// BuildSpaceLength is the clear longitudinal distance from the back of row 2 to
// the inner face of the rear doors — the conversion's working envelope.
func (s *Spec) BuildSpaceLength() float64 {
	return s.Interior.RearInnerX.Value - s.Seating.Row2.XRear.Value
}

// SectionAt returns the interior half-section interpolated at longitudinal
// position x, clamped to the first and last stations.
func (s *Spec) SectionAt(x float64) []Point {
	sts := s.Interior.Sections.Stations
	if len(sts) == 0 {
		return nil
	}
	if x <= sts[0].X {
		return sts[0].Points
	}
	if x >= sts[len(sts)-1].X {
		return sts[len(sts)-1].Points
	}
	for i := 0; i+1 < len(sts); i++ {
		a, b := sts[i], sts[i+1]
		if x < a.X || x > b.X {
			continue
		}
		t := (x - a.X) / (b.X - a.X)
		out := make([]Point, len(a.Points))
		for j := range a.Points {
			out[j] = Point{
				Y: a.Points[j].Y + t*(b.Points[j].Y-a.Points[j].Y),
				Z: a.Points[j].Z + t*(b.Points[j].Z-a.Points[j].Z),
			}
		}
		return out
	}
	return sts[len(sts)-1].Points
}

// HalfWidthAt returns the interior half-width at position x and height z.
// Where the section crosses that height more than once, the widest wins — that
// is the one that decides whether something fits.
func HalfWidthAt(section []Point, z float64) float64 {
	best := 0.0
	for i := 0; i+1 < len(section); i++ {
		a, b := section[i], section[i+1]
		lo, hi := math.Min(a.Z, b.Z), math.Max(a.Z, b.Z)
		if z < lo-1e-9 || z > hi+1e-9 {
			continue
		}
		var y float64
		if math.Abs(b.Z-a.Z) < 1e-9 {
			y = math.Max(a.Y, b.Y)
		} else {
			y = a.Y + ((z-a.Z)/(b.Z-a.Z))*(b.Y-a.Y)
		}
		best = math.Max(best, y)
	}
	return best
}

// InteriorHalfWidth is the shell half-width at an absolute (x, z).
func (s *Spec) InteriorHalfWidth(x, z float64) float64 {
	return HalfWidthAt(s.SectionAt(x), z)
}

// RoofZAt returns the headlining height above ground at position x.
func (s *Spec) RoofZAt(x float64) float64 {
	sec := s.SectionAt(x)
	best := 0.0
	for _, p := range sec {
		best = math.Max(best, p.Z)
	}
	return best
}

// Estimates returns every dimension still flagged as estimated, sorted by path.
// This is the tape-measure to-do list.
func (s *Spec) Estimates() []Dim {
	var out []Dim
	for _, d := range s.dims() {
		if d.Confidence == Estimated {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// Counts summarises dimension provenance across the spec.
func (s *Spec) Counts() map[Confidence]int {
	m := map[Confidence]int{}
	for _, d := range s.dims() {
		m[d.Confidence]++
	}
	return m
}
