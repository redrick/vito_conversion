package api

import (
	"encoding/json"
	"testing"

	"vito"
	"vito/internal/store"
)

// What every step of a drag costs. In the browser it is several times slower.
func BenchmarkPreview(b *testing.B) {
	st := &store.Store{Assets: vito.Assets, Files: store.Memory{}}
	l, err := st.Load("light", "")
	if err != nil {
		b.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"label": "x", "modules": l.Modules})
	for b.Loop() {
		if status, _ := Answer(st, "POST", "/api/preview", nil, body); status != ok {
			b.Fatal(status)
		}
	}
}
