package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"vito"
	"vito/internal/spec"
	"vito/internal/store"
)

func start(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	web, err := fs.Sub(vito.Assets, "web")
	if err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Assets: vito.Assets, UserDir: filepath.Join(t.TempDir(), "mine")}
	srv := httptest.NewServer(Handler(web, st))
	t.Cleanup(srv.Close)
	return srv, st
}

func call(t *testing.T, srv *httptest.Server, method, path, origin string, body any) (int, map[string]json.RawMessage) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]json.RawMessage{}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("%s %s: the answer is not JSON: %v", method, path, err)
	}
	return res.StatusCode, out
}

func modulesOf(t *testing.T, m map[string]json.RawMessage) []spec.Module {
	t.Helper()
	var mods []spec.Module
	if err := json.Unmarshal(m["modules"], &mods); err != nil {
		t.Fatal(err)
	}
	return mods
}

// The editor sends back what it was given. If a field were lost on the way, a
// saved layout would quietly differ from the one on screen.
func TestModulesSurviveTheTripThroughTheBrowser(t *testing.T) {
	srv, st := start(t)
	for _, l := range append([]spec.Layout{{}}, st.List()...) {
		s, err := st.Load(l.Name, "")
		if err != nil {
			t.Fatal(err)
		}
		_, got := call(t, srv, "GET", "/api/model?layout="+l.Name, "", nil)
		mods := modulesOf(t, got)
		if len(mods) != len(s.Modules) {
			t.Fatalf("%q: %d modules became %d", l.Name, len(s.Modules), len(mods))
		}
		for i := range mods {
			if !reflect.DeepEqual(mods[i], s.Modules[i]) {
				t.Errorf("%q: %s came back different\n got %+v\nwant %+v", l.Name, mods[i].Name, mods[i], s.Modules[i])
			}
		}
	}
}

func TestPreviewAnswersForAPartWithNothingUnderIt(t *testing.T) {
	srv, _ := start(t)
	_, m := call(t, srv, "GET", "/api/model?layout=light", "", nil)
	mods := append(modulesOf(t, m), spec.Module{Name: "loose", Type: "box",
		X: spec.Range{4500, 4900}, Y: spec.Range{-200, 200}, ZFromFloor: spec.Range{300, 500}})
	code, out := call(t, srv, "POST", "/api/preview", srv.URL, spec.Layout{Label: "x", Modules: mods})
	if code != http.StatusOK {
		t.Fatalf("%d: %s", code, out["error"])
	}
}

func TestOnlyThePlannersOwnPageCanWrite(t *testing.T) {
	srv, st := start(t)
	_, m := call(t, srv, "GET", "/api/model?layout=light", "", nil)
	body := map[string]any{"label": "Mine", "modules": m["modules"]}
	for _, origin := range []string{"", "https://example.com", "null"} {
		if code, _ := call(t, srv, "POST", "/api/layouts", origin, body); code != http.StatusForbidden {
			t.Errorf("a save from origin %q got %d", origin, code)
		}
	}
	if code, out := call(t, srv, "POST", "/api/layouts", srv.URL, body); code != http.StatusOK {
		t.Fatalf("a save from the page itself got %d: %s", code, out["error"])
	}
	if code, _ := call(t, srv, "POST", "/api/layouts", srv.URL, body); code != http.StatusConflict {
		t.Errorf("saving the same name twice should ask first, got %d", code)
	}
	if code, _ := call(t, srv, "DELETE", "/api/layouts/light", srv.URL, nil); code == http.StatusOK {
		t.Error("a built-in layout was deleted")
	}
	if n := len(st.List()); n != 3 {
		t.Errorf("want two shipped layouts and one saved, got %d", n)
	}
}
