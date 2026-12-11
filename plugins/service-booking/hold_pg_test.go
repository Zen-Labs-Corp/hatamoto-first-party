package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const holdSlot = "2027-01-15T10:00:00Z"

// holdSalon is the salon with Priya and Mia on 09:00-17:00 every day, colour
// of 90 minutes with a 15 minute buffer, and cut (60 minutes) in Room 1.
func holdSalon(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `UPDATE sbk_services SET duration_minutes = 90 WHERE service_id = 'colour'`)
	seed(t, e, `INSERT INTO sbk_service_resources (service_id, resource_id) VALUES ('cut', 1)`)
	seed(t, e, `INSERT INTO sbk_hours (staff_id, weekday, start_minute, end_minute)
      SELECT s, d, 540, 1020 FROM generate_series(1, 2) s, generate_series(1, 7) d`)
	withSiteOrigin(t)
	return e
}

func TestPGHoldRace50(t *testing.T) {
	e := holdSalon(t)
	const guests = 50
	fts := make([]string, guests)
	for i := range fts {
		fts[i] = raceFormToken(t)
	}
	locs := make([]*url.URL, guests)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range guests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := serve(formPost(routeHold, routeHold, holdForm([]string{"colour", "cut"}, "", "2027-01-15", holdSlot, fts[i])))
			if err != nil || res.Status != http.StatusSeeOther {
				t.Errorf("guest %d: %d %q %v", i, res.Status, res.Body, err)
				return
			}
			locs[i], _ = url.Parse(res.Headers["Location"])
		}()
	}
	close(start)
	wg.Wait()

	key, _ := hmacSecret()
	winners, taken := 0, 0
	for _, u := range locs {
		switch {
		case u == nil:
		case u.Path == pathDetails:
			if secret, ok := verifyToken(key, kindHold, u.Query().Get("t")); !ok || count(t, e, `SELECT count(*) FROM sbk_holds WHERE token_hash = $1`, hashSecret(secret)) != 1 {
				t.Errorf("winner token %q does not open a hold", u.Query().Get("t"))
			}
			winners++
		case u.Path == pathSlots && u.Query().Get("step") == stepTaken:
			taken++
		default:
			t.Errorf("unexpected location %s", u)
		}
	}
	t.Logf("%d winner, %d taken among %d guests", winners, taken, guests)
	if winners != 1 || taken != guests-1 {
		t.Fatalf("%d winners and %d taken among %d guests", winners, taken, guests)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`); n != 1 {
		t.Errorf("%d holds, want 1", n)
	}
	// colour 90 + buffer 15, then cut 60: 165 minutes of the person, and the
	// cut's hour of the room.
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'staff'`); n != (90+15+60)/5 {
		t.Errorf("%d person cells, want %d", n, (90+15+60)/5)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE owner_kind = 'resource'`); n != 60/5 {
		t.Errorf("%d room cells, want %d", n, 60/5)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE cells_wanted = cells_taken AND cells_wanted = 45 AND staff_id = 2`); n != 1 {
		t.Error("the hold row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE hold_id IS NULL OR expires_at IS NULL`); n != 0 {
		t.Error("a cell has no hold or no expiry")
	}
}

func TestPGHoldMultiItemNoPartial(t *testing.T) {
	e := holdSalon(t)
	const posts = 20
	fts := make([]string, posts)
	for i := range fts {
		fts[i] = raceFormToken(t)
	}
	starts := []string{"2027-01-15T10:00:00Z", "2027-01-15T10:30:00Z"}
	order := [][]string{{"colour", "cut"}, {"cut", "colour"}}
	locs := make([]*url.URL, posts)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range posts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			v := holdForm(order[i%2], "1", "2027-01-15", starts[i%2], fts[i])
			res, err := serve(formPost(routeHold, routeHold, v))
			if err != nil || res.Status != http.StatusSeeOther {
				t.Errorf("post %d: %d %q %v", i, res.Status, res.Body, err)
				return
			}
			locs[i], _ = url.Parse(res.Headers["Location"])
		}()
	}
	close(start)
	wg.Wait()
	winners := 0
	for _, u := range locs {
		if u != nil && u.Path == pathDetails {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("%d winners among overlapping visits of one person, want 1", winners)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells c LEFT JOIN sbk_holds h ON h.id = c.hold_id WHERE c.hold_id IS NOT NULL AND h.id IS NULL`); n != 0 {
		t.Errorf("%d orphan cells", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`); n != 1 {
		t.Errorf("%d holds, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells c JOIN sbk_holds h ON h.id = c.hold_id WHERE h.cells_wanted <> (SELECT count(*) FROM sbk_cells x WHERE x.hold_id = h.id)`); n != 0 {
		t.Error("the winner's cells are not all there")
	}
}

func TestPGHoldLapsedTakeover(t *testing.T) {
	e := holdSalon(t)
	first := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t)))
	if first.Path != pathDetails {
		t.Fatalf("first hold = %s", first)
	}
	if again := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))); again.Query().Get("step") != stepTaken {
		t.Fatalf("a live hold was taken over: %s", again)
	}
	seed(t, e, `UPDATE sbk_holds SET expires_at = now() - interval '1 minute'`)
	seed(t, e, `UPDATE sbk_cells SET expires_at = now() - interval '1 minute'`)
	second := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t)))
	if second.Path != pathDetails {
		t.Fatalf("hold over a lapsed one = %s", second)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells c JOIN sbk_holds h ON h.id = c.hold_id WHERE h.expires_at > now() AND c.expires_at > now()`); n != 24 {
		t.Errorf("%d cells belong to the new hold, want 24", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells c JOIN sbk_holds h ON h.id = c.hold_id WHERE h.expires_at <= now()`); n != 0 {
		t.Errorf("%d cells still belong to the lapsed hold", n)
	}
}

