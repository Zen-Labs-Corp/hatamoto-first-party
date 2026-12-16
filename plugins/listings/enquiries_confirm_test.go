package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const confirmRow = `{"submission_id":"s1","form_slug":"listing-enquiry","entity_id":"e1"}`

// confirmHost wires the fakes of the confirm route: a mail host, one
// submission and one entry at the given url.
func confirmHost(t *testing.T, entryURL string, data map[string]any) *mailHost {
	h := newMailHost(t)
	h.answer = func(call) (string, error) { return confirmRow, nil }
	h.entities = func(fn string, a map[string]any) (string, error) {
		return `{"id":"e1","schema_slug":"listing","name":"4 Orchard Row","status":"published","url":"` + entryURL +
			`","attributes":{"town":"Leeds","address_line":"4 Orchard Row"}}`, nil
	}
	withFormData(t, []string{"s1"}, map[string]map[string]any{"s1": data}, nil)
	return h
}

func confirmAt(t *testing.T, user *sdk.HTTPUser, id, body string) (int, map[string]any) {
	return enqPost(t, "/admin/enquiries/{id}/confirm", map[string]string{"id": id}, user, body)
}

const confirmBody = `{"at":"2027-01-14T10:30:00+00:00"}`

func TestConfirmBooksAndMails(t *testing.T) {
	for _, u := range []*sdk.HTTPUser{owner, editor} {
		h := confirmHost(t, "https://example.com/entries/orchard-row", map[string]any{"email": "ada@example.com", "name": "Ada"})
		code, body := confirmAt(t, u, "5", confirmBody)
		if code != http.StatusOK || body["ok"] != true || body["confirm_mail"] != "sent" || body["ics_link"] != true ||
			body["confirmed_at"] != "2027-01-14T10:30:00Z" {
			t.Fatalf("%s: %d %v", u.Role, code, body)
		}
		calls := h.dbCalls()
		if len(calls) != 3 || calls[1].args[0] != "5" || calls[1].args[1] != "2027-01-14T10:30:00Z" ||
			calls[2].args[0] != "5" || calls[2].args[1] != "sent" {
			t.Fatalf("db calls = %+v", calls)
		}
		for _, c := range calls {
			assertGuardWords(t, c.sql)
		}
		if len(h.sent) != 1 {
			t.Fatalf("sent %d", len(h.sent))
		}
		m := h.sent[0]
		if m.To != "ada@example.com" || m.Subject != "Your viewing is confirmed: Thu 14 Jan, 10:30" {
			t.Errorf("mail = %+v", m)
		}
		_, tail, ok := strings.Cut(m.Text, "https://example.com/p/listings/ics/")
		if !ok {
			t.Fatalf("no link in %q", m.Text)
		}
		tok := strings.Fields(tail)[0]
		key, _ := hmacSecret()
		id, expired, ok := verifyICS(key, tok)
		if !ok || expired || id != 5 || !strings.Contains(tok, "."+strconv.FormatInt(now().Add(icsLifetime).Unix(), 10)+".") {
			t.Errorf("token %q: id %d expired %v ok %v", tok, id, expired, ok)
		}
		if strings.Contains(m.Text+m.HTML, "Ada") {
			t.Error("the mail repeats the enquirer's name")
		}
		for _, l := range h.logs {
			if strings.Contains(l, "@") {
				t.Errorf("log carries an address: %q", l)
			}
		}
	}
}

// The fake row carries kind only when the UPDATE asks for it, so dropping it
// from RETURNING turns a test drive confirmation back into a viewing one.
func TestConfirmNamesNonViewingKind(t *testing.T) {
	h := confirmHost(t, "https://example.com/entries/orchard-row", map[string]any{"email": "ada@example.com"})
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "RETURNING") && strings.Contains(c.sql, "'kind', kind") {
			return `{"submission_id":"s1","form_slug":"listing-enquiry","entity_id":"e1","kind":"test_drive"}`, nil
		}
		return confirmRow, nil
	}
	if code, body := confirmAt(t, owner, "5", confirmBody); code != http.StatusOK || body["confirm_mail"] != "sent" {
		t.Fatalf("%d %v", code, body)
	}
	if len(h.sent) != 1 || strings.Contains(h.sent[0].Subject, "viewing") {
		t.Fatalf("mail = %+v", h.sent)
	}
}

func TestConfirmNoOriginNoLink(t *testing.T) {
	h := confirmHost(t, "", map[string]any{"email": "ada@example.com"})
	code, body := confirmAt(t, owner, "5", confirmBody)
	if code != http.StatusOK || body["ics_link"] != false || body["confirm_mail"] != "sent" {
		t.Fatalf("%d %v", code, body)
	}
	if strings.Contains(h.sent[0].Text, "ics/") {
		t.Errorf("link without an origin: %q", h.sent[0].Text)
	}
}

