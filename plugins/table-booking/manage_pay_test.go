package main

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// rulesHost makes the manage host answer the rule query with one deposit rule
// for parties of 6 or more (15.00 a guest), and records how often it is read.
func rulesHost(t *testing.T, booking string) (*manageHost, *int) {
	t.Helper()
	h := newManageHost(t)
	h.booking = booking
	reads := 0
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'priority'") {
			reads++
			return `[{"id":1,"priority":100,"party_min":6,"party_max":null,"service_id":null,"weekdays":[],"first_day":null,"last_day":null,"kind":"deposit","per_guest_cents":1500,"cancel_hours":null}]`, nil
		}
		return inner(c)
	}
	return h, &reads
}

func changePost(party string) sdk.HTTPResponse {
	res, _ := serve(manageForm("/my-booking/change", "date", "2027-01-15", "party", party, "service", "1", "time", "20:00"))
	return res
}

// TestChangeOtherPlanRedirectsRebook: a change that would fall under another
// payment plan moves nothing and sends the guest to cancel and book again.
func TestChangeOtherPlanRedirectsRebook(t *testing.T) {
	h, reads := rulesHost(t, bookingJSON("confirmed", `,"seq":3,"pay_kind":"none","currency":"EUR"`))
	afterChange = func(int64) {}
	path, q := location(t, changePost("6"))
	if path != "/my-reservation" || q.Get("step") != "rebook" || q.Get("party") != "6" || q.Get("date") != "2027-01-15" {
		t.Errorf("change: %s?%v", path, q)
	}
	if len(h.changes) != 0 {
		t.Errorf("%d change statements ran for another plan", len(h.changes))
	}
	if *reads != 1 {
		t.Errorf("rules read %d times in one request", *reads)
	}
	// A party under the same plan (none) still moves, and the statement carries
	// the stored plan.
	if _, q := location(t, changePost("2")); q.Get("step") != "changed" {
		t.Fatalf("same plan: %v", q)
	}
	a := h.changes[0].args
	if len(a) != 20 || a[16] != "none" || fmt.Sprint(a[17], a[18]) != "0 0" || a[19] != nil {
		t.Errorf("plan arguments = %v", a[16:])
	}
}

func TestExperienceChangeRefused(t *testing.T) {
	h, reads := rulesHost(t, bookingJSON("confirmed", `,"seq":3,"pay_kind":"prepaid","pay_cents":17000,"currency":"EUR","experience_id":4,"experience_name":"Tasting"`))
	path, q := location(t, changePost("2"))
	if path != "/my-reservation" || q.Get("step") != "nochange" || len(q) != 2 {
		t.Errorf("change: %s?%v", path, q)
	}
	if len(h.changes) != 0 || *reads != 0 {
		t.Errorf("an experience change ran: %d statements, %d rule reads", len(h.changes), *reads)
	}
}

func TestChangeSQLGuardWords(t *testing.T) {
	assertGuardWords(t, changeSQL)
}

// TestManagePageRebookAndMoney: the rebook notice links to a prefilled search
// and the cancel form says what happens to the money first.
func TestManagePageRebookAndMoney(t *testing.T) {
	tok := strings.Repeat("a", 32)
	h := newManageHost(t)
	h.booking = bookingJSON("confirmed", fmt.Sprintf(`,"seq":3,"pay_kind":"deposit","pay_cents":6000,"currency":"EUR","cancel_by":%d`, 1799000000-24*3600))
	out, _ := pageFilter(pageIn("/my-reservation", map[string]string{"t": tok, "step": "rebook", "date": "2027-01-15", "party": "6"}))
	c := placed(t, out, "tb_manage").Content
	if c["rebook_href"] != "/reserve?date=2027-01-15&party=6" || c["cancel_money"] != "Cancel now: your €60 deposit is refunded." {
		t.Errorf("content = %v", c)
	}
	html := renderSection(t, "tb_manage", c)
	assertFlowMarkup(t, "tb_manage", html)
	if !strings.Contains(html, `href="/reserve?date=2027-01-15&amp;party=6"`) || !strings.Contains(html, "deposit is refunded") {
		t.Errorf("markup lacks the rebook link or the money text")
	}
	out, _ = pageFilter(pageIn("/my-reservation", map[string]string{"t": tok, "step": "rebook", "party": "x"}))
	if c := placed(t, out, "tb_manage").Content; c["rebook_href"] != nil {
		t.Errorf("a rebook link without a valid search: %v", c["rebook_href"])
	}
}
