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
	"slices"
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

// RoofBars are the crossbars on the factory fixing points in the roof channels.
type RoofBars struct {
	FirstX    Dim     `yaml:"first_x" json:"first_x"`       // front point, behind the front axle
	Length    float64 `yaml:"length" json:"length"`         // of one bar, across the van
	Gaps      []Dim   `yaml:"gaps" json:"gaps"`             // from each bar to the next one back
	HalfWidth float64 `yaml:"half_width" json:"half_width"` // centreline to the fixing points
	MassKg    float64 `yaml:"mass_kg" json:"mass_kg"`       // the whole set
	Name      string  `yaml:"name" json:"name"`
	URL       string  `yaml:"url,omitempty" json:"url,omitempty"`
	Price     float64 `yaml:"price" json:"price"`
	Basis     string  `yaml:"basis" json:"basis"`
	// Limits is what the roof may carry on the road, by how many bars share it.
	Limits map[int]float64 `yaml:"limits" json:"limits"`
	Note   string          `yaml:"note,omitempty" json:"note,omitempty"`
}

// X is where each bar sits, front to back.
func (b *RoofBars) X() []float64 {
	if b == nil {
		return nil
	}
	out := []float64{b.FirstX.Value}
	for _, g := range b.Gaps {
		out = append(out, out[len(out)-1]+g.Value)
	}
	return out
}

// Under counts the bars that carry something lying from x0 to x1.
func (b *RoofBars) Under(x0, x1 float64) int {
	n := 0
	for _, x := range b.X() {
		if x >= x0 && x <= x1 {
			n++
		}
	}
	return n
}

func (b *RoofBars) validate() error {
	if b == nil {
		return nil
	}
	for i, g := range b.Gaps {
		if g.Value <= 0 {
			return fmt.Errorf("roof_bars.gaps[%d]: must be above zero", i)
		}
	}
	if b.HalfWidth <= 0 || b.Length < 2*b.HalfWidth || b.MassKg < 0 || b.Price < 0 {
		return fmt.Errorf("roof_bars: length has to reach past both feet, and mass_kg and price cannot be negative")
	}
	return nil
}

// RoofTent is the tent on the roof bars. It is bought, sits on the van rather
// than in it, and is the same whatever layout is inside.
type RoofTent struct {
	Name       string     `yaml:"name" json:"name"`
	URL        string     `yaml:"url,omitempty" json:"url,omitempty"`
	XFront     float64    `yaml:"x_front" json:"x_front"`
	Side       string     `yaml:"side" json:"side"`     // the side it folds out over
	Closed     [3]float64 `yaml:"closed" json:"closed"` // length, width, height
	Open       [3]float64 `yaml:"open" json:"open"`
	Bed        [3]float64 `yaml:"bed" json:"bed"` // along the van, across it, thickness
	BarsHeight float64    `yaml:"bars_height" json:"bars_height"`
	MassKg     float64    `yaml:"mass_kg" json:"mass_kg"`
	Price      float64    `yaml:"price" json:"price"`
	Basis      string     `yaml:"basis" json:"basis"`
	Checked    string     `yaml:"checked,omitempty" json:"checked,omitempty"`
	// Needs is what has to be bought with it and has no price yet.
	Needs []string `yaml:"needs,omitempty" json:"needs,omitempty"`
	Note  string   `yaml:"note,omitempty" json:"note,omitempty"`
}

func (t *RoofTent) validate() error {
	if t == nil {
		return nil
	}
	if t.Side != "left" && t.Side != "right" {
		return fmt.Errorf("roof_tent.side: %q must be left or right", t.Side)
	}
	for i := range t.Closed {
		if t.Closed[i] <= 0 || t.Open[i] <= 0 || t.Bed[i] <= 0 {
			return fmt.Errorf("roof_tent: closed, open and bed need three sizes above zero")
		}
	}
	if t.MassKg < 0 || t.Price < 0 || t.BarsHeight < 0 {
		return fmt.Errorf("roof_tent: mass, price and bars_height cannot be negative")
	}
	return nil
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

	// Split divides a bench into a fixed left part and a right-hand seat that
	// folds and tips on its own. Nil means one solid bench.
	Split *SeatSplit `yaml:"split,omitempty" json:"split,omitempty"`

	// Swivel is a turning plate bought for each seat of this row. It changes the
	// van, not the build, so it is priced and weighed but never laid out.
	Swivel *Swivel `yaml:"swivel,omitempty" json:"swivel,omitempty"`

	// Isofix says which places on a bench can carry a child seat. Nil means
	// nobody has said, not that there are none.
	Isofix *Isofix `yaml:"isofix,omitempty" json:"isofix,omitempty"`

	// Bench rows use Width; row 1 uses SeatWidth with YCentres.
	Width     Dim      `yaml:"width" json:"width"`
	SeatWidth Dim      `yaml:"seat_width" json:"seat_width"`
	YCentres  YCentres `yaml:"y_centres" json:"y_centres"`

	Note string `yaml:"note,omitempty" json:"note,omitempty"`
}

