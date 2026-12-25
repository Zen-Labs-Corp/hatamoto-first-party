package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// deliveryRig answers the delivery SQL from one run whose state the ops change.
type deliveryRig struct {
	h       *fakeHost
	state   string
	created []any
	total   int // the count the run answers
	exec    []string
}

func useDeliveryHost(t *testing.T) *deliveryRig {
	h, _ := site(t)
	g := &deliveryRig{h: h, state: runOpen}
	one := func(v any) func([]any) (string, int64, error) {
		return func([]any) (string, int64, error) { return mustJSON(v), 0, nil }
	}
	h.db[sqlDeliveryTiers] = one([]deliveryTier{{ID: 1, Slug: "box", Name: "Box"}})
	h.db[sqlListRuns] = one([]runRow{{ID: 7, Tier: 1, TierName: "Box", Name: "Spring", Date: "2027-04-10", State: runOpen, ToSend: 2}})
	h.db[sqlRunByID] = func(a []any) (string, int64, error) {
		if a[0] != float64(7) {
			return "[]", 0, nil
		}
		return mustJSON([]runHead{{ID: 7, Tier: 1, TierName: "Box", Name: "Spring", Date: "2027-04-10", State: g.state}}), 0, nil
	}
	h.db[sqlDeliveryRunState] = func(a []any) (string, int64, error) {
		if a[0] != float64(7) {
			return "[]", 0, nil
		}
		return `[{"state":"` + g.state + `"}]`, 0, nil
	}
	h.db[sqlRunItems] = one([]runItem{
		{Member: 1, Name: "Ada", Method: "delivery", State: itemToSend, Line1: "1 High St", Country: "GB"},
		{Member: 2, Name: "b***@example.com", Method: "pickup", State: itemToCollect},
		{Member: 3, Name: "Cy", Method: "delivery", State: itemProblem, Reason: reasonNoAddress},
	})
	g.total = 3
	h.db[sqlRunCounts] = func([]any) (string, int64, error) {
		return mustJSON(runCounts{ToSend: 1, ToCollect: 1, Problem: 1, Total: g.total}), 0, nil
	}
	h.db[sqlTierByID] = func(a []any) (string, int64, error) {
		switch a[0] {
		case float64(1):
			return mustJSON([]tier{{ID: 1, Slug: "box", Name: "Box", IncludesDelivery: true, PerksCode: "SECRET", Monthly: ptr(int64(900))}}), 0, nil
		case float64(2):
			return mustJSON([]tier{{ID: 2, Slug: "plain", Name: "Plain"}}), 0, nil
		}
		return "[]", 0, nil
	}
	h.db[sqlInsertRun] = func(a []any) (string, int64, error) {
		g.created = a
		return `[{"id":7}]`, 0, nil
	}
	h.db[sqlRefreshRun] = func([]any) (string, int64, error) { g.exec = append(g.exec, "refresh"); return "", 1, nil }
	h.db[sqlSetRunState] = func(a []any) (string, int64, error) {
		g.state, _ = a[1].(string)
		g.exec = append(g.exec, "state "+g.state)
		return "", 1, nil
	}
	return g
}

func ptr[T any](v T) *T { return &v }

func deliveryPost(t *testing.T, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminCall(t, http.MethodPost, "/admin/members", nil, user, map[string][]string{"view": {"deliveries"}}, body)
}

func TestDeliveriesViewRolesAndPrivacy(t *testing.T) {
	useDeliveryHost(t)
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		code, body := adminGet(t, "/admin/members", u, map[string][]string{"view": {"deliveries"}})
		if code != 200 || len(body["runs"].([]any)) != 1 || len(body["tiers"].([]any)) != 1 {
			t.Fatalf("list as %v: %d %v", u.Role, code, body)
		}
		code, body = adminGet(t, "/admin/members", u, map[string][]string{"view": {"deliveries"}, "run": {"7"}})
		counts, _ := body["counts"].(map[string]any)
		if code != 200 || counts["to_send"] != float64(1) || counts["problem"] != float64(1) || counts["to_collect"] != float64(1) || len(body["items"].([]any)) != 3 {
			t.Fatalf("run as %v: %d %v", u.Role, code, body)
		}
		raw, _ := json.Marshal(body)
		if s := string(raw); strings.Contains(s, "SECRET") || strings.Contains(s, "amount") || strings.Contains(s, "perks") {
			t.Fatalf("money or perks in the view: %s", s)
		}
	}
	for _, u := range []*sdk.HTTPUser{asViewer, nil} {
		if code, _ := adminGet(t, "/admin/members", u, map[string][]string{"view": {"deliveries"}}); code != 403 {
			t.Errorf("view for %+v: %d", u, code)
		}
		if code, _ := deliveryPost(t, u, `{"op":"close","run":7}`); code != 403 {
			t.Errorf("post for %+v: %d", u, code)
		}
	}
	if code, _ := adminGet(t, "/admin/members", asEditor, map[string][]string{"view": {"deliveries"}, "run": {"x"}}); code != 400 {
		t.Errorf("bad run: %d", code)
	}
	if code, _ := adminGet(t, "/admin/members", asEditor, map[string][]string{"view": {"deliveries"}, "run": {"99"}}); code != 404 {
		t.Errorf("unknown run: %d", code)
	}
}

