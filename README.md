# Vito W447 conversion planner

Interior model and planning tool for a **Mercedes-Benz Vito W447 Tourer, Long (L2), 4x4, MY2021/22**.

Scoped for a **reversible** conversion: row 1 and row 2 stay, row 3 comes out, the
build lives in the 1627 mm behind the row 2 bench and bolts to the factory seat
rails rather than new holes in the floor.

```
make serve      # planning viewer at http://127.0.0.1:8080
make info       # the numbers you plan against
make check      # validate your modules against the van
make calibrate  # what to go and measure before cutting
make export     # .dae / .obj / .stl for SketchUp, Blender, FreeCAD, Fusion
make test       # Go + Ruby tests
```

## How it fits together

```
spec/vito_w447_l2_tourer_4x4.yaml   <- single source of truth, all dimensions
        |
        |-- Go   : geometry kernel, clearance checker, exporters, viewer server
        |-- Ruby : native SketchUp builder (sketchup/vito_builder.rb)
        `-- web  : three.js viewer
```

One spec file drives everything. Change a number there and the viewer, the
clearance checks, the exports and the SketchUp build all follow.

## Coordinate system

| Axis | Zero | Positive |
|------|------|----------|
| X | front axle centreline | rearward |
| Y | vehicle centreline | right (kerbside, LHD — the sliding-door side) |
| Z | ground level, unladen | up |

Everything is **millimetres**. The interior floor is *not* at Z=0 — it sits at
`interior.floor_top_z` (currently 535 mm). The viewer has a "measure from floor"
toggle so you read heights the way you would with a tape in the van.

## Precision policy

Geometry is as detailed as the data supports, and no more:

| Feature | How it's modelled | Why it matters |
|---|---|---|
| Interior shell | **Lofted** through 5 measured cross-sections | The body tapers. A unit that fits at the sliding door can foul the wall at the rear doors — 1685 mm at the widest, 1535 mm at the back. |
| Wheel arches | **Domes**, swept from a side-view outline | A box says 310 mm tall for all 900 mm. Reality: 298 mm at 200 from the apex, 269 at 300, 191 at 400. That changes what fits. |
| Seats | Cushion + **raked** backrest, real thickness | The space under a bench is usable volume (175 L under row 2); the wedge in front of a leaning backrest is not. |
| Pillars | Boxed at their real intrusion | The wall is not flat. A cabinet back that assumes it is will rock. |
| Exterior body | Lofted, **illustrative** | Overall length/width/height are real. The silhouette between them is hand-built to read as a Vito. **Do not measure against it** — measure against the interior sections. |

## Read this before you cut anything

Every dimension carries a `confidence`:

- **measured** — observed on *this* van. Outranks everything.
- **published** — Mercedes-Benz data for the W447 L2.
- **derived** — arithmetic from other values.
- **estimated** — my best guess. **Not measured, not published.**

Currently **1 measured, 11 published, 6 derived, 32 estimated**.

`make calibrate` prints the tape-measure checklist grouped so you can work
through the van in one pass. Three measurements fix most of it:

1. `interior.floor_top_z` — ground to floor surface at the rear doors
2. `interior.height_max` — floor to headlining, at the rear
3. `apertures.sliding_door.front_edge_x` — front axle to the front edge of the opening

That third one now pulls double duty. See below.

### The one measured dimension

You observed that **row 2's seatback lines up with the rear edge of the sliding
door**. That is recorded as `measured`, and it moved row 2 forward 227 mm from my
estimate — **gaining 227 mm of build length** (1400 → 1627 mm).

It is stored as a *relationship*, not just a number: `row2.x_rear` =
`sliding_door.front_edge_x + sliding_door.width`. So fixing the door's absolute
position fixes row 2 for free, and `make check` warns if the two ever drift apart.

The same correction surfaced a problem: it leaves only **363 mm** between the back
of row 1 and the front of the row 2 cushion, which is tight even for a 3-row
Tourer. `make check` flags it. One of the two row positions is probably out —
most likely row 1, whose position is derived from a published "load length behind
row 1" that is probably measured from the seat base rather than the reclined
backrest.

## Current numbers

```
BUILD ENVELOPE (behind row 2)
  length                         1627 mm   row 2 seatback to rear door inner face
  width between arches           1270 mm   hard limit below the arch tops
  width max                      1685 mm   at the widest point, above the arches
  width at rear doors            1535 mm   the body tapers — this is the narrow end
  height                         1317 mm   floor surface to headlining
  arch top above floor            310 mm   at the apex only; the arch is a dome
  longest flat run                507 mm   full-width floor clear of the arches
  floor area                     2.31 m²
  free volume                    3.29 m³
  under the row 2 bench           175 L
```

## Clearance checking

`make check` validates every module against the arches, pillars, apertures,
windows, seats, rails and the tapered shell. This is the difference between a
picture and a plan:

```
BLOCK  low_drawer vs wheel arch
       overlaps the arch dome by 250mm at X=2900. Either keep the
       full-width part above 310mm from the floor, or pull it inside ±635mm.

