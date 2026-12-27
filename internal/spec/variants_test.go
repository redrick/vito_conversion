package spec

import (
	"strings"
	"testing"
)

// Every variant has to be a real, loadable build — not a set of edits that has
// drifted out of step with the base spec.
func TestEveryVariantLoads(t *testing.T) {
	base, err := Load(realSpec)
	if err != nil {
		t.Fatalf("base spec: %v", err)
	}
	for _, name := range base.VariantNames() {
		s, err := LoadVariant(realSpec, name)
		if err != nil {
			t.Errorf("variant %q does not load: %v", name, err)
			continue
		}
		if s.Variants.Active != name {
			t.Errorf("variant %q loaded as %q", name, s.Variants.Active)
		}
		if len(s.Modules) == 0 {
			t.Errorf("variant %q has no modules", name)
		}
	}
}

// A variant that drops a module the base spec no longer has is a variant that
// has been left behind, and it must say so rather than silently doing nothing.
func TestAVariantThatHasDriftedIsAnError(t *testing.T) {
	s, err := Load(realSpec)
	if err != nil {
		t.Fatal(err)
	}
	s.Variants.Items = append(s.Variants.Items, Variant{
		Name: "stale", Drop: []string{"a_module_that_was_renamed"},
	})
	if err := s.applyVariant("stale"); err == nil {
		t.Fatal("dropping a module that does not exist should be an error")
	} else if !strings.Contains(err.Error(), "moved on without it") {
		t.Errorf("the error should explain what happened: %v", err)
	}
}

func TestUnknownVariantIsRejected(t *testing.T) {
	if _, err := LoadVariant(realSpec, "titanium"); err == nil {
		t.Fatal("an unknown variant should be rejected, not ignored")
	}
}

// The swap must change the frame and nothing else — same drawers, same galley,
// same bed, or the comparison is meaningless.
func TestVariantsShareEverythingButTheFrame(t *testing.T) {
	names := map[string]bool{}
	base, _ := LoadVariant(realSpec, "ply")
	for _, m := range base.Modules {
		if !strings.HasPrefix(m.Name, "upright_") && !strings.HasPrefix(m.Name, "bed_bearer") {
			names[m.Name] = true
		}
	}
	for _, v := range []string{"lumber", "alu"} {
		s, err := LoadVariant(realSpec, v)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, m := range s.Modules {
			got[m.Name] = true
		}
		for n := range names {
			if !got[n] {
				t.Errorf("variant %q is missing %s — it should only change the frame", v, n)
			}
		}
	}
}
