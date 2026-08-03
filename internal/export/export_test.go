package export

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"strings"
	"testing"

	"vito/internal/geom"
	"vito/internal/model"
)

// testModel is a two-part model: one solid box, one translucent wireframe. That
// covers both things an exporter has to get right — faces and the envelopes
// that have none.
func testModel() *model.Model {
	box := geom.Box(geom.Vec3{X: 0, Y: 0, Z: 0}, geom.Vec3{X: 100, Y: 200, Z: 300})
	return &model.Model{
		Parts: []model.Part{
			{
				Name: "drawer", Label: "Clothes drawer", Group: model.GroupBuild,
				Colour: "#c8a165", Opacity: 1, Visible: true, Mesh: box,
			},
			{
				Name: "envelope", Label: "Build envelope & limit", Group: model.GroupConstraints,
				Colour: "#aab3bf", Opacity: 0.25, Visible: true,
				Lines: geom.BoxFrame(geom.Vec3{X: 0, Y: 0, Z: 0}, geom.Vec3{X: 10, Y: 10, Z: 10}),
			},
		},
	}
}

func TestDAEIsWellFormedXML(t *testing.T) {
	var buf bytes.Buffer
	if err := DAE(&buf, testModel(), "2026-08-03T00:00:00Z"); err != nil {
		t.Fatalf("DAE: %v", err)
	}
	d := xml.NewDecoder(bytes.NewReader(buf.Bytes()))
	for {
		_, err := d.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("DAE is not well-formed XML: %v", err)
		}
	}
}

// The unit declaration is the difference between a 1627 mm drawer and a 1627 m
// one. Nothing else in the file matters if this is wrong.
func TestDAEDeclaresMillimetresAndZUp(t *testing.T) {
	var buf bytes.Buffer
	if err := DAE(&buf, testModel(), "2026-08-03T00:00:00Z"); err != nil {
		t.Fatalf("DAE: %v", err)
	}
	out := buf.String()
	for _, want := range []string{`<unit meter="0.001" name="millimeter"/>`, `<up_axis>Z_UP</up_axis>`} {
		if !strings.Contains(out, want) {
			t.Errorf("DAE missing %s", want)
		}
	}
}

