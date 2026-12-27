// What things look like.
//
// The model is boxes, because boxes are what gets measured and checked. This
// file dresses them: a cooler looks like a cooler and a seat like a seat. None
// of it changes where anything is. Every dressing hangs off the plain part it
// belongs to, so it moves, hides and gets picked together with it.

import * as THREE from 'three';

const DEG = Math.PI / 180;

// --- textures, drawn here so there are no image files to ship -------------

const cache = new Map();

function canvas(kind, draw, repeat = 1) {
  if (cache.has(kind)) return cache.get(kind);
  const c = document.createElement('canvas');
  c.width = c.height = 256;
  const g = c.getContext('2d');
  // A fixed seed: the same plank should not change its grain at every reload.
  let s = 7;
  const rnd = () => (s = (s * 16807) % 2147483647) / 2147483647;
  g.fillStyle = '#fff';
  g.fillRect(0, 0, 256, 256);
  draw(g, rnd);
  const t = new THREE.CanvasTexture(c);
  t.wrapS = t.wrapT = THREE.RepeatWrapping;
  t.repeat.set(repeat, repeat);
  t.colorSpace = THREE.SRGBColorSpace;
  t.anisotropy = 4;
  cache.set(kind, t);
  return t;
}

export const wood = () => canvas('wood', (g, rnd) => {
  for (let i = 0; i < 90; i++) {
    const y = rnd() * 256;
    g.strokeStyle = `rgba(110,64,20,${0.05 + rnd() * 0.14})`;
    g.lineWidth = 0.6 + rnd() * 2.2;
    g.beginPath();
    g.moveTo(0, y);
    g.bezierCurveTo(80, y + (rnd() - 0.5) * 12, 170, y + (rnd() - 0.5) * 12, 256, y);
    g.stroke();
  }
});

export const fabric = () => canvas('fabric', (g, rnd) => {
  for (let i = 0; i < 256; i += 4) {
    g.fillStyle = `rgba(0,0,0,${0.03 + rnd() * 0.07})`;
    g.fillRect(i, 0, 2, 256);
    g.fillStyle = `rgba(0,0,0,${0.03 + rnd() * 0.07})`;
    g.fillRect(0, i, 256, 2);
  }
});

const grass = () => canvas('grass', (g, rnd) => {
  for (let i = 0; i < 2600; i++) {
    g.fillStyle = rnd() > 0.5 ? `rgba(20,60,10,${rnd() * 0.25})` : `rgba(240,255,170,${rnd() * 0.2})`;
    g.fillRect(rnd() * 256, rnd() * 256, 1 + rnd() * 2, 2 + rnd() * 5);
  }
}, 60);

// --- building blocks ------------------------------------------------------

const mat = (color, o = {}) => new THREE.MeshStandardMaterial({ color, roughness: 0.75, metalness: 0, ...o });
const cloth = (color) => mat(color, { roughness: 0.95, map: fabric() });
const metal = (color = 0xb9c1c9) => mat(color, { metalness: 0.75, roughness: 0.35 });

function mesh(geo, material) {
  const m = new THREE.Mesh(geo, material);
  m.castShadow = m.receiveShadow = true;
  return m;
}

