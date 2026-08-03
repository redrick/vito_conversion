package export

import (
	"bufio"
	"fmt"
	"io"

	"vito/internal/geom"
	"vito/internal/model"
)

// DAE writes the model as COLLADA 1.4.1: millimetres, Z-up, one node per part,
// nested under a node per group so the layer tree survives the trip into
// SketchUp or Blender. Colours and transparency come across as materials.
//
// stamp is an RFC3339 timestamp written into the asset block.
func DAE(w io.Writer, m *model.Model, stamp string) error {
	bw := bufio.NewWriterSize(w, 1<<16)
	c := &colladaWriter{w: bw}

	c.line(`<?xml version="1.0" encoding="utf-8"?>`)
	c.line(`<COLLADA xmlns="http://www.collada.org/2005/11/COLLADASchema" version="1.4.1">`)

	c.asset(m, stamp)

	keys, byKey := materials(m.Parts)
	c.effects(keys, byKey)
	c.materials(keys)

	// Ids are assigned once, up front, because the geometry library and the
	// visual scene have to agree on them and they are written in that order.
	seen := map[string]int{}
	ids := make([]string, len(m.Parts))
	for i, p := range m.Parts {
		ids[i] = ident(p.Name, seen)
	}

	c.geometries(m.Parts, ids)
	c.scene(m, ids)

	c.line(`</COLLADA>`)

	if err := bw.Flush(); err != nil {
		return err
	}
	return c.err
}

type colladaWriter struct {
	w   *bufio.Writer
	err error
}

func (c *colladaWriter) line(format string, args ...any) {
	if c.err != nil {
		return
	}
	if len(args) > 0 {
		_, c.err = fmt.Fprintf(c.w, format+"\n", args...)
		return
	}
	_, c.err = io.WriteString(c.w, format+"\n")
}

func (c *colladaWriter) asset(m *model.Model, stamp string) {
	title := "Vito conversion"
	if m.Spec != nil && m.Spec.SourcePath != "" {
		title = m.Spec.SourcePath
	}
	c.line(`  <asset>`)
	c.line(`    <contributor><authoring_tool>vito</authoring_tool><comments>%s</comments></contributor>`,
		xmlEscape(title))
	c.line(`    <created>%s</created>`, xmlEscape(stamp))
	c.line(`    <modified>%s</modified>`, xmlEscape(stamp))
	// meter="0.001" is what makes a 1627 in the spec import as 1627 mm rather
	// than 1627 m. It is the single most important line in the file.
	c.line(`    <unit meter="0.001" name="millimeter"/>`)
	c.line(`    <up_axis>Z_UP</up_axis>`)
	c.line(`  </asset>`)
}

func (c *colladaWriter) effects(keys []string, byKey map[string]rgb) {
	c.line(`  <library_effects>`)
	for _, k := range keys {
		col := byKey[k]
		c.line(`    <effect id="fx_%s">`, k)
		c.line(`      <profile_COMMON>`)
		c.line(`        <technique sid="common">`)
		c.line(`          <lambert>`)
		c.line(`            <diffuse><color sid="diffuse">%s %s %s 1</color></diffuse>`,
			num(col.R), num(col.G), num(col.B))
		// A_ONE with the alpha in the colour and transparency pinned at 1 is the
		// combination the widest set of importers reads the same way. The other
		// readings of the 1.4.1 spec produce a model that is either fully opaque
		// or fully invisible depending on the tool, which is exactly the failure
		// the translucent envelopes must not have.
		c.line(`            <transparent opaque="A_ONE"><color>1 1 1 %s</color></transparent>`, num(col.A))
		c.line(`            <transparency><float>1</float></transparency>`)
		c.line(`          </lambert>`)
		c.line(`        </technique>`)
		c.line(`      </profile_COMMON>`)
		c.line(`    </effect>`)
	}
	c.line(`  </library_effects>`)
}

func (c *colladaWriter) materials(keys []string) {
	c.line(`  <library_materials>`)
	for _, k := range keys {
		c.line(`    <material id="mat_%s" name="mat_%s"><instance_effect url="#fx_%s"/></material>`, k, k, k)
	}
	c.line(`  </library_materials>`)
}

func (c *colladaWriter) geometries(parts []model.Part, ids []string) {
	c.line(`  <library_geometries>`)
	for i, p := range parts {
		if len(p.Mesh.Tris) > 0 {
			c.triangles(ids[i], p)
		}
		if len(p.Lines) > 0 {
			c.lines(ids[i], p)
		}
	}
	c.line(`  </library_geometries>`)
}