// SeatSplit is the right-hand section of a bench that moves by itself.
//
// Folding its backrest is not enough to let anything past: a folded seat is
// still a block as tall as the cushion plus the backrest. What opens a way
// through is the whole section tipping forward about its front feet, which is
// what Mercedes calls EASY-ENTRY.
type SeatSplit struct {
	Confidence Confidence `yaml:"confidence" json:"confidence"`
	// Y is where the bench divides. The movable seat runs from here to the
	// right-hand end.
	Y float64 `yaml:"y" json:"y"`
	// TipDeg is how far forward the folded section tips.
	TipDeg float64 `yaml:"tip_deg" json:"tip_deg"`
	Note   string  `yaml:"note,omitempty" json:"note,omitempty"`
}

// Extra is something small that has to be bought along with a bigger thing.
type Extra struct {
	What  string  `yaml:"what" json:"what"`
	Price float64 `yaml:"price" json:"price"`
	Basis string  `yaml:"basis" json:"basis"`
	URL   string  `yaml:"url,omitempty" json:"url,omitempty"`
}

// Swivel is what one turning plate costs and weighs.
type Swivel struct {
	// SlideBack is how far the seat goes back on its rails before it turns, so
	// the driver's backrest comes round clear of the steering wheel.
	SlideBack float64 `yaml:"slide_back" json:"slide_back"`
	MassKg    float64 `yaml:"mass_kg" json:"mass_kg"`
	Price     float64 `yaml:"price" json:"price"`
	Basis     string  `yaml:"basis" json:"basis"`
	URL       string  `yaml:"url,omitempty" json:"url,omitempty"`
	// Extras are bought once for the row, whatever the number of plates.
	Extras []Extra `yaml:"extras,omitempty" json:"extras,omitempty"`
	Note   string  `yaml:"note,omitempty" json:"note,omitempty"`
}

// SwivelX is the point a seat turns about, which leaves it SlideBack further
// back once it has gone half way round.
func (s Seat) SwivelX() float64 {
	x := (s.XFront.Value + s.CushionRearX()) / 2
	if s.Swivel != nil {
		x += s.Swivel.SlideBack / 2
	}
	return x
}

// Isofix lists the places on a three-seat bench that have child seat anchors.
type Isofix struct {
	Confidence Confidence `yaml:"confidence" json:"confidence"`
	Places     []string   `yaml:"places" json:"places"`
	Note       string     `yaml:"note,omitempty" json:"note,omitempty"`
}

// BenchPlaces are the three places on a bench, left to right.
var BenchPlaces = []string{"left", "middle", "right"}

