package model

import (
	"math"
	"strings"
	"testing"

	"vito/internal/spec"
)

// Every skeleton builds THE SAME WALL: five posts at 434 centres across the
// 1737, plus one top rail. Only the section changes with the material.
//
// This is here because it was not true, and nothing caught it. The timber wall
// modelled studs at 500 centres plus a rail; the aluminium wall modelled four
// posts at 600 centres plus a rail, at a solid_fraction that matched neither
// its own note nor the profile's real 1.55 kg/m — it came out at 6.30 kg/m,
// four times over. The alu skeleton therefore read 38 kg heavier than the
// timber one, and almost none of that was aluminium: it was a different frame.
//
// A variant comparison is worth nothing unless the thing being compared is held
// still, so this test holds it still.

// wallSection is what one metre of each material's wall member weighs.
//
//	spruce      45 x 20 on edge          = 0.045 x 0.020 x 470
//	alu_profile 40 x 40 T-slot, slot 8   = catalogue, and 0.36 of solid
var wallSection = map[string]float64{
	"spruce":      0.423,
	"alu_profile": 1.55,
}

// The reference frame, and the only place these numbers are written down.
const (
	wallPostCentres = 434.0
	wallRails       = 1.0
)

func wallModules(s *spec.Spec) map[string]spec.Module {
	out := map[string]spec.Module{}
	for _, m := range s.Modules {
		if !m.Fixture || wallSection[m.Material] == 0 {
			continue
		}
		if !strings.Contains(m.Name, "post") {
			continue
		}
		// Key by role, not by name: frame_post_centre and alu_post_centre are
		// the same wall in two materials.
		out[strings.TrimPrefix(strings.TrimPrefix(m.Name, "frame_post_"), "alu_post_")] = m
	}
	return out
}

// posts spans a wall of length L at the reference centres, both ends included.
func postsAcross(l float64) float64 {
	return math.Round(l/wallPostCentres) + 1
}

func TestEverySkeletonBuildsTheSameWall(t *testing.T) {
	specPath := specPath
	walls := map[string]map[string]spec.Module{}
	for _, v := range []string{"lumber", "alu"} {
		sp, err := spec.LoadVariant(specPath, v)
		if err != nil {
			t.Fatalf("load %s: %v", v, err)
		}
		walls[v] = wallModules(sp)
		if len(walls[v]) == 0 {
			t.Fatalf("variant %s has no wall modules", v)
		}
	}

	// Same roles, same geometry — otherwise the two skeletons are not two
	// versions of one design and their weights cannot be compared at all.
	if len(walls["lumber"]) != len(walls["alu"]) {
		t.Fatalf("lumber has %d walls, alu has %d", len(walls["lumber"]), len(walls["alu"]))
	}
	for role, lm := range walls["lumber"] {
		am, ok := walls["alu"][role]
		if !ok {
			t.Errorf("alu has no wall for %q", role)
			continue
		}
		if math.Abs(lm.X.Len()-am.X.Len()) > 1 || math.Abs(lm.ZFromFloor.Len()-am.ZFromFloor.Len()) > 1 {
			t.Errorf("wall %q is %.0f x %.0f in timber but %.0f x %.0f in alu — different walls",
				role, lm.X.Len(), lm.ZFromFloor.Len(), am.X.Len(), am.ZFromFloor.Len())
		}
	}

	// And each one weighs what its own members weigh. This is the check that
	// catches a solid_fraction quietly disagreeing with the section it claims.
	for _, v := range []string{"lumber", "alu"} {
		sp, _ := spec.LoadVariant(specPath, v)
		floorZ := sp.Interior.FloorTopZ.Value
		mat := map[string]spec.Material{}
		for _, m := range sp.Materials.Items {
			mat[m.Name] = m
		}
		for role, mod := range walls[v] {
			l, h := mod.X.Len()/1000, mod.ZFromFloor.Len()/1000
			members := postsAcross(mod.X.Len())*h + wallRails*l
			want := members * wallSection[mod.Material]

			got := volumeOf(mod, floorZ) * solidFractionOf(mod) * mat[mod.Material].Density
			if math.Abs(got-want) > want*0.08 {
				t.Errorf("%s wall %q models %.2f kg but %.0f posts + %.0f rail of %s is %.2f kg "+
					"(%.2f kg/m against the section's %.2f) — solid_fraction %.3f does not match "+
					"the frame the note describes",
					v, role, got, postsAcross(mod.X.Len()), wallRails, mod.Material, want,
					got/members, wallSection[mod.Material], mod.SolidFraction)
			}
		}
	}
}