// A box with soft edges, given by its two corners.
export function soft(lo, hi, r, material) {
  const size = [0, 1, 2].map((i) => hi[i] - lo[i]);
  r = Math.min(r, ...size.map((s) => s / 2.01));
  const geo = new THREE.BoxGeometry(1, 1, 1, 7, 7, 7);
  const p = geo.attributes.position;
  const n = geo.attributes.normal;
  const uv = geo.attributes.uv;
  // Cuts crowded into the corners, where the curve is.
  const at = (u, s) => {
    const k = Math.round((u + 0.5) * 7);
    const h = s / 2;
    return [-h, -h + r * 0.29, -h + r * 0.62, -h + r, h - r, h - r * 0.62, h - r * 0.29, h][k];
  };
  const v = new THREE.Vector3();
  const c = new THREE.Vector3();
  for (let i = 0; i < p.count; i++) {
    v.set(at(p.getX(i), size[0]), at(p.getY(i), size[1]), at(p.getZ(i), size[2]));
    c.set(...[0, 1, 2].map((k) => {
      const h = size[k] / 2 - r;
      return Math.max(-h, Math.min(h, v.getComponent(k)));
    }));
    const d = v.clone().sub(c).normalize();
    const face = Math.abs(n.getX(i)) > 0.5 ? 0 : Math.abs(n.getY(i)) > 0.5 ? 1 : 2;
    uv.setXY(i, (face === 0 ? v.y : v.x) / 300, (face === 2 ? v.y : v.z) / 300);
    v.copy(c).addScaledVector(d, r);
    p.setXYZ(i, v.x, v.y, v.z);
    n.setXYZ(i, d.x, d.y, d.z);
  }
  const m = mesh(geo, material);
  m.position.set((lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2);
  return m;
}

const UP = new THREE.Vector3(0, 1, 0);

function limb(a, b, r, material) {
  const A = new THREE.Vector3(...a);
  const d = new THREE.Vector3(...b).sub(A);
  const m = mesh(new THREE.CapsuleGeometry(r, Math.max(1, d.length()), 6, 12), material);
  m.position.copy(A).addScaledVector(d, 0.5);
  m.quaternion.setFromUnitVectors(UP, d.normalize());
  return m;
}

function ball(at, r, material, squash = [1, 1, 1]) {
  const m = mesh(new THREE.SphereGeometry(r, 18, 14), material);
  m.position.set(...at);
  m.scale.set(...squash);
  return m;
}

function can(at, r, h, material, r2 = r) {
  const m = mesh(new THREE.CylinderGeometry(r2, r, h, 28), material);
  m.rotation.x = Math.PI / 2;
  m.position.set(at[0], at[1], at[2] + h / 2);
  return m;
}

const group = (...kids) => { const g = new THREE.Group(); g.add(...kids); return g; };

// --- people and the dog ---------------------------------------------------
//
// All of them face forward (-X) and are built to a real standing height, so a
// child next to a drawer is the size a child would be.

export const FAMILY = {
  adult1: { h: 1800, shirt: 0x3f6f9f, legs: 0x3a4252, hair: 0x4a3324, skin: 0xe3b48f },
  adult2: { h: 1680, shirt: 0xc2583f, legs: 0x4c5a45, hair: 0x7a4a22, skin: 0xe9bd9c, long: true },
  child1: { h: 1360, shirt: 0xe0b03a, legs: 0x41608a, hair: 0x5f4128, skin: 0xecc3a3 },
  child2: { h: 1160, shirt: 0x5aa37a, legs: 0x7d5a8c, hair: 0xb98a4a, skin: 0xecc3a3, long: true },
};

function head(at, h, who) {
  const g = new THREE.Group();
  const r = h * 0.04 + 45;
  const skin = mat(who.skin, { roughness: 0.65 });
  const dark = mat(0x23201e);
  g.add(ball([0, 0, 0], r, skin, [0.95, 0.88, 1.12]));
  const hair = mesh(new THREE.SphereGeometry(r * 1.09, 18, 12, 0, Math.PI * 2, 0, Math.PI * 0.52), mat(who.hair, { roughness: 1 }));
  hair.rotation.set(Math.PI / 2, 0, 0);
  hair.rotation.order = 'YXZ';
  hair.rotation.y = 0.5;
  hair.position.set(r * 0.08, 0, r * 0.12);
  g.add(hair);
  if (who.long) g.add(ball([r * 0.55, 0, -r * 0.35], r * 0.72, hair.material, [0.6, 1.1, 1.4]));
  for (const y of [-0.34, 0.34]) g.add(ball([-r * 0.86, y * r, r * 0.12], r * 0.11, dark));
  const corner = [-1, -0.5, 0, 0.5, 1].map((t) => new THREE.Vector3(-r * (0.86 - 0.1 * t * t), t * r * 0.33, -r * (0.45 - 0.16 * t * t)));
  g.add(mesh(new THREE.TubeGeometry(new THREE.CatmullRomCurve3(corner), 12, r * 0.045, 6), mat(0x9a4a40)));
  g.position.set(...at);
  return g;
}

export function person(who, pose, o = {}) {
  const { h } = who;
  const g = new THREE.Group();
  const shirt = cloth(who.shirt);
  const legs = cloth(who.legs);
  const skin = mat(who.skin, { roughness: 0.65 });
  const shoe = mat(0x2d3036);
  const thick = h * 0.035 + 12;

  if (pose === 'sit') {
    const lean = (o.lean ?? 14) * DEG;
    const hip = [-h * 0.06, 0, h * 0.045];
    const t = h * 0.255;
    const sh = [hip[0] + Math.sin(lean) * t, 0, hip[2] + Math.cos(lean) * t];
    const drop = o.drop ?? 420;
    const kneeX = hip[0] - h * 0.25;
    const kneeZ = Math.max(h * 0.05, h * 0.26 - drop);
    g.add(limb([hip[0], 0, hip[2] + h * 0.02], [sh[0], 0, sh[2] - h * 0.02], h * 0.075, shirt));
    g.add(head([sh[0] - h * 0.015, 0, sh[2] + h * 0.118], h, who));
    g.add(limb([sh[0], 0, sh[2]], [sh[0], 0, sh[2] + h * 0.06], h * 0.026, skin));
    for (const s of [-1, 1]) {
      g.add(limb([hip[0], s * h * 0.045, hip[2]], [kneeX, s * h * 0.06, kneeZ], thick, legs));
      g.add(limb([kneeX, s * h * 0.06, kneeZ], [kneeX - h * 0.03, s * h * 0.06, kneeZ - h * 0.21], thick * 0.8, legs));
      g.add(limb([kneeX - h * 0.03, s * h * 0.06, kneeZ - h * 0.235], [kneeX - h * 0.1, s * h * 0.06, kneeZ - h * 0.24], thick * 0.7, shoe));
      const shoulder = [sh[0], s * h * 0.1, sh[2] - h * 0.02];
      const hand = o.wheel ? [hip[0] - h * 0.27, s * h * 0.08, sh[2] - h * 0.09] : [kneeX + h * 0.09, s * h * 0.07, hip[2] + h * 0.055];
      const elbow = [(shoulder[0] + hand[0]) / 2 + h * 0.03, s * h * 0.125, (shoulder[2] + hand[2]) / 2 - h * 0.05];
      g.add(limb(shoulder, elbow, thick * 0.62, shirt), limb(elbow, hand, thick * 0.5, skin));
    }
    return g;
  }

  // Standing, and lying down is the same body tipped onto its back.
  g.add(limb([0, 0, h * 0.53], [0, 0, h * 0.77], h * 0.072, shirt));
  g.add(limb([0, 0, h * 0.8], [0, 0, h * 0.87], h * 0.026, skin));
  g.add(head([-h * 0.01, 0, h * 0.93], h, who));
  for (const s of [-1, 1]) {
    g.add(limb([0, s * h * 0.045, h * 0.49], [0, s * h * 0.05, h * 0.07], thick * 0.9, legs));
    g.add(limb([h * 0.01, s * h * 0.05, h * 0.02], [-h * 0.08, s * h * 0.055, h * 0.018], thick * 0.62, shoe));
    const shoulder = [0, s * h * 0.1, h * 0.79];
    const reach = pose === 'cook' || (pose === 'wave' && s > 0);
    const elbow = reach ? [-h * 0.07, s * h * 0.125, h * 0.65] : [0, s * h * 0.125, h * 0.64];
    const hand = pose === 'cook' ? [-h * 0.24, s * h * 0.08, h * 0.655]
      : reach ? [-h * 0.1, s * h * 0.19, h * 0.88] : [-h * 0.03, s * h * 0.12, h * 0.49];
    g.add(limb(shoulder, elbow, thick * 0.62, shirt), limb(elbow, hand, thick * 0.5, skin));
  }
  if (pose === 'lie') {
    const flat = group(g);
    g.rotation.y = Math.PI / 2; // head towards the back doors, face up
    return flat;
  }
  return g;
}

// A black and white border collie, 420 at the shoulder and 700 long, nose
// towards +X: white blaze, muzzle, ruff, feet and tail tip.
export function dog(lying = false) {
  const g = new THREE.Group();
  const black = mat(0x1b1b1f, { roughness: 0.95 });
  const white = mat(0xf4f1ea, { roughness: 1 });
  const nose = mat(0x0c0c0e, { roughness: 0.4 });
  const eye = mat(0x6b3f1d, { roughness: 0.25 });
  const z = lying ? 105 : 290;
  // Body, with the long coat hanging at the belly and the back legs.
  g.add(limb([-190, 0, z], [110, 0, z + 6], 84, black));
  g.add(ball([-195, 0, z - 4], 92, black, [1, 0.98, 1]));
  g.add(ball([-40, 0, z - 40], 70, black, [2.1, 0.95, 0.85]));
  // The white ruff goes all the way round, fullest at the chest.
  g.add(ball([140, 0, z + 14], 93, white, [0.55, 1, 1.05]));
  g.add(ball([172, 0, z - 24], 72, white, [0.8, 0.95, 1.2]));
  g.add(limb([150, 0, z + 48], [232, 0, z + 92], 50, black));
  g.add(limb([176, 0, z + 28], [240, 0, z + 72], 46, white));
  // Head: black, with the blaze running down into a white muzzle.
  g.add(ball([255, 0, z + 106], 62, black, [1.08, 0.94, 0.92]));
  g.add(ball([276, 0, z + 116], 48, white, [1.02, 0.3, 0.98]));
  g.add(limb([288, 0, z + 90], [338, 0, z + 80], 25, white), ball([362, 0, z + 87], 12, nose));
  for (const s of [-1, 1]) {
    g.add(ball([303, s * 31, z + 123], 9.5, eye), ball([309, s * 32, z + 124], 5.5, nose));
    // Half-pricked ears: up from the skull, with the tips tipping forward.
    g.add(limb([238, s * 38, z + 150], [240, s * 50, z + 186], 17, black));
    g.add(limb([240, s * 50, z + 186], [264, s * 58, z + 182], 12, black));
    if (lying) {
      g.add(limb([150, s * 55, 40], [205, s * 58, 30], 26, black), limb([205, s * 58, 28], [280, s * 58, 24], 22, white));
      g.add(limb([-200, s * 70, 44], [-110, s * 92, 32], 36, black), ball([-84, s * 94, 24], 23, white, [1.4, 1, 0.8]));
    } else {
      g.add(limb([125, s * 52, 240], [128, s * 52, 170], 29, black), limb([128, s * 52, 165], [130, s * 52, 28], 22, white));
      g.add(ball([140, s * 52, 22], 25, white, [1.3, 1, 0.8]));
      g.add(limb([-185, s * 54, 240], [-215, s * 54, 130], 35, black), limb([-215, s * 54, 120], [-205, s * 54, 28], 22, white));
      g.add(ball([-193, s * 54, 22], 25, white, [1.3, 1, 0.8]));
    }
  }
  // A bushy tail, carried low, white at the end.
  if (lying) {
    g.add(limb([-262, 0, 80], [-300, 60, 46], 26, black), limb([-300, 60, 44], [-270, 125, 34], 28, black), ball([-238, 140, 32], 27, white, [1.4, 1, 0.9]));
  } else {
    g.add(limb([-262, 0, z + 14], [-318, 0, z - 60], 25, black), limb([-318, 0, z - 60], [-338, 0, z - 120], 31, black));
    g.add(ball([-352, 0, z - 158], 27, white, [0.95, 0.9, 1.5]));
  }
  return g;
}

// A child seat, or a booster with a back, standing on the bench. The origin is
// on the cushion where it meets the backrest.
export function childSeat(boost, leanDeg, height, colour) {
  const shell = mat(0x2b2f36, { roughness: 0.7 });
  const pad = cloth(colour);
  const g = group(soft([-430, -215, 0], [-20, 215, boost], 40, shell), soft([-420, -160, boost - 25], [-60, 160, boost + 8], 14, pad));
  for (const s of [-1, 1]) g.add(soft([-400, s * 195 - 22, boost - 40], [-60, s * 195 + 22, boost + 110], 20, shell));
  const back = group(soft([-45, -205, 0], [0, 205, height], 22, shell), soft([-62, -150, 20], [-40, 150, height - 30], 10, pad));
  for (const s of [-1, 1]) back.add(soft([-190, s * 195 - 20, height - 260], [-10, s * 195 + 20, height - 10], 20, shell));
  back.rotation.y = leanDeg * DEG;
  back.position.set(-15, 0, boost - 20);
  g.add(back);
  return g;
}

export function campChair(colour) {
  const f = cloth(colour);
  const t = metal(0x5b646e);
  const g = group(soft([-230, -240, 400], [210, 240, 430], 12, f));
  const back = soft([-14, -240, 0], [14, 240, 430], 10, f);
  back.position.set(255, 0, 640);
  back.rotation.y = 12 * DEG;
  g.add(back);
  for (const s of [-1, 1]) {
    g.add(limb([-220, s * 240, 10], [215, s * 240, 420], 9, t), limb([215, s * 240, 10], [-220, s * 240, 420], 9, t));
    g.add(limb([215, s * 240, 420], [300, s * 240, 860], 9, t), limb([-200, s * 250, 610], [250, s * 250, 610], 13, t));
    g.add(limb([-220, s * 240, 420], [-200, s * 250, 610], 9, t));
  }
  return g;
}

export function campFire() {
  const g = new THREE.Group();
  const log = mat(0x5a3b22, { roughness: 1 });
  for (let i = 0; i < 5; i++) {
    const a = (i / 5) * Math.PI * 2;
    g.add(limb([Math.cos(a) * 260, Math.sin(a) * 260, 40], [Math.cos(a) * 30, Math.sin(a) * 30, 170], 38, log));
  }
  for (let i = 0; i < 11; i++) {
    const a = (i / 11) * Math.PI * 2;
    g.add(ball([Math.cos(a) * 420, Math.sin(a) * 420, 40], 80, mat(0x8a8d90), [1, 0.9, 0.7]));
  }
  for (const [r, h, c] of [[150, 420, 0xff7a1a], [95, 330, 0xffb52e], [50, 210, 0xfff0a0]]) {
    const f = mesh(new THREE.ConeGeometry(r, h, 14), new THREE.MeshBasicMaterial({ color: c, transparent: true, opacity: 0.85 }));
    f.castShadow = false;
    f.rotation.x = Math.PI / 2;
    f.position.z = 100 + h / 2;
    g.add(f);
  }
  const l = new THREE.PointLight(0xff9a3c, 2.2, 7000, 0);
  l.position.z = 700;
  l.userData.night = true;
  g.add(l);
  return g;
}

export function pillow(colour = 0xf4f1ea) {
  return soft([-190, -290, 0], [190, 290, 120], 58, cloth(colour));
}

// The roof tent the owner picked, from the sizes the shop gives. The shop does not
// show how it folds in numbers: closed 115 wide and open 110 high and 220 wide is
// a lid that ends up standing.
export function roofTent(t, roofZ) {
  const g = new THREE.Group();
  const s = t.side === 'left' ? -1 : 1;
  const x0 = t.x_front, x1 = x0 + t.open[0], z = roofZ + t.bars_height;
  // It opens like a book: the lid ends up standing at the hinge and the second
  // half of the floor hangs out past the side of the van, on the ladder.
  const hinge = -t.closed[1] / 2, out = hinge + t.open[1], top = z + t.open[2];
  const box = (a, b, r, m) => soft([a[0], Math.min(s * a[1], s * b[1]), a[2]], [b[0], Math.max(s * a[1], s * b[1]), b[2]], r, m);
  const black = mat(0x1d2024, { roughness: 0.45, metalness: 0.4 });
  g.add(box([x0, hinge, z], [x1, hinge + t.closed[1], z + 70], 12, black));
  g.add(box([x0, hinge + t.closed[1], z + 20], [x1, out, z + 70], 12, black));
  g.add(box([x0, hinge, z + 70], [x1, hinge + 60, top], 14, black));
  g.add(box([x0 + 25, hinge + 90, z + 70], [x0 + 25 + t.bed[0], hinge + 90 + t.bed[1], z + 70 + t.bed[2]], 18, cloth(0x8b9097)));

  // Canvas over hoops, from the top of the lid down to the outer edge.
  const hoop = [[hinge + 60, top - 10], [hinge + t.open[1] * 0.5, top - 40], [hinge + t.open[1] * 0.8, z + t.open[2] * 0.72], [out, z + 70]];
  const tri = [], uv = [];
  const face = (...p) => { for (const q of p) { tri.push(q[0], s * q[1], q[2]); uv.push((q[0] + q[1]) / 300, q[2] / 300); } };
  for (let i = 0; i + 1 < hoop.length; i++) {
    const [a, b] = [hoop[i], hoop[i + 1]];
    face([x0, ...a], [x1, ...a], [x1, ...b]);
    face([x0, ...a], [x1, ...b], [x0, ...b]);
    for (const x of [x0, x1]) face([x, hinge + 60, z + 70], [x, ...a], [x, ...b]);
  }
  const geo = new THREE.BufferGeometry();
  geo.setAttribute('position', new THREE.Float32BufferAttribute(tri, 3));
  geo.setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2));
  geo.computeVertexNormals();
  // See-through, like the van's own walls, so you can see who is in it.
  const canvas = new THREE.Mesh(geo, new THREE.MeshStandardMaterial({ color: 0x9aa0a6, transparent: true, opacity: 0.32, side: THREE.DoubleSide, depthWrite: false, roughness: 1, map: fabric() }));
  canvas.userData.canvas = true;
  g.add(canvas);
  const pole = metal();
  for (const x of [x0 + 6, x1 - 6]) for (let i = 0; i + 1 < hoop.length; i++) g.add(limb([x, s * hoop[i][0], hoop[i][1]], [x, s * hoop[i + 1][0], hoop[i + 1][1]], 9, pole));

  const lx = x1 - 330, foot = out + 520, zt = z + 20;
  const dark = mat(0x23262b, { roughness: 0.5 });
  for (const x of [lx - 190, lx + 190]) g.add(limb([x, s * out, zt], [x, s * foot, 0], 16, dark));
  for (let i = 1; i < 8; i++) {
    const f = i / 8, y = s * (out + (foot - out) * f);
    g.add(limb([lx - 190, y, zt * (1 - f)], [lx + 190, y, zt * (1 - f)], 13, dark));
  }
  g.userData.bed = { z: z + 70 + t.bed[2], x: x0 + 25 + t.bed[0] / 2, head: s * (hinge + 130), side: s };
  return g;
}

