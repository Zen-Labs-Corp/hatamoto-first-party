package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Hourly counters keep the order lookup and the test send from being used as a
// mail cannon. One statement counts and returns the new count, so two requests
// never read the same number.
const sqlHitLimit = `WITH u AS (INSERT INTO mail_limits (scope, hour, n) VALUES ($1::text, $2::timestamptz, 1)
  ON CONFLICT (scope, hour) DO UPDATE SET n = mail_limits.n + 1 RETURNING n) SELECT to_jsonb(n) FROM u`

const sqlPruneLimits = `DELETE FROM mail_limits WHERE hour < $1::timestamptz`

// sqlLookupOrders lists the paid orders of one address, newest first.
const sqlLookupOrders = `SELECT COALESCE(jsonb_agg(jsonb_build_object('number', number, 'token', token, 'created_at', created_at) ORDER BY created_at DESC), '[]'::jsonb)
  FROM (SELECT number, token, created_at FROM orders WHERE lower(email) = lower($1::text) AND anonymised_at IS NULL AND number > 0
    AND created_at >= $2::timestamptz ORDER BY created_at DESC LIMIT $3::int) o`

type lookupOrder struct {
	Number    int64     `json:"number"`
	Token     string    `json:"token"`
	CreatedAt time.Time `json:"created_at"`
}

// emailScope is the counter scope of an address: a hash, never the address.
func emailScope(email string) string {
	s := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(s[:])
}

// hitLimit counts one use of scope in the current UTC hour and returns the count.
func hitLimit(scope string) (int, error) {
	var n int
	err := dbJSON(sqlHitLimit, &n, scope, stamp(now().UTC().Truncate(time.Hour)))
	return n, err
}

// lookupList is the newest orders of an address from the last lookupMonths.
func lookupList(email string) ([]lookupOrder, error) {
	var out []lookupOrder
	err := dbJSON(sqlLookupOrders, &out, email, stamp(now().AddDate(0, -lookupMonths, 0)), maxLookupOrders)
	return out, err
}

// pruneLimits deletes the counters of hours that are over.
func pruneLimits() error {
	return dbExec(sqlPruneLimits, stamp(now().Add(-2*time.Hour)))
}

// lookupDoc is the built-in orders_lookup mail: one link per order, newest first.
func lookupDoc(f flow, origin string, list []lookupOrder) mailDoc {
	d := mailDoc{Subject: "Your orders"}
	d.Lead = []string{"Here are links to your orders from the last 2 years."}
	for _, o := range list {
		label := "Order " + f.OrderPrefix + strconv.FormatInt(o.Number, 10) + ", " + o.CreatedAt.UTC().Format("2 Jan 2006")
		d.Links = append(d.Links, [2]string{label, origin + pathOrder + "?" + qT + "=" + o.Token})
	}
	return d
}

// lookupOrders answers POST /orders (CONTRACT.md section 25): the same 303 for
// every input, so the answer says nothing about which addresses have orders.
// For a valid address under the site cap every read runs whatever an earlier
// one returned, and only the send depends on the result. The mail goes out directly: no queue
// row, no event, and the address is kept nowhere.
func lookupOrders(form url.Values) sdk.HTTPResponse {
	done := lookupDone()
	email := strings.TrimSpace(form.Get(fieldEmail))
	if !validEmail(email) {
		return done
	}
	f, errF := readFlow()
	t, errT := loadMailText(mailOrdersLookup)
	site, errS := hitLimit(scopeSite)
	// Past the site cap the answer is already decided: no per-email counter row, no lookup.
	var (
		mine       int
		list       []lookupOrder
		errE, errL error
	)
	if errS == nil && site <= maxLookupsSite {
		mine, errE = hitLimit(emailScope(email))
		list, errL = lookupList(email)
	}
	if err := errors.Join(errF, errT, errS, errE, errL); err != nil {
		logLine("cart lookup failed: " + hostCode(err))
		return done
	}
	if site > maxLookupsSite || mine > maxLookupsEmail || len(list) == 0 {
		return done
	}
	origin := siteOrigin()
	if origin == "" {
		logLine("cart lookup skipped: no site address")
		return done
	}
	d := t.apply(lookupDoc(f, origin, list), mailVars{Shop: shopLabel(f)})
	d.To = email
	m, _, err := d.out()
	if err == nil {
		err = sendMail(m)
	}
	if err != nil {
		logLine("cart lookup mail failed: " + hostCode(err))
	}
	return done
}

// lookupDone is the one answer of POST /orders.
func lookupDone() sdk.HTTPResponse { return see303(pathOrders + "?" + qSent + "=1") }

// hostCode is the host error code of err, "error" for anything else. It never
// carries the message, which could name an address.
func hostCode(err error) string {
	var he *sdk.HostError
	if errors.As(err, &he) {
		return he.Code
	}
	return "error"
}
