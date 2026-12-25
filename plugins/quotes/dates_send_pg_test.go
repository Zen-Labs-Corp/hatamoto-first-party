package main

import (
	"net/http"
	"strconv"
	"testing"
)

// Sending a quote with a hold, a resend that moves the hold to the new
// version, and a send whose hold is refused.
func TestPGQuoteSendHolds(t *testing.T) {
	e := openPG(t)
	e.settings = `{"resource_type":"room","currency":"GBP"}`
	seedResources(t, e)
	day := guardDay(4)
	draft := draftInput{Lines: []quoteLine{{Description: "Hire", QtyH: 100, UnitPriceMinor: 100000}}}

	newQuote := func(sub string) (int64, int64) {
		seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ('Customer '||$1::text, $1::text||'@example.com', $1::text||'@example.com')`, sub)
		seed(t, e, `INSERT INTO requests (form_id, form_slug, submission_id, customer_id, status, submitted_at)
			SELECT 'f', 'quote-request', $1::text, id, 'new', now() FROM customers WHERE email_key = $1::text||'@example.com'`, sub)
		reqID := count(t, e, `SELECT id FROM requests WHERE submission_id = $1`, sub)
		id, err := createQuote(reqID, "Q-")
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := saveDraft(id, 1, draft); err != nil || !ok {
			t.Fatalf("save = %v, %v", ok, err)
		}
		return reqID, id
	}
	send := func(id int64, rev int, body string) map[string]any {
		t.Helper()
		resp := serveQuoteSend(req(owner, strconv.FormatInt(id, 10), body))
		if resp.Status != http.StatusOK {
			t.Fatalf("send = %d %s", resp.Status, resp.Body)
		}
		return replyMap(t, resp)
	}

	reqA, qa := newQuote("a")
	got := send(qa, 2, `{"rev":2,"hold":{"resource":"hall","date":"`+day+`"}}`)
	if got["hold"] != "held" || got["version"] != 1.0 {
		t.Fatalf("reply = %v", got)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'hall' AND date = $1::date AND state = 'held' AND hold_version = 1 AND request_id = $2 AND quote_id = $3`, day, reqA, qa); n != 1 {
		t.Fatalf("hold rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM quotes WHERE id = $1 AND date_resource = 'hall' AND date_on = $2::date`, qa, day); n != 1 {
		t.Error("the quote does not remember its date")
	}
	view := &clientQuote{ID: qa}
	s, _ := loadSettings()
	if err := attachHold(view, s); err != nil || view.Hold == nil || view.Hold.State != "held" || view.Hold.ResourceName != "Hall" || view.Hold.Date != day {
		t.Fatalf("hold view = %+v, %v", view.Hold, err)
	}

	// A new version follows the hold, with or without a hold in the body.
	if ok, err := saveDraft(qa, 0, draft); err != nil || !ok {
		t.Fatalf("save v2 = %v, %v", ok, err)
	}
	rev := int(count(t, e, `SELECT rev FROM quote_versions WHERE quote_id = $1 AND sent_at IS NULL`, qa))
	got = send(qa, rev, `{"rev":`+strconv.Itoa(rev)+`}`)
	if got["hold"] != "held" || got["version"] != 2.0 {
		t.Fatalf("resend reply = %v", got)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE request_id = $1 AND hold_version = 2`, reqA); n != 1 {
		t.Error("the hold did not move to version 2")
	}

	// Another request cannot hold the same date; the send still goes out.
	_, qb := newQuote("b")
	got = send(qb, 2, `{"rev":2,"hold":{"resource":"lawn","date":"`+day+`"}}`)
	if got["hold"] != "taken" || got["ok"] != true {
		t.Fatalf("refused hold reply = %v", got)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date`, day); n != 3 {
		t.Errorf("rows = %d, the refused hold wrote something", n)
	}
	// No hold asked: nothing changes and the reply has no hold.
	_, qc := newQuote("c")
	if got = send(qc, 2, `{"rev":2}`); got["hold"] != nil {
		t.Errorf("reply = %v", got)
	}
}