export function roofBars(b, roofZ, height) {
  const g = new THREE.Group(), alu = metal(0x8f979f), w = b.half_width, end = b.length / 2, z = roofZ + height;
  for (const x of b.x) {
    g.add(soft([x - 35, -end, z - 30], [x + 35, end, z], 8, alu));
    // A foot is a plate standing on its pair of holes.
    for (const y of [-w, w]) g.add(soft([x - 75, y - 4, roofZ - 75], [x + 75, y + 4, z - 28], 2, alu));
  }
  return g;
}

// The same tent shut, as it is on the road.
export function roofTentShut(t, roofZ) {
  const z = roofZ + t.bars_height, w = t.closed[1] / 2, x1 = t.x_front + t.closed[0];
  const black = mat(0x1d2024, { roughness: 0.45, metalness: 0.4 });
  return group(soft([t.x_front, -w, z], [x1, w, z + t.closed[2] * 0.48], 16, black),
    soft([t.x_front, -w, z + t.closed[2] * 0.52], [x1, w, z + t.closed[2]], 16, black));
}

// --- dressing for modules --------------------------------------------------
//
// Each takes the module's own two corners in van coordinates.

const DRESS = {
  dog_crate(lo, hi) {
    const g = new THREE.Group();
    const frame = cloth(0x39424d);
    const net = new THREE.MeshStandardMaterial({ color: 0x5b6b7c, transparent: true, opacity: 0.28, side: THREE.DoubleSide, depthWrite: false });
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi, r = 13;
    for (const y of [y0 + r, y1 - r]) {
      for (const z of [z0 + r, z1 - r]) g.add(limb([x0 + r, y, z], [x1 - r, y, z], r, frame));
      for (const x of [x0 + r, x1 - r]) g.add(limb([x, y, z0 + r], [x, y, z1 - r], r, frame));
    }
    for (const x of [x0 + r, x1 - r]) for (const z of [z0 + r, z1 - r]) g.add(limb([x, y0 + r, z], [x, y1 - r, z], r, frame));
    const pane = (a, b) => { const m = soft(a, b, 1, net); m.castShadow = false; g.add(m); return m; };
    pane([x0, y0, z0], [x1, y0 + 3, z1]);
    pane([x0, y1 - 3, z0], [x1, y1, z1]);
    pane([x1 - 3, y0, z0], [x1, y1, z1]);
    g.add(soft([x0 + 20, y0 + 20, z0 + 4], [x1 - 20, y1 - 20, z0 + 50], 22, cloth(0x7f9bb0)));
    const door = soft([x0, y0 + 70, z0 + 30], [x0 + 4, y1 - 70, z0 + 460], 1, net.clone());
    door.material.opacity = 0.45;
    door.castShadow = false;
    door.userData.crateDoor = true;
    const rolled = limb([x0 - 18, y0 + 80, z0 + 478], [x0 - 18, y1 - 80, z0 + 478], 24, frame);
    rolled.userData.crateDoorOpen = true;
    rolled.visible = false;
    g.add(door, rolled);
    return g;
  },
  cooler(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = group(soft(lo, hi, 26, mat(0x2f6f9e, { roughness: 0.5 })));
    g.add(soft([x0 + 6, y0 + 6, z1 - 60], [x1 - 6, y1 - 6, z1 + 1], 8, mat(0xe9edf0, { roughness: 0.5 })));
    for (const y of [y0 - 4, y1 + 4]) g.add(limb([x0 + 60, y, z0 + 210], [x1 - 60, y, z0 + 210], 8, mat(0xe9edf0)));
    return g;
  },
  power_station(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = group(soft([x0, y0, z0], [x1, y1, z1 - 34], 20, mat(0x2b2e33, { roughness: 0.55 })));
    g.add(soft([x0 + 10, y0 + 30, z1 - 70], [x1 - 10, y0 + 60, z1], 9, mat(0xf07a1d)));
    g.add(soft([x0 + 10, y1 - 60, z1 - 70], [x1 - 10, y1 - 30, z1], 9, mat(0xf07a1d)));
    g.add(soft([x0 - 3, y0 + 95, z0 + 125], [x0 + 6, y1 - 95, z0 + 185], 3,
      mat(0x9fe8d6, { emissive: 0x49c9ad, emissiveIntensity: 0.8 })));
    for (let i = 0; i < 3; i++) g.add(ball([x0 - 1, y0 + 90 + i * 70, z0 + 70], 17, mat(0x15171a), [0.3, 1, 1]));
    return g;
  },
  jerrycan(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = group(soft([x0, y0, z0], [x1, y1, z1 - 30], 30, mat(0xdfe8ee, { transparent: true, opacity: 0.82, roughness: 0.3 })));
    g.add(can([x0 + 55, (y0 + y1) / 2, z1 - 34], 28, 32, mat(0x2866b0)));
    g.add(limb([x0 + 110, (y0 + y1) / 2, z1 - 14], [x1 - 50, (y0 + y1) / 2, z1 - 14], 11, mat(0xdfe8ee)));
    return g;
  },
  bag(lo, hi, colour) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = group(soft(lo, hi, 70, cloth(colour)));
    const strap = cloth(0x2c2f36);
    for (const f of [0.25, 0.75]) {
      const x = x0 + (x1 - x0) * f;
      g.add(soft([x - 16, y0 - 3, z0 + 6], [x + 16, y1 + 3, z1 + 3], 40, strap));
    }
    g.add(limb([x0 + 60, (y0 + y1) / 2, z1 + 2], [x1 - 60, (y0 + y1) / 2, z1 + 2], 5, metal()));
    return g;
  },
  // Two deep and two high, one colour for each of the four people.
  packing_cubes(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = new THREE.Group();
    const ym = (y0 + y1) / 2, zm = (z0 + z1) / 2, zip = mat(0x2c2f36);
    // The rows swap from bay to bay, so everybody has something on top.
    const [low, high] = Math.round(x0 / 400) % 2 ? [z0, zm] : [zm, z0];
    const who = [[y0, low, 0x3f7f8f], [ym, low, 0xc2683f], [y0, high, 0xd9a441], [ym, high, 0x7a9a5b]];
    for (const [y, z, c] of who) {
      const top = z + (z1 - z0) / 2, mid = y + (ym - y0) / 2;
      g.add(soft([x0, y + 2, z + 2], [x1, y + ym - y0 - 2, top - 2], 26, cloth(c)));
      g.add(limb([x0 + 30, mid, top - 2], [x1 - 30, mid, top - 2], 3, zip));
      g.add(soft([x0 + 120, mid - 11, top - 5], [x1 - 120, mid + 11, top + 5], 4, zip));
    }
    return g;
  },
  plastic_box(lo, hi, colour) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = group(soft([x0 + 12, y0 + 12, z0], [x1 - 12, y1 - 12, z1 - 30], 22, mat(colour, { transparent: true, opacity: 0.55, roughness: 0.35 })));
    g.add(soft([x0, y0, z1 - 42], [x1, y1, z1], 14, mat(0x3a4550, { roughness: 0.5 })));
    const c = [0xb5523b, 0x4d7a4a, 0xd6a13a, 0x55606c];
    for (let i = 0; i < 4; i++) {
      const y = y0 + 40 + i * ((y1 - y0 - 80) / 4);
      g.add(soft([x0 + 40, y, z0 + 8], [x1 - 40, y + (y1 - y0) / 5.5, z0 + 90 + ((i * 53) % 90)], 20, mat(c[i])));
    }
    return g;
  },
  mattress(lo, hi) {
    return group(soft([lo[0] + 2, lo[1], lo[2]], [hi[0] - 2, hi[1], hi[2]], 24, cloth(0xb7c3d6)));
  },
  slats(lo, hi) {
    const g = new THREE.Group();
    const m = mat(0xe0bd84, { map: wood() });
    const n = 13, len = hi[0] - lo[0];
    for (let i = 0; i < n; i++) {
      const x = lo[0] + ((len - 45) * i) / (n - 1);
      g.add(soft([x, lo[1], hi[2] - 20], [x + 45, hi[1], hi[2]], 4, m));
    }
    for (const y of [-560, 0, 560]) g.add(soft([lo[0], y - 12, hi[2] - 24], [hi[0], y + 12, hi[2] - 19], 1, cloth(0x343a44)));
    return g;
  },
  stove(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = group(soft([x0, y0, z0], [x1, y1, z1 - 14], 10, mat(0x2a6db0, { roughness: 0.4 })));
    g.add(soft([x0 + 8, y0 + 8, z1 - 16], [x1 - 8, y1 - 8, z1 - 9], 3, metal(0x30343a)));
    const cy = (y0 + y1) / 2;
    for (const x of [x0 + (x1 - x0) * 0.27, x0 + (x1 - x0) * 0.73]) {
      g.add(can([x, cy, z1 - 10], 38, 7, mat(0x15171a)));
      for (let i = 0; i < 4; i++) {
        const a = (i * Math.PI) / 2 + 0.78;
        g.add(limb([x + Math.cos(a) * 20, cy + Math.sin(a) * 20, z1 - 1], [x + Math.cos(a) * 78, cy + Math.sin(a) * 78, z1 - 1], 3.5, metal(0x7c848c)));
      }
      g.add(can([x, y1 - 2, z0 + 50], 0.1, 0.1, metal()));
    }
    return g;
  },
  basin(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = new THREE.Group();
    const m = mat(0x59a9bd, { side: THREE.DoubleSide, roughness: 0.6 });
    const rim = [[x0, y0, x1, y0 + 14], [x0, y1 - 14, x1, y1], [x0, y0, x0 + 14, y1], [x1 - 14, y0, x1, y1]];
    for (const [a, b, c, d] of rim) g.add(soft([a, b, z0], [c, d, z1], 6, m));
    g.add(soft([x0, y0, z0], [x1, y1, z0 + 12], 5, m));
    return g;
  },
  pans(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1] = hi;
    const cy = (y0 + y1) / 2;
    const steel = metal(0xc3cad1), black = mat(0x24272b, { roughness: 0.5 });
    const g = new THREE.Group();
    g.add(can([x0 + 125, cy, z0], 105, 120, steel), can([x0 + 125, cy, z0 + 120], 108, 8, metal(0x8f979f)), ball([x0 + 125, cy, z0 + 136], 13, black));
    g.add(can([x0 + 370, cy, z0], 100, 45, black, 120), limb([x0 + 370, cy + 110, z0 + 40], [x0 + 370, y1 + 10, z0 + 60], 10, black));
    for (let i = 0; i < 5; i++) g.add(can([x0 + 370, cy, z0 + 60 + i * 9], 92, 7, mat([0xf0ece2, 0xd7694a, 0x5d9fb0, 0xe3b94e, 0x7fae78][i])));
    return g;
  },
  food(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const g = new THREE.Group();
    const m = mat(0x6fa08a, { roughness: 0.6 });
    g.add(soft([x0, y0, z0], [x1, y1, z0 + 10], 3, m));
    for (const [a, b, c, d] of [[x0, y0, x1, y0 + 8], [x0, y1 - 8, x1, y1], [x0, y0, x0 + 8, y1], [x1 - 8, y0, x1, y1]]) {
      g.add(soft([a, b, z0], [c, d, z1 - 90], 3, m));
    }
    const top = z1 - 100;
    g.add(limb([x0 + 50, y0 + 50, top], [x1 - 60, y0 + 50, top], 36, mat(0xc68a45, { roughness: 1 })));
    [[60, 125, 0xc8362f], [125, 135, 0x7bb342], [185, 120, 0xe2902c]].forEach(([dx, dy, c]) => g.add(ball([x0 + dx, y0 + dy, top], 36, mat(c, { roughness: 0.4 }))));
    g.add(soft([x0 + 20, y1 - 75, z0 + 15], [x0 + 110, y1 - 20, z1 - 10], 4, mat(0xe7d36b)));
    g.add(can([x1 - 60, y1 - 50, z0 + 15], 34, 200, mat(0xb03a2e)));
    return g;
  },
  faucet(lo, hi) {
    const [x0, y0, z0] = lo, [x1, y1, z1] = hi;
    const cx = x1 - 35, cy = (y0 + y1) / 2;
    const m = mat(0xf0f2f4, { roughness: 0.35 });
    return group(can([cx, cy, z0], 33, z1 - z0 - 45, m), limb([cx, cy, z1 - 48], [cx, cy, z1 - 16], 15, m),
      limb([cx, cy, z1 - 14], [x0 + 14, cy, z1 - 14], 13, m), limb([x0 + 14, cy, z1 - 14], [x0 + 14, cy, z1 - 42], 11, m),
      ball([cx, cy, z1 - 2], 9, mat(0x3a8fd0, { emissive: 0x2a7fc0, emissiveIntensity: 0.6 })));
  },
};

