// Vito conversion planner — viewer.
//
// The model arrives from /api/model already in vehicle coordinates:
//   X rearward from the front axle, Y right of centreline, Z up from ground.
// We keep those coordinates untouched in the scene and just tell three.js that
// Z is up, so every number on screen is a number you can measure in the van.

import * as THREE from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';

const stage = document.getElementById('stage');
const errBox = document.getElementById('error');

const scene = new THREE.Scene();
scene.background = new THREE.Color(0x14171c);

const camera = new THREE.PerspectiveCamera(42, 1, 10, 60000);
camera.up.set(0, 0, 1);

const renderer = new THREE.WebGLRenderer({ antialias: true });
renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
renderer.localClippingEnabled = true;
stage.appendChild(renderer.domElement);

const controls = new OrbitControls(camera, renderer.domElement);
controls.enableDamping = true;
controls.dampingFactor = 0.08;
controls.screenSpacePanning = true;

// --- lighting -------------------------------------------------------------
scene.add(new THREE.HemisphereLight(0xbcc6d6, 0x2a2f38, 1.1));
const key = new THREE.DirectionalLight(0xffffff, 1.45);
key.position.set(-3000, -4000, 6000);
scene.add(key);
const fill = new THREE.DirectionalLight(0xaebbd0, 0.6);
fill.position.set(5000, 3000, 2000);
scene.add(fill);

// --- persistent helpers ---------------------------------------------------
const grid = new THREE.GridHelper(12000, 24, 0x3a4250, 0x262c36);
grid.rotation.x = Math.PI / 2;
scene.add(grid);

const axes = new THREE.AxesHelper(600);
scene.add(axes);

const partRoot = new THREE.Group();
scene.add(partRoot);

const selectionBox = new THREE.Box3Helper(new THREE.Box3(), 0xffd479);
selectionBox.visible = false;
scene.add(selectionBox);

// --- state ----------------------------------------------------------------
let model = null;
let meshes = [];

// A hook for driving the viewer from the console or a browser-automation
// session: nothing in the app reads it, it just makes the scene inspectable.
window.__vito = { get meshes() { return meshes; }, scene, get model() { return model; } };
let floorZ = 0;
let measureFromFloor = true;

// --- loading --------------------------------------------------------------

async function load() {
  let res, data;
  try {
    // The skeleton variant rides in the query string, so a reload is all it
    // takes to look at a different build.
    const v = new URLSearchParams(location.search).get('variant');
    res = await fetch('/api/model' + (v ? '?variant=' + encodeURIComponent(v) : ''), { cache: 'no-store' });
    data = await res.json();
  } catch (e) {
    return showError(`Could not reach the server.\n\n${e}`);
  }
  if (!res.ok) {
    return showError(`Spec rejected:\n\n${data.error || res.statusText}`);
  }
  hideError();
  model = data;
  floorZ = data.floor_z;
  buildScene();
  renderSidebar();
  configureSectionSlider();
  setView('iso');
}

const showError = (msg) => { errBox.textContent = msg; errBox.classList.remove('hidden'); };
const hideError = () => errBox.classList.add('hidden');

// --- scene construction ---------------------------------------------------

function buildScene() {
  for (const m of meshes) {
    m.object.geometry.dispose();
    m.object.material.dispose();
  }
  partRoot.clear();
  meshes = [];

  for (const part of model.parts) {
    const colour = new THREE.Color(part.colour);
    let object;

    if (part.lines && part.lines.length) {
      const geo = new THREE.BufferGeometry();
      geo.setAttribute('position', new THREE.Float32BufferAttribute(part.lines, 3));
      object = new THREE.LineSegments(
        geo,
        new THREE.LineBasicMaterial({ color: colour, transparent: true, opacity: 0.55 })
      );
    } else if (part.positions && part.positions.length) {
      const geo = new THREE.BufferGeometry();
      geo.setAttribute('position', new THREE.Float32BufferAttribute(part.positions, 3));
      geo.setIndex(part.indices);
      geo.computeVertexNormals();

      const translucent = part.opacity < 0.99;
      object = new THREE.Mesh(
        geo,
        new THREE.MeshStandardMaterial({
          color: colour,
          roughness: 0.72,
          metalness: 0.02,
          transparent: translucent,
          opacity: part.opacity,
          side: THREE.DoubleSide,
          depthWrite: !translucent,
          clippingPlanes: clipPlanes,
        })
      );
    } else {
      continue;
    }

    // Anything that moves is re-anchored to its pivot: the geometry is shifted
    // so the pivot is the object's origin, and the object is put back at the
    // pivot. Rotation then happens about the real hinge line rather than about
    // the front axle, and the coordinates on screen are still vehicle
    // coordinates.
    if (part.pivot && object.isMesh) {
      const [px, py, pz] = part.pivot;
      object.geometry.translate(-px, -py, -pz);
      object.position.set(px, py, pz);
    }

    object.name = part.name;
    object.visible = part.visible;
    object.userData.part = part;
    partRoot.add(object);
    object.updateMatrixWorld(true);
    meshes.push({
      part,
      object,
      base: object.position.clone(),
      box: new THREE.Box3().setFromObject(object, true),
    });
  }
  measureExplode();
  buildAnimations();
  buildVariants();
  applyColourMode();
}

// --- exploded view ---------------------------------------------------------
//
// A stack of panels sitting flush against each other reads as one lump of
// timber, which is why "it is all wood" is what the model looked like however
// it was coloured: you cannot see a 9 mm drawer side that is touching a 25 mm
// platform that is touching a bearer. Pushing every piece out along the line
// from the centre of the build separates the layers without moving anything
// relative to anything else, so the skeleton becomes visible and it is still
// obvious what belongs where.
//
// Deliberately radial-from-centroid rather than a per-group offset: the parts
// keep their arrangement, so an exploded drawer is still recognisably a drawer.
let explodeT = 0;
const buildCentre = new THREE.Vector3();

function measureExplode() {
  const c = new THREE.Vector3();
  let n = 0;
  for (const e of meshes) {
    if (e.part.group !== 'build') continue;
    e.centre = e.box.getCenter(new THREE.Vector3());
    c.add(e.centre);
    n++;
  }
  if (n) c.divideScalar(n);
  buildCentre.copy(c);
}

// How far things fly apart at full slider. Enough to open every joint in this
// build without throwing the far corners off screen.
const EXPLODE_GAIN = 1.15;

function explodeOffset(part, e) {
  if (explodeT <= 0 || part.group !== 'build' || !e.centre) return null;
  return new THREE.Vector3().subVectors(e.centre, buildCentre).multiplyScalar(explodeT * EXPLODE_GAIN);
}

// --- animation ------------------------------------------------------------
//
// Every animated part has a scalar t in 0..1. t=0 is always the pose the model
// ships in, so "reset" is unambiguous and the geometry you measure against is
// the geometry the clearance checker checked.

const DEG = Math.PI / 180;
const AXIS = { x: 0, y: 1, z: 2 };

