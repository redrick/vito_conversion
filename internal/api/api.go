// Package api answers the viewer's questions: what does this layout look like,
// does it fit, what does it weigh and cost, save it, delete it.
//
// It knows nothing about HTTP servers. The planner program puts it behind one;
// the web page (cmd/vito-web) runs it inside the browser instead.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"vito/internal/model"
	"vito/internal/spec"
	"vito/internal/store"
)

// The numbers are the HTTP status codes the viewer looks at.
const (
	ok            = 200
	badRequest    = 400
	notFound      = 404
	conflict      = 409
	unprocessable = 422
	broken        = 500
)

func refuse(status int, err error) (int, any) {
	return status, map[string]string{"error": err.Error()}
}

// built is the whole model of a layout, or why there is none. Spec errors go to
// the browser rather than the terminal: that is where you are looking when you
// break something.
func built(st *store.Store, s *spec.Spec, err error) (int, any) {
	if err != nil {
		return refuse(unprocessable, err)
	}
	wm := toWire(model.Build(s))
	wm.Layouts = st.List()
	return ok, wm
}

// Answer takes one question and returns a status and the JSON to send back.
func Answer(st *store.Store, method, path string, q url.Values, body []byte) (int, []byte) {
	status, v := answer(st, method, path, q, body)
	b, err := json.Marshal(v)
	if err != nil {
		status = broken
		b, _ = json.Marshal(map[string]string{"error": err.Error()})
	}
	return status, b
}

func answer(st *store.Store, method, path string, q url.Values, body []byte) (int, any) {
	name, one := strings.CutPrefix(path, "/api/layouts/")
	switch {
	case method == "GET" && path == "/api/model":
		s, err := st.Load(q.Get("layout"), q.Get("variant"))
		return built(st, s, err)

	// The same answer for a layout that has not been saved: this is what makes
	// a clash turn red while you are still moving the thing.
	case method == "POST" && path == "/api/preview":
		var l spec.Layout
		if err := json.Unmarshal(body, &l); err != nil {
			return refuse(badRequest, err)
		}
		l.Keep = nil
		s, err := st.With(&l, "")
		return built(st, s, err)

	case method == "POST" && path == "/api/layouts":
		return save(st, body)

	case method == "DELETE" && one:
		if err := st.Delete(name); err != nil {
			return refuse(unprocessable, err)
		}
		return ok, map[string]bool{"ok": true}
	}
	return refuse(notFound, fmt.Errorf("no such question: %s %s", method, path))
}

func save(st *store.Store, body []byte) (int, any) {
	var in struct {
		spec.Layout
		Overwrite bool `json:"overwrite"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return refuse(badRequest, err)
	}
	in.Keep, in.Variant = nil, ""
	if _, err := st.With(&in.Layout, ""); err != nil {
		return refuse(unprocessable, err)
	}
	name, err := st.Save(&in.Layout, in.Overwrite)
	switch {
	case errors.Is(err, store.ErrExists):
		return refuse(conflict, err)
	case err != nil:
		return refuse(unprocessable, err)
	}
	return ok, map[string]string{"name": name}
}
