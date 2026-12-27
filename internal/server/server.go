// Package server hosts the planning viewer.
//
// The spec is re-read and the model rebuilt on every /api/model request, so the
// workflow is: edit the YAML, refresh the browser, see the change. No watcher,
// no build step, no restart.
package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vito/internal/model"
	"vito/internal/spec"
)

// wirePart is a part flattened for the browser.
type wirePart struct {
	Name      string    `json:"name"`
	Label     string    `json:"label"`
	Group     string    `json:"group"`
	Colour    string    `json:"colour"`
	Opacity   float64   `json:"opacity"`
	Visible   bool      `json:"visible"`
	Note      string    `json:"note,omitempty"`
	Positions []float64 `json:"positions,omitempty"`
	Indices   []int     `json:"indices,omitempty"`
	Lines     []float64 `json:"lines,omitempty"`

	Pivot   *[3]float64  `json:"pivot,omitempty"`
	Motion  *spec.Motion `json:"motion,omitempty"`
	Follows string       `json:"follows,omitempty"`
	Shape   string       `json:"shape,omitempty"`
	Axis    string       `json:"axis,omitempty"`
	Removal int          `json:"removal,omitempty"`

	// What it is and what it weighs. The viewer colours by material and totals
	// the legend from these, so anything added to model.Part has to be forwarded
	// here too — this struct is a second, hand-maintained copy of that one, and
	// a field left out of it simply never reaches the browser.
	Material string  `json:"material,omitempty"`
	Kg       float64 `json:"kg,omitempty"`
}

type wireEstimate struct {
	Path  string  `json:"path"`
	Value float64 `json:"value"`
	Note  string  `json:"note,omitempty"`
}

// wireProfile is a sampled table of the interior along X, so the viewer's
// section tool can show real numbers at the cut without asking the server.
type wireProfile struct {
	X            []float64 `json:"x"`
	WidthAtFloor []float64 `json:"width_at_floor"`
	WidthMax     []float64 `json:"width_max"`
	RoofZ        []float64 `json:"roof_z"`
	ArchTopZ     []float64 `json:"arch_top_z"`
}

type wireModel struct {
	Meta      spec.Meta       `json:"meta"`
	Variants  spec.Variants   `json:"variants"`
	Metrics   model.Metrics   `json:"metrics"`
	Parts     []wirePart      `json:"parts"`
	Estimates []wireEstimate  `json:"estimates"`
	Findings  []model.Finding `json:"findings"`
	Routes    []model.Route   `json:"routes,omitempty"`
	Profile   wireProfile     `json:"profile"`
	FloorZ    float64         `json:"floor_z"`
	Bounds    struct {
		Min [3]float64 `json:"min"`
		Max [3]float64 `json:"max"`
	} `json:"bounds"`
}

func buildProfile(s *spec.Spec) wireProfile {
	sts := s.Interior.Sections.Stations
	if len(sts) == 0 {
		return wireProfile{}
	}
	x0, x1 := sts[0].X, sts[len(sts)-1].X
	floorZ := s.Interior.FloorTopZ.Value
	const step = 25.0

	var p wireProfile
	for x := x0; x <= x1+1e-6; x += step {
		sec := s.SectionAt(x)
		widest := 0.0
		roof := 0.0
		for _, pt := range sec {
			if pt.Y > widest {
				widest = pt.Y
			}
			if pt.Z > roof {
				roof = pt.Z
			}
		}
		p.X = append(p.X, x)
		p.WidthAtFloor = append(p.WidthAtFloor, 2*spec.HalfWidthAt(sec, floorZ))
		p.WidthMax = append(p.WidthMax, 2*widest)
		p.RoofZ = append(p.RoofZ, roof)
		p.ArchTopZ = append(p.ArchTopZ, floorZ+s.WheelArches.HeightAt(x))
	}
	return p
}