func TestConfirmNoRecipient(t *testing.T) {
	for _, data := range []map[string]any{{"email": "not an address"}, {}} {
		h := confirmHost(t, "https://example.com/x", data)
		code, body := confirmAt(t, owner, "5", confirmBody)
		if code != http.StatusOK || body["confirm_mail"] != "none" || len(h.sent) != 0 {
			t.Errorf("%d %v sent %d", code, body, len(h.sent))
		}
	}
	// The submission is gone.
	h := confirmHost(t, "https://example.com/x", nil)
	withFormData(t, nil, nil, nil)
	if code, body := confirmAt(t, owner, "5", confirmBody); code != http.StatusOK || body["confirm_mail"] != "none" || len(h.sent) != 0 {
		t.Errorf("gone: %d %v", code, body)
	}
}

func TestConfirmMailUnavailable(t *testing.T) {
	h := confirmHost(t, "https://example.com/x", map[string]any{"email": "ada@example.com"})
	h.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	code, body := confirmAt(t, owner, "5", confirmBody)
	if code != http.StatusOK || body["confirm_mail"] != "unavailable" {
		t.Errorf("%d %v", code, body)
	}
	if c := h.dbCalls(); c[len(c)-1].args[1] != "unavailable" {
		t.Errorf("saved %v", c[len(c)-1].args)
	}
}

func TestConfirmRefusals(t *testing.T) {
	h := confirmHost(t, "https://example.com/x", map[string]any{"email": "ada@example.com"})
	for _, body := range []string{
		`{"at":"2027-01-14 10:30"}`, `{"at":"2027-01-14T10:30:00"}`, `{"at":""}`, `{}`,
		`{"at":"2026-12-30T10:30:00Z"}`, `{"at":"2028-03-01T10:30:00Z"}`, `{"at":"2027-01-14T10:30:00Z","x":1}`, `nope`,
	} {
		if code, _ := confirmAt(t, owner, "5", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
	if code, _ := confirmAt(t, owner, "x", confirmBody); code != http.StatusNotFound {
		t.Errorf("bad id: %d", code)
	}
	if code, _ := confirmAt(t, owner, "9999999999999999999", confirmBody); code != http.StatusNotFound {
		t.Errorf("id past int64: %d", code)
	}
	if code, _ := confirmAt(t, nil, "5", confirmBody); code != http.StatusForbidden {
		t.Errorf("no user: %d", code)
	}
	if len(h.dbCalls()) != 0 || len(h.sent) != 0 {
		t.Error("work done for a refused request")
	}
}

func TestConfirmNoRowAndDBError(t *testing.T) {
	h := confirmHost(t, "https://example.com/x", map[string]any{"email": "ada@example.com"})
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery {
			return jsonInto(`{"rows":[]}`, out)
		}
		return inner(fn, args, out)
	}
	if code, _ := confirmAt(t, owner, "5", confirmBody); code != http.StatusNotFound {
		t.Errorf("no row: %d", code)
	}
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery {
			return errors.New("database: secret")
		}
		return inner(fn, args, out)
	}
	res, _ := serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/enquiries/{id}/confirm", PathValues: map[string]string{"id": "5"}, User: owner, Body: confirmBody})
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") || len(h.sent) != 0 {
		t.Errorf("%d %q", res.Status, res.Body)
	}
}

// A submission the search did not reach (older than the page cap) must not
// book the row while mailing nobody: the route refuses and changes nothing.
func TestConfirmSearchCapHitRefusesAndChangesNothing(t *testing.T) {
	h := confirmHost(t, "https://example.com/x", map[string]any{"email": "ada@example.com"})
	order := ids("n", 0, 20*subPageSize+50) // s1 lies beyond the 20-page cap
	data := map[string]map[string]any{}
	for _, id := range order {
		data[id] = map[string]any{}
	}
	withFormData(t, order, data, nil)
	code, body := confirmAt(t, owner, "5", confirmBody)
	if code != http.StatusServiceUnavailable || body["ok"] == true {
		t.Fatalf("%d %v", code, body)
	}
	for _, c := range h.dbCalls() {
		if strings.HasPrefix(c.sql, "UPDATE") {
			t.Errorf("row changed: %s", c.sql)
		}
	}
	if len(h.sent) != 0 {
		t.Errorf("sent %d", len(h.sent))
	}
}
