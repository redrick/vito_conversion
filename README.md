# Vito W447 conversion planner

Interior model and planning tool for a **Mercedes-Benz Vito W447 Tourer, Long (L2), 4x4, MY2021/22**.

Scoped for a **reversible** conversion: row 1 and row 2 stay, row 3 comes out, the
build lives in the 1627 mm behind the row 2 bench and bolts to the factory seat
rails rather than new holes in the floor.

## Just use it

```
make app
bin/vito-planner
```

One file, no internet needed. It opens in the browser. Copy it anywhere.

- **Look at it**: Driving, Seats turned, Cooking, Clothes, Roof tent, Van bed, Dog out, or through the
  eyes of the driver, a child or the dog.
- **Change**: click a part, drag it, hold Shift to lift it, pull a
  coloured dot to resize it, or type exact numbers. Red means it does not fit.
  Weight and price follow along. Undo works.
- **Save** under a name of your own. Your layouts are plain files in
  `~/VitoPlanner`. The built-in ones cannot be overwritten.
- **Compare** puts every layout side by side.

| Layout | Build | Building materials | Everything else | Heaviest lift |
|---|---|---|---|---|
| Original design | 127 kg | 22 726 Kč | 119 992 Kč, without its mattresses | 24.4 kg, too heavy for one person |
| Light, slide-out kitchen | 95 kg | 15 453 Kč | 122 010 Kč | 12.2 kg |
| Cheapest, lift-out kitchen | 89 kg | 12 929 Kč | 122 010 Kč | 12.2 kg |

Building materials are sheets, battens, runners and fixings: what you need to start. Everything else
(roof tent and bars, power station, turning plates, cooler, kitchen things, crate) can be bought one at
a time. Delivery and tools are in neither. What has no price yet is named.

### On the web

`make site` builds the whole planner into `docs/` as plain files, for GitHub Pages
(branch `master`, folder `/docs`). There is no server behind it: the same Go code
runs inside the browser. Layouts saved there stay in that one browser. Run
`make site` again before committing a change, or the page keeps the old version.

## For working on it

```
make site       # the web page, into docs/
make serve      # planning viewer at http://127.0.0.1:8080
make layouts    # weight, cost and problems of every layout
make info       # the numbers you plan against
make check      # validate your modules against the van
make calibrate  # what to go and measure before cutting
make export     # .dae / .obj / .stl for SketchUp, Blender, FreeCAD, Fusion
make test       # Go + Ruby tests
```

## How it fits together

```
spec/vito_w447_l2_tourer_4x4.yaml   <- the van, the original design, the prices
layouts/*.yaml                      <- other builds in the same van
        |
        |-- Go   : geometry kernel, clearance checker, exporters, viewer server
        |-- Ruby : native SketchUp builder (sketchup/vito_builder.rb)
        `-- web  : three.js viewer
