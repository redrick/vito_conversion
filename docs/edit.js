// Moving the furniture around.
//
// The editor holds a copy of the layout's modules, changes that copy, and asks
// the server what it thinks: the same checks, weight and prices as everything
// else, on a layout that is not saved anywhere yet. The layout it started from
// is only ever replaced by pressing Save, and the built-in ones never are.

import * as THREE from 'three';
import { ask as request, inBrowser } from './api.js';

const AX = ['x', 'y', 'z_from_floor'];
const GRID = 10;   // mm steps when nothing is near
const CATCH = 18;  // how close an edge has to be to grab

const $ = (id) => document.getElementById(id);
const clone = (v) => JSON.parse(JSON.stringify(v));
const nf = new Intl.NumberFormat('en-GB', { maximumFractionDigits: 0 });
const money = (v) => nf.format(v).replace(/,/g, ' ') + ' Kč';

const ply = { material: 'ply_poplar', colour: '#c8a165' };
const CATALOGUE = [
  ['Drawer, opens at the back', [700, 400, 250], { type: 'carcass', ...ply, thickness: 9, open: ['top'], handle: 'flush', payload_kg: 15, motion: { kind: 'slide', axis: 'x', amount: 700, label: 'New drawer' } }, 'drawer'],
  ['Open box', [500, 400, 300], { type: 'carcass', ...ply, thickness: 9, open: ['top'] }, 'box'],
  ['Cupboard, open to the right', [600, 370, 500], { type: 'carcass', ...ply, thickness: 9, open: ['right'], divisions: 1 }, 'cupboard'],
  ['Board or shelf', [600, 370, 12], { type: 'box', ...ply }, 'board'],
  ['Plastic box with lid', [390, 570, 280], { type: 'box', look: 'plastic_box', mass_kg: 1.8, price: 200, payload_kg: 12, colour: '#8fb7c9' }, 'plastic_box'],
  ['Soft bag', [430, 190, 450], { type: 'box', look: 'bag', mass_kg: 0.5, price: 250, payload_kg: 6, colour: '#c96f4a' }, 'bag'],
  ['Four packing cubes', [350, 180, 500], { type: 'box', look: 'packing_cubes', mass_kg: 0, payload_kg: 6, colour: '#d9a441' }, 'packing_cubes'],
  ['Water can, 10 litres', [320, 220, 280], { type: 'box', look: 'jerrycan', mass_kg: 0.45, payload_kg: 10, colour: '#c8ced6' }, 'water_can'],
  ['Food crate', [248, 260, 314], { type: 'box', look: 'food', mass_kg: 0.6, price: 100, payload_kg: 12, colour: '#7fae95' }, 'food_crate'],
  ['Pots and pans', [500, 310, 264], { type: 'box', look: 'pans', mass_kg: 0, payload_kg: 6, colour: '#8d949c' }, 'pans'],
  ['Mattress piece', [667, 700, 80], { type: 'box', look: 'mattress', mass_kg: 1, colour: '#b8b0c4' }, 'mattress'],
  ['Dog crate', [910, 610, 580], { type: 'box', look: 'dog_crate', mass_kg: 3, gear: true, colour: '#7d8894' }, 'dog_crate'],
];