// dressModule returns the dressing for a part, or null for one that is fine as
// it is. corners are those of the plain part.
export function dressModule(look, lo, hi, colour) {
  const f = DRESS[look];
  return f ? f(lo, hi, colour) : null;
}

const SEAT = 0x4b5663, SEAT_MID = 0x66788b;

// A seat cushion or backrest in place of its plain block. Backrests are built
// standing up at their hinge and then turned to the angle they really have.
export function dressCushion(lo, hi, places) {
  const g = new THREE.Group();
  const w = (hi[1] - lo[1]) / places;
  for (let i = 0; i < places; i++) {
    const y = lo[1] + i * w;
    g.add(soft([lo[0], y + 4, lo[2]], [hi[0] + 30, y + w - 4, hi[2] - 12], 48, cloth(SEAT)));
    g.add(soft([lo[0] + 40, y + w * 0.2, hi[2] - 60], [hi[0] - 10, y + w * 0.8, hi[2]], 26, cloth(SEAT_MID)));
  }
  const leg = metal(0x5d666f);
  for (const y of [lo[1] + 70, hi[1] - 70]) {
    for (const x of [lo[0] + 60, hi[0] - 60]) g.add(limb([x, y, lo[2] + 20], [x, y, lo[2] - 250], 17, leg));
  }
  return g;
}

