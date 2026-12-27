package main

import (
	"crypto/hmac"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The register link is <session id>.<expiry unix seconds>.<32 hex of HMAC>.
// The MAC binds the session, the expiry and the session's instructor, so a
// cover or a moved session ends the old link. These are pure functions; the
// session lookup is verifyRegisterLink.
var registerTokenRe = regexp.MustCompile(`^[0-9]{1,16}\.[0-9]{9,11}\.[0-9a-f]{32}$`)

// registerExpiry is 23:59:59 in loc on the local date of the session start.
func registerExpiry(start time.Time, loc *time.Location) time.Time {
	y, m, d := start.In(loc).Date()
	return time.Date(y, m, d, 23, 59, 59, 0, loc)
}

func registerMAC(key []byte, sid, exp int64, instructorID string) string {
	return mac(key, "register:"+strconv.FormatInt(sid, 10)+"."+strconv.FormatInt(exp, 10)+"."+instructorID)[:32]
}

// signRegister is the token of the register link of one session for its
// current instructor.
func signRegister(key []byte, sid int64, exp time.Time, instructorID string) string {
	return strconv.FormatInt(sid, 10) + "." + strconv.FormatInt(exp.Unix(), 10) + "." + registerMAC(key, sid, exp.Unix(), instructorID)
}

// registerClaim is what a token says before the database check.
type registerClaim struct {
	SessionID, Exp int64
	Sig            string
}

// parseRegister checks the shape and that the token has not expired at at. The
// MAC needs the session's instructor, so registerMACOK checks it after the
// lookup.
func parseRegister(tok string, at time.Time) (registerClaim, bool) {
	if !registerTokenRe.MatchString(tok) {
		return registerClaim{}, false
	}
	parts := strings.Split(tok, ".")
	sid, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || sid <= 0 {
		return registerClaim{}, false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || !at.Before(time.Unix(exp, 0)) {
		return registerClaim{}, false
	}
	return registerClaim{SessionID: sid, Exp: exp, Sig: parts[2]}, true
}

// registerMACOK reports whether the claim was signed for this instructor.
func registerMACOK(key []byte, c registerClaim, instructorID string) bool {
	return instructorID != "" && hmac.Equal([]byte(c.Sig), []byte(registerMAC(key, c.SessionID, c.Exp, instructorID)))
}

// registerFormToken ties the form of one link to that link.
func registerFormToken(key []byte, tok string) string {
	return mac(key, "register-form:"+tok)[:32]
}
