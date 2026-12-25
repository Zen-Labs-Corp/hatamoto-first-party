package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	hookEntry = `{"id":"e1","schema_slug":"listing","name":"4 Orchard Row","status":"published","url":"https://site.example/entries/orchard-row",` +
		`"attributes":{"contact":["c1"],"price":425000,"town":"Kingsbridge","address_line":"4 Orchard Row","location_precision":"exact","postcode":"TQ7 1AA","gallery":["/media/a.jpg"]}}`
	enquirerPhone   = "07700 900123"
	enquirerMessage = "Is the garden south facing?"
)

// submit runs form.submitted through the guest dispatcher.
func submit(t *testing.T, ev sdk.FormSubmittedEvent) {
	t.Helper()
	in, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guest.Handle(sdk.FormSubmitted.Export(), in); err != nil {
		t.Fatalf("form.submitted returned an error: %v", err)
	}
}

func enquiryEvent(path string) sdk.FormSubmittedEvent {
	return sdk.FormSubmittedEvent{
		FormSlug: "listing-enquiry", SubmissionID: "sub-1", SourcePath: path,
		Fields: map[string]any{
			"name": "Ann Example", "email": "ann@example.com", "phone": enquirerPhone,
			"message": enquirerMessage, "kind": "viewing", "preferred_times": "Saturday",
		},
	}
}

// enquiryHost is a mail host with the orchard entry, its contact, and a db that
// stores new submissions once.
func enquiryHost(t *testing.T, settings string) (*mailHost, *[]call) {
	h := newMailHost(t)
	h.settings = settings
	h.siteInfo = `{"title":"Example Homes"}`
	h.entities = func(fn string, a map[string]any) (string, error) {
		switch {
		case a["path"] == "/entries/orchard-row":
			return hookEntry, nil
		case a["id"] == "c1":
			return personJo, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound}
	}
	stored := map[string]bool{}
	var updates []call
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH ins AS"):
			id := c.args[0].(string)
			if stored[id] {
				return "null", nil
			}
			stored[id] = true
			return "7", nil
		case strings.HasPrefix(c.sql, "UPDATE lst_enquiries"):
			updates = append(updates, c)
		}
		return "null", nil
	}
	return h, &updates
}

func recipients(h *mailHost) []string {
	var to []string
	for _, m := range h.sent {
		to = append(to, m.To)
	}
	return to
}

func TestEnquiryRoutesToContactWithCopyAndReply(t *testing.T) {
	h, updates := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	submit(t, enquiryEvent("/entries/orchard-row"))
	if got := strings.Join(recipients(h), ","); got != "jo@example.com,owner@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
	if h.sent[0].Subject != "Viewing request: 4 Orchard Row, Kingsbridge" || h.sent[1].Subject != "Copy: "+h.sent[0].Subject {
		t.Errorf("subjects = %q, %q", h.sent[0].Subject, h.sent[1].Subject)
	}
	for _, want := range []string{"Ann Example", "ann@example.com", enquirerPhone, enquirerMessage, "Submission id: sub-1"} {
		if !strings.Contains(h.sent[0].Text, want) {
			t.Errorf("staff mail lacks %q", want)
		}
	}
	reply := h.sent[2]
	for _, want := range []string{"4 Orchard Row", "£425,000", "4 Orchard Row, Kingsbridge, TQ7 1AA"} {
		if !strings.Contains(reply.Text, want) {
			t.Errorf("reply lacks %q: %s", want, reply.Text)
		}
	}
	if !strings.Contains(reply.HTML, "https://site.example/media/a.jpg") {
		t.Errorf("reply has no photo: %s", reply.HTML)
	}
	for _, leak := range []string{"Ann", enquirerPhone, enquirerMessage, "Saturday"} {
		if strings.Contains(reply.Text, leak) || strings.Contains(reply.HTML, leak) {
			t.Errorf("reply echoes %q", leak)
		}
	}
	var insert call
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH ins AS") {
			insert = c
		}
	}
	if insert.args[2] != "e1" || insert.args[3] != "c1" || insert.args[4] != "viewing" || insert.args[5] != "contact" {
		t.Errorf("insert args = %v", insert.args)
	}
	if len(*updates) != 1 {
		t.Fatalf("%d updates", len(*updates))
	}
	if a := (*updates)[0].args; a[0] != int64(7) || a[1] != "contact" || a[2] != "sent" || a[3] != "sent" {
		t.Errorf("update args = %v", a)
	}
}

func TestEnquiryOwnerCopyOff(t *testing.T) {
	h, _ := enquiryHost(t, `{"owner_email":"owner@example.com","owner_copy":false}`)
	submit(t, enquiryEvent("/entries/orchard-row"))
	if got := strings.Join(recipients(h), ","); got != "jo@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
}

