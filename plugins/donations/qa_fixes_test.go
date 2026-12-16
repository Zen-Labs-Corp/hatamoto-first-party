package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// noSiteAddress makes the /donate entry answer a bare path, as the host does
// while no site address is set.
func noSiteAddress(h *fakeHost) {
	inner := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["path"] == "/donate" {
			return `{"url":"/donate"}`, nil
		}
		return inner(fn, a)
	}
}

func hasLog(h *fakeHost, part string) bool {
	for _, l := range h.logs {
		if strings.Contains(l, part) {
			return true
		}
	}
	return false
}

func TestCheckoutRefusedWithoutSiteAddress(t *testing.T) {
	h, f := checkoutEnv(t, "")
	noSiteAddress(h)
	res := post(goodBody(nil))
	if res.Status != 503 || !strings.Contains(res.Body, "site address has not been set") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if len(h.calls) != 0 || len(f.calls) != 0 {
		t.Errorf("%d db calls, %d fetches", len(h.calls), len(f.calls))
	}
	if !hasLog(h, "site address not set") {
		t.Errorf("logs %v", h.logs)
	}
}

func TestManageLinkRefusedWithoutSiteAddress(t *testing.T) {
	e := newManageEnv(t, true)
	noSiteAddress(e.fakeHost)
	res := serveManageLink(manageReq("ada@example.org", nil))
	if res.Status != 503 || !strings.Contains(res.Body, "site address has not been set") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if len(e.mails) != 0 || len(e.calls) != 0 || len(e.kv) != 0 {
		t.Errorf("%d mails, %d db calls, %d kv keys", len(e.mails), len(e.calls), len(e.kv))
	}
	if !hasLog(e.fakeHost, "site address not set") {
		t.Errorf("logs %v", e.logs)
	}
}

func TestAdminSummaryFlagsMissingSiteAddress(t *testing.T) {
	h, _ := checkoutEnv(t, "")
	h.answer = func(c call) (string, error) { return `{}`, nil }
	if res := adminGet(t, adminReq("/admin/summary", "owner", nil)); strings.Contains(res.Body, "site_address_missing") {
		t.Errorf("flag set with a site address: %s", res.Body)
	}
	noSiteAddress(h)
	if res := adminGet(t, adminReq("/admin/summary", "owner", nil)); !strings.Contains(res.Body, `"site_address_missing":true`) {
		t.Errorf("flag missing: %s", res.Body)
	}
}

func TestCheckoutPerAddressCap(t *testing.T) {
	checkoutEnv(t, "")
	send := func(key string) int {
		r := formReq(goodBody(nil), map[string]string{"Origin": testSite})
		r.AddrKey = key
		return serveCheckout(r).Status
	}
	for i := range ipCapLimit {
		if st := send("addr-a"); st != 303 {
			t.Fatalf("post %d: %d", i+1, st)
		}
	}
	if st := send("addr-a"); st != 429 {
		t.Errorf("post over the cap: %d", st)
	}
	if st := send("addr-b"); st != 303 {
		t.Errorf("another address: %d", st)
	}
	if st := send(""); st != 303 {
		t.Errorf("no address key (no client.key grant): %d", st)
	}
}

func TestManageLinkPerAddressCap(t *testing.T) {
	e := newManageEnv(t, false)
	send := func(key string) int {
		r := manageReq("a@example.org", nil)
		r.AddrKey = key
		return serveManageLink(r).Status
	}
	for i := range manageIPCap {
		if st := send("addr-a"); st != 200 {
			t.Fatalf("request %d: %d", i+1, st)
		}
	}
	if st := send("addr-a"); st != 429 {
		t.Errorf("over the cap: %d", st)
	}
	if st := send("addr-b"); st != 200 {
		t.Errorf("another address: %d", st)
	}
	// the per-address counter ran before the site-wide one: the refused request did not use a global slot
	if n := manageRateUsed(e.fakeHost); n != manageIPCap+1 {
		t.Errorf("site-wide uses %d, want %d", n, manageIPCap+1)
	}
}

