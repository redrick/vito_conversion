package model

import (
	"strings"
	"testing"

	"vito/internal/spec"
)

// twoModules puts a pair of modules in the real van and checks them against
// each other. Everything else about the spec is left alone.
func twoModules(t *testing.T, a, b spec.Module) []Finding {
	t.Helper()
	s := loadReal(t)
	s.Modules = []spec.Module{a, b}
	return Check(s)
}

func plainBox(name string, x, y, z spec.Range) spec.Module {
	return spec.Module{Name: name, Type: "box", X: x, Y: y, ZFromFloor: z}
}

func clashBetween(fs []Finding, a, b string) *Finding {
	for i := range fs {
		if (fs[i].Module == a && fs[i].Against == b) || (fs[i].Module == b && fs[i].Against == a) {
			return &fs[i]
		}
	}
	return nil
}

// The point of the whole exercise: two things in the same place.
func TestOverlappingModulesAreABlocker(t *testing.T) {
	fs := twoModules(t,
		plainBox("first", spec.Range{2500, 3000}, spec.Range{-400, 0}, spec.Range{0, 500}),
		plainBox("second", spec.Range{2900, 3400}, spec.Range{-400, 0}, spec.Range{0, 500}))
	f := clashBetween(fs, "first", "second")
	if f == nil || f.Severity != Blocker {
		t.Fatalf("100mm of shared volume should be a blocker, got %+v", f)
	}
	if f.Overlap < 99 || f.Overlap > 101 {
		t.Errorf("overlap reported as %.1f, want about 100", f.Overlap)
	}
}

func TestPartsThatMerelyTouchAreLeftAlone(t *testing.T) {
	fs := twoModules(t,
		plainBox("first", spec.Range{2500, 3000}, spec.Range{-400, 0}, spec.Range{0, 500}),
		plainBox("second", spec.Range{3000, 3400}, spec.Range{-400, 0}, spec.Range{0, 500}))
	if f := clashBetween(fs, "first", "second"); f != nil {
		t.Errorf("abutting modules are not a clash: %s", f.Message)
	}
}

// A drawer that is clear where it sits and fouls something when it is opened is
// the failure a static drawing cannot show, and the reason the checker drives
// every motion through its whole travel.
func TestADrawerThatOpensIntoSomethingIsCaught(t *testing.T) {
	drawer := plainBox("drawer", spec.Range{2500, 3000}, spec.Range{-400, 0}, spec.Range{0, 500})
	drawer.Motion = &spec.Motion{Kind: "slide", Axis: "x", Amount: 400, Label: "Drawer"}
	blocker := plainBox("wall", spec.Range{3200, 3400}, spec.Range{-400, 0}, spec.Range{0, 500})

	fs := twoModules(t, drawer, blocker)
	f := clashBetween(fs, "drawer", "wall")
	if f == nil {
		t.Fatal("a drawer opening into a fixed box should be reported")
	}
	if !strings.Contains(f.Message, "Drawer") {
		t.Errorf("the finding should name the movement that causes it: %s", f.Message)
	}
}

// Declaring what has to move first is how you fix such a report — and the
// checker has to honour the declaration, or nobody will make it.
func TestRequiresClearsTheWay(t *testing.T) {
	drawer := plainBox("drawer", spec.Range{2500, 3000}, spec.Range{-400, 0}, spec.Range{0, 500})
	drawer.Motion = &spec.Motion{Kind: "slide", Axis: "x", Amount: 400,
		Requires: []spec.Requires{{Part: "gate", At: 1}}}
	gate := plainBox("gate", spec.Range{3200, 3400}, spec.Range{-400, 0}, spec.Range{0, 500})
	gate.Motion = &spec.Motion{Kind: "slide", Axis: "y", Amount: 500}

	if f := clashBetween(twoModules(t, drawer, gate), "drawer", "gate"); f != nil {
		t.Errorf("the gate is declared to move first: %s", f.Message)
	}
}