```

One spec file drives everything. Change a number there and the viewer, the
clearance checks, the exports and the SketchUp build all follow.

A **layout** replaces the furniture and nothing else: `keep` names modules carried
over from the original design, `modules` are its own. Every command takes
`-layout light`. The SketchUp builder reads the spec only, so it draws the
original design, and draws row 2 as one bench.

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

Currently **1 measured, 11 published, 6 derived, 35 estimated**.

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

The layout, its weight and price, and whether everything fits are always on top.
Below are three tabs:

- **Look**: the scenes, the view through somebody's eyes, and a button for each
  thing that opens. *Night* and *Solid walls* change how it is drawn.
- **Change**: the editor. Moving, resizing, adding and saving.
- **Build**: click a part for its size, measure between two points, hide the van,
  pull the furniture apart, what to measure in the van first, and the shopping list.

The full list of warnings, every estimate, the strip-out and the material
weights are in the commands: `vito check`, `calibrate`, `strip`, `weight`.
`?look=technical` in the address draws the plain model and `?variant=alu`
another skeleton.

The spec is re-read on every request. Edit the YAML, reload the page, see the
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

### Carcasses

`type: carcass` draws a module as the panels you would actually cut — base,
sides, ends and dividers — instead of a solid block, so the compartments are
visible holes you could put something in:

```yaml
type: carcass
thickness: 12
open: [top]        # faces to leave off
divisions: 4
divide_axis: x
```

An **open face leaves no panel, and its neighbours run out to the full extent**
rather than stopping short of a lid that was never there — otherwise an
open-topped drawer measures one panel thickness shallower than it is, and every
drawing downstream inherits the error.

Clearance checking still uses the outer box, so nothing gets noisier. The first
panel keeps the module's name and owns its motion; the rest follow it.

`kind: slide` is validated against the module's own length: **a drawer cannot
run out further than it is long**, because past that there is nothing left in
the carcass holding it up. Things that are taken out rather than pulled out use
`kind: lift`, which has no such limit. That one rule caught an 830 mm drawer
that had been given 1300 mm of travel.

`type: cylinder` with an `axis` draws a cylinder inscribed in the module's box,
so the box stays the honest envelope and the checker needs to know nothing about
round things. Burners and knobs are cylinders; everything else is plywood.

### Fittings

A divider or a shelf gets `parent: <module>`. It then has to stay inside its
parent — that is the only thing checked, because the parent has already been
checked against the van and re-checking every compartment would bury the real
findings — and it **moves with its parent**, so pulling a drawer out brings its
compartments with it instead of leaving them hanging in mid-air. A fitting
**may** carry a motion of its own, which composes with its parent's — that is
how a drawer inside a slide-out kitchen ends up in the right place. Translations
add and a hinge is carried along with its own pivot, so a door inside a sliding
unit works, and so does a hinge on a hinge: the right-hand seat's backrest folds
on a seat that then tips forward.

`moves_with:` is the weaker relationship: it travels with the named module but
makes no claim to be inside it. A tap standing *on* the worktop moves with the
galley; checking containment would be wrong, so it gets the full check against
the van instead.

### Folding a seat row

A fold-flat bench is not a smaller upright bench — it is a different solid, and
it is the one a bed platform has to clear. One flag does it:

```yaml
row2:
  keep: true
  folded: true
