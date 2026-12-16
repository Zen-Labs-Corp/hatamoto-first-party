package main

import "hatamoto.dev/sdk"

// cookieSID is the contributor session cookie, declared in plugin.json.
const cookieSID = "sid"

// contributor is the signed-in visitor behind a live session.
type contributor struct {
	ID      int64  `json:"id"`
	Email   string `json:"email"`
	SidHash string `json:"-"`
}

// sessionOf reads the sid cookie and returns the contributor of a live
// session, or nil when there is none or the read fails. It changes no row.
func sessionOf(cookies map[string]string) *contributor {
	sid := cookies[cookieSID]
	if !tokenRe.MatchString(sid) {
		return nil
	}
	var c contributor
	err := dbJSON(`SELECT jsonb_build_object('id', c.id, 'email', c.email)
FROM lst_sessions s JOIN lst_contributors c ON c.id = s.contributor_id
WHERE s.sid_hash = $1 AND s.expires_at > now()`, &c, tokenHash(sid))
	if err != nil || c.ID == 0 {
		return nil
	}
	c.SidHash = tokenHash(sid)
	return &c
}

// startSession stores a new session for the contributor and returns the raw
// session id for the cookie; only its hash is stored.
func startSession(contributorID int64, days int) (string, error) {
	sid, err := newToken()
	if err != nil {
		return "", err
	}
	err = dbExec(`INSERT INTO lst_sessions (sid_hash, contributor_id, expires_at)
VALUES ($1, $2, now() + $3 * interval '1 day')`, tokenHash(sid), contributorID, days)
	if err != nil {
		return "", err
	}
	return sid, nil
}

// sidCookie is the cookie that starts a session for days days.
func sidCookie(raw string, days int) sdk.SetCookie {
	return sdk.SetCookie{Name: cookieSID, Value: raw, MaxAge: days * 86400, Path: "/"}
}

// clearSID expires the cookie (the host rejects a negative MaxAge).
func clearSID() sdk.SetCookie {
	return sdk.SetCookie{Name: cookieSID, Value: "", MaxAge: 1, Path: "/"}
}
