package export

import (
	"bufio"
	"encoding/binary"
	"io"
	"math"

	"vito/internal/model"
)

// STL writes the given parts as a binary STL. Geometry only — no names, no
// groups, no colour — because that is all the format has. Binary rather than
// ASCII: the van comes out at a few hundred thousand triangles and the ASCII
// form of that is an order of magnitude larger for no gain.
//
// Every part is welded into one soup of triangles, so pass only the parts you
// want solid. The caller's -solid-only flag exists for exactly this: a
// translucent build envelope makes no sense in a format with no transparency,
// and slicers treat it as a real wall.
func STL(w io.Writer, parts []model.Part) error {
	bw := bufio.NewWriterSize(w, 1<<16)

	total := 0
	for _, p := range parts {
		total += len(p.Mesh.Tris)
	}

	// 80-byte header. Anything is legal in it except a leading "solid", which
	// makes some readers parse the file as ASCII and fail on the binary body.
	var header [80]byte
	copy(header[:], "Vito conversion — binary STL, millimetres, Z up")
	if _, err := bw.Write(header[:]); err != nil {
		return err
	}
	if err := binary.Write(bw, binary.LittleEndian, uint32(total)); err != nil {
		return err
	}

	// One flat buffer per triangle: normal, three vertices, attribute count.
	buf := make([]byte, 50)
	for _, p := range parts {
		for i, t := range p.Mesh.Tris {
			n := p.Mesh.Normal(i)
			put3(buf[0:], n.X, n.Y, n.Z)
			for j, idx := range t {
				v := p.Mesh.Verts[idx]
				put3(buf[12+j*12:], v.X, v.Y, v.Z)
			}
			buf[48], buf[49] = 0, 0
			if _, err := bw.Write(buf); err != nil {
				return err
			}
		}
	}
	return bw.Flush()
}

func put3(b []byte, x, y, z float64) {
	binary.LittleEndian.PutUint32(b[0:], math.Float32bits(float32(x)))
	binary.LittleEndian.PutUint32(b[4:], math.Float32bits(float32(y)))
	binary.LittleEndian.PutUint32(b[8:], math.Float32bits(float32(z)))
}
