package main

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// claimRow is the model of one pending_claims row.
type claimRow struct {
	ID, MemberID           int64
	Session, Customer, Sub string
	Tier, Status, Interval string
	PeriodEnd              *int64
	CancelAtEnd            bool
	EventAt, InvoiceAt     int64
	Created                time.Time
}

var liveStatuses = []string{"trialing", "active", "past_due", "unpaid"}

// useClaimModel answers the pending-claim statements over the model with the
// rules the SQL states: one claim per session, none for a subscription a member
// holds, attach once and only to a member without a live plan, events matched
// by subscription id or by customer while the claim has no subscription.
func (h *fakeHost) useClaimModel(m *model) {
	h.db[sqlHoldClaim] = func(a []any) (string, int64, error) {
		for _, c := range m.claims {
			if c.Session == argStr(a, 0) {
				return "0", 0, nil
			}
		}
		for _, sub := range m.subs {
			if sub != "" && sub == argStr(a, 3) {
				return "0", 0, nil
			}
		}
		c := &claimRow{ID: int64(len(m.claims) + 1), Session: argStr(a, 0), MemberID: argInt(a, 1), Customer: argStr(a, 2), Sub: argStr(a, 3),
			Tier: argStr(a, 4), Status: argStr(a, 5), Interval: argStr(a, 6), Created: argTime(a, 7)}
		m.claims = append(m.claims, c)
		return fmt.Sprint(c.ID), 1, nil
	}
	h.db[sqlAttachClaim] = func(a []any) (string, int64, error) {
		member, id := argInt(a, 0), argInt(a, 1)
		if slices.Contains(liveStatuses, m.plans[member].Status) {
			return "0", 0, nil
		}
		for i, c := range m.claims {
			if c.ID == id && c.MemberID == member {
				m.claims = slices.Delete(m.claims, i, i+1)
				m.plans[member] = planState{Tier: c.Tier, Status: c.Status, Interval: c.Interval, CustomerID: c.Customer}
				m.subs[member] = c.Sub
				return "1", 0, nil
			}
		}
		return "0", 0, nil
	}
	h.db[sqlMemberClaim] = func(a []any) (string, int64, error) {
		var id int64
		for _, c := range m.claims {
			if c.MemberID == argInt(a, 0) && c.Status != "canceled" && c.Status != "incomplete_expired" && c.ID > id {
				id = c.ID
			}
		}
		return fmt.Sprint(id), 0, nil
	}
	h.db[sqlStuckClaims] = func(a []any) (string, int64, error) {
		n := 0
		for _, c := range m.claims {
			if c.Created.Before(argTime(a, 0)) && c.Status != "canceled" && c.Status != "incomplete_expired" {
				n++
			}
		}
		return fmt.Sprint(n), 0, nil
	}
	h.db[sqlApplyClaimSubscription] = func(a []any) (string, int64, error) {
		var matched, updated int
		known := false
		for _, c := range m.claims {
			known = known || (c.Customer != "" && c.Customer == argStr(a, 1))
			if c.Sub == argStr(a, 0) || argStr(a, 2) != "" && c.Sub == "" && c.Customer != "" && c.Customer == argStr(a, 1) {
				matched++
				if c.EventAt <= argInt(a, 7) {
					updated++
					c.Status, c.EventAt = argStr(a, 3), argInt(a, 7)
					if s := tierOf(m.prices, c.Tier, a); s != "" {
						c.Tier = s
					}
					if v, ok := a[5].(float64); ok {
						end := int64(v)
						c.PeriodEnd = &end
					}
				}
			}
		}
		return mustJSON(map[string]any{"matched": matched, "updated": updated, "known": known}), 0, nil
	}
	h.db[sqlApplyClaimInvoice] = func(a []any) (string, int64, error) {
		for _, c := range m.claims {
			if at := argInt(a, 3); c.Sub == argStr(a, 0) && c.Sub != "" && at >= c.EventAt && at >= c.InvoiceAt {
				c.InvoiceAt = at
				if argBool(a, 2) && (c.Status == "active" || c.Status == "trialing") {
					c.Status = "past_due"
				} else if !argBool(a, 2) && c.Status == "past_due" {
					c.Status = "active"
				}
				if v, ok := a[1].(float64); ok && (c.PeriodEnd == nil || int64(v) > *c.PeriodEnd) {
					end := int64(v)
					c.PeriodEnd = &end
				}
			}
		}
		return "", 1, nil
	}
}

