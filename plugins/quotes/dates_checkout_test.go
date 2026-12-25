package main

import (
	"errors"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestCheckoutExpiry(t *testing.T) {
	at := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	hold := func(d time.Duration) *holdView { return &holdView{ExpiresAt: at.Add(d).Format(time.RFC3339)} }
	for name, c := range map[string]struct {
		h    *holdView
		want time.Duration
		ok   bool
	}{
		"hold ends first":       {hold(3 * time.Hour), 3 * time.Hour, true},
		"24 hours caps it":      {hold(5 * 24 * time.Hour), 24 * time.Hour, true},
		"30 minutes is short":   {hold(30 * time.Minute), 0, false},
		"32 minutes":            {hold(32 * time.Minute), 32 * time.Minute, true},
		"under 30 minutes":      {hold(29 * time.Minute), 0, false},
		"already ended":         {hold(-time.Hour), 0, false},
		"unreadable expiry":     {&holdView{ExpiresAt: "soon"}, 0, false},
		"just under the 24 cap": {hold(23 * time.Hour), 23 * time.Hour, true},
	} {
		got, ok := checkoutExpiry(c.h, at)
		if ok != c.ok || (ok && !got.Equal(at.Add(c.want))) {
			t.Errorf("%s: %v %v, want %v %v", name, got, ok, at.Add(c.want), c.ok)
		}
	}
}

// holdEnv is a pending quote on a site with dates, holding date 9 until
// at+left. version is the hold version.
func holdCheckoutEnv(t *testing.T, left time.Duration) *clientEnv {
	t.Helper()
	e := newClientEnv(t, pendingAcceptance)
	e.settings = `{"resource_type":"room","stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testWebhookSecret + `"}`
	inner := e.answer
	e.answer = func(c call) (string, error) {
		if c.sql == clientHoldSQL {
			return `{"id":9,"date":"2027-03-20","resource":"hall","resource_name":"Hall","state":"held","version":2,"queue":0,"expires_at":"` +
				now().Add(left).UTC().Format(time.RFC3339) + `"}`, nil
		}
		return inner(c)
	}
	return e
}

func TestCheckoutWithAHoldCarriesTheDate(t *testing.T) {
	for name, c := range map[string]struct {
		left time.Duration
		want time.Duration
	}{"hold ends first": {3 * time.Hour, 3 * time.Hour}, "24 hours caps it": {72 * time.Hour, 24 * time.Hour}} {
		e := holdCheckoutEnv(t, c.left)
		if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=pay&t="+e.token {
			t.Fatalf("%s: location = %q", name, loc)
		}
		form, _ := url.ParseQuery(e.fetches[0]["body"].(string))
		if form.Get("metadata[date_id]") != "9" || form.Get("metadata[hold_version]") != "2" {
			t.Errorf("%s: metadata = %v", name, form)
		}
		if got := form.Get("expires_at"); got != strconv.FormatInt(now().Add(c.want).Unix(), 10) {
			t.Errorf("%s: expires_at = %s, want in %v", name, got, c.want)
		}
		w := e.writes()
		if len(w) != 1 || w[0].sql != insertPaymentSQL || w[0].args[8] != int64(9) {
			t.Errorf("%s: payment write = %+v", name, w)
		}
	}
}

func TestCheckoutRefusesAShortHold(t *testing.T) {
	e := holdCheckoutEnv(t, 20*time.Minute)
	if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=holdshort&t="+e.token {
		t.Errorf("location = %q", loc)
	}
	if len(e.fetches) != 0 || len(e.writes()) != 0 {
		t.Errorf("a short hold reached Stripe or the database: %d fetches, %v", len(e.fetches), e.writes())
	}
}