func (c *colladaWriter) triangles(id string, p model.Part) {
	mesh := p.Mesh
	c.line(`    <geometry id="geo_%s" name="%s">`, id, xmlEscape(p.Label))
	c.line(`      <mesh>`)

	c.line(`        <source id="geo_%s_pos">`, id)
	c.line(`          <float_array id="geo_%s_pos_arr" count="%d">%s</float_array>`,
		id, len(mesh.Verts)*3, vertArray(mesh.Verts))
	c.line(`          <technique_common>`)
	c.line(`            <accessor source="#geo_%s_pos_arr" count="%d" stride="3">`, id, len(mesh.Verts))
	c.line(`              <param name="X" type="float"/><param name="Y" type="float"/><param name="Z" type="float"/>`)
	c.line(`            </accessor>`)
	c.line(`          </technique_common>`)
	c.line(`        </source>`)

	// One normal per triangle. Faceted is correct here — this is joinery, not a
	// character model, and a smoothed 12 mm ply panel just looks wrong.
	c.line(`        <source id="geo_%s_nrm">`, id)
	c.line(`          <float_array id="geo_%s_nrm_arr" count="%d">%s</float_array>`,
		id, len(mesh.Tris)*3, normalArray(p))
	c.line(`          <technique_common>`)
	c.line(`            <accessor source="#geo_%s_nrm_arr" count="%d" stride="3">`, id, len(mesh.Tris))
	c.line(`              <param name="X" type="float"/><param name="Y" type="float"/><param name="Z" type="float"/>`)
	c.line(`            </accessor>`)
	c.line(`          </technique_common>`)
	c.line(`        </source>`)

	c.line(`        <vertices id="geo_%s_vtx"><input semantic="POSITION" source="#geo_%s_pos"/></vertices>`, id, id)
	c.line(`        <triangles count="%d" material="mat">`, len(mesh.Tris))
	c.line(`          <input semantic="VERTEX" source="#geo_%s_vtx" offset="0"/>`, id)
	c.line(`          <input semantic="NORMAL" source="#geo_%s_nrm" offset="1"/>`, id)
	c.line(`          <p>%s</p>`, triIndices(mesh))
	c.line(`        </triangles>`)
	c.line(`      </mesh>`)
	c.line(`    </geometry>`)
}

// lines writes a part's wireframe (build envelopes, constraint boxes) as a
// COLLADA lines primitive. They carry no faces on purpose: an envelope you can
// see through from every angle is the whole point of drawing one.
func (c *colladaWriter) lines(id string, p model.Part) {
	verts := make([]geom.Vec3, 0, len(p.Lines)*2)
	for _, seg := range p.Lines {
		verts = append(verts, seg[0], seg[1])
	}

	c.line(`    <geometry id="geo_%s_lines" name="%s (envelope)">`, id, xmlEscape(p.Label))
	c.line(`      <mesh>`)
	c.line(`        <source id="geo_%s_lpos">`, id)
	c.line(`          <float_array id="geo_%s_lpos_arr" count="%d">%s</float_array>`,
		id, len(verts)*3, vecArray(verts))
	c.line(`          <technique_common>`)
	c.line(`            <accessor source="#geo_%s_lpos_arr" count="%d" stride="3">`, id, len(verts))
	c.line(`              <param name="X" type="float"/><param name="Y" type="float"/><param name="Z" type="float"/>`)
	c.line(`            </accessor>`)
	c.line(`          </technique_common>`)
	c.line(`        </source>`)
	c.line(`        <vertices id="geo_%s_lvtx"><input semantic="POSITION" source="#geo_%s_lpos"/></vertices>`, id, id)
	c.line(`        <lines count="%d" material="mat">`, len(p.Lines))
	c.line(`          <input semantic="VERTEX" source="#geo_%s_lvtx" offset="0"/>`, id)
	c.line(`          <p>%s</p>`, seqIndices(len(verts)))
	c.line(`        </lines>`)
	c.line(`      </mesh>`)
	c.line(`    </geometry>`)
}

func (c *colladaWriter) scene(m *model.Model, ids []string) {
	// Index by part name so the group walk can find each part's id again.
	idOf := map[string]string{}
	for i, p := range m.Parts {
		idOf[p.Name] = ids[i]
	}

	groups, byGroup := m.PartsByGroup()

	c.line(`  <library_visual_scenes>`)
	c.line(`    <visual_scene id="scene" name="vito">`)
	for _, g := range groups {
		c.line(`      <node id="grp_%s" name="%s" type="NODE">`, ident(string(g), nil), xmlEscape(string(g)))
		for _, p := range byGroup[g] {
			id := idOf[p.Name]
			if len(p.Mesh.Tris) == 0 && len(p.Lines) == 0 {
				continue
			}
			c.line(`        <node id="nd_%s" name="%s" type="NODE">`, id, xmlEscape(p.Label))
			if len(p.Mesh.Tris) > 0 {
				c.instance(fmt.Sprintf("geo_%s", id), materialKey(p))
			}
			if len(p.Lines) > 0 {
				c.instance(fmt.Sprintf("geo_%s_lines", id), materialKey(p))
			}
			c.line(`        </node>`)
		}
		c.line(`      </node>`)
	}
	c.line(`    </visual_scene>`)
	c.line(`  </library_visual_scenes>`)
	c.line(`  <scene><instance_visual_scene url="#scene"/></scene>`)
}

func (c *colladaWriter) instance(geoID, matKey string) {
	c.line(`          <instance_geometry url="#%s">`, geoID)
	c.line(`            <bind_material><technique_common>`)
	c.line(`              <instance_material symbol="mat" target="#mat_%s"/>`, matKey)
	c.line(`            </technique_common></bind_material>`)
	c.line(`          </instance_geometry>`)
}
