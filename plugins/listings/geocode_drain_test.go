package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const geoTestKey = "sekret-key-123"

// drainHost is a fake host for the drain: due rows come from rows, the clock
// moves with sleep and with every fetch.
type drainHost struct {
	*fakeHost
	rows    []queued
	cached  map[string]string // address hash -> cachedPoint answer
	fetches []map[string]any
	sleeps  []time.Duration
	clock   time.Time
	status  func(n int) int
	body    string
	fetchOK func() error
}

func newDrainHost(t *testing.T, geocoder string, rows ...queued) *drainHost {
	h := &drainHost{fakeHost: newFakeHost(t), rows: rows, cached: map[string]string{}, clock: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC),
		status: func(int) int { return 200 }, body: `[{"lat":"51.5","lon":"-0.12"}]`}
	h.settings = `{"geocoder":"` + geocoder + `","geocoder_key":"` + geoTestKey + `","site_host":"site.test"}`
	origNow, origSleep := now, sleep
	now = func() time.Time { return h.clock }
	sleep = func(d time.Duration) { h.sleeps = append(h.sleeps, d); h.clock = h.clock.Add(d) }
	t.Cleanup(func() { now, sleep = origNow, origSleep })
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_geocode_queue WHERE next_at"):
			limit, _ := c.args[0].(int)
			rs := h.rows
			if len(rs) > limit {
				rs = rs[:limit]
			}
			b, _ := json.Marshal(rs)
			return string(b), nil
		case strings.Contains(c.sql, "jsonb_build_object('lat', latitude"):
			if v, ok := h.cached[c.args[0].(string)]; ok {
				return v, nil
			}
			return "", errNoRows
		}
		return "null", nil
	}
	h.fetch = func(a map[string]any) (map[string]any, error) {
		h.fetches = append(h.fetches, a)
		h.clock = h.clock.Add(200 * time.Millisecond)
		if h.fetchOK != nil {
			if err := h.fetchOK(); err != nil {
				return nil, err
			}
		}
		return map[string]any{"status": h.status(len(h.fetches)), "body": h.body}, nil
	}
	return h
}

func row(n int) queued {
	addr := fmt.Sprintf("%d high st, bath", n)
	return queued{Subject: fmt.Sprintf("e%d", n), AddressHash: addressHash(addr), Address: addr, UAHost: "example.test"}
}

func (h *drainHost) sqls(prefix string) []call {
	var out []call
	for _, c := range h.calls {
		if strings.HasPrefix(strings.TrimSpace(c.sql), prefix) {
			out = append(out, c)
		}
	}
	return out
}