const partT = new Map();     // part name -> current t
const partsByName = new Map();
const tweens = new Map();    // part name -> {from, to, t0, ms}
let route = null;            // active route playback
const readout = document.getElementById('anim-readout');

function meshFor(name) {
  return meshes.find((m) => m.part.name === name);
}

// Movement composes along the follows chain: a carcass panel follows its
// drawer, and a drawer inside the slide-out kitchen follows the kitchen while
// still sliding sideways itself. Adding two translations is well defined —
// which is why a fitting is only ever allowed to slide.
function offsetFor(part) {
  const v = new THREE.Vector3();
  let p = part;
  for (let guard = 0; p && guard < 8; guard++) {
    const mo = p.motion;
    if (mo && (mo.kind === 'slide' || mo.kind === 'lift')) {
      const i = AXIS[mo.axis];
      v.setComponent(i, v.getComponent(i) + mo.amount * (partT.get(p.name) || 0));
    }
    p = p.follows ? partsByName.get(p.follows) : null;
  }
  return v;
}

// --- taking the whole build out --------------------------------------------
//
// The claim this conversion is built on is that the van goes back to stock.
// A claim like that is worth exactly nothing until you watch it happen, so:
// removalT runs 0 (installed) to 1 (parked on the ground behind the van), and
// every part leaves in the pass it actually belongs to. Drawers first, because
// they lift off their own runners; then the bed, which is sheets and rails;
// then the crate, which only ever stood there; then the frame, in one piece,
// because everything else was standing on it.
//
// The parts land in the same arrangement they were in, 2400 mm behind the van.
// That is deliberate — what comes out is a piece of furniture, and this is the
// only view in which you can walk round it.
const REMOVAL_EXIT = 2400;
const REMOVAL_LIFT = { 1: 15, 2: 30, 3: 40, 4: 0 };
const REMOVAL_STAGES = 4;
const REMOVAL_LABELS = {
  1: 'Drawers off their runners',
  2: 'Mattress, deck sheets, side bearers',
  3: 'Dog crate lifted out',
  4: 'Frame unbolted from the seat rails',
};
let removalT = 0;
let removalTween = null;

const clamp01 = (v) => (v < 0 ? 0 : v > 1 ? 1 : v);

function removalOffset(part) {
  const stage = part.removal;
  if (!stage || removalT <= 0) return null;
  // Stages overlap by half so the sequence reads as one movement rather than
  // four separate ones with pauses.
  const span = 1 / (REMOVAL_STAGES + 1);
  const u = clamp01((removalT - (stage - 1) * span) / (2 * span));
  if (u <= 0) return null;

  const lift = REMOVAL_LIFT[stage] ?? 20;
  // Up off whatever it was resting on, back out through the doors, then down
  // the 535 from the van floor to the ground, because that is where you put
  // things you have just carried out of a van.
  //
  // The lift has to come back OFF at the end. Left on, each pass would land
  // 15, 30 or 40 mm higher than the one below it and the reassembled build
  // would be a stack of floating layers instead of the thing you just carried.
  const clear = lift * (u < 0.2 ? u / 0.2 : u > 0.8 ? (1 - u) / 0.2 : 1);
  const down = (floorZ || 0) * easeInOut(clamp01((u - 0.8) / 0.2));
  const dx = REMOVAL_EXIT * easeInOut(clamp01((u - 0.15) / 0.7));
  return new THREE.Vector3(dx, 0, clear - down);
}

function setRemoval(to, ms = 4200) {
  removalTween = { from: removalT, to, t0: performance.now(), ms };
  // Stock means stock: the seats go back up as the build comes out.
  for (const p of model.parts) {
    if (p.group === 'seating' && p.motion && p.motion.travel != null) {
      tweenPart(p.name, to > 0 ? p.motion.travel : 0, 1200);
    }
  }
  readout.innerHTML = to > 0
    ? '<b>Taking it out</b>\n' + Object.values(REMOVAL_LABELS).map((s, i) => `${i + 1}. ${s}`).join('\n') +
      '\n\nNothing here is glued or screwed to the body. The only fixings are the\nbolts through the platform into the factory seat rails.'
    : '<b>Putting it back</b>\nThe same four passes, in reverse — which is also the order you build it in.';
}

function stepRemoval(now) {
  if (!removalTween) return;
  const tw = removalTween;
  const u = tw.ms <= 0 ? 1 : Math.min(1, (now - tw.t0) / tw.ms);
  removalT = tw.from + (tw.to - tw.from) * u;
  applyAll();
  if (u >= 1) removalTween = null;
  // DELIBERATELY DOES NOT TOUCH THE CAMERA. Where you are looking from is your
  // decision, and having it snapped back to a default every time an animation
  // finishes is infuriating — you lose the angle you were studying. The view
  // buttons re-frame on whatever is visible when you ask them to.
}

function applyAll() {
  for (const e of meshes) {
    const part = e.part;
    const removal = removalOffset(part);
    const blown = explodeOffset(part, e);
    if (!part.motion && !part.follows && !removal && !blown) {
      e.object.position.copy(e.base);
      continue;
    }
    if (!part.motion && !part.follows && !removal) {
      e.object.position.copy(e.base).add(blown);
      continue;
    }
    // Translation comes from everything carrying this part; rotation is its
    // own. Applied in that order, a door hinged inside a drawer that slides
    // takes its hinge line with it, which is what a door does.
    const carrier = part.follows ? partsByName.get(part.follows) : null;
    const off = carrier ? offsetFor(carrier) : new THREE.Vector3();
    const mo = part.motion;
    if (mo && (mo.kind === 'slide' || mo.kind === 'lift')) {
      const i = AXIS[mo.axis];
      off.setComponent(i, off.getComponent(i) + mo.amount * (partT.get(part.name) || 0));
    } else if (mo && mo.kind === 'hinge') {
      e.object.rotation[mo.axis] = mo.amount * DEG * (partT.get(part.name) || 0);
    }
    if (removal) off.add(removal);
    if (blown) off.add(blown);
    e.object.position.copy(e.base).add(off);
  }
}

function tweenPart(name, to, ms = 750) {
  if (!meshFor(name)) return;
  tweens.set(name, { from: partT.get(name) || 0, to, t0: performance.now(), ms });
}

const easeInOut = (u) => (u < 0.5 ? 2 * u * u : 1 - Math.pow(-2 * u + 2, 2) / 2);

function stepTweens(now) {
  if (!tweens.size) return;
  for (const [name, tw] of [...tweens]) {
    const u = tw.ms <= 0 ? 1 : Math.min(1, (now - tw.t0) / tw.ms);
    partT.set(name, tw.from + (tw.to - tw.from) * easeInOut(u));
    if (u >= 1) tweens.delete(name);
  }
  applyAll();
}

// --- route playback -------------------------------------------------------

