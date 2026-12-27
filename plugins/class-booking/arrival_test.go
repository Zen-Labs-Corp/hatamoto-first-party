package main

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	arrivalSentinel = "ARRIVAL-SENTINEL-7Q"
	defaultSentinel = "DEFAULT-SENTINEL-7Q"
)

// arrivalRig is a room with arrival text and an owner default, a desk-day
// purchase of customer c that is paid and booked, and its signed tokens.
type arrivalRig struct {
	e        *pgEnvT
	bh       *bookHost
	d        deskDays
	c, other int64
	hold     string
	ics      string
	booking  int64
}

func newArrivalRig(t *testing.T) *arrivalRig {
	t.Helper()
	e := openPG(t)
	e.settings = `{"timezone":"UTC","arrival_default":"` + defaultSentinel + `","stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	bh := withBookHost(t)
	r := &arrivalRig{e: e, bh: bh, d: seedDeskDays(t, e, 2, 4)}
	r.c = addCustomer(t, e, true)
	verify(t, e, r.c)
	r.other = addCustomer(t, e, true)
	verify(t, e, r.other)
	pid, bookings := paidDayPurchase(t, e, r.d, r.c, 2, arrivalSentinel)
	r.booking = bookings[0]
	key, err := signingKey()
	if err != nil {
		t.Fatal(err)
	}
	r.hold = signID(key, "hold", pid)
	r.ics = signID(key, "ics", r.booking)
	return r
}

// page runs the page hook for path and returns the whole answer as JSON plus
// every block rendered with its section template.
func (r *arrivalRig) page(t *testing.T, path string, q map[string]string, cookie string) string {
	t.Helper()
	in := sdk.PageContext{Path: path, Query: q}
	if cookie != "" {
		in.Cookies = map[string]string{sessionCookieName: cookie}
	}
	out, err := pageFilter(in)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	all := string(raw)
	for _, b := range out.Blocks {
		if slices.Contains([]string{typeBook, typeAccount, "day_picker"}, b.Type) {
			all += renderSection(t, b.Type, b.Content)
		}
	}
	return all
}

func (r *arrivalRig) icsBody(t *testing.T, tok string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(publicReq("GET", "/ics/{token}", map[string]string{"token": tok}, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func noSentinel(t *testing.T, what, got string) {
	t.Helper()
	for _, s := range []string{arrivalSentinel, defaultSentinel} {
		if strings.Contains(got, s) {
			t.Errorf("%s carries %s", what, s)
		}
	}
}

func TestArrivalAbsentAnonymous(t *testing.T) {
	r := newArrivalRig(t)
	seed(t, r.e, `UPDATE cb_rooms SET arrival_text = $2 WHERE id = $1`, r.d.room, arrivalSentinel)
	for _, tc := range []struct {
		path string
		q    map[string]string
	}{
		{"/day-pass", nil}, {"/day-pass", map[string]string{"dates": r.d.dates[0]}}, {"/", nil}, {"/schedule", nil},
		{"/spaces/x", nil}, {"/locations/x", nil},
		{"/book", map[string]string{"step": "booked", "hold": r.hold}},
		{"/book", map[string]string{"step": "details", "hold": r.hold}},
		{"/account", nil},
	} {
		noSentinel(t, tc.path+" "+tc.q["step"], r.page(t, tc.path, tc.q, ""))
	}

	for name, doc := range map[string]sdk.JSONLDDoc{"schedule": scheduleDoc(), "class": classDoc()} {
		out, _ := enrichEvents(doc)
		raw, _ := json.Marshal(out.Doc)
		noSentinel(t, name+" JSON-LD", string(raw))
	}
	for name, args := range map[string]string{"day_pass_price": `[]`, "from_price": `[]`, "next_sessions": `["c1"]`} {
		out, err := guestFunc(name, args)
		if err != nil {
			continue // a function with nothing to say refuses; it still leaks nothing
		}
		noSentinel(t, name, out)
	}
	res := r.icsBody(t, r.ics)
	if res.Status != http.StatusOK {
		t.Fatalf("ics %d", res.Status)
	}
	noSentinel(t, "ics", res.Body)
}

func TestArrivalShownToOwner(t *testing.T) {
	r := newArrivalRig(t)
	owner := signedIn(t, r.e, r.c)
	other := signedIn(t, r.e, r.other)
	booked := map[string]string{"step": "booked", "hold": r.hold}

	for name, got := range map[string]string{
		"booked":  r.page(t, "/book", booked, owner.cookie),
		"account": r.page(t, "/account", nil, owner.cookie),
	} {
		if !strings.Contains(got, arrivalSentinel) {
			t.Errorf("%s of the buyer lacks the arrival text", name)
		}
	}
	// the owner's default fills in when the room has no text
	seed(t, r.e, `UPDATE cb_rooms SET arrival_text = NULL WHERE id = $1`, r.d.room)
	if got := r.page(t, "/account", nil, owner.cookie); !strings.Contains(got, defaultSentinel) {
		t.Error("the account page lacks the default arrival text")
	}
	seed(t, r.e, `UPDATE cb_rooms SET arrival_text = $2 WHERE id = $1`, r.d.room, arrivalSentinel)

	noSentinel(t, "another customer's booked page", r.page(t, "/book", booked, other.cookie))
	noSentinel(t, "another customer's account", r.page(t, "/account", nil, other.cookie))

	seed(t, r.e, `INSERT INTO cb_mail_queue (kind, ref_id) VALUES ('booked', $1)`, r.booking)
	mailCron(time.Minute)
	sent := r.bh.sent()
	if len(sent) != 1 || !strings.Contains(sent[0].Text, arrivalSentinel) {
		t.Errorf("the booked mail lacks the arrival text: %+v", sent)
	}
}

func TestArrivalPagesPrivate(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		PagePaths []string `json:"page_paths"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/day-pass", "/book", "/account"} {
		if !slices.Contains(m.PagePaths, p) {
			t.Errorf("page_paths lacks %s: the host would cache the page", p)
		}
	}
	r := newArrivalRig(t)
	for name, tok := range map[string]string{"valid": r.ics, "bad": "x"} {
		if res := r.icsBody(t, tok); res.Headers["Cache-Control"] != "private, no-store" {
			t.Errorf("ics %s: Cache-Control %q", name, res.Headers["Cache-Control"])
		}
	}
}

func guestFunc(name, args string) (string, error) {
	out, err := guest.Handle(guest.FuncExport(name), []byte(args))
	return string(out), err
}