func TestCheckoutReuseNeedsTheSameHold(t *testing.T) {
	session := func(dateID string) string {
		return `{"id":1,"attempt":0,"session_id":"cs_test_0","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_0","status":"pending","date_id":` + dateID +
			`,"expires_at":"` + now().Add(20*time.Minute).UTC().Format(time.RFC3339) + `"}`
	}
	e := holdCheckoutEnv(t, 3*time.Hour)
	e.payment = session("9")
	e.location(e.post("/q/checkout", e.form(nil)))
	if len(e.fetches) != 0 {
		t.Errorf("a session for this hold was not reused: %d fetches", len(e.fetches))
	}
	e = holdCheckoutEnv(t, 3*time.Hour)
	e.payment = session("null")
	e.location(e.post("/q/checkout", e.form(nil)))
	if n := e.otherCalls("http.fetch"); n == 0 {
		t.Error("a session made without the hold was reused")
	}
}

func TestCheckoutWithDatesOffIsAsBefore(t *testing.T) {
	e := newClientEnv(t, pendingAcceptance)
	if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=pay&t="+e.token {
		t.Fatalf("location = %q", loc)
	}
	form, _ := url.ParseQuery(e.fetches[0]["body"].(string))
	if form.Get("metadata[date_id]") != "" || form.Get("expires_at") != strconv.FormatInt(now().Add(stripeSessionLife).Unix(), 10) {
		t.Errorf("form = %v", form)
	}
	for _, c := range e.dbCalls() {
		if c.sql == clientHoldSQL {
			t.Error("the hold was read with dates off")
		}
	}
	if w := e.writes(); len(w) != 1 || w[0].args[8] != int64(0) {
		t.Errorf("writes = %+v", w)
	}
}

func TestCheckoutMetadataCarriesThePaidVersion(t *testing.T) {
	e := holdCheckoutEnv(t, 3*time.Hour)
	inner := e.answer
	e.answer = func(c call) (string, error) {
		if c.sql == clientHoldSQL {
			return `{"id":9,"date":"2027-03-20","resource":"hall","state":"held","version":1,"queue":0,"expires_at":"` +
				now().Add(3*time.Hour).UTC().Format(time.RFC3339) + `"}`, nil
		}
		return inner(c)
	}
	e.location(e.post("/q/checkout", e.form(nil)))
	form, _ := url.ParseQuery(e.fetches[0]["body"].(string))
	if got := form.Get("metadata[hold_version]"); got != "2" { // the quote version, not the hold's 1
		t.Errorf("hold_version = %q", got)
	}
	var moved bool
	for _, c := range e.writes() {
		moved = moved || c.sql == followHoldSQL
	}
	if !moved {
		t.Error("the stale hold was not moved to the paid version")
	}
}

func TestCheckoutRefusesAHoldThatCannotFollowTheVersion(t *testing.T) {
	for name, fail := range map[string]func(*clientEnv){
		"db error": func(e *clientEnv) {
			inner := e.answer
			e.answer = func(c call) (string, error) {
				if c.sql == followHoldSQL {
					return "", errors.New("db down")
				}
				return inner(c)
			}
		},
		"no row moved": func(e *clientEnv) {
			e.affected = func(c call) int64 {
				if c.sql == followHoldSQL {
					return 0
				}
				return 1
			}
		},
	} {
		e := holdCheckoutEnv(t, 3*time.Hour)
		inner := e.answer
		e.answer = func(c call) (string, error) {
			if c.sql == clientHoldSQL {
				return `{"id":9,"date":"2027-03-20","resource":"hall","state":"held","version":1,"queue":0,"expires_at":"` +
					now().Add(3*time.Hour).UTC().Format(time.RFC3339) + `"}`, nil
			}
			return inner(c)
		}
		fail(e)
		if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=holdshort&t="+e.token {
			t.Errorf("%s: location = %q", name, loc)
		}
		if len(e.fetches) != 0 {
			t.Errorf("%s: reached Stripe", name)
		}
	}
}

func TestCheckoutRefusesATakenDate(t *testing.T) {
	e := newClientEnv(t, pendingAcceptance)
	e.settings = `{"resource_type":"room","stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testWebhookSecret + `"}`
	inner := e.answer
	e.answer = func(c call) (string, error) {
		if c.sql == dateTakenSQL {
			return "true", nil
		}
		return inner(c)
	}
	if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=datetaken&t="+e.token {
		t.Errorf("location = %q", loc)
	}
	if len(e.fetches) != 0 || len(e.writes()) != 0 {
		t.Error("a taken date reached Stripe or the database")
	}
}