const LEATHER = 0xb08d63;

// A captain's chair: the seat the van has, on a turning plate, with armrests.
export function captainCushion(lo, hi) {
  const g = group(soft([lo[0], lo[1] + 4, lo[2] + 20], [hi[0] + 30, hi[1] - 4, hi[2] - 12], 52, cloth(SEAT)));
  g.add(soft([lo[0] + 30, lo[1] + 85, hi[2] - 60], [hi[0] - 10, hi[1] - 85, hi[2] + 2], 28, cloth(LEATHER)));
  for (const [a, b] of [[lo[1] + 2, lo[1] + 80], [hi[1] - 80, hi[1] - 2]]) {
    g.add(soft([lo[0] + 20, a, hi[2] - 70], [hi[0], b, hi[2] + 16], 30, cloth(SEAT)));
  }
  return g;
}

export function captainBackrest(hinge, lean, length, thick, y0, y1) {
  const g = dressBackrest(hinge, lean, length, thick, y0, y1, 1);
  const up = g.children[0], w = y1 - y0, panel = length - 185;
  up.add(soft([-16, y0 + w * 0.2, 50], [36, y1 - w * 0.2, panel - 45], 26, cloth(LEATHER)));
  for (const [a, b] of [[y0 + 4, y0 + 78], [y1 - 78, y1 - 4]]) up.add(soft([-46, a, 40], [60, b, panel - 90], 32, cloth(SEAT)));
  up.add(soft([-4, y0 + w / 2 - 105, panel + 55], [30, y0 + w / 2 + 105, panel + 165], 22, cloth(LEATHER)));
  for (const y of [y0 - 14, y1 - 42]) {
    const arm = group(soft([-345, y, -24], [30, y + 56, 24], 22, cloth(LEATHER)));
    arm.position.set(40, 0, 245);
    arm.rotation.y = -lean * DEG;
    up.add(arm);
  }
  return g;
}

