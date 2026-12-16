package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// probeKind registers a test-only kind whose save echoes the body's id.
func probeKind(t *testing.T) {
	t.Helper()
	setupKindRoute("probe", setupKind{
		table: "tb_probe",
		list:  `SELECT COALESCE(jsonb_agg(p), '[]'::jsonb) FROM (SELECT * FROM tb_probe LIMIT $1) p`,
		limit: 2,
		save: func(r sdk.HTTPRequest) (string, []any, string) {
			var in struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			}
			if !decodeBody(r, &in) || in.ID < 0 || in.ID > maxID {
				return "", nil, "bad request"
			}
			if !validText(in.Name, 10) {
				return "", nil, "the name is 1 to 10 characters"
			}
			return `SELECT jsonb_build_object('id', $1::bigint)`, []any{in.ID}, ""
		},
		errs: []errRule{{"tb_probe_name_key", http.StatusConflict, "that name is already used"}},
	})
	t.Cleanup(func() { delete(setupKinds, "probe") })
}

func dbErr(msg string) error {
	return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: " + msg}
}

func TestSetupUnknownKind(t *testing.T) {
	h := newFakeHost(t)
	probeKind(t)
	for _, kind := range []string{"spaces", "x", ""} {
		pv := map[string]string{"kind": kind, "id": "1"}
		for _, pat := range []string{"/admin/setup/{kind}", "/admin/setup/{kind}/{id}/delete"} {
			if code, _ := adminPost(t, pat, pv, asOwner, `{}`); code != http.StatusNotFound {
				t.Errorf("POST %s kind %q: %d", pat, kind, code)
			}
		}
		res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/setup/{kind}", PathValues: pv, User: asOwner})
		if res.Status != http.StatusNotFound {
			t.Errorf("GET kind %q: %d", kind, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls for an unknown kind: %v", h.calls)
	}
}

func TestSetupAccess(t *testing.T) {
	h := newFakeHost(t)
	probeKind(t)
	pv := map[string]string{"kind": "probe", "id": "1"}
	for _, rt := range []struct{ method, pattern string }{
		{"GET", "/admin/status"}, {"GET", "/admin/setup/{kind}"},
		{"POST", "/admin/setup/{kind}"}, {"POST", "/admin/setup/{kind}/{id}/delete"},
	} {
		res, _ := serve(sdk.HTTPRequest{Method: rt.method, Pattern: rt.pattern, PathValues: pv, User: nil, Body: `{}`})
		if res.Status != http.StatusForbidden {
			t.Errorf("%s %s without a user: %d", rt.method, rt.pattern, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls without a user: %v", h.calls)
	}
	h.answer = func(call) (string, error) { return `{"services":0,"areas":0,"tables":0,"combos":0,"closures":0}`, nil }
	if code, _ := adminGet(t, "/admin/status", asEditor, nil); code != http.StatusOK {
		t.Errorf("status as editor: %d", code)
	}
	h.answer = func(call) (string, error) { return `[]`, nil }
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/setup/{kind}", PathValues: pv, User: asEditor})
	if res.Status != http.StatusOK {
		t.Errorf("list as editor: %d", res.Status)
	}
}

func TestSetupList(t *testing.T) {
	h := newFakeHost(t)
	probeKind(t)
	get := func() (int, map[string]any) {
		res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/setup/{kind}", PathValues: map[string]string{"kind": "probe"}, User: asOwner})
		var body map[string]any
		_ = jsonInto(res.Body, &body)
		return res.Status, body
	}
	h.answer = func(call) (string, error) { return "null", nil }
	code, body := get()
	if rows, ok := body["rows"].([]any); code != 200 || !ok || len(rows) != 0 {
		t.Errorf("empty list = %d %v, want rows []", code, body)
	}
	h.answer = func(call) (string, error) { return `[{"id":1,"name":"a"}]`, nil }
	if _, body = get(); len(body["rows"].([]any)) != 1 {
		t.Errorf("list = %v", body)
	}
	// one row more than the limit is read: the list is cut and says so
	h.answer = func(call) (string, error) { return `[{"id":1},{"id":2},{"id":3}]`, nil }
	if _, body = get(); len(body["rows"].([]any)) != 2 || body["truncated"] != true {
		t.Errorf("cut list = %v, want 2 rows and truncated", body)
	}
	if last := h.calls[len(h.calls)-1]; !reflect.DeepEqual(last.args, []any{3}) {
		t.Errorf("list args = %#v, want [3] (limit+1)", last.args)
	}
	if _, body = get(); body["truncated"] != true {
		t.Errorf("truncated = %v", body["truncated"])
	}
	h.answer = func(call) (string, error) { return `[{"id":1},{"id":2}]`, nil }
	if _, body = get(); len(body["rows"].([]any)) != 2 || body["truncated"] != false {
		t.Errorf("full list = %v, want 2 rows and not truncated", body)
	}
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "dial tcp SECRETHOST"}
	}
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/setup/{kind}", PathValues: map[string]string{"kind": "probe"}, User: asOwner})
	if res.Status != http.StatusServiceUnavailable || res.Body != `{"error":"unavailable","ok":false}` {
		t.Errorf("list error = %d %q", res.Status, res.Body)
	}
}

func TestSetupSaveRejectsBeforeSQL(t *testing.T) {
	h := newFakeHost(t)
	probeKind(t)
	pv := map[string]string{"kind": "probe"}
	for name, body := range map[string]string{
		"too big":       `{"name":"a"}` + strings.Repeat(" ", maxBodyBytes),
		"unknown key":   `{"name":"a","extra":1}`,
		"trailing data": `{"name":"a"} {}`,
		"empty name":    `{"name":""}`,
		"negative id":   `{"id":-1,"name":"a"}`,
	} {
		if code, _ := adminPost(t, "/admin/setup/{kind}", pv, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls for a refused body: %v", h.calls)
	}
}

func TestSetupSave(t *testing.T) {
	h := newFakeHost(t)
	probeKind(t)
	pv := map[string]string{"kind": "probe"}
	h.answer = func(call) (string, error) { return `{"id":7}`, nil }
	code, body := adminPost(t, "/admin/setup/{kind}", pv, asOwner, `{"id":7,"name":"a"}`)
	if code != 200 || body["id"] != 7.0 || body["ok"] != true {
		t.Errorf("save = %d %v", code, body)
	}
	h.answer = func(call) (string, error) { return `{"id":null}`, nil }
	if code, _ = adminPost(t, "/admin/setup/{kind}", pv, asOwner, `{"id":9,"name":"a"}`); code != http.StatusNotFound {
		t.Errorf("save of a missing row = %d, want 404", code)
	}
}

func TestSetupSaveErrors(t *testing.T) {
	h := newFakeHost(t)
	probeKind(t)
	pv := map[string]string{"kind": "probe"}
	for _, tc := range []struct {
		name string
		err  error
		code int
		body string
	}{
		{"named", dbErr(`duplicate key value violates unique constraint "tb_probe_name_key"`), 409, "that name is already used"},
		{"check", dbErr(`new row violates check constraint "x_chk"`), 400, "check the values"},
		{"foreign key", dbErr(`violates foreign key constraint "x_fk"`), 400, "unknown reference"},
		{"unavailable", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "dial tcp SECRETHOST"}, 503, "unavailable"},
		{"other", dbErr("syntax error near SECRETSQL"), 503, "unavailable"},
	} {
		h.answer = func(call) (string, error) { return "", tc.err }
		res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/admin/setup/{kind}", PathValues: pv, User: asOwner, Body: `{"name":"a"}`})
		if res.Status != tc.code || !strings.Contains(res.Body, `"`+tc.body+`"`) || strings.Contains(res.Body, "SECRET") {
			t.Errorf("%s: %d %q", tc.name, res.Status, res.Body)
		}
		if tc.code == 503 && res.Body != `{"error":"unavailable","ok":false}` {
			t.Errorf("%s: body %q is not the fixed unavailable answer", tc.name, res.Body)
		}
	}
}

func TestSetupDelete(t *testing.T) {
	h := newFakeHost(t)
	probeKind(t)
	del := func(id string) (int, map[string]any) {
		return adminPost(t, "/admin/setup/{kind}/{id}/delete", map[string]string{"kind": "probe", "id": id}, asOwner, "")
	}
	for _, id := range []string{"0", "x", "-1"} {
		if code, _ := del(id); code != http.StatusNotFound {
			t.Errorf("delete %q = %d, want 404", id, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls for a bad id: %v", h.calls)
	}
	h.answer = func(call) (string, error) { return `{"deleted":false}`, nil }
	if code, _ := del("3"); code != http.StatusNotFound {
		t.Errorf("delete of a missing row = %d", code)
	}
	h.answer = func(call) (string, error) { return "", dbErr(`violates foreign key constraint "x_fk" SECRET`) }
	if code, body := del("3"); code != http.StatusConflict || strings.Contains(body["error"].(string), "SECRET") {
		t.Errorf("delete in use = %d %v", code, body)
	}
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "x"} }
	if code, _ := del("3"); code != http.StatusServiceUnavailable {
		t.Errorf("delete on a host error = %d", code)
	}
	h.answer = func(call) (string, error) { return `{"deleted":true}`, nil }
	if code, body := del("3"); code != 200 || body["ok"] != true {
		t.Errorf("delete = %d %v", code, body)
	}
}

func TestStatus(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"services":2,"areas":1,"tables":5,"combos":0,"closures":3}`, nil
	}
	h.settings = `{"walkin_default_pct":15}`
	code, body := adminGet(t, "/admin/status", asEditor, nil)
	counts, _ := body["counts"].(map[string]any)
	if code != 200 || body["role"] != "editor" || counts["tables"] != 5.0 || counts["closures"] != 3.0 || body["walkin_default_pct"] != 15.0 {
		t.Errorf("status = %d %v", code, body)
	}
	for _, bad := range []string{`{"walkin_default_pct":101}`, `{"walkin_default_pct":-1}`, `{"walkin_default_pct":"x"}`, `{"walkin_default_pct":1.5}`} {
		h.settings = bad
		if _, body = adminGet(t, "/admin/status", asOwner, nil); body["walkin_default_pct"] != 0.0 {
			t.Errorf("%s -> %v, want 0", bad, body["walkin_default_pct"])
		}
	}
}

func TestStatusFailures(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrCapabilityDenied, Message: "SECRET"}
	}
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/status", User: asOwner})
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "SECRET") {
		t.Errorf("status on a database error = %d %q", res.Status, res.Body)
	}
}

func TestSetupSQLPassesGuard(t *testing.T) {
	h := newFakeHost(t)
	probeKind(t)
	h.answer = func(call) (string, error) { return `{"deleted":true,"id":1}`, nil }
	adminGet(t, "/admin/status", asOwner, nil)
	adminPost(t, "/admin/setup/{kind}", map[string]string{"kind": "probe"}, asOwner, `{"name":"a"}`)
	adminPost(t, "/admin/setup/{kind}/{id}/delete", map[string]string{"kind": "probe", "id": "1"}, asOwner, "")
	if len(h.calls) < 3 {
		t.Fatalf("only %d db calls recorded", len(h.calls))
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

// Surrounding whitespace is dropped before validation and storage, so "Lunch "
// is the same name as "Lunch" and a blank name is refused.
func TestNamesTrimmed(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":1}`, nil }
	for name, tc := range map[string]struct {
		kind, body string
		arg        int
	}{
		"service": {"services", strings.Replace(validService, `"Dinner"`, `"  Dinner\t"`, 1), 0},
		"area":    {"areas", `{"name":" Inside ","code":"inside"}`, 0},
		"table":   {"tables", `{"label":" T1 ","area_id":1,"min_seats":2,"max_seats":4}`, 0},
		"closure": {"closures", `{"first_day":"2026-12-24","last_day":"2026-12-24","reason":" Holiday \n"}`, 3},
	} {
		h.calls = nil
		if code, body := postKind(t, tc.kind, tc.body); code != 200 {
			t.Fatalf("%s: %d %v", name, code, body)
		}
		got, _ := h.calls[0].args[tc.arg].(string)
		if got == "" || got != strings.TrimSpace(got) {
			t.Errorf("%s: stored %q, want it trimmed", name, got)
		}
	}
	for name, tc := range map[string]struct{ kind, body string }{
		"service": {"services", strings.Replace(validService, `"Dinner"`, `"   "`, 1)},
		"area":    {"areas", `{"name":"  ","code":"inside"}`},
		"table":   {"tables", `{"label":" ","area_id":1,"min_seats":2,"max_seats":4}`},
	} {
		if code, _ := postKind(t, tc.kind, tc.body); code != http.StatusBadRequest {
			t.Errorf("blank %s = %d, want 400", name, code)
		}
	}
}

