package main

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// feedRig is the private feed over the fake podcast store: tokens by hash,
// the plans by member, and the fetch rows the route wrote.
type feedRig struct {
	h       *fakeHost
	tokens  map[string]*feedRigToken
	plans   map[int64]planState
	fetches [][]any
}

type feedRigToken struct {
	ID, MemberID int64
	Revoked      bool
}

const rigToken = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ" // 43 characters

// newFeedRig installs the token, plan and fetch statements on h, whose store
// is the private fixture, and gives member 1 a live token.
func newFeedRig(t *testing.T, h *fakeHost) *feedRig {
	t.Helper()
	r := &feedRig{h: h, tokens: map[string]*feedRigToken{}, plans: map[int64]planState{}}
	r.tokens[hashToken(rigToken)] = &feedRigToken{ID: 10, MemberID: 1}
	h.db[sqlFeedTokenLookup] = func(a []any) (string, int64, error) {
		row := r.tokens[argStr(a, 0)]
		if row == nil || row.Revoked {
			return "null", 0, nil
		}
		return mustJSON(map[string]any{"id": row.ID, "member_id": row.MemberID, "token_hash": argStr(a, 0)}), 0, nil
	}
	h.db[sqlPlanOf] = func(a []any) (string, int64, error) { return mustJSON(r.plans[argInt(a, 0)]), 0, nil }
	h.db[sqlFeedFetch] = func(a []any) (string, int64, error) {
		r.fetches = append(r.fetches, a)
		return "", 1, nil
	}
	return r
}

func privateRequest(file string, headers map[string]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: "/podcast/{file}", Path: "/podcast/" + file,
		PathValues: map[string]string{"file": file}, Headers: headers}
}

func goldPlan() planState { return planState{Tier: "gold", Status: "active"} }

func TestPrivateFeedServesPaidMember(t *testing.T) { // A1
	h, _ := privateFixture(t)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	res, err := serve(privateRequest(rigToken+".xml", map[string]string{"user-agent": "Overcast/3.0 (+http://overcast.fm/)"}))
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("status %d err %v", res.Status, err)
	}
	for _, want := range []string{"Gated Paid Ep", "Gated Members Ep", "Gold Ep", "<itunes:block>yes</itunes:block>"} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("feed lacks %q", want)
		}
	}
	if strings.Contains(res.Body, "Silver Ep") {
		t.Error("feed holds another tier's episode")
	}
	if got := res.Headers["Content-Type"]; got != "application/rss+xml; charset=utf-8" {
		t.Errorf("content type %q", got)
	}
	if res.Headers["Cache-Control"] != "private, no-store" || res.Headers["ETag"] == "" {
		t.Errorf("headers %v", res.Headers)
	}
	for _, l := range h.logs {
		if strings.Contains(l, rigToken) || strings.Contains(l, hashToken(rigToken)) {
			t.Errorf("log line holds the token: %q", l)
		}
	}
}

func TestPrivateFeedNotModifiedAndHead(t *testing.T) {
	h, _ := privateFixture(t)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	first, _ := serve(privateRequest(rigToken+".xml", nil))
	req := privateRequest(rigToken+".xml", map[string]string{"if-none-match": first.Headers["ETag"]})
	res, _ := serve(req)
	if res.Status != http.StatusNotModified || res.Body != "" || res.Headers["Cache-Control"] != "private, no-store" {
		t.Errorf("304: %d %q %v", res.Status, res.Body, res.Headers)
	}
	req.Method = "HEAD"
	if res, _ := serve(req); res.Status != http.StatusNotModified {
		t.Errorf("HEAD: %d", res.Status)
	}
	if len(rig.fetches) != 3 {
		t.Errorf("%d fetches counted, want one per answer", len(rig.fetches))
	}
}

// A matching If-None-Match is answered from the stamp: no sizes or page read.
func TestPrivateFeedNotModifiedSkipsAssembly(t *testing.T) {
	h, m := privateFixture(t)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	first, _ := serve(privateRequest(rigToken+".xml", nil))
	reads := func() int {
		n := 0
		for _, c := range h.dbCalls() {
			if c.sql == sqlPodcastPrivateSizes || c.sql == sqlPodcastPrivatePage {
				n++
			}
		}
		return n
	}
	before := reads()
	res, _ := serve(privateRequest(rigToken+".xml", map[string]string{"if-none-match": first.Headers["ETag"]}))
	if res.Status != http.StatusNotModified || reads() != before {
		t.Fatalf("status %d, %d assembly reads", res.Status, reads()-before)
	}
	// A new episode changes the stamp, so the old validator no longer matches.
	m.items["e8"] = &podcastItemRow{ID: "e8", Level: "paid", XML: "<item>new</item>", Published: "2026-12-01"}
	res, _ = serve(privateRequest(rigToken+".xml", map[string]string{"if-none-match": first.Headers["ETag"]}))
	if res.Status != http.StatusOK || res.Headers["ETag"] == first.Headers["ETag"] {
		t.Errorf("after a new episode: %d etag %q", res.Status, res.Headers["ETag"])
	}
}

