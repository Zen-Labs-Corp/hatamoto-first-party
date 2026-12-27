package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// feedAccountRig is the account page over a fake token table: rows by member,
// the number of inserts, and the plans by member.
type feedAccountRig struct {
	h       *fakeHost
	m       *model
	cookies map[string]string
	rows    []*feedAccountRow
	inserts int
	podcast bool // the site has an episode
}

type feedAccountRow struct {
	ID, MemberID int64
	Nonce, Hash  string
	Revoked      bool
}

// newFeedAccountRig gives member 1 a gold plan and wires the token statements,
// the install key and the site address into the account fixture.
func newFeedAccountRig(t *testing.T) *feedAccountRig {
	t.Helper()
	h, m, cookies := accountSetup(t)
	r := &feedAccountRig{h: h, m: m, cookies: cookies}
	m.plans[1] = goldPlan()
	h.db[sqlTierBySlug] = func([]any) (string, int64, error) {
		return mustJSON([]tier{{ID: 1, Slug: "gold", Name: "Gold"}}), 0, nil
	}
	r.podcast = true
	h.db[sqlPodcastInUse] = func([]any) (string, int64, error) { return strconv.FormatBool(r.podcast), 0, nil }
	h.db[sqlKeyInsert] = func([]any) (string, int64, error) { return "", 1, nil }
	h.db[sqlKeySelect] = func([]any) (string, int64, error) { return `"` + hexKey() + `"`, 0, nil }
	h.db[sqlFeedTokenLive] = func(a []any) (string, int64, error) {
		for _, row := range r.rows {
			if row.MemberID == argInt(a, 0) && !row.Revoked {
				return mustJSON(map[string]any{"id": row.ID, "nonce": row.Nonce, "token_hash": row.Hash}), 0, nil
			}
		}
		return "null", 0, nil
	}
	h.db[sqlFeedTokenInsert] = func(a []any) (string, int64, error) {
		for _, row := range r.rows {
			if row.MemberID == argInt(a, 0) && !row.Revoked {
				return "", 0, nil
			}
		}
		r.inserts++
		r.rows = append(r.rows, &feedAccountRow{ID: int64(10 + len(r.rows)), MemberID: argInt(a, 0), Nonce: argStr(a, 1), Hash: argStr(a, 2)})
		return "", 1, nil
	}
	h.db[sqlFeedTokenRevokeMember] = func(a []any) (string, int64, error) {
		for _, row := range r.rows {
			if row.MemberID == argInt(a, 0) {
				row.Revoked = true
			}
		}
		return "", 1, nil
	}
	return r
}

// hexKey is the test install key as stored.
func hexKey() string {
	const digits = "0123456789abcdef"
	var b strings.Builder
	for _, c := range testKey {
		b.WriteByte(digits[c>>4])
		b.WriteByte(digits[c&15])
	}
	return b.String()
}

// feedContent is the account content of member 1 (the section's input).
func feedContent(t *testing.T, r *feedAccountRig) map[string]any {
	t.Helper()
	sess, _, ok := currentSession(r.cookies["s"])
	if !ok {
		t.Fatal("no session")
	}
	return accountContent(sess, nil)
}

func TestAccountFeedBlockRenders(t *testing.T) { // ISC-13, A7
	r := newFeedAccountRig(t)
	c := feedContent(t, r)
	feed, ok := c["feed"].(map[string]any)
	if !ok {
		t.Fatalf("no feed in %v", c)
	}
	if len(r.rows) != 1 || len(feedTokenOf(strings.TrimPrefix(feed["url"].(string), "https://site.example.com/p/members/podcast/"))) != 43 {
		t.Fatalf("rows %d url %v", len(r.rows), feed["url"])
	}
	out := renderSection(t, "members_account", c)
	url := feed["url"].(string)
	hostPath := feed["host_path"].(string)
	for _, want := range []string{
		`href="podcast://` + hostPath + `"`,
		`href="pktc://subscribe/` + hostPath + `"`,
		`href="overcast://x-callback-url/add?url=https%3a%2f%2fsite.example.com%2fp%2fmembers%2fpodcast%2f`,
		`<input class="hm-mb-feed__copy" type="text" readonly value="` + url + `">`,
		`name="rotate_feed" value="1"`, `Make a new link`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("section lacks %q", want)
		}
	}
	if strings.Contains(out, "ZgotmplZ") {
		t.Error("a link was refused by the template")
	}
	if strings.Contains(out, "<script") || strings.Contains(out, " onclick") {
		t.Error("the block needs no script")
	}
}