function polylineAt(points, d) {
  let acc = 0;
  for (let i = 0; i + 1 < points.length; i++) {
    const a = new THREE.Vector3(...points[i]);
    const b = new THREE.Vector3(...points[i + 1]);
    const seg = a.distanceTo(b);
    if (acc + seg >= d || i + 2 === points.length) {
      const f = seg === 0 ? 0 : Math.min(1, (d - acc) / seg);
      return { p: a.clone().lerp(b, f), dir: b.clone().sub(a), leg: i };
    }
    acc += seg;
  }
  return { p: new THREE.Vector3(...points[points.length - 1]), dir: new THREE.Vector3(1, 0, 0), leg: points.length - 2 };
}

function playRoute(r) {
  const entry = meshFor(r.part);
  if (!entry) return;
  stopRoute();

  // Whatever the route says has to move gets moved first — that dependency is
  // the most useful thing the animation has to say.
  let delay = 0;
  for (const req of r.requires || []) {
    tweenPart(req.part, req.at, 700);
    delay = 900;
  }

  entry.object.visible = true;
  const cb = document.querySelector(`input[data-layer="${r.part}"]`);
  if (cb) cb.checked = true;

  const ms = Math.min(9000, Math.max(3000, (r.length_mm / 900) * 1000));
  route = { r, entry, t0: performance.now() + delay, ms, leg: -1 };
  setActiveRouteButton(r.name);
}

function stopRoute() {
  route = null;
  setActiveRouteButton(null);
}

function stepRoute(now) {
  if (!route) return;
  const { r, entry, t0, ms } = route;
  const u = Math.min(1, Math.max(0, (now - t0) / ms));
  const at = polylineAt(r.points, easeInOut(u) * r.length_mm);
  entry.object.position.copy(at.p);
  if (at.dir.lengthSq() > 1) {
    const yaw = Math.atan2(at.dir.y, at.dir.x);
    const cur = entry.object.rotation.z;
    let d = yaw - cur;
    while (d > Math.PI) d -= 2 * Math.PI;
    while (d < -Math.PI) d += 2 * Math.PI;
    entry.object.rotation.z = cur + d * 0.14;
  }
  if (at.leg !== route.leg) {
    route.leg = at.leg;
    showRouteReadout(r, at.leg);
  }
  if (u >= 1) stopRoute();
}

function showRouteReadout(r, leg) {
  const note = (r.notes || [])[leg + 1] || (r.notes || [])[leg] || '';
  const clear = r.clearance;
  const lines = [
    `<b>${r.label}</b>`,
    `${Math.round(r.length_mm)} mm of route`,
    clear >= 0
      ? `headroom   <b>${Math.round(clear)} mm</b> over its head`
      : `<b>fouls the roof by ${Math.round(-clear)} mm</b>`,
  ];
  // The hole at the end of the path, not the path. A crate 580 tall has a door
  // only 430 tall, and that is what decides whether the dog gets out.
  if (r.tightest_gate_at) {
    const g = r.tightest_gate;
    lines.push(g >= 0
      ? `tightest opening   <b>${Math.round(g)} mm</b> spare at the ${r.tightest_gate_at}`
      : `<b>will not pass the ${r.tightest_gate_at}</b> — ${Math.round(-g)} mm too big`);
  }
  readout.innerHTML = `${lines.join('\n')}\n\n${note}`;
}

// --- buttons --------------------------------------------------------------

function setActiveRouteButton(name) {
  for (const b of document.querySelectorAll('#anim-routes button')) {
    b.classList.toggle('active', b.dataset.route === name);
  }
}

function makeButton(parent, label, onClick, cls = '') {
  const b = document.createElement('button');
  b.textContent = label;
  b.className = cls;
  b.addEventListener('click', () => onClick(b));
  parent.append(b);
  return b;
}

// The order things move in is physical, not cosmetic, and it is not guesswork
// either: every motion that depends on another one says so in its `requires`,
// so the sequence is a topological sort of that graph. Fold the mattress before
// shoving the stack back, shove the stack before flipping the panel onto the
// deck it just left. Played in the wrong order the animation is a lie — an
// unfolded mattress section slides 560 out through the back doors — and worse,
// it is the order your hands have to work in.
function motionStages(parts) {
  const byName = new Map(parts.filter((p) => p.motion).map((p) => [p.name, p]));
  const memo = new Map();
  const level = (p, guard) => {
    if (memo.has(p.name)) return memo.get(p.name);
    memo.set(p.name, 0); // breaks a cycle rather than hanging on one
    let l = 0;
    if (guard < 8) {
      for (const r of p.motion.requires || []) {
        const dep = byName.get(r.part);
        if (dep && dep !== p) l = Math.max(l, level(dep, guard + 1) + 1);
      }
    }
    memo.set(p.name, l);
    return l;
  };
  const stages = [];
  for (const p of byName.values()) {
    const l = level(p, 0);
    (stages[l] ||= []).push(p);
  }
  return stages.map((s) => s || []);
}

// Poses are named sets of part positions, driven by each motion's `travel`
// value in the spec. Travel is the state the van has to be able to return to;
// if it cannot be reached, the build is not reversible.
function applyPose(pose) {
  stopRoute();
  const movers = model.parts.filter((p) => p.motion && p.motion.travel != null);
  const moving = new Set(movers.map((p) => p.name));
  const stages = motionStages(model.parts)
    .map((s) => s.filter((p) => moving.has(p.name)))
    .filter((s) => s.length);
  // Into travel, dependencies first; back out of it, the same steps undone in
  // reverse — which is what taking something apart actually looks like.
  const order = pose === 'travel' ? stages : [...stages].reverse();
  order.forEach((stage, i) => {
    const play = () => {
      for (const p of stage) tweenPart(p.name, pose === 'travel' ? p.motion.travel : 0, 800);
    };
    if (i === 0) play();
    else setTimeout(play, 700 * i);
  });

  for (const p of movers) {
    const btn = document.querySelector(`button[data-motion="${p.name}"]`);
    if (btn) btn.classList.toggle('active', pose === 'travel');
  }
  for (const b of document.querySelectorAll('#anim-modes button')) {
    b.classList.toggle('active', b.dataset.pose === pose);
  }
  readout.innerHTML = pose === 'travel'
    ? '<b>Travel</b>\nRow 2 upright, infill panel out.\nEverything else stays exactly where it is built — that is the reversibility test.'
    : '<b>Sleep</b>\nRow 2 folded, infill panel in.\nBed is flat from the back of row 1 to the rear doors.';
}

