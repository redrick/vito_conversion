package model

import (
	"fmt"

	"vito/internal/geom"
	"vito/internal/spec"
)

// Hardware is the ironmongery: the runners a drawer rides on and the handle you
// pull it by. None of it is in the spec as a module, because none of it is a
// decision — it follows from the box and its motion, and anything derived is
// one fewer number that can drift away from the thing it describes.

const (
	colSlide  = "#9aa3ad"
	colHandle = "#3c4148"
)

// runner is one member of a slide pair, in the module's rest coordinates.
type runner struct {
	suffix, label string
	min, max      geom.Vec3
	moving        bool // travels with the drawer rather than with the van
}

// runnersFor returns the four boxes a drawer's pair of slides occupies: a fixed
// and a moving member on each side. Fixed members stay where the cabinet is;
// moving ones go with the box, which is what you watch when the drawer comes
// out and the rails stay behind.
func runnersFor(m spec.Module, floorZ float64) []runner {
	mo := m.Motion
	if mo == nil || mo.Kind != "slide" {
		return nil
	}
	sl := mo.SlideOf()
	if sl.Mount == "none" {
		return nil
	}

	x := spec.Range{m.X[0], m.X[1]}
	y := spec.Range{m.Y[0], m.Y[1]}
	z := spec.Range{floorZ + m.ZFromFloor[0], floorZ + m.ZFromFloor[1]}

	// The runner runs along the travel axis; the pair is spaced along the other
	// horizontal one.
	along, across := x, y
	if mo.Axis == "y" {
		along, across = y, x
	}

	v := func(a, b, c float64, axisIsX bool) geom.Vec3 {
		if axisIsX {
			return geom.Vec3{X: a, Y: b, Z: c}
		}
		return geom.Vec3{X: b, Y: a, Z: c}
	}
	alongIsX := mo.Axis != "y"

	var out []runner
	// Split the stack in two: the lower half is bolted down, the upper half
	// carries the drawer. A three-part slide is more layers than that, but two
	// is enough to see which bit stays behind.
	half := sl.Height / 2

	switch sl.Mount {
	case "side":
		// One each side, on the faces the drawer passes between. Vertically
		// centred: a runner at the middle of a deep box is the one that does not
		// care whether it is loaded at the front or the back.
		zc := (z[0] + z[1]) / 2
		z0, z1 := zc-sl.Height/2, zc+sl.Height/2
		w := sl.Width
		// Outboard half is bolted to the cabinet, inboard half to the drawer.
		for _, side := range []struct {
			name                             string
			fixed0, fixed1, moving0, moving1 float64
		}{
			{"left", across[0] - w, across[0] - w/2, across[0] - w/2, across[0]},
			{"right", across[1] + w/2, across[1] + w, across[1], across[1] + w/2},
		} {
			out = append(out,
				runner{
					suffix: "slide_" + side.name + "_fixed",
					label:  side.name + " runner, cabinet member",
					min:    v(along[0], side.fixed0, z0, alongIsX),
					max:    v(along[1], side.fixed1, z1, alongIsX),
				},
				runner{
					suffix: "slide_" + side.name + "_moving",
					label:  side.name + " runner, drawer member",
					min:    v(along[0], side.moving0, z0, alongIsX),
					max:    v(along[1], side.moving1, z1, alongIsX),
					moving: true,
				})
		}
	default: // bottom
		// Flat under the box, inset from both sides. Costs plinth height and no
		// width at all, which is the trade a van wants.
		for _, side := range []struct {
			name   string
			c0, c1 float64
		}{
			{"left", across[0] + sl.Inset, across[0] + sl.Inset + sl.Width},
			{"right", across[1] - sl.Inset - sl.Width, across[1] - sl.Inset},
		} {
			out = append(out,
				runner{
					suffix: "slide_" + side.name + "_fixed",
					label:  side.name + " runner, floor member",
					min:    v(along[0], side.c0, z[0]-sl.Height, alongIsX),
					max:    v(along[1], side.c1, z[0]-half, alongIsX),
				},
				runner{
					suffix: "slide_" + side.name + "_moving",
					label:  side.name + " runner, drawer member",
					min:    v(along[0], side.c0, z[0]-half, alongIsX),
					max:    v(along[1], side.c1, z[0], alongIsX),
					moving: true,
				})
		}
	}
	return out
}

