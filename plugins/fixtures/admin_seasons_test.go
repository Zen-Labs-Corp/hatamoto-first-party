package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// hostCall is one recorded host call.
type hostCall struct {
	fn   string
	args map[string]any
}

// fakeHost records every call and answers with reply(fn, sql); logs are
// recorded too. It returns the recorded calls.
func fakeHost(reply func(fn, sql string, out any) error) *[]hostCall {
	calls := &[]hostCall{}
	callHost = func(fn string, args, out any) error {
		raw, _ := json.Marshal(args)
		m := map[string]any{}
		_ = json.Unmarshal(raw, &m)
		*calls = append(*calls, hostCall{fn, m})
		sql, _ := m["sql"].(string)
		return reply(fn, sql, out)
	}
	return calls
}

func jsonBodyReq(method, pattern, body string) sdk.HTTPRequest {
	r := adminReq(method, pattern, "editor")
	r.Headers = map[string]string{"content-type": "application/json"}
	r.Body = body
	return r
}

// dbCalls are the calls a handler made, without logs and without the tables
// cache bump that serve adds after a successful write.
func dbCalls(calls []hostCall) []hostCall {
	var out []hostCall
	for _, c := range calls {
		if c.fn != sdk.FnLog && c.args["sql"] != sqlCacheBump {
			out = append(out, c)
		}
	}
	return out
}

func TestSeasonValidation(t *testing.T) {
	long := strings.Repeat("x", 81)
	for name, body := range map[string]string{
		"empty name":  `{"name":"  "}`,
		"long name":   `{"name":"` + long + `"}`,
		"bad date":    `{"name":"A","starts_on":"15/08/2026"}`,
		"end<start":   `{"name":"A","starts_on":"2026-08-15","ends_on":"2026-08-14"}`,
		"unknown key": `{"name":"A","x":1}`,
	} {
		noHostCalls(t)
		resp, _ := serve(jsonBodyReq("POST", "/admin/seasons", body))
		if resp.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, resp.Status)
		}
	}
}

func TestSeasonCreateParametrised(t *testing.T) {
	calls := fakeHost(func(fn, _ string, out any) error {
		if fn == sdk.FnDBQuery {
			return json.Unmarshal([]byte(`{"rows":[[{"id":7}]]}`), out)
		}
		return nil
	})
	resp, _ := serve(jsonBodyReq("POST", "/admin/seasons", `{"name":"Autumn'; DROP TABLE x;--","starts_on":"2026-08-15"}`))
	if resp.Status != 200 || resp.Body != `{"id":7}` {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	db := dbCalls(*calls)
	if len(db) != 1 {
		t.Fatalf("%d calls", len(db))
	}
	if strings.Contains(db[0].args["sql"].(string), "DROP") {
		t.Fatal("name in SQL text")
	}
	args := db[0].args["args"].([]any)
	if args[0] != "Autumn'; DROP TABLE x;--" || args[1] != "2026-08-15" || args[2] != nil {
		t.Fatalf("args %v", args)
	}
}

func TestSeasonUpdateDeletingIs404(t *testing.T) {
	fakeHost(func(fn, _ string, out any) error {
		if fn == sdk.FnDBExec {
			return json.Unmarshal([]byte(`{"rows_affected":0}`), out)
		}
		return nil
	})
	resp, _ := serve(jsonBodyReq("POST", "/admin/seasons", `{"id":3,"name":"A"}`))
	if resp.Status != http.StatusNotFound {
		t.Fatalf("%d", resp.Status)
	}
}

func TestSeasonDBErrorHidesText(t *testing.T) {
	fakeHost(func(fn, _ string, _ any) error {
		if fn == sdk.FnLog {
			return nil
		}
		return errors.New("relation fx_seasons secret")
	})
	for _, r := range []sdk.HTTPRequest{
		jsonBodyReq("POST", "/admin/seasons", `{"name":"A"}`),
		jsonBodyReq("POST", "/admin/seasons", `{"id":2,"name":"A"}`),
		adminReq("GET", "/admin/seasons", "editor"),
	} {
		resp, _ := serve(r)
		if resp.Status != http.StatusServiceUnavailable || strings.Contains(resp.Body, "fx_") || strings.Contains(resp.Body, "secret") {
			t.Fatalf("%d %s", resp.Status, resp.Body)
		}
	}
}

func TestSeasonList(t *testing.T) {
	fakeHost(func(fn, _ string, out any) error {
		return json.Unmarshal([]byte(`{"rows":[[{"seasons":[{"id":2,"name":"B"}]}]]}`), out)
	})
	resp, _ := serve(adminReq("GET", "/admin/seasons", "editor"))
	if resp.Status != 200 || !strings.Contains(resp.Body, `"seasons"`) {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
}