// PlaceY is the width of the bench that one place takes up.
func (s Seat) PlaceY(place string) Range {
	third := s.Width.Value / 3
	i := slices.Index(BenchPlaces, place)
	return Range{-s.HalfWidth() + third*float64(i), -s.HalfWidth() + third*float64(i+1)}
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

// -----------------------------------------------------------------------------
// Materials and weight
// -----------------------------------------------------------------------------

// Materials is what the build is made of. Densities are material facts rather
// than facts about this van, so they do not carry a per-value confidence — but
// what you actually buy varies, and a sheet of "9 mm birch ply" can be 15%
// either side of the book figure. Weigh a sheet before you trust a total.
type Materials struct {
	Note  string     `yaml:"note,omitempty" json:"note,omitempty"`
	Items []Material `yaml:"items" json:"items"`
}

// Material is one thing you can make a part out of.
type Material struct {
	Name string `yaml:"name" json:"name"`
	// Density in kg/m³.
	Density float64 `yaml:"density" json:"density"`
	Note    string  `yaml:"note,omitempty" json:"note,omitempty"`
}

// MaterialByName finds a material, or reports that it is not defined.
func (s *Spec) MaterialByName(name string) (Material, bool) {
	for _, m := range s.Materials.Items {
		if m.Name == name {
			return m, true
		}
	}
	return Material{}, false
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

	// Panels overrides Thickness for named faces: bottom, top, left, right,
	// front, rear, divider. Same names as Open uses.
	//
	// One thickness for the whole box is how a drawing gets heavy. A real drawer
	// is not cut from one sheet: the sides carry the runner screws and want 12,
	// the bottom sits in a groove and carries its load in bearing on four edges,
	// so it is 6 — that is what every cabinetmaker means by the quarter-quarter-
	// quarter rule, and it is the difference between a 1350 drawer bottom at
	// 2.7 kg and one at 1.35 kg. Seven boxes in this van, so it is worth having.
	Panels map[string]float64 `yaml:"panels,omitempty" json:"panels,omitempty"`

	// --- type: frame --------------------------------------------------------
	// A wall of studs and a rail, drawn as the members you would cut instead of
	// as the box they sit in.
	//
	// These were boxes with a solid_fraction, and that was the source of a whole
	// family of trouble. A post-and-rail wall drawn as its envelope is a solid
	// slab on screen, identical to the sheet of plywood it replaces — so the
	// skeleton looked like plywood everywhere, and switching from timber to
	// aluminium changed nothing you could see. Worse, the mass lived in a
	// fraction nobody could check: the alu walls carried 0.11 against a note
	// describing 0.168 and a profile that really weighs 1.55 kg/m, and the model
	// happily reported a skeleton 38 kg heavier than it was.
	//
	// Drawn as members, the volume IS the timber and there is nothing left to
	// disagree with. SolidFraction keeps one job here and it is a real one:
	// how much of each member is material, which is 1 for a solid stud and 0.36
	// for a 40 x 40 T-slot extrusion.
	//
	//	Section is [depth, thickness] in mm — depth along X where the bending
	//	is, thickness across Y, which is the wall's own thickness.
	//	PostCentres is the nominal spacing; the real spacing divides the wall
	//	into whole bays.
	Section     [2]float64 `yaml:"section,omitempty" json:"section,omitempty"`
	PostCentres float64    `yaml:"post_centres,omitempty" json:"post_centres,omitempty"`

	// --- type: cylinder -----------------------------------------------------
	// Inscribed in the module's box, so the box stays the honest envelope and
	// the clearance checker needs to know nothing about round things.
	Axis string `yaml:"axis,omitempty" json:"axis,omitempty"`

	// Fixture marks a module as part of the carcass that goes in and comes out
	// as ONE PIECE — the platform, the uprights, the bearers, the deck. The
	// drawers come out first and are not fixtures; the crate is lifted out and
	// is not one either. What is left has to fit through the rear doors in one
	// go, and that is a number worth having before you glue anything.
	Fixture bool `yaml:"fixture,omitempty" json:"fixture,omitempty"`

	// Assembly names the SECTION this fixture is carried out in. Fixtures that
	// share a name come out bolted together as one lift; a fixture with its own
	// name unbolts and comes out on its own. Unset means the whole frame is one
	// piece, which is the pessimistic reading and the right default.
	//
	// `fixture: true` answers "does it go in as one?" — an install question,
	// asked once. This answers "does it come out as one?", which is a different
	// question asked every two years by a man on his own in a car park with the
	// third row of seats to put back. The frame that goes in assembled at 33 kg
	// and 1737 mm long is the same frame nobody can lift out alone; whether it
	// unbolts first is the entire difference, and it is a decision about joints,
	// not about weight.
	Assembly string `yaml:"assembly,omitempty" json:"assembly,omitempty"`

	// Material names what this is made of, for weight. A part made of something
	// is weighed from its own geometry — which is the whole reason the carcasses
	// are drawn as panels: the model already knows the volume of every piece of
	// ply in this van, and multiplying that by a density is not an estimate.
	Material string `yaml:"material,omitempty" json:"material,omitempty"`

	// MassKg is for anything you buy rather than build. A cooler is not a solid
	// block of anything and never will be; it is 9 kg, and 9 kg is the truth.
	// Set this OR material, not both.
	//
	// A POINTER because zero is a real answer: a stove's burner and trivets
	// weigh nothing of their own, they are already inside the stove's 1.5 kg.
	// "Stated as zero" and "nobody has weighed it" are different facts and the
	// weight report treats them differently.
	MassKg *float64 `yaml:"mass_kg,omitempty" json:"mass_kg,omitempty"`

	// SolidFraction is how much of the box is actually material. A bed deck 35 mm
	// thick is not 35 mm of ply — it is an 18 mm sheet on battens, and counting
	// it solid put 15 kg of imaginary timber in this van. An 86 mm infill panel
	// counted solid is worse: 18.7 kg each, for something one person is supposed
	// to flip with one hand.
	//
	// 1 (or unset) means what it looks like: solid through. Use it only where the
	// geometry deliberately draws an envelope rather than the material.
	SolidFraction float64 `yaml:"solid_fraction,omitempty" json:"solid_fraction,omitempty"`

	// PayloadKg is what you put IN it — the food in the food drawer, the water
	// in the can. Kept apart from the part's own mass because one is fixed by
	// what you build and the other by what you pack.
	PayloadKg float64 `yaml:"payload_kg,omitempty" json:"payload_kg,omitempty"`

	// Gear marks a thing that is drawn because it has to fit, not because it is
	// part of the build: the crate, the cooler, the power station. It is carried,
	// not bolted in, and lifting it out changes nothing about the van.
	//
	// This matters because "the build weighs X" is the number the whole project
	// is judged on, and every commercial module quotes it without the crate and
	// the battery inside. Counting carried gear as build made this van look 33 kg
	// heavier than the thing it was being compared against. The gear still weighs
	// what it weighs and still sits where it sits — it goes on the axles and into
	// the centre of gravity exactly as before — it just is not carpentry.
	Gear bool `yaml:"gear,omitempty" json:"gear,omitempty"`

	// Price is what this one thing costs to buy, for anything that is not cut
	// from sheet or stick. The cost report works those out from the geometry.
	Price *float64 `yaml:"price,omitempty" json:"price,omitempty"`
	// PriceBasis is "guess" when nobody has seen that price in a shop, and
	// PriceURL is the page it was seen on.
	PriceBasis string `yaml:"price_basis,omitempty" json:"price_basis,omitempty"`
	PriceURL   string `yaml:"price_url,omitempty" json:"price_url,omitempty"`

	// StockMm is the sheet this is cut from, for a part drawn as a deeper
	// envelope than its material. Unset means its thinnest dimension.
	StockMm float64 `yaml:"stock_mm,omitempty" json:"stock_mm,omitempty"`

	// Look tells the viewer what the thing is, so a cooler can look like a
	// cooler. It changes nothing about where the part is or what it hits.
	Look string `yaml:"look,omitempty" json:"look,omitempty"`

	// RemovalStage overrides which pass of the strip-out this comes off in.
	// Leave it alone unless the rule in RemovalStageOf gets it wrong: the order
	// is derivable from what a thing IS, and a derived order cannot drift out of
	// step with the build the way a hand-written list would.
	RemovalStage int `yaml:"removal_stage,omitempty" json:"removal_stage,omitempty"`

	// Handle is what you open it by:
	//
	//	pull  — a D handle standing 20 proud of the face. The default.
	//	flush — a recessed finger pull, taking nothing outside the face.
	//	none  — nothing to grab.
	//
	// It matters because a proud handle is 20 mm of somebody else's space, and
	// the drawers inside the galley have no somebody else's space to take.
	Handle string `yaml:"handle,omitempty" json:"handle,omitempty"`
}

// Removal passes, in the order they happen. Emptying a van is not one action,
// it is four, and each one is only possible because the one before it happened.
const (
	RemovalDrawers = 1 // off their runners, out of the back
	RemovalBed     = 2 // mattress, deck sheets, the bearers under them
	RemovalLoose   = 3 // the crate and whatever else just stands there
	RemovalFrame   = 4 // platform, uprights, front locker: one piece
	RemovalStages  = 4
)

// RemovalStageOf says which pass a module comes out in. The rules are the
// build's own logic rather than a list to maintain:
//
//	a fitting leaves when the thing holding it leaves;
//	a drawer on runners comes off first, because it can;
//	anything sitting at bed height is the bed;
//	the frame is last, because everything else was standing on it.
func (s *Spec) RemovalStageOf(m Module) int {
	if m.RemovalStage > 0 {
		return m.RemovalStage
	}
	// Whatever carries it decides: a tap in a drawer leaves with the drawer.
	for guard, cur := 0, m; guard < 8; guard++ {
		host := cur.Parent
		if host == "" {
			host = cur.MovesWith
		}
		if host == "" {
			break
		}
		next, ok := s.module(host)
		if !ok {
			break
		}
		if next.RemovalStage > 0 {
			return next.RemovalStage
		}
		cur = next
		m = next
	}
	if m.Fixture {
		return RemovalFrame
	}
	if m.Motion != nil && m.Motion.Kind == "slide" && m.Motion.SlideOf().Mount != "none" {
		return RemovalDrawers
	}
	// The bed layer is everything living on top of the carcass rather than in
	// it — deck, bearers, infill, mattress.
	if m.ZFromFloor[0] >= bedLayerZ {
		return RemovalBed
	}
	return RemovalLoose
}

// bedLayerZ is the height above the floor at which a part stops being something
// in the furniture and starts being something on top of it. The infill panels
// sit lowest, on the folded bench at 534.
const bedLayerZ = 500

func (s *Spec) module(name string) (Module, bool) { return s.ModuleByName(name) }

// ModuleByName finds a module by name.
func (s *Spec) ModuleByName(name string) (Module, bool) {
	for _, m := range s.Modules {
		if m.Name == name {
			return m, true
		}
	}
	return Module{}, false
}

// HandleKind is the handle to draw, with the default filled in: anything that
// slides or swings has something to pull it by unless it says otherwise.
func (m Module) HandleKind() string {
	if m.Handle != "" {
		return m.Handle
	}
	if m.Motion == nil {
		return "none"
	}
	// Something that slides on no hardware is not a drawer — it is foam being
	// shoved along a deck, and you do not screw a handle to that.
	if m.Motion.Kind == "slide" && m.Motion.SlideOf().Mount == "none" {
		return "none"
	}
	if m.Motion.Kind == "slide" || m.Motion.Kind == "hinge" {
		return "pull"
	}
	return "none"
}

// IsCarcass reports whether this module is drawn as panels rather than a solid.
func (m Module) IsCarcass() bool { return m.Type == "carcass" }

// IsFrame reports whether this module is drawn as studs and a rail.
func (m Module) IsFrame() bool { return m.Type == "frame" }

// Posts is how many studs the wall gets: whole bays at the nominal centres,
// both ends included. A 1737 wall at 434 nominal is four bays and five studs.
func (m Module) Posts() int {
	if m.PostCentres <= 0 {
		return 2
	}
	bays := int(math.Round(m.X.Len() / m.PostCentres))
	if bays < 1 {
		bays = 1
	}
	return bays + 1
}

// PanelFaces are every face a carcass can name, in Panels or in Open.
var PanelFaces = []string{"bottom", "top", "left", "right", "front", "rear", "divider"}

// PanelThickness is what a named face is cut from — its own figure if Panels
// gives one, otherwise the carcass thickness.
func (m Module) PanelThickness(face string) float64 {
	if t, ok := m.Panels[face]; ok {
		return t
	}
	return m.Thickness
}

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

	// Slide is the hardware the thing actually runs on. A drawer in a drawing
	// is a box that moves; a drawer in a van is a box bolted to two runners,
	// and the runners take up room the box does not. Left out, the model
	// quietly promises a fit that the ironmongery will not honour.
	Slide *Slide `yaml:"slide,omitempty" json:"slide,omitempty"`
}