func toWire(m *model.Model) wireModel {
	w := wireModel{
		Meta:     m.Spec.Meta,
		Variants: m.Spec.Variants,
		Metrics:  m.Metrics,
		FloorZ:   m.Spec.Interior.FloorTopZ.Value,
		Findings: model.Check(m.Spec),
		Profile:  buildProfile(m.Spec),
		Routes:   m.Routes,
	}
	e := m.Spec.Exterior
	w.Bounds.Min = [3]float64{-e.FrontOverhang.Value, -e.WidthExclMirrors.Value / 2, 0}
	w.Bounds.Max = [3]float64{
		e.Wheelbase.Value + e.RearOverhang.Value,
		e.WidthExclMirrors.Value / 2,
		e.HeightOverall.Value,
	}
	for _, p := range m.Parts {
		wp := wirePart{
			Name: p.Name, Label: p.Label, Group: string(p.Group),
			Colour: p.Colour, Opacity: p.Opacity, Visible: p.Visible, Note: p.Note,
			Pivot: p.Pivot, Motion: p.Motion, Follows: p.Follows,
			Shape: p.Shape, Axis: p.Axis, Removal: p.Removal,
			Material: p.Material, Kg: p.Kg,
		}
		for _, v := range p.Mesh.Verts {
			wp.Positions = append(wp.Positions, v.X, v.Y, v.Z)
		}
		for _, t := range p.Mesh.Tris {
			wp.Indices = append(wp.Indices, t[0], t[1], t[2])
		}
		for _, seg := range p.Lines {
			wp.Lines = append(wp.Lines,
				seg[0].X, seg[0].Y, seg[0].Z,
				seg[1].X, seg[1].Y, seg[1].Z)
		}
		w.Parts = append(w.Parts, wp)
	}
	for _, d := range m.Spec.Estimates() {
		w.Estimates = append(w.Estimates, wireEstimate{Path: d.Path(), Value: d.Value, Note: d.Note})
	}
	return w
}

// Serve starts the viewer on addr, reading specPath and serving webDir.
func Serve(addr, specPath, webDir string) error {
	if _, err := os.Stat(filepath.Join(webDir, "index.html")); err != nil {
		return fmt.Errorf("web assets not found in %s: %w", webDir, err)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/api/model", func(w http.ResponseWriter, r *http.Request) {
		// ?variant= swaps the skeleton without restarting anything. The choice
		// between a plywood, a softwood and an aluminium frame is not something
		// you make once from a table of numbers — you look at all three.
		s, err := spec.LoadVariant(specPath, r.URL.Query().Get("variant"))
		if err != nil {
			// Surface spec errors in the browser rather than the terminal —
			// that is where you are looking when you break the YAML.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(toWire(model.Build(s))); err != nil {
			log.Printf("encode model: %v", err)
		}
	})

	mux.HandleFunc("/api/spec", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, specPath)
	})

	fs := http.FileServer(http.Dir(webDir))
	mux.Handle("/", noCache(stampAssets(webDir, fs)))

	log.Printf("vito viewer on http://%s", addr)
	log.Printf("spec: %s  (edit it and refresh the browser)", specPath)
	return http.ListenAndServe(addr, mux)
}

func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

// stampAssets rewrites the script and stylesheet URLs in index.html to carry
// the file's modification time, so a changed app.js can never be served under a
// URL the browser already has an answer for.
//
// no-store on its own was not enough. A tab left open across an edit keeps the
// module it already parsed: the new index.html arrives with new controls in it
// and the OLD JavaScript stays resident, so every new button is inert and the
// ones that used to reload the page still only reload the page. That is
// indistinguishable from "the new animations do nothing", and it costs an hour
// to work out that nothing is wrong with the code at all.
func stampAssets(dir string, next http.Handler) http.Handler {
	stamp := func(name string) string {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			return ""
		}
		return fmt.Sprintf("%d", st.ModTime().UnixNano())
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			next.ServeHTTP(w, r)
			return
		}
		body, err := os.ReadFile(filepath.Join(dir, "index.html"))
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		html := string(body)
		for _, a := range []struct{ file, find string }{
			{"app.js", `src="app.js"`},
			{"style.css", `href="style.css"`},
		} {
			if v := stamp(a.file); v != "" {
				stamped := strings.Replace(a.find, a.file, a.file+"?v="+v, 1)
				html = strings.Replace(html, a.find, stamped, 1)
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(html))
	})
}