// A frame is DRAWN as its members. This is the thing that was actually wrong on
// screen for the whole of this design: a post-and-rail wall rendered as its
// envelope is a solid slab, indistinguishable from the sheet of plywood it
// replaces — so the skeleton looked like plywood everywhere and switching from
// timber to aluminium changed nothing you could see.
func TestAFrameIsDrawnAsStudsNotAsASlab(t *testing.T) {
	for _, v := range []string{"lumber", "alu"} {
		sp, err := spec.LoadVariant(specPath, v)
		if err != nil {
			t.Fatalf("load %s: %v", v, err)
		}
		m := Build(sp)
		frames := 0
		for _, mod := range sp.Modules {
			if !mod.IsFrame() {
				continue
			}
			frames++

			drawn := 0
			for _, p := range m.Parts {
				if p.Name == "module_"+mod.Name || strings.HasPrefix(p.Name, "module_"+mod.Name+"_") {
					drawn++
				}
			}
			// Every stud plus the rail — never one box.
			if want := mod.Posts() + 1; drawn != want {
				t.Errorf("%s: %s is drawn as %d part(s), expected %d studs + 1 rail",
					v, mod.Name, drawn, want)
			}
			if mod.Posts() < 3 {
				t.Errorf("%s: %s has only %d studs", v, mod.Name, mod.Posts())
			}

			// And the members must not fill the envelope: a wall that is mostly
			// air is the entire reason for building one.
			env := mod.X.Len() * mod.Y.Len() * mod.ZFromFloor.Len() / 1e9
			solid := volumeOf(mod, sp.Interior.FloorTopZ.Value)
			if solid >= env*0.6 {
				t.Errorf("%s: %s fills %.0f%% of its envelope — that is a slab, not a frame",
					v, mod.Name, 100*solid/env)
			}
		}
		if frames != 4 {
			t.Errorf("%s has %d frame walls, expected 4", v, frames)
		}
	}
}

// The bearers are one member each, in both skeletons — the same rule, checked
// the same way, because that is the other half of the frame.
func TestEverySkeletonBuildsTheSameBearer(t *testing.T) {
	for _, v := range []string{"lumber", "alu"} {
		sp, err := spec.LoadVariant(specPath, v)
		if err != nil {
			t.Fatalf("load %s: %v", v, err)
		}
		floorZ := sp.Interior.FloorTopZ.Value
		mat := map[string]spec.Material{}
		for _, m := range sp.Materials.Items {
			mat[m.Name] = m
		}
		n := 0
		for _, mod := range sp.Modules {
			// The BED bearers specifically — the pair carrying the deck edges.
			// Not the platform bearers under the floor, which are a grid of
			// short cross members and have their own rules.
			if !strings.HasPrefix(mod.Name, "frame_bearer") &&
				!strings.HasPrefix(mod.Name, "alu_bearer") {
				continue
			}
			if wallSection[mod.Material] == 0 {
				continue
			}
			n++
			kg := volumeOf(mod, floorZ) * solidFractionOf(mod) * mat[mod.Material].Density
			perM := kg / (mod.X.Len() / 1000)
			// A bearer is ONE member running the length. Timber's is a 45 x 30
			// rather than a 45 x 20, so it is allowed to be heavier per metre
			// than a wall stud — but not heavier than its own section.
			if perM > wallSection[mod.Material]*1.6 {
				t.Errorf("%s: %s is %.2f kg/m, too heavy to be one %s member",
					v, mod.Name, perM, mod.Material)
			}
		}
		if n != 2 {
			t.Errorf("%s has %d bearers, expected 2", v, n)
		}
	}
}
