package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// The tests of this file run the whole booking routes on real Postgres: the
// hold route, the details route, the Stripe webhook and the maintenance job, with
// fakes for Stripe, mail and the site's entities only. They skip without
// STAY_TEST_DATABASE_URL.

const (
	raceRoomEntry = `{"items":[{"id":"rt-1","slug":"casa-albero","name":"Casa Albero double","status":"published","attributes":{"max_adults":2}}],"next_cursor":null}`
	raceStayIn    = "2027-06-10"
	raceStayOut   = "2027-06-13" // three nights
)

type raceShop struct {
	*pgEnvT
	rt                          string
	plan                        int64
	creates, refunds, mailsSent atomic.Int64
	mu                          sync.Mutex
	sessions                    []string
}

// openRaceShop is the real database with one unit per units, a plan that can be
// cancelled for a refund (so a guest may pay at the hotel), and the host's
// answers a booking needs: settings with keys, a Stripe that creates sessions and
// refunds, mail.send and the site entities. It is set before any goroutine starts.
func openRaceShop(t *testing.T, units int) *raceShop {
	e := openPG(t)
	s := &raceShop{pgEnvT: e}
	s.rt, s.plan = pgFixture(t, e, units)
	seed(t, e, `UPDATE stay_rate_plans SET cancel_days_before = 14 WHERE id = $1`, s.plan)
	base := callHost
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(`{"hold_minutes":30,"allow_pay_at_hotel":true,"contact_email":"desk@hotel.example",`+
				`"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"`+hookSecret+`"}`, out)
		case sdk.FnHTTPFetch:
			a := args.(map[string]any)
			switch a["method"].(string) + " " + a["url"].(string) {
			case "POST https://api.stripe.com/v1/checkout/sessions":
				id := "cs_test_" + strconv.FormatInt(s.creates.Add(1), 10)
				s.mu.Lock()
				s.sessions = append(s.sessions, id)
				s.mu.Unlock()
				return jsonInto(`{"status":200,"body":"{\"id\":\"`+id+`\",\"url\":\"https://checkout.stripe.com/c/pay/`+id+`\"}"}`, out)
			case "POST https://api.stripe.com/v1/refunds":
				s.refunds.Add(1)
				return jsonInto(`{"status":200,"body":"{\"id\":\"re_test_1\"}"}`, out)
			}
			return jsonInto(`{"status":404,"body":"{}"}`, out)
		case sdk.FnMailSend:
			s.mailsSent.Add(1)
			return nil
		case sdk.FnEntitiesGet:
			return jsonInto(`{"url":"`+siteURL+`/book"}`, out)
		case sdk.FnEntitiesList:
			if a, _ := args.(map[string]any); a["schema_slug"] == roomSchema {
				return jsonInto(raceRoomEntry, out)
			}
			return jsonInto(`{"items":[],"next_cursor":null}`, out)
		}
		return base(fn, args, out)
	}
	return s
}

var raceTokens int // each token is single-use, so each one is issued a millisecond apart

// formToken issued ten seconds ago: the plugin refuses a form posted too fast.
func raceFormToken(t *testing.T) string {
	t.Helper()
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	old := now
	t.Cleanup(func() { now = old })
	issued := now()
	raceTokens++
	now = func() time.Time { return issued.Add(-10*time.Second - time.Duration(raceTokens)*time.Millisecond) }
	ft := formToken(key)
	now = old
	return ft
}

func (s *raceShop) holdRequest(ft string) sdk.HTTPRequest {
	v := url.Values{"checkin": {raceStayIn}, "checkout": {raceStayOut}, "adults": {"2"}, "children": {"0"},
		"room": {s.rt}, "rate": {"std"}, "ft": {ft}}
	r := formReq(v.Encode(), map[string]string{"origin": siteURL})
	r.Pattern, r.Path = routeHold, routeHold
	return r
}

