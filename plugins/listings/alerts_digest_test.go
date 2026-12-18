package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// entrySeed is one lst_entries row; empty time fields stay null (listed_at
// defaults to a year before the test clock).
type entrySeed struct {
	id, name, status, prevStatus     string
	price, prevPrice                 int64
	listed, priceChanged, statusDone string
	path                             string
}

func seedEntry(t *testing.T, e *pgEnvT, en entrySeed) {
	t.Helper()
	if en.status == "" {
		en.status = "available"
	}
	if en.listed == "" {
		en.listed = ago(365 * day)
	}
	if en.name == "" {
		en.name = "Entry " + en.id
	}
	nz := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	var prevPrice, prevStatus any
	if en.prevPrice > 0 {
		prevPrice = en.prevPrice
	}
	if en.prevStatus != "" {
		prevStatus = en.prevStatus
	}
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, price_minor, currency, name, path, listed_at, previous_price_minor, price_changed_at, previous_status, status_changed_at)
 VALUES ($1, 'property', $2, $3, 'GBP', $4, $5, $6::timestamptz, $7, $8::timestamptz, $9, $10::timestamptz)`,
		en.id, en.status, en.price, en.name, en.path, en.listed, prevPrice, nz(en.priceChanged), prevStatus, nz(en.statusDone))
}

// realClock runs the test on the real clock: the digest advances an alert to
// the database time, which a fixed test clock would not match.
func realClock(t *testing.T) { withClock(t, time.Now) }

// ISC-9: new matches, price drops and back-on-market entries since the check,
// never a hidden or archived entry.
func TestPGDigestTriggers(t *testing.T) {
	e, mm := cronPG(t, 360)
	realClock(t)
	checked := ago(day)
	seedAlert(t, e, alertSeed{checked: checked, confirmed: ago(30 * day)})
	seedEntry(t, e, entrySeed{id: "new1", name: "Newly Listed", listed: ago(time.Hour), price: 30000000, path: "/homes/new1"})
	seedEntry(t, e, entrySeed{id: "old1", name: "Listed Before", listed: ago(2 * day)})
	seedEntry(t, e, entrySeed{id: "drop1", name: "Cheaper Now", price: 31000000, prevPrice: 33000000, priceChanged: ago(time.Hour)})
	seedEntry(t, e, entrySeed{id: "rise1", name: "Dearer Now", price: 35000000, prevPrice: 33000000, priceChanged: ago(time.Hour)})
	seedEntry(t, e, entrySeed{id: "olddrop", name: "Dropped Long Ago", price: 1, prevPrice: 2, priceChanged: ago(2 * day)})
	seedEntry(t, e, entrySeed{id: "back1", name: "Back From Sold", status: "available", prevStatus: "sold", statusDone: ago(time.Hour)})
	seedEntry(t, e, entrySeed{id: "back2", name: "Back From Offer", status: "available", prevStatus: "under_offer", statusDone: ago(time.Hour)})
	seedEntry(t, e, entrySeed{id: "off1", name: "Gone Under Offer", status: "under_offer", prevStatus: "available", statusDone: ago(time.Hour)})
	seedEntry(t, e, entrySeed{id: "hid1", name: "Withdrawn Entry", status: "withdrawn", listed: ago(time.Hour)})
	seedEntry(t, e, entrySeed{id: "arc1", name: "Sold Entry", status: "sold", listed: ago(time.Hour)})
	seedEntry(t, e, entrySeed{id: "hdrop", name: "Withdrawn Drop", status: "withdrawn", price: 1, prevPrice: 2, priceChanged: ago(time.Hour)})
	if err := onAlerts(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(mm.sent) != 1 {
		t.Fatalf("mails = %d", len(mm.sent))
	}
	text := mm.sent[0].Text
	for _, want := range []string{"Newly Listed", "Cheaper Now", "Back From Sold", "Back From Offer", "https://shop.example/homes/new1"} {
		if !strings.Contains(text, want) {
			t.Errorf("digest lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"Listed Before", "Dearer Now", "Dropped Long Ago", "Gone Under Offer", "Withdrawn", "Sold Entry"} {
		if strings.Contains(text, not) {
			t.Errorf("digest holds %q", not)
		}
	}
	if !strings.HasPrefix(mm.sent[0].Subject, "4 new matches") {
		t.Errorf("subject %q", mm.sent[0].Subject)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alert_sends`); n != 4 {
		t.Errorf("sends = %d, want 4", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE last_sent_at IS NOT NULL AND checked_at > $1::timestamptz`, checked); n != 1 {
		t.Error("alert not advanced")
	}
	// The next run finds nothing new.
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 1 {
		t.Errorf("second run mailed: %d", len(mm.sent))
	}
}

func TestPGDigestOnlyDropHasPriceSubject(t *testing.T) {
	e, mm := cronPG(t, 360)
	realClock(t)
	seedAlert(t, e, alertSeed{checked: ago(day), confirmed: ago(30 * day)})
	seedEntry(t, e, entrySeed{id: "d", name: "7 Quay Street", price: 31000000, prevPrice: 33000000, priceChanged: ago(time.Hour)})
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 1 || mm.sent[0].Subject != "Price reduced: 7 Quay Street, now £310,000" {
		t.Fatalf("mails = %+v", mm.sent)
	}
}

func TestPGDigestSkipsEntriesAlreadySent(t *testing.T) {
	e, mm := cronPG(t, 360)
	realClock(t)
	seedAlert(t, e, alertSeed{checked: ago(day), confirmed: ago(30 * day)})
	seedEntry(t, e, entrySeed{id: "n1", listed: ago(time.Hour)})
	seed(t, e, `INSERT INTO lst_alert_sends (alert_id, entity_id) SELECT id, 'n1' FROM lst_alerts`)
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 0 {
		t.Errorf("mails = %d", len(mm.sent))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE checked_at > $1::timestamptz`, ago(day)); n != 1 {
		t.Error("check time not advanced when nothing matched")
	}
}