export function createEditor(app) {
  let on = false;          // edit mode is showing
  let work = [];           // the modules being edited
  let saved = '[]';        // what they were when loaded or last saved
  let undo = [], redo = [];
  let selected = null;
  let clashes = new Set();
  let current = { name: '', label: 'Original design', built_in: true };
  let drag = null;
  let hideBed = false;

  // --- selection box and handles ---------------------------------------------
  const outline = new THREE.Box3Helper(new THREE.Box3(), 0x2f8cff);
  outline.visible = false;
  const handles = new THREE.Group();
  for (let a = 0; a < 3; a++) {
    for (const s of [0, 1]) {
      const m = new THREE.Mesh(new THREE.SphereGeometry(1, 16, 12),
        new THREE.MeshBasicMaterial({ color: [0xe5484d, 0x30a46c, 0x2f8cff][a], depthTest: false, transparent: true }));
      m.renderOrder = 10;
      m.userData = { a, s };
      handles.add(m);
    }
  }
  handles.visible = false;
  app.scene.add(outline, handles);

  const get = (n) => work.find((m) => m.name === n);
  const dirty = () => JSON.stringify(work) !== saved;
  const floorZ = () => app.model().floor_z;
  const nice = (n) => n.replace(/_/g, ' ');
  const draftKey = () => 'vito.draft.' + (current.name || 'original');

  // Everything that goes where this goes: what is fixed inside it and what it
  // carries.
  function family(name) {
    const out = new Set([name]);
    for (let grew = true; grew;) {
      grew = false;
      for (const m of work) {
        if (!out.has(m.name) && (out.has(m.parent) || out.has(m.moves_with))) { out.add(m.name); grew = true; }
      }
    }
    return out;
  }

  // --- talking to the server ---------------------------------------------------

  async function send(method, url, body) {
    const res = await request(url, { method, headers: { 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
    const data = await res.json();
    if (!res.ok) throw Object.assign(new Error(data.error || res.statusText), { status: res.status });
    return data;
  }

  const ask = (mods) => send('POST', '/api/preview', { label: current.label, modules: mods });

  function judge(data) {
    const names = new Set(data.modules.map((m) => m.name));
    clashes = new Set();
    for (const f of data.findings || []) {
      if (f.severity !== 'blocker') continue;
      for (const n of [f.module, f.against]) if (names.has(n)) clashes.add(n);
    }
    numbers(data);
    paint();
  }

  // While something is being dragged only the newest position is worth asking
  // about: one question in flight, one waiting.
  let asking = false, waiting = null;
  async function askLive(mods) {
    if (asking) { waiting = mods; return; }
    asking = true;
    try { const d = await ask(mods); if (drag) judge(d); } catch { /* the drop reports it */ }
    asking = false;
    if (waiting && drag) { const w = waiting; waiting = null; askLive(w); } else waiting = null;
  }

  // Answers can come back out of order; only the last question counts.
  let turn = 0;
  async function rebuild(previous) {
    const mine = ++turn;
    try {
      const data = await ask(work);
      if (mine !== turn) return;
      data.layout = current.name || 'edited';
      app.showModel(data);
      judge(data);
      say('');
    } catch (e) {
      if (mine !== turn) return;
      if (previous) work = JSON.parse(previous);
      say('That does not work: ' + e.message);
    }
    if (selected && !get(selected)) selected = null;
    keepDraft();
    show();
  }

  function change(fn) {
    const before = JSON.stringify(work);
    fn();
    if (JSON.stringify(work) === before) { show(); return; }
    undo.push(before);
    if (undo.length > 200) undo.shift();
    redo = [];
    rebuild(before);
  }

  function step(from, to) {
    if (!from.length) return;
    to.push(JSON.stringify(work));
    work = JSON.parse(from.pop());
    rebuild();
  }

  function keepDraft() {
    try {
      if (dirty()) localStorage.setItem(draftKey(), JSON.stringify(work));
      else localStorage.removeItem(draftKey());
    } catch { /* private window: no draft, everything else still works */ }
  }

  // --- the numbers -------------------------------------------------------------

  // What is wrong, in words. Of the warnings only the ones about people count
  // here: a front chair that cannot turn, or something where a child's legs go.
  // `vito check` still prints every one.
  function trouble(d) {
    const s = d.summary, out = [];
    if (clashes.size) out.push(`${clashes.size} part${clashes.size > 1 ? 's do' : ' does'} not fit.`);
    else if (s.blockers) out.push(`${s.blockers} problem${s.blockers > 1 ? 's' : ''}: ` + d.findings.filter((f) => f.severity === 'blocker').slice(0, 2).map((f) => `${nice(f.module || f.against)} ${f.message}`).join(' '));
    for (const f of d.findings || []) {
      if (f.severity === 'warning' && /turning round$|^child in the /.test(f.against)) out.push(`${nice(f.module)} ${f.message}`);
    }
    if (s.too_heavy) out.push(`${nice(s.worst_lift)} weighs ${s.worst_kg.toFixed(0)} kg, too heavy to lift alone.`);
    return out.map((x) => x[0].toUpperCase() + x.slice(1));
  }

  function numbers(d) {
    const s = d.summary, c = d.cost;
    const row = (k, v) => `<div><dd>${v}</dd><dt>${k}</dt></div>`;
    $('layout-numbers').innerHTML =
      row('build weighs', `${s.build_kg.toFixed(0)} kg`) +
      row('building materials', money(c.build)) +
      row('everything else', money(c.kit));
    const wrong = trouble(d);
    $('layout-status').textContent = wrong.join(' ') || 'Everything fits.';
    $('layout-status').classList.toggle('bad', wrong.length > 0);
    let list;
    const line = (cells, cls, url) => {
      const tr = document.createElement('tr');
      if (cls) tr.className = cls;
      for (const t of cells) { const td = document.createElement('td'); td.textContent = t; tr.append(td); }
      if (url) {
        const a = document.createElement('a');
        a.href = url; a.target = '_blank'; a.rel = 'noopener'; a.textContent = cells[0];
        tr.firstChild.replaceChildren(a);
      }
      list.append(tr);
    };
    for (const kit of [false, true]) {
      list = $(kit ? 'shop-later' : 'shop-build');
      list.textContent = '';
      for (const l of c.lines || []) {
        if (!!l.kit === kit && l.price > 0) line([nice(l.what), `${nf.format(l.qty)} ${l.unit}`, money(l.price) + (l.basis === 'seen' || l.basis === 'per item' ? '' : ' ~')], '', l.url);
      }
      line(['Together', '', money(kit ? c.kit : c.build)], 'head');
    }
    if ((c.unpriced || []).length) line(['No price yet: ' + c.unpriced.map(nice).join(', '), '', ''], 'none');
    $('shopping-note').textContent = `Both lists: ${money(c.total)}. ~ is a guess. Delivery is not included.`;
  }

  // --- colouring ---------------------------------------------------------------

  function glow(object, colour, strength) {
    const seen = new Set();
    object.traverse((o) => {
      for (const m of [o.material]) {
        if (!m || !m.emissive || seen.has(m)) continue;
        seen.add(m);
        m.userData.own ||= { c: m.emissive.getHex(), i: m.emissiveIntensity };
        m.emissive.setHex(colour ?? m.userData.own.c);
        m.emissiveIntensity = colour == null ? m.userData.own.i : strength;
      }
    });
  }

  function paint() {
    for (const e of app.meshes()) {
      if (e.part.group !== 'build') continue;
      const n = e.part.module;
      if (on && clashes.has(n)) glow(e.object, 0xe02020, 0.75);
      else if (on && n && n === selected) glow(e.object, 0x2f6fff, 0.28);
      else glow(e.object, null);
      if (on && n) e.object.visible = e.part.visible && !(hideBed && /^(bed_|mattress)/.test(n));
    }
    place();
  }

  function place() {
    const m = on && selected ? get(selected) : null;
    outline.visible = handles.visible = !!m;
    if (!m) return;
    const d = drag ? drag.delta : [0, 0, 0];
    const b = drag && drag.box ? drag.box : AX.map((k, i) => [m[k][0] + d[i], m[k][1] + d[i]]);
    const z = floorZ();
    outline.box.set(new THREE.Vector3(b[0][0], b[1][0], b[2][0] + z), new THREE.Vector3(b[0][1], b[1][1], b[2][1] + z));
    const c = outline.box.getCenter(new THREE.Vector3());
    const size = app.camera.position.distanceTo(c) * 0.0075;
    for (const h of handles.children) {
      h.position.copy(c);
      const { a, s } = h.userData;
      h.position.setComponent(a, s ? outline.box.max.getComponent(a) : outline.box.min.getComponent(a));
      h.scale.setScalar(size);
    }
  }
  app.controls.addEventListener('change', () => { if (on && selected) place(); });

  // --- snapping ------------------------------------------------------------------

  // Edges of the things right beside this one, and of the van.
  function edges(axis, box, skip) {
    const p = app.model().profile.x;
    const out = [[2420, p[p.length - 1]], [0], [0]][axis].slice();
    for (const m of work) {
      if (skip.has(m.name)) continue;
      const near = AX.every((k, i) => i === axis || (m[k][0] < box[i][1] + 60 && m[k][1] > box[i][0] - 60));
      if (near) out.push(m[AX[axis]][0], m[AX[axis]][1]);
    }
    return out;
  }

  function snapEdge(v, list) {
    let best = null;
    for (const e of list) if (Math.abs(e - v) <= CATCH && (best === null || Math.abs(e - v) < Math.abs(best - v))) best = e;
    return best;
  }

  function snapMove(m, delta, skip) {
    const box = AX.map((k, i) => [m[k][0] + delta[i], m[k][1] + delta[i]]);
    return delta.map((d, i) => {
      if (!d) return 0;
      const list = edges(i, box, skip);
      const [lo, hi] = box[i];
      const a = snapEdge(lo, list), b = snapEdge(hi, list);
      const da = a === null ? Infinity : a - lo, db = b === null ? Infinity : b - hi;
      if (Number.isFinite(da) || Number.isFinite(db)) return d + (Math.abs(da) <= Math.abs(db) ? da : db);
      return Math.round(lo / GRID) * GRID - m[AX[i]][0];
    });
  }

  // --- pointer ---------------------------------------------------------------------

  const canvas = app.renderer.domElement;
  const ray = new THREE.Raycaster();
  const aim = (ev) => {
    const r = canvas.getBoundingClientRect();
    ray.setFromCamera(new THREE.Vector2(((ev.clientX - r.left) / r.width) * 2 - 1, -((ev.clientY - r.top) / r.height) * 2 + 1), app.camera);
    return ray.ray;
  };
  const moduleHits = (ev) => app.hitsUnder(ev).map((h) => ({ name: h.object.userData.part.module, point: h.point })).filter((h) => h.name && get(h.name));

  // How far along an axis through 'from' the pointer is.
  function alongAxis(r, from, axis) {
    const u = new THREE.Vector3().setComponent(axis, 1);
    const w = from.clone().sub(r.origin);
    const b = u.dot(r.direction), d = u.dot(w), e = r.direction.dot(w);
    const den = 1 - b * b;
    return Math.abs(den) < 1e-4 ? null : (b * e - d) / den;
  }

  let press = null;

  canvas.addEventListener('pointerdown', (ev) => {
    if (!on || ev.button !== 0) return;
    press = [ev.clientX, ev.clientY];
    if (!selected) return;
    const m = get(selected);
    aim(ev);
    // Two dots can lie on top of each other on screen: take the one aimed at.
    const off = (x) => ray.ray.distanceToPoint(x.object.position) / x.distance;
    const h = ray.intersectObjects(handles.children, false).sort((a, b) => off(a) - off(b))[0];
    const grabbed = h ? null : moduleHits(ev).find((x) => x.name === selected);
    if (!h && !grabbed) return;
    // Before the orbit control hears about it, or the camera turns as well.
    ev.stopImmediatePropagation();
    canvas.setPointerCapture(ev.pointerId);
    const set = family(selected);
    drag = h
      ? { size: true, axis: h.object.userData.a, side: h.object.userData.s, from: h.object.position.clone(), m, set, delta: [0, 0, 0] }
      : { from: grabbed.point.clone(), m, set, delta: [0, 0, 0], moved: false };
  }, true);

  canvas.addEventListener('pointermove', (ev) => {
    if (!drag) return;
    ev.stopImmediatePropagation();
    if (press && Math.hypot(ev.clientX - press[0], ev.clientY - press[1]) < 4 && !drag.moved) return;
    drag.moved = true;
    const r = aim(ev), { m, set } = drag;

    if (drag.size) {
      const k = AX[drag.axis];
      const d = alongAxis(r, drag.from, drag.axis);
      if (d === null) return;
      const box = AX.map((q) => m[q].slice());
      let v = m[k][drag.side] + d;
      v = snapEdge(v, edges(drag.axis, box, set)) ?? Math.round(v / GRID) * GRID;
      box[drag.axis][drag.side] = drag.side ? Math.max(v, m[k][0] + 5) : Math.min(v, m[k][1] - 5);
      drag.box = box;
      const mods = clone(work);
      AX.forEach((q, i) => { mods.find((x) => x.name === selected)[q] = box[i]; });
      place();
      fields(box);
      askLive(mods);
      return;
    }

    const up = ev.shiftKey;
    const n = up ? new THREE.Vector3().subVectors(app.camera.position, drag.from).setZ(0).normalize() : new THREE.Vector3(0, 0, 1);
    const at = r.intersectPlane(new THREE.Plane().setFromNormalAndCoplanarPoint(n, drag.from), new THREE.Vector3());
    if (!at) return;
    at.sub(drag.from);
    drag.delta = snapMove(m, up ? [0, 0, at.z] : [at.x, at.y, 0], set);
    const nudge = new THREE.Vector3(...drag.delta);
    for (const e of app.meshes()) if (set.has(e.part.module)) e.nudge = nudge;
    app.applyAll();
    place();
    fields(AX.map((k, i) => m[k].map((v) => v + drag.delta[i])));
    askLive(shifted(set, drag.delta));
  }, true);

  const shifted = (set, d) => work.map((m) => {
    if (!set.has(m.name)) return m;
    const c = clone(m);
    AX.forEach((k, i) => { c[k] = m[k].map((v) => Math.round((v + d[i]) * 10) / 10); });
    return c;
  });

  canvas.addEventListener('pointerup', (ev) => {
    if (!drag) return;
    const d = drag;
    drag = null;
    canvas.releasePointerCapture(ev.pointerId);
    ev.stopImmediatePropagation();
    for (const e of app.meshes()) e.nudge = null;
    if (!d.moved) return;
    if (d.size) { if (d.box) change(() => AX.forEach((k, i) => { get(selected)[k] = d.box[i]; })); return; }
    change(() => { work = shifted(d.set, d.delta); });
  }, true);

  canvas.addEventListener('click', (ev) => {
    if (!on || !press || Math.hypot(ev.clientX - press[0], ev.clientY - press[1]) > 4) return;
    aim(ev);
    if (handles.visible && ray.intersectObjects(handles.children, false).length) return;
    const h = moduleHits(ev)[0];
    select(h ? h.name : null);
  });

  window.addEventListener('keydown', (ev) => {
    if (!on || /INPUT|SELECT|TEXTAREA/.test(ev.target.tagName)) return;
    const cmd = ev.ctrlKey || ev.metaKey, k = ev.key.toLowerCase();
    if (cmd && k === 'z') { ev.preventDefault(); ev.shiftKey ? step(redo, undo) : step(undo, redo); return; }
    if (cmd && k === 'y') { ev.preventDefault(); step(redo, undo); return; }
    if (!selected || cmd) return;
    const d = ev.shiftKey ? 1 : 10;
    const by = { arrowleft: [-d, 0, 0], arrowright: [d, 0, 0], arrowup: [0, d, 0], arrowdown: [0, -d, 0], pageup: [0, 0, d], pagedown: [0, 0, -d] }[k];
    if (by) { ev.preventDefault(); shift(by); }
    else if (k === 'delete' || k === 'backspace') { ev.preventDefault(); remove(); }
    else if (k === 'd') duplicate();
    else if (k === 'escape') select(null);
  });

  // --- doing things to a part --------------------------------------------------------

  const shift = (d) => change(() => { work = shifted(family(selected), d); });

  function unique(base) {
    base = base.replace(/_\d+$/, '');
    let n = base;
    for (let i = 2; get(n); i++) n = `${base}_${i}`;
    return n;
  }

  function duplicate() {
    if (!selected) return;
    const set = family(selected), names = new Map(), copies = [];
    for (const m of work.filter((x) => set.has(x.name))) {
      const c = clone(m);
      let n = unique(m.name);
      while ([...names.values()].includes(n)) n = n.replace(/(_(\d+))?$/, (_, __, d) => '_' + ((+d || 1) + 1));
      names.set(m.name, n);
      c.name = n;
      delete c.assembly;
      copies.push(c);
    }
    for (const c of copies) {
      for (const k of ['parent', 'moves_with']) if (names.has(c[k])) c[k] = names.get(c[k]);
      if (c.motion && c.motion.requires) for (const r of c.motion.requires) if (names.has(r.part)) r.part = names.get(r.part);
      c.x = c.x.map((v) => v + 60);
      c.y = c.y.map((v) => v + 60);
    }
    const next = names.get(selected);
    selected = next;
    change(() => { work.push(...copies); });
  }

  function remove() {
    if (!selected) return;
    const set = family(selected);
    const text = set.size > 1 ? `Deleted ${nice(selected)} and the ${set.size - 1} parts on it.` : `Deleted ${nice(selected)}.`;
    change(() => {
      work = work.filter((m) => !set.has(m.name));
      for (const m of work) {
        if (m.motion && m.motion.requires) m.motion.requires = m.motion.requires.filter((r) => !set.has(r.part));
      }
      selected = null;
    });
    toast(text + ' Undo brings it back.');
  }

  // First free place on the van floor, or behind the van if there is none.
  function freeSpot([l, w, h]) {
    const x1 = app.model().profile.x.at(-1);
    for (const z of [25, 45, 0]) {
      for (let x = 2420; x + l <= x1; x += 30) {
        for (let y = -610; y + w <= 610; y += 30) {
          const hit = work.some((m) => m.x[0] < x + l && m.x[1] > x && m.y[0] < y + w && m.y[1] > y && m.z_from_floor[0] < z + h && m.z_from_floor[1] > z);
          if (!hit) return [x, y, z];
        }
      }
    }
    return null;
  }

  function add(i) {
    const [, size, fieldsOf, base] = CATALOGUE[i];
    const spot = freeSpot(size);
    const at = spot || [4500, -Math.round(size[1] / 2), 0];
    const m = { name: unique(base), ...clone(fieldsOf) };
    AX.forEach((k, a) => { m[k] = [at[a], at[a] + size[a]]; });
    if (m.motion) m.motion.label = nice(m.name);
    selected = m.name;
    change(() => { work.push(m); });
    toast(spot ? 'Added. Drag it where you want it.' : 'No free room inside, so it is standing behind the van. Drag it in.');
  }

  // --- panels --------------------------------------------------------------------------

  let toastTimer = 0;
  function toast(text) {
    const t = $('toast');
    t.textContent = text;
    t.classList.remove('hidden');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.classList.add('hidden'), 4500);
  }
  function say(text) { $('edit-error').textContent = text; $('edit-error').classList.toggle('hidden', !text); }

  function select(name) { selected = name; say(''); show(); }

  const FIELDS = [
    ['x', 0, 'Front edge'], ['y', 0, 'Left edge'], ['z_from_floor', 0, 'Above floor'],
    ['x', 1, 'Length'], ['y', 1, 'Width'], ['z_from_floor', 1, 'Height'],
  ];

  function fields(box) {
    FIELDS.forEach(([k, size], i) => {
      const r = box[AX.indexOf(k)];
      const el = $('edit-f' + i);
      if (document.activeElement !== el) el.value = Math.round((size ? r[1] - r[0] : r[0]) * 10) / 10;
    });
  }

  const EXTRA = [
    ['payload_kg', 'Holds, kg', (m) => m.payload_kg, (m, v) => { m.payload_kg = v; }],
    ['mass_kg', 'Weighs, kg', (m) => m.mass_kg, (m, v) => { m.mass_kg = v; }, (m) => m.mass_kg != null],
    ['price', 'Price, Kč', (m) => m.price, (m, v) => { m.price = v; }, (m) => m.mass_kg != null || m.price != null],
    ['thickness', 'Board, mm', (m) => m.thickness, (m, v) => { m.thickness = v; }, (m) => m.type === 'carcass'],
    ['slide', 'Slides, mm', (m) => m.motion.amount, (m, v) => { m.motion.amount = v; }, (m) => m.motion && m.motion.kind === 'slide'],
  ];

  function show() {
    document.body.classList.toggle('editing', on);
    $('tab-btn-change').textContent = dirty() ? 'Change •' : 'Change';
    $('btn-undo').disabled = !undo.length;
    $('btn-redo').disabled = !redo.length;
    $('save-state').textContent = dirty() ? 'Not saved yet.' : current.built_in ? 'Nothing changed.' : inBrowser ? 'Saved in this browser only.' : 'Saved.';
    const m = on && selected ? get(selected) : null;
    $('edit-part').classList.toggle('hidden', !m);
    if (m) {
      $('edit-name').textContent = nice(m.name) + (clashes.has(m.name) ? ' (does not fit)' : '');
      $('edit-name').classList.toggle('bad', clashes.has(m.name));
      const riders = family(m.name).size - 1;
      const why = (app.model().findings || []).filter((f) => f.severity === 'blocker' && (f.module === m.name || f.against === m.name));
      $('edit-why').textContent = why.length
        ? why.slice(0, 2).map((f) => (f.module === m.name ? '' : nice(f.module) + ' ') + f.message.replace(/_/g, ' ')).join(' ')
        : riders ? `${riders} other part${riders > 1 ? 's' : ''} move${riders > 1 ? '' : 's'} with it.` : '';
      fields(AX.map((k) => m[k]));
      for (const [k, , read, , when] of EXTRA) {
        const show = !when || when(m);
        $('edit-row-' + k).classList.toggle('hidden', !show);
        if (show && document.activeElement !== $('edit-' + k)) $('edit-' + k).value = read(m) ?? '';
      }
    }
    paint();
  }

  function buildPanel() {
    const host = $('edit-fields');
    const field = (id, label, onChange) => {
      const l = document.createElement('label');
      l.id = 'edit-row-' + id;
      const s = document.createElement('span');
      s.textContent = label;
      const i = document.createElement('input');
      i.type = 'number';
      i.step = 'any';
      i.id = 'edit-' + id;
      i.addEventListener('change', () => { if (i.value !== '' && Number.isFinite(+i.value)) onChange(+i.value); i.blur(); });
      l.append(s, i);
      host.append(l);
    };
    FIELDS.forEach(([k, size, label], n) => field('f' + n, label, (v) => {
      const m = get(selected);
      if (size) { if (v > 0) change(() => { m[k] = [m[k][0], m[k][0] + v]; }); return; }
      const d = [0, 0, 0];
      d[AX.indexOf(k)] = v - m[k][0];
      shift(d);
    }));
    for (const [k, label, , write] of EXTRA) field(k, label, (v) => { if (v >= 0) change(() => write(get(selected), v)); });

    const pick = $('edit-add');
    CATALOGUE.forEach(([label], i) => pick.append(new Option(label, i)));
    pick.addEventListener('change', () => { if (pick.value !== '') add(+pick.value); pick.value = ''; pick.blur(); });
  }
  buildPanel();

  function enter(yes) {
    on = yes;
    if (on) app.showTab('change');
    else if (app.tab() === 'change') app.showTab('look');
    if (on) {
      app.stopRoute();
      app.world.empty();
      app.hidePicked();
      app.moveTo(new Map(app.model().parts.filter((p) => p.motion).map((p) => [p.name, 0])), { instant: true });
      app.look([4900, -4300, 3900], [2900, 0, 850]);
    } else {
      selected = null;
      drag = null;
      for (const e of app.meshes()) if (e.part.group === 'build' && e.part.module) e.object.visible = e.part.visible;
    }
    app.syncLook();
    show();
  }

  $('btn-undo').addEventListener('click', () => step(undo, redo));
  $('btn-redo').addEventListener('click', () => step(redo, undo));
  $('btn-copy').addEventListener('click', duplicate);
  $('btn-delete').addEventListener('click', remove);
  $('opt-hidebed').addEventListener('change', (e) => { hideBed = e.target.checked; paint(); });

  // --- layouts ----------------------------------------------------------------------------

  let replacing = '';
  async function save() {
    const label = $('save-name').value.trim();
    if (!label) { say('Give it a name first.'); $('save-name').focus(); return; }
    const mine = !current.built_in && label === current.label;
    try {
      const { name } = await send('POST', '/api/layouts', { label, note: current.built_in ? `Started from ${current.label}.` : current.note, modules: work, overwrite: mine || replacing === label });
      try { localStorage.removeItem(draftKey()); } catch { /* nothing kept */ }
      saved = JSON.stringify(work);
      go(name, true);
      toast(`Saved as "${label}".`);
    } catch (e) {
      if (e.status === 409) {
        replacing = label;
        $('btn-save').textContent = 'Replace it';
        say(`You already have a layout called "${label}". Press again to replace it.`);
      } else say(e.message);
    }
  }
  $('btn-save').addEventListener('click', save);
  $('save-name').addEventListener('keydown', (e) => { if (e.key === 'Enter') save(); });
  $('save-name').addEventListener('input', () => { replacing = ''; $('btn-save').textContent = 'Save'; say(''); });

  function go(name, stay = false) {
    const q = new URLSearchParams(location.search);
    q.set('layout', name || 'original');
    q.delete('variant');
    history.replaceState(null, '', '?' + q);
    keepOpen = stay && on;
    app.load();
  }
  let keepOpen = false;

  $('layout-pick').addEventListener('change', (e) => go(e.target.value, true));
  $('btn-forget').addEventListener('click', async () => {
    const b = $('btn-forget');
    if (!b.dataset.sure) { b.dataset.sure = '1'; b.textContent = 'Really delete it?'; setTimeout(() => { delete b.dataset.sure; b.textContent = 'Delete this layout'; }, 4000); return; }
    try { await send('DELETE', '/api/layouts/' + current.name); if (on) enter(false); go(''); toast(inBrowser ? 'Deleted.' : 'Deleted. The file is still in the VitoPlanner folder, ending in .deleted.'); } catch (e) { toast(e.message); }
  });

  $('btn-draft').addEventListener('click', () => {
    const d = localStorage.getItem(draftKey());
    $('btn-draft').classList.add('hidden');
    if (!d) return;
    if (!on) enter(true);
    change(() => { work = JSON.parse(d); });
  });

  // --- comparing ------------------------------------------------------------------------------

  async function compare() {
    const box = $('compare'), table = $('compare-table');
    box.classList.remove('hidden');
    table.textContent = '';
    const head = table.insertRow();
    for (const t of ['', 'Build weighs', 'Building materials', 'Everything else', 'Heaviest lift', 'Dog gets out', 'Problems']) {
      const th = document.createElement('th');
      th.textContent = t;
      head.append(th);
    }
    const all = [{ name: '', label: 'Original design' }, ...app.model().layouts];
    const got = await Promise.all(all.map((l) => request('/api/model?layout=' + encodeURIComponent(l.name)).then((r) => r.json()).catch((e) => ({ error: String(e) }))));
    const rows = all.map((l, i) => [l, got[i]]);
    if (dirty()) rows.push([{ label: 'What you are changing now', now: true }, app.model()]);
    const best = (f) => Math.min(...rows.filter(([, d]) => !d.error).map(([, d]) => f(d)));
    const kg = best((d) => d.summary.build_kg), kc = best((d) => d.cost.build);
    for (const [l, d] of rows) {
      const tr = table.insertRow();
      const cell = (t, cls) => { const c = tr.insertCell(); c.textContent = t; if (cls) c.className = cls; return c; };
      if (l.now) cell(l.label);
      else {
        const b = document.createElement('button');
        b.textContent = l.label;
        b.addEventListener('click', () => { box.classList.add('hidden'); if (on) enter(false); go(l.name); });
        cell('').append(b);
      }
      if (d.error) { cell(d.error).colSpan = 6; continue; }
      const labels = (d.routes || []).map((r) => r.label);
      const stuck = !labels.length || (d.findings || []).some((f) => f.severity === 'blocker' && (labels.includes(f.module) || /right seat tipping/.test(f.against)));
      cell(d.summary.build_kg.toFixed(0) + ' kg', d.summary.build_kg === kg ? 'best' : '');
      const missing = (d.cost.unpriced || []).length;
      cell(money(d.cost.build), d.cost.build === kc ? 'best' : '');
      cell(money(d.cost.kit) + (missing ? ` + ${missing} without a price` : ''));
      cell(d.summary.worst_kg.toFixed(1) + ' kg' + (d.summary.too_heavy ? ', too heavy' : ''), d.summary.too_heavy ? 'bad' : '');
      cell(!labels.length ? 'no crate' : stuck ? 'no' : 'yes', stuck ? 'bad' : '');
      cell(d.summary.blockers || 'none', d.summary.blockers ? 'bad' : '');
    }
  }
  $('btn-compare').addEventListener('click', compare);
  $('btn-compare-close').addEventListener('click', () => $('compare').classList.add('hidden'));

  // A fresh model from the server: a new starting point.
  function loaded() {
    const model = app.model();
    current = (model.layouts || []).find((l) => l.name === model.layout) || { name: '', label: 'Original design', built_in: true };
    work = clone(model.modules);
    saved = JSON.stringify(work);
    undo = [];
    redo = [];
    replacing = '';
    selected = null;
    $('btn-save').textContent = 'Save';
    $('save-name').value = current.built_in ? '' : current.label;
    $('save-name').placeholder = 'Name, e.g. Our van';
    const pick = $('layout-pick');
    pick.textContent = '';
    const groupOf = (label, items) => {
      if (!items.length) return;
      const g = document.createElement('optgroup');
      g.label = label;
      for (const l of items) g.append(new Option(l.label, l.name));
      pick.append(g);
    };
    const all = model.layouts || [];
    groupOf('Ready-made', [...all.filter((l) => l.built_in), { name: '', label: 'Original design' }]);
    groupOf('Yours', all.filter((l) => !l.built_in));
    pick.value = current.name;
    $('btn-forget').classList.toggle('hidden', !!current.built_in);
    let draft = null;
    try { draft = localStorage.getItem(draftKey()); } catch { /* none */ }
    $('btn-draft').classList.toggle('hidden', !draft || draft === saved);
    judge(model);
    if (on && !keepOpen) enter(false);
    keepOpen = false;
    show();
  }

  return {
    active: () => on,
    enter,
    loaded,
    paint,
    // Leaving edit mode keeps the changes on screen, so a scene shows the van as
    // it is being changed. Reloading goes back to what is saved.
    leave(then) { if (on) enter(false); then(); },
    // For automated checks.
    debug: { select, add, shift, change, work: () => work, clashes: () => [...clashes], undo: () => step(undo, redo) },
  };
}
