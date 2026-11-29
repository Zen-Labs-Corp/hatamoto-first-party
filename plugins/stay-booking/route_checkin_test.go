package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	secretDoc  = "ZX-90210-SEAL"
	secretAddr = "Calle Secreta 77"
)

// flowDB is a small stateful stand-in for the check-in tables behind the
// checkinHost: it answers the booking view from what the writes stored.
type flowDB struct {
	status   string // booking status
	adults   int
	ck       string // stay_checkin.status, "" = no row
	arrival  []any  // args of the last arrival upsert
	guests   map[int][]any
	signed   []any
	writes   int
	execFail error
}

func newFlowDB(h *checkinHost, adults int) *flowDB {
	d := &flowDB{status: "confirmed", adults: adults, guests: map[int][]any{}}
	h.affected = func(c call) int64 {
		if strings.Contains(c.sql, "stay_checkin (booking_id, status, signed_name") && d.ck == ckDone {
			return 0
		}
		return 1
	}
	h.db = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_meta"):
			return `"` + testKeyHex + `"`, nil
		case strings.HasPrefix(c.sql, "INSERT INTO stay_checkin (booking_id, preset"):
			d.writes++
			d.ck, d.arrival = ckPartial, c.args
		case strings.HasPrefix(c.sql, "INSERT INTO stay_checkin_guests"):
			d.writes++
			n := c.args[1].(int)
			args := append([]any(nil), c.args...)
			if old, ok := d.guests[n]; ok && args[9] == true { // keepSealed: the blob and hints stay
				args[6], args[7] = old[6], old[7]
			}
			d.guests[n] = args
		case strings.HasPrefix(c.sql, "INSERT INTO stay_checkin (booking_id, status, signed_name"):
			d.writes++
			if d.ck != ckDone {
				d.signed = c.args
			}
			d.ck = ckDone
		case strings.Contains(c.sql, "FROM stay_bookings b"):
			return d.doc(), nil
		}
		return "null", nil
	}
	return d
}

func (d *flowDB) doc() string {
	var gs []map[string]any
	for n := 1; n <= d.adults; n++ {
		a, ok := d.guests[n]
		if !ok {
			continue
		}
		masked := map[string]string{}
		_ = json.Unmarshal([]byte(a[7].(string)), &masked)
		gs = append(gs, map[string]any{"no": n, "first_name": a[2], "surname": a[3], "nationality": a[4], "birth_date": a[5],
			"masked": masked, "has_sealed": a[6] != "", "complete": a[8], "deleted": false})
	}
	c := "null"
	if d.ck != "" {
		c = `{"status":"` + d.ck + `"}`
	}
	g, _ := json.Marshal(gs)
	return `{"b":{"id":42,"code":"CA-4K7Q","status":"` + d.status + `","guest_name":"Marta Lindqvist","check_in":"2027-06-12","check_out":"2027-06-15",
"adults":` + strconv.Itoa(d.adults) + `,"currency":"EUR"},"room":"Courtyard Double","unit":"104","c":` + c + `,"g":` + string(g) + `}`
}

// postCheckin posts a form to a check-in route and returns the redirect: its
// path in "_path" and its query.
func postCheckin(t *testing.T, route string, form url.Values) url.Values {
	t.Helper()
	if form.Get("t") == "" && !form.Has("t") {
		form.Set("t", tokenOfKind(kindCheckin))
	}
	r := formReq(form.Encode(), map[string]string{"origin": "https://casa-albero.example"})
	r.Pattern, r.Path = route, route
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	return location(t, res)
}