func TestEnquiryOwnerEqualsContact(t *testing.T) {
	h, _ := enquiryHost(t, `{"owner_email":"JO@example.com"}`)
	submit(t, enquiryEvent("/entries/orchard-row"))
	if got := strings.Join(recipients(h), ","); got != "jo@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
}

func TestEnquiryNoRecipientFromSubmissionFields(t *testing.T) {
	h, _ := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	ev := enquiryEvent("//attacker.example/../entries/orchard-row")
	ev.Fields["contact_email"] = "attacker2@example.com"
	ev.Fields["to"] = "attacker3@example.com"
	ev.Fields["owner_email"] = "attacker4@example.com"
	submit(t, ev)
	if got := strings.Join(recipients(h), ","); got != "owner@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
}

func TestEnquiryIgnoredSubmissions(t *testing.T) {
	h, _ := enquiryHost(t, `{}`)
	ev := enquiryEvent("/entries/orchard-row")
	ev.FormSlug = "contact"
	submit(t, ev)
	ev = enquiryEvent("/entries/orchard-row")
	ev.SubmissionID = ""
	submit(t, ev)
	if len(h.sent) != 0 || len(h.calls) != 0 || len(h.entityCalls) != 0 {
		t.Errorf("sent %d, db calls %d, entity calls %d", len(h.sent), len(h.calls), len(h.entityCalls))
	}
}

func TestEnquiryDuplicateDeliverySendsNothingTwice(t *testing.T) {
	h, updates := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	submit(t, enquiryEvent("/entries/orchard-row"))
	first := len(h.sent)
	submit(t, enquiryEvent("/entries/orchard-row"))
	if len(h.sent) != first || len(*updates) != 1 {
		t.Errorf("sent %d then %d, updates %d", first, len(h.sent), len(*updates))
	}
}

func TestEnquiryDBErrorStillMails(t *testing.T) {
	h, updates := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH ins AS") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(c)
	}
	submit(t, enquiryEvent("/entries/orchard-row"))
	if len(h.sent) != 3 || len(*updates) != 0 {
		t.Errorf("sent %d updates %d", len(h.sent), len(*updates))
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "sub-1") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestEnquiryMailUnavailableKeepsRow(t *testing.T) {
	h, updates := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	h.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	submit(t, enquiryEvent("/entries/orchard-row"))
	if len(*updates) != 1 {
		t.Fatalf("%d updates", len(*updates))
	}
	if a := (*updates)[0].args; a[1] != "contact" || a[2] != "unavailable" || a[3] != "unavailable" {
		t.Errorf("update args = %v", a)
	}
}

func TestEnquiryRateLimitedCopyOnly(t *testing.T) {
	h, updates := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	h.sendErr = func(n int) error {
		if n == 2 {
			return &sdk.HostError{Code: sdk.ErrRateLimited}
		}
		return nil
	}
	submit(t, enquiryEvent("/entries/orchard-row"))
	if a := (*updates)[0].args; a[2] != "rate_limited" || a[3] != "sent" {
		t.Errorf("update args = %v", a)
	}
}

func TestEnquiryNoRecipientStoresRow(t *testing.T) {
	h, updates := enquiryHost(t, `{}`)
	submit(t, enquiryEvent("/about"))
	if got := strings.Join(recipients(h), ","); got != "ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
	if a := (*updates)[0].args; a[1] != "none" || a[2] != "none" || a[3] != "sent" {
		t.Errorf("update args = %v", a)
	}
}

func TestEnquiryInvalidEnquirerAddress(t *testing.T) {
	h, updates := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	ev := enquiryEvent("/entries/orchard-row")
	ev.Fields["email"] = "Ann <ann@example.com>"
	submit(t, ev)
	if len(h.sent) != 2 {
		t.Errorf("sent %d", len(h.sent))
	}
	if a := (*updates)[0].args; a[3] != "none" {
		t.Errorf("update args = %v", a)
	}
}

func TestEnquiryNoSubmissionValueInSQLArgsOrLogs(t *testing.T) {
	h, _ := enquiryHost(t, `{"owner_email":"owner@example.com"}`)
	h.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	submit(t, enquiryEvent("/entries/orchard-row"))
	secrets := []string{"ann@example.com", "Ann", enquirerPhone, enquirerMessage}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
		for _, a := range c.args {
			for _, s := range secrets {
				if strings.Contains(strings.ToLower(jsonString(a)), strings.ToLower(s)) {
					t.Errorf("db arg %v holds %q", a, s)
				}
			}
		}
	}
	for _, l := range h.logs {
		for _, s := range secrets {
			if strings.Contains(l, s) {
				t.Errorf("log %q holds %q", l, s)
			}
		}
	}
	if len(h.logs) == 0 {
		t.Error("expected mail failure log lines")
	}
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
