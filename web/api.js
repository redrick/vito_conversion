// Asking the planner's Go code.
//
// Normally that is the program serving this page. The copy on the web has no
// program behind it: there the same Go code runs in the browser, in a worker,
// and saved layouts stay in this browser's storage. 'make site' marks that copy
// with data-planner="browser".

export const inBrowser = document.documentElement.dataset.planner === 'browser';

const KEEP = 'vito.layout.';
const waiting = new Map();
let worker = null, last = 0;

function savedFiles() {
  const out = {};
  try {
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (k.startsWith(KEEP)) out[k.slice(KEEP.length)] = localStorage.getItem(k);
    }
  } catch { /* storage is switched off: nothing saved */ }
  return out;
}

function keep(before, after) {
  for (const n of Object.keys(after)) if (after[n] !== before[n]) localStorage.setItem(KEEP + n, after[n]);
  for (const n of Object.keys(before)) if (!(n in after)) localStorage.removeItem(KEEP + n);
}

function start() {
  worker = new Worker(new URL('worker.js', import.meta.url));
  worker.onmessage = ({ data }) => {
    const w = waiting.get(data.id);
    waiting.delete(data.id);
    if (data.failed) w.failed(new Error(data.failed)); else w.done(data);
  };
  worker.onerror = (e) => {
    for (const w of waiting.values()) w.failed(new Error(e.message || 'the planner could not start'));
    waiting.clear();
  };
}

// Same shape as fetch: give it an address and options, get a Response.
export async function ask(url, { method = 'GET', body = '', ...rest } = {}) {
  if (!inBrowser) return fetch(url, { method, body: body || undefined, ...rest });
  if (!worker) start();
  const files = savedFiles();
  const got = await new Promise((done, failed) => {
    waiting.set(++last, { done, failed });
    worker.postMessage({ id: last, method, url, body, files });
  });
  if (method !== 'GET' && got.files) {
    try { keep(files, got.files); } catch { throw new Error('This browser would not store it. Private window?'); }
  }
  return new Response(got.body, { status: got.status });
}