const anonCheckoutBody = `{"id":"evt_c1","type":"checkout.session.completed","created":1800000100,"data":{"object":{"id":"cs_test_ret1",` +
	`"mode":"subscription","customer":"cus_new1","subscription":"sub_new1","payment_status":"paid",` +
	`"customer_details":{"email":"ada@example.com"},"metadata":{"hm_tier":"pro","hm_interval":"month"}}}}`

const claimSubBody = `{"id":"evt_%s","type":"%s","created":%d,"data":{"object":{"id":"sub_new1","customer":"cus_new1","status":"%s",` +
	`"metadata":{"hm_tier":"pro"},"items":{"data":[{"current_period_end":1803800000,"price":{"recurring":{"interval":"month"}}}]}}}}`

// claimRig is the webhook rig with a signed-out payer who paid with the
// address of the existing member 5.
type claimRig struct {
	*stripeHookRig
	m   *model
	row *memberRow
}

func newClaimRig(t *testing.T, status string) *claimRig {
	t.Helper()
	r := &claimRig{stripeHookRig: newStripeHookRig(t)}
	r.applied.heldSub, r.applied.heldCustomer = "", ""
	withSite(r.h)
	r.m = r.applied.m
	r.row = &memberRow{ID: 5, Email: "ada@example.com", Status: status, Source: "form"}
	r.m.members = append(r.m.members, r.row)
	r.m.nextID = 5
	return r
}

func (r *claimRig) checkout(t *testing.T) {
	t.Helper()
	if status, out := postHook(t, signedHook(anonCheckoutBody)); status != 200 {
		t.Fatalf("checkout webhook: %d %s", status, out)
	}
}

func (r *claimRig) claimToken(t *testing.T) string {
	t.Helper()
	if len(r.h.mails) == 0 {
		t.Fatal("no mail sent")
	}
	mm := tokenInMail.FindStringSubmatch(fmt.Sprint(r.h.mails[len(r.h.mails)-1]["text"]))
	if mm == nil {
		t.Fatalf("no link in %v", r.h.mails[len(r.h.mails)-1]["text"])
	}
	return mm[1]
}