function buildAnimations() {
  const section = document.getElementById('anim-section');
  const modes = document.getElementById('anim-modes');
  const routes = document.getElementById('anim-routes');
  const motions = document.getElementById('anim-motions');
  modes.innerHTML = '';
  routes.innerHTML = '';
  motions.innerHTML = '';
  partT.clear();
  tweens.clear();
  partsByName.clear();
  for (const p of model.parts) partsByName.set(p.name, p);
  route = null;
  readout.textContent = '';

  const movers = model.parts.filter((p) => p.motion);
  const hasFold = model.parts.some((p) => p.motion && p.motion.kind === 'hinge');
  const routeList = model.routes || [];
  section.classList.toggle('hidden', movers.length === 0 && routeList.length === 0);

  for (const p of movers) partT.set(p.name, 0);

  if (hasFold) {
    makeButton(modes, 'Travel', () => applyPose('travel')).dataset.pose = 'travel';
    const sleep = makeButton(modes, 'Sleep', () => applyPose('sleep'));
    sleep.dataset.pose = 'sleep';
    sleep.classList.add('active');
  }

  // Take it out / put it back, and then look at what came out on its own.
  if (model.parts.some((p) => p.removal)) {
    const out = makeButton(modes, 'Take it out', (b) => {
      const leaving = !b.classList.contains('active');
      b.classList.toggle('active', leaving);
      b.textContent = leaving ? 'Put it back' : 'Take it out';
      setRemoval(leaving ? 1 : 0);
      if (leaving) stopRoute();
    });
    out.title = 'Empty the van in the four passes it actually takes, and leave it stock';

    makeButton(modes, 'Build only', (b) => {
      const only = !b.classList.contains('active');
      b.classList.toggle('active', only);
      showOnlyTheBuild(only);
    }).title = 'Hide the van and look at the furniture on its own';
  }

  for (const r of routeList) {
    const b = makeButton(routes, `▶  ${r.label}`, () => playRoute(r), 'wide');
    b.dataset.route = r.name;
    b.title = r.note || '';
  }

  // Move one thing, and whatever it says has to move first moves first — and
  // goes back last. A hatch under a mattress is not one button's worth of work
  // unless the button knows that. Shared, because the "all drawers" button used
  // to do its own thing and got it wrong.
  const setMotion = (p, open) => {
    const btn = document.querySelector(`button[data-motion="${p.name}"]`);
    if (btn) btn.classList.toggle('active', open);
    const needs = p.motion.requires || [];
    const setNeeds = (t) => {
      for (const r of needs) {
        tweenPart(r.part, t, 800);
        const nb = document.querySelector(`button[data-motion="${r.part}"]`);
        if (nb) nb.classList.toggle('active', t > 0);
      }
    };
    if (open) {
      setNeeds(1);
      setTimeout(() => tweenPart(p.name, 1, 850), needs.length ? 900 : 0);
    } else {
      tweenPart(p.name, 0, 850);
      if (needs.length) setTimeout(() => setNeeds(0), 900);
    }
  };

  // A DRAWER IS A THING ON RUNNERS. The mattress stacks also slide along X, and
  // sweeping them up with the drawers was wrong twice over: they are not
  // drawers, and moving them without their `requires` shoves an UNFOLDED stack
  // 560 rearward and out through the back doors — the exact mistake that
  // motion's own note exists to warn about. The spec already draws the
  // distinction by giving foam-on-a-deck no hardware, so ask for hardware.
  const onRunners = (p) =>
    p.motion.kind === 'slide' && p.motion.axis === 'x' &&
    !(p.motion.slide && p.motion.slide.mount === 'none');

  const slides = movers.filter(onRunners);
  if (slides.length > 1) {
    makeButton(motions, 'All drawers in / out', (b) => {
      const open = !b.classList.contains('active');
      b.classList.toggle('active', open);
      for (const p of slides) setMotion(p, open);
      readout.innerHTML = `<b>All drawers ${open ? 'out' : 'in'}</b>\n` +
        slides.map((p) => `${p.motion.label || p.label} — ${Math.round(p.motion.amount)} mm`).join('\n');
    }, 'wide');
  }

  for (const p of movers) {
    // Seat rows are driven by Travel/Sleep, not by a button of their own —
    // they are the van, not the build.
    if (p.group === 'seating') continue;
    const b = makeButton(motions, p.motion.label || p.label, (btn) => {
      setMotion(p, !btn.classList.contains('active'));
      const unit = p.motion.kind === 'hinge' ? '°' : ' mm';
      readout.innerHTML = `<b>${p.motion.label || p.label}</b>\n` +
        `${p.motion.kind} ${p.motion.axis.toUpperCase()} ${Math.round(p.motion.amount)}${unit}\n\n` +
        (p.motion.note || p.note || '');
    }, 'wide');
    b.dataset.motion = p.name;
  }
}

// Which skeleton. This is NOT an animation and no longer pretends to be one:
// it reloads the page with a different build from the server. It lived in the
// Animate panel next to Travel and Sleep, where clicking it threw away every
// motion you had open — and since the variants differ by four posts and two
// bearers hidden behind the drawers, the only visible effect was the reset.
// That is the whole of "the alu frame button does nothing".
function buildVariants() {
  const section = document.getElementById('variant-section');
  const host = document.getElementById('variant-buttons');
  const readout = document.getElementById('variant-readout');
  host.innerHTML = '';
  readout.textContent = '';

  const vars = (model.variants && model.variants.items) || [];
  section.classList.toggle('hidden', vars.length < 2);
  if (vars.length < 2) return;

  const active = new URLSearchParams(location.search).get('variant') || model.variants.active;
  for (const v of vars) {
    const isActive = v.name === active;
    const b = makeButton(host, v.label || v.name, () => {
      // Re-picking the skeleton you are already on would assign an identical
      // location.search, which no browser treats as navigation — the button
      // would sit there doing nothing at all. Say so instead.
      if (isActive) {
        readout.textContent = `Already built with ${v.label || v.name}.\n\n${v.note || ''}`.trim();
        return;
      }
      readout.textContent = `Loading ${v.label || v.name}…`;
      const q = new URLSearchParams(location.search);
      q.set('variant', v.name);
      location.search = q.toString();
    });
    b.title = v.note || '';
    b.dataset.variant = v.name;
    b.classList.toggle('active', isActive);
  }

  // Switching skeletons swaps four posts and two bearers and nothing else, and
  // every one of them is hidden behind a drawer. Without a way to look at just
  // those parts the button is indistinguishable from a button that does
  // nothing, so the section carries its own isolate.
  const only = makeButton(host, 'Show me the skeleton', (b) => {
    const on = !b.classList.contains('active');
    b.classList.toggle('active', on);
    b.textContent = on ? 'Show the whole build' : 'Show me the skeleton';
    showOnlyTheFrame(on);
    if (on) {
      const kg = model.parts.filter(isFramePart).reduce((a, p) => a + (p.kg || 0), 0);
      readout.textContent =
        `${(vars.find((v) => v.name === active) || {}).label || active}\n\n` +
        `The frame on its own: platform, its bearers, the posts and the rails — ` +
        `${kg.toFixed(1)} kg.\nThis is the only thing the buttons above change. ` +
        `Pull it apart with the slider under View.`;
    } else {
      describe();
    }
  }, 'wide');
  only.title = 'Hide everything the frame carries and look at the frame itself';

  function describe() {
    const cur = vars.find((v) => v.name === active);
    if (!cur) return;
    readout.textContent =
      `${cur.label || cur.name}\n\n${cur.note || ''}`.trim() +
      '\n\nThe variants differ by the posts and bearers only — thin parts behind\n' +
      'the drawers. Use "Show me the skeleton" above to see what changed.';
  }
  describe();
}

