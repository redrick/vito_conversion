// Vito conversion planner — viewer.
//
// The model arrives from /api/model already in vehicle coordinates:
//   X rearward from the front axle, Y right of centreline, Z up from ground.
// We keep those coordinates untouched in the scene and just tell three.js that
// Z is up, so every number on screen is a number you can measure in the van.

import * as THREE from 'three';
import { OrbitControls } from 'three/addons/controls/OrbitControls.js';
import { createWorld } from './scenes.js';
import { createEditor } from './edit.js';
import { ask, inBrowser } from './api.js';

const stage = document.getElementById('stage');
const errBox = document.getElementById('error');

const scene = new THREE.Scene();
scene.background = new THREE.Color(0x14171c);

const camera = new THREE.PerspectiveCamera(42, 1, 10, 60000);
camera.up.set(0, 0, 1);

const renderer = new THREE.WebGLRenderer({ antialias: true });
renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
renderer.shadowMap.type = THREE.PCFSoftShadowMap;
stage.appendChild(renderer.domElement);

const controls = new OrbitControls(camera, renderer.domElement);
controls.enableDamping = true;
controls.dampingFactor = 0.08;
controls.screenSpacePanning = true;

// --- lighting -------------------------------------------------------------
const technicalLights = new THREE.Group();
scene.add(technicalLights);
technicalLights.add(new THREE.HemisphereLight(0xbcc6d6, 0x2a2f38, 1.1));
const key = new THREE.DirectionalLight(0xffffff, 1.45);
key.position.set(-3000, -4000, 6000);
technicalLights.add(key);
const fill = new THREE.DirectionalLight(0xaebbd0, 0.6);
fill.position.set(5000, 3000, 2000);
technicalLights.add(fill);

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
window.__vito = { get meshes() { return meshes; }, scene, get model() { return model; }, get app() { return app; }, get editor() { return editor; } };
let floorZ = 0;

// --- loading --------------------------------------------------------------

// The layout and the skeleton ride in the address, so a reload or a bookmark
// comes back to the same build. No layout named means Light; 'original' is the
// design in the spec itself.
const DEFAULT_LAYOUT = 'light';

function wanted() {
  const q = new URLSearchParams(location.search);
  const variant = q.get('variant') || '';
  const layout = q.get('layout') || (variant ? 'original' : DEFAULT_LAYOUT);
  return { variant, layout };
}

function showModel(data) {
  model = data;
  floorZ = data.floor_z;
  buildScene();
  renderSidebar();
}

async function load() {
  let res, data;
  const wait = document.getElementById('toast');
  if (inBrowser && !model) { wait.textContent = 'Loading the van…'; wait.classList.remove('hidden'); }
  try {
    const { layout, variant } = wanted();
    const q = new URLSearchParams({ layout: layout === 'original' ? '' : layout, variant });
    res = await ask('/api/model?' + q, { cache: 'no-store' });
    data = await res.json();
  } catch (e) {
    return showError(`${inBrowser ? 'The planner could not start.' : 'Could not reach the server.'}\n\n${e}`);
  } finally {
    if (inBrowser && !model) wait.classList.add('hidden');
  }
  if (!res.ok) {
    return showError(`Spec rejected:\n\n${data.error || res.statusText}`);
  }
  hideError();
  const first = !model;
  showModel(data);
  editor.loaded();
  if (vanHidden) hideVan(true);
  if (first) {
    const q = new URLSearchParams(location.search);
    world.state.night = q.has('night');
    world.state.real = q.get('look') !== 'technical';
    syncLook();
    if (!world.state.real) return setView('iso');
    if (q.has('sit')) return world.sit(q.get('sit'));
    world.play(q.get('scene') || 'driving', { instant: true });
  } else if (world.state.scene) {
    world.play(world.state.scene, { instant: true, camera: false });
  }
}

const showError = (msg) => { errBox.textContent = msg; errBox.classList.remove('hidden'); };
const hideError = () => errBox.classList.add('hidden');

// --- scene construction ---------------------------------------------------

