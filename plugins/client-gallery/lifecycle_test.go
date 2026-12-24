package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestLifecycleSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlLifeGallery, sqlExtend, sqlClose, sqlLifeReopen} {
		assertGuardWords(t, q)
	}
}

var lifeRoutes = []string{"extend", "close", "reopen"}

// lifeFake answers sqlLifeGallery with g merged over an open gallery that closes on 2026-05-20; the clock is 2026-05-01.
func lifeFake(t *testing.T, g map[string]any) *fakeHost {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC) }
	h := newFakeHost(t)
	row := map[string]any{"closes_on": "2026-05-20", "closed": false, "closed_at": nil}
	for k, v := range g {
		row[k] = v
	}
	h.answer = func(c call) (string, error) {
		if c.sql == sqlLifeGallery {
			b, _ := json.Marshal(row)
			return string(b), nil
		}
		return "null", nil
	}
	return h
}

func lifePost(route, id, body string) (int, map[string]any) {
	return adminRequestNoT(lifeReq(route, id, body))
}

func adminRequestNoT(r sdk.HTTPRequest) (int, map[string]any) {
	res, _ := serve(r)
	var body map[string]any
	_ = json.Unmarshal([]byte(res.Body), &body)
	return res.Status, body
}

// TestLifecycleRefusals checks no user is 403 before any host call, bad ids 404, bad bodies 400.
func TestLifecycleRefusals(t *testing.T) {
	h := lifeFake(t, nil)
	for _, route := range lifeRoutes {
		if res, _ := serve(picksAdminReq("POST", "/admin/galleries/{id}/"+route, "3", nil)); res.Status != http.StatusForbidden {
			t.Errorf("%s no user = %d", route, res.Status)
		}
	}
	h.noCalls()
	for _, route := range lifeRoutes {
		if code, _ := lifePost(route, "x", `{}`); code != http.StatusNotFound {
			t.Errorf("%s bad id = %d", route, code)
		}
	}
	h.noCalls()
	for _, route := range []string{"extend", "reopen"} {
		for _, body := range []string{`{`, `{"other":"x"}`, `{"closes_on":5}`} {
			if code, _ := lifePost(route, "3", body); code != http.StatusBadRequest {
				t.Errorf("%s body %q = %d", route, body, code)
			}
		}
	}
	h.noCalls()
	h.answer = func(call) (string, error) { return "null", nil }
	for _, route := range lifeRoutes {
		if code, _ := lifePost(route, "3", `{}`); code != http.StatusNotFound {
			t.Errorf("%s unknown gallery = %d", route, code)
		}
	}
}

// TestLifecycleRules checks the state rules and date limits, and that a refusal writes nothing.
func TestLifecycleRules(t *testing.T) {
	cases := []struct {
		name, route, body string
		g                 map[string]any
		want              int
	}{
		{"extend closed", "extend", `{}`, map[string]any{"closed": true}, http.StatusConflict},
		{"extend never closes", "extend", `{}`, map[string]any{"closes_on": nil}, http.StatusUnprocessableEntity},
		{"extend past", "extend", `{"closes_on":"2026-04-30"}`, nil, http.StatusUnprocessableEntity},
		{"extend today", "extend", `{"closes_on":"2026-05-01"}`, nil, http.StatusUnprocessableEntity},
		{"extend junk", "extend", `{"closes_on":"soon"}`, nil, http.StatusUnprocessableEntity},
		{"extend too far", "extend", `{"closes_on":"2031-05-02"}`, nil, http.StatusUnprocessableEntity},
		{"reopen open", "reopen", `{}`, nil, http.StatusConflict},
		{"reopen past", "reopen", `{"closes_on":"2026-01-01"}`, map[string]any{"closed": true}, http.StatusUnprocessableEntity},
		{"reopen junk", "reopen", `{"closes_on":"2026-13-40"}`, map[string]any{"closed": true}, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		h := lifeFake(t, tc.g)
		if code, _ := lifePost(tc.route, "3", tc.body); code != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, code, tc.want)
		}
		if n := len(h.fnCalls("db.exec")); n != 0 {
			t.Errorf("%s wrote %d times", tc.name, n)
		}
	}
}

// TestLifecycleWrites checks the dates and arguments of each success (ISC-8).
func TestLifecycleWrites(t *testing.T) {
	cases := []struct {
		name, route, body string
		g                 map[string]any
		sql               string
		args              []any
		closesOn, status  string
	}{
		{"extend default", "extend", `{}`, nil, sqlExtend, []any{3.0, "2026-06-19", "2026-06-20T00:00:00Z"}, "2026-06-19", "open"},
		{"extend a past date by today", "extend", `{}`, map[string]any{"closes_on": "2026-04-01", "closed": false}, sqlExtend, []any{3.0, "2026-05-31", "2026-06-01T00:00:00Z"}, "2026-05-31", "open"},
		{"extend typed", "extend", `{"closes_on":"2026-08-01"}`, nil, sqlExtend, []any{3.0, "2026-08-01", "2026-08-02T00:00:00Z"}, "2026-08-01", "open"},
		{"extend never closing with a date", "extend", `{"closes_on":"2026-08-01"}`, map[string]any{"closes_on": nil}, sqlExtend, []any{3.0, "2026-08-01", "2026-08-02T00:00:00Z"}, "2026-08-01", "open"},
		{"close", "close", `{}`, nil, sqlClose, []any{3.0}, "2026-05-20", "closed"},
		{"close again", "close", ``, map[string]any{"closed": true}, sqlClose, []any{3.0}, "2026-05-20", "closed"},
		{"reopen default", "reopen", `{}`, map[string]any{"closed": true}, sqlLifeReopen, []any{3.0, "2026-05-31"}, "2026-05-31", "open"},
		{"reopen typed", "reopen", `{"closes_on":"2027-01-15"}`, map[string]any{"closed": true}, sqlLifeReopen, []any{3.0, "2027-01-15"}, "2027-01-15", "open"},
	}
	for _, tc := range cases {
		h := lifeFake(t, tc.g)
		code, body := lifePost(tc.route, "3", tc.body)
		if code != http.StatusOK || body["ok"] != true || body["closes_on"] != tc.closesOn || body["status"] != tc.status {
			t.Errorf("%s = %d %v", tc.name, code, body)
			continue
		}
		writes := h.fnCalls("db.exec")
		if len(writes) != 1 || writes[0].sql != tc.sql || len(writes[0].args) != len(tc.args) {
			t.Errorf("%s writes: %+v", tc.name, writes)
			continue
		}
		for i, a := range tc.args {
			if writes[0].args[i] != a {
				t.Errorf("%s arg %d = %v, want %v", tc.name, i, writes[0].args[i], a)
			}
		}
	}
}

// lifeReq is a lifecycle request of an editor.
func lifeReq(route, id, body string) sdk.HTTPRequest {
	r := picksAdminReq("POST", "/admin/galleries/{id}/"+route, id, asEditor)
	r.Body = body
	return r
}