func TestPGHoldCap(t *testing.T) {
	e := holdSalon(t)
	seed(t, e, `INSERT INTO sbk_holds (token_hash, starts_at, expires_at)
      SELECT 'h' || g, now(), now() + interval '5 minutes' FROM generate_series(1, $1::int) g`, maxLiveHolds)
	if u := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))); u.Query().Get("step") != stepBusy {
		t.Fatalf("at the cap = %s, want step=busy", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells`); n != 0 {
		t.Errorf("%d cells written at the cap", n)
	}
	seed(t, e, `UPDATE sbk_holds SET expires_at = now() - interval '1 minute' WHERE token_hash = 'h1'`)
	if u := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))); u.Path != pathDetails {
		t.Fatalf("below the cap = %s", u)
	}
}

func TestPGHoldPaymentServiceWithKeys(t *testing.T) {
	e := holdSalon(t)
	seed(t, e, `UPDATE sbk_services SET payment_mode = 'deposit' WHERE service_id = 'colour'`)
	e.settings = withStripeKeys(`{}`)
	if u := postHold(t, holdForm([]string{"colour"}, "", "2027-01-15", holdSlot, raceFormToken(t))); u.Path != pathDetails {
		t.Errorf("a deposit service with keys = %s, want the details step", u)
	}
}

func TestPGHoldCallToBookAndAnyone(t *testing.T) {
	e := holdSalon(t)
	seed(t, e, `UPDATE sbk_services SET payment_mode = 'deposit' WHERE service_id = 'colour'`)
	if u := postHold(t, holdForm([]string{"colour"}, "", "2027-01-15", holdSlot, raceFormToken(t))); u.Query().Get("step") != stepCall {
		t.Errorf("a deposit service = %s, want step=call", u)
	}
	seed(t, e, `UPDATE sbk_services SET bookable_online = false WHERE service_id = 'cut'`)
	if u := postHold(t, holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t))); u.Query().Get("step") != stepCall {
		t.Errorf("a service not online = %s, want step=call", u)
	}
	seed(t, e, `UPDATE sbk_services SET bookable_online = true WHERE service_id = 'cut'`)
	// Anyone: Mia is first in team order (by name); with Mia busy, Priya.
	if u := postHold(t, holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t))); u.Path != pathDetails {
		t.Fatalf("anyone = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE staff_id = 2`); n != 1 {
		t.Error("Anyone did not take the first person of the team")
	}
	seed(t, e, `INSERT INTO sbk_resources (name) VALUES ('Room 2')`)
	seed(t, e, `INSERT INTO sbk_service_resources (service_id, resource_id) VALUES ('cut', 2)`)
	if u := postHold(t, holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t))); u.Path != pathDetails {
		t.Fatalf("anyone, second = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE staff_id = 1`); n != 1 {
		t.Error("Anyone did not move on to the next person")
	}
	assertGuardWords(t, holdSQL)
}