func verifyPost(t *testing.T, raw string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(formReq("/verify", url.Values{"t": {raw}}, nil))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestAnonymousCheckoutHoldsClaim(t *testing.T) {
	for _, status := range []string{"pending", "active"} {
		t.Run(status, func(t *testing.T) {
			r := newClaimRig(t, status)
			r.checkout(t)
			if len(r.m.claims) != 1 || r.m.claims[0].MemberID != 5 || r.m.claims[0].Sub != "sub_new1" || r.m.claims[0].Status != "active" {
				t.Fatalf("claims %+v", r.m.claims)
			}
			if r.row.Status != status || len(r.applied.checks) != 0 || len(r.m.plans) != 0 || len(r.m.consents) != 0 || len(r.m.sessions) != 0 {
				t.Fatalf("member row touched: %+v checks %v plans %v", r.row, r.applied.checks, r.m.plans)
			}
			if len(r.h.mails) != 1 || len(r.m.tokens) != 1 || r.m.tokens[0].Purpose != "claim" || r.m.tokens[0].Claim != r.m.claims[0].ID {
				t.Fatalf("mails %d tokens %+v", len(r.h.mails), r.m.tokens)
			}
			if got := r.h.mails[0]["to"]; fmt.Sprint(got) != "[ada@example.com]" {
				t.Fatalf("mail to %v", got)
			}

			// a later event updates the claim and answers 200, not 503
			upd := fmt.Sprintf(claimSubBody, "u1", "customer.subscription.updated", 1800100000, "past_due")
			if code, out := postHook(t, signedHook(upd)); code != 200 {
				t.Fatalf("subscription.updated: %d %s", code, out)
			}
			if c := r.m.claims[0]; c.Status != "past_due" || c.PeriodEnd == nil || *c.PeriodEnd != 1803800000 {
				t.Fatalf("claim %+v", c)
			}
			inv := `{"id":"evt_i1","type":"invoice.paid","created":1800200000,"data":{"object":{"subscription":"sub_new1","lines":{"data":[{"period":{"end":1806400000}}]}}}}`
			if code, _ := postHook(t, signedHook(inv)); code != 200 {
				t.Fatalf("invoice.paid: %d", code)
			}
			if c := r.m.claims[0]; c.Status != "active" || *c.PeriodEnd != 1806400000 {
				t.Fatalf("claim after invoice %+v", c)
			}
			if r.row.Status != status || len(r.m.plans) != 0 {
				t.Fatalf("member row touched by later events: %+v %v", r.row, r.m.plans)
			}

			// the same checkout again (return page, replay) stores and mails nothing more
			r.checkout(t)
			p, _, _ := mapEvent(fixtureEvent(t, "checkout_completed"))
			p.MemberRef, p.SessionID, p.Email = "", "cs_test_ret1", "ada@example.com"
			if _, signIn, err := applyCheckoutCompleted(p); err != nil || signIn {
				t.Fatalf("second apply: signIn %v err %v", signIn, err)
			}
			if len(r.m.claims) != 1 || len(r.h.mails) != 1 {
				t.Fatalf("claims %d mails %d", len(r.m.claims), len(r.h.mails))
			}
		})
	}
}

// The claim mail shares the per-address hourly budget of sign-in mails; the
// claim is stored either way.
func TestClaimMailIsRateLimited(t *testing.T) {
	r := newClaimRig(t, "active")
	for i := 0; i < signInsPerHour; i++ {
		if !rateAllow("ada@example.com") {
			t.Fatal("budget spent early")
		}
	}
	r.checkout(t)
	if len(r.h.mails) != 0 || len(r.m.tokens) != 0 {
		t.Fatalf("mails %d tokens %d over the limit", len(r.h.mails), len(r.m.tokens))
	}
	if len(r.m.claims) != 1 {
		t.Fatalf("claim not stored: %+v", r.m.claims)
	}
	assertNoSecrets(t, r.h.logs)
}

func TestClaimLinkSignsInAndAttaches(t *testing.T) {
	r := newClaimRig(t, "pending")
	r.checkout(t)
	raw := r.claimToken(t)
	res := verifyPost(t, raw)
	if loc := res.Headers["Location"]; loc != "/welcome" || len(res.SetCookies) != 1 || res.SetCookies[0].Name != sessionCookie {
		t.Fatalf("location %q cookies %+v", loc, res.SetCookies)
	}
	if sess, _ := sessionStatus(res.SetCookies[0].Value); sess == nil || sess.MemberID != 5 {
		t.Fatalf("session %+v", sess)
	}
	if r.row.Status != "active" {
		t.Fatalf("a claim link proves the mailbox: status %q", r.row.Status)
	}
	if p := r.m.plans[5]; p.Tier != "pro" || p.Status != "active" || p.CustomerID != "cus_new1" || r.m.subs[5] != "sub_new1" {
		t.Fatalf("plan %+v sub %q", p, r.m.subs[5])
	}
	if len(r.m.claims) != 0 {
		t.Fatalf("claim left: %+v", r.m.claims)
	}
	// the link works once
	if res := verifyPost(t, raw); res.Headers["Location"] != linkErrPath || len(res.SetCookies) != 0 {
		t.Fatalf("reused link: %q %+v", res.Headers["Location"], res.SetCookies)
	}
	assertNoSecrets(t, r.h.logs, raw, testStripeSecret)
}

func TestClaimLinkExpiredDoesNothing(t *testing.T) {
	r := newClaimRig(t, "active")
	clock := useClock(t, t0)
	r.checkout(t)
	raw := r.claimToken(t)
	*clock = clock.Add(tokenTTL + time.Second)
	if res := verifyPost(t, raw); res.Headers["Location"] != linkErrPath || len(res.SetCookies) != 0 {
		t.Fatalf("expired link: %q %+v", res.Headers["Location"], res.SetCookies)
	}
	if len(r.m.claims) != 1 || len(r.m.plans) != 0 || len(r.m.sessions) != 0 {
		t.Fatalf("claims %d plans %v sessions %d", len(r.m.claims), r.m.plans, len(r.m.sessions))
	}
}

func TestClaimLinkKeepsLiveSubscription(t *testing.T) {
	r := newClaimRig(t, "active")
	r.m.plans[5] = planState{Tier: "basic", Status: "active", Interval: "year", CustomerID: "cus_old"}
	r.m.subs[5] = "sub_old"
	r.checkout(t)
	res := verifyPost(t, r.claimToken(t))
	if loc := res.Headers["Location"]; loc != "/welcome?claim=held" || len(res.SetCookies) != 1 {
		t.Fatalf("location %q cookies %+v", loc, res.SetCookies)
	}
	if p := r.m.plans[5]; p.Tier != "basic" || p.CustomerID != "cus_old" || r.m.subs[5] != "sub_old" {
		t.Fatalf("live plan overwritten: %+v %q", p, r.m.subs[5])
	}
	if len(r.m.claims) != 1 {
		t.Fatalf("claim should stay pending: %+v", r.m.claims)
	}
	c := welcomeNote(t, "claim=held", res.SetCookies[0].Value)
	if c != heldNote {
		t.Fatalf("note %q", c)
	}
	if !slices.ContainsFunc(r.h.logs, func(l string) bool { return strings.HasPrefix(l, "claim: member already holds") }) {
		t.Fatalf("not logged: %v", r.h.logs)
	}
}

// welcomeNote renders /welcome for a signed-in browser and returns its note.
func welcomeNote(t *testing.T, query, cookie string) string {
	t.Helper()
	q := map[string]string{}
	if k, v, ok := strings.Cut(query, "="); ok {
		q[k] = v
	}
	out, _ := pageFilter(pageAt("/welcome", q, map[string]string{sessionCookie: cookie}))
	for _, b := range out.Blocks {
		if b.Type == "members_welcome" {
			s, _ := b.Content["paid_note"].(string)
			return s
		}
	}
	return ""
}

func TestUnclaimedClaimIsPruned(t *testing.T) {
	r := newClaimRig(t, "active")
	clock := useClock(t, t0)
	r.checkout(t)
	r.h.settings = `{}`
	*clock = clock.Add(pendingTTL - time.Hour)
	_ = onPrune(sdk.CronEvent{})
	if len(r.m.claims) != 1 {
		t.Fatal("pruned before 30 days")
	}
	*clock = clock.Add(2 * time.Hour)
	r.m.claims[0].Status = "canceled"
	_ = onPrune(sdk.CronEvent{})
	if len(r.m.claims) != 0 {
		t.Fatal("not pruned after 30 days")
	}
}

// A claim whose mail was missed is attached by any other email-verified
// sign-in; a member with a live plan keeps it and the claim stays.
func TestSignInLinkAttachesPendingClaim(t *testing.T) {
	r := newClaimRig(t, "active")
	r.checkout(t)
	// the claim link expires unused; the member asks for a normal sign-in link
	r.h.mails = nil
	if res := post("/signin", url.Values{"email": {"ada@example.com"}}, nil); loc(res) != sentPath {
		t.Fatalf("signin: %q", loc(res))
	}
	raw := r.claimToken(t)
	if r.m.tokens[len(r.m.tokens)-1].Purpose != "signin" {
		t.Fatalf("token %+v", r.m.tokens)
	}
	res := verifyPost(t, raw)
	if loc(res) != "/welcome" || len(res.SetCookies) != 1 {
		t.Fatalf("location %q cookies %+v", loc(res), res.SetCookies)
	}
	if p := r.m.plans[5]; p.Tier != "pro" || p.Status != "active" || r.m.subs[5] != "sub_new1" || len(r.m.claims) != 0 {
		t.Fatalf("plan %+v sub %q claims %+v", p, r.m.subs[5], r.m.claims)
	}
	assertNoSecrets(t, r.h.logs, raw)
}

func TestSignInLinkKeepsLivePlanAndClaim(t *testing.T) {
	r := newClaimRig(t, "active")
	r.m.plans[5] = planState{Tier: "basic", Status: "active", CustomerID: "cus_old"}
	r.m.subs[5] = "sub_old"
	r.checkout(t)
	r.h.mails = nil
	post("/signin", url.Values{"email": {"ada@example.com"}}, nil)
	verifyPost(t, r.claimToken(t))
	if p := r.m.plans[5]; p.Tier != "basic" || r.m.subs[5] != "sub_old" || len(r.m.claims) != 1 {
		t.Fatalf("plan %+v sub %q claims %+v", p, r.m.subs[5], r.m.claims)
	}
}

// Prune keeps a claim whose subscription is live, says so once with a fixed
// message, and deletes one whose subscription ended.
func TestPruneKeepsLiveClaims(t *testing.T) {
	r := newClaimRig(t, "active")
	clock := useClock(t, t0)
	r.checkout(t)
	r.m.claims = append(r.m.claims, &claimRow{ID: 9, MemberID: 5, Status: "canceled", Created: t0})
	r.m.claims = append(r.m.claims, &claimRow{ID: 10, MemberID: 5, Status: "active", Created: t0})
	r.h.settings = `{}`
	*clock = clock.Add(pendingTTL + time.Hour)
	_ = onPrune(sdk.CronEvent{})
	ids := []int64{}
	for _, c := range r.m.claims {
		ids = append(ids, c.ID)
	}
	if !slices.Equal(ids, []int64{1, 10}) {
		t.Fatalf("claims left %v", ids)
	}
	n := 0
	for _, l := range r.h.logs {
		if strings.HasPrefix(l, "prune: payments older") {
			n++
			if l != "prune: payments older than 30 days still wait for a sign-in; see the Tiers tab" {
				t.Fatalf("log %q", l)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d notices in %v", n, r.h.logs)
	}
	assertNoSecrets(t, r.h.logs)
}

// A member a Checkout created is trusted only by the payer's session. The
// first email-verified link ends every other session and clears the marker, so
// the payer cannot keep using an address they do not own.
func TestFirstMailLinkReleasesCheckoutMember(t *testing.T) {
	r := newClaimRig(t, "active")
	r.row.CheckoutRef = hashHex("cs_test_pre")
	payer, _, err := createSession(5) // the payer's session from the return page
	if err != nil {
		t.Fatal(err)
	}
	r.m.members = append(r.m.members, &memberRow{ID: 6, Email: "bob@example.com", Status: "active"})
	other, _, _ := createSession(6) // another member's session stays
	post("/signin", url.Values{"email": {"ada@example.com"}}, nil)
	res := verifyPost(t, r.claimToken(t))
	if len(res.SetCookies) != 1 {
		t.Fatalf("cookies %+v", res.SetCookies)
	}
	if s, _ := sessionStatus(payer); s != nil {
		t.Fatal("the payer's session survived the owner's first link")
	}
	if s, _ := sessionStatus(res.SetCookies[0].Value); s == nil || s.MemberID != 5 {
		t.Fatalf("new session %+v", s)
	}
	if s, _ := sessionStatus(other); s == nil {
		t.Fatal("another member's session was deleted")
	}
	if r.row.CheckoutRef != "" {
		t.Fatal("checkout_ref not cleared")
	}
	// later links leave sessions alone
	later, _, _ := createSession(5)
	r.h.mails = nil
	post("/signin", url.Values{"email": {"ada@example.com"}}, nil)
	verifyPost(t, r.claimToken(t))
	if s, _ := sessionStatus(later); s == nil {
		t.Fatal("a later link deleted a session")
	}
}

func TestPendingClaimTierFollowsPrice(t *testing.T) {
	r := newClaimRig(t, "active")
	r.m.prices = map[string]string{"price_founding_month": "founding"}
	r.checkout(t)
	body := strings.Replace(fmt.Sprintf(claimSubBody, "u2", "customer.subscription.updated", 1800100000, "active"),
		`"price":{`, `"price":{"id":"price_founding_month",`, 1)
	if code, out := postHook(t, signedHook(body)); code != 200 {
		t.Fatalf("subscription.updated: %d %s", code, out)
	}
	if len(r.m.claims) != 1 || r.m.claims[0].Tier != "founding" {
		t.Fatalf("claims %+v", r.m.claims)
	}
}

func TestPendingClaimIgnoresLateInvoice(t *testing.T) {
	r := newClaimRig(t, "active")
	r.checkout(t)
	paid, _, _ := mapEvent(fixtureEvent(t, "invoice_paid_parent"))
	failed, _, _ := mapEvent(fixtureEvent(t, "invoice_payment_failed"))
	paid.SubscriptionID, failed.SubscriptionID = "sub_new1", "sub_new1"
	paid.EventAt, failed.EventAt = 1800500000, 1800400000
	for _, p := range []planPatch{paid, failed} {
		if err := applyInvoice(p); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.m.claims) != 1 || r.m.claims[0].Status != "active" || r.m.claims[0].InvoiceAt != 1800500000 {
		t.Fatalf("claims %+v", r.m.claims)
	}
}
