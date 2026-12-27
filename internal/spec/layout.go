package spec

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Layout is a different build in the same van. The spec file holds the van and
// the original design; a layout replaces the furniture and touches nothing else,
// so trying something out can never damage the design it started from.
type Layout struct {
	Name  string `yaml:"-" json:"name"`
	Label string `yaml:"label" json:"label"`
	Note  string `yaml:"note,omitempty" json:"note,omitempty"`
	// Variant is the skeleton Keep picks from.
	Variant string `yaml:"variant,omitempty" json:"variant,omitempty"`
	// Keep names modules carried over from the original design. Everything not
	// named here is gone.
	Keep    []string `yaml:"keep,omitempty" json:"keep,omitempty"`
	Modules []Module `yaml:"modules" json:"modules"`

	// BuiltIn layouts ship with the program and cannot be saved over.
	BuiltIn bool `yaml:"-" json:"built_in"`
}

// ParseLayout reads a layout file.
func ParseLayout(name string, raw []byte) (*Layout, error) {
	var l Layout
	if err := yaml.Unmarshal(raw, &l); err != nil {
		return nil, fmt.Errorf("parse layout %s: %w", name, err)
	}
	l.Name = name
	if l.Label == "" {
		l.Label = name
	}
	return &l, nil
}

func (s *Spec) applyLayout(l *Layout) error {
	var mods []Module
	for _, name := range l.Keep {
		m, ok := s.ModuleByName(name)
		if !ok {
			return fmt.Errorf("keeps %q, which the original design does not have", name)
		}
		mods = append(mods, m)
	}
	s.Modules = append(mods, l.Modules...)
	s.LayoutName = l.Name
	seen := map[string]bool{}
	for _, m := range s.Modules {
		if seen[m.Name] {
			return fmt.Errorf("two modules are called %q", m.Name)
		}
		seen[m.Name] = true
	}
	s.dropDanglingRefs(seen)
	return nil
}

// dropDanglingRefs forgets references to modules that are not in this layout.
// Deleting the mattress should not make the bed hatch an error; it should make
// the hatch open without waiting for a mattress.
func (s *Spec) dropDanglingRefs(have map[string]bool) {
	have[RightSeat], have[RightBackrest] = s.Seating.Row2.Split != nil, s.Seating.Row2.Split != nil
	live := func(in []Requires) []Requires {
		var out []Requires
		for _, r := range in {
			if have[r.Part] {
				out = append(out, r)
			}
		}
		return out
	}
	for i := range s.Modules {
		m := &s.Modules[i]
		if !have[m.Parent] {
			m.Parent = ""
		}
		if !have[m.MovesWith] {
			m.MovesWith = ""
		}
		if m.Motion != nil && len(m.Motion.Requires) > 0 {
			mo := *m.Motion
			mo.Requires = live(mo.Requires)
			m.Motion = &mo
		}
	}
	var routes []RouteItem
	for _, it := range s.Routes.Items {
		if it.From != "" && !have[it.From] {
			continue
		}
		it.Requires = live(it.Requires)
		routes = append(routes, it)
	}
	s.Routes.Items = routes
}

// Prices is what things cost, and how each figure is known. Quantities are never
// stored here: they come from the geometry, so a price list cannot go stale when
// the build changes.
type Prices struct {
	Currency string `yaml:"currency" json:"currency"`
	Checked  string `yaml:"checked" json:"checked"`
	Note     string `yaml:"note,omitempty" json:"note,omitempty"`
	// Waste multiplies cut area before it is rounded up to whole sheets.
	Waste   float64       `yaml:"waste" json:"waste"`
	SheetM2 float64       `yaml:"sheet_m2" json:"sheet_m2"`
	Sheets  []SheetPrice  `yaml:"sheets" json:"sheets"`
	Sticks  []StickPrice  `yaml:"sticks" json:"sticks"`
	Runners []RunnerPrice `yaml:"runners" json:"runners"`
	Fixings FixingsPrice  `yaml:"fixings" json:"fixings"`
}

// Basis says where a price came from: seen on a shop's page, scaled from a
// price that was, or a guess.
type SheetPrice struct {
	URL      string  `yaml:"url,omitempty" json:"url,omitempty"`
	Material string  `yaml:"material" json:"material"`
	Mm       float64 `yaml:"mm" json:"mm"`
	Price    float64 `yaml:"price" json:"price"`
	Basis    string  `yaml:"basis" json:"basis"`
}

type StickPrice struct {
	// Size is the section to ask for in the shop.
	Size       string  `yaml:"size,omitempty" json:"size,omitempty"`
	URL        string  `yaml:"url,omitempty" json:"url,omitempty"`
	Material   string  `yaml:"material" json:"material"`
	SectionMm2 float64 `yaml:"section_mm2" json:"section_mm2"`
	PerMetre   float64 `yaml:"per_metre" json:"per_metre"`
	Basis      string  `yaml:"basis" json:"basis"`
}

type RunnerPrice struct {
	URL   string  `yaml:"url,omitempty" json:"url,omitempty"`
	Mm    float64 `yaml:"mm" json:"mm"`
	Kg    float64 `yaml:"kg" json:"kg"`
	Price float64 `yaml:"price" json:"price"`
	Basis string  `yaml:"basis" json:"basis"`
}

type FixingsPrice struct {
	Price float64 `yaml:"price" json:"price"`
	Basis string  `yaml:"basis" json:"basis"`
	Note  string  `yaml:"note,omitempty" json:"note,omitempty"`
}
