package main

import (
	"crypto/hmac"
	"net/url"
	"regexp"

	"hatamoto.dev/sdk"
)

var codeRe = regexp.MustCompile(`^[0-9]{6}$`)

// codeTrySQL counts one try and enforces the lock in the same statement, so a
// try is counted before the code is compared. A lock that has ended starts a
// fresh count. The try that reaches the cap sets the 24 hour lock.
const codeTrySQL = `UPDATE lst_claims SET attempts = CASE WHEN locked_until <= now() THEN 1 ELSE attempts + 1 END,
 locked_until = CASE WHEN (CASE WHEN locked_until <= now() THEN 1 ELSE attempts + 1 END) >= $3::int THEN now() + interval '24 hours' ELSE NULL END,
 updated_at = now()
WHERE contributor_id = $1::bigint AND entity_id = $2::text AND status = 'pending' AND (locked_until IS NULL OR locked_until <= now())
RETURNING jsonb_build_object('id', id, 'method', method, 'locked', coalesce(locked_until > now(), false))`

const codeLockedSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_claims WHERE contributor_id = $1::bigint AND entity_id = $2::text AND status = 'pending' AND locked_until > now()))`

const codeHashSQL = `SELECT to_jsonb(code_hash) FROM lst_claim_codes WHERE claim_id = $1::bigint AND expires_at > now()`

// serveClaimCode is POST /c/claim/code: a signed-in contributor enters the six
// digit code of a pending claim. The form carries c, b (with the entry) and
// code.
func serveClaimCode(r sdk.HTTPRequest) sdk.HTTPResponse {
	return serveSessionPost(r, checkClaimCode)
}

func checkClaimCode(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	code := form.Get("code")
	if !codeRe.MatchString(code) {
		return msgBack(key, b, "bad_code") // malformed input does not count as a try
	}
	s := loadSettings()
	e := resolveEntryID(s, b.E)
	if e == nil {
		return msgBack(key, b, "gone")
	}
	var claim struct {
		ID     int64  `json:"id"`
		Method string `json:"method"`
		Locked bool   `json:"locked"`
	}
	err := dbJSON(codeTrySQL, &claim, c.ID, e.ID, s.ClaimCodeTries)
	switch {
	case err == errNoRows:
		var locked bool
		if err := dbJSON(codeLockedSQL, &locked, c.ID, e.ID); err != nil {
			return unavailableReply()
		}
		if locked {
			return msgBack(key, b, "locked")
		}
		return msgBack(key, b, "no_claim")
	case err != nil:
		return unavailableReply()
	}
	if under, err := entryLimitHit(key, "tries", e.ID, claimEntryTriesDay); err != nil {
		return unavailableReply()
	} else if !under {
		return msgBack(key, b, "locked") // the entry's tries for today are spent: nothing is compared
	}
	var stored string
	switch err := dbJSON(codeHashSQL, &stored, claim.ID); {
	case err == errNoRows:
		return msgBack(key, b, "expired")
	case err != nil:
		return unavailableReply()
	}
	if !hmac.Equal([]byte(codeHash(key, claim.ID, claim.Method, code)), []byte(stored)) {
		if claim.Locked {
			return msgBack(key, b, "locked")
		}
		return claimBack(key, b, "bad_code", e.ID, claim.ID)
	}
	if err := dbExec(`DELETE FROM lst_claim_codes WHERE claim_id = $1::bigint`, claim.ID); err != nil {
		return unavailableReply()
	}
	return decideVerifiedClaim(key, b, s, e, claim.ID, claim.Method)
}

// decideVerifiedClaim approves a claim whose code matched, or leaves it waiting
// for the owner. A second manager always waits (current managers are told);
// claim_auto_approve decides for the first.
func decideVerifiedClaim(key []byte, b back, s settings, e *entryRef, claimID int64, method string) sdk.HTTPResponse {
	already, err := hasApproved(e.ID)
	if err != nil {
		return unavailableReply()
	}
	auto := s.ClaimAutoApprove == "listed_and_domain" || (s.ClaimAutoApprove == "listed" && method == "listed_code")
	if auto && !already {
		ok, full, err := approveClaim(claimID, s.ClaimMaxManagers, "")
		switch {
		case err != nil:
			return unavailableReply()
		case ok:
			return msgBack(key, b, "verified")
		case !full:
			return msgBack(key, b, "no_claim") // decided by someone else meanwhile
		}
	}
	n, err := dbExecN(`UPDATE lst_claims SET status = 'waiting', attempts = 0, locked_until = NULL, updated_at = now() WHERE id = $1::bigint AND status = 'pending'`, claimID)
	switch {
	case err != nil:
		return unavailableReply()
	case n == 0:
		return msgBack(key, b, "no_claim")
	}
	if already {
		managers, err := managersOf(e.ID)
		if err != nil {
			logID("listings managers not read for", e.ID)
		}
		for _, to := range managers {
			if err := sendMail(managerClaimMail(to, e.Name)); err != nil {
				logMailStep("claim manager notice", err)
			}
		}
	}
	if s.OwnerEmail != "" {
		if err := sendMail(ownerClaimMail(s.OwnerEmail, e.Name)); err != nil {
			logMailStep("claim owner notice", err)
		}
	}
	return msgBack(key, b, "waiting")
}