// A repeated create (the statement hit the unique key) answers the existing run.
func TestDeliveriesCreateRepeat(t *testing.T) {
	g := useDeliveryHost(t)
	var byKey []any
	g.h.db[sqlInsertRun] = func([]any) (string, int64, error) { return "[]", 0, nil }
	g.h.db[sqlRunByKey] = func(a []any) (string, int64, error) { byKey = a; return `[{"id":4}]`, 0, nil }
	code, body := deliveryPost(t, asEditor, `{"op":"create","tier":1,"name":"Spring","date":"2027-04-10"}`)
	if code != 200 || body["id"] != float64(4) || byKey[0] != float64(1) || byKey[1] != "2027-04-10" || byKey[2] != "Spring" {
		t.Fatalf("%d %v %v", code, body, byKey)
	}
	if len(g.exec) != 0 {
		t.Errorf("the existing run was snapshotted again: %v", g.exec)
	}
	for _, want := range []string{"ON CONFLICT (tier, date, name) DO NOTHING"} {
		if !strings.Contains(sqlInsertRun, want) {
			t.Errorf("insert lacks %q", want)
		}
	}
	js, err := os.ReadFile("ui/deliveries.js")
	if err != nil || !strings.Contains(string(js), "create.disabled = true") {
		t.Errorf("the Create button stays enabled while the request runs: %v", err)
	}
}

func TestDeliveriesCreate(t *testing.T) {
	g := useDeliveryHost(t)
	for _, c := range []struct {
		body string
		want int
	}{
		{`{"op":"create","tier":1,"name":"","date":"2027-04-10"}`, 400},
		{`{"op":"create","tier":1,"name":"Spring","date":"10/04/2027"}`, 400},
		{`{"op":"create","tier":2,"name":"Spring","date":"2027-04-10"}`, 400}, // no delivery or pickup
		{`{"op":"create","tier":9,"name":"Spring","date":"2027-04-10"}`, 404},
		{`{"op":"create","tier":1,"name":"Spring","date":"2027-04-10","extra":1}`, 400},
	} {
		if code, _ := deliveryPost(t, asEditor, c.body); code != c.want {
			t.Errorf("%s: %d, want %d", c.body, code, c.want)
		}
	}
	if g.created != nil {
		t.Fatal("a refused request created a run")
	}
	code, body := deliveryPost(t, asEditor, `{"op":"create","tier":1,"name":"Spring","date":"2027-04-10"}`)
	if code != 200 || body["id"] != float64(7) || g.created[0] != float64(1) || g.created[1] != "Spring" || g.created[2] != "2027-04-10" {
		t.Fatalf("%d %v %v", code, body, g.created)
	}
	if len(g.exec) != 1 || g.exec[0] != "refresh" {
		t.Fatalf("snapshot not taken: %v", g.exec)
	}
}

func TestDeliveriesCloseRefreshReopen(t *testing.T) {
	g := useDeliveryHost(t)
	if code, _ := deliveryPost(t, asOwner, `{"op":"refresh","run":7}`); code != 200 {
		t.Fatalf("refresh open: %d", code)
	}
	if code, _ := deliveryPost(t, asOwner, `{"op":"close","run":7}`); code != 200 || g.state != runClosed {
		t.Fatalf("close: %d %s", code, g.state)
	}
	n := len(g.exec)
	code, body := deliveryPost(t, asOwner, `{"op":"refresh","run":7}`)
	if code != 409 || body["error"] != "This run is closed." || len(g.exec) != n {
		t.Fatalf("refresh closed: %d %v", code, body)
	}
	if code, _ := deliveryPost(t, asOwner, `{"op":"reopen","run":7}`); code != 200 || g.state != runOpen {
		t.Fatalf("reopen: %d %s", code, g.state)
	}
	if code, _ := deliveryPost(t, asOwner, `{"op":"refresh","run":7}`); code != 200 {
		t.Fatalf("refresh reopened: %d", code)
	}
	if code, _ := deliveryPost(t, asOwner, `{"op":"close","run":8}`); code != 404 {
		t.Fatalf("unknown run: %d", code)
	}
	if code, _ := deliveryPost(t, asOwner, `{"op":"refresh"}`); code != 400 {
		t.Fatalf("no run: %d", code)
	}
	if code, body := deliveryPost(t, asOwner, `{"op":"nope","run":7}`); code != 400 || body["error"] != "bad op" {
		t.Fatalf("unknown op: %d %v", code, body)
	}
}

func TestDeliveriesHostErrorHidesText(t *testing.T) {
	h := useDeliveryHost(t).h
	h.db[sqlListRuns] = func([]any) (string, int64, error) {
		return "", 0, errors.New("pq: relation secret_table does not exist")
	}
	code, body := adminGet(t, "/admin/members", asOwner, map[string][]string{"view": {"deliveries"}})
	if code != 503 || strings.Contains(mustJSON(body), "secret_table") {
		t.Fatalf("%d %v", code, body)
	}
}

func TestDeliveriesPostWithoutViewStillAddsMember(t *testing.T) {
	site(t)
	// No view key: the body goes to add-member, which refuses the empty address, not the delivery handler.
	code, body := adminPost(t, "/admin/members", nil, asOwner, `{"op":"close","run":7}`)
	if code != 400 {
		t.Fatalf("%d %v", code, body)
	}
}