func manageRateUsed(h *fakeHost) int {
	for k, v := range h.kv {
		if strings.HasPrefix(k, "manage:rate:") {
			n, _ := strconv.Atoi(strings.Trim(string(v), `"`))
			return n
		}
	}
	return 0
}

func TestCheckoutStartDoesNotBumpLastGift(t *testing.T) {
	for _, q := range []string{insertGiftSQL, insertGiftDeclaredSQL} {
		if strings.Contains(q, "last_gift_at") {
			t.Errorf("checkout start touches last_gift_at: %.120s", q)
		}
	}
	if !strings.Contains(markPaidSQL, "last_gift_at = now()") {
		t.Error("a paid gift does not set last_gift_at")
	}
}

func TestUpkeepPurgesUnpaidAfter30Days(t *testing.T) {
	h := upkeepHost(t, `[]`, `[]`)
	upkeep(upkeepBudget)
	for _, q := range []string{dropUnpaidDeclsSQL, dropUnpaidGiftsSQL, dropUnpaidDonorsSQL} {
		if sqlHas(h, q) != 1 {
			t.Errorf("statement not run once: %.60q", q)
		}
		assertGuardWords(t, q)
		if !strings.Contains(q, "interval '30 days'") {
			t.Errorf("no 30 day limit: %.60q", q)
		}
	}
	for _, q := range []string{dropUnpaidDeclsSQL, dropUnpaidGiftsSQL} {
		if strings.Contains(q, "'paid'") || !strings.Contains(q, "paid_at IS NULL") {
			t.Errorf("must never touch a paid gift: %.100q", q)
		}
	}
}