func stepForm(step string, kv ...string) url.Values {
	v := url.Values{"step": {step}}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

// esGuest is a complete Spanish-preset form for one guest.
func esGuest(n int, kv ...string) url.Values {
	v := stepForm("guest", "guest", strconv.Itoa(n), "first_name", "Marta", "surname", "Lindqvist", "nationality", "Sweden",
		"birth_date", "1988-03-04", "sex", "female", "document_type", "passport", "document_no", secretDoc, "support_no", "",
		"address_street", secretAddr, "address_town", "Cadiz", "address_postcode", "11001", "address_country", "Spain",
		"phone", "+34 600 000 000", "email", "marta@example.com")
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

func flowHostES(t *testing.T, adults int) (*checkinHost, *flowDB) {
	h := newCheckinHost(t)
	h.settings = `{"checkin_preset":"es"}`
	atDay(t, 2027, 6, 10)
	return h, newFlowDB(h, adults)
}

func wantNext(t *testing.T, got url.Values, path, step, guest string) {
	t.Helper()
	if got["_path"][0] != path || got.Get("step") != step || got.Get("guest") != guest || got.Get("t") == "" {
		t.Errorf("redirect %v, want %s step=%q guest=%q", got, path, step, guest)
	}
}

func TestCheckinFlowESTwoAdults(t *testing.T) {
	h, d := flowHostES(t, 2)
	wantNext(t, postCheckin(t, routeCheckinStep, stepForm("arrival", "arrival_time", "18:00", "car_plate", "ABC\n123", "requests", strings.Repeat("r", 700))), pathCheckIn, "guest", "1")
	if d.ck != ckPartial || d.arrival[2] != "18:00" || d.arrival[3] != "ABC 123" || len([]rune(d.arrival[4].(string))) != 500 {
		t.Errorf("arrival args %v", d.arrival)
	}
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1)), pathCheckIn, "guest", "2")
	g := d.guests[1]
	if !strings.HasPrefix(g[6].(string), "fake-seal:") || g[7] != `{"document_no":"•••••SEAL"}` || g[8] != true {
		t.Errorf("guest 1 args %v", g)
	}
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(2, "first_name", "Jonas", "surname", "Berg", "document_no", "QR-4455-0307")), pathCheckIn, "card", "")
	wantNext(t, postCheckin(t, routeCheckinSign, url.Values{"signed_name": {"Marta Lindqvist"}, "agree": {"1"}}), pathCheckInDone, "", "")
	if d.ck != ckDone || d.signed[1] != "Marta Lindqvist" {
		t.Errorf("sign: ck %s args %v", d.ck, d.signed)
	}
	// Only the document tail stays in the clear.
	for n, g := range d.guests {
		if strings.Contains(g[7].(string), secretDoc) || strings.Contains(g[7].(string), "QR-4455") {
			t.Errorf("guest %d masked column holds the document: %v", n, g[7])
		}
	}
	// The sealed blob of guest 1 carries the right context.
	var ctxs []string
	for _, c := range h.callsOf(sdk.FnDataSeal) {
		ctxs = append(ctxs, c.args[0].(sdk.DataSealArgs).Context)
	}
	if strings.Join(ctxs, " ") != "checkin:42:1 checkin:42:2" {
		t.Errorf("seal contexts %v", ctxs)
	}
}

func TestCheckinFlowPresetOffSkipsToCard(t *testing.T) {
	h := newCheckinHost(t)
	atDay(t, 2027, 6, 10)
	newFlowDB(h, 2)
	wantNext(t, postCheckin(t, routeCheckinStep, stepForm("arrival", "arrival_time", "18:00")), pathCheckIn, "card", "")
	wantNext(t, postCheckin(t, routeCheckinSign, url.Values{"signed_name": {"Marta Lindqvist"}, "agree": {"1"}}), pathCheckInDone, "", "")
}

func TestCheckinFlowArrivalRefusals(t *testing.T) {
	_, d := flowHostES(t, 1)
	wantNext(t, postCheckin(t, routeCheckinStep, stepForm("arrival", "arrival_time", "after 6pm")), pathCheckIn, "arrival_bad", "")
	if d.writes != 0 {
		t.Error("a bad time was written")
	}
	wantNext(t, postCheckin(t, routeCheckinStep, stepForm("nonsense")), pathCheckIn, "", "")
	if d.writes != 0 {
		t.Error("an unknown step wrote")
	}
}

func TestCheckinFlowGuestRefusals(t *testing.T) {
	h, d := flowHostES(t, 2)
	for _, n := range []string{"3", "0", "-1", "x", ""} {
		wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1, "guest", n)), pathCheckIn, "", "")
	}
	if d.writes != 0 {
		t.Errorf("%d writes for a guest the booking does not have", d.writes)
	}
	for _, miss := range []string{"first_name", "surname", "nationality", "birth_date", "document_no", "sex", "address_street", "phone"} {
		step := "guest_missing"
		wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1, miss, "")), pathCheckIn, step, "1")
	}
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1, "birth_date", "2099-01-01")), pathCheckIn, "guest_missing", "1")
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1, "sex", "robot")), pathCheckIn, "guest_missing", "1")
	if d.writes != 0 || len(h.callsOf(sdk.FnDataSeal)) != 0 {
		t.Errorf("a refused page wrote: %d writes, %d seals", d.writes, len(h.callsOf(sdk.FnDataSeal)))
	}
}

