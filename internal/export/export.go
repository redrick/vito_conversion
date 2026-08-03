// Package export writes the assembled model out to the formats a CAD or
// modelling tool will take: COLLADA first, OBJ/MTL as the near-universal
// fallback, STL when nothing else will do.
//
// Everything is written in millimetres, in the model's own coordinate system
// (X rearward, Y right, Z up from ground). No format here rescales or reorients
// the geometry — a dimension measured in SketchUp must equal a dimension in the
// spec, or the export is worse than useless.
package export

import (
	"fmt"
	"strconv"
	"strings"

	"vito/internal/geom"
	"vito/internal/model"
)

// rgb is a colour with an alpha, resolved from a Part's hex colour and opacity.
type rgb struct {
	R, G, B, A float64
}

// parseColour turns "#7c5cbf" into floats. Anything unparseable becomes mid
// grey rather than an error: a wrong colour is a cosmetic problem, and refusing
// to export the whole van over one bad hex string is not a trade worth making.
func parseColour(hex string, opacity float64) rgb {
	c := rgb{R: 0.6, G: 0.6, B: 0.6, A: opacity}
	if opacity <= 0 {
		c.A = 1
	}
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) != 6 {
		return c
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return c
	}
	c.R = float64((v>>16)&0xff) / 255
	c.G = float64((v>>8)&0xff) / 255
	c.B = float64(v&0xff) / 255
	return c
}

// materialKey identifies one material. Parts sharing a colour and opacity share
// a material, which keeps the material list in the importing tool short enough
// to actually work with — one entry per finish, not one per panel.
func materialKey(p model.Part) string {
	return fmt.Sprintf("%s_%03.0f", strings.TrimPrefix(p.Colour, "#"), p.Opacity*100)
}

// materials collects the distinct materials in the model, in first-seen order
// so the output is stable across runs and diffable.
func materials(parts []model.Part) (keys []string, byKey map[string]rgb) {
	byKey = map[string]rgb{}
	for _, p := range parts {
		k := materialKey(p)
		if _, seen := byKey[k]; seen {
			continue
		}
		byKey[k] = parseColour(p.Colour, p.Opacity)
		keys = append(keys, k)
	}
	return keys, byKey
}

// ident sanitises a part name into something usable as an XML id or an OBJ
// group name. Part names are unique in the model (there is a test for it), but
// uniqueness does not survive sanitising on its own — "side bin" and "side-bin"
// collapse together — so callers pass a seen-set and get a suffixed id back.
func ident(name string, seen map[string]int) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	id := b.String()
	if id == "" {
		id = "part"
	}
	if id[0] >= '0' && id[0] <= '9' {
		id = "_" + id
	}
	if seen == nil {
		return id
	}
	seen[id]++
	if n := seen[id]; n > 1 {
		id = fmt.Sprintf("%s_%d", id, n)
	}
	return id
}

// num formats a coordinate. Shortest exact decimal, never scientific notation —
// some importers parse COLLADA float arrays with a naive scanner, and a stray
// 1e+03 in a vertex list is a bug that only shows up as a part in the wrong place.
func num(v float64) string {
	if v == 0 {
		return "0" // avoid "-0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// vertArray formats a vertex list as a flat COLLADA float array.
func vertArray(verts []geom.Vec3) string { return vecArray(verts) }

func vecArray(verts []geom.Vec3) string {
	var b strings.Builder
	b.Grow(len(verts) * 24)
	for i, v := range verts {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(num(v.X))
		b.WriteByte(' ')
		b.WriteString(num(v.Y))
		b.WriteByte(' ')
		b.WriteString(num(v.Z))
	}
	return b.String()
}

// normalArray formats one face normal per triangle.
func normalArray(p model.Part) string {
	var b strings.Builder
	b.Grow(len(p.Mesh.Tris) * 24)
	for i := range p.Mesh.Tris {
		n := p.Mesh.Normal(i)
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(num(n.X))
		b.WriteByte(' ')
		b.WriteString(num(n.Y))
		b.WriteByte(' ')
		b.WriteString(num(n.Z))
	}
	return b.String()
}

// triIndices interleaves vertex and normal indices for a COLLADA <p> element:
// the vertex input is at offset 0 and the per-face normal at offset 1, so each
// triangle contributes six numbers.
func triIndices(m geom.Mesh) string {
	var b strings.Builder
	b.Grow(len(m.Tris) * 18)
	for i, t := range m.Tris {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%d %d %d %d %d %d", t[0], i, t[1], i, t[2], i)
	}
	return b.String()
}

// seqIndices is 0..n-1, for primitives whose vertices are already in draw order.
func seqIndices(n int) string {
	var b strings.Builder
	b.Grow(n * 4)
	for i := range n {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strconv.Itoa(i))
	}
	return b.String()
}

// xmlEscape escapes the five XML predefined entities. Part labels and notes are
// free text from the spec and do get ampersands and quotes in them.
var xmlEscape = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	`"`, "&quot;",
	"'", "&apos;",
).Replace
