package store

import "testing"

// The clothes drawer is filled from above, so all of it has to come out from
// under the bed, and the packing cubes have to fit inside it.
func TestTheClothesDrawerIsFilledFromTheTop(t *testing.T) {
	for _, layout := range []string{"light", "cheapest"} {
		s, err := testStore(t).Load(layout, "")
		if err != nil {
			t.Fatal(err)
		}
		found, cubes := false, 0
		deck := 0.0
		for _, m := range s.Modules {
			if m.Name == "bed_deck" {
				deck = m.X[1]
			}
		}
		for _, d := range s.Modules {
			if d.Name != "clothes_drawer" {
				continue
			}
			found = true
			if d.X[0]+d.Motion.Amount < deck {
				t.Errorf("%s: %.0f mm of the drawer stays under the bed", layout, deck-d.X[0]-d.Motion.Amount)
			}
			for _, c := range s.Modules {
				if c.Look != "packing_cubes" {
					continue
				}
				cubes++
				if c.X[0] < d.X[0] || c.X[1] > d.X[1] || c.Y[0] < d.Y[0] || c.Y[1] > d.Y[1] || c.ZFromFloor[1] > d.ZFromFloor[1] {
					t.Errorf("%s: %s sticks out of the drawer", layout, c.Name)
				}
			}
		}
		if !found || cubes != 3 {
			t.Errorf("%s: drawer found %v with %d sets of cubes, want 3", layout, found, cubes)
		}
	}
}
