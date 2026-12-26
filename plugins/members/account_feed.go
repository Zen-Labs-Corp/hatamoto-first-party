package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// errNoFeedToken is a feed token row that could not be read back after it was
// written, or that does not match what the install key derives.
var errNoFeedToken = errors.New("no feed token")

// liveFeedRow is the member's live token row, or nil when there is none.
func liveFeedRow(memberID int64) (*struct {
	ID        int64  `json:"id"`
	Nonce     string `json:"nonce"`
	TokenHash string `json:"token_hash"`
}, error) {
	var row *struct {
		ID        int64  `json:"id"`
		Nonce     string `json:"nonce"`
		TokenHash string `json:"token_hash"`
	}
	err := dbJSON(sqlFeedTokenLive, &row, memberID)
	return row, err
}

// feedTokenOfMember returns the member's current private feed token. It makes
// the live row on first use, and replaces a row the install key no longer
// derives (the key was replaced), so the token returned is always one the
// feed route knows.
func feedTokenOfMember(key []byte, memberID int64, at time.Time) (string, error) {
	row, err := liveFeedRow(memberID)
	if err != nil {
		return "", err
	}
	if row != nil {
		tok := feedToken(key, memberID, row.Nonce)
		if ctEq(hashToken(tok), row.TokenHash) {
			return tok, nil
		}
		if err := dbExec(sqlFeedTokenRevokeMember, memberID, timeArg(at)); err != nil {
			return "", err
		}
	}
	nonce, err := newCode()
	if err != nil {
		return "", err
	}
	if err := dbExec(sqlFeedTokenInsert, memberID, nonce, hashToken(feedToken(key, memberID, nonce)), timeArg(at)); err != nil {
		return "", err
	}
	if row, err = liveFeedRow(memberID); err != nil {
		return "", err
	}
	if row == nil {
		return "", errNoFeedToken
	}
	tok := feedToken(key, memberID, row.Nonce)
	if !ctEq(hashToken(tok), row.TokenHash) {
		return "", errNoFeedToken
	}
	return tok, nil
}

// podcastInUse is true once the site has an episode a feed could carry. A read
// that fails counts as not in use, so no block and no token row come of it.
func podcastInUse() bool {
	var in bool
	if err := dbJSON(sqlPodcastInUse, &in); err != nil {
		logWarn("account: feed podcast " + hostCode(err))
		return false
	}
	return in
}

// accountFeed adds the private feed block to the account content for a member
// whose plan holds (paid or complimentary) and only when the site has an
// episode to carry. Any failure leaves the block out.
func accountFeed(c map[string]any, memberID int64, p planState, at time.Time, grace int) {
	if paid, _ := holdsPaid(p, at, grace); !paid {
		return
	}
	if !podcastInUse() {
		return
	}
	key, err := nlKey()
	if err != nil {
		logWarn("account: feed key " + hostCode(err))
		return
	}
	tok, err := feedTokenOfMember(key, memberID, at)
	if err != nil {
		logWarn("account: feed " + hostCode(err))
		return
	}
	origin, err := siteBase()
	if err != nil {
		logWarn("account: feed origin " + hostCode(err))
		return
	}
	url := privateFeedURL(origin, tok)
	c["feed"] = map[string]any{"url": url, "host_path": strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://")}
}

// rotateFeed answers POST /prefs with rotate_feed: the live token stops
// working at once and the member gets a new one, then back to the account page.
// A member whose plan does not hold has no feed, so nothing changes.
func rotateFeed(sess *session) sdk.HTTPResponse {
	unavailable := plain(http.StatusServiceUnavailable, "try again later")
	p, err := planOf(sess.MemberID)
	if err != nil {
		logWarn("feed: plan " + hostCode(err))
		return unavailable
	}
	grace := defaultGraceDays
	if s, err := loadSettings(); err == nil {
		grace = s.graceDays()
	}
	at := now()
	if paid, _ := holdsPaid(p, at, grace); !paid {
		return see(pathAccount)
	}
	key, err := nlKey()
	if err != nil {
		logWarn("feed: key " + hostCode(err))
		return unavailable
	}
	if err := dbExec(sqlFeedTokenRevokeMember, sess.MemberID, timeArg(at)); err != nil {
		logWarn("feed: revoke " + hostCode(err))
		return unavailable
	}
	if _, err := feedTokenOfMember(key, sess.MemberID, at); err != nil {
		logWarn("feed: new " + hostCode(err))
		return unavailable
	}
	return see(pathAccount)
}