// --- what is it made of ----------------------------------------------------
//
// Every module picks a decorative colour, so the 3D was a pile of pastel boxes
// that said nothing about materials — and read, fairly, as "it is all wood".
// This colours by material instead, and prints the kilograms beside each one,
// so the expensive question ("where is the mass, and what is it?") is answered
// by looking rather than by running the weight report and imagining it.
//
// Metalness is set per material too. Steel and aluminium should not be matte
// pastel: half of "I cannot see any aluminium" was that aluminium was drawn
// exactly like plywood.
const MATERIALS = {
  ply_poplar: { colour: '#c8a165', metal: 0.02, rough: 0.75, tex: 'wood',  label: 'poplar ply' },
  ply_birch:  { colour: '#e0c089', metal: 0.02, rough: 0.72, tex: 'wood',  label: 'birch ply' },
  spruce:     { colour: '#a98a52', metal: 0.02, rough: 0.8,  tex: 'wood',  label: 'spruce' },
  beech_lvl:  { colour: '#d9a06a', metal: 0.02, rough: 0.7,  tex: 'wood',  label: 'beech slats' },
  alu_profile:{ colour: '#9fb2c4', metal: 0.9,  rough: 0.25, tex: 'metal', label: 'alu profile' },
  aluminium:  { colour: '#aebfd0', metal: 0.9,  rough: 0.24, tex: 'metal', label: 'aluminium' },
  steel:      { colour: '#79838f', metal: 0.95, rough: 0.34, tex: 'metal', label: 'steel' },
  foam_hr:    { colour: '#b8b0c4', metal: 0,    rough: 0.98, tex: 'foam',  label: 'foam' },
  foam_hr35:  { colour: '#c4bcd0', metal: 0,    rough: 0.98, tex: 'foam',  label: 'foam (HR35)' },
  bought:     { colour: '#5f6a77', metal: 0.35, rough: 0.6,  tex: null,    label: 'bought in' },
};
const UNKNOWN_MATERIAL = { colour: '#5a6472', metal: 0.1, rough: 0.8, label: 'not stated' };

// Colour alone was not enough to tell a steel rail from a ply panel — at a
// distance, in a dark scene, a grey-blue box and a tan box are both just boxes.
// Each material family gets a drawn surface as well: grain along the sheet,
// a brushed streak on metal, an open cell on foam. Generated here rather than
// loaded, so there are no image files to ship or go missing.
const textureCache = new Map();

function makeTexture(kind) {
  if (textureCache.has(kind)) return textureCache.get(kind);
  const c = document.createElement('canvas');
  c.width = c.height = 128;
  const g = c.getContext('2d');
  g.fillStyle = '#ffffff';
  g.fillRect(0, 0, 128, 128);

  if (kind === 'wood') {
    // Long, irregular, close-spaced: it should read as grain at a glance and
    // vanish into a flat tone up close, not turn the model into a barcode.
    for (let i = 0; i < 46; i++) {
      const y = Math.random() * 128;
      g.strokeStyle = `rgba(0,0,0,${0.04 + Math.random() * 0.09})`;
      g.lineWidth = 0.5 + Math.random() * 1.4;
      g.beginPath();
      g.moveTo(0, y);
      g.bezierCurveTo(42, y + (Math.random() - 0.5) * 5, 86, y + (Math.random() - 0.5) * 5, 128, y);
      g.stroke();
    }
  } else if (kind === 'metal') {
    // Brushed, and across the short way, which is how extrusion and rolled
    // steel actually look.
    for (let i = 0; i < 150; i++) {
      const x = Math.random() * 128;
      g.strokeStyle = `rgba(${Math.random() > 0.5 ? '255,255,255' : '0,0,0'},${0.05 + Math.random() * 0.1})`;
      g.lineWidth = 0.4 + Math.random();
      g.beginPath();
      g.moveTo(x, 0);
      g.lineTo(x + (Math.random() - 0.5) * 4, 128);
      g.stroke();
    }
  } else if (kind === 'foam') {
    for (let i = 0; i < 340; i++) {
      g.fillStyle = `rgba(0,0,0,${0.03 + Math.random() * 0.07})`;
      g.beginPath();
      g.arc(Math.random() * 128, Math.random() * 128, 1 + Math.random() * 2.6, 0, Math.PI * 2);
      g.fill();
    }
  } else {
    textureCache.set(kind, null);
    return null;
  }

  const tex = new THREE.CanvasTexture(c);
  tex.wrapS = tex.wrapT = THREE.RepeatWrapping;
  tex.repeat.set(3, 3);
  textureCache.set(kind, tex);
  return tex;
}

let byMaterial = false;

function materialStyle(name) {
  return MATERIALS[name] || UNKNOWN_MATERIAL;
}

function applyColourMode() {
  for (const e of meshes) {
    const part = e.part;
    const mat = e.object.material;
    if (!mat || !mat.color) continue;
    if (byMaterial && part.group === 'build') {
      const st = materialStyle(part.material);
      mat.color.set(st.colour);
      if ('metalness' in mat) mat.metalness = st.metal;
      if ('roughness' in mat) mat.roughness = st.rough;
      if ('map' in mat) mat.map = makeTexture(st.tex);
    } else {
      mat.color.set(part.colour);
      if ('metalness' in mat) mat.metalness = 0.02;
      if ('roughness' in mat) mat.roughness = 0.72;
      if ('map' in mat) mat.map = null;
    }
    mat.needsUpdate = true;
  }
  buildMaterialLegend();
}

function buildMaterialLegend() {
  const host = document.getElementById('material-legend');
  if (!host) return;
  host.innerHTML = '';
  if (!byMaterial) return;

  // Totalled from the parts themselves, so the legend cannot drift away from
  // the geometry the way a hand-written key would.
  const totals = new Map();
  for (const p of model.parts) {
    if (p.group !== 'build' || !p.kg) continue;
    const key = p.material || '';
    totals.set(key, (totals.get(key) || 0) + p.kg);
  }
  const rows = [...totals].sort((a, b) => b[1] - a[1]);
  for (const [name, kg] of rows) {
    const st = materialStyle(name);
    const row = document.createElement('div');
    row.className = 'legend-row';
    row.innerHTML =
      `<span class="legend-swatch" style="background:${st.colour}"></span>` +
      `<span class="legend-name">${st.label}</span>` +
      `<span class="legend-kg">${kg.toFixed(1)} kg</span>`;
    host.appendChild(row);
  }
  const total = rows.reduce((a, r) => a + r[1], 0);
  const foot = document.createElement('div');
  foot.className = 'legend-row legend-total';
  foot.innerHTML = `<span class="legend-swatch"></span><span class="legend-name">total</span>` +
    `<span class="legend-kg">${total.toFixed(1)} kg</span>`;
  host.appendChild(foot);
}

