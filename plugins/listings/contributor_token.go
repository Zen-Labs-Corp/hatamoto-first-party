package main

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"strconv"
	"strings"
)

const (
	viewPrefix   = "v1."
	maxViewBytes = 1024
	viewMACLen   = 32
)

// view is the signed value of the t query parameter. K is the kind: msg (a
// message key M), link (a sign-in link was checked) or claim (entry E, claim L).
type view struct {
	K string `json:"k"`
	M string `json:"m,omitempty"`
	E string `json:"e,omitempty"`
	L string `json:"l,omitempty"`
	X int64  `json:"x"`
}

func b64JSON(v any) (string, bool) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", false
	}
	return base64.RawURLEncoding.EncodeToString(raw), true
}

// signView makes "v1." payload "." mac. The MAC is under the "view:" domain.
func signView(key []byte, v view) string {
	payload, _ := b64JSON(v)
	return viewPrefix + payload + "." + mac(key, "view:"+payload)[:viewMACLen]
}

// readView checks shape, MAC and expiry, then decodes. Anything else is !ok.
func readView(key []byte, t string) (view, bool) {
	var v view
	rest, ok := strings.CutPrefix(t, viewPrefix)
	if !ok {
		return v, false
	}
	payload, sum, ok := strings.Cut(rest, ".")
	if !ok || len(sum) != viewMACLen || len(payload) > base64.RawURLEncoding.EncodedLen(maxViewBytes) {
		return v, false
	}
	if !hmac.Equal([]byte(sum), []byte(mac(key, "view:"+payload)[:viewMACLen])) {
		return v, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(raw, &v) != nil || v.X < now().Unix() {
		return view{}, false
	}
	return v, true
}

// back is where a form returns to: the page path and, for a claim, the entry.
type back struct {
	P string `json:"p"`
	E string `json:"e,omitempty"`
}

// signBack makes the signed back field; "" when the path is not a site path.
func signBack(key []byte, b back) string {
	if !alertsPathRe.MatchString(b.P) || strings.Contains(b.P, "//") {
		return ""
	}
	payload, ok := b64JSON(b)
	if !ok {
		return ""
	}
	return payload + "." + mac(key, "back:"+payload)[:viewMACLen]
}

// readBack verifies a back field and re-checks the path.
func readBack(key []byte, s string) (back, bool) {
	var b back
	payload, sum, ok := strings.Cut(s, ".")
	if !ok || len(sum) != viewMACLen || len(payload) > base64.RawURLEncoding.EncodedLen(maxViewBytes) {
		return b, false
	}
	if !hmac.Equal([]byte(sum), []byte(mac(key, "back:"+payload)[:viewMACLen])) {
		return b, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(raw, &b) != nil || !alertsPathRe.MatchString(b.P) || strings.Contains(b.P, "//") {
		return back{}, false
	}
	return b, true
}

// backURL is the redirect target: the page path with the signed view token.
func backURL(b back, t string) string {
	return b.P + "?t=" + url.QueryEscape(t)
}

// csrfFor is the form token bound to one session.
func csrfFor(key []byte, sidHash string) string {
	return mac(key, "csrf:"+sidHash)[:viewMACLen]
}

func csrfOK(key []byte, sidHash, got string) bool {
	return len(got) == viewMACLen && hmac.Equal([]byte(got), []byte(csrfFor(key, sidHash)))
}

// newCode returns a uniform six digit claim code.
func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// codeHash is the stored form of a claim code, bound to its claim and to the
// method it was sent for (the stored method, such as "listed_code"). A code
// sent for one method does not match once the claim has switched to another.
func codeHash(key []byte, claimID int64, method, code string) string {
	return keyedHash(key, "claim-code", strconv.FormatInt(claimID, 10)+":"+method+":"+code)
}