// What the chair turns on. The box stays put, so it is drawn with the van.
export function turntable(x, y, floorZ, top) {
  const g = group(soft([x - 190, y - 180, floorZ], [x + 130, y + 180, floorZ + top - 32], 14, mat(0x2a2e34, { roughness: 0.8 })));
  const disc = can([x, y, floorZ + top - 32], 175, 24, metal(0xc3cad1));
  g.add(disc);
  return g;
}

export function dressBackrest(hinge, lean, length, thick, y0, y1, places) {
  const up = new THREE.Group();
  const w = (y1 - y0) / places;
  for (let i = 0; i < places; i++) {
    const y = y0 + i * w;
    const panel = length - 185;
    up.add(soft([0, y + 4, 0], [thick, y + w - 4, panel], 46, cloth(SEAT)));
    up.add(soft([-10, y + w * 0.22, 60], [40, y + w * 0.78, panel - 60], 24, cloth(SEAT_MID)));
    for (const s of [-50, 50]) up.add(limb([thick * 0.5, y + w / 2 + s, panel - 20], [thick * 0.5, y + w / 2 + s, panel + 60], 7, metal()));
    up.add(soft([5, y + w / 2 - 130, panel + 30], [thick - 15, y + w / 2 + 130, panel + 185], 40, cloth(SEAT)));
  }
  up.rotation.y = lean * DEG;
  up.position.set(hinge[0], 0, hinge[1]);
  return group(up);
}