function resetAnimations() {
  stopRoute();
  for (const name of partT.keys()) tweenPart(name, 0, 500);
  for (const p of model.parts) {
    if (p.pivot && !p.motion) {
      const e = meshFor(p.name);
      if (e) {
        e.object.position.copy(e.base);
        e.object.rotation.set(0, 0, 0);
        e.object.visible = p.visible;
        const cb = document.querySelector(`input[data-layer="${p.name}"]`);
        if (cb) cb.checked = p.visible;
      }
    }
  }
  for (const b of document.querySelectorAll('#anim-motions button, #anim-modes button')) {
    b.classList.remove('active');
  }
  const sleep = document.querySelector('#anim-modes button[data-pose="sleep"]');
  if (sleep) sleep.classList.add('active');
  readout.textContent = '';
}

document.getElementById('btn-anim-reset').addEventListener('click', resetAnimations);

// --- panels ---------------------------------------------------------------
// Which panels you keep open is a working preference, so it survives a reload.

for (const d of document.querySelectorAll('details.panel')) {
  const key = `vito.panel.${d.id || d.querySelector('summary').textContent.trim()}`;
  const saved = localStorage.getItem(key);
  if (saved !== null) d.open = saved === '1';
  d.addEventListener('toggle', () => localStorage.setItem(key, d.open ? '1' : '0'));
}

// --- sidebar --------------------------------------------------------------

function renderSidebar() {
  const meta = model.meta;
  document.getElementById('veh-title').textContent = `${meta.model} ${meta.length_variant}`;
  document.getElementById('veh-sub').textContent =
    `${meta.variant} · ${meta.drivetrain} · ${meta.model_year} · ${meta.hand_of_drive}`;

  const m = model.metrics;
  const dl = document.getElementById('metrics');
  dl.innerHTML = '';
  const rows = [
    ['Length', m.build_length, 'mm'],
    ['Width at arches', m.build_width_at_arches, 'mm'],
    ['Width max', m.build_width_max, 'mm'],
    ['Width at rear', m.build_width_at_rear, 'mm'],
    ['Height', m.build_height, 'mm'],
    ['Arch apex', m.arch_top_above_floor, 'mm'],
    ['Flat run', m.longest_flat_run, 'mm'],
    ['Floor from ground', m.floor_height_ground, 'mm'],
    ['Floor area', m.floor_area_m2, 'm²'],
    ['Free volume', m.build_volume_m3, 'm³'],
    ['Under row 2', m.under_row2_volume_l, 'L'],
  ];
  for (const [label, value, unit] of rows) {
    if (value === undefined || value === null) continue;
    const div = document.createElement('div');
    const dt = document.createElement('dt');
    dt.textContent = label;
    const dd = document.createElement('dd');
    const num = unit === 'mm' || unit === 'L' ? Math.round(value) : value.toFixed(2);
    dd.innerHTML = `${num}<span class="unit">${unit}</span>`;
    div.append(dt, dd);
    dl.append(div);
  }

  renderFindings();
  renderLayers();
  renderCalibration();
}

function renderFindings() {
  const list = document.getElementById('findings-list');
  const section = document.getElementById('findings-section');
  const findings = model.findings || [];
  list.innerHTML = '';
  section.classList.toggle('hidden', findings.length === 0);
  document.getElementById('findings-count').textContent = findings.length;

  for (const f of findings) {
    const li = document.createElement('li');
    li.className = f.severity;
    const title = f.module ? `${f.severity} · ${f.module} vs ${f.against}` : `${f.severity} · ${f.against}`;
    const b = document.createElement('b');
    b.textContent = title;
    li.append(b, document.createTextNode(f.message));
    list.append(li);
  }
}

// Hide everything that is not the furniture. What is left is the thing you are
// actually building — and once it is out of the van, the thing you would carry
// into a workshop.
function showOnlyTheBuild(only) {
  for (const e of meshes) {
    const isBuild = e.part.group === 'build' && !!e.part.removal;
    const visible = only ? isBuild : e.part.visible;
    e.object.visible = visible;
    const cb = document.querySelector(`input[data-layer="${e.part.name}"]`);
    if (cb) cb.checked = visible;
  }
}

// THE SKELETON: what is left when the boxes, the bed and the gear are gone —
// the platform, its bearers, the posts and the rails everything else is screwed
// to. It is the only part of the build the skeleton buttons actually change,
// and it is entirely hidden behind the drawers, which is why switching from
// timber to aluminium looked like it did nothing at all.
//
// Defined from what the model already knows rather than from a list of names:
// anything that comes out in the last pass of the strip (the fixtures), plus
// anything cut from a framing material. No third source of truth to maintain.
const FRAME_MATERIALS = new Set(['spruce', 'alu_profile']);

function isFramePart(p) {
  if (p.group !== 'build') return false;
  // A carcass is a box that stores things, even when it is bolted in and comes
  // out with the frame. Leaving the front locker in drowned the posts it was
  // meant to reveal — six sheets of ply around four 45 x 20 studs.
  if (p.shape === 'carcass') return false;
  return p.removal === 4 || FRAME_MATERIALS.has(p.material);
}

function showOnlyTheFrame(only) {
  for (const e of meshes) {
    const visible = only ? isFramePart(e.part) : e.part.visible;
    e.object.visible = visible;
    const cb = document.querySelector(`input[data-layer="${e.part.name}"]`);
    if (cb) cb.checked = visible;
  }
}

function renderLayers() {
  const layers = document.getElementById('layers');
  layers.innerHTML = '';
  const order = ['build', 'constraints', 'seating', 'vehicle', 'reference'];
  const byGroup = new Map();
  for (const p of model.parts) {
    if (!byGroup.has(p.group)) byGroup.set(p.group, []);
    byGroup.get(p.group).push(p);
  }
  for (const g of order) {
    const parts = byGroup.get(g);
    if (!parts) continue;

    const title = document.createElement('div');
    title.className = 'group-title';
    title.textContent = g;
    layers.append(title);

    for (const p of parts) {
      const row = document.createElement('label');
      row.className = 'layer';

      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = p.visible;
      cb.dataset.layer = p.name;
      cb.addEventListener('change', () => {
        const entry = meshes.find((x) => x.part.name === p.name);
        if (entry) entry.object.visible = cb.checked;
      });

      const sw = document.createElement('i');
      sw.className = 'swatch';
      sw.style.background = p.colour;

      const label = document.createElement('span');
      label.textContent = p.label;
      label.title = p.note || p.label;

      row.append(cb, sw, label);
      layers.append(row);
    }
  }
}

function renderCalibration() {
  const est = model.estimates || [];
  document.getElementById('calib-count').textContent = est.length;
  const list = document.getElementById('calib-list');
  list.innerHTML = '';
  document.getElementById('calib-section').classList.toggle('hidden', est.length === 0);
  for (const e of est) {
    const li = document.createElement('li');
    li.innerHTML = `<b>${e.path}</b> — ${Math.round(e.value)} mm`;
    if (e.note) li.title = e.note;
    list.append(li);
  }
}

// --- section plane --------------------------------------------------------
//
// The section is the tool for deciding what is what exactly: cut anywhere and
// read the true interior width and height at that station, straight off the
// lofted geometry rather than off a nominal number.