func run(t *testing.T) {
	t.Helper()
	if err := onGeocode(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
}

func TestDrainPacesAndCapsRequests(t *testing.T) {
	var rows []queued
	for i := 1; i <= 20; i++ {
		rows = append(rows, row(i))
	}
	h := newDrainHost(t, "nominatim", rows...)
	run(t)
	if len(h.fetches) != drainMax {
		t.Fatalf("fetches = %d, want %d", len(h.fetches), drainMax)
	}
	if len(h.sleeps) != drainMax-1 {
		t.Fatalf("sleeps = %v", h.sleeps)
	}
	for _, d := range h.sleeps {
		if d < drainGap-200*time.Millisecond || d > drainGap {
			t.Errorf("sleep %v", d)
		}
	}
	// the gap between two request starts is at least 1.1 s on the fake clock
	if h.clock.Sub(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)) < time.Duration(drainMax-1)*drainGap {
		t.Errorf("clock moved %v", h.clock)
	}
	if n := len(h.sqls("DELETE FROM lst_geocode_queue")); n != drainMax {
		t.Errorf("deleted %d rows", n)
	}
	if len(h.logs) != 1 || h.logs[0] != "listings: geocoded 6, waiting 0" {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestDrainStopsAtBudget(t *testing.T) {
	h := newDrainHost(t, "nominatim", row(1), row(2), row(3))
	h.fetchOK = func() error { h.clock = h.clock.Add(4 * time.Second); return nil }
	run(t)
	if len(h.fetches) != 2 {
		t.Fatalf("fetches = %d", len(h.fetches))
	}
	for _, f := range h.fetches {
		if ms := f["timeout_ms"].(int); ms < 1 || ms > fetchMaxMS {
			t.Errorf("timeout_ms = %d", ms)
		}
	}
}

func TestDrainWaitsForThePreviousRun(t *testing.T) {
	h := newDrainHost(t, "nominatim", row(1))
	h.kv[keyGeocodeLast] = json.RawMessage(`"2027-01-01T11:59:59.800Z"`) // 200 ms ago
	run(t)
	if len(h.sleeps) != 1 || h.sleeps[0] != 900*time.Millisecond {
		t.Errorf("sleeps = %v", h.sleeps)
	}
	if len(h.kvSets) != 1 || h.kvSets[0] != keyGeocodeLast {
		t.Errorf("kv sets = %v", h.kvSets)
	}
}

func TestDrainCacheHitSkipsFetch(t *testing.T) {
	r := row(1)
	h := newDrainHost(t, "nominatim", r)
	h.cached[r.AddressHash] = `{"lat":51.5,"lng":-0.1}`
	run(t)
	if len(h.fetches) != 0 || len(h.sqls("DELETE FROM lst_geocode_queue")) != 1 {
		t.Errorf("fetches %d calls %+v", len(h.fetches), h.calls)
	}
}

func TestDrainStoresHitAndMiss(t *testing.T) {
	h := newDrainHost(t, "nominatim", row(1))
	run(t)
	ins := h.sqls("INSERT INTO lst_geocode ")
	if len(ins) != 1 {
		t.Fatalf("calls = %+v", h.calls)
	}
	a := ins[0].args
	if a[0] != row(1).AddressHash || *(a[1].(*float64)) != 51.5 || *(a[2].(*float64)) != -0.12 || a[3] != "nominatim" {
		t.Errorf("args = %v", a)
	}
	if h.fetches[0]["method"] != "GET" || !strings.HasPrefix(h.fetches[0]["url"].(string), "https://nominatim.openstreetmap.org/") {
		t.Errorf("fetch = %v", h.fetches[0])
	}

	h = newDrainHost(t, "nominatim", row(1))
	h.body = `[]`
	run(t)
	ins = h.sqls("INSERT INTO lst_geocode ")
	if len(ins) != 1 || ins[0].args[1].(*float64) != nil || ins[0].args[2].(*float64) != nil {
		t.Fatalf("miss calls = %+v", h.calls)
	}
	if len(h.sqls("DELETE FROM lst_geocode_queue")) != 1 {
		t.Error("miss left the row")
	}
}

func TestDrain429EndsTheTick(t *testing.T) {
	h := newDrainHost(t, "nominatim", row(1), row(2), row(3))
	h.status = func(int) int { return 429 }
	run(t)
	if len(h.fetches) != 1 || len(h.sqls("UPDATE lst_geocode_queue SET next_at")) != 1 || len(h.sqls("DELETE")) != 0 {
		t.Errorf("fetches %d calls %+v", len(h.fetches), h.calls)
	}
}

func TestDrain500BacksOffThenMisses(t *testing.T) {
	h := newDrainHost(t, "nominatim", row(1))
	h.status = func(int) int { return 500 }
	run(t)
	up := h.sqls("UPDATE lst_geocode_queue SET attempts")
	if len(up) != 1 || !strings.Contains(up[0].sql, "least(interval '5 minutes'") || len(h.sqls("INSERT INTO lst_geocode ")) != 0 {
		t.Fatalf("calls = %+v", h.calls)
	}

	last := row(1)
	last.Attempts = maxAttempts - 1
	h = newDrainHost(t, "nominatim", last)
	h.status = func(int) int { return 500 }
	run(t)
	ins := h.sqls("INSERT INTO lst_geocode ")
	if len(ins) != 1 || ins[0].args[1].(*float64) != nil || len(h.sqls("DELETE FROM lst_geocode_queue")) != 1 {
		t.Fatalf("calls = %+v", h.calls)
	}
}

func TestDrainHostErrorBacksOff(t *testing.T) {
	h := newDrainHost(t, "nominatim", row(1))
	h.fetchOK = func() error { return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "timeout"} }
	run(t)
	if len(h.sqls("UPDATE lst_geocode_queue SET attempts")) != 1 {
		t.Errorf("calls = %+v", h.calls)
	}
}

func TestDrainKeyedProviderWithoutKeyWaits(t *testing.T) {
	h := newDrainHost(t, "maptiler", row(1))
	h.settings = `{"geocoder":"maptiler"}`
	run(t)
	if len(h.fetches) != 0 || len(h.sqls("DELETE")) != 0 || len(h.sqls("UPDATE")) != 1 {
		t.Errorf("fetches %d calls %+v", len(h.fetches), h.calls)
	}
}

func TestDrainRowWithoutHostUsesSavedUAHost(t *testing.T) {
	r := row(1)
	r.UAHost = ""
	h := newDrainHost(t, "nominatim", r)
	h.settings = `{"geocoder":"nominatim"}`
	h.kv["ua_host"] = json.RawMessage(`"saved.test"`)
	run(t)
	if len(h.fetches) != 1 || !strings.Contains(h.fetches[0]["headers"].(map[string]string)["User-Agent"], "saved.test") {
		t.Errorf("fetches = %v", h.fetches)
	}
}

func TestDrainUnsendableRowStepsAside(t *testing.T) {
	r := row(1)
	r.UAHost = ""
	h := newDrainHost(t, "nominatim", r)
	h.settings = `{"geocoder":"nominatim"}`
	run(t)
	if len(h.fetches) != 0 || len(h.sqls("UPDATE lst_geocode_queue SET next_at")) != 1 {
		t.Errorf("fetches %d calls %+v", len(h.fetches), h.calls)
	}
}

func TestDrainRowWithoutHostUsesSiteHost(t *testing.T) {
	r := row(1)
	r.UAHost = ""
	h := newDrainHost(t, "nominatim", r)
	run(t)
	ua := h.fetches[0]["headers"].(map[string]string)["User-Agent"]
	if len(h.fetches) != 1 || !strings.Contains(ua, "site.test") {
		t.Errorf("fetches = %v", h.fetches)
	}
	h = newDrainHost(t, "nominatim", r)
	h.settings = `{"geocoder":"nominatim"}`
	run(t)
	if len(h.fetches) != 0 {
		t.Error("fetched without any host")
	}
}

func TestDrainSettingsUnreadableOrOff(t *testing.T) {
	h := newDrainHost(t, "nominatim", row(1))
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return orig(fn, args, out)
	}
	run(t)
	if len(h.calls) != 0 || len(h.fetches) != 0 {
		t.Errorf("calls %+v", h.calls)
	}
	callHost = orig
	h = newDrainHost(t, "off", row(1))
	run(t)
	if len(h.calls) != 0 || len(h.fetches) != 0 || len(h.kvCalls) != 0 {
		t.Errorf("calls %+v", h.calls)
	}
}