// Slide describes a pair of drawer runners.
//
// Mount is where they go, and it is the decision that costs you something:
//
//	bottom — flat under the box, in the plinth. Costs height, no width.
//	side   — one each side of the box. Costs width, no height.
//	none   — it slides on nothing. A foam block shoved along a deck is a
//	         slide in the animation and has no hardware in the van.
//
// For a van, bottom-mount is usually the answer: width between the arches is
// the dimension you cannot buy more of, and 20 mm of plinth is already there.
type Slide struct {
	Mount    string  `yaml:"mount" json:"mount"`
	Height   float64 `yaml:"height,omitempty" json:"height,omitempty"` // bottom: total stack under the box. side: runner height.
	Width    float64 `yaml:"width,omitempty" json:"width,omitempty"`   // bottom: runner width. side: thickness per side.
	Inset    float64 `yaml:"inset,omitempty" json:"inset,omitempty"`   // bottom: how far in from each side face
	Capacity float64 `yaml:"capacity_kg,omitempty" json:"capacity,omitempty"`
	Note     string  `yaml:"note,omitempty" json:"note,omitempty"`
}

// SlideOf returns the runner spec with the defaults filled in. A drawer that
// says nothing about its hardware still has hardware.
func (mo Motion) SlideOf() Slide {
	var sl Slide
	if mo.Slide != nil {
		sl = *mo.Slide
	}
	if sl.Mount == "" {
		sl.Mount = "bottom"
	}
	if sl.Mount == "side" {
		// 12.7 per side is the standard ball-bearing runner, and 45 tall is the
		// common heavy pair.
		if sl.Height == 0 {
			sl.Height = 45
		}
		if sl.Width == 0 {
			sl.Width = 12.7
		}
		return sl
	}
	if sl.Height == 0 {
		sl.Height = 20
	}
	if sl.Width == 0 {
		sl.Width = 45
	}
	if sl.Inset == 0 {
		sl.Inset = 60
	}
	return sl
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

	// From names the module the body starts inside, which is therefore not an
	// obstacle. Its door is, and that belongs in Gates.
	From string `yaml:"from,omitempty" json:"from,omitempty"`

	// SeatRemoved means the movable row 2 seat has been lifted out of the van
	// altogether rather than tipped.
	SeatRemoved bool `yaml:"seat_removed,omitempty" json:"seat_removed,omitempty"`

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
	RoofBars    *RoofBars   `yaml:"roof_bars,omitempty" json:"roof_bars,omitempty"`
	RoofTent    *RoofTent   `yaml:"roof_tent,omitempty" json:"roof_tent,omitempty"`
	Interior    Interior    `yaml:"interior" json:"interior"`
	WheelArches WheelArches `yaml:"wheel_arches" json:"wheel_arches"`
	Apertures   Apertures   `yaml:"apertures" json:"apertures"`
	Pillars     Pillars     `yaml:"pillars" json:"pillars"`
	Windows     Windows     `yaml:"windows" json:"windows"`
	Seating     Seating     `yaml:"seating" json:"seating"`
	SeatRails   SeatRails   `yaml:"seat_rails" json:"seat_rails"`
	Materials   Materials   `yaml:"materials" json:"materials"`
	Prices      Prices      `yaml:"prices" json:"prices"`
	Variants    Variants    `yaml:"variants" json:"variants"`
	Modules     []Module    `yaml:"modules" json:"modules"`
	Routes      Routes      `yaml:"routes" json:"routes"`

	SourcePath string `yaml:"-" json:"source_path"`
	// LayoutName is the layout in force, or "" for the design in the spec itself.
	LayoutName string `yaml:"-" json:"layout_name"`
}