// The inside of a cupboard is a hole. Things in it are stored, not clashing.
func TestSomethingInsideACarcassIsNotAClash(t *testing.T) {
	box := spec.Module{Name: "cupboard", Type: "carcass", Thickness: 12,
		X: spec.Range{2500, 3000}, Y: spec.Range{-400, 0}, ZFromFloor: spec.Range{0, 500}}
	contents := plainBox("jerrycan", spec.Range{2600, 2900}, spec.Range{-350, -50}, spec.Range{20, 400})

	if f := clashBetween(twoModules(t, box, contents), "cupboard", "jerrycan"); f != nil {
		t.Errorf("a can inside a cupboard is storage, not a clash: %s", f.Message)
	}
}

func TestSomethingTooBigForACarcassStillHitsThePanels(t *testing.T) {
	box := spec.Module{Name: "cupboard", Type: "carcass", Thickness: 12,
		X: spec.Range{2500, 3000}, Y: spec.Range{-400, 0}, ZFromFloor: spec.Range{0, 500}}
	// 60mm too long for the inside of it.
	contents := plainBox("crate", spec.Range{2500, 2960}, spec.Range{-350, -50}, spec.Range{20, 400})

	if f := clashBetween(twoModules(t, box, contents), "cupboard", "crate"); f == nil {
		t.Error("something longer than the inside of the box should hit an end panel")
	}
}

// -----------------------------------------------------------------------------
// Hardware
// -----------------------------------------------------------------------------

// A drawer is a box on runners, and the runners take room the box does not.
func TestASlidingDrawerGetsRunners(t *testing.T) {
	s := loadReal(t)
	m := Build(s)
	for _, want := range []string{
		"hw_clothes_drawer_slide_left_fixed",
		"hw_clothes_drawer_slide_left_moving",
		"hw_clothes_drawer_slide_right_fixed",
		"hw_clothes_drawer_slide_right_moving",
	} {
		find(t, m, want)
	}
}

// The cabinet member stays with the van when the drawer goes; that is what
// makes it a slide rather than a shelf.
func TestTheFixedRunnerDoesNotFollowTheDrawer(t *testing.T) {
	m := Build(loadReal(t))
	fixed := find(t, m, "hw_clothes_drawer_slide_left_fixed")
	moving := find(t, m, "hw_clothes_drawer_slide_left_moving")
	if fixed.Follows == "module_clothes_drawer" {
		t.Error("the cabinet member must not travel with the drawer")
	}
	if moving.Follows != "module_clothes_drawer" {
		t.Errorf("the drawer member should follow the drawer, follows %q", moving.Follows)
	}
}

// overArchBin is a bin sitting on top of the wheel arch, where the side lockers
// used to be. Built here rather than borrowed from the spec on purpose: the
// rule under test is about the arch being a dome, and it must keep being tested
// whether or not the layout currently happens to put a bin there. Pointing this
// at a real module is how it broke when the side lockers were deleted for
// weight.
func overArchBin(mount string) spec.Module {
	return spec.Module{
		Name: "test_arch_bin", Type: "box", Material: "ply_poplar",
		X:          spec.Range{2700, 4050},
		Y:          spec.Range{-775, -655},
		ZFromFloor: spec.Range{320, 555},
		Motion: &spec.Motion{
			Kind: "slide", Axis: "x", Amount: 1200, Label: "test bin",
			Slide: &spec.Slide{Mount: mount, Capacity: 40},
		},
	}
}

// Runners under a bin that sits on the wheel arch is the mistake this catches:
// there is nothing under it to bolt them to, only arch.
func TestRunnersUnderABinOnTheArchWouldFoulIt(t *testing.T) {
	s := loadReal(t)
	s.Modules = append(s.Modules, overArchBin("bottom"))

	f := has(Check(s), Blocker, "wheel arch")
	if f == nil {
		t.Fatal("bottom-mounted runners on a bin over the arch should foul it")
	}
	if !strings.Contains(f.Message, "runner") {
		t.Errorf("the finding should name the runner, not the bin: %s", f.Message)
	}

	// Side-mounted, the same bin is fine — which is the reason the rule exists
	// rather than a blanket ban on bins over the arch.
	s2 := loadReal(t)
	s2.Modules = append(s2.Modules, overArchBin("side"))
	for _, f := range Check(s2) {
		if f.Severity == Blocker && f.Module == "test_arch_bin" {
			t.Errorf("side-mounted, the bin should clear: %s", f.Message)
		}
	}
}