// --- the van around it ------------------------------------------------------

export function cab(floorZ, driverY) {
  const g = new THREE.Group();
  const dark = mat(0x343a42, { roughness: 0.9 });
  const mid = mat(0x4d5661, { roughness: 0.9 });
  g.add(soft([-60, -800, floorZ - 20], [1390, 800, floorZ], 5, mat(0x3a3f46, { roughness: 1 })));
  g.add(soft([-60, -790, floorZ + 270], [330, 790, floorZ + 560], 70, dark));
  g.add(soft([20, -780, floorZ + 500], [300, 780, floorZ + 590], 40, mid));
  g.add(soft([120, driverY - 210, floorZ + 540], [330, driverY + 210, floorZ + 660], 50, dark));
  g.add(soft([318, -150, floorZ + 400], [340, 150, floorZ + 560], 10, mat(0x9ccbe8, { emissive: 0x3f7fae, emissiveIntensity: 0.6 })));
  g.add(soft([200, -110, floorZ], [420, 110, floorZ + 300], 40, mid));
  const wheel = new THREE.Group();
  wheel.add(mesh(new THREE.TorusGeometry(185, 16, 12, 40), mat(0x1f2226)));
  wheel.add(ball([0, 0, 0], 55, mat(0x1f2226), [1, 1, 0.4]));
  for (const a of [0, 2.5, -2.5]) wheel.add(limb([0, 0, 0], [Math.sin(a + 3.14) * 175, Math.cos(a + 3.14) * 175, 0], 11, mat(0x1f2226)));
  wheel.rotation.set(0, Math.PI / 2 - 0.45, 0);
  wheel.position.set(430, driverY, floorZ + 590);
  g.add(wheel, limb([300, driverY, floorZ + 520], [430, driverY, floorZ + 590], 28, dark));
  return g;
}