func TestHeadNoindexOnPrivatePages(t *testing.T) {
	for path, want := range map[string]bool{pathThanks: true, pathManage: true, pathDonate: false, "/about": false} {
		out, err := noindexPrivatePages(sdk.HeadContext{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		got := len(out.Tags) == 1 && out.Tags[0].Kind == "meta" && out.Tags[0].Attrs["name"] == "robots" &&
			strings.Contains(out.Tags[0].Attrs["content"], "noindex")
		if got != want || (!want && len(out.Tags) != 0) {
			t.Errorf("%s: tags %+v", path, out.Tags)
		}
	}
}

func TestFirstSectionIsTheH1(t *testing.T) {
	pageEnv(t)
	first := donateContent(t, donatePage(nil))
	if first["h1"] != true {
		t.Fatalf("h1 = %v on a page with no other block", first["h1"])
	}
	if out := renderDonateForm(t, first); !strings.Contains(out, "<h1>Make a gift</h1>") || strings.Contains(out, "<h2>Make a gift") {
		t.Errorf("first section: %.120s", out)
	}
	p := donatePage(nil)
	p.Blocks = []sdk.Block{{ID: "a", Type: "hero"}}
	later := donateContent(t, p)
	if later["h1"] != false {
		t.Errorf("h1 = %v after a hero", later["h1"])
	}
	if out := renderDonateForm(t, later); !strings.Contains(out, "<h2>Make a gift</h2>") || strings.Contains(out, "<h1") {
		t.Errorf("later section: %.120s", out)
	}
	p.Blocks = []sdk.Block{{ID: "slot", Type: "content", Content: map[string]any{"anchor": "donations"}}, {ID: "z", Type: "text"}}
	if c := donateContent(t, p); c["h1"] != true {
		t.Errorf("anchored first block: h1 = %v", c["h1"])
	}
}

func TestRefusedPageKeepsTheDonorsAnswers(t *testing.T) {
	checkoutEnv(t, "")
	body := goodBody(url.Values{"amount": {"other"}, "other_amount": {"abc"}, "tribute": {"Gran"}, "news": {"on"},
		"gift_aid": {"on"}, "house": {"4"}, "website": {"x"}})
	res := post(strings.Replace(body, "website=x", "website=", 1))
	if res.Status != 400 {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if !strings.Contains(res.Body, "<style>") {
		t.Error("the page has no style")
	}
	back := res.Body[strings.Index(res.Body, `href="/donate?`)+len(`href="`):]
	back = strings.Replace(back[:strings.Index(back, `"`)], "&amp;", "&", -1)
	u, err := url.Parse(back)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for k, want := range map[string]string{"first_name": "Ada", "last_name": "Lovelace", "email": "donor@example.org",
		"tribute": "Gran", "news": "on", "house": "4", "freq": "one_off"} {
		if q.Get(k) != want {
			t.Errorf("back link %s = %q, want %q (%s)", k, q.Get(k), want, back)
		}
	}
	if q.Has("website") {
		t.Error("the honeypot went into the back link")
	}
}

func TestFormShowsReturnedAnswers(t *testing.T) {
	pageEnv(t)
	c := donateContent(t, donatePage(map[string]string{"first_name": "Ada", "email": "a@example.org", "news": "on", "amount": "abc"}))
	out := renderDonateForm(t, c)
	for _, w := range []string{`value="Ada"`, `value="a@example.org"`, `id="news" type="checkbox" name="news" checked`, `value="abc"`} {
		if !strings.Contains(out, w) {
			t.Errorf("form lacks %s", w)
		}
	}
	if strings.Contains(out, `id="gift_aid" type="checkbox" name="gift_aid" checked`) {
		t.Error("gift aid ticked without being asked")
	}
}

func TestOtherAmountUsedWhenNoOptionMatches(t *testing.T) {
	for name, tc := range map[string]struct {
		amount, other, want string
	}{
		"other radio":               {"other", "40", "4000"},
		"no radio":                  {"", "40", "4000"},
		"unknown radio value":       {"abc", "40", "4000"},
		"typed amount beats preset": {"25", "40", "4000"},
		"other radio left empty":    {"other", "", ""},
	} {
		h, _ := checkoutEnv(t, "")
		res := post(goodBody(url.Values{"amount": {tc.amount}, "other_amount": {tc.other}}))
		if tc.want == "" {
			if res.Status != 400 {
				t.Errorf("%s: %d", name, res.Status)
			}
			continue
		}
		if res.Status != 303 {
			t.Errorf("%s: %d %.150s", name, res.Status, res.Body)
			continue
		}
		want, _ := strconv.ParseInt(tc.want, 10, 64)
		if got := h.calls[0].args[5]; got != want {
			t.Errorf("%s: stored %v, want %s", name, got, tc.want)
		}
	}
}

func TestRefusedPageHasOneHeading(t *testing.T) {
	out := refusedPage(400, []string{"Enter an amount"}, "/donate").Body
	if strings.Count(out, "<h1>") != 1 || strings.Contains(out, "<h2") {
		t.Errorf("headings: %s", out)
	}
}

func TestOtherAmountFieldIsTiedToItsRadio(t *testing.T) {
	pageEnv(t)
	out := renderDonateForm(t, donateContent(t, donatePage(nil)))
	if strings.Count(out, `aria-describedby="amount_other_hint"`) != 2 || !strings.Contains(out, `<span id="amount_other_hint">`) {
		t.Errorf("other amount is not described: %s", out)
	}
}

func TestCheckoutRefusedSessionDropsThePendingGift(t *testing.T) {
	h, f := checkoutEnv(t, "")
	f.answers[createURL] = [2]string{"402", `{"error":{}}`}
	post(goodBody(nil))
	if len(h.calls) != 2 || !strings.Contains(h.calls[1].sql, "DELETE FROM giftaid_declarations") || h.calls[1].args[0] != int64(7) {
		t.Errorf("calls %+v", h.calls)
	}
	h2, f2 := checkoutEnv(t, "")
	f2.answers[createURL] = [2]string{"503", `{}`}
	post(goodBody(nil))
	if len(h2.calls) != 1 {
		t.Errorf("an outage must keep the gift for a late payment: %d calls", len(h2.calls))
	}
}

func TestThanksViewHeadingIsAThankYou(t *testing.T) {
	c := sectionContent("thanks", map[string]any{"amount_text": "£25", "h1": true})
	if out := renderDonateForm(t, c); !strings.Contains(out, "<h1>Thank you for your gift</h1>") {
		t.Errorf("thanks heading: %s", out)
	}
}
