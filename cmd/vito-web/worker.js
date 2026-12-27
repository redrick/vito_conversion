// Runs the planner's Go code beside the page, so dragging stays smooth while it
// works out what fits.
importScripts('wasm_exec.js');

const ready = new Promise((done, failed) => {
  self.vitoReady = done;
  (async () => {
    const res = await fetch('vito.wasm');
    if (!res.ok) throw new Error('vito.wasm: ' + res.status);
    const go = new Go();
    const { instance } = await WebAssembly.instantiate(await res.arrayBuffer(), go.importObject);
    go.run(instance).then(() => failed(new Error('the planner stopped')), failed);
  })().catch(failed);
});

self.onmessage = async ({ data: { id, method, url, body, files } }) => {
  try {
    await ready;
    self.postMessage({ id, ...self.vitoAsk(method, url, body, files) });
  } catch (e) {
    self.postMessage({ id, failed: String(e) });
  }
};