func TestPrivateFeedCountsTheAppNotTheUserAgent(t *testing.T) {
	h, _ := privateFixture(t)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	if _, err := serve(privateRequest(rigToken+".xml", map[string]string{"user-agent": "Overcast/3.0 (+http://overcast.fm/)"})); err != nil {
		t.Fatal(err)
	}
	if len(rig.fetches) != 1 {
		t.Fatalf("%d fetches", len(rig.fetches))
	}
	a := rig.fetches[0]
	if argInt(a, 0) != 10 || argStr(a, 1) != "2027-01-01" || argStr(a, 2) != appOf("overcast") {
		t.Errorf("fetch args %v", a)
	}
	for _, v := range a {
		if s, _ := v.(string); strings.Contains(strings.ToLower(s), "overcast.fm") || s == rigToken {
			t.Errorf("fetch argument %q", s)
		}
	}
}

func TestPrivateFeedCountingFailsOpen(t *testing.T) {
	h, _ := privateFixture(t)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	h.db[sqlFeedFetch] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom " + rigToken}
	}
	res, _ := serve(privateRequest(rigToken+".xml", nil))
	if res.Status != http.StatusOK {
		t.Fatalf("status %d", res.Status)
	}
	if len(h.logs) == 0 || !strings.Contains(h.logs[len(h.logs)-1], "podcast: fetch count") {
		t.Errorf("logs %v", h.logs)
	}
	for _, l := range h.logs {
		if strings.Contains(l, rigToken) {
			t.Errorf("log line holds the token: %q", l)
		}
	}
}

func TestPrivateFeedRevokedAndUnknownTokens(t *testing.T) { // A2
	h, _ := privateFixture(t)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	if res, _ := serve(privateRequest(rigToken+".xml", nil)); res.Status != http.StatusOK {
		t.Fatalf("live token: %d", res.Status)
	}
	rig.tokens[hashToken(rigToken)].Revoked = true
	other := strings.Repeat("Z", 43)
	for name, file := range map[string]string{"revoked": rigToken + ".xml", "unknown": other + ".xml"} {
		res, _ := serve(privateRequest(file, nil))
		if res.Status != http.StatusNotFound || res.Headers["Cache-Control"] != "private, no-store" {
			t.Errorf("%s: %d %v", name, res.Status, res.Headers)
		}
	}
	if len(rig.fetches) != 1 {
		t.Errorf("%d fetches counted, only the live answer counts", len(rig.fetches))
	}
}

func TestPrivateFeedMalformedNamesNeverReachTheDatabase(t *testing.T) {
	h, _ := privateFixture(t)
	newFeedRig(t, h)
	useClock(t, t0)
	before := len(h.dbCalls())
	for _, f := range []string{"short.xml", rigToken + ".json", rigToken, rigToken + "A.xml", "..%2f" + rigToken[:36] + ".xml", ""} {
		res, _ := serve(privateRequest(f, nil))
		if res.Status != http.StatusNotFound || res.Headers["Cache-Control"] != "private, no-store" {
			t.Errorf("%q: %d %v", f, res.Status, res.Headers)
		}
	}
	if n := len(h.dbCalls()) - before; n != 0 {
		t.Errorf("%d database calls for malformed names", n)
	}
}

func TestPrivateFeedLapsesWithThePlan(t *testing.T) { // A3
	h, _ := privateFixture(t)
	rig := newFeedRig(t, h)
	clock := useClock(t, t0)
	end := t0.Add(time.Hour)
	rig.plans[1] = planState{Tier: "gold", Status: "canceled", PeriodEnd: &end}
	res, _ := serve(privateRequest(rigToken+".xml", nil))
	if !strings.Contains(res.Body, "Gold Ep") || strings.Contains(res.Body, "Your support has ended") {
		t.Fatal("a canceled plan loses access before its period end")
	}
	*clock = end.Add(time.Minute)
	res, _ = serve(privateRequest(rigToken+".xml", nil))
	if res.Status != http.StatusOK || strings.Count(res.Body, "<item>") != 1 || !strings.Contains(res.Body, "Your support has ended") ||
		strings.Contains(res.Body, "<enclosure") || strings.Contains(res.Body, "Gold Ep") {
		t.Fatalf("lapsed feed: %d %s", res.Status, res.Body)
	}
}