const clipPlanes = [];
let sectionAxis = 'off';
let sectionFlip = false;

const sectionSlider = document.getElementById('section-pos');
const sectionReadout = document.getElementById('section-readout');

function axisBounds(axis) {
  const i = { x: 0, y: 1, z: 2 }[axis];
  return [model.bounds.min[i], model.bounds.max[i]];
}

function configureSectionSlider() {
  if (sectionAxis === 'off') {
    sectionSlider.disabled = true;
    return;
  }
  const [lo, hi] = axisBounds(sectionAxis);
  sectionSlider.min = Math.round(lo);
  sectionSlider.max = Math.round(hi);
  sectionSlider.step = 5;
  sectionSlider.disabled = false;
  if (+sectionSlider.value < lo || +sectionSlider.value > hi) {
    sectionSlider.value = Math.round((lo + hi) / 2);
  }
  applySection();
}

function applySection() {
  clipPlanes.length = 0;
  if (sectionAxis !== 'off') {
    const n = { x: [1, 0, 0], y: [0, 1, 0], z: [0, 0, 1] }[sectionAxis];
    const dir = sectionFlip ? 1 : -1;
    const normal = new THREE.Vector3(n[0] * dir, n[1] * dir, n[2] * dir);
    const at = +sectionSlider.value;
    clipPlanes.push(new THREE.Plane(normal, -dir * at));
  }
  for (const m of meshes) {
    if (m.object.isMesh) {
      m.object.material.clippingPlanes = clipPlanes.length ? clipPlanes : null;
      m.object.material.needsUpdate = true;
    }
  }
  updateSectionReadout();
}

// Returns null outside the modelled interior. The profile table only covers
// the load area, and clamping past its ends would report cab positions with
// load-area numbers — confidently wrong, which is worse than blank.
function sampleProfileAt(x) {
  const p = model.profile;
  if (!p || !p.x || !p.x.length) return null;
  if (x < p.x[0] || x > p.x[p.x.length - 1]) return null;
  let i = 0;
  while (i + 1 < p.x.length && p.x[i + 1] < x) i++;
  return {
    widthAtFloor: p.width_at_floor[i],
    widthMax: p.width_max[i],
    roofZ: p.roof_z[i],
    archTopZ: p.arch_top_z[i],
  };
}

function updateSectionReadout() {
  if (sectionAxis === 'off') {
    sectionReadout.textContent = '';
    return;
  }
  const at = +sectionSlider.value;
  if (sectionAxis !== 'x') {
    const label = sectionAxis === 'y'
      ? 'from the centreline'
      : `from the ground (${Math.round(at - floorZ)} from the floor)`;
    sectionReadout.innerHTML = `cut at <b>${at} mm</b> ${label}`;
    return;
  }
  const s = sampleProfileAt(at);
  if (!s) {
    const p = model.profile;
    const range = p && p.x && p.x.length
      ? `\nthe modelled interior runs X ${Math.round(p.x[0])} to ${Math.round(p.x[p.x.length - 1])}`
      : '';
    sectionReadout.innerHTML =
      `X <b>${at} mm</b> from the front axle\n<b>cab area</b> — not modelled${range}`;
    return;
  }
  const arch = s.archTopZ > floorZ + 0.5
    ? `arch here  <b>${Math.round(s.archTopZ - floorZ)} mm</b> tall`
    : `arch here  <b>none</b>`;
  sectionReadout.innerHTML =
    `X <b>${at} mm</b> from the front axle\n` +
    `width at floor  <b>${Math.round(s.widthAtFloor)} mm</b>\n` +
    `widest          <b>${Math.round(s.widthMax)} mm</b>\n` +
    `height          <b>${Math.round(s.roofZ - floorZ)} mm</b>\n` +
    arch;
}

for (const btn of document.querySelectorAll('#section-axis button')) {
  btn.addEventListener('click', () => {
    for (const b of document.querySelectorAll('#section-axis button')) b.classList.remove('active');
    btn.classList.add('active');
    sectionAxis = btn.dataset.axis;
    configureSectionSlider();
    if (sectionAxis === 'off') applySection();
  });
}
sectionSlider.addEventListener('input', applySection);
document.getElementById('section-flip').addEventListener('change', (e) => {
  sectionFlip = e.target.checked;
  applySection();
});

// --- measure tool ---------------------------------------------------------

let measuring = false;
let measurePoints = [];
const measureBox = document.getElementById('measure-box');
const measureText = document.getElementById('measure-text');

const measureGroup = new THREE.Group();
scene.add(measureGroup);

function setMeasuring(on) {
  measuring = on;
  document.getElementById('btn-measure').classList.toggle('active', on);
  measureBox.classList.toggle('hidden', !on);
  if (!on) clearMeasure();
  else {
    measurePoints = [];
    measureText.textContent = 'Click the first point.';
  }
}

function clearMeasure() {
  measureGroup.clear();
  measurePoints = [];
}

function addMeasurePoint(p) {
  if (measurePoints.length === 2) {
    clearMeasure();
  }
  measurePoints.push(p.clone());

  const dot = new THREE.Mesh(
    new THREE.SphereGeometry(22, 12, 10),
    new THREE.MeshBasicMaterial({ color: 0xffd479 })
  );
  dot.position.copy(p);
  measureGroup.add(dot);

  if (measurePoints.length === 1) {
    measureText.textContent = `from  X ${r(p.x)}  Y ${r(p.y)}  Z ${r(p.z - zRef())}\nClick the second point.`;
    return;
  }

  const [a, b] = measurePoints;
  measureGroup.add(new THREE.Line(
    new THREE.BufferGeometry().setFromPoints([a, b]),
    new THREE.LineBasicMaterial({ color: 0xffd479 })
  ));

  const d = a.distanceTo(b);
  measureText.textContent =
    `distance  ${r(d)} mm\n` +
    `ΔX ${r(Math.abs(b.x - a.x))}   ΔY ${r(Math.abs(b.y - a.y))}   ΔZ ${r(Math.abs(b.z - a.z))}\n` +
    `Click again to start over.`;
}

const zRef = () => (measureFromFloor ? floorZ : 0);

document.getElementById('btn-measure').addEventListener('click', () => setMeasuring(!measuring));

// --- picking --------------------------------------------------------------

const raycaster = new THREE.Raycaster();
const pointer = new THREE.Vector2();
const pickedBox = document.getElementById('picked');

let downAt = null;
const DRAG_SLOP = 4;

function onPointerDown(ev) {
  downAt = { x: ev.clientX, y: ev.clientY };
}

function hitsUnder(ev) {
  const rect = renderer.domElement.getBoundingClientRect();
  pointer.x = ((ev.clientX - rect.left) / rect.width) * 2 - 1;
  pointer.y = -((ev.clientY - rect.top) / rect.height) * 2 + 1;
  raycaster.setFromCamera(pointer, camera);
  const candidates = meshes.filter((m) => m.object.visible && m.object.isMesh).map((m) => m.object);
  return raycaster.intersectObjects(candidates, false);
}

