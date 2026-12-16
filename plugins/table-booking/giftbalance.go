package main

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /gift-cards/balance", serveGiftBalance) }

const (
	balanceLimit  = 30               // lookups per window, site-wide: the host passes no client address
	balanceWindow = 10 * time.Minute // the length of a window
)

// lookupCountSQL ($1 window key, $2 seconds to keep it) counts one lookup in
// the window and answers the count so far.
const lookupCountSQL = `INSERT INTO tb_meta (key, value, expires_at) VALUES ($1::text, '1', now() + make_interval(secs => $2::int))
 ON CONFLICT (key) DO UPDATE SET value = ((tb_meta.value)::int + 1)::text RETURNING to_jsonb((value)::int)`

// viewTokenSQL ($1 view key, $2 card id) keeps a result link for ten minutes.
const viewTokenSQL = `INSERT INTO tb_meta (key, value, expires_at) VALUES ($1::text, $2::text, now() + interval '10 minutes') RETURNING to_jsonb(1)`

// countLookup counts one code lookup in the current site-wide window, for the
// balance page and the pay step alike, and answers the count so far.
func countLookup() (int, error) {
	secs := int64(balanceWindow.Seconds())
	var n int
	err := dbJSON(lookupCountSQL, &n, "gl:"+strconv.FormatInt(now().Unix()/secs*secs, 10), int(2*secs))
	return n, err
}

func balanceBack(step string) sdk.HTTPResponse {
	q := url.Values{}
	if step != "" {
		q.Set("step", step)
	}
	return see303(pathGiftBalance, q)
}

// serveGiftBalance is POST /gift-cards/balance: the full code of an active
// card gives a ten-minute result link. Unknown, unpaid and void codes get the
// same answer, and the lookups of all guests share one limit per window, so a
// code cannot be guessed. The code is never logged, stored or put in a URL.
func serveGiftBalance(r sdk.HTTPRequest) sdk.HTTPResponse {
	origin := siteOrigin()
	if origin == "" {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	if v.Get("website") != "" {
		return balanceBack("notfound")
	}
	key, err := hmacKey()
	if err != nil {
		return balanceBack("error")
	}
	if !tokenFresh(key, v.Get("ft")) {
		return balanceBack("")
	}
	if first, err := consumeFormToken(v.Get("ft")); err != nil {
		return balanceBack("error")
	} else if !first {
		return balanceBack("")
	}
	n, err := countLookup()
	if err != nil {
		logStep("gift lookup count", err)
		return balanceBack("error")
	}
	if n > balanceLimit {
		return balanceBack("limit")
	}
	body := normaliseCode(v.Get("code"))
	if body == "" {
		return balanceBack("notfound")
	}
	c, err := cardByCode(codeHash(key, body))
	if err != nil {
		logStep("gift lookup", err)
		return balanceBack("error")
	}
	if c == nil || c.State != "active" {
		return balanceBack("notfound")
	}
	tok, err := newSecret()
	if err == nil {
		var one int
		err = dbJSON(viewTokenSQL, &one, viewKey(key, tok), strconv.FormatInt(c.ID, 10))
	}
	if err != nil {
		logStep("gift view", err)
		return balanceBack("error")
	}
	return see303(pathGiftBalance, url.Values{"t": {tok}})
}
