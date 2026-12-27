package model

import (
	"math"
	"testing"

	"vito/internal/spec"
)

// Nothing may be carried out twice, and nothing may be left in the van. The
// first version of StripPlan folded each fitting into its host as it met it,
// which silently dropped 18 kg — every fitting listed AFTER the thing that
// carries it was added to a total already used. A strip-out plan that loses a
// galley is worse than none, so this is the test that matters here.
func TestEveryKilogramLeavesTheVanExactlyOnce(t *testing.T) {
	s := loadReal(t)
	w := Weigh(s)
	st := StripPlan(s)

	want := w.BuildKg + w.GearKg
	if math.Abs(st.TotalKg-want) > 0.05 {
		t.Errorf("the strip-out carries %.2f kg but the van holds %.2f kg of build and gear "+
			"— %.2f kg is either counted twice or still in there",
			st.TotalKg, want, st.TotalKg-want)
	}
}

// A screwed-in fitting leaves inside its host. One that has its own runners
// does not: you pull it off them first, which is the whole reason the galley is
// a 24 kg lift and not a 35 kg one.
func TestAFittingLeavesInsideItsHostUnlessItHasItsOwnRunners(t *testing.T) {
	s := loadReal(t)
	st := StripPlan(s)

	lifted := map[string]bool{}
	for _, l := range st.Lifts {
		lifted[l.Name] = true
	}
	for _, m := range s.Modules {
		if m.Parent == "" {
			continue
		}
		switch own := ridesOutOnItsOwnRunners(m); {
		case own && !lifted[m.Name]:
			t.Errorf("%s runs on its own slides but is being carried out inside %s",
				m.Name, m.Parent)
		case !own && lifted[m.Name]:
			t.Errorf("%s is screwed into %s — it is not a separate trip to the driveway",
				m.Name, m.Parent)
		}
	}

	// The galley still carries everything with no runners of its own: the
	// stove, the sink, the can, the tap, the worktops and the sink cupboard.
	var galley Lift
	for _, l := range st.Lifts {
		if l.Name == "kitchen_drawer" {
			galley = l
		}
	}
	var panels float64
	for _, p := range Weigh(s).Parts {
		if p.Name == "kitchen_drawer" {
			panels = p.Kg
		}
	}
	if galley.Kg <= panels*1.5 {
		t.Errorf("the galley lifts at %.1f kg against %.1f kg of its own panels — too light to "+
			"be carrying the stove, sink and can that are screwed into it", galley.Kg, panels)
	}
}

// Every fixture is carried out in exactly one section, and every section is a
// lift one person can actually make. Assembled as a single frame this was 33 kg
// at 1737 mm against a 10.6 kg limit — the whole point of naming the sections
// is that the bolts come undone before the frame does.
func TestTheFrameComesOutInSectionsOnePersonCanCarry(t *testing.T) {
	s := loadReal(t)
	st := StripPlan(s)

	parts, sections := 0, 0
	for _, l := range st.Lifts {
		if l.Stage != spec.RemovalFrame {
			continue
		}
		sections++
		parts += l.Parts
		if !l.Solo() {
			t.Errorf("frame section %q is %.1f kg at %.0f mm, over the %.1f kg one person "+
				"can carry at that length", l.Name, l.Kg, l.LongMm, l.LimitKg)
		}
	}
	if sections < 2 {
		t.Errorf("the frame comes out in %d section(s) — one piece is what nobody can lift",
			sections)
	}

	var fixtures int
	for _, m := range s.Modules {
		if m.Fixture && m.Parent == "" {
			fixtures++
		}
	}
	if parts != fixtures {
		t.Errorf("the frame sections account for %d parts but %d modules are fixtures — "+
			"something is being carried twice or left behind", parts, fixtures)
	}

	// A fixture must never be reported as its own free-standing lift unless it
	// is genuinely a section of one, or the plan quietly turns a bolted frame
	// into a pile of conveniently light panels.
	for _, l := range st.Lifts {
		if l.Stage == spec.RemovalFrame && l.Parts == 0 {
			t.Errorf("%s is in the frame stage but belongs to no section", l.Name)
		}
	}
}

// Naming a section is a claim that those bolts undo. An unnamed fixture is the
// pessimistic case and must stay lumped with the other unnamed ones.
func TestUnnamedFixturesStayBoltedTogether(t *testing.T) {
	s := loadReal(t)
	mods := make([]spec.Module, len(s.Modules))
	copy(mods, s.Modules)
	for i := range mods {
		mods[i].Assembly = ""
	}
	stripped := *s
	stripped.Modules = mods

	st := StripPlan(&stripped)
	n := 0
	for _, l := range st.Lifts {
		if l.Stage == spec.RemovalFrame {
			n++
		}
	}
	if n != 1 {
		t.Errorf("with no assembly names the frame should be %d lift, got %d — an unnamed "+
			"fixture must not be assumed to come apart", 1, n)
	}
}

// Longer is always harder, never easier. A limit that rose with length would
// wave through exactly the panels that hurt people.
func TestTheLiftLimitOnlyFallsAsThingsGetLonger(t *testing.T) {
	prev := math.Inf(1)
	for mm := 200.0; mm <= 2400; mm += 50 {
		got := soloLimitKg(mm)
		if got > prev {
			t.Fatalf("limit rises from %.1f kg to %.1f kg at %.0f mm", prev, got, mm)
		}
		if got <= 0 {
			t.Fatalf("limit is %.1f kg at %.0f mm", got, mm)
		}
		prev = got
	}
	if soloLimitKg(500) != 25 {
		t.Errorf("a compact load should get the full 25 kg, got %.1f", soloLimitKg(500))
	}
	if soloLimitKg(2400) >= 25 {
		t.Errorf("a 2.4 m panel should not be a 25 kg lift, got %.1f", soloLimitKg(2400))
	}
}

// A drawer comes off its runners with the runners still bolted to it, so the
// steel is part of that lift and is not a separate trip.
func TestRunnersRideOutWithTheirDrawer(t *testing.T) {
	s := loadReal(t)
	st := StripPlan(s)
	w := Weigh(s)

	panels := 0.0
	for _, p := range w.Parts {
		if p.Name == "clothes_drawer" {
			panels = p.Kg
		}
	}
	var lift Lift
	for _, l := range st.Lifts {
		if l.Name == "clothes_drawer" {
			lift = l
		}
	}
	if lift.Kg <= panels {
		t.Errorf("clothes_drawer lifts at %.2f kg but its panels alone are %.2f — the runner "+
			"pair comes out bolted to it", lift.Kg, panels)
	}
	for _, l := range st.Lifts {
		if l.Name == "clothes_drawer — runners" {
			t.Error("runners are listed as a lift of their own")
		}
	}
}

func TestTheStripOutIsFlaggedWhenOnePersonCannotDoIt(t *testing.T) {
	s := loadReal(t)
	st := StripPlan(s)
	found := Check(s)

	over := map[string]bool{}
	for _, l := range st.Lifts {
		if !l.Solo() {
			over[l.Name] = true
		}
	}
	reported := map[string]bool{}
	for _, f := range found {
		if f.Against == "one person, STK strip-out" && f.Severity != Note {
			reported[f.Module] = true
		}
	}
	for name := range over {
		if !reported[name] {
			t.Errorf("%s is over one person's limit but Check says nothing", name)
		}
	}
	for name := range reported {
		if !over[name] {
			t.Errorf("Check flags %s but the plan says it is liftable", name)
		}
	}
}
