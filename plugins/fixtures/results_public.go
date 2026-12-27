package main

import (
	"crypto/hmac"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	maxResultFormBytes = 8 << 10
	maxFormValue       = 500 // runes
	linkRefused        = "This link does not work. Ask the office for a new one."
	alreadySent        = "This result was already sent. The office can correct it."
)

func init() {
	handlePublic("GET /r/{token}", resultPage)
	handlePublic("POST /r/{token}", resultPost)
}

// linkCtx is a verified link: the signed claim, the token row and its match.
type linkCtx struct {
	tok   string
	key   []byte
	claim tokenClaim
	hash  string
	lm    linkMatch
	loc   *time.Location
}

const unavailableMsg = "This page is not available right now. Try again later."

// verifyToken runs the whole chain: signature and expiry, then the token row.
// A non-empty refusal is the message to show and nothing has been written;
// unavailable tells a host failure from a refused link.
func verifyToken(tok string) (c *linkCtx, refusal string, unavailable bool) {
	key, err := resultKey()
	if err != nil {
		logWarn("fixtures: result key failed: " + hostCode(err))
		return nil, unavailableMsg, true
	}
	claim, ok := parseResultToken(key, tok, time.Now())
	if !ok {
		return nil, linkRefused, false
	}
	hash := tokenHash(tok)
	lm, found, err := loadLinkMatch(hash, claim)
	if err != nil {
		logWarn("fixtures: result link lookup failed: " + hostCode(err))
		return nil, unavailableMsg, true
	}
	if !found {
		return nil, linkRefused, false
	}
	loc, _ := siteLocation(loadSettings())
	return &linkCtx{tok: tok, key: key, claim: claim, hash: hash, lm: lm, loc: loc}, "", false
}

// verifyLink verifies the token of a plugin route. A non-nil response is the
// refusal.
func verifyLink(r sdk.HTTPRequest) (*linkCtx, *sdk.HTTPResponse) {
	c, msg, unavailable := verifyToken(r.PathValues["token"])
	if c != nil {
		return c, nil
	}
	status := http.StatusForbidden
	if unavailable {
		status = http.StatusServiceUnavailable
	}
	res := messagePage(status, msg)
	return nil, &res
}

// sides names the sender's side and its opponent.
func (c *linkCtx) sides() (ours, theirs string) {
	if c.lm.SideID == c.lm.HomeSideID {
		return c.lm.Home, c.lm.Away
	}
	return c.lm.Away, c.lm.Home
}

func (c *linkCtx) view(kind string) formView {
	ours, theirs := c.sides()
	return formView{
		Kind: kind, Token: c.tok, FormToken: formToken(c.key, c.tok), Manager: c.lm.Manager,
		Side: ours, Opponent: theirs, Home: c.lm.Home, Away: c.lm.Away,
		Expires: c.claim.Expires.In(c.loc).Format("Monday"),
	}
}

// storedScore is how a stored result reads.
func storedScore(r *storedResult) string {
	switch {
	case r == nil:
		return ""
	case r.HomeScore != nil && r.AwayScore != nil:
		return fmt.Sprintf("%d-%d", *r.HomeScore, *r.AwayScore)
	}
	return r.ScoreText
}

func (c *linkCtx) donePage(status int) sdk.HTTPResponse {
	v := c.view("done")
	v.Score = storedScore(c.lm.Result)
	v.Message = alreadySent
	return htmlPage(status, v)
}

func resultPage(r sdk.HTTPRequest) sdk.HTTPResponse {
	c, refused := verifyLink(r)
	if refused != nil {
		return *refused
	}
	if resultsPageExists() {
		step := ""
		if first(r.Query["sent"]) == "1" {
			step = "sent"
		}
		return pageRedirect(c.tok, step)
	}
	switch {
	case first(r.Query["sent"]) == "1":
		return htmlPage(http.StatusOK, c.view("sent"))
	case c.lm.HasResult:
		return c.donePage(http.StatusOK)
	case c.lm.State != "scheduled":
		return messagePage(http.StatusOK, "This match is not waiting for a score. Ask the office if something is wrong.")
	}
	return htmlPage(http.StatusOK, c.view("form"))
}

func resultPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	c, refused := verifyLink(r)
	if refused != nil {
		return *refused
	}
	form, status := parseResultForm(r, c.siteOrigin())
	if status != 0 {
		return messagePage(status, formRefusal(status))
	}
	if !hmac.Equal([]byte(formToken(c.key, c.tok)), []byte(form.Get("ft"))) {
		return messagePage(http.StatusForbidden, linkRefused)
	}
	onPage := resultsPageExists()
	if onPage && (c.lm.HasResult || c.lm.State != "scheduled") {
		return pageRedirect(c.tok, "")
	}
	if c.lm.HasResult {
		return c.donePage(http.StatusConflict)
	}
	if c.lm.State != "scheduled" {
		return messagePage(http.StatusConflict, "This match is not waiting for a score. Ask the office if something is wrong.")
	}
	v := c.view("form")
	v.HomeScore, v.AwayScore = formValue(form, "home"), formValue(form, "away")
	v.ScoreText, v.Outcome = formValue(form, "score_text"), formValue(form, "outcome")
	v.Report, v.Reason, v.Off = formValue(form, "report"), formValue(form, "reason"), form.Get("off") == "1"
	// fail answers a refused entry: a redirect to the site page, or the
	// standalone page with the kept values when the site has no /results page.
	fail := func(step, msg string) sdk.HTTPResponse {
		if onPage {
			return pageRedirect(c.tok, step)
		}
		v.Message = msg
		return htmlPage(http.StatusBadRequest, v)
	}
	sent := func(step string) sdk.HTTPResponse {
		if onPage {
			return pageRedirect(c.tok, step)
		}
		return sentRedirect(c.tok)
	}
	if v.Off {
		reason, ok := cleanText(v.Reason, maxReason)
		if !ok || reason == "" {
			return fail("reason", stepMessages["reason"])
		}
		stored, err := storeOffReport(c.claim, c.hash, reason)
		if err != nil {
			logWarn("fixtures: off report failed: " + hostCode(err))
			return messagePage(http.StatusServiceUnavailable, "This page is not available right now. Try again later.")
		}
		if !stored {
			return sent("off-dup")
		}
		return sent("sent")
	}
	in, msg := c.input(v)
	if msg != "" {
		return fail(stepOf(msg), msg)
	}
	in, msg = validateResult(in, false)
	if msg != "" {
		return fail("check", msg)
	}
	stored, err := storeLinkResult(c.claim, c.hash, in)
	if err != nil {
		logWarn("fixtures: result store failed: " + hostCode(err))
		return messagePage(http.StatusServiceUnavailable, "This page is not available right now. Try again later.")
	}
	if !stored {
		return c.lostRace(onPage)
	}
	runInlineSync(c.loc)
	return sent("sent")
}

// stepOf names the refusal of c.input for the site page.
func stepOf(msg string) string {
	switch msg {
	case stepMessages["score"]:
		return "score"
	case stepMessages["outcome"]:
		return "outcome"
	}
	return "check"
}

// lostRace answers a sender whose write changed nothing: someone else sent a
// result first (shown), or the match cannot take one.
func (c *linkCtx) lostRace(onPage bool) sdk.HTTPResponse {
	if lm, found, err := loadLinkMatch(c.hash, c.claim); err == nil && found && lm.HasResult {
		if onPage {
			return pageRedirect(c.tok, "")
		}
		c.lm = lm
		return c.donePage(http.StatusConflict)
	}
	return messagePage(http.StatusConflict, "This result could not be saved. Ask the office.")
}

// input builds the result from the kept form values. "ours" and "theirs" are
// the sender's point of view; the store keeps home, draw, away.
func (c *linkCtx) input(v formView) (resultInput, string) {
	in := resultInput{ScoreText: v.ScoreText, ReportLine: v.Report}
	var msg string
	if in.HomeScore, msg = scoreValue(v.HomeScore); msg != "" {
		return in, msg
	}
	if in.AwayScore, msg = scoreValue(v.AwayScore); msg != "" {
		return in, msg
	}
	home := c.lm.SideID == c.lm.HomeSideID
	switch v.Outcome {
	case "":
	case "draw":
		in.Outcome = "draw"
	case "ours", "theirs":
		in.Outcome = "home"
		if home != (v.Outcome == "ours") {
			in.Outcome = "away"
		}
	default:
		return in, "Choose who won."
	}
	return in, ""
}

// scoreValue reads one score box: empty is none, anything but 1 to 3 digits is
// refused.
func scoreValue(s string) (*int, string) {
	if s == "" {
		return nil, ""
	}
	if len(s) > 3 || strings.Trim(s, "0123456789") != "" {
		return nil, "Scores go from 0 to 999."
	}
	n, _ := strconv.Atoi(s)
	return &n, ""
}

func formRefusal(status int) string {
	switch status {
	case http.StatusRequestEntityTooLarge:
		return "That is too much to send."
	case http.StatusForbidden:
		return linkRefused
	}
	return "Bad request."
}

func sentRedirect(tok string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  http.StatusSeeOther,
		Headers: map[string]string{"Location": "/p/fixtures/r/" + tok + "?sent=1", "Cache-Control": "no-store"},
	}
}

// siteOrigin is the origin the match entry is reachable at, "" when unknown.
// It is never read from the request.
func (c *linkCtx) siteOrigin() string {
	if c.lm.EntityID == "" {
		return ""
	}
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": c.lm.EntityID}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func capRunes(v string, n int) string {
	r := []rune(v)
	if len(r) > n {
		return string(r[:n])
	}
	return v
}

func formValue(v url.Values, k string) string {
	return capRunes(strings.TrimSpace(v.Get(k)), maxFormValue)
}

// parseResultForm reads a form post. The status is 0 when the body is usable,
// else the answer: 415 for another content type, 400 for a base64 body or one
// that does not parse, 413 above 8 KiB, 403 for an Origin header that is not
// the site origin (an absent one passes; when the origin is unknown any Origin
// header is refused).
func parseResultForm(r sdk.HTTPRequest, origin string) (url.Values, int) {
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	if err != nil || mt != "application/x-www-form-urlencoded" {
		return nil, http.StatusUnsupportedMediaType
	}
	if r.BodyB64 != "" {
		return nil, http.StatusBadRequest
	}
	if len(r.Body) > maxResultFormBytes {
		return nil, http.StatusRequestEntityTooLarge
	}
	if o := headerValue(r.Headers, "origin"); o != "" && o != origin {
		return nil, http.StatusForbidden
	}
	v, err := url.ParseQuery(r.Body)
	if err != nil {
		return nil, http.StatusBadRequest
	}
	return v, 0
}
