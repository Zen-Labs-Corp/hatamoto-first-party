package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var (
	feedsView  = map[string][]string{"view": {"podcast_feeds"}}
	revokeView = map[string][]string{"view": {"podcast_feed_revoke"}}
)

// feedOwnerRig is the owner list over a fake token and fetch table: it applies
// the same window and threshold as the SQL, from the arguments it is given.
type feedOwnerRig struct {
	rig     *feedRig
	emails  map[int64]string
	fetches map[int64][][2]string // token id -> (day, app)
	revokes [][]any
}

func newFeedOwnerRig(t *testing.T) *feedOwnerRig {
	t.Helper()
	h, _ := privateFixture(t)
	r := &feedOwnerRig{rig: newFeedRig(t, h), emails: map[int64]string{10: "ada@example.com", 11: "bob@example.com"}, fetches: map[int64][][2]string{}}
	r.rig.tokens["h11"] = &feedRigToken{ID: 11, MemberID: 2}
	useClock(t, t0)
	h.db[sqlFeedOwnerList] = func(a []any) (string, int64, error) {
		since, limit := argStr(a, 0), int(argInt(a, 1))
		out := map[string]any{"active": 0, "shared": 0, "rows": []map[string]any{}}
		rows, active, shared := []map[string]any{}, 0, 0
		for _, id := range []int64{10, 11} {
			tok := r.rig.byID(id)
			if tok == nil || tok.Revoked {
				continue
			}
			apps := map[string]bool{}
			for _, f := range r.fetches[id] {
				if f[0] >= since {
					apps[f[1]] = true
				}
			}
			active++
			if len(apps) > limit {
				shared++
				rows = append([]map[string]any{{"id": id, "email": r.emails[id], "apps": len(apps)}}, rows...)
			} else {
				rows = append(rows, map[string]any{"id": id, "email": r.emails[id], "apps": len(apps)})
			}
		}
		out["active"], out["shared"], out["rows"] = active, shared, rows
		return mustJSON(out), 0, nil
	}
	h.db[sqlFeedTokenRevokeID] = func(a []any) (string, int64, error) {
		r.revokes = append(r.revokes, a)
		if tok := r.rig.byID(argInt(a, 0)); tok != nil && !tok.Revoked {
			tok.Revoked = true
			return "", 1, nil
		}
		return "", 0, nil
	}
	return r
}

// byID is the fake token row with that id, or nil.
func (r *feedRig) byID(id int64) *feedRigToken {
	for _, t := range r.tokens {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// spread records n distinct apps for a token on the given days.
func (r *feedOwnerRig) spread(id int64, n int, days ...string) {
	for i := 0; i < n; i++ {
		r.fetches[id] = append(r.fetches[id], [2]string{days[i%len(days)], "app" + string(rune('a'+i))})
	}
}

func ownerFeeds(t *testing.T, u *sdk.HTTPUser) (int, map[string]any) {
	t.Helper()
	return adminGet(t, "/admin/members", u, feedsView)
}

func TestOwnerFeedsListFlagsSevenAppsInAWeek(t *testing.T) { // ISC-9
	r := newFeedOwnerRig(t)
	r.spread(10, 7, "2026-12-30", "2027-01-01") // t0 is 2027-01-01
	r.spread(11, 6, "2027-01-01")
	code, body := ownerFeeds(t, asOwner)
	if code != http.StatusOK || body["active"] != 2.0 || body["shared"] != 1.0 {
		t.Fatalf("%d %v", code, body)
	}
	rows := body["rows"].([]any)
	first := rows[0].(map[string]any)
	if first["id"] != 10.0 || first["apps"] != 7.0 || first["email"] != "a***@example.com" {
		t.Errorf("first row %v", first)
	}
	if strings.Contains(mustJSON(body), "ada@example.com") || strings.Contains(mustJSON(body), "token_hash") {
		t.Errorf("reply leaks: %v", body)
	}
}

func TestOwnerFeedsWindowIsSevenUTCDays(t *testing.T) {
	r := newFeedOwnerRig(t)
	r.spread(10, 7, "2026-12-26", "2026-12-25") // 8+ days back: outside the window
	if _, body := ownerFeeds(t, asOwner); body["shared"] != 0.0 {
		t.Fatalf("old fetches count: %v", body)
	}
	var since string
	r.rig.h.db[sqlFeedOwnerList] = func(a []any) (string, int64, error) {
		since = argStr(a, 0)
		return `{"active":0,"shared":0,"rows":null}`, 0, nil
	}
	_, body := ownerFeeds(t, asOwner)
	if since != t0.UTC().AddDate(0, 0, -6).Format(time.DateOnly) || body["rows"] == nil {
		t.Errorf("window starts %q, rows %v", since, body["rows"])
	}
}

func TestOwnerFeedsAreOwnerOnly(t *testing.T) {
	r := newFeedOwnerRig(t)
	if code, _ := ownerFeeds(t, asEditor); code != http.StatusForbidden {
		t.Errorf("editor list: %d", code)
	}
	res, _ := serve(adminJSONReq(asEditor, `{"id":10}`))
	if res.Status != http.StatusForbidden || len(r.revokes) != 0 {
		t.Errorf("editor revoke: %d", res.Status)
	}
}

// adminJSONReq is the revoke request of the given user with a JSON body.
func adminJSONReq(u *sdk.HTTPUser, body string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Pattern: "/admin/members", User: u, Query: revokeView, Body: body,
		Headers: map[string]string{"content-type": "application/json"}}
}

func TestOwnerRevokeKillsTheLink(t *testing.T) { // ISC-4, ISC-9
	newFeedOwnerRig(t)
	res, _ := serve(adminJSONReq(asOwner, `{"id":10}`))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, `"revoked":true`) {
		t.Fatalf("revoke: %d %s", res.Status, res.Body)
	}
	if feed, _ := serve(privateRequest(rigToken+".xml", nil)); feed.Status != http.StatusNotFound {
		t.Errorf("revoked link answers %d", feed.Status)
	}
	if res, _ = serve(adminJSONReq(asOwner, `{"id":10}`)); !strings.Contains(res.Body, `"revoked":false`) {
		t.Errorf("second revoke: %s", res.Body)
	}
	if res, _ = serve(adminJSONReq(asOwner, `{"id":999}`)); !strings.Contains(res.Body, `"revoked":false`) {
		t.Errorf("unknown id: %s", res.Body)
	}
}

func TestOwnerRevokeRefusesBadBodies(t *testing.T) {
	r := newFeedOwnerRig(t)
	for name, body := range map[string]string{"unknown key": `{"id":1,"x":2}`, "no id": `{}`, "zero": `{"id":0}`, "negative": `{"id":-3}`, "text": `nope`} {
		if res, _ := serve(adminJSONReq(asOwner, body)); res.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, res.Status)
		}
	}
	if len(r.revokes) != 0 {
		t.Errorf("%d revokes ran", len(r.revokes))
	}
}