// TestHoldRefusals uses the fake host: nothing here reaches the availability
// read.
func TestHoldRefusals(t *testing.T) {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"` + testOrigin + pathSlots + `"}`, nil }
	stored := ""
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "INSERT") {
			if stored == "" { // ON CONFLICT DO NOTHING: the first key wins
				stored = c.args[1].(string)
			}
			return "null", nil
		}
		return `"` + stored + `"`, nil
	}
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	h.calls = nil

	good := func() url.Values { return holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, "") }
	fresh := func() string { // issued ten seconds before the pinned clock
		issued := strconv.FormatInt(now().Add(-10*time.Second).UnixMilli(), 10)
		return issued + "." + tokenMAC(key, issued)
	}
	post := func(v url.Values) sdk.HTTPResponse {
		res, err := serve(formPost(routeHold, routeHold, v))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	loc := func(res sdk.HTTPResponse) *url.URL {
		if res.Status != http.StatusSeeOther {
			t.Fatalf("status %d %q, want 303", res.Status, res.Body)
		}
		u, _ := url.Parse(res.Headers["Location"])
		return u
	}

	v := good()
	v.Set("ft", fresh())
	v.Set("website", "http://spam.example.test")
	if u := loc(post(v)); u.Path != pathSlots || u.Query().Get("step") != stepTaken || u.Query().Get("service") != "cut" {
		t.Errorf("honeypot = %s", u)
	}
	v = good()
	v.Set("ft", formToken(key)) // issued now: too fast
	if u := loc(post(v)); u.Query().Get("step") != stepExpired {
		t.Errorf("a form posted at once = %s", u)
	}
	v = good()
	v.Set("ft", "garbage")
	if u := loc(post(v)); u.Query().Get("step") != stepExpired {
		t.Errorf("a bad form token = %s", u)
	}
	v = holdForm([]string{"a", "b", "c", "d", "e"}, "", "", holdSlot, fresh())
	if u := loc(post(v)); u.Path != pathSlots || u.Query().Get("service") != "" || u.Query().Get("step") != "" {
		t.Errorf("five services = %s", u)
	}
	if u := loc(post(holdForm(nil, "", "", holdSlot, fresh()))); u.Query().Get("service") != "" {
		t.Errorf("no service = %s", u)
	}
	if u := loc(post(holdForm([]string{"bad id"}, "", "", holdSlot, fresh()))); u.Query().Get("service") != "" {
		t.Errorf("a bad service id = %s", u)
	}
	for _, start := range []string{"", "tomorrow", "2027-01-15T10:03:00Z", "2027-01-15 10:00"} {
		v = holdForm([]string{"cut"}, "", "2027-01-15", start, fresh())
		if u := loc(post(v)); u.Query().Get("step") != stepTaken || u.Query().Get("date") != "2027-01-15" {
			t.Errorf("start %q = %s", start, u)
		}
	}
	if res := post(url.Values{}); res.Status != http.StatusSeeOther {
		t.Errorf("an empty post = %d", res.Status)
	}
	// Wrong content type, foreign origin and an unknown site address.
	r := formPost(routeHold, routeHold, good())
	r.Headers["Content-Type"] = "application/json"
	if res, _ := serve(r); res.Status != http.StatusUnsupportedMediaType {
		t.Errorf("json post = %d", res.Status)
	}
	r = formPost(routeHold, routeHold, good())
	r.Headers["origin"] = "https://evil.example.test"
	if res, _ := serve(r); res.Status != http.StatusForbidden {
		t.Errorf("foreign origin = %d", res.Status)
	}
	h.entities = nil
	if res := post(good()); res.Status != http.StatusServiceUnavailable {
		t.Errorf("no site address = %d, want 503", res.Status)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "sbk_cells") {
			t.Error("a refused post reached the cells")
		}
	}
}

// TestPGHoldFormTokenSingleUse: one page view buys one hold. A second post
// with the same form token is refused and writes nothing.
func TestPGHoldFormTokenSingleUse(t *testing.T) {
	e := holdSalon(t)
	ft := raceFormToken(t)
	if u := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, ft)); u.Path != pathDetails {
		t.Fatalf("first hold = %s", u)
	}
	u := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", "2027-01-15T14:00:00Z", ft))
	if u.Path != pathSlots || u.Query().Get("step") != stepUsed {
		t.Fatalf("second hold with the same token = %s, want step=used", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`); n != 1 {
		t.Errorf("%d holds, want 1", n)
	}
}

// TestPGHoldCapScalesWithTeam: the cap of live holds grows with the active
// bookable team, so a flood sized for a small shop does not close a big one.
func TestPGHoldCapScalesWithTeam(t *testing.T) {
	e := holdSalon(t)
	seed(t, e, `INSERT INTO sbk_staff (name) SELECT 'Extra ' || g FROM generate_series(1, 10) g`)
	seed(t, e, `INSERT INTO sbk_holds (token_hash, starts_at, expires_at)
      SELECT 'h' || g, now(), now() + interval '5 minutes' FROM generate_series(1, $1::int) g`, maxLiveHolds)
	if u := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", holdSlot, raceFormToken(t))); u.Path != pathDetails {
		t.Fatalf("at the old cap with a bigger team = %s, want a hold", u)
	}
	seed(t, e, `INSERT INTO sbk_holds (token_hash, starts_at, expires_at)
      SELECT 'x' || g, now(), now() + interval '5 minutes' FROM generate_series(1, 45) g`)
	if u := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", "2027-01-15T14:00:00Z", raceFormToken(t))); u.Query().Get("step") != stepBusy {
		t.Fatalf("over the team cap = %s, want step=busy", u)
	}
}