func TestCheckinFlowRetypeKeepsOrReplaces(t *testing.T) {
	h, d := flowHostES(t, 1)
	postCheckin(t, routeCheckinStep, esGuest(1))
	first := d.guests[1][6]
	seals := len(h.callsOf(sdk.FnDataSeal))
	// All document fields empty: the stored blob stays, no new seal.
	empty := esGuest(1)
	for _, k := range []string{"sex", "document_type", "document_no", "address_street", "address_town", "address_postcode", "address_country", "phone", "email"} {
		empty.Set(k, "")
	}
	empty.Set("first_name", "Marta")
	wantNext(t, postCheckin(t, routeCheckinStep, empty), pathCheckIn, "card", "")
	g := d.guests[1]
	if g[9] != true || len(h.callsOf(sdk.FnDataSeal)) != seals {
		t.Errorf("keep: args %v seals %d", g, len(h.callsOf(sdk.FnDataSeal)))
	}
	// Some typed, a required one missing: retype message, nothing written.
	partial := empty
	partial.Set("document_no", "NEW-0001")
	w := d.writes
	wantNext(t, postCheckin(t, routeCheckinStep, partial), pathCheckIn, "guest_retype", "1")
	if d.writes != w {
		t.Error("a partial retype wrote")
	}
	// All typed again: a new blob.
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1, "document_no", "NEW-0001")), pathCheckIn, "card", "")
	if d.guests[1][6] == first || d.guests[1][9] != false {
		t.Errorf("replace: args %v", d.guests[1])
	}
}

func TestCheckinFlowSealFailureFailsOpen(t *testing.T) {
	h, d := flowHostES(t, 2)
	h.sealErr = &sdk.HostError{Code: sdk.ErrUnknownFunction, Message: "unknown"}
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1)), pathCheckIn, "guest_later", "1")
	g := d.guests[1]
	if g[6] != "" || g[8] != false || !strings.Contains(g[7].(string), "desk") || g[2] != "Marta" {
		t.Errorf("fallback args %v", g)
	}
	scanForSecrets(t, h, "", secretDoc, secretAddr)
	// Asked once, the guest may go on with empty document fields, and sign.
	empty := esGuest(1)
	for _, k := range []string{"sex", "document_type", "document_no", "address_street", "address_town", "address_postcode", "address_country", "phone", "email"} {
		empty.Set(k, "")
	}
	wantNext(t, postCheckin(t, routeCheckinStep, empty), pathCheckIn, "guest", "2")
	// Guest 2 was not asked once yet: empty documents are still missing.
	two := empty.Clone()
	two.Set("guest", "2")
	wantNext(t, postCheckin(t, routeCheckinStep, two), pathCheckIn, "guest_missing", "2")
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(2)), pathCheckIn, "guest_later", "2")
	wantNext(t, postCheckin(t, routeCheckinSign, url.Values{"signed_name": {"Marta Lindqvist"}, "agree": {"1"}}), pathCheckInDone, "", "")
	if d.ck != ckDone {
		t.Error("signing is refused when the documents go to the desk")
	}
}

func TestCheckinFlowSignRules(t *testing.T) {
	_, d := flowHostES(t, 2)
	sign := func(name, agree string) url.Values {
		f := url.Values{"signed_name": {name}}
		if agree != "" {
			f.Set("agree", agree)
		}
		return postCheckin(t, routeCheckinSign, f)
	}
	wantNext(t, sign("Marta Lindqvist", ""), pathCheckIn, "card_missing", "")
	wantNext(t, sign("M", "1"), pathCheckIn, "card_missing", "")
	wantNext(t, sign(strings.Repeat("n", 121), "1"), pathCheckIn, "card_missing", "")
	wantNext(t, sign("", "1"), pathCheckIn, "card_missing", "")
	// Guests not complete yet: back to the first missing one.
	wantNext(t, sign("Marta Lindqvist", "1"), pathCheckIn, "guest_missing", "1")
	if d.writes != 0 {
		t.Error("a refused sign wrote")
	}
	postCheckin(t, routeCheckinStep, esGuest(1))
	wantNext(t, sign("Marta Lindqvist", "1"), pathCheckIn, "guest_missing", "2")
	postCheckin(t, routeCheckinStep, esGuest(2))
	wantNext(t, sign("Marta Lindqvist", "1"), pathCheckInDone, "", "")
	// A second sign changes nothing and still lands on the done page.
	w := d.signed
	wantNext(t, sign("Someone Else", "1"), pathCheckInDone, "", "")
	if d.signed[1] != w[1] {
		t.Errorf("second sign replaced the name: %v", d.signed)
	}
}

