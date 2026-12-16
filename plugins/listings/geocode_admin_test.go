package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var geoOwner = &sdk.HTTPUser{Role: "owner"}

func geoPost(id string, user *sdk.HTTPUser, body string) sdk.HTTPResponse {
	res, _ := serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/geocode/{id}", PathValues: map[string]string{"id": id}, User: user, Body: body})
	return res
}

func TestGeocodeStateShape(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"geocoder":"geoapify","geocoder_key":"sekret-key","site_host":"example.test","office_address":"1 High St"}`
	h.kv[keyOfficePoint] = json.RawMessage(`{"lat":1,"lng":2}`)
	h.answer = func(call) (string, error) {
		return `{"queued":3,"waiting":1,"missed":2,"office_queued":false,"rows":[{"entity_id":"e1","name":"4 Orchard Row","state":"queued","attempts":0,"next_at":"2027-01-01T12:00:00Z"}]}`, nil
	}
	res, err := serve(adminRequest("/admin/geocode", &sdk.HTTPUser{Role: "editor"}))
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("%d %v", res.Status, err)
	}
	if strings.Contains(res.Body, "sekret-key") {
		t.Fatalf("the key is in the body: %s", res.Body)
	}
	var got struct {
		Geocoder string       `json:"geocoder"`
		KeySet   bool         `json:"key_set"`
		UAHost   string       `json:"ua_host"`
		Queued   int          `json:"queued"`
		Waiting  int          `json:"waiting"`
		Missed   int          `json:"missed"`
		Office   string       `json:"office"`
		Rows     []geocodeRow `json:"rows"`
	}
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Geocoder != "geoapify" || !got.KeySet || got.UAHost != "example.test" || got.Queued != 3 || got.Waiting != 1 ||
		got.Missed != 2 || got.Office != "ok" || len(got.Rows) != 1 || got.Rows[0].State != "queued" {
		t.Errorf("body %s", res.Body)
	}
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
		if strings.Contains(c.sql, "'latitude'") || strings.Contains(c.sql, "address,") {
			t.Errorf("state query selects coordinates or addresses: %.80q", c.sql)
		}
	}
}

func TestGeocodeStateUnavailable(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom"} }
	res, _ := serve(adminRequest("/admin/geocode", geoOwner))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "boom") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestOfficeState(t *testing.T) {
	newFakeHost(t)
	if got := officeState(settings{}, true); got != "none" {
		t.Errorf("no address: %s", got)
	}
	s := settings{OfficeAddress: "1 High St"}
	if got := officeState(s, true); got != "queued" {
		t.Errorf("queued: %s", got)
	}
}

func TestGeocodeQueueOne(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"schema_slugs":"listing"}`
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"id":"e1","schema_slug":"listing","status":"published","url":"https://shop.example.test/x","attributes":{"address_line":"1 High St","town":"Bath","postcode":"BA1 1AA"}}`, nil
	}
	res := geoPost("e1", geoOwner, "")
	if res.Status != http.StatusAccepted || res.Body != `{"queued":1}` {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	var del, ins bool
	for _, c := range h.dbCalls() {
		del = del || strings.HasPrefix(c.sql, "DELETE FROM lst_geocode WHERE")
		ins = ins || strings.HasPrefix(c.sql, "INSERT INTO lst_geocode_queue")
	}
	if !del || !ins {
		t.Errorf("miss deleted %v, queued %v", del, ins)
	}
}

func TestGeocodeQueueOneRefusals(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"schema_slugs":"listing"}`
	draft := `{"id":"e1","schema_slug":"listing","status":"draft","attributes":{}}`
	h.entities = func(string, map[string]any) (string, error) { return draft, nil }
	if res := geoPost("e1", geoOwner, ""); res.Status != http.StatusNotFound {
		t.Errorf("draft: %d", res.Status)
	}
	h.entities = func(string, map[string]any) (string, error) {
		return `{"id":"e1","schema_slug":"other","status":"published","attributes":{}}`, nil
	}
	if res := geoPost("e1", geoOwner, ""); res.Status != http.StatusNotFound {
		t.Errorf("other type: %d", res.Status)
	}
	h.entities = func(string, map[string]any) (string, error) {
		return `{"id":"e1","schema_slug":"listing","status":"published","attributes":{"town":"Bath","latitude":1,"longitude":2}}`, nil
	}
	if res := geoPost("e1", geoOwner, ""); res.Body != `{"queued":0}` {
		t.Errorf("manual pair: %s", res.Body)
	}
	for _, bad := range []string{"a/b", "x y", strings.Repeat("a", 65), "e;1"} {
		if res := geoPost(bad, geoOwner, ""); res.Status != http.StatusNotFound {
			t.Errorf("id %q: %d", bad, res.Status)
		}
	}
	if res := geoPost("e1", geoOwner, `{"x":1}`); res.Status != http.StatusBadRequest {
		t.Errorf("body: %d", res.Status)
	}
	if res := geoPost("e1", &sdk.HTTPUser{Role: "viewer"}, ""); res.Status != http.StatusForbidden {
		t.Errorf("role: %d", res.Status)
	}
	if res := geoPost("e1", nil, ""); res.Status != http.StatusForbidden {
		t.Errorf("no user: %d", res.Status)
	}
}

func TestGeocodeQueueOff(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"geocoder":"off"}`
	if res := geoPost("all", geoOwner, ""); res.Status != http.StatusConflict {
		t.Errorf("%d", res.Status)
	}
}

func TestGeocodeQueueAll(t *testing.T) {
	h := newFakeHost(t)
	good := normAddress("1 High St", "Bath", "BA1 1AA")
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT") {
			rows := []map[string]string{
				{"id": "e1", "hash": addressHash(good), "line": "1 High St", "town": "Bath", "postcode": "BA1 1AA"},
				{"id": "e2", "hash": "stale", "line": "2 High St", "town": "Bath", "postcode": ""},
			}
			b, _ := json.Marshal(rows)
			return string(b), nil
		}
		return "null", nil
	}
	res := geoPost("all", geoOwner, "")
	if res.Status != http.StatusAccepted || res.Body != `{"queued":1}` {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	var inserts int
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
		if strings.HasPrefix(c.sql, "INSERT INTO lst_geocode_queue") {
			inserts++
			if arg, _ := c.args[0].(string); !strings.Contains(arg, `"subject":"e1"`) || strings.Contains(arg, "e2") {
				t.Errorf("insert items %s", arg)
			}
		}
	}
	if inserts != 1 {
		t.Errorf("%d inserts, want one statement", inserts)
	}
	if len(h.entityCalls) != 0 {
		t.Errorf("queue all called entities: %d", len(h.entityCalls))
	}
}

// A manual lat/lng pair is never geocoded: such an entry must not count as
// queued, waiting or listed, and the drain must not pick it up.
func TestManualPairNeverShownOrDrainedAsQueued(t *testing.T) {
	for name, sql := range map[string]string{"state": geocodeStateSQL, "due": dueSQL} {
		if !strings.Contains(sql, notManualSQL) {
			t.Errorf("%s query does not skip manual pairs", name)
		}
	}
	if got := strings.Count(geocodeStateSQL, notManualSQL); got != 3 {
		t.Errorf("state query skips manual pairs %d times, want 3 (queued, waiting, rows)", got)
	}
	if !strings.Contains(queueAllSelectSQL, "(latitude IS NULL OR longitude IS NULL)") {
		t.Error("queue all selects entries with a manual pair")
	}
}
