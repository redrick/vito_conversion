//go:build js && wasm

// Command vito-web is the planner without a server: the same checks, weights
// and prices, compiled to WebAssembly and run by worker.js inside the browser.
package main

import (
	"net/url"
	"syscall/js"

	"vito"
	"vito/internal/api"
	"vito/internal/store"
)

// ask(method, url, body, files) gives {status, body, files}. files is every
// saved layout, by file name; the browser keeps them, this only looks at them
// and hands back the changed set.
func ask(_ js.Value, args []js.Value) any {
	files := store.Memory{}
	names := js.Global().Get("Object").Call("keys", args[3])
	for i := 0; i < names.Length(); i++ {
		n := names.Index(i).String()
		files[n] = args[3].Get(n).String()
	}
	u, err := url.Parse(args[1].String())
	if err != nil {
		return map[string]any{"status": 400, "body": `{"error":"bad address"}`}
	}
	st := &store.Store{Assets: vito.Assets, Files: files}
	status, b := api.Answer(st, args[0].String(), u.Path, u.Query(), []byte(args[2].String()))
	kept := map[string]any{}
	for n, s := range files {
		kept[n] = s
	}
	return map[string]any{"status": status, "body": string(b), "files": kept}
}

func main() {
	js.Global().Set("vitoAsk", js.FuncOf(ask))
	js.Global().Call("vitoReady")
	select {}
}
