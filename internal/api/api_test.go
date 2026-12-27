package api

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"vito"
	"vito/internal/store"
)

// The web page has no disk: a save has to come back in the files, be listed,
// open again, and go away when deleted.
func TestSavingWithoutADisk(t *testing.T) {
	files := store.Memory{}
	st := &store.Store{Assets: vito.Assets, Files: files}
	ask := func(method, path, q, body string, want int) map[string]any {
		t.Helper()
		v, _ := url.ParseQuery(q)
		status, b := Answer(st, method, path, v, []byte(body))
		if status != want {
			t.Fatalf("%s %s: got %d, want %d: %.200s", method, path, status, want, b)
		}
		var out map[string]any
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	light := ask("GET", "/api/model", "layout=light", "", ok)
	mods, _ := json.Marshal(light["modules"])
	save := `{"label":"Our van","modules":` + string(mods) + `}`
	if got := ask("POST", "/api/layouts", "", save, ok)["name"]; got != "our-van" {
		t.Fatalf("saved as %v", got)
	}
	if !files.Has("our-van.yaml") {
		t.Fatalf("nothing was kept: %v", files.Names())
	}
	ask("POST", "/api/layouts", "", save, conflict)
	ask("POST", "/api/layouts", "", strings.Replace(save, "Our van", "Light", 1), unprocessable)

	again := ask("GET", "/api/model", "layout=our-van", "", ok)
	if n := len(again["layouts"].([]any)); n != 3 {
		t.Errorf("%d layouts listed, want 3", n)
	}
	a, _ := json.Marshal(light["cost"])
	b, _ := json.Marshal(again["cost"])
	if string(a) != string(b) {
		t.Error("the saved copy costs something else than the layout it was copied from")
	}

	ask("DELETE", "/api/layouts/our-van", "", "", ok)
	ask("GET", "/api/model", "layout=our-van", "", unprocessable)
}
