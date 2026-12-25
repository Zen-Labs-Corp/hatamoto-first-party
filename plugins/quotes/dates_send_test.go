package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestQuoteSendWithDatesOffIgnoresTheHold(t *testing.T) {
	h := quoteHost(t, quoteDoc("ada@example.com", "new", oneLineDraft, "null"))
	r := req(owner, "7", `{"rev":2,"hold":{"resource":"hall","date":"2030-03-20"}}`)
	resp := serveQuoteSend(r)
	if resp.Status != http.StatusOK {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	if _, has := replyMap(t, resp)["hold"]; has {
		t.Error("the reply names a hold with dates off")
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "dates") || strings.Contains(c.sql, "resources_cache") {
			t.Errorf("a date statement ran with dates off: %.80s", c.sql)
		}
	}
}

func holdQuote(held *holdView) *clientQuote {
	cq := &clientQuote{ID: 7, Ref: "Q-1042", RequestStatus: "quoted", CustomerName: "Priya Shah", Latest: briefVersion(), Hold: held}
	cq.Latest.ValidUntil = "2027-01-14"
	return cq
}

func holdPage(cq *clientQuote, pageState string) map[string]any {
	at := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	return quoteContent(cq, settings{}, strings.Repeat("t", 43), pageState, cq.Latest, at, "UTC")
}

func TestQuotePageHoldBanner(t *testing.T) {
	held := &holdView{State: "held", Date: "2027-03-20", ExpiresAt: "2027-01-14T00:00:00Z", Resource: "hall", ResourceName: "Hall"}
	out := renderSection(t, "quotes_quote", holdPage(holdQuote(held), ""))
	if !strings.Contains(out, `class="hm-quotes-hold-banner"`) || !strings.Contains(out, "Your date is held for you until 13 January 2027.") {
		t.Errorf("held page lacks the banner: %.300s", out)
	}
	if strings.Contains(out, "waiting") {
		t.Error("the queue note shows with nobody waiting")
	}
	held.Queue = 2
	out = renderSection(t, "quotes_quote", holdPage(holdQuote(held), ""))
	if !strings.Contains(out, "Another request is waiting for this date.") {
		t.Errorf("queue note = %.300s", out)
	}
	booked := &holdView{State: "booked", Date: "2027-03-20"}
	if out := renderSection(t, "quotes_quote", holdPage(holdQuote(booked), "")); !strings.Contains(out, "Date secured. 20 March 2027 is yours.") {
		t.Errorf("booked page = %.300s", out)
	}
	// An ended hold, no hold, and a closed quote show no banner.
	ended := &holdView{State: "held", Date: "2027-03-20", ExpiresAt: "2027-01-09T00:00:00Z"}
	for name, cq := range map[string]*clientQuote{"ended": holdQuote(ended), "none": holdQuote(nil)} {
		if out := renderSection(t, "quotes_quote", holdPage(cq, "")); strings.Contains(out, `class="hm-quotes-hold-banner"`) {
			t.Errorf("%s: banner shown", name)
		}
	}
	lost := holdQuote(held)
	lost.RequestStatus, lost.LostReason = "lost", "expired"
	if out := renderSection(t, "quotes_quote", holdPage(lost, "")); strings.Contains(out, `class="hm-quotes-hold-banner"`) {
		t.Error("banner on an expired quote")
	}
}

func TestQuotePageHoldShortBanner(t *testing.T) {
	cq := holdQuote(&holdView{State: "held", Date: "2027-03-20", ExpiresAt: "2027-01-14T00:00:00Z"})
	cq.Acceptance = &acceptanceRow{ID: 3, State: "pending", Ticked: []int{}}
	c := holdPage(cq, "holdshort")
	if c["state"] != "nopay" || !strings.Contains(fmt.Sprint(c["banner_text"]), "Ask us to extend your hold before paying.") {
		t.Errorf("content = %v / %v", c["state"], c["banner_text"])
	}
}

func TestPageHoldNeedsNoQueryWithDatesOff(t *testing.T) {
	cq := holdQuote(nil)
	h := newFakeHost(t)
	if err := attachHold(cq, settings{}); err != nil || len(h.calls) != 0 || cq.Hold != nil {
		t.Errorf("attachHold with dates off: %v, %d calls", err, len(h.calls))
	}
}
