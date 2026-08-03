package export

import (
	"fmt"
	"io"

	"vito/internal/model"
)

// OBJ writes the model as Wavefront OBJ with a companion MTL. One `g` per part,
// named the same as the part, so a tool that shows an object list shows the
// build. mtlName is the MTL's basename as it should appear in the `mtllib` line.
//
// The geometry is written in the model's own axes — millimetres, Z up. OBJ has
// no unit or axis declaration to put that in, so anything importing this has to
// be told; the header comment says so for whoever opens the file in an editor.
func OBJ(objW, mtlW io.Writer, m *model.Model, mtlName, stamp string) error {
	if err := writeMTL(mtlW, m.Parts, stamp); err != nil {
		return err
	}

	var err error
	line := func(format string, args ...any) {
		if err != nil {
			return
		}
		if len(args) > 0 {
			_, err = fmt.Fprintf(objW, format+"\n", args...)
			return
		}
		_, err = io.WriteString(objW, format+"\n")
	}

	line("# Vito conversion — %s", stamp)
	line("# Millimetres. X rearward from the front axle, Y right of centreline, Z up from ground.")
	line("mtllib %s", mtlName)

	// OBJ indices are 1-based and run across the whole file, so both counters
	// have to be carried between parts rather than reset per group.
	vBase, nBase := 1, 1
	seen := map[string]int{}

	groups, byGroup := m.PartsByGroup()
	for _, g := range groups {
		line("")
		line("# --- %s ---", g)
		for _, p := range byGroup[g] {
			if len(p.Mesh.Tris) == 0 {
				continue // OBJ carries no wireframe-only parts; see the DAE for those
			}
			line("g %s", ident(p.Name, seen))
			line("usemtl mat_%s", materialKey(p))

			for _, v := range p.Mesh.Verts {
				line("v %s %s %s", num(v.X), num(v.Y), num(v.Z))
			}
			for i := range p.Mesh.Tris {
				n := p.Mesh.Normal(i)
				line("vn %s %s %s", num(n.X), num(n.Y), num(n.Z))
			}
			for i, t := range p.Mesh.Tris {
				line("f %d//%d %d//%d %d//%d",
					vBase+t[0], nBase+i,
					vBase+t[1], nBase+i,
					vBase+t[2], nBase+i)
			}
			vBase += len(p.Mesh.Verts)
			nBase += len(p.Mesh.Tris)
		}
	}
	return err
}

func writeMTL(w io.Writer, parts []model.Part, stamp string) error {
	var err error
	line := func(format string, args ...any) {
		if err != nil {
			return
		}
		if len(args) > 0 {
			_, err = fmt.Fprintf(w, format+"\n", args...)
			return
		}
		_, err = io.WriteString(w, format+"\n")
	}

	line("# Vito conversion materials — %s", stamp)

	keys, byKey := materials(parts)
	for _, k := range keys {
		c := byKey[k]
		line("")
		line("newmtl mat_%s", k)
		line("Kd %s %s %s", num(c.R), num(c.G), num(c.B))
		line("Ka 0 0 0")
		line("Ks 0 0 0")
		// d is opacity, not transparency — 1 is solid. Tr is the inverse and is
		// the more commonly mis-set of the two; write both so a reader that
		// honours either gets the same answer.
		line("d %s", num(c.A))
		line("Tr %s", num(1-c.A))
		line("illum 1")
	}
	return err
}