func TestDrainOffice(t *testing.T) {
	h := newDrainHost(t, "nominatim")
	h.settings = `{"geocoder":"nominatim","site_host":"site.test","office_address":"1 Office Rd, Bath"}`
	run(t)
	q := h.sqls("INSERT INTO lst_geocode_queue")
	norm := "1 office rd, bath"
	if len(q) != 1 || q[0].args[0] != officeSubject || q[0].args[1] != addressHash(norm) || q[0].args[2] != norm || q[0].args[3] != "site.test" {
		t.Fatalf("calls = %+v", h.calls)
	}

	// a cached hit sets the point without a fetch
	h = newDrainHost(t, "nominatim")
	h.settings = `{"geocoder":"nominatim","office_address":"1 Office Rd, Bath"}`
	h.cached[addressHash(norm)] = `{"lat":51.5,"lng":-0.1}`
	run(t)
	if len(h.fetches) != 0 || string(h.kv[keyOfficePoint]) != `{"lat":51.5,"lng":-0.1}` || string(h.kv[keyOfficeHash]) != `"`+addressHash(norm)+`"` {
		t.Errorf("kv = %v", h.kv)
	}

	// an unchanged address does nothing
	h.calls = nil
	run(t)
	if len(h.calls) != 1 { // only the due-rows read
		t.Errorf("calls = %+v", h.calls)
	}

	// the drained office row sets the point
	h = newDrainHost(t, "nominatim", queued{Subject: officeSubject, AddressHash: addressHash(norm), Address: norm, UAHost: "example.test"})
	h.settings = `{"geocoder":"nominatim","office_address":"1 Office Rd, Bath"}`
	h.kv[keyOfficeHash] = json.RawMessage(`"` + addressHash(norm) + `"`)
	run(t)
	if string(h.kv[keyOfficePoint]) != `{"lat":51.5,"lng":-0.12}` {
		t.Errorf("kv = %v", h.kv)
	}

	// an emptied address clears the point
	h = newDrainHost(t, "nominatim")
	h.kv[keyOfficePoint] = json.RawMessage(`{"lat":1,"lng":2}`)
	h.kv[keyOfficeHash] = json.RawMessage(`"old"`)
	run(t)
	if len(h.kv) != 0 || len(h.sqls("DELETE FROM lst_geocode_queue")) != 1 {
		t.Errorf("kv %v calls %+v", h.kv, h.calls)
	}
}

func TestDrainLogsNeverHoldKeyOrAddress(t *testing.T) {
	h := newDrainHost(t, "maptiler", row(1), row(2))
	h.status = func(n int) int { return 500 }
	h.settings = `{"geocoder":"maptiler","geocoder_key":"` + geoTestKey + `","office_address":"9 Secret Lane"}`
	run(t)
	if len(h.logs) == 0 {
		t.Fatal("no log")
	}
	for _, l := range h.logs {
		for _, bad := range []string{geoTestKey, "high st", "secret lane", "https://", "51.5"} {
			if strings.Contains(strings.ToLower(l), bad) {
				t.Errorf("log %q holds %q", l, bad)
			}
		}
	}
}

func TestOnlyTheDrainFetches(t *testing.T) {
	out, err := exec.Command("grep", "-l", "FnHTTPFetch", "--include=*.go", "-r", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, f := range strings.Fields(string(out)) {
		if !strings.HasSuffix(f, "_test.go") {
			files = append(files, f)
		}
	}
	slices.Sort(files)
	if !slices.Equal(files, []string{"./geocode_drain.go", "./stripe.go"}) {
		t.Errorf("FnHTTPFetch in %v", files)
	}
}