BLOCK  rear_shelf vs interior shell
       sticks 54mm through the wall at X=4150, Z=700 above the floor. The
       body tapers towards the rear — check the widest point of the
       module against the section at its rearmost X, not at the middle.

WARN   rear_shelf vs D pillar
       reaches 830mm but the D pillar leaves only 731mm there. Either
       scribe around it or pack the cabinet back out to it.

note   low_drawer vs seat rails
       sits over the seat rails (X 1900..3700) — bolt to them and the
       build stays reversible and load-rated.
```

That second blocker is the payoff from lofting: a constant-section model would
have passed it.

Blockers exit non-zero, so this drops straight into a pre-commit hook or CI.

## The viewer

`make serve`, then <http://127.0.0.1:8080>.

- **Section tool** — cut on X, Y or Z with the slider. Cutting on X reads out the
  true interior width at the floor, the widest point, the height and the arch
  height *at that station*. This is the tool for deciding what is what exactly.
- **Measure** — click two points anywhere on the geometry for distance and ΔX/ΔY/ΔZ.
- **Click any part** for its exact bounding box in vehicle coordinates.
- **Clearance findings** colour-coded in the sidebar, live.
- Toggle any part. The removed row 3 bench is a ghost — switch it on for the
  "back to stock" test.
- Iso / Side / Top / Rear presets.
- Every estimated dimension is listed, so the uncertainty stays visible while you plan.

The spec is re-read on every request. Edit the YAML, hit **Reload spec**, see the
change. Broken YAML shows the error in the browser, not the terminal.

## Adding build modules

```yaml
modules:
  - name: bed_platform
    type: box
    x: [2600, 4100]          # from the front axle
    y: [-620, 620]           # from the centreline
    z_from_floor: [320, 500] # from the floor surface, not the ground
    colour: "#c8a165"
    note: Spans the arches, bolts to the row 3 rails.
```

They appear in the viewer, the exports and the SketchUp build, and `make check`
validates them.

## Exports

`make export` writes into `export/`:

| File | Use |
|------|-----|
| `.dae` | **Start here.** COLLADA 1.4.1, millimetres, Z-up. Keeps part names, group hierarchy, colours and transparency. SketchUp Pro, Blender, FreeCAD, Fusion. |
| `.obj` + `.mtl` | Near-universal fallback. Groups and colours, no transparency nuance. |
| `.stl` | Geometry only. Use `-solid-only` to skip the translucent envelopes. |

SketchUp **Free (web)** cannot import COLLADA — only `.skp`, `.stl` and images.
Use the STL there, or open the DAE in Blender and re-export.

### Native SketchUp (Ruby)

With SketchUp Pro, skip the import. In the Ruby Console:

```ruby
load '/home/redrick/Projects/vito_conversion/sketchup/vito_builder.rb'
Vito.build
```

Reads the same spec and builds native editable geometry — named groups, tags per
part group, materials with transparency. Run `Vito.build` again after editing the
spec; it clears the previous build first.

## Tests

```
make test
```

The Go tests check what is wrong-but-invisible:

- Swept and lofted solids are **closed with outward normals**, verified by signed
  volume — this caught a real inside-out bug, invisible in the viewer because it
  renders double-sided, but it would have imported inverted into CAD.
- The loft's volume matches the **exact frustum formula** for a truncated pyramid.
- The build volume never exceeds the between-arches width *below the arch dome*,
  and **reclaims** full width past it.
- The row 2 backrest's rearmost point equals the measured `x_rear` exactly.
- The clearance checker blocks a full-width low drawer at the arch, passes the
  same unit moved past it, and catches an over-wide shelf via the rear taper.
- COLLADA is well-formed and every material symbol is bound.

The Ruby tests pin the SketchUp builder to the Go implementation — same section
interpolation, same arch dome, same seat maths, and the same
measured/published/derived/estimated counts, so the two paths cannot drift.

## Layout

```
spec/                the vehicle spec — the only place dimensions live
cmd/vito/            CLI: serve, export, info, check, calibrate
internal/spec/       loading, validation, confidence, section/arch queries
internal/geom/       mesh kernel: sweeps, lofts, cylinders, winding correction
internal/model/      spec -> named parts + metrics + clearance checking
internal/export/     COLLADA, OBJ/MTL, STL writers
internal/server/     viewer host
web/                 three.js viewer (three.js vendored, works offline)
sketchup/            native SketchUp builder in Ruby
```

## Known limits

- **The exterior is illustrative.** Real overall dimensions, hand-built silhouette.
  It is for orientation and parking, not for measuring.
- Wheel arch intrusion is constant with height; real arches round over towards
  the wall near the top. This errs conservative (overstates the intrusion).
- The cab forward of X=1375 is not modelled. The section tool says so rather than
  reporting clamped load-area numbers there.
- Windows are estimated from typical Tourer glazing. Trim levels vary, and some
  L2 Tourers have a second sliding door — only the right one is modelled.
- No rear door swing arcs yet, so nothing tells you how much room you need behind
  the van to open up.
- Modules are boxes. No shelves, no carcass thickness, no cut list.