// holdLocation runs the hold route and returns its redirect.
func (s *raceShop) holdLocation(t *testing.T, ft string) *url.URL {
	t.Helper()
	res, err := serve(s.holdRequest(ft))
	if err != nil || res.Status != http.StatusSeeOther {
		t.Fatalf("hold route: %d %q %v", res.Status, res.Body, err)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// details posts the details form of a held booking.
func (s *raceShop) details(t *testing.T, token, pay string) *url.URL {
	t.Helper()
	v := url.Values{"t": {token}, "name": {"Ana Lopez"}, "email": {"ana@example.com"}, "phone": {"+34 600 000 000"},
		"arrival": {"18:30"}, "terms": {"1"}, "pay": {pay}}
	r := formReq(v.Encode(), map[string]string{"origin": siteURL})
	r.Pattern, r.Path = routeDetails, routeDetails
	res, err := serve(r)
	if err != nil || res.Status != http.StatusSeeOther {
		t.Fatalf("details route: %d %q %v", res.Status, res.Body, err)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// paidHook delivers checkout.session.completed for the booking's session.
func (s *raceShop) paidHook(t *testing.T, bookingID int64, session, eventID string) (int, string) {
	t.Helper()
	var b struct {
		PayCode string `json:"pay_code"`
		Amount  int64  `json:"amount"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('pay_code', pay_code, 'amount', pay_now_cents) FROM stay_bookings WHERE id = $1`, &b, bookingID); err != nil {
		t.Fatal(err)
	}
	body := `{"id":"` + eventID + `","type":"checkout.session.completed","data":{"object":{"id":"` + session + `","client_reference_id":"` +
		b.PayCode + `","payment_status":"paid","amount_total":` + strconv.FormatInt(b.Amount, 10) + `,"currency":"eur","payment_intent":"pi_` + session[3:] + `"}}}`
	return postHook(t, signedHook(body))
}

func (s *raceShop) view(t *testing.T, id int64) *bookingView {
	t.Helper()
	b, err := bookingByID(id)
	if err != nil || b == nil {
		t.Fatalf("booking %d: %v", id, err)
	}
	return b
}

func (s *raceShop) lapseEverything(t *testing.T) {
	t.Helper()
	seed(t, s.pgEnvT, `UPDATE stay_holds SET expires_at = now() - interval '1 minute'`)
	seed(t, s.pgEnvT, `UPDATE stay_nights SET expires_at = now() - interval '1 minute'`)
}

// D36: fifty guests post the hold form for the last unit at once. One gets the
// details page, forty-nine are told it is taken, and the one night set belongs
// to the winner alone. Then the winner starts the payment: one Stripe session and
// a hold that covers it.
func TestHoldLastUnitRace(t *testing.T) {
	s := openRaceShop(t, 1)
	const guests = 50
	locs := make([]*url.URL, guests)
	fts := make([]string, guests)
	for i := range fts {
		fts[i] = raceFormToken(t)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range guests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := serve(s.holdRequest(fts[i]))
			if err != nil || res.Status != http.StatusSeeOther {
				t.Errorf("guest %d: %d %q %v", i, res.Status, res.Body, err)
				return
			}
			locs[i], _ = url.Parse(res.Headers["Location"])
		}()
	}
	close(start)
	wg.Wait()

	var winners []*url.URL
	taken := 0
	for _, u := range locs {
		switch {
		case u == nil:
		case u.Path == pathDetails && tokenRe.MatchString(u.Query().Get("t")):
			winners = append(winners, u)
		case u.Path == pathBook && u.Query().Get("step") == stepTaken:
			taken++
		default:
			t.Errorf("unexpected location %s", u)
		}
	}
	if len(winners) != 1 || taken != guests-1 {
		t.Fatalf("%d winners and %d taken among %d guests", len(winners), taken, guests)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights`); n != 3 {
		t.Errorf("%d night rows, want 3", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_bookings WHERE status = 'held'`); n != 1 {
		t.Errorf("%d held bookings, want 1", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_bookings`); n != 1 {
		t.Errorf("%d bookings in all, want 1", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_holds`); n != 1 {
		t.Errorf("%d holds, want 1", n)
	}
	if s.creates.Load() != 0 {
		t.Errorf("%d Stripe sessions before anyone paid", s.creates.Load())
	}

	next := s.details(t, winners[0].Query().Get("t"), "now")
	if next.Path != pathDetails || next.Query().Get("step") != stepPay {
		t.Fatalf("details redirect = %s", next)
	}
	if s.creates.Load() != 1 {
		t.Errorf("%d Stripe sessions, want 1", s.creates.Load())
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_holds WHERE expires_at >= now() + interval '34 minutes'`); n != 1 {
		t.Error("the hold does not cover the payment session")
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_payments WHERE status = 'open'`); n != 1 {
		t.Errorf("%d open payments, want 1", n)
	}
}

// D53: a confirmed booking keeps its nights when everything else lapses.
func TestConfirmedNightsSurviveExpiry(t *testing.T) {
	s := openRaceShop(t, 1)
	loc := s.holdLocation(t, raceFormToken(t))
	if loc.Path != pathDetails {
		t.Fatalf("hold = %s", loc)
	}
	s.details(t, loc.Query().Get("t"), "now")
	id := count(t, s.pgEnvT, `SELECT id FROM stay_bookings`)
	if status, body := s.paidHook(t, id, "cs_test_1", "evt_1"); status != http.StatusOK {
		t.Fatalf("webhook %d %q", status, body)
	}
	if b := s.view(t, id); b.Status != "confirmed" || b.PaidCents == 0 {
		t.Fatalf("booking = %+v", b)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_holds`); n != 0 {
		t.Errorf("%d hold rows after the confirmation", n)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, id); n != 3 {
		t.Fatalf("%d nights of the booking, want 3", n)
	}

	s.lapseEverything(t)
	maintain(5 * time.Second)

	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, id); n != 3 {
		t.Errorf("the booked nights were released: %d left", n)
	}
	if b := s.view(t, id); b.Status != "confirmed" {
		t.Errorf("booking status %q after the expiry", b.Status)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_room_types WHERE active`); n != 1 {
		t.Fatal("the room type went inactive, the check below would prove nothing")
	}
	res, err := hold(stayReq(s.rt, s.plan, raceStayIn, raceStayOut))
	if err != nil || res.Status != "unavailable" {
		t.Errorf("a hold on a confirmed stay: %+v %v", res, err)
	}
	if res, err := hold(stayReq(s.rt, s.plan, "2027-06-20", "2027-06-22")); err != nil || res.Status != "held" {
		t.Errorf("other dates are free: %+v %v", res, err)
	}
}

// A payment that comes after the room went to someone else is refunded and the
// nights stay the other guest's.
func TestLateWebhookNoDoubleBooking(t *testing.T) {
	s := openRaceShop(t, 1)
	first := s.holdLocation(t, raceFormToken(t))
	s.details(t, first.Query().Get("t"), "now")
	firstID := count(t, s.pgEnvT, `SELECT id FROM stay_bookings ORDER BY id LIMIT 1`)

	s.lapseEverything(t)
	if err := expireStep(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights`); n != 0 {
		t.Fatalf("%d nights left after the expiry", n)
	}

	second := s.holdLocation(t, raceFormToken(t))
	if second.Path != pathDetails {
		t.Fatalf("the second guest did not get the room: %s", second)
	}
	if next := s.details(t, second.Query().Get("t"), "hotel"); next.Path != pathConfirmed {
		t.Fatalf("the second guest's booking is not confirmed: %s", next)
	}
	secondID := count(t, s.pgEnvT, `SELECT id FROM stay_bookings ORDER BY id DESC LIMIT 1`)
	if secondID == firstID {
		t.Fatal("one booking only")
	}
	nights := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights`)
	if nights != 3 {
		t.Fatalf("%d nights, want 3", nights)
	}

	if status, body := s.paidHook(t, firstID, "cs_test_1", "evt_late"); status != http.StatusOK {
		t.Fatalf("webhook %d %q", status, body)
	}
	if b := s.view(t, firstID); b.Status != "attention" || b.Problem != problemLatePayment {
		t.Errorf("first booking = %+v", b)
	}
	if s.refunds.Load() != 1 {
		t.Errorf("%d refunds, want 1", s.refunds.Load())
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights`); n != nights {
		t.Errorf("%d nights after the late payment, was %d", n, nights)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_nights WHERE booking_id = $1`, secondID); n != 3 {
		t.Errorf("the second guest has %d nights, want 3", n)
	}
	if b := s.view(t, secondID); b.Status != "confirmed" {
		t.Errorf("second booking = %+v", b)
	}
	if !strings.Contains(strings.Join(mailKindsPG(t), ","), mailLateRefund) {
		t.Error("the guest was not told about the refund")
	}
}

func mailKindsPG(t *testing.T) []string {
	t.Helper()
	var kinds []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(kind ORDER BY id), '[]'::jsonb) FROM stay_mail_queue`, &kinds); err != nil {
		t.Fatal(err)
	}
	return kinds
}

// A form token works once: the same form posted again takes no second room.
func TestHoldFormTokenReplay(t *testing.T) {
	s := openRaceShop(t, 3)
	ft := raceFormToken(t)
	if first := s.holdLocation(t, ft); first.Path != pathDetails {
		t.Fatalf("first post: %s", first)
	}
	if again := s.holdLocation(t, ft); again.Path != pathBook || again.Query().Get("step") != "" {
		t.Errorf("replayed post: %s", again)
	}
	if n := count(t, s.pgEnvT, `SELECT count(*) FROM stay_bookings`); n != 1 {
		t.Errorf("%d bookings from one token, want 1", n)
	}
}