// Load reads and validates a spec file.
func Load(path string) (*Spec, error) { return LoadVariant(path, "") }

// LoadVariant reads the spec and swaps in one of the alternative skeletons
// before anything is validated or drawn. An empty name takes the spec's own
// `variants.active`.
//
// The point of doing it here rather than with three copies of the file: the
// layout, the clearances and the fittings are the SAME build in every variant.
// Only what holds it up changes, and a decision that big deserves to be a
// swap you can make in one word rather than a fork you have to keep in step.
func LoadVariant(path, name string) (*Spec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read spec: %w", err)
	}
	return Parse(raw, path, name, nil)
}

// Parse builds a spec from its YAML: the variant's skeleton is swapped in first,
// then the layout, if there is one, and only then is anything validated.
func Parse(raw []byte, path, name string, lay *Layout) (*Spec, error) {
	if name == "" && lay != nil {
		name = lay.Variant
	}
	var s Spec
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("parse spec %s: %w", path, err)
	}
	s.SourcePath = path
	if err := s.applyVariant(name); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if lay != nil {
		if err := s.applyLayout(lay); err != nil {
			return nil, fmt.Errorf("layout %q: %w", lay.Label, err)
		}
	}
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("invalid spec %s: %w", path, err)
	}
	return &s, nil
}

