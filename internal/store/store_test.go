package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"vito"
	"vito/internal/model"
	"vito/internal/spec"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	return &Store{Assets: vito.Assets, UserDir: filepath.Join(t.TempDir(), "mine")}
}

// Every layout that ships has to be buildable, let the dog out, and come apart
// in pieces one person can carry.
func TestShippedLayoutsHaveNoBlockersAndOnePersonCanStripThem(t *testing.T) {
	st := testStore(t)
	layouts := st.List()
	if len(layouts) < 2 {
		t.Fatalf("want at least two shipped layouts, got %d", len(layouts))
	}
	for _, l := range layouts {
		s, err := st.Load(l.Name, "")
		if err != nil {
			t.Fatalf("%s: %v", l.Name, err)
		}
		if len(s.Routes.Items) != 2 {
			t.Errorf("%s: the dog's routes are missing", l.Name)
		}
		for _, f := range model.Check(s) {
			if f.Severity == model.Blocker {
				t.Errorf("%s: %s vs %s: %s", l.Name, f.Module, f.Against, f.Message)
			}
		}
		if p := model.StripPlan(s); p.OverLimit > 0 {
			t.Errorf("%s: %d lifts are too heavy for one person (%+v)", l.Name, p.OverLimit, p.Lifts)
		}
	}
}

// What the owner asked for: under 100 kg and under 17 000 Kč.
func TestShippedLayoutsMeetTheTargets(t *testing.T) {
	st := testStore(t)
	for _, l := range st.List() {
		s, err := st.Load(l.Name, "")
		if err != nil {
			t.Fatal(err)
		}
		if kg := model.Weigh(s).BuildKg; kg >= 100 {
			t.Errorf("%s weighs %.1f kg", l.Name, kg)
		}
		if c := model.Cost(s); len(c.Unpriced) > 0 || c.Total != c.Build+c.Kit {
			t.Errorf("%s: the total leaves out %v", l.Name, c.Unpriced)
		}
		if c := model.Cost(s); c.Build <= 0 || c.Build >= 17000 {
			t.Errorf("%s costs %.0f", l.Name, c.Build)
		}
	}
}

func TestSaveRoundTripsAndNeverTouchesShippedLayouts(t *testing.T) {
	st := testStore(t)
	s, err := st.Load("light", "")
	if err != nil {
		t.Fatal(err)
	}
	mine := &spec.Layout{Label: "Žlutá varianta 2", Modules: s.Modules}
	name, err := st.Save(mine, false)
	if err != nil || name != "zluta-varianta-2" {
		t.Fatalf("saved as %q, %v", name, err)
	}
	again, err := st.Load(name, "")
	if err != nil {
		t.Fatal(err)
	}
	if a, b := model.Weigh(s).TotalKg, model.Weigh(again).TotalKg; a != b || len(again.Modules) != len(s.Modules) {
		t.Errorf("came back different: %g kg / %g kg", a, b)
	}
	if _, err := st.Save(mine, false); !errors.Is(err, ErrExists) {
		t.Errorf("a second save should ask first, got %v", err)
	}
	if _, err := st.Save(&spec.Layout{Label: "Light"}, true); !errors.Is(err, ErrBuiltIn) {
		t.Errorf("saving over a shipped layout should be refused, got %v", err)
	}
	if err := st.Delete(name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(st.UserDir, name+".yaml.deleted")); err != nil {
		t.Errorf("a deleted layout should be recoverable: %v", err)
	}
}

func TestNamesCannotLeaveTheFolder(t *testing.T) {
	st := testStore(t)
	for _, n := range []string{"../light", "a/b", "..", ""} {
		if _, err := st.Layout(n); err == nil {
			t.Errorf("%q was accepted", n)
		}
		if st.Delete(n) == nil {
			t.Errorf("%q was deleted", n)
		}
	}
	if got := Slug("../../etc/passwd"); got != "etc-passwd" {
		t.Errorf("slug %q", got)
	}
}

// Deleting a part somebody else mentions must leave a layout that still loads.
func TestRemovingAPartDropsReferencesToIt(t *testing.T) {
	st := testStore(t)
	s, _ := st.Load("light", "")
	var kept []spec.Module
	for _, m := range s.Modules {
		if m.Name != "mattress_mid" && m.Name != "kitchen_tray" && m.Name != "bed_infill_right" && m.Name != "dog_crate" {
			kept = append(kept, m)
		}
	}
	got, err := st.With(&spec.Layout{Label: "x", Modules: kept}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Routes.Items) != 0 {
		t.Error("no crate, but the dog still has a route out of it")
	}
	model.Build(got)
	model.Check(got)
}