func TestDAEEscapesLabels(t *testing.T) {
	var buf bytes.Buffer
	if err := DAE(&buf, testModel(), "2026-08-03T00:00:00Z"); err != nil {
		t.Fatalf("DAE: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "Build envelope &amp; limit") {
		t.Error("ampersand in a part label was not escaped")
	}
}

// A wireframe part has no triangles. It still has to reach the file, or the
// build envelopes — the whole reason the constraints group exists — vanish.
func TestDAECarriesWireframeParts(t *testing.T) {
	var buf bytes.Buffer
	if err := DAE(&buf, testModel(), "2026-08-03T00:00:00Z"); err != nil {
		t.Fatalf("DAE: %v", err)
	}
	if !strings.Contains(buf.String(), "<lines count=") {
		t.Error("wireframe-only part produced no lines primitive")
	}
}

func TestSTLBinaryLengthMatchesTriangleCount(t *testing.T) {
	m := testModel()
	var buf bytes.Buffer
	if err := STL(&buf, m.Parts); err != nil {
		t.Fatalf("STL: %v", err)
	}

	tris := 0
	for _, p := range m.Parts {
		tris += len(p.Mesh.Tris)
	}
	// 80-byte header + uint32 count + 50 bytes per triangle, exactly.
	if want := 84 + 50*tris; buf.Len() != want {
		t.Errorf("STL is %d bytes, want %d for %d triangles", buf.Len(), want, tris)
	}
	if got := binary.LittleEndian.Uint32(buf.Bytes()[80:84]); int(got) != tris {
		t.Errorf("STL header says %d triangles, model has %d", got, tris)
	}
}

// A binary STL whose header starts "solid" is read as ASCII by some tools and
// then fails on the first byte of the body.
func TestSTLHeaderIsNotMistakenForASCII(t *testing.T) {
	var buf bytes.Buffer
	if err := STL(&buf, testModel().Parts); err != nil {
		t.Fatalf("STL: %v", err)
	}
	if bytes.HasPrefix(buf.Bytes(), []byte("solid")) {
		t.Error("binary STL header begins with \"solid\"")
	}
}

func TestOBJIndicesAreGlobalAndOneBased(t *testing.T) {
	m := testModel()
	// Two solid parts, so the second one's faces must be offset past the first.
	second := m.Parts[0]
	second.Name, second.Label = "second", "Second box"
	m.Parts = append(m.Parts, second)

	var obj, mtl bytes.Buffer
	if err := OBJ(&obj, &mtl, m, "test.mtl", "2026-08-03T00:00:00Z"); err != nil {
		t.Fatalf("OBJ: %v", err)
	}

	verts := 0
	maxIdx := 0
	minIdx := 1 << 30
	for ln := range strings.SplitSeq(obj.String(), "\n") {
		switch {
		case strings.HasPrefix(ln, "v "):
			verts++
		case strings.HasPrefix(ln, "f "):
			for _, tok := range strings.Fields(ln)[1:] {
				var v, n int
				if _, err := fmtSscan(tok, &v, &n); err != nil {
					t.Fatalf("unparseable face token %q", tok)
				}
				if v > maxIdx {
					maxIdx = v
				}
				if v < minIdx {
					minIdx = v
				}
			}
		}
	}
	if minIdx < 1 {
		t.Errorf("OBJ vertex index %d is not 1-based", minIdx)
	}
	if maxIdx > verts {
		t.Errorf("OBJ references vertex %d but only wrote %d", maxIdx, verts)
	}
	if maxIdx <= verts/2 {
		t.Errorf("highest index %d suggests the second part's indices were not offset", maxIdx)
	}
}

func TestMTLWritesOneMaterialPerDistinctFinish(t *testing.T) {
	m := testModel()
	dup := m.Parts[0]
	dup.Name, dup.Label = "same_finish", "Same finish"
	m.Parts = append(m.Parts, dup)

	var obj, mtl bytes.Buffer
	if err := OBJ(&obj, &mtl, m, "test.mtl", "2026-08-03T00:00:00Z"); err != nil {
		t.Fatalf("OBJ: %v", err)
	}
	if got := strings.Count(mtl.String(), "newmtl "); got != 2 {
		t.Errorf("got %d materials, want 2 — parts sharing a finish should share a material", got)
	}
	// Opacity 0.25 must survive as d, not as its inverse.
	if !strings.Contains(mtl.String(), "d 0.25") {
		t.Error("translucent material did not write d 0.25")
	}
}

func TestParseColour(t *testing.T) {
	c := parseColour("#c8a165", 0.5)
	if int(c.R*255+0.5) != 0xc8 || int(c.G*255+0.5) != 0xa1 || int(c.B*255+0.5) != 0x65 {
		t.Errorf("parseColour gave %+v", c)
	}
	if c.A != 0.5 {
		t.Errorf("alpha %v, want 0.5", c.A)
	}
	// A bad colour must not fail the export.
	if got := parseColour("nonsense", 1); got.A != 1 {
		t.Errorf("bad hex should still yield an opaque colour, got %+v", got)
	}
}

func TestIdentDisambiguatesAfterSanitising(t *testing.T) {
	seen := map[string]int{}
	a := ident("side bin", seen)
	b := ident("side-bin", seen)
	if a == b {
		t.Errorf("names that sanitise alike must not collide: %q and %q", a, b)
	}
}

// num must never emit scientific notation — some COLLADA readers scan float
// arrays naively and a 1e+03 lands the part somewhere else entirely.
func TestNumNeverUsesExponent(t *testing.T) {
	for _, v := range []float64{0, -0, 1e-7, 123456789, 0.000001234} {
		if s := num(v); strings.ContainsAny(s, "eE") {
			t.Errorf("num(%v) = %q, want plain decimal", v, s)
		}
	}
	if num(0) != "0" {
		t.Errorf(`num(0) = %q, want "0"`, num(0))
	}
}

// fmtSscan parses an OBJ "v//vn" face token.
func fmtSscan(tok string, v, n *int) (int, error) {
	parts := strings.SplitN(tok, "//", 2)
	var err error
	if *v, err = atoi(parts[0]); err != nil {
		return 0, err
	}
	if len(parts) == 2 {
		if *n, err = atoi(parts[1]); err != nil {
			return 1, err
		}
	}
	return 2, nil
}

func atoi(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errBadInt
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, errBadInt
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

var errBadInt = errBad("not an integer")

type errBad string

func (e errBad) Error() string { return string(e) }