func TestAccountFeedCreatedOnceAndOnlyForPaid(t *testing.T) {
	r := newFeedAccountRig(t)
	a, b := feedContent(t, r), feedContent(t, r)
	if r.inserts != 1 || a["feed"].(map[string]any)["url"] != b["feed"].(map[string]any)["url"] {
		t.Fatalf("%d inserts, links differ", r.inserts)
	}
	ended := t0.AddDate(0, 0, -1)
	for name, p := range map[string]planState{"free": {}, "lapsed": {Tier: "gold", Status: "canceled", PeriodEnd: &ended}} {
		r := newFeedAccountRig(t)
		r.m.plans[1] = p
		c := feedContent(t, r)
		if c["feed"] != nil || len(r.rows) != 0 {
			t.Errorf("%s member has a feed block or token row", name)
		}
		if strings.Contains(renderSection(t, "members_account", c), "Your private feed") {
			t.Errorf("%s member sees the block", name)
		}
	}
}

func TestAccountFeedNeedsAPodcast(t *testing.T) {
	r := newFeedAccountRig(t)
	r.podcast = false
	c := feedContent(t, r)
	if c["feed"] != nil || len(r.rows) != 0 || r.inserts != 0 {
		t.Fatalf("feed %v rows %d", c["feed"], len(r.rows))
	}
	if strings.Contains(renderSection(t, "members_account", c), "Your private feed") {
		t.Error("a site without a podcast shows the block")
	}
	for _, call := range r.h.dbCalls() {
		if call.sql == sqlKeySelect || call.sql == sqlKeyInsert {
			t.Error("the key was read before the podcast check")
		}
	}
}

func TestAccountFeedFailsOpen(t *testing.T) {
	r := newFeedAccountRig(t)
	r.h.db[sqlKeySelect] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
	}
	c := feedContent(t, r)
	if c["feed"] != nil || c["state"] != "member" {
		t.Fatalf("content %v", c)
	}
	r = newFeedAccountRig(t)
	r.h.db[sqlFeedTokenLive] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
	}
	if c := feedContent(t, r); c["feed"] != nil || c["state"] != "member" {
		t.Fatalf("content %v", c)
	}
	assertNoSecrets(t, r.h.logs)
}

func TestAccountFeedRotatesWhenTheKeyChanged(t *testing.T) {
	r := newFeedAccountRig(t)
	r.rows = []*feedAccountRow{{ID: 10, MemberID: 1, Nonce: strings.Repeat("a", 32), Hash: hashToken("made-with-another-key")}}
	c := feedContent(t, r)
	if c["feed"] == nil || !r.rows[0].Revoked || len(r.rows) != 2 {
		t.Fatalf("feed %v rows %d", c["feed"], len(r.rows))
	}
}

func TestPrefsRotateFeed(t *testing.T) { // ISC-4
	r := newFeedAccountRig(t)
	first := feedContent(t, r)["feed"].(map[string]any)["url"].(string)
	csrf := r.m.sessions[0].CSRF
	if res := post("/prefs", url.Values{"rotate_feed": {"1"}, "return_to": {"/account"}}, r.cookies); res.Status != http.StatusForbidden {
		t.Fatalf("no csrf: %d", res.Status)
	}
	if r.rows[0].Revoked || len(r.rows) != 1 {
		t.Fatal("refused rotate changed rows")
	}
	res := post("/prefs", url.Values{"csrf": {csrf}, "rotate_feed": {"1"}, "return_to": {"/account"}}, r.cookies)
	if res.Status != http.StatusSeeOther || loc(res) != "/account" {
		t.Fatalf("rotate: %d %q", res.Status, loc(res))
	}
	if !r.rows[0].Revoked || len(r.rows) != 2 {
		t.Fatalf("rows %+v", r.rows)
	}
	second := feedContent(t, r)["feed"].(map[string]any)["url"].(string)
	if first == second {
		t.Fatal("link unchanged")
	}
	assertNoSecrets(t, r.h.logs, strings.TrimSuffix(strings.TrimPrefix(first, "https://site.example.com/p/members/podcast/"), ".xml"))
}

func TestPrefsRotateFeedChangesNothingWithoutAPaidPlan(t *testing.T) {
	r := newFeedAccountRig(t)
	r.m.plans[1] = planState{}
	res := post("/prefs", url.Values{"csrf": {r.m.sessions[0].CSRF}, "rotate_feed": {"1"}}, r.cookies)
	if res.Status != http.StatusSeeOther || loc(res) != "/account" || len(r.rows) != 0 {
		t.Fatalf("%d %q rows %d", res.Status, loc(res), len(r.rows))
	}
}