function onClick(ev) {
  if (downAt) {
    const moved = Math.hypot(ev.clientX - downAt.x, ev.clientY - downAt.y);
    downAt = null;
    if (moved > DRAG_SLOP) return;
  }
  const hits = hitsUnder(ev);

  if (measuring) {
    if (hits.length) addMeasurePoint(hits[0].point);
    return;
  }
  if (!hits.length) {
    pickedBox.classList.add('hidden');
    selectionBox.visible = false;
    selectedObject = null;
    return;
  }
  // Prefer a solid part over the translucent envelopes wrapping everything.
  const solid = hits.find((h) => h.object.userData.part.opacity >= 0.9);
  showPart((solid || hits[0]).object);
}

function showPart(object) {
  const part = object.userData.part;
  const entry = meshes.find((m) => m.object === object);
  document.getElementById('picked-label').textContent = part.label;
  document.getElementById('picked-note').textContent = part.note || '';

  // Precise: for a part mid-rotation the transformed bounding box is bigger
  // than the part, and a readout that grows when you tilt something is worse
  // than no readout at all.
  entry.object.updateMatrixWorld(true);
  const b = entry.box.setFromObject(entry.object, true);
  const refName = measureFromFloor ? 'floor' : 'ground';
  document.getElementById('picked-dims').textContent =
    `size   ${r(b.max.x - b.min.x)} × ${r(b.max.y - b.min.y)} × ${r(b.max.z - b.min.z)} mm\n` +
    `X      ${r(b.min.x)} → ${r(b.max.x)}  (from front axle)\n` +
    `Y      ${r(b.min.y)} → ${r(b.max.y)}  (from centreline)\n` +
    `Z      ${r(b.min.z - zRef())} → ${r(b.max.z - zRef())}  (from ${refName})`;

  pickedBox.classList.remove('hidden');
  selectionBox.box.copy(b);
  selectionBox.visible = true;
  selectedObject = object;
}

let selectedObject = null;

const r = (v) => Math.round(v);

// --- cursor readout -------------------------------------------------------

const hudPos = document.getElementById('hud-pos');
const groundPlane = new THREE.Plane();
const hitPoint = new THREE.Vector3();

function onMove(ev) {
  if (!model) return;
  const rect = renderer.domElement.getBoundingClientRect();
  pointer.x = ((ev.clientX - rect.left) / rect.width) * 2 - 1;
  pointer.y = -((ev.clientY - rect.top) / rect.height) * 2 + 1;
  raycaster.setFromCamera(pointer, camera);

  const z = zRef();
  groundPlane.set(new THREE.Vector3(0, 0, 1), -z);
  if (raycaster.ray.intersectPlane(groundPlane, hitPoint)) {
    const plane = measureFromFloor ? `floor plane, ${r(floorZ)} above ground` : 'ground plane';
    hudPos.textContent = `X ${r(hitPoint.x)}   Y ${r(hitPoint.y)}   ·   ${plane}`;
  } else {
    hudPos.textContent = '—';
  }
}

// --- views ----------------------------------------------------------------

// WHERE THINGS ARE NOW, not where they were loaded. The boxes cached at load
// time are wrong the moment anything moves, and once the whole build has been
// carried 2400 mm out of the back of the van, framing on the old ones points
// the camera at an empty van.
function sceneBox() {
  const box = new THREE.Box3();
  const one = new THREE.Box3();
  for (const m of meshes) {
    if (!m.object.visible) continue;
    m.object.updateMatrixWorld(true);
    box.union(one.setFromObject(m.object, true));
  }
  return box;
}

function sceneCentre() {
  const box = sceneBox();
  if (box.isEmpty()) return new THREE.Vector3(2000, 0, 1000);
  return box.getCenter(new THREE.Vector3());
}

let currentView = 'iso';

function setView(name) {
  currentView = name || currentView;
  name = currentView;
  const box = sceneBox();
  const c = sceneCentre();
  // Pull back far enough to hold whatever is actually on screen.
  let d = 7500;
  if (!box.isEmpty()) {
    const s = box.getSize(new THREE.Vector3());
    d = Math.max(3500, Math.max(s.x, s.y, s.z) * 1.45);
  }
  const positions = {
    iso: [c.x - d * 0.7, c.y - d * 0.8, c.z + d * 0.5],
    side: [c.x, c.y - d, c.z],
    top: [c.x, c.y - 1, c.z + d],
    rear: [c.x + d, c.y, c.z + 300],
  };
  const p = positions[name] || positions.iso;
  camera.position.set(p[0], p[1], p[2]);
  controls.target.copy(c);
  controls.update();
}

// --- controls wiring ------------------------------------------------------

// The phone drawer. Tapping anything that acts on the model closes it again,
// because on a phone the panel and the thing it controls cannot both be on
// screen, and having to close it by hand every time is how a tool gets left
// on the desk.
const appEl = document.getElementById('app');
document.getElementById('btn-panel').addEventListener('click', () => {
  appEl.classList.toggle('panel-open');
});
document.getElementById('sidebar').addEventListener('click', (e) => {
  if (e.target.closest('button') && matchMedia('(max-width: 820px)').matches) {
    appEl.classList.remove('panel-open');
  }
});


for (const btn of document.querySelectorAll('[data-view]')) {
  btn.addEventListener('click', () => setView(btn.dataset.view));
}

document.getElementById('opt-explode').addEventListener('input', (e) => {
  explodeT = Number(e.target.value) / 100;
  applyAll();
});

document.getElementById('opt-material').addEventListener('change', (e) => {
  byMaterial = e.target.checked;
  applyColourMode();
});

document.getElementById('opt-wire').addEventListener('change', (e) => {
  for (const m of meshes) {
    if (m.object.isMesh) m.object.material.wireframe = e.target.checked;
  }
});

document.getElementById('opt-grid').addEventListener('change', (e) => {
  grid.visible = e.target.checked;
  axes.visible = e.target.checked;
});

document.getElementById('opt-floorref').addEventListener('change', (e) => {
  measureFromFloor = e.target.checked;
  updateSectionReadout();
});

document.getElementById('btn-reload').addEventListener('click', load);

renderer.domElement.addEventListener('pointerdown', onPointerDown);
renderer.domElement.addEventListener('click', onClick);
renderer.domElement.addEventListener('pointermove', onMove);

// --- resize + loop --------------------------------------------------------

function resize() {
  const w = stage.clientWidth;
  const h = stage.clientHeight;
  renderer.setSize(w, h, false);
  camera.aspect = w / h;
  camera.updateProjectionMatrix();
}
new ResizeObserver(resize).observe(stage);
resize();

function tick() {
  const now = performance.now();
  stepTweens(now);
  stepRemoval(now);
  stepRoute(now);
  if (selectionBox.visible && selectedObject) {
    selectedObject.updateMatrixWorld(true);
    selectionBox.box.setFromObject(selectedObject, true);
  }
  controls.update();
  renderer.render(scene, camera);
  requestAnimationFrame(tick);
}
tick();

load();
