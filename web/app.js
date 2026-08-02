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
let floorZ = 0;
let measureFromFloor = true;

// --- loading --------------------------------------------------------------

async function load() {
  let res, data;
  try {
    res = await fetch('/api/model', { cache: 'no-store' });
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
  buildAnimations();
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

function applyAll() {
  for (const e of meshes) {
    const part = e.part;
    if (!part.motion && !part.follows) continue;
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

// Poses are named sets of part positions, driven by each motion's `travel`
// value in the spec. Travel is the state the van has to be able to return to;
// if it cannot be reached, the build is not reversible.
//
// The order matters and is physical, not cosmetic: loose panels come out before
// the seat comes up, and go back in after it goes down.
function applyPose(pose) {
  stopRoute();
  const movers = model.parts.filter((p) => p.motion && p.motion.travel != null);
  const loose = movers.filter((p) => p.motion.kind !== 'hinge');
  const hinges = movers.filter((p) => p.motion.kind === 'hinge');
  const first = pose === 'travel' ? loose : hinges;
  const second = pose === 'travel' ? hinges : loose;

  for (const p of first) tweenPart(p.name, pose === 'travel' ? p.motion.travel : 0, 800);
  setTimeout(() => {
    for (const p of second) tweenPart(p.name, pose === 'travel' ? p.motion.travel : 0, 800);
  }, 700);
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

  for (const r of routeList) {
    const b = makeButton(routes, `▶  ${r.label}`, () => playRoute(r), 'wide');
    b.dataset.route = r.name;
    b.title = r.note || '';
  }

  const slides = movers.filter((p) => p.motion.kind === 'slide' && p.motion.axis === 'x');
  if (slides.length > 1) {
    makeButton(motions, 'All drawers in / out', (b) => {
      const open = !b.classList.contains('active');
      b.classList.toggle('active', open);
      for (const p of slides) {
        tweenPart(p.name, open ? 1 : 0, 900);
        const btn = document.querySelector(`button[data-motion="${p.name}"]`);
        if (btn) btn.classList.toggle('active', open);
      }
    }, 'wide');
  }

  for (const p of movers) {
    // Seat rows are driven by Travel/Sleep, not by a button of their own —
    // they are the van, not the build.
    if (p.group === 'seating') continue;
    const b = makeButton(motions, p.motion.label || p.label, (btn) => {
      const open = !btn.classList.contains('active');
      btn.classList.toggle('active', open);
      // Whatever it says has to move first, moves first — and goes back last.
      // A hatch under a mattress is not one button's worth of work unless the
      // button knows that.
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
      const unit = p.motion.kind === 'hinge' ? '°' : ' mm';
      readout.innerHTML = `<b>${p.motion.label || p.label}</b>\n` +
        `${p.motion.kind} ${p.motion.axis.toUpperCase()} ${Math.round(p.motion.amount)}${unit}\n\n` +
        (p.motion.note || p.note || '');
    }, 'wide');
    b.dataset.motion = p.name;
  }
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

function sceneCentre() {
  const box = new THREE.Box3();
  for (const m of meshes) {
    if (m.object.visible) box.union(m.box);
  }
  if (box.isEmpty()) return new THREE.Vector3(2000, 0, 1000);
  return box.getCenter(new THREE.Vector3());
}

function setView(name) {
  const c = sceneCentre();
  const d = 7500;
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

for (const btn of document.querySelectorAll('[data-view]')) {
  btn.addEventListener('click', () => setView(btn.dataset.view));
}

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