export function outdoors() {
  const g = new THREE.Group();
  const ground = new THREE.Mesh(new THREE.CircleGeometry(42000, 64), mat(0x86b05c, { map: grass(), roughness: 1 }));
  ground.receiveShadow = true;
  ground.position.z = -4;
  g.add(ground);
  const leaf = [mat(0x3f7a43, { roughness: 1 }), mat(0x568f4a, { roughness: 1 }), mat(0x2f6640, { roughness: 1 })];
  const bark = mat(0x6d4c33, { roughness: 1 });
  for (let i = 0; i < 34; i++) {
    const a = i * 2.399;
    const d = 11500 + ((i * 7919) % 15000);
    const s = 0.8 + ((i * 37) % 60) / 60;
    const t = new THREE.Group();
    t.add(can([0, 0, 0], 170, 1200, bark));
    for (const [z, r, h] of [[900, 1300, 2300], [2100, 1000, 2000], [3200, 680, 1700]]) {
      const c = mesh(new THREE.ConeGeometry(r, h, 11), leaf[i % 3]);
      c.rotation.x = Math.PI / 2;
      c.position.z = z + h / 2;
      t.add(c);
    }
    t.scale.setScalar(s);
    t.position.set(2000 + Math.cos(a) * d, Math.sin(a) * d, 0);
    g.add(t);
  }
  return g;
}

// Cuts real holes in the body: windows always, a door when it is open. holes is
// a list of {x:[..], z:[..], side, on:{value}}.
export function cutHoles(material, holes) {
  material.onBeforeCompile = (sh) => {
    holes.forEach((h, i) => { sh.uniforms['uHole' + i] = h.on; });
    sh.vertexShader = 'varying vec3 vVan;\n' + sh.vertexShader.replace('#include <begin_vertex>',
      '#include <begin_vertex>\n vVan = (modelMatrix * vec4(transformed, 1.0)).xyz;');
    const f = (n) => Number(n).toFixed(1);
    const tests = holes.map((h, i) => `if (uHole${i} > 0.5 && vVan.x > ${f(h.x[0])} && vVan.x < ${f(h.x[1])} && vVan.z > ${f(h.z[0])} && vVan.z < ${f(h.z[1])}` +
      (h.side ? ` && vVan.y * ${f(h.side)} > 300.0` : '') + (h.inside ? ` && abs(vVan.y) < ${f(h.inside)}` : '') + ') discard;').join('\n');
    sh.fragmentShader = 'varying vec3 vVan;\n' + holes.map((h, i) => `uniform float uHole${i};`).join('\n') + '\n' +
      sh.fragmentShader.replace('#include <clipping_planes_fragment>', '#include <clipping_planes_fragment>\n' + tests);
  };
  material.customProgramCacheKey = () => JSON.stringify(holes.map((h) => [h.x, h.z, h.side, h.inside]));
}