func TestCheckinFlowDoneRedirectsEveryStep(t *testing.T) {
	_, d := flowHostES(t, 1)
	d.ck = ckDone
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1)), pathCheckInDone, "", "")
	wantNext(t, postCheckin(t, routeCheckinStep, stepForm("arrival")), pathCheckInDone, "", "")
	if d.writes != 0 {
		t.Error("a done check-in was written")
	}
}

func TestCheckinTokensPostRefusals(t *testing.T) {
	h, d := flowHostES(t, 1)
	for name, tok := range map[string]string{"booking kind": tokenOfKind(kindBooking), "junk": "junk", "empty": ""} {
		got := postCheckin(t, routeCheckinStep, esGuest(1, "t", tok))
		if got["_path"][0] != pathCheckIn || got.Get("step") != "" {
			t.Errorf("%s: %v", name, got)
		}
		if tok == "junk" && got.Get("t") != "" {
			t.Error("a junk token was echoed")
		}
	}
	d.status = "cancelled"
	wantNext(t, postCheckin(t, routeCheckinStep, esGuest(1)), pathCheckIn, "", "")
	wantNext(t, postCheckin(t, routeCheckinSign, url.Values{"signed_name": {"Marta Lindqvist"}, "agree": {"1"}}), pathCheckIn, "", "")
	if d.writes != 0 || len(h.callsOf(sdk.FnDataSeal)) != 0 {
		t.Error("a refused token wrote")
	}
}

// The booking id in every write comes from the verified booking, never the form.
func TestCheckinTokensPostCannotChooseBooking(t *testing.T) {
	_, d := flowHostES(t, 1)
	f := esGuest(1)
	f.Set("booking_id", "99")
	f.Set("booking", "99")
	postCheckin(t, routeCheckinStep, f)
	if d.guests[1][0] != int64(42) {
		t.Errorf("booking id arg %v", d.guests[1][0])
	}
}

func TestCheckinFlowFormRules(t *testing.T) {
	h, _ := flowHostES(t, 1)
	status := func(mod func(*sdk.HTTPRequest)) int {
		r := formReq(esGuest(1).Encode(), map[string]string{"origin": "https://casa-albero.example"})
		r.Pattern = routeCheckinStep
		mod(&r)
		res, _ := serve(r)
		return res.Status
	}
	if got := status(func(r *sdk.HTTPRequest) { r.Headers["origin"] = "https://evil.example" }); got != http.StatusForbidden {
		t.Errorf("foreign origin: %d", got)
	}
	if got := status(func(r *sdk.HTTPRequest) { r.Headers["content-type"] = "application/json" }); got != http.StatusUnsupportedMediaType {
		t.Errorf("json: %d", got)
	}
	if got := status(func(r *sdk.HTTPRequest) { r.Body = strings.Repeat("a=b&", 5000) }); got != http.StatusRequestEntityTooLarge {
		t.Errorf("big: %d", got)
	}
	h.origin = ""
	if got := status(func(r *sdk.HTTPRequest) {}); got != http.StatusServiceUnavailable {
		t.Errorf("unknown site origin: %d", got)
	}
}

func TestCheckinFlowWorksWithoutStripeKeys(t *testing.T) {
	h, _ := flowHostES(t, 1)
	h.settings = `{"checkin_preset":"es","stripe_secret_key":"","stripe_webhook_secret":""}`
	wantNext(t, postCheckin(t, routeCheckinStep, stepForm("arrival", "arrival_time", "18:00")), pathCheckIn, "guest", "1")
}

func TestCheckinFlowDELeavesGermansOutOfExtras(t *testing.T) {
	h := newCheckinHost(t)
	h.settings = `{"checkin_preset":"de","de_foreign_only":true}`
	atDay(t, 2027, 6, 10)
	d := newFlowDB(h, 1)
	f := stepForm("guest", "guest", "1", "first_name", "Jonas", "surname", "Berg", "nationality", "Germany", "birth_date", "1986-09-11")
	wantNext(t, postCheckin(t, routeCheckinStep, f), pathCheckIn, "card", "")
	if g := d.guests[1]; g[6] != "" || g[8] != true || len(h.callsOf(sdk.FnDataSeal)) != 0 {
		t.Errorf("german guest args %v", g)
	}
	f.Set("nationality", "Sweden")
	wantNext(t, postCheckin(t, routeCheckinStep, f), pathCheckIn, "guest_missing", "1")
}