// The payments block counts online rules and experiences and says whether the
// Stripe keys work; the keys themselves never appear in the answer.
func TestStatusPaymentsBlock(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "tb_payment_rules") {
			return `{"rules":2,"experiences":1}`, nil
		}
		return `{"services":2}`, nil
	}
	for name, tc := range map[string]struct {
		settings          string
		ready, test       bool
		currency          string
		exp               float64
		wantRules, wantEx float64
	}{
		"test keys":  {`{"currency":"CHF","stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`, true, true, "CHF", 2, 2, 1},
		"live keys":  {`{"currency":"JPY","stripe_secret_key":"sk_live_abcdefghij12","stripe_webhook_secret":"` + testStripeSecret + `"}`, true, false, "JPY", 0, 2, 1},
		"no keys":    {`{"currency":"KWD"}`, false, false, "KWD", 3, 2, 1},
		"bad value":  {`{"currency":"euro","stripe_secret_key":"sk_test_x"}`, false, false, "EUR", 2, 2, 1},
		"no setting": {`{}`, false, false, "EUR", 2, 2, 1},
	} {
		h.settings = tc.settings
		res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/status", User: asEditor})
		if res.Status != 200 {
			t.Fatalf("%s: status %d", name, res.Status)
		}
		for _, secret := range []string{testStripeKey, testStripeSecret, "sk_live_", "whsec_", "stripe_secret"} {
			if strings.Contains(res.Body, secret) {
				t.Errorf("%s: the answer holds %q", name, secret)
			}
		}
		var out struct {
			Currency string         `json:"currency"`
			Exp      float64        `json:"currency_exp"`
			Payments map[string]any `json:"payments"`
		}
		if err := jsonInto(res.Body, &out); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"rules": tc.wantRules, "experiences": tc.wantEx, "keys_ready": tc.ready, "test_mode": tc.test}
		if out.Currency != tc.currency || out.Exp != tc.exp || !reflect.DeepEqual(out.Payments, want) {
			t.Errorf("%s: %+v, want %s %v %v", name, out, tc.currency, tc.exp, want)
		}
	}
	// A failing count never fails the page.
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "tb_payment_rules") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "SECRET"}
		}
		return `{"services":2}`, nil
	}
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/status", User: asEditor})
	if res.Status != 200 || strings.Contains(res.Body, "SECRET") || !strings.Contains(res.Body, `"rules":0`) {
		t.Errorf("status with failing counts = %d %q", res.Status, res.Body)
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}
