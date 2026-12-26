package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// feedOwnerRow is one private feed on the owner's list: whose, masked, and in
// how many apps it was read this week.
type feedOwnerRow struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Apps  int    `json:"apps"`
}

// servePodcastFeeds answers GET /admin/members?view=podcast_feeds for the
// owner: how many private feeds are live, how many look shared, and the
// shared ones first. Never a token or a full address.
func servePodcastFeeds(sdk.HTTPRequest) sdk.HTTPResponse {
	var out struct {
		Active int            `json:"active"`
		Shared int            `json:"shared"`
		Rows   []feedOwnerRow `json:"rows"`
	}
	since := now().UTC().AddDate(0, 0, 1-feedSharedDays).Format(time.DateOnly)
	if err := dbJSON(sqlFeedOwnerList, &out, since, feedSharedApps); err != nil {
		logWarn("admin: podcast feeds " + hostCode(err))
		return unavailable()
	}
	if out.Rows == nil {
		out.Rows = []feedOwnerRow{}
	}
	for i := range out.Rows {
		out.Rows[i].Email = maskEmail(out.Rows[i].Email)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "active": out.Active, "shared": out.Shared, "rows": out.Rows})
}

// servePodcastFeedRevoke answers POST /admin/members?view=podcast_feed_revoke
// for the owner: the link stops working at once, and its member gets a new one
// on their next visit to the account page.
func servePodcastFeedRevoke(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in struct {
		ID int64 `json:"id"`
	}
	if bad := adminBody(r, &in); bad != nil {
		return *bad
	}
	if in.ID < 1 {
		return badRequest("bad request")
	}
	n, err := dbExecN(sqlFeedTokenRevokeID, in.ID, timeArg(now()))
	if err != nil {
		logWarn("admin: podcast feed revoke " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "revoked": n == 1})
}
