package main

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// attrPublicEmail and attrWebsite are the directory schema's attribute names.
	attrPublicEmail = "public_email"
	attrWebsite     = "website"

	maxClaimNoteRunes   = 1000
	maxOpenClaimsEntry  = 5                // pending or waiting claims on one entry
	maxOpenClaimsPerson = 3                // pending or waiting claims of one contributor
	maxCodesPerDay      = 3                // codes mailed for one claim in 24 hours
	claimViewTTL        = 30 * time.Minute // how long a claim view token lives
	// Per entry and day, over all contributors. They live in lst_alert_limits,
	// not on a claim, so deleting an account does not reset them.
	claimEntryTriesDay = 30 // code tries
	claimEntryCodesDay = 10 // codes mailed
)

// claimMethods maps the form value to the stored method.
var claimMethods = map[string]string{"listed": "listed_code", "domain": "domain_code", "manual": "manual"}

// resolveEntryID returns the published entry of a configured content type with
// the id, or nil.
func resolveEntryID(s settings, id string) *entryRef {
	if id == "" || len(id) > maxRefID {
		return nil
	}
	var e entryRef
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		return nil
	}
	if e.ID == "" || !s.accepts(e.SchemaSlug) || e.Status != "published" {
		return nil
	}
	return &e
}

// claimTarget is the address a code goes to, or the status word why there is
// none. The listed method uses the address the entry publishes, the domain
// method the signed-in address when it is at the website's registrable domain.
// Neither reads the form, and neither uses a refused domain.
func claimTarget(s settings, e *entryRef, c *contributor, method string) (to, msg string) {
	switch method {
	case "listed":
		to = attrText(e.Attributes[attrPublicEmail])
		if !validEmail(to) || refused(emailDomain(to), s.ClaimRefused) {
			return "", "no_listed"
		}
	case "domain":
		to = c.Email
		site := attrText(e.Attributes[attrWebsite])
		if !sameRegistrable(to, site) || refused(emailDomain(to), s.ClaimRefused) || websiteRefused(site, s.ClaimRefused) {
			return "", "no_domain"
		}
	}
	return to, ""
}

// claimBack redirects with a signed claim view: the entry and the claim whose
// code the visitor is to enter. It never holds the code.
func claimBack(key []byte, b back, msg, entryID string, claimID int64) sdk.HTTPResponse {
	v := view{K: "claim", M: msg, E: entryID, L: strconv.FormatInt(claimID, 10), X: now().Add(claimViewTTL).Unix()}
	return seeOther(backURL(b, signView(key, v)))
}

// serveClaim is POST /c/claim: a signed-in contributor starts a claim by one of
// the three methods. The form carries c, b (with the entry), method and, for
// the manual check, note.
func serveClaim(r sdk.HTTPRequest) sdk.HTTPResponse {
	return serveSessionPost(r, startClaim)
}

func startClaim(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	method, ok := claimMethods[form.Get("method")]
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	s := loadSettings()
	e := resolveEntryID(s, b.E)
	if e == nil {
		return msgBack(key, b, "gone")
	}
	kind := form.Get("method")
	var note string
	if method == "manual" {
		note = capRunes(plainText(form.Get("note"), true), maxClaimNoteRunes)
		if note == "" {
			return msgBack(key, b, "note_needed")
		}
	}
	to, msg := claimTarget(s, e, c, kind)
	if msg != "" {
		return msgBack(key, b, msg)
	}
	status := "pending"
	if method == "manual" {
		status = "waiting"
	}
	// One statement: a new claim, or the contributor's own pending claim switched
	// to this method. A waiting or approved claim is left alone and no row
	// comes back.
	var row struct {
		ID     int64 `json:"id"`
		Locked bool  `json:"locked"`
	}
	err := dbJSON(`INSERT INTO lst_claims (entity_id, contributor_id, method, status)
SELECT $1::text, $2::bigint, $3::text, $4::text
WHERE EXISTS (SELECT 1 FROM lst_claims WHERE contributor_id = $2::bigint AND entity_id = $1::text AND status = 'pending')
 OR ((SELECT count(*) FROM lst_claims WHERE entity_id = $1::text AND status IN ('pending', 'waiting')) < $5::int
 AND (SELECT count(*) FROM lst_claims WHERE contributor_id = $2::bigint AND status IN ('pending', 'waiting')) < $6::int)
ON CONFLICT (contributor_id, entity_id) WHERE status IN ('pending', 'waiting', 'approved')
DO UPDATE SET method = EXCLUDED.method, status = EXCLUDED.status, updated_at = now() WHERE lst_claims.status = 'pending'
RETURNING jsonb_build_object('id', id, 'locked', coalesce(locked_until > now(), false))`,
		&row, e.ID, c.ID, method, status, maxOpenClaimsEntry, maxOpenClaimsPerson)
	switch {
	case err == errNoRows:
		var open struct {
			ID int64 `json:"id"`
		}
		err := dbJSON(`SELECT jsonb_build_object('id', id) FROM lst_claims WHERE contributor_id = $1::bigint AND entity_id = $2::text AND status IN ('waiting', 'approved')`, &open, c.ID, e.ID)
		switch {
		case err == errNoRows:
			return msgBack(key, b, "busy")
		case err != nil:
			return unavailableReply()
		}
		return msgBack(key, b, "already")
	case err != nil:
		return unavailableReply()
	}
	if method == "manual" {
		return claimManual(key, b, s, e, row.ID, note)
	}
	if row.Locked {
		return msgBack(key, b, "locked")
	}
	return claimSendCode(key, b, s, e, row.ID, method, to)
}