// -----------------------------------------------------------------------------
// Variants — the same build on a different skeleton
// -----------------------------------------------------------------------------

// Variants holds the alternative ways of holding this build up. What goes IN
// the van does not change between them: the drawers, the galley, the bed and
// every clearance are common. What changes is the frame, which is where the
// weight and the workshop time actually go.
type Variants struct {
	Active string    `yaml:"active" json:"active"`
	Note   string    `yaml:"note,omitempty" json:"note,omitempty"`
	Items  []Variant `yaml:"items" json:"items"`
}

// Variant is one skeleton: a set of modules to remove and a set to add.
type Variant struct {
	Name  string `yaml:"name" json:"name"`
	Label string `yaml:"label" json:"label"`
	Note  string `yaml:"note,omitempty" json:"note,omitempty"`
	// Drop names modules from the base spec that this variant replaces.
	Drop    []string `yaml:"drop,omitempty" json:"drop,omitempty"`
	Modules []Module `yaml:"modules,omitempty" json:"modules,omitempty"`
}

// VariantNames lists what is on offer, for a CLI flag or a menu.
func (s *Spec) VariantNames() []string {
	out := make([]string, 0, len(s.Variants.Items))
	for _, v := range s.Variants.Items {
		out = append(out, v.Name)
	}
	return out
}