// handleFor returns the pull on the face you open the drawer from — the face
// the motion moves towards. It is 20 mm proud, which is 20 mm of something
// else's space, and the only way to find that out is to draw it.
func handleFor(m spec.Module, floorZ float64) *runner {
	mo := m.Motion
	if mo == nil || m.HandleKind() != "pull" {
		return nil
	}
	const proud, tall = 20.0, 30.0

	x := spec.Range{m.X[0], m.X[1]}
	y := spec.Range{m.Y[0], m.Y[1]}
	z := spec.Range{floorZ + m.ZFromFloor[0], floorZ + m.ZFromFloor[1]}

	// A handle cannot be wider than the face it is screwed to. 160 is the size
	// you buy; on a 120 mm bin front you buy a smaller one.
	face := y.Len()
	if mo.Axis == "y" {
		face = x.Len()
	}
	wide := 160.0
	if face-40 < wide {
		wide = face - 40
	}
	if wide < 60 {
		return nil // too narrow for a handle; it gets a finger notch
	}
	// Handles go near the top of a drawer front and in the middle of a door.
	zc := z[1] - 80
	if mo.Kind == "hinge" || z.Len() < 200 {
		zc = (z[0] + z[1]) / 2
	}
	z0, z1 := zc-tall/2, zc+tall/2

	switch {
	case mo.Kind == "slide" && mo.Axis == "x":
		// Pulled rearward, so the handle is on the rear face.
		yc := (y[0] + y[1]) / 2
		if mo.Amount < 0 {
			return &runner{"handle", "handle", geom.Vec3{X: x[0] - proud, Y: yc - wide/2, Z: z0},
				geom.Vec3{X: x[0], Y: yc + wide/2, Z: z1}, true}
		}
		return &runner{"handle", "handle", geom.Vec3{X: x[1], Y: yc - wide/2, Z: z0},
			geom.Vec3{X: x[1] + proud, Y: yc + wide/2, Z: z1}, true}
	case mo.Kind == "slide" && mo.Axis == "y":
		xc := (x[0] + x[1]) / 2
		if mo.Amount < 0 {
			return &runner{"handle", "handle", geom.Vec3{X: xc - wide/2, Y: y[0] - proud, Z: z0},
				geom.Vec3{X: xc + wide/2, Y: y[0], Z: z1}, true}
		}
		return &runner{"handle", "handle", geom.Vec3{X: xc - wide/2, Y: y[1], Z: z0},
			geom.Vec3{X: xc + wide/2, Y: y[1] + proud, Z: z1}, true}
	}
	return nil
}

// addHardware draws every runner and pull. The moving members follow their
// drawer; the fixed ones stay put, which is the whole point of showing them.
func (m *Model) addHardware(s *spec.Spec, floorZ float64) {
	for _, mod := range s.Modules {
		if mod.Motion == nil {
			continue
		}
		sl := mod.Motion.SlideOf()
		pieces := runnersFor(mod, floorZ)
		if h := handleFor(mod, floorZ); h != nil {
			pieces = append(pieces, *h)
		}
		for _, r := range pieces {
			colour, note := colSlide, slideNote(mod, sl)
			if r.suffix == "handle" {
				colour, note = colHandle, "Pull, 160 x 30, standing 20 proud of the face. "+
					"It is the first thing anything else in front of this has to clear."
			}
			// A fixed member belongs to the van, not to the drawer: it must NOT
			// inherit the drawer's own travel. It does still follow whatever
			// carries the drawer — a runner inside the galley goes out with it.
			// And it stays behind when the drawer is lifted off, so it comes out
			// with the carcass it is screwed to.
			follows, stage := "module_"+mod.Name, s.RemovalStageOf(mod)
			if !r.moving {
				follows = ""
				if host := mod.Parent + mod.MovesWith; host != "" {
					follows = "module_" + host
					stage = s.RemovalStageOf(mod)
				} else {
					stage = spec.RemovalFrame
				}
			}
			// The ironmongery is steel and should say so. It is 17 kg across this
			// build — more than the whole bed — and drawn in a pastel palette it
			// looked like more plywood. The pair's mass is split between its two
			// members so the legend totals the same steel the weight report does,
			// rather than counting each runner twice.
			material, kg := "steel", 0.0
			if r.suffix != "handle" {
				kg = slidePairKg(mod, sl) / 4 // two sides, two members each
			}
			m.add(Part{
				Name:     "hw_" + mod.Name + "_" + r.suffix,
				Label:    mod.Name + " — " + r.label,
				Group:    GroupBuild,
				Colour:   colour,
				Opacity:  1,
				Visible:  true,
				Mesh:     geom.Box(r.min, r.max),
				Note:     note,
				Follows:  follows,
				Removal:  stage,
				Material: material,
				Kg:       kg,
				Module:   mod.Name,
			})
		}
	}
}

func slideNote(mod spec.Module, sl spec.Slide) string {
	kg := ""
	if sl.Capacity > 0 {
		kg = fmt.Sprintf(" Rated pair: %.0f kg.", sl.Capacity)
	}
	switch sl.Mount {
	case "side":
		return fmt.Sprintf("Side-mounted runner, %.1f mm per side and %.0f tall, "+
			"vertically centred. It costs %.1f mm of width off each side of the opening — "+
			"the box is %.0f wide, the hole it needs is %.0f.%s",
			sl.Width, sl.Height, sl.Width, mod.Y.Len(), mod.Y.Len()+2*sl.Width, kg)
	default:
		return fmt.Sprintf("Bottom-mounted runner, %.0f wide, inset %.0f from each side, "+
			"in a %.0f mm stack under the box. Costs height, not width, which is the "+
			"right way round in a van.%s", sl.Width, sl.Inset, sl.Height, kg)
	}
}