// claimManual keeps the note and tells the owner a claim waits.
func claimManual(key []byte, b back, s settings, e *entryRef, claimID int64, note string) sdk.HTTPResponse {
	err := dbExec(`INSERT INTO lst_claim_notes (claim_id, note) VALUES ($1::bigint, $2::text)
ON CONFLICT (claim_id) DO UPDATE SET note = EXCLUDED.note, created_at = now()`, claimID, note)
	if err != nil {
		return unavailableReply()
	}
	if s.OwnerEmail != "" {
		if err := sendMail(ownerClaimMail(s.OwnerEmail, e.Name)); err != nil {
			logMailStep("claim owner notice", err)
		}
	}
	return msgBack(key, b, "waiting")
}

// claimSendCode mails a fresh code for the claim, at most maxCodesPerDay times
// in 24 hours. Only the keyed hash of the code is stored.
func claimSendCode(key []byte, b back, s settings, e *entryRef, claimID int64, method, to string) sdk.HTTPResponse {
	n, err := dbExecN(`UPDATE lst_claims SET codes_sent = CASE WHEN last_code_at IS NULL OR last_code_at < now() - interval '24 hours' THEN 1 ELSE codes_sent + 1 END,
 last_code_at = now(), updated_at = now()
WHERE id = $1::bigint AND (codes_sent < $2::int OR last_code_at < now() - interval '24 hours')`, claimID, maxCodesPerDay)
	switch {
	case err != nil:
		return unavailableReply()
	case n == 0:
		return msgBack(key, b, "wait")
	}
	if under, err := entryLimitHit(key, "codes", e.ID, claimEntryCodesDay); err != nil {
		return unavailableReply()
	} else if !under {
		return msgBack(key, b, "wait")
	}
	code, err := newCode()
	if err != nil {
		return unavailableReply()
	}
	err = dbExec(`INSERT INTO lst_claim_codes (claim_id, code_hash, expires_at) VALUES ($1::bigint, $2::text, now() + $3::int * interval '1 minute')
ON CONFLICT (claim_id) DO UPDATE SET code_hash = EXCLUDED.code_hash, expires_at = EXCLUDED.expires_at, created_at = now()`,
		claimID, codeHash(key, claimID, method, code), s.ClaimCodeMinutes)
	if err != nil {
		return unavailableReply()
	}
	if err := sendMail(claimCodeMail(to, e.Name, code, s.ClaimCodeMinutes)); err != nil {
		logMailStep("claim code", err)
		return msgBack(key, b, "mail_failed")
	}
	return claimBack(key, b, "code_sent", e.ID, claimID)
}

// entryLimitHit counts one claim code try or mailed code for an entry today and
// reports whether the entry is still under max. It does not depend on any
// claim or contributor row, so "Delete my account" cannot reset it.
func entryLimitHit(key []byte, what, entityID string, max int) (bool, error) {
	return limitHit("glob", keyedHash(key, "claim-entry-"+what, entityID), max)
}