// The digest shows 12 cards and counts the rest; an alert with no search page
// has no link to it.
func TestPGDigestMoreCountAndLink(t *testing.T) {
	e, mm := cronPG(t, 360)
	realClock(t)
	seedAlert(t, e, alertSeed{checked: ago(day), confirmed: ago(30 * day), filters: `{"v":1,"path":"/homes","title":"T","filters":[],"fixed":{},"q":{},"iat":0}`})
	seedAlert(t, e, alertSeed{checked: ago(day), confirmed: ago(30 * day)})
	for i := range 15 {
		seedEntry(t, e, entrySeed{id: fmt.Sprintf("e%02d", i), name: fmt.Sprintf("Card %02d", i), listed: ago(time.Duration(i+1) * time.Minute)})
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 2 {
		t.Fatalf("mails = %d", len(mm.sent))
	}
	var withPath, noPath outMail
	for _, m := range mm.sent {
		if strings.Contains(m.Text, "https://shop.example/homes") {
			withPath = m
		} else {
			noPath = m
		}
	}
	for _, m := range []outMail{withPath, noPath} {
		if !strings.Contains(m.Text, "and 3 more") || strings.Count(m.Text, "New: Card") != 12 || strings.Contains(m.Text, "Card 12") {
			t.Errorf("digest cards wrong:\n%s", m.Text)
		}
	}
	if noPath.Text == "" || strings.Contains(noPath.Text, "See all") {
		t.Errorf("no-path digest has a search link:\n%s", noPath.Text)
	}
	if !strings.Contains(withPath.Text, "https://shop.example/homes\n") {
		t.Errorf("path digest lacks the link:\n%s", withPath.Text)
	}
}

// A1: no digest, renewal or match mail to an alert that is not active.
func TestPGDigestNeverMailsPendingOrStopped(t *testing.T) {
	e, mm := cronPG(t, 360)
	realClock(t)
	seedEntry(t, e, entrySeed{id: "n1", listed: ago(time.Minute)})
	seedAlert(t, e, alertSeed{status: "pending", created: ago(day), checked: ago(day), confirmSent: ago(time.Hour), confirmed: ago(400 * day)})
	seedAlert(t, e, alertSeed{status: "stopped", checked: ago(day), confirmed: ago(400 * day)})
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 0 {
		t.Errorf("mails = %+v", mm.sent)
	}
	// Once confirmed it is mailed.
	seed(t, e, `UPDATE lst_alerts SET status = 'active', confirmed_at = $1::timestamptz WHERE status = 'pending'`, ago(time.Minute))
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 1 {
		t.Errorf("confirmed alert mails = %d", len(mm.sent))
	}
}

// A4: 60 due alerts with a budget of 50 send 50; the rest go out next run.
func TestPGDigestBatchAndResume(t *testing.T) {
	e, mm := cronPG(t, 360)
	realClock(t)
	seedEntry(t, e, entrySeed{id: "n1", listed: ago(time.Minute)})
	for range 60 {
		seedAlert(t, e, alertSeed{checked: ago(day), confirmed: ago(30 * day)})
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 50 {
		t.Fatalf("first run sent %d, want 50", len(mm.sent))
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 60 {
		t.Errorf("after the second run %d sent, want 60", len(mm.sent))
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 60 {
		t.Errorf("a third run sent more: %d", len(mm.sent))
	}
}

// A4: the hourly quota (recipients_per_hour 360) bounds the batch together with
// the mails of the last hour, and a refusal stops the run.
func TestPGDigestQuotaAndRateLimited(t *testing.T) {
	e, mm := cronPG(t, 360)
	realClock(t)
	seedEntry(t, e, entrySeed{id: "n1", listed: ago(time.Minute)})
	for range 30 {
		seedAlert(t, e, alertSeed{checked: ago(day), confirmed: ago(30 * day)})
	}
	mm.sendErr = func(n int) error {
		if n == 10 {
			return &sdk.HostError{Code: sdk.ErrRateLimited, Message: "quota"}
		}
		return nil
	}
	_ = onAlerts(sdk.CronEvent{})
	if len(mm.sent) != 10 {
		t.Fatalf("attempts = %d, want 10 (9 sent, the 10th refused, then stop)", len(mm.sent))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE last_sent_at IS NOT NULL`); n != 9 {
		t.Errorf("alerts marked sent = %d, want 9", n)
	}
	mm.sendErr = nil
	_ = onAlerts(sdk.CronEvent{})
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE last_sent_at IS NOT NULL`); n != 30 {
		t.Errorf("alerts marked sent after the next run = %d, want 30", n)
	}
}

func TestPGDigestSchedule(t *testing.T) {
	cases := []struct {
		name    string
		at      time.Time
		freq    string
		checked string
		zone    string
		due     bool
	}{
		{"daily before 08:00", time.Date(2027, 1, 2, 7, 59, 0, 0, time.UTC), "daily", "2027-01-01T09:00:00Z", "", false},
		{"daily at 08:00", time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC), "daily", "2027-01-01T09:00:00Z", "", true},
		{"daily already checked today", time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC), "daily", "2027-01-02T08:05:00Z", "", false},
		{"daily site time ahead of UTC", time.Date(2027, 1, 1, 23, 30, 0, 0, time.UTC), "daily", "2027-01-01T09:00:00Z", "Asia/Tokyo", true},
		{"daily site time before 08:00", time.Date(2027, 1, 1, 20, 0, 0, 0, time.UTC), "daily", "2026-12-31T09:00:00Z", "Asia/Tokyo", false},
		{"weekly on Monday", time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC), "weekly", "2026-12-28T09:00:00Z", "", true},
		{"weekly on Friday", time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC), "weekly", "2026-12-25T09:00:00Z", "", false},
		{"instant any time", time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC), "instant", "2027-01-01T02:55:00Z", "", true},
		{"bad zone falls back to UTC", time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC), "daily", "2027-01-01T09:00:00Z", "Not/AZone", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := cronPG(t, 360)
			clockAt(t, c.at)
			inner := callHost
			callHost = func(fn string, args, out any) error {
				if fn == sdk.FnSiteInfo {
					if c.zone == "" {
						return &sdk.HostError{Code: sdk.ErrUnavailable}
					}
					return jsonInto(`{"time_zone":"`+c.zone+`"}`, out)
				}
				return inner(fn, args, out)
			}
			t.Cleanup(func() { callHost = inner })
			seedAlert(t, e, alertSeed{freq: c.freq, checked: c.checked, confirmed: "2026-06-01T00:00:00Z"})
			rows, err := listDue(10)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(rows) == 1; got != c.due {
				t.Errorf("due = %v, want %v", got, c.due)
			}
		})
	}
}

func TestDigestCardCarriesCompanyPlaceAndPay(t *testing.T) {
	pay := int64(4500000)
	row := searchRow{ID: "j", Name: "Tinsmith", Path: "/jobs/tinsmith", PriceMinor: &pay, Currency: "GBP",
		Card: &entryCard{Company: "Tinsmith Labs", Place: "Leeds", Period: "year"}}
	c := digestCard(defaultSettings(), "https://site.example", row)
	if c.Company != "Tinsmith Labs" || c.Address != "Leeds" || c.Price != "£45,000 a year" || c.Link != "https://site.example/jobs/tinsmith" {
		t.Errorf("card = %+v", c)
	}
	m := digestMail("https://site.example", alertRef{Email: "a@example.com", Token: strings.Repeat("a", 64), Title: "Jobs"}, []alertItem{{Card: c, Kind: "new"}}, 0)
	if !strings.Contains(m.HTML, "Tinsmith Labs") || !strings.Contains(m.Text, "Tinsmith Labs") {
		t.Errorf("mail lacks the company: %s", m.Text)
	}
}