// Foam shoved along a deck has no ironmongery, and drawing some would report
// clashes against a thing that does not exist.
func TestAMotionCanDeclareItHasNoHardware(t *testing.T) {
	m := Build(loadReal(t))
	for _, p := range m.Parts {
		if strings.HasPrefix(p.Name, "hw_mattress_") {
			t.Errorf("the mattress should have no hardware, found %s", p.Name)
		}
	}
}

// A proud handle is 20mm of somebody else's space. Where there is no space, the
// pull has to be recessed — and the model has to know the difference.
func TestFlushPullsAreNotDrawn(t *testing.T) {
	m := Build(loadReal(t))
	for _, p := range m.Parts {
		if strings.HasPrefix(p.Name, "hw_kitchen_drawer_food_handle") {
			t.Error("the galley's side drawers open into the clothes drawer: no proud handle")
		}
	}

	// Every drawer in the build is flush today, so the positive case is made
	// rather than borrowed — otherwise "no handle was drawn" passes for the
	// happy reason and the broken one alike.
	s := loadReal(t)
	proud := overArchBin("side")
	proud.Name, proud.Handle = "test_proud_bin", "pull"
	s.Modules = append(s.Modules, proud)
	find(t, Build(s), "hw_test_proud_bin_handle")
}

// -----------------------------------------------------------------------------
// The carcass as one piece
// -----------------------------------------------------------------------------

// A conversion you cannot remove is not reversible, whatever the bolts say.
func TestTheCarcassFitsBackOutOfTheDoors(t *testing.T) {
	s := loadReal(t)
	size := FixtureEnvelope(s, s.Interior.FloorTopZ.Value)
	if size[0] == 0 {
		t.Fatal("nothing is marked as a fixture, so nothing measures the assembly")
	}
	rd := s.Apertures.RearDoors
	if size[1] > rd.Width.Value {
		t.Errorf("the carcass is %.0f wide against a %.0f opening", size[1], rd.Width.Value)
	}
	if size[2] > rd.Height.Value {
		t.Errorf("the carcass is %.0f high against a %.0f opening", size[2], rd.Height.Value)
	}
}

func TestAnOversizeCarcassIsABlocker(t *testing.T) {
	s := loadReal(t)
	// A platform as wide as the deck: it would never come back out.
	s.Modules = []spec.Module{{
		Name: "platform", Type: "box", Fixture: true,
		X: spec.Range{2420, 4157}, Y: spec.Range{-710, 710}, ZFromFloor: spec.Range{0, 600},
	}}
	f := has(Check(s), Blocker, "rear door aperture")
	if f == nil {
		t.Fatal("a 1420-wide assembly should not fit through a 1300 opening")
	}
	if !strings.Contains(f.Message, "sections") {
		t.Errorf("the finding should say what to do about it: %s", f.Message)
	}
}

// The bed is carried at its edges, not only down the middle: the deck runs to
// 710 each side and the uprights stop at 625, so something has to bridge that.
func TestTheBedEdgeHasSomethingUnderIt(t *testing.T) {
	// Whatever the skeleton is made of, SOMETHING has to reach out under the
	// edge of the deck. Found by shape rather than by name, so the test still
	// means the same thing in every variant.
	s := loadReal(t)
	var deck, bearer *spec.Module
	for i := range s.Modules {
		if s.Modules[i].Name == "bed_deck" {
			deck = &s.Modules[i]
		}
	}
	if deck == nil {
		t.Fatal("expected a bed deck")
	}
	for i := range s.Modules {
		m := &s.Modules[i]
		if m.ZFromFloor[1] == deck.ZFromFloor[0] && m.Y[0] <= deck.Y[0]+1 && m.Y[1] < 0 {
			bearer = m
			break
		}
	}
	if bearer == nil {
		t.Fatal("nothing reaches out under the left edge of the deck")
	}
	if bearer.Y[0] > deck.Y[0]+1 {
		t.Errorf("the bearer stops at %.0f but the deck runs out to %.0f", bearer.Y[0], deck.Y[0])
	}
	if bearer.ZFromFloor[1] != deck.ZFromFloor[0] {
		t.Errorf("the bearer tops out at %.0f, the deck starts at %.0f — it is not carrying it",
			bearer.ZFromFloor[1], deck.ZFromFloor[0])
	}
}
