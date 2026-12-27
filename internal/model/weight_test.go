package model

import (
	"math"
	"testing"

	"vito/internal/spec"
)

// The build number is the one this whole project gets judged on, and every
// module kit on the market quotes it without the crate and the battery sitting
// inside. These tests hold that line: gear is weighed, gear is placed, gear is
// not carpentry.

func TestGearIsWeighedButIsNotPartOfTheBuild(t *testing.T) {
	s := loadReal(t)
	w := Weigh(s)

	if w.GearKg <= 0 {
		t.Fatalf("nothing is marked gear; the split cannot be doing anything")
	}
	if math.Abs(w.TotalKg-(w.BuildKg+w.GearKg+w.PayloadKg+w.VanKg)) > 1e-6 {
		t.Errorf("total %.3f is not build %.3f + gear %.3f + payload %.3f + van %.3f",
			w.TotalKg, w.BuildKg, w.GearKg, w.PayloadKg, w.VanKg)
	}

	var gearSum, buildSum float64
	for _, p := range w.Parts {
		if p.Gear {
			gearSum += p.Kg
		} else if !p.Van {
			buildSum += p.Kg
		}
	}
	if math.Abs(gearSum-w.GearKg) > 1e-6 || math.Abs(buildSum-w.BuildKg) > 1e-6 {
		t.Errorf("part flags disagree with the totals: gear %.3f vs %.3f, build %.3f vs %.3f",
			gearSum, w.GearKg, buildSum, w.BuildKg)
	}
}

func TestTheThingsYouCarryOutAreMarkedGear(t *testing.T) {
	s := loadReal(t)
	w := Weigh(s)

	// Lift these out and the van is unchanged. Anything that needs a screwdriver
	// — the stove, the sink, the tap — deliberately is not on this list.
	want := map[string]bool{"dog_crate": true, "cooler": true, "jackery": true}
	for _, p := range w.Parts {
		if want[p.Name] && !p.Gear {
			t.Errorf("%s is something you carry, not something you build", p.Name)
		}
		if !want[p.Name] && p.Gear && p.Name != "cooler_lid" {
			t.Errorf("%s is marked gear — is it really unbolted?", p.Name)
		}
	}
}

// ByMaterial answers "what would this build weigh cut from a different sheet",
// so a cooler in it would make every alternative look wrong by the same 9 kg.
func TestByMaterialAccountsForTheBuildAndNothingElse(t *testing.T) {
	s := loadReal(t)
	w := Weigh(s)

	var sum float64
	for _, kg := range w.ByMaterial {
		sum += kg
	}
	if math.Abs(sum-w.BuildKg) > 1e-6 {
		t.Errorf("materials add to %.3f but the build is %.3f", sum, w.BuildKg)
	}
}

// Gear leaves the build total but not the axles: 33 kg of crate and battery
// still press on the tyres and still drag the centre of gravity aft.
func TestGearStillLoadsTheAxles(t *testing.T) {
	s := loadReal(t)
	w := Weigh(s)

	if math.Abs(w.FrontKg+w.RearKg-w.TotalKg) > 1e-6 {
		t.Errorf("axle loads %.3f + %.3f do not carry the total %.3f",
			w.FrontKg, w.RearKg, w.TotalKg)
	}

	stripped := *s
	mods := make([]spec.Module, 0, len(s.Modules))
	for _, m := range s.Modules {
		if m.Gear {
			continue
		}
		mods = append(mods, m)
	}
	stripped.Modules = mods
	without := Weigh(&stripped)

	if without.RearKg >= w.RearKg {
		t.Errorf("taking the gear out did not lighten the rear axle: %.1f then %.1f",
			w.RearKg, without.RearKg)
	}
	if without.BuildKg != w.BuildKg {
		t.Errorf("removing gear changed the build weight: %.3f then %.3f",
			w.BuildKg, without.BuildKg)
	}
}

// A deck with 20% of its area cut out cannot weigh more than the same deck
// with none of it cut out. Counted solid, bed_deck came to 16.4 kg against the
// 15.4 kg of a plain 18 mm sheet the same size — the battens under it were
// weighed and the slat gaps were not, so the ventilation was pure cost.
func TestSlattedDeckWeighsLessThanTheSheetItReplaces(t *testing.T) {
	s := loadReal(t)
	w := Weigh(s)

	var deck *Weighed
	for i := range w.Parts {
		if w.Parts[i].Name == "bed_deck" {
			deck = &w.Parts[i]
		}
	}
	if deck == nil {
		t.Fatal("no bed_deck in the weights")
	}

	var mod spec.Module
	for _, m := range s.Modules {
		if m.Name == "bed_deck" {
			mod = m
		}
	}
	ply, ok := s.MaterialByName(mod.Material)
	if !ok {
		t.Fatalf("bed_deck has no material %q", mod.Material)
	}

	// The thing it is an alternative to: one flat 18 mm poplar sheet, no
	// battens, no gaps. A slat base is mostly air, so it has to come in well
	// under half of that — at or above it, the gaps are not being counted.
	poplar, ok := s.MaterialByName("ply_poplar")
	if !ok {
		t.Fatal("no ply_poplar to compare against")
	}
	sheet := mod.X.Len() * mod.Y.Len() * 18 * poplar.Density / 1e9
	if deck.Kg >= sheet/2 {
		t.Errorf("bed_deck weighs %.2f kg against %.2f kg for a solid 18 mm poplar sheet of "+
			"the same plan — a base that is half air cannot be half a sheet", deck.Kg, sheet)
	}
	if ply.Density <= 0 {
		t.Errorf("bed_deck material %q has no density", mod.Material)
	}
}

// The viewer colours by material and totals its legend from the parts, so the
// parts have to add up to the same build the weight report prints. They did
// not: a bought carcass has one catalogue mass and no material to divide by, so
// copying the module's mass onto each of its panels counted a 1.5 kg stove six
// times. A legend that disagrees with the report is worse than no legend.
func TestThePartsAddUpToTheWeightReport(t *testing.T) {
	s := loadReal(t)
	w := Weigh(s)
	m := Build(s)

	var parts float64
	for _, p := range m.Parts {
		if p.Group == GroupBuild {
			parts += p.Kg
		}
	}
	want := w.BuildKg + w.GearKg
	if math.Abs(parts-want) > 0.5 {
		t.Errorf("the drawn parts weigh %.2f kg but the build is %.2f kg — the model on screen "+
			"and the model in the report are not the same model", parts, want)
	}
}

// Anything drawn as part of the build should say what it is made of, or the
// legend quietly under-reports and the 3D shows a material that is not there.
func TestDrawnBuildPartsKnowTheirMaterial(t *testing.T) {
	s := loadReal(t)
	for _, p := range Build(s).Parts {
		if p.Group != GroupBuild || p.Kg == 0 {
			continue
		}
		if p.Material == "" {
			t.Errorf("%s weighs %.2f kg but names no material", p.Name, p.Kg)
		}
	}
}

func TestGearGetsItsOwnBucket(t *testing.T) {
	s := loadReal(t)
	w := Weigh(s)

	g := w.ByGroup()
	if math.Abs(g["gear"]-w.GearKg) > 1e-6 {
		t.Errorf("gear bucket %.3f is not the gear total %.3f", g["gear"], w.GearKg)
	}
	for name, kg := range g {
		if name == "gear" {
			continue
		}
		if kg < 0 {
			t.Errorf("group %q is negative: %.3f", name, kg)
		}
	}
}
