// The van as a place: real-looking materials, people in it, day and night, and
// one-click scenes. Everything here is for looking at; nothing is checked
// against it and nothing in it changes the model.

import * as THREE from 'three';
import * as L from './looks.js';

const WINDOW = { value: 1 };

// app is the viewer: { scene, camera, controls, meshes(), model(), byName,
// moveTo, playRoute, stopRoute, frame, caption }.
export function createWorld(app) {
  const state = { real: true, night: false, scene: null, closed: false };
  const doorOpen = { value: 0 };
  const doorShut = { value: 1 };
  const always = { value: 1 };

  const world = new THREE.Group();   // outdoors and cab
  const cast = new THREE.Group();    // people and what they brought
  const extras = new THREE.Group();  // body panels drawn only here
  app.scene.add(world, cast, extras);
  world.add(L.outdoors());

  // --- light ---------------------------------------------------------------
  const sky = new THREE.HemisphereLight(0xdcecff, 0x8a9a6a, 1.5);
  const sun = new THREE.DirectionalLight(0xfff3dc, 2.4);
  sun.position.set(-2500, -5200, 7600);
  sun.target.position.set(2600, 0, 600);
  sun.castShadow = true;
  sun.shadow.mapSize.set(2048, 2048);
  Object.assign(sun.shadow.camera, { left: -5200, right: 5200, top: 5200, bottom: -5200, near: 500, far: 20000 });
  sun.shadow.bias = -0.0006;
  sun.shadow.normalBias = 14;
  const lamps = [[2100, 1750], [3300, 1720]].map(([x, z]) => {
    const p = new THREE.PointLight(0xffc98a, 0, 3600, 0);
    p.position.set(x, 0, z);
    return p;
  });
  const lights = new THREE.Group();
  lights.add(sky, sun, sun.target, ...lamps);
  app.scene.add(lights);

  function applyLight() {
    const { real, night } = state;
    lights.visible = world.visible = cast.visible = extras.visible = real;
    app.technicalLights.visible = !real;
    app.renderer.shadowMap.enabled = real;
    app.scene.background = new THREE.Color(!real ? 0x14171c : night ? 0x0c1530 : 0xa9d3f2);
    app.scene.fog = real ? new THREE.Fog(night ? 0x0c1530 : 0xbfe0f4, 16000, 42000) : null;
    sky.intensity = night ? 0.35 : 1.5;
    sky.color.set(night ? 0x7f95d8 : 0xdcecff);
    sun.intensity = night ? 0.35 : 2.4;
    sun.color.set(night ? 0x9fb4ff : 0xfff3dc);
    for (const l of lamps) l.intensity = night ? 1.1 : 0;
    cast.traverse((o) => { if (o.isLight) o.intensity = night ? 1.6 : 0.2; });
  }

  // --- materials -------------------------------------------------------------

  // Which way a mesh's faces point: +1 when they look outwards.
  function facing(geo) {
    const p = geo.attributes.position, ix = geo.index;
    geo.computeBoundingBox();
    const c = geo.boundingBox.getCenter(new THREE.Vector3());
    const a = new THREE.Vector3(), b = new THREE.Vector3(), d = new THREE.Vector3();
    let sum = 0;
    for (let i = 0; i < ix.count; i += 3) {
      a.fromBufferAttribute(p, ix.getX(i));
      b.fromBufferAttribute(p, ix.getX(i + 1));
      d.fromBufferAttribute(p, ix.getX(i + 2));
      const n = b.clone().sub(a).cross(d.clone().sub(a));
      sum += n.dot(a.clone().sub(c));
    }
    return Math.sign(sum);
  }

  // Grain runs along the longest side of a board, at the same scale everywhere.
  function grainUV(mesh) {
    const g = mesh.geometry.toNonIndexed();
    g.computeVertexNormals();
    g.computeBoundingBox();
    const s = g.boundingBox.getSize(new THREE.Vector3()).toArray();
    const p = g.attributes.position, n = g.attributes.normal;
    const uv = new Float32Array(p.count * 2);
    for (let i = 0; i < p.count; i++) {
      const nn = [Math.abs(n.getX(i)), Math.abs(n.getY(i)), Math.abs(n.getZ(i))];
      const f = nn.indexOf(Math.max(...nn));
      const [a, b] = [0, 1, 2].filter((k) => k !== f).sort((q, r) => s[r] - s[q]);
      const q = [p.getX(i), p.getY(i), p.getZ(i)];
      uv[i * 2] = q[a] / 520;
      uv[i * 2 + 1] = q[b] / 260;
    }
    g.setAttribute('uv', new THREE.BufferAttribute(uv, 2));
    return g;
  }

  const std = (color, o = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.78, metalness: 0, ...o });
  const invisible = () => new THREE.MeshBasicMaterial({ visible: false, side: THREE.DoubleSide });

  function glassHoles(meshes) {
    return meshes.filter((e) => e.part.name.startsWith('glass_')).map((e) => ({
      x: [e.box.min.x, e.box.max.x], z: [e.box.min.z, e.box.max.z],
      side: e.box.max.y > 0 ? 1 : -1, on: WINDOW,
    }));
  }

  function bodyHoles(meshes) {
    const z = app.model().floor_z;
    const door = meshes.find((e) => e.part.name === 'aperture_sliding_door');
    const out = glassHoles(meshes);
    if (door) out.push({ x: [door.box.min.x, door.box.max.x], z: [door.box.min.z, door.box.max.z], side: 1, on: doorOpen });
    for (const side of [-1, 1]) out.push({ x: [430, 1310], z: [z + 620, z + 1040], side, on: WINDOW });
    return out;
  }

  const hang = (e, g) => {
    g.position.sub(e.base);
    e.object.add(g);
    e.dress = g;
    e.real = invisible();
  };

  // A flat panel with a window in it, from its outline in (u, z).
  function panel(u0, u1, z0, z1, win, place, side, colour) {
    const s = new THREE.Shape([[u0, z0], [u1, z0], [u1, z1], [u0, z1]].map((q) => new THREE.Vector2(...q)));
    s.holes.push(new THREE.Path([[win[0], win[2]], [win[0], win[3]], [win[1], win[3]], [win[1], win[2]]].map((q) => new THREE.Vector2(...q))));
    const geo = new THREE.ShapeGeometry(s);
    const p = geo.attributes.position;
    for (let i = 0; i < p.count; i++) p.setXYZ(i, ...place(p.getX(i), p.getY(i)));
    geo.computeVertexNormals();
    const g = new THREE.Group();
    g.add(new THREE.Mesh(geo, std(colour, { side, roughness: 0.4 })));
    g.add(new THREE.Mesh(geo, std(colour, { side: THREE.DoubleSide, transparent: true, opacity: 0.12, depthWrite: false })));
    return g;
  }

  // dress gives every part its second, real-looking self.
  function dress() {
    const meshes = app.meshes(), model = app.model(), fz = model.floor_z;
    extras.clear();
    const mods = new Map(model.modules.map((m) => [m.name, m]));
    const holes = bodyHoles(meshes);

    for (const e of meshes) {
      const { part, object } = e;
      if (!object.isMesh) { e.real = null; continue; }
      e.tech = object.material;
      const name = part.name;
      object.castShadow = object.receiveShadow = part.group === 'build';

      if (part.group === 'build') {
        const m = mods.get(part.module);
        const look = part.look || (/^foam/.test(part.material || '') ? 'mattress' : '');
        if (name === 'route_dog') {
          e.dress = L.dog();
          object.add(e.dress);
          e.real = invisible();
        } else if (m && look) {
          const lo = [m.x[0], m.y[0], fz + m.z_from_floor[0]], hi = [m.x[1], m.y[1], fz + m.z_from_floor[1]];
          e.real = invisible();
          if (name === 'module_' + m.name) {
            const g = L.dressModule(look, lo, hi, part.colour);
            if (g) hang(e, g); else e.real = null;
          }
        } else if (name.startsWith('hw_') || part.material === 'aluminium' || part.material === 'alu_profile') {
          e.real = std(0xb4bcc4, { metalness: 0.7, roughness: 0.35 });
        } else if (m) {
          object.geometry = grainUV(object);
          const painted = m.type === 'carcass' && m.name.startsWith('kitchen') && !m.parent;
          const plain = m.mass_kg != null;
          const tone = plain || painted ? new THREE.Color(part.colour).lerp(new THREE.Color(0xffffff), painted ? 0.25 : 0.1)
            : new THREE.Color(part.material === 'spruce' ? 0xe8c78c : 0xecd3a4);
          e.real = std(tone, { map: plain ? null : L.wood(), side: THREE.DoubleSide });
          if (/lid/.test(m.name) && plain) e.real.color.set(0xe9edf0);
        } else {
          e.real = invisible(); // envelopes: a technical idea, not a thing
        }
      } else if (part.group === 'seating') {
        dressSeat(e, model, fz);
      } else if (name === 'interior_shell') {
        e.real = std(0xd9dcd8, { side: facing(object.geometry) > 0 ? THREE.BackSide : THREE.FrontSide, roughness: 0.95 });
        L.cutHoles(e.real, [...holes, { x: [1200, 1382], z: [0, 4000], on: always }, { x: [0, 9000], z: [0, fz + 3], on: always }, { x: [4148, 4300], z: [0, 4000], on: always }]);
        object.receiveShadow = true;
      } else if (name === 'exterior_body') {
        const out = facing(object.geometry) > 0;
        const all = [...holes,
          { x: [-260, 640], z: [fz + 660, fz + 1330], inside: 770, on: WINDOW },
          { x: [4100, 4400], z: [fz, 1905], inside: 755, on: always }];
        e.shut = std(0x7f97a8, { side: out ? THREE.FrontSide : THREE.BackSide, roughness: 0.35, metalness: 0.15 });
        e.dollhouse = std(0x7f97a8, { side: out ? THREE.BackSide : THREE.FrontSide, roughness: 0.6 });
        L.cutHoles(e.shut, all);
        L.cutHoles(e.dollhouse, all);
        e.real = state.closed ? e.shut : e.dollhouse;
        const ghost = new THREE.Mesh(object.geometry, std(0xdfeaf2, { transparent: true, opacity: 0.1, depthWrite: false, side: out ? THREE.FrontSide : THREE.BackSide }));
        ghost.raycast = () => {};
        hangOnly(e, ghost);
      } else if (name === 'floor') {
        e.real = std(0x6d6f70, { roughness: 1, side: THREE.DoubleSide });
        object.receiveShadow = true;
      } else if (name === 'tailgate') {
        const b = e.box;
        const g = panel(b.min.y, b.max.y, b.min.z, b.max.z, [-600, 600, fz + 640, fz + 1080],
          (u, v) => [b.max.x, u, v], THREE.BackSide, 0x7f97a8);
        hang(e, g);
      } else if (name.startsWith('glass_')) {
        e.real = std(0xbfe0ee, { transparent: true, opacity: 0.16, roughness: 0.1, depthWrite: false });
      } else if (name.startsWith('wheel_front') || name.startsWith('wheel_rear')) {
        const b = e.box, y = b.max.y > 0 ? b.max.y : b.min.y;
        const rim = new THREE.Mesh(new THREE.CylinderGeometry(215, 215, 14, 28), std(0xc4ccd2, { metalness: 0.6, roughness: 0.35 }));
        rim.position.set((b.min.x + b.max.x) / 2, y, (b.min.z + b.max.z) / 2);
        e.real = std(0x23262b, { roughness: 0.95, side: THREE.DoubleSide });
        hangOnly(e, rim);
        object.castShadow = true;
      } else if (name.startsWith('wheel_arch')) {
        e.real = std(0xaab0b2, { roughness: 1, side: THREE.DoubleSide });
      } else if (name.startsWith('seat_rail')) {
        e.real = std(0x9aa3ab, { metalness: 0.6, roughness: 0.4 });
      } else {
        e.real = invisible();
      }
    }

    // The sliding door, standing where it stands when it is open.
    const d = meshes.find((e) => e.part.name === 'aperture_sliding_door');
    if (d) {
      const b = d.box, dx = b.max.x - b.min.x + 60;
      const g = panel(b.min.x + dx, b.max.x + dx, b.min.z - 60, b.max.z, [b.min.x + dx + 70, b.max.x + dx - 90, fz + 620, fz + 1010],
        (u, v) => [u, 1010, v], THREE.FrontSide, 0x7f97a8);
      g.name = 'open_door';
      extras.add(g);
    }
    const driver = (model.seats.row1.y_centres || [-560])[0];
    extras.add(L.cab(fz, /right|rhd/i.test(model.meta.hand_of_drive || '') ? -driver : driver));

    shutTent = model.roof_tent ? L.roofTentShut(model.roof_tent, model.bounds.max[2]) : null;
    if (shutTent) extras.add(shutTent);
    roofBars = model.roof_bars ? L.roofBars(model.roof_bars, model.bounds.max[2], model.roof_tent ? model.roof_tent.bars_height : 80) : null;
    if (roofBars) extras.add(roofBars);

    // A pot that is only on the stove when somebody is cooking.
    const stove = mods.get('kitchen_stove'), se = app.byName('module_kitchen_stove');
    if (stove && se) {
      const pot = new THREE.Group();
      const steel = std(0xc3cad1, { metalness: 0.7, roughness: 0.3 });
      const body = new THREE.Mesh(new THREE.CylinderGeometry(88, 88, 95, 28, 1, true), steel);
      steel.side = THREE.DoubleSide;
      body.rotation.x = Math.PI / 2;
      const soup = new THREE.Mesh(new THREE.CircleGeometry(86, 28), std(0xd9703a));
      soup.position.z = 22;
      pot.add(body, soup);
      pot.position.set(stove.x[0] + (stove.x[1] - stove.x[0]) * 0.27, (stove.y[0] + stove.y[1]) / 2, fz + stove.z_from_floor[1] + 48).sub(se.base);
      pot.userData.cooking = true;
      pot.visible = false;
      (se.dress || se.object).add(pot);
    }
    apply();
  }

  const hangOnly = (e, o) => {
    const g = new THREE.Group();
    g.add(o);
    e.object.add(g);
    e.dress = g;
  };

  function dressSeat(e, model, fz) {
    const n = e.part.name;
    e.real = invisible();
    const row = n.includes('row1') ? model.seats.row1 : n.includes('row2') ? model.seats.row2 : null;
    if (!row) return;
    const b = e.box;
    const places = Math.max(1, Math.round((b.max.y - b.min.y) / 480));
    const turns = n.includes('row1') && app.byName(n.replace('_backrest', '_cushion'))?.part.motion;
    if (turns && n.endsWith('_cushion')) {
      hang(e, L.captainCushion(b.min.toArray(), b.max.toArray()));
      const [x, y] = e.part.pivot;
      extras.add(L.turntable(x, y, fz, b.min.z - fz + 20));
      return;
    }
    if (n.endsWith('_cushion')) {
      hang(e, L.dressCushion(b.min.toArray(), b.max.toArray(), places));
      return;
    }
    const folded = !!e.part.motion;
    const thick = folded ? b.max.z - b.min.z : 130;
    const length = folded ? b.max.x - b.min.x : (b.max.z - fz - row.top) / Math.cos((row.rake_deg * Math.PI) / 180);
    if (turns) {
      hang(e, L.captainBackrest([row.x_back, fz + row.top], row.rake_deg, (b.max.z - fz - row.top) / Math.cos((row.rake_deg * Math.PI) / 180), 130, b.min.y, b.max.y));
      return;
    }
    hang(e, L.dressBackrest([row.x_back, fz + row.top], folded ? -90 : row.rake_deg, length, thick, b.min.y, b.max.y, places));
  }

  // The tent rides folded on the roof. With the walls see-through so is the
  // tent, or you could not look past it into the van.
  let shutTent = null, roofBars = null;
  function rideTent() {
    if (!shutTent) return;
    shutTent.visible = state.scene !== 'tent';
    shutTent.traverse((o) => {
      if (!o.isMesh) return;
      o.castShadow = state.closed;
      Object.assign(o.material, { transparent: !state.closed, opacity: state.closed ? 1 : 0.16, depthWrite: state.closed, needsUpdate: true });
    });
  }

  // apply puts the chosen look on every part.
  function apply() {
    rideTent();
    for (const e of app.meshes()) {
      if (!e.object.isMesh) { e.object.userData.off = state.real; continue; }
      const body = e.part.name === 'exterior_body';
      if (body && e.shut) e.real = state.closed ? e.shut : e.dollhouse;
      const showReal = state.real;
      e.object.material = showReal && e.real ? e.real : e.tech;
      if (e.dress) e.dress.visible = showReal && !(body && state.closed);
      // An envelope you cannot see is not something you can click on either.
      e.unpickable = showReal && e.real && e.real.visible === false && !e.dress && !e.part.look;
    }
    showDoor(doorOpen.value > 0);
    applyLight();
  }

  function showDoor(open) {
    doorOpen.value = open ? 1 : 0;
    doorShut.value = open ? 0 : 1;
    const g = extras.getObjectByName('open_door');
    if (g) g.visible = open;
    for (const e of app.meshes()) {
      if (e.part.name.startsWith('glass_sliding')) e.object.visible = e.part.visible && !(open && state.real);
    }
  }

  function crateDoor(open) {
    const e = app.byName('module_dog_crate');
    if (!e || !e.dress) return;
    e.dress.traverse((o) => {
      if (o.userData.crateDoor) o.visible = !open;
      if (o.userData.crateDoorOpen) o.visible = open;
    });
  }

  function cooking(on) {
    const e = app.byName('module_kitchen_stove');
    if (e) e.object.traverse((o) => { if (o.userData.cooking) o.visible = on; });
  }

  // --- people --------------------------------------------------------------

  const F = L.FAMILY;
  let eyes = {};

  function put(o, x, y, z, turn = 0) {
    // A single soft box carries its own offset, so it is moved from outside.
    if (o.isMesh) { const g = new THREE.Group(); g.add(o); o = g; }
    o.position.set(x, y, z);
    o.rotation.z += (turn * Math.PI) / 180;
    o.traverse((c) => { if (c.isMesh) c.castShadow = c.receiveShadow = true; });
    cast.add(o);
    return o;
  }

  function seated(key, row, seat, o = {}) {
    const { model } = app, fz = model().floor_z;
    const s = model().seats[row], who = F[key];
    const y = s.y_centres[Math.min(seat, s.y_centres.length - 1)];
    const boost = o.boost || 0, x = s.x_back - (boost ? 75 : 10);
    if (boost) put(L.childSeat(boost, s.rake_deg, who.h * 0.46, who.shirt), s.x_back, y, fz + s.top);
    const p = put(L.person(who, 'sit', { lean: s.rake_deg, drop: s.top + boost, ...o }), x, y, fz + s.top + boost);
    eyes[key] = { at: [x - who.h * 0.06, y, fz + s.top + boost + who.h * 0.425], body: p };
  }

  // Somebody in a front seat that has been turned to face the back.
  function seatedTurned(key, seat) {
    const s = app.model().seats.row1, fz = app.model().floor_z, who = F[key];
    const part = app.model().parts.filter((p) => /^seat_row1_.*_cushion$/.test(p.name) && p.motion)[seat];
    if (!part) return false;
    const x = 2 * part.pivot[0] - (s.x_back - 10);
    const p = put(L.person(who, 'sit', { lean: s.rake_deg, drop: s.top }), x, s.y_centres[seat], fz + s.top, 180);
    eyes[key] = { at: [x + who.h * 0.06, s.y_centres[seat], fz + s.top + who.h * 0.425], body: p };
    return part.name;
  }

  // Children sit where the van has ISOFIX.
  function children() {
    const at = (app.model().seats.row2.isofix || ['left', 'middle']).map((p) => ['left', 'middle', 'right'].indexOf(p));
    seated('child1', 'row2', at[0], { boost: 100 });
    seated('child2', 'row2', at[1] ?? at[0] + 1, { boost: 140 });
  }

  const crate = () => app.model().modules.find((m) => m.look === 'dog_crate' || m.name === 'dog_crate');

  function dogInCrate() {
    const c = crate();
    if (!c) return;
    const d = put(L.dog(true), (c.x[0] + c.x[1]) / 2 + 40, (c.y[0] + c.y[1]) / 2, app.model().floor_z + c.z_from_floor[0] + 45, 180);
    eyes.dog = { at: [c.x[0] + 150, (c.y[0] + c.y[1]) / 2, app.model().floor_z + c.z_from_floor[0] + 230], body: d };
    return d;
  }

  function driving() {
    seated('adult1', 'row1', 0, { wheel: true });
    seated('adult2', 'row1', 1);
    children();
    dogInCrate();
  }

  // The kitchen is whatever slides out of the back and is called kitchen.
  const kitchen = () => app.model().modules
    .filter((m) => m.name.startsWith('kitchen') && m.motion && m.motion.kind === 'slide' && m.motion.axis === 'x')
    .sort((a, b) => b.motion.amount - a.motion.amount)[0];

  const travel = () => {
    const t = new Map();
    for (const p of app.model().parts) if (p.motion) t.set(p.name, p.motion.travel ?? 0);
    return t;
  };

  const SCENES = {
    driving: {
      label: 'Driving',
      view: [[-2300, -4700, 3900], [1750, 0, 900]],
      say: 'Everybody in their own seat, the dog in its crate behind row 2.',
      go() { driving(); return travel(); },
    },
    lounge: {
      label: 'Seats turned',
      view: [[-1500, -3500, 3300], [1350, 0, 700]],
      say: 'Parked: both front chairs turned round to face the kids, with the cooler as a table in the middle. Open the front doors to turn them.',
      go() {
        const t = travel();
        ['adult1', 'adult2'].forEach((k, i) => {
          const n = seatedTurned(k, i);
          if (n) t.set(n, 1); else seated(k, 'row1', i);
        });
        children();
        dogInCrate();
        return t;
      },
    },
    cooking: {
      label: 'Cooking',
      view: [[7900, -3300, 2700], [4600, 150, 650]],
      say: 'Kitchen out of the back, under the open tailgate. The leg goes down before anything goes on top.',
      go() {
        const t = travel(), k = kitchen();
        t.set('tailgate', 1);
        if (k) {
          t.set('module_' + k.name, 1);
          for (const n of ['kitchen_leg', 'kitchen_faucet']) t.set('module_' + n, 1);
          const stove = app.model().modules.find((m) => m.name === 'kitchen_stove') || k;
          put(L.person(F.adult2, 'cook'), (stove.x[0] + stove.x[1]) / 2 + k.motion.amount, k.y[1] + 330, 0, 90);
        }
        put(L.campChair(0x3f7f8f), 6500, 900, 0, 40);
        put(L.person(F.adult1, 'sit', { drop: 430 }), 6590, 975, 430, 40);
        put(L.campChair(0xc2683f), 5500, 2100, 0, -15);
        put(L.person(F.child1, 'sit', { drop: 430 }), 5610, 2070, 430, -15);
        put(L.person(F.child2, 'wave'), 4650, 2500, 0, 40);
        put(L.dog(), 5600, 1100, 0, 20);
        put(L.campFire(), 7000, 2700, 0);
        cooking(true);
        return t;
      },
    },
    clothes: {
      label: 'Clothes',
      view: [[5900, -1900, 3300], [4600, 0, 600]],
      say: 'Clothes drawer out from under the bed. Packing cubes go in and out from the top, one colour for each of you.',
      go() {
        const t = travel(), d = app.model().modules.find((m) => m.name === 'clothes_drawer');
        t.set('tailgate', 1);
        if (d) {
          t.set('module_clothes_drawer', 1);
          put(L.person(F.adult1, 'cook'), d.x[1] + d.motion.amount * 0.45, d.y[1] + 330, 0, 90);
        }
        put(L.person(F.child2, 'wave'), 5900, 900, 0, 60);
        dogInCrate();
        return t;
      },
    },
    tent: {
      label: 'Roof tent',
      view: [[-900, 5900, 4300], [2250, 350, 1500]],
      get say() {
        const t = app.model().roof_tent;
        if (!t) return 'No roof tent has been picked yet.';
        const bars = app.model().roof_bars ? app.model().roof_bars.x : [];
        const on = bars.filter((x) => x >= t.x_front && x <= t.x_front + t.closed[0]).length;
        const tall = (app.model().bounds.max[2] + t.bars_height + t.closed[2]) / 1000;
        return `${t.name}: all of you on ${t.bed[0] / 10} × ${t.bed[1] / 10} cm. It sits on ${on} of the ${bars.length} roof bars. Folded shut, the van is about ${tall.toFixed(2)} m tall.`;
      },
      go() {
        const t = app.model().roof_tent;
        if (!t) return travel();
        const tent = put(L.roofTent(t, app.model().bounds.max[2]), 0, 0, 0);
        tent.traverse((o) => { if (o.userData.canvas) o.castShadow = false; });
        const b = tent.userData.bed;
        const lantern = new THREE.PointLight(0xffd9a0, 1, 2600, 0);
        lantern.position.set(b.x, b.head + b.side * 700, b.z + 700);
        cast.add(lantern);
        // They lie across the van, heads at the lid.
        const before = new Set(cast.children), beds = new THREE.Group(), each = t.bed[0] / 4;
        ['adult1', 'child1', 'child2', 'adult2'].forEach((k, i) => sleeper(k, 0, (i - 1.5) * each, b.z, each - 40));
        beds.add(...cast.children.filter((o) => !before.has(o)));
        beds.rotation.z = (-b.side * Math.PI) / 2;
        beds.position.set(b.x, b.head, 0);
        cast.add(beds);
        dogInCrate();
        return travel();
      },
    },
    bed: {
      label: 'Van bed',
      view: [[500, -4300, 4300], [2850, 0, 1000]],
      say: 'The backup, for up to two adults who do not feel like climbing. Row 2 is folded under the foot end.',
      go() {
        const tops = app.model().modules.filter((m) => m.look === 'mattress' || /mattress/.test(m.name));
        const z = app.model().floor_z + Math.max(620, ...tops.map((m) => m.z_from_floor[1]));
        sleeper('adult1', 4110, -340, z, 620);
        sleeper('adult2', 4110, 340, z, 620);
        dogInCrate();
        return new Map([...travel().keys()].map((k) => [k, 0]));
      },
    },
    dog: {
      label: 'Dog out',
      view: [[1500, 5300, 3100], [2300, 350, 700]],
      say: 'Side door open, right seat folded and tipped forward, crate open. The kids stay in their seats and the big drawer stays shut.',
      go() {
        seated('adult1', 'row1', 0, { wheel: false });
        children();
        put(L.person(F.adult2, 'wave'), 1250, 1650, 0, -80);
        dogInCrate();
        return travel();
      },
      then() { const r = (app.model().routes || [])[0]; if (r) app.playRoute(r); },
    },
  };

  function sleeper(key, headX, y, z, width) {
    const who = F[key];
    const lie = L.person(who, 'lie');
    put(lie, headX - who.h, y, z + who.h * 0.075 + 12);
    put(L.pillow(), headX - who.h * 0.06, y, z - 25);
    const w = width / 2;
    put(L.soft([-who.h * 0.76, -w, 0], [0, w, who.h * 0.15 + 34], 62,
      new THREE.MeshStandardMaterial({ color: new THREE.Color(who.shirt).lerp(new THREE.Color(0xffffff), 0.35), map: L.fabric(), roughness: 1 })),
    headX - who.h * 0.23, y, z - 6);
    eyes[key] = { at: [headX - who.h * 0.07, y, z + who.h * 0.17], body: lie };
  }

  function clearCast() {
    cast.traverse((o) => { if (o.geometry) o.geometry.dispose(); });
    cast.clear();
    eyes = {};
  }

  function play(name, { instant = false, camera = true } = {}) {
    const s = SCENES[name];
    if (!s) return;
    app.stopRoute();
    clearCast();
    cooking(false);
    crateDoor(false);
    showDoor(false);
    state.scene = name;
    const targets = s.go();
    rideTent();
    applyLight();
    app.caption(s.say);
    app.moveTo(targets, { instant, done: () => { if (state.scene === name && s.then) s.then(); } });
    if (camera) app.look(...s.view);
    app.sceneChanged(name);
  }

  // Look out of somebody's eyes. They stop being drawn while you are them.
  const SEATS = {
    driver: ['driving', 'adult1', [-300, 0, -45]],
    child: ['driving', 'child2', [-300, 0, -40]],
    lounge: ['lounge', 'child2', [-300, 0, -40]],
    bed: ['bed', 'adult1', [-300, 40, 40]],
    dog: ['driving', 'dog', [-300, 40, 25]],
  };

  function sit(name) {
    const [scene, who, dir] = SEATS[name];
    play(scene, { instant: true, camera: false });
    const eye = eyes[who];
    if (!eye) return;
    eye.body.visible = false;
    app.look(eye.at, eye.at.map((v, i) => v + dir[i]), 72);
  }

  return {
    state, dress, apply, play, sit, SCENES,
    empty() { clearCast(); state.scene = null; rideTent(); showDoor(false); crateDoor(false); cooking(false); app.caption(''); app.sceneChanged(null); },
    // The dog is walking: door open, crate open, and only one dog.
    routeOn() { showDoor(true); crateDoor(true); if (eyes.dog) eyes.dog.body.visible = false; },
    // Without the van there is only the furniture.
    bare(yes) { extras.visible = !yes && state.real; },
    set(k, v) { state[k] = v; apply(); },
  };
}