```

The fold is a **rigid rotation** of the upright backrest about the bottom-front
edge of the panel — the only hinge a forward fold can have, since hinging at the
rear edge would drive the panel through its own cushion. Everything else falls
out of that: the folded height is thickness × cos(rake) above the cushion (534,
not 540), and the rearmost point moves forward by the lean **plus** the
thickness — 312 mm of build length the upright `x_rear` was hiding. Nothing is
stored twice, so the folded pose and the upright pose cannot contradict each
other, and the viewer's animation lands exactly on the upright
geometry rather than approximately on it.

`make check` stops calling a bed platform a blocker and starts telling you which
modules only fit with that row down. Set `folded: false` to plan the same van in
travel mode — that is the reversibility test, and it is worth running:

```
sed 's/folded: true/folded: false/' spec/*.yaml > /tmp/travel.yaml
go run ./cmd/vito check -spec /tmp/travel.yaml
```

The build envelope printed by `make info` stays anchored on the **upright**
`x_rear`. That is deliberate: it is the conservative number, the space you can
build into without depending on the seat being folded.

The checker uses the backrest's **real rear face at each height**, not its
bounding box. A raked backrest leans away from the load area as it rises — row 2
is 138 mm forward of its own `x_rear` at 585 above the floor — and a build that
starts behind that face is clear even though the boxes overlap.

## Animation

Static geometry cannot tell you whether a drawer clears the door, or whether the
dog can get out. The viewer moves the real parts.

Give a module a `motion` and it moves. One that opens on its own gets a button
under **Look**; one inside something else, or with a `travel` value, is moved by
the scenes:

```yaml
motion:
  kind: slide       # slide | hinge
  axis: x           # x | y | z
  amount: 1300      # mm for a slide, degrees for a hinge
  travel: 1         # optional: where this has to be to drive with the seats up
  label: Kitchen drawer
```

A hinge also needs `pivot_edge`, resolved against the module's own box rather
than given as a point, so it cannot drift when the box moves. Which pair of
words is legal depends on the axis, because the edge has to run along it:

| Axis | Edge | What it is |
|---|---|---|
| `y` | `<front\|rear>-<bottom\|top>` | a lid or a flap |
| `x` | `<left\|right>-<bottom\|top>` | a lid hinged the other way |
| `z` | `<front\|rear>-<left\|right>` | a door, on a vertical corner |

A motion can also declare `requires` — other modules that have to move out of
the way first, and where to. The button then does the whole job in order, and
puts them back on the way in. The bed hatch is the case it exists for: the
mattress over it has to fold *and* the folded stack has to shift, because folded
it still covers 274 mm of the hatch.

`pivot_offset` shifts the hinge line off that edge. Real hinges are offset — a
piano hinge sits on its knuckle — and a panel folding onto a stack hinges about
the top of what is already there. That is what makes the mattress tri-fold land
as three layers rather than two sections in the same place.

The bed infill panel is `rear-top` + 180°, which flips it face-down onto the
deck. The water cupboard door is `front-right` + 100°. A test swings every
vertical hinge and fails if it ends up back inside the thing it closes.

The modelled pose is always the rest state, so what you measure is what
`make check` checked. Any part with a `travel` value joins
the switch between **Driving** and **Van bed**, which plays in the physical order: loose panels
out before the seat comes up, back in after it goes down.

## Routes

A layout drawing cannot answer "can the dog actually get out of there". A
dog-sized solid walking the route can:

```yaml
routes:
  confidence: estimated
  body: { name: dog, label: Dog, length: 700, width: 300, height: 420 }
  items:
    - name: dog_side
      label: Dog out of the side door, right seat tipped
      from: dog_crate                          # starts inside it
      requires:                                # played first — the dependency
        - { part: seat_row2_right_backrest, at: 0 }
        - { part: seat_row2_right_cushion, at: 1 }
      waypoints:
        - { x: 2875, y: 307, z_from_floor: 0, note: In the crate. }
        - { x: 2212, y: 2100, z_from_floor: -535, note: Clear of the van. }
```

`make check` walks it: a solid as wide and as tall as the dog goes along the whole
path, and anything it touches is a blocker. The solid is as long as it is wide,
because a dog bends round a corner and a 700 mm box does not. The second route is
the same walk with the right-hand seat left at home (`seat_removed: true`).

**The way out depends on the right-hand row 2 seat tipping forward as one piece.**
Folding its backrest is not enough: folded, it is still a block 534 mm tall.
Mercedes has such a seat (EASY-ENTRY). Whether this van has it is not confirmed.

`z_from_floor` may be negative: the ground is 535 below the floor, and getting
down there is most of the question. Each route reports its length and its
**tightest headroom** — the smallest gap over the body anywhere along the path,
measured against the modules it passes under, ignoring the ones it declares it
has to move. Delete a `requires` and the headroom goes negative, which is how
you can tell the dependency is real rather than decorative.

Headroom along a path says nothing about the hole at the end of it, so a route
also lists its `gates`:

```yaml
gates:
  - { name: crate front entrance, width: 465, height: 430 }
  - { name: gap beside the middle seat, width: 307, height: 580 }
```

Those are the numbers that matter here. The crate is 580 tall but its front door
only **430**, 10 mm more than the dog. Beside the middle seat a 300 mm wide dog
has 7 mm to spare. Both come from estimates.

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
spec/                the van, the original design, prices
layouts/             the built-in layouts
cmd/vito/            CLI: planner, layouts, cost, weight, strip, check, info, export
internal/spec/       loading, validation, confidence, section/arch queries
internal/geom/       mesh kernel: sweeps, lofts, cylinders, winding correction
internal/model/      spec -> named parts + clearance checking, weight, cost
internal/store/      finding, saving and listing layouts
internal/export/     COLLADA, OBJ/MTL, STL writers
internal/server/     viewer host and the editor's API
web/                 three.js viewer: app.js, looks.js, scenes.js, edit.js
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
- No cut list yet.
- The roof tent and its four bars are only drawings; their weight counts as van weight. Where the
  bars sit (`roof_bars` in the spec) is scaled off a fitting sheet, so measure the roof points.
- People, pots and pillows are for looking at. Nothing is checked against them.