// ActiveVariant returns the variant in force, if any.
func (s *Spec) ActiveVariant() (Variant, bool) {
	for _, v := range s.Variants.Items {
		if v.Name == s.Variants.Active {
			return v, true
		}
	}
	return Variant{}, false
}

func (s *Spec) applyVariant(name string) error {
	if name != "" {
		s.Variants.Active = name
	}
	if s.Variants.Active == "" || len(s.Variants.Items) == 0 {
		return nil
	}
	v, ok := s.ActiveVariant()
	if !ok {
		return fmt.Errorf("no variant %q (have %v)", s.Variants.Active, s.VariantNames())
	}
	drop := map[string]bool{}
	for _, d := range v.Drop {
		drop[d] = true
	}
	kept := make([]Module, 0, len(s.Modules)+len(v.Modules))
	for _, m := range s.Modules {
		if drop[m.Name] {
			delete(drop, m.Name)
			continue
		}
		kept = append(kept, m)
	}
	if len(drop) > 0 {
		missing := make([]string, 0, len(drop))
		for d := range drop {
			missing = append(missing, d)
		}
		sort.Strings(missing)
		return fmt.Errorf("variant %q drops modules that do not exist: %v — the base spec has "+
			"moved on without it", v.Name, missing)
	}
	s.Modules = append(kept, v.Modules...)
	return nil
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

	if b := s.RoofBars; b != nil {
		add("roof_bars.first_x", &b.FirstX)
		for i := range b.Gaps {
			add(fmt.Sprintf("roof_bars.gaps.%d", i+1), &b.Gaps[i])
		}
	}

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
	if err := s.RoofBars.validate(); err != nil {
		return err
	}
	if err := s.RoofTent.validate(); err != nil {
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
		if sp := st.Split; sp != nil {
			if !st.IsBench() {
				return fmt.Errorf("%s.split: only a bench can be split", p)
			}
			if !sp.Confidence.Known() {
				return fmt.Errorf("%s.split: missing or unknown confidence %q", p, sp.Confidence)
			}
			if math.Abs(sp.Y) >= st.HalfWidth() {
				return fmt.Errorf("%s.split.y: %g is outside the bench (±%g)", p, sp.Y, st.HalfWidth())
			}
			if sp.TipDeg <= 0 || sp.TipDeg > 90 {
				return fmt.Errorf("%s.split.tip_deg: %g is out of range 0..90", p, sp.TipDeg)
			}
		}
		if sw := st.Swivel; sw != nil {
			if st.IsBench() {
				return fmt.Errorf("%s.swivel: only separate seats can turn", p)
			}
			if sw.MassKg < 0 || sw.Price < 0 || sw.SlideBack < 0 {
				return fmt.Errorf("%s.swivel: mass, price and slide_back cannot be negative", p)
			}
		}
		if iso := st.Isofix; iso != nil {
			if !st.IsBench() {
				return fmt.Errorf("%s.isofix: only a bench has places to name", p)
			}
			if !iso.Confidence.Known() {
				return fmt.Errorf("%s.isofix: missing or unknown confidence %q", p, iso.Confidence)
			}
			for _, pl := range iso.Places {
				if !slices.Contains(BenchPlaces, pl) {
					return fmt.Errorf("%s.isofix.places: %q is not one of %v", p, pl, BenchPlaces)
				}
			}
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
		case "frame":
			if err := validateFrame(m); err != nil {
				return err
			}
		case "cylinder":
			if err := validateCylinder(m); err != nil {
				return err
			}
		default:
			return fmt.Errorf("modules[%d] %q: unknown type %q (want box, carcass, frame or cylinder)",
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
		// Walk the whole carrying chain. Translations add, however many of them
		// there are — a tap stowed in a drawer in a slide-out galley is three
		// deep and perfectly well defined. What does not compose is a rotation
		// inside a rotation, so nothing that moves may be carried by a hinge at
		// any level. The depth limit is a guard against a chain nobody can hold
		// in their head, and the seen set against a ring of parts each claiming
		// to be inside the next.
		seen := map[string]bool{m.Name: true}
		for depth := 0; host != ""; depth++ {
			if depth >= maxCarryDepth {
				return fmt.Errorf("modules[%s]: carried through more than %d levels — "+
					"flatten it, nobody can follow that", m.Name, maxCarryDepth)
			}
			carrier, ok := byName[host]
			if !ok {
				return fmt.Errorf("modules[%s]: %q does not exist", m.Name, host)
			}
			if seen[host] {
				return fmt.Errorf("modules[%s]: %q is carried by something that is carried by "+
					"%s — a loop, and nothing in it has a position", m.Name, host, m.Name)
			}
			seen[host] = true
			if carrier.Parent != "" && carrier.MovesWith != "" {
				return fmt.Errorf("modules[%s]: pick one of parent and moves_with — parent "+
					"already means it moves with", carrier.Name)
			}
			if m.Motion != nil && carrier.Motion != nil && carrier.Motion.Kind == "hinge" {
				return fmt.Errorf("modules[%s]: %q hinges, so nothing carried by it can move "+
					"independently", m.Name, carrier.Name)
			}
			host = carrier.Parent
			if host == "" {
				host = carrier.MovesWith
			}
		}
	}
	return nil
}

// maxCarryDepth bounds how deep parent/moves_with chains may go. Three is a
// tap, in a drawer, in a slide-out unit — which is a real thing in this van.
const maxCarryDepth = 4

var carcassFaces = map[string]bool{
	"top": true, "bottom": true, "front": true, "rear": true, "left": true, "right": true,
}

func validateFrame(m Module) error {
	p := "modules[" + m.Name + "]"
	if m.Section[0] <= 0 || m.Section[1] <= 0 {
		return fmt.Errorf("%s: a frame needs section: [depth, thickness] — that is what makes it "+
			"studs and not a slab", p)
	}
	if m.PostCentres <= 0 {
		return fmt.Errorf("%s: a frame needs post_centres", p)
	}
	// The wall is as thick as its members. If the envelope says otherwise, one
	// of the two numbers is wrong and the drawing would hide which.
	if math.Abs(m.Y.Len()-m.Section[1]) > 0.5 {
		return fmt.Errorf("%s: the wall is %.0f thick but its section is %.0f — a frame is exactly "+
			"as thick as the members in it", p, m.Y.Len(), m.Section[1])
	}
	if m.Section[0] >= m.X.Len() {
		return fmt.Errorf("%s: a %.0f deep member does not fit in a %.0f wall",
			p, m.Section[0], m.X.Len())
	}
	if m.Section[0] >= m.ZFromFloor.Len() {
		return fmt.Errorf("%s: a %.0f deep rail does not fit in a %.0f tall wall",
			p, m.Section[0], m.ZFromFloor.Len())
	}
	return nil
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
	// A misspelt face in `panels:` would fall through to the carcass thickness
	// and weigh silently wrong, which is the failure this whole file exists to
	// prevent. Name it or lose it.
	for f, t := range m.Panels {
		if !carcassFaces[f] && f != "divider" {
			return fmt.Errorf("%s: panels[%q] is not a face (want top, bottom, front, rear, "+
				"left, right or divider)", p, f)
		}
		if t <= 0 {
			return fmt.Errorf("%s: panels[%q] is %g — a panel you do not want is an `open:` face, "+
				"not a zero thickness", p, f, t)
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

// The movable row 2 seat is part of the van, not a module, but a route has to be
// able to say "that seat has to be out of the way first". These are its names.
const (
	RightSeat     = "seat_row2_right_cushion"  // 0 = in place, 1 = tipped forward
	RightBackrest = "seat_row2_right_backrest" // 0 = folded, 1 = upright
)

// PartName is what a name used in a requires list is called in the model.
func PartName(name string) string {
	if strings.HasPrefix(name, "seat_") {
		return name
	}
	return "module_" + name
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
	if s.Seating.Row2.Split != nil {
		byName[RightSeat], byName[RightBackrest] = true, true
	}
	for i, it := range r.Items {
		if it.From != "" && !byName[it.From] {
			return fmt.Errorf("routes.items[%d] %q: starts from unknown module %q", i, it.Name, it.From)
		}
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
