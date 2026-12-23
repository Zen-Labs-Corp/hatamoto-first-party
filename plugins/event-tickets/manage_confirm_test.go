package main

import (
	"errors"
	"html"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var manageLinkRe = regexp.MustCompile(`https://example\.org/p/event-tickets/manage/([0-9a-f]{64})`)

// manageHost wraps the mail host and records the manage_hash writes.
type manageHost struct {
	*mailHost
	updates [][]any
	failing bool
}

func newManageHost(t *testing.T, settings string) *manageHost {
	h := &manageHost{mailHost: newMailHost(t)}
	h.settings = settings
	h.entity = walkEntity
	h.order = `{"event_id":"p1","slot_id":5,"status":"paid","name":"Ana","email":"ana@example.com","anonymised":false,"tickets":[
{"code":"0123456789abcdef0123456789abcdef","type_name":"Adult"}]}`
	fakeSlots(walkFacts)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		if fn == sdk.FnDBExec && strings.HasPrefix(sql, "UPDATE orders SET manage_hash") {
			ar, _ := a["args"].([]any)
			h.updates = append(h.updates, ar)
			if h.failing {
				return errors.New("db down")
			}
			return nil
		}
		return inner(fn, args, out)
	}
	return h
}

func TestConfirmMailWithoutWindowHasNoManageLink(t *testing.T) {
	h := newManageHost(t, `{}`)
	m, ok, err := composeConfirm(7)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if strings.Contains(m.HTML, "Change or cancel") || strings.Contains(m.Text, "Change or cancel") || strings.Contains(m.HTML, "/manage/") {
		t.Error("a manage link without a window")
	}
	if len(h.updates) != 0 {
		t.Errorf("%d manage_hash writes without a window", len(h.updates))
	}
}

func TestConfirmMailIssuesTheManageLinkForANumberSetting(t *testing.T) {
	newManageHost(t, `{"cancel_hours":24}`)
	m, ok, err := composeConfirm(7)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	for _, body := range []string{html.UnescapeString(m.HTML), m.Text} {
		if got := manageLinkRe.FindAllStringSubmatch(body, -1); len(got) != 1 {
			t.Fatalf("%d manage links: %s", len(got), body)
		}
	}
}

func TestConfirmMailIssuesTheManageLink(t *testing.T) {
	h := newManageHost(t, `{"cancel_hours":"24"}`)
	m, ok, err := composeConfirm(7)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	var tok string
	for _, body := range []string{html.UnescapeString(m.HTML), m.Text} {
		got := manageLinkRe.FindAllStringSubmatch(body, -1)
		if len(got) != 1 || !strings.Contains(body, "Change or cancel") {
			t.Fatalf("%d manage links: %s", len(got), body)
		}
		if tok != "" && tok != got[0][1] {
			t.Error("HTML and text carry different tokens")
		}
		tok = got[0][1]
	}
	if len(h.updates) != 1 {
		t.Fatalf("%d manage_hash writes", len(h.updates))
	}
	u := h.updates[0]
	if u[0] != int64(7) || u[1] != manageHash(tok) {
		t.Errorf("args %v, want order 7 and the hash of the link token", u)
	}
	for _, v := range u {
		if v == tok {
			t.Error("the clear token reached the database")
		}
	}

	m2, _, _ := composeConfirm(7)
	got := manageLinkRe.FindStringSubmatch(html.UnescapeString(m2.HTML))
	if got == nil || got[1] == tok {
		t.Error("a second compose must issue a new token")
	}
}

func TestConfirmMailManageLinkNeedsALiveOrder(t *testing.T) {
	h := newManageHost(t, `{"cancel_hours":"24"}`)
	h.order = strings.Replace(h.order, `"paid"`, `"pending"`, 1)
	m, ok, _ := composeConfirm(7)
	if ok && strings.Contains(m.HTML, "/manage/") || len(h.updates) != 0 {
		t.Error("a pending order got a manage link")
	}
	h.order = strings.Replace(h.order, `"pending"`, `"confirmed"`, 1)
	if m, _, _ := composeConfirm(7); !strings.Contains(m.HTML, "/manage/") {
		t.Error("an RSVP order gets no manage link")
	}
}

func TestConfirmMailSurvivesAFailedIssue(t *testing.T) {
	h := newManageHost(t, `{"cancel_hours":"24"}`)
	h.failing = true
	m, ok, err := composeConfirm(7)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if strings.Contains(m.HTML, "/manage/") || strings.Contains(m.Text, "/manage/") || strings.Contains(m.HTML, "Change or cancel") {
		t.Error("the mail names a link that was never stored")
	}
}