func TestPrivateFeedLapsesAfterTheCancelWebhook(t *testing.T) { // A3, end to end
	rig := newStripeHookRig(t)
	seed := podcastFixture(t)
	callHost = rig.h.handle
	rig.h.entities, rig.h.media = seed.entities, seed.media
	listEntities(t, rig.h)
	seedPrivate(t, rig.h)
	newFeedRig(t, rig.h)
	clock := useClock(t, t0)
	end := t0.Add(time.Hour)
	rig.h.db[sqlPlanOf] = func([]any) (string, int64, error) {
		return mustJSON(planState{Tier: "gold", Status: rig.applied.heldStatus, PeriodEnd: &end}), 0, nil
	}
	rig.applied.heldStatus = "active"
	if res, _ := serve(privateRequest(rigToken+".xml", nil)); !strings.Contains(res.Body, "Gold Ep") {
		t.Fatal("active plan has no private episodes")
	}
	raw, err := os.ReadFile("testdata/events/subscription_deleted.json")
	if err != nil {
		t.Fatal(err)
	}
	if status, out := postHook(t, signedHook(string(raw))); status != 200 {
		t.Fatalf("webhook %d %s", status, out)
	}
	if rig.applied.heldStatus != "canceled" {
		t.Fatalf("status %q after the webhook", rig.applied.heldStatus)
	}
	if res, _ := serve(privateRequest(rigToken+".xml", nil)); !strings.Contains(res.Body, "Gold Ep") {
		t.Fatal("a canceled plan loses access before its period end")
	}
	*clock = end.Add(time.Minute)
	res, _ := serve(privateRequest(rigToken+".xml", nil))
	if strings.Count(res.Body, "<item>") != 1 || !strings.Contains(res.Body, "Your support has ended") {
		t.Fatalf("lapsed feed: %s", res.Body)
	}
}

func TestPrivateFeedDatabaseErrors(t *testing.T) {
	h, _ := privateFixture(t)
	newFeedRig(t, h)
	useClock(t, t0)
	h.db[sqlFeedTokenLookup] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
	}
	res, _ := serve(privateRequest(rigToken+".xml", nil))
	if res.Status != http.StatusServiceUnavailable || res.Headers["Cache-Control"] != "private, no-store" {
		t.Errorf("%d %v", res.Status, res.Headers)
	}
}

func TestPrivateFeedListsEntryWithoutEvent(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	fakePrivateDB(h, m)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	lists := countLists(t, false)
	res, err := serve(privateRequest("nope"+rigToken[4:]+".xml", nil))
	if err != nil || res.Status != http.StatusNotFound || *lists != 0 {
		t.Fatalf("unknown token: status %d err %v, %d lists", res.Status, err, *lists)
	}
	res, err = serve(privateRequest(rigToken+".xml", nil))
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("status %d err %v", res.Status, err)
	}
	for _, want := range []string{"Gated Paid Ep", "Plain Ep"} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("private feed lacks %q", want)
		}
	}
}

func TestPrivateFeedNoAddressIs503(t *testing.T) {
	h, _ := privateFixture(t)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	withoutAddress(h)
	res, err := serve(privateRequest(rigToken+".xml", nil))
	if err != nil || res.Status != http.StatusServiceUnavailable || res.Headers["Cache-Control"] != "private, no-store" || strings.Contains(res.Body, "<rss") {
		t.Fatalf("status %d err %v headers %v", res.Status, err, res.Headers)
	}
}

func TestPrivateFeedCachesTheBodyPerLink(t *testing.T) {
	h, _ := privateFixture(t)
	rig := newFeedRig(t, h)
	useClock(t, t0)
	rig.plans[1] = goldPlan()
	other := strings.Repeat("Z", 43)
	rig.tokens[hashToken(other)] = &feedRigToken{ID: 11, MemberID: 1}
	pages := func() int {
		n := 0
		for _, c := range h.dbCalls() {
			if c.sql == sqlPodcastPrivatePage {
				n++
			}
		}
		return n
	}
	first, _ := serve(privateRequest(rigToken+".xml", nil))
	before := pages()
	if before == 0 {
		t.Fatal("the first request did not assemble")
	}
	second, _ := serve(privateRequest(rigToken+".xml", nil))
	if second.Status != http.StatusOK || second.Body != first.Body || pages() != before {
		t.Fatalf("status %d, %d new page reads", second.Status, pages()-before)
	}
	third, _ := serve(privateRequest(other+".xml", nil))
	if third.Status != http.StatusOK || third.Body == first.Body || !strings.Contains(third.Body, other) || strings.Contains(third.Body, rigToken) {
		t.Fatalf("second link: status %d", third.Status)
	}
}

func TestPrivateBodyCacheEvictsOldestAndSkipsHugeBodies(t *testing.T) {
	resetPodcastCaches()
	t.Cleanup(resetPodcastCaches)
	keepPrivate("huge", strings.Repeat("x", privateCacheMax+1))
	if _, ok := cachedPrivate("huge"); ok {
		t.Fatal("a body over the cap was kept")
	}
	half := strings.Repeat("a", privateCacheMax/2)
	keepPrivate("a", half)
	keepPrivate("b", half)
	keepPrivate("c", "c")
	if _, ok := cachedPrivate("a"); ok {
		t.Error("the oldest body stayed")
	}
	if _, ok := cachedPrivate("b"); !ok {
		t.Error("b was evicted")
	}
	if _, ok := cachedPrivate("c"); !ok {
		t.Error("c was not kept")
	}
	if privateBodies.bytes > privateCacheMax {
		t.Errorf("%d bytes held", privateBodies.bytes)
	}
}