function buildScene() {
  for (const m of meshes) {
    m.object.traverse((o) => { if (o.geometry) o.geometry.dispose(); });
    if (m.tech) m.tech.dispose();
    if (m.real) m.real.dispose();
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
  buildOpen();
  world.dress();
  editor.paint();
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

function meshFor(name) {
  return meshes.find((m) => m.part.name === name);
}

// Movement composes along the follows chain: a carcass panel follows its
// drawer, a tap follows the kitchen it stands in, and a backrest folds on a seat
// that is itself tipping forward. Each link is a full transform, so a turn
// inside a turn comes out right.
const step1 = new THREE.Matrix4();
const step2 = new THREE.Matrix4();

function poseOf(part) {
  const m = new THREE.Matrix4();
  let p = part;
  for (let guard = 0; p && guard < 12; guard++) {
    const mo = p.motion;
    const t = partT.get(p.name) || 0;
    if (mo && t) {
      if (mo.kind === 'hinge') {
        const [x, y, z] = p.pivot || [0, 0, 0];
        const a = mo.amount * DEG * t;
        step1.makeTranslation(x, y, z);
        step1.multiply(mo.axis === 'x' ? step2.makeRotationX(a) : mo.axis === 'y' ? step2.makeRotationY(a) : step2.makeRotationZ(a));
        step1.multiply(step2.makeTranslation(-x, -y, -z));
      } else {
        const v = [0, 0, 0];
        v[AXIS[mo.axis]] = mo.amount * t;
        step1.makeTranslation(...v);
      }
      m.premultiply(step1);
    }
    p = p.follows ? partsByName.get(p.follows) : null;
  }
  return m;
}

function applyAll() {
  for (const e of meshes) {
    const part = e.part;
    // The dog is moved by its route, not by a hinge.
    if (part.name.startsWith('route_')) continue;
    const blown = explodeOffset(part, e);
    e.object.position.copy(e.base);
    e.object.rotation.set(0, 0, 0);
    if (part.motion || part.follows) {
      const m = poseOf(part);
      e.object.position.applyMatrix4(m);
      e.object.quaternion.setFromRotationMatrix(m);
    }
    if (blown) e.object.position.add(blown);
    if (e.nudge) e.object.position.add(e.nudge);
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

// moveTo takes the named parts to where they should be, in the order hands have
// to do it: things being put back go first, undone in reverse, and then things
// being moved, dependencies first. A newer call replaces one still running.
let moveTicket = 0;

function moveTo(targets, { instant = false, done = null } = {}) {
  const ticket = ++moveTicket;
  tweens.clear();
  markOpen(targets);
  const now = (p) => partT.get(p.name) || 0;
  const wants = (p) => targets.has(p.name) && Math.abs(targets.get(p.name) - now(p)) > 1e-3;
  if (instant) {
    for (const p of model.parts) if (p.motion && targets.has(p.name)) partT.set(p.name, targets.get(p.name));
    applyAll();
    if (done) done();
    return;
  }
  const stages = motionStages(model.parts);
  const back = [...stages].reverse().map((s) => s.filter((p) => wants(p) && targets.get(p.name) < now(p)));
  const forth = stages.map((s) => s.filter((p) => wants(p) && targets.get(p.name) > now(p)));
  const order = [...back, ...forth].filter((s) => s.length);
  const next = () => {
    if (ticket !== moveTicket) return;
    const s = order.shift();
    if (!s) { if (done) done(); return; }
    for (const p of s) tweenPart(p.name, targets.get(p.name), 700);
    setTimeout(next, 740);
  };
  next();
}

// needsOf is everything that has to be somewhere before these parts can move,
// however many steps back that goes.
function needsOf(reqs, into = new Map()) {
  for (const r of reqs || []) {
    if (into.has(r.part)) continue;
    into.set(r.part, r.at);
    const p = partsByName.get(r.part);
    if (p && p.motion && r.at > 0) needsOf(p.motion.requires, into);
  }
  return into;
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

  for (const name of r.hide || []) {
    const e = meshFor(name);
    if (e) { e.object.visible = false; hiddenByRoute.push(e); }
  }

  // Whatever the route says has to move gets moved first — that dependency is
  // the most useful thing the animation has to say.
  moveTo(needsOf(r.requires), {
    done: () => {
      world.routeOn();
      entry.object.position.set(...r.points[0]);
      const [a, b] = r.points;
      entry.object.rotation.set(0, 0, Math.atan2(b[1] - a[1], b[0] - a[0]));
      entry.object.visible = true;
      const ms = Math.min(9000, Math.max(3000, (r.length_mm / 900) * 1000));
      route = { r, entry, t0: performance.now() + 300, ms };
    },
  });
}

const hiddenByRoute = [];

function stopRoute() {
  moveTicket++;
  for (const e of hiddenByRoute.splice(0)) e.object.visible = e.part.visible;
  if (model) for (const x of model.routes || []) { const e = meshFor(x.part); if (e) e.object.visible = false; }
  route = null;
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
  // It stays where it got to: a dog that vanishes on arrival did not get out.
  if (u >= 1) {
    route = null;
    if (r.tightest_gate_at) app.caption(`Out. The tightest spot is the ${r.tightest_gate_at}, with ${Math.round(r.tightest_gate)} mm to spare.`);
  }
}

// --- buttons --------------------------------------------------------------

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

// --- opening things -------------------------------------------------------
//
// One button for each thing you open by hand: the tailgate and whatever in the
// build slides out or lifts up on its own. The seats and the bed belong to the
// scenes, and what rides inside something else opens with it.
const openable = (p) => p.motion && (p.name === 'tailgate' ||
  (p.group === 'build' && !p.follows && p.motion.travel == null));

function markOpen(targets) {
  for (const b of document.querySelectorAll('#open-buttons button')) {
    const n = b.dataset.motion;
    b.classList.toggle('active', (targets.get(n) ?? partT.get(n) ?? 0) > 0.5);
  }
}

const movedFor = new Map(); // part name -> where its dependencies were before it opened

// Move one thing, and whatever it says has to move first moves first and goes
// back last. Closing puts back only what opening moved, to where it was, and
// folds away anything that needs this to be open.
function openTargets(p, open) {
  if (open) {
    const targets = needsOf(p.motion.requires);
    movedFor.set(p.name, new Map([...targets].filter(([n, at]) => (partT.get(n) || 0) !== at).map(([n]) => [n, partT.get(n) || 0])));
    targets.set(p.name, 1);
    if (p.motion.kind === 'slide' && partsByName.has('tailgate')) targets.set('tailgate', 1);
    return targets;
  }
  const targets = new Map(movedFor.get(p.name) || []);
  movedFor.delete(p.name);
  targets.set(p.name, 0);
  const shut = p.name === 'tailgate' ? model.parts.filter((x) => openable(x) && x.motion.kind === 'slide') : [];
  for (const x of shut) targets.set(x.name, 0);
  for (const x of model.parts) {
    if (x.motion && (x.motion.requires || []).some((r) => r.at > 0 && targets.get(r.part) === 0)) targets.set(x.name, 0);
  }
  return targets;
}

function buildOpen() {
  const host = document.getElementById('open-buttons');
  host.textContent = '';
  partT.clear();
  tweens.clear();
  moveTicket++;
  movedFor.clear();
  hiddenByRoute.length = 0;
  partsByName.clear();
  route = null;
  for (const p of model.parts) {
    partsByName.set(p.name, p);
    if (p.motion) partT.set(p.name, 0);
  }
  for (const p of model.parts.filter(openable)) {
    const label = (p.motion.label || p.label).replace(/ - .*/, '');
    makeButton(host, label, (b) => moveTo(openTargets(p, !b.classList.contains('active')))).dataset.motion = p.name;
  }
}

// --- sidebar --------------------------------------------------------------

// What to go and measure, in the words you would use standing at the van. Only
// the ones the furniture depends on, and each leaves the list once the spec
// says it has been measured.
const MEASURE = [
  ['interior.height_max', 'Floor to ceiling'],
  ['wheel_arches.height_above_floor', 'Wheel arch, height above floor'],
  ['wheel_arches.length', 'Wheel arch, length along floor'],
  ['pillars.intrusion', 'How far the pillars stick out'],
  ['seating.row2.width', 'Row 2, width'],
  ['seating.row2.cushion_top_above_floor', 'Row 2, floor to top of seat'],
  ['seating.row2.under_seat_clear_height', 'Row 2, free height underneath'],
  ['seating.row1.seat_width', 'Front seat, width'],
  ['interior.floor_top_z', 'Ground to van floor'],
  ['apertures.rear_doors.hinge_z', 'Ground to tailgate hinge'],
  ['roof_bars.first_x', 'Front wheel centre back to first roof point'],
  ['roof_bars.gaps.1', 'Roof points, first to second'],
  ['roof_bars.gaps.2', 'Roof points, second to third'],
  ['roof_bars.gaps.3', 'Roof points, third to last'],
];

function renderSidebar() {
  const guesses = new Map((model.estimates || []).map((e) => [e.path, e.value]));
  const todo = MEASURE.filter(([path]) => guesses.has(path));
  const list = document.getElementById('measure-list');
  list.textContent = '';
  for (const [path, label] of todo) {
    const row = document.createElement('div');
    const dt = document.createElement('dt');
    dt.textContent = label;
    const dd = document.createElement('dd');
    dd.textContent = `${Math.round(guesses.get(path))} mm`;
    row.append(dt, dd);
    list.append(row);
  }
  document.getElementById('measure-section').classList.toggle('hidden', !todo.length);
}

// Just the furniture, without the van round it.
let vanHidden = false;

function hideVan(yes) {
  vanHidden = yes;
  document.getElementById('opt-hidevan').checked = yes;
  if (yes) { stopRoute(); world.empty(); }
  world.bare(yes);
  for (const e of meshes) e.object.visible = e.part.visible && (!yes || e.part.group === 'build');
}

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

const zRef = () => floorZ;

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
  const candidates = meshes.filter((m) => m.object.visible && m.object.isMesh && !m.unpickable).map((m) => m.object);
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
  if (editor.active()) return; // the editor does its own picking
  if (!hits.length) {
    pickedBox.classList.add('hidden');
    selectionBox.visible = false;
    selectedObject = null;
    return;
  }
  // Prefer a solid part over the translucent envelopes wrapping everything.
  const solid = hits.find((h) => h.object.userData.part.opacity >= 0.9 && h.object.userData.part.group !== 'reference');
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
  document.getElementById('picked-dims').textContent =
    `${r(b.max.x - b.min.x)} long × ${r(b.max.y - b.min.y)} wide × ${r(b.max.z - b.min.z)} high, mm\n` +
    `${r(b.min.z - zRef())} above the floor`;

  pickedBox.classList.remove('hidden');
  selectionBox.box.copy(b);
  selectionBox.visible = true;
  selectedObject = object;
}

let selectedObject = null;

const r = (v) => Math.round(v);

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
  camera.near = 150;
  setFov(42);
  controls.target.copy(c);
  controls.update();
}

function setFov(v) {
  camera.fov = v;
  camera.updateProjectionMatrix();
}

function look(from, at, fov = 42) {
  // Close to somebody's eyes the near plane has to be close too. From outside a
  // farther one keeps thin boards from flickering through each other.
  camera.near = fov > 60 ? 15 : 150;
  camera.position.set(...from);
  controls.target.set(...at);
  setFov(fov);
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
  if (e.target.closest('button') && !e.target.closest('#tabs') && matchMedia('(max-width: 820px)').matches) {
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

document.getElementById('opt-hidevan').addEventListener('change', (e) => hideVan(e.target.checked));

// --- tabs -----------------------------------------------------------------
//
// Look at it, change it, build it. Change is the editor being switched on, and
// what a tab switched on goes off again when you leave it.
var tab = '';

function showTab(name) {
  if (tab === name) return;
  if (tab === 'build') {
    if (vanHidden) hideVan(false);
    setMeasuring(false);
    explodeT = 0;
    document.getElementById('opt-explode').value = 0;
    applyAll();
  }
  tab = name;
  for (const b of document.querySelectorAll('#tabs button')) {
    b.classList.toggle('active', b.dataset.tab === name);
    b.setAttribute('aria-selected', b.dataset.tab === name);
    document.getElementById('tab-' + b.dataset.tab).classList.toggle('hidden', b.dataset.tab !== name);
  }
}

for (const b of document.querySelectorAll('#tabs button')) {
  b.addEventListener('click', () => {
    const name = b.dataset.tab;
    if (name === tab) return;
    showTab(name);
    if (name === 'change') editor.enter(true);
    else if (editor.active()) editor.enter(false);
    if (name === 'look' && !world.state.scene) world.play('driving');
  });
}

// --- scenes and looks -------------------------------------------------------

const caption = document.getElementById('caption');
const app = {
  scene, camera, controls, renderer, technicalLights, grid, axes, stage,
  meshes: () => meshes, model: () => model, byName: meshFor,
  tab: () => tab, showTab, moveTo, playRoute, stopRoute, look, applyAll, hitsUnder, showModel, setView,
  caption: (text) => { caption.textContent = text; caption.classList.toggle('hidden', !text); },
  sceneChanged: (name) => {
    for (const b of document.querySelectorAll('#scene-buttons button')) b.classList.toggle('active', b.dataset.scene === name);
  },
  load, wanted, hidePicked: () => { pickedBox.classList.add('hidden'); selectionBox.visible = false; selectedObject = null; },
};
const world = createWorld(app);
app.world = world;
const editor = createEditor(app);

const sceneHost = document.getElementById('scene-buttons');
for (const [name, s] of Object.entries(world.SCENES)) {
  makeButton(sceneHost, s.label, () => editor.leave(() => {
    if (!world.state.real) { world.state.real = true; syncLook(); }
    world.play(name);
  })).dataset.scene = name;
}
for (const b of document.querySelectorAll('[data-sit]')) {
  b.addEventListener('click', () => editor.leave(() => {
    if (!world.state.real) { world.state.real = true; syncLook(); }
    // With the front chairs turned round, a child looks at the people in them.
    world.sit(b.dataset.sit === 'child' && world.state.scene === 'lounge' ? 'lounge' : b.dataset.sit);
  }));
}

function syncLook() {
  const { night, closed } = world.state;
  document.getElementById('opt-night').checked = night;
  document.getElementById('opt-closed').checked = closed;
  const helpers = !world.state.real || editor.active();
  grid.visible = axes.visible = helpers;
  world.apply();
}
app.syncLook = syncLook;
document.getElementById('opt-night').addEventListener('change', (e) => { world.state.night = e.target.checked; syncLook(); });
document.getElementById('opt-closed').addEventListener('change', (e) => { world.state.closed = e.target.checked; syncLook(); });

renderer.domElement.addEventListener('pointerdown', onPointerDown);
renderer.domElement.addEventListener('click', onClick);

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

showTab('look');
load();
