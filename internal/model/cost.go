package model

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"vito/internal/spec"
)

// What does it cost?
//
// Every quantity comes off the same geometry the weight does, so moving a panel
// moves the price. Sheets are bought whole, so they are rounded up. Anything
// without a price is listed by name: a total that quietly leaves things out is
// worse than no total.

// CostLine is one line of the shopping list.
type CostLine struct {
	What  string  `json:"what"`
	Qty   float64 `json:"qty"`
	Unit  string  `json:"unit"`
	Price float64 `json:"price"`
	Basis string  `json:"basis"`
	Kit   bool    `json:"kit,omitempty"`
	URL   string  `json:"url,omitempty"` // where the price was seen
}

// Costs is the shopping list and its totals.
type Costs struct {
	Currency string     `json:"currency"`
	Checked  string     `json:"checked"`
	Lines    []CostLine `json:"lines"`
	// Build is timber, runners and fixings. Kit is what you buy finished.
	Build float64 `json:"build"`
	Kit   float64 `json:"kit"`
	// Total is the one number to save up for.
	Total    float64  `json:"total"`
	Unpriced []string `json:"unpriced,omitempty"`
}

func isPly(material string) bool { return len(material) > 4 && material[:4] == "ply_" }

// sheetName is what a shop calls a sheet.
func sheetName(material string) string {
	return strings.ReplaceAll(strings.TrimPrefix(material, "ply_"), "_", " ") + " plywood"
}

// Cost prices the build.
func Cost(s *spec.Spec) Costs {
	pr := s.Prices
	c := Costs{Currency: pr.Currency, Checked: pr.Checked}
	if len(pr.Sheets) == 0 {
		return c
	}
	floorZ := s.Interior.FloorTopZ.Value
	type sheet struct {
		material string
		mm       float64
	}
	area := map[sheet]float64{}
	metres := map[string]float64{}
	add := func(l CostLine) {
		c.Lines = append(c.Lines, l)
		if l.Kit {
			c.Kit += l.Price
		} else {
			c.Build += l.Price
		}
	}

	for _, m := range s.Modules {
		if m.Price != nil {
			basis := m.PriceBasis
			if basis == "" {
				basis = "per item"
			}
			add(CostLine{What: m.Name, Qty: 1, Unit: "pc", Price: *m.Price, Basis: basis, Kit: m.MassKg != nil, URL: m.PriceURL})
			continue
		}
		if m.MassKg != nil {
			if *m.MassKg > 0 {
				c.Unpriced = append(c.Unpriced, m.Name)
			}
			continue
		}
		if m.Material == "" {
			continue
		}
		if isPly(m.Material) {
			if m.IsCarcass() {
				for _, p := range carcassPanels(m, floorZ) {
					d := []float64{p.max.X - p.min.X, p.max.Y - p.min.Y, p.max.Z - p.min.Z}
					sort.Float64s(d)
					area[sheet{m.Material, d[0]}] += d[1] * d[2] / 1e6
				}
				continue
			}
			t := m.StockMm
			if t <= 0 {
				t = math.Min(m.X.Len(), math.Min(m.Y.Len(), m.ZFromFloor.Len()))
			}
			area[sheet{m.Material, t}] += volumeOf(m, floorZ) * solidFractionOf(m) * 1000 / t
			continue
		}
		stick := false
		for _, st := range pr.Sticks {
			if st.Material == m.Material {
				metres[m.Material] += volumeOf(m, floorZ) * solidFractionOf(m) * 1e6 / st.SectionMm2
				stick = true
			}
		}
		if !stick {
			c.Unpriced = append(c.Unpriced, m.Name)
		}
	}

	for _, r := range s.Seating.Rows() {
		if sw := r.Seat.Swivel; sw != nil && r.Seat.Keep {
			n := float64(len(r.Seat.YCentres.Values))
			add(CostLine{What: "turning plates for the front seats", Qty: n, Unit: "pc", Price: n * sw.Price, Basis: sw.Basis, Kit: true, URL: sw.URL})
			for _, e := range sw.Extras {
				add(CostLine{What: e.What, Qty: 1, Unit: "pc", Price: e.Price, Basis: e.Basis, Kit: true, URL: e.URL})
			}
		}
	}

	if b := s.RoofBars; b != nil {
		add(CostLine{What: fmt.Sprintf("%d roof bars with feet", len(b.X())), Qty: 1, Unit: "set", Price: b.Price, Basis: b.Basis, Kit: true, URL: b.URL})
	}

	if t := s.RoofTent; t != nil {
		add(CostLine{What: "roof tent, " + t.Name, Qty: 1, Unit: "pc", Price: t.Price, Basis: t.Basis, Kit: true, URL: t.URL})
		c.Unpriced = append(c.Unpriced, t.Needs...)
	}

	var keys []sheet
	for k := range area {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].material != keys[j].material {
			return keys[i].material < keys[j].material
		}
		return keys[i].mm < keys[j].mm
	})
	// A 23 mm wide strip of one thickness does not justify a sheet of it: cut
	// what each thickness needs from the next one up that is actually sold.
	need := map[int]float64{}
	for _, k := range keys {
		best := -1
		for i, sp := range pr.Sheets {
			if sp.Material == k.material && sp.Mm >= k.mm-0.5 && (best < 0 || sp.Mm < pr.Sheets[best].Mm) {
				best = i
			}
		}
		if best < 0 {
			c.Unpriced = append(c.Unpriced, fmt.Sprintf("%s %.0f mm sheet", k.material, k.mm))
			continue
		}
		need[best] += area[k]
	}
	for i, sp := range pr.Sheets {
		if need[i] <= 0 {
			continue
		}
		n := math.Ceil(need[i]*pr.Waste/pr.SheetM2 - 1e-9)
		add(CostLine{What: fmt.Sprintf("%s %.0f mm, 2500 x 1250", sheetName(sp.Material), sp.Mm), Qty: n, Unit: "sheets",
			Price: n * sp.Price, Basis: sp.Basis, URL: sp.URL})
	}
	for _, st := range pr.Sticks {
		if v := metres[st.Material]; v > 0 {
			n := math.Ceil(v * pr.Waste)
			add(CostLine{What: strings.TrimSpace(st.Material + " battens " + st.Size), Qty: n, Unit: "m", Price: n * st.PerMetre, Basis: st.Basis, URL: st.URL})
		}
	}
	for _, m := range s.Modules {
		if !ridesOutOnItsOwnRunners(m) {
			continue
		}
		travel, found := math.Abs(m.Motion.Amount), false
		for _, rp := range pr.Runners {
			if rp.Mm >= travel-1 {
				add(CostLine{What: fmt.Sprintf("runners for %s, %.0f mm / %.0f kg", m.Name, rp.Mm, rp.Kg),
					Qty: 1, Unit: "pair", Price: rp.Price, Basis: rp.Basis, URL: rp.URL})
				found = true
				break
			}
		}
		if !found {
			c.Unpriced = append(c.Unpriced, "runners for "+m.Name)
		}
	}
	if pr.Fixings.Price > 0 {
		add(CostLine{What: "screws, glue, hinges, edge banding, bolts", Qty: 1, Unit: "lot",
			Price: pr.Fixings.Price, Basis: pr.Fixings.Basis})
	}
	c.Total = c.Build + c.Kit
	sort.Strings(c.Unpriced)
	return c
}
