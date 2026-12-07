package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// mailgunMaxSkew is how far a webhook timestamp may be from now.
const mailgunMaxSkew = 15 * time.Minute

type mgSignature struct {
	Timestamp string `json:"timestamp"`
	Token     string `json:"token"`
	Signature string `json:"signature"`
}

type mgEventData struct {
	ID            string            `json:"id"`
	Event         string            `json:"event"`
	Severity      string            `json:"severity"`
	Recipient     string            `json:"recipient"`
	UserVariables map[string]string `json:"user-variables"`
	Message       struct {
		Headers struct {
			MessageID string `json:"message-id"`
		} `json:"headers"`
	} `json:"message"`
}

// serveMailgunHook is POST /hooks/mailgun. The signature (HMAC-SHA256 of the
// timestamp and token with the webhook signing key) is checked, with the
// timestamp window and the token replay table, before the event itself is
// decoded or anything is written. Bad or stale or replayed input is a 406, which
// Mailgun does not retry.
func serveMailgunHook(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadNL()
	if err != nil {
		logWarn("webhook: mailgun settings " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if s.MGHook == "" {
		return hookReply(http.StatusNotFound, "not found")
	}
	if !hookBody(r, "application/json") {
		return hookReply(http.StatusBadRequest, "bad request")
	}
	// Only the signature object is read before it is verified.
	var env struct {
		Signature mgSignature `json:"signature"`
	}
	if err := json.Unmarshal([]byte(r.Body), &env); err != nil {
		return hookReply(http.StatusBadRequest, "bad request")
	}
	sig := env.Signature
	if sig.Timestamp == "" || sig.Token == "" || len(sig.Token) > 200 || len(sig.Signature) != 64 {
		return hookReply(http.StatusNotAcceptable, "rejected")
	}
	mac := hmac.New(sha256.New, []byte(s.MGHook))
	mac.Write([]byte(sig.Timestamp + sig.Token))
	if !ctEq(hex.EncodeToString(mac.Sum(nil)), strings.ToLower(sig.Signature)) {
		return hookReply(http.StatusNotAcceptable, "rejected")
	}
	secs, err := strconv.ParseInt(sig.Timestamp, 10, 64)
	if err != nil {
		return hookReply(http.StatusNotAcceptable, "rejected")
	}
	if d := now().Sub(time.Unix(secs, 0)); d > mailgunMaxSkew || d < -mailgunMaxSkew {
		return hookReply(http.StatusNotAcceptable, "rejected")
	}
	seen, err := eventSeen("mailgun-token", sig.Token)
	if err != nil {
		logWarn("webhook: mailgun seen " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if seen {
		return hookReply(http.StatusNotAcceptable, "rejected")
	}

	var body struct {
		Data mgEventData `json:"event-data"`
	}
	if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
		return hookReply(http.StatusBadRequest, "bad request")
	}
	d := body.Data
	he := hookEvent{Provider: "mailgun", ID: d.ID, Recipient: d.Recipient, SendCode: d.UserVariables["hm_send"]}
	if mid := d.Message.Headers.MessageID; mid != "" {
		he.MessageID = "<" + strings.Trim(mid, "<>") + ">"
	}
	switch {
	case d.Event == "failed" && d.Severity == "permanent":
		he.Kind = "bounce"
	case d.Event == "complained":
		he.Kind = "complaint"
	case d.Event == "opened":
		he.Kind = "open"
	case d.Event == "clicked":
		he.Kind = "click"
	default:
		return hookReply(http.StatusOK, "ignored")
	}
	if he.ID == "" || len(he.ID) > 200 {
		he.ID = sig.Token
	}
	if err := applyEvent(he); err != nil {
		logWarn("webhook: mailgun apply " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if err := recordEvent("mailgun-token", sig.Token); err != nil {
		logWarn("webhook: mailgun record " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	return hookReply(http.StatusOK, "ok")
}
