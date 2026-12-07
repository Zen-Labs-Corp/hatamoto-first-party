package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// minHookSecret is the shortest path secret the Postmark webhook accepts.
const minHookSecret = 32

type pmHookEvent struct {
	RecordType string            `json:"RecordType"`
	ID         json.RawMessage   `json:"ID"`
	Type       string            `json:"Type"`
	MessageID  string            `json:"MessageID"`
	Email      string            `json:"Email"`
	Recipient  string            `json:"Recipient"`
	ReceivedAt string            `json:"ReceivedAt"`
	Metadata   map[string]string `json:"Metadata"`
}

// servePostmarkHook is POST /hooks/postmark/{secret}. Postmark does not sign its
// webhooks; the secret in the path is the check, and it is compared before the
// body is read. Without a configured secret of at least 32 characters the route
// is not there.
func servePostmarkHook(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadNL()
	if err != nil {
		logWarn("webhook: postmark settings " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if len(s.PostmarkHook) < minHookSecret || !ctEq(r.PathValues["secret"], s.PostmarkHook) {
		return hookReply(http.StatusNotFound, "not found")
	}
	if !hookBody(r, "application/json") {
		return hookReply(http.StatusBadRequest, "bad request")
	}
	var ev pmHookEvent
	if err := json.Unmarshal([]byte(r.Body), &ev); err != nil {
		return hookReply(http.StatusBadRequest, "bad request")
	}
	id := strings.Trim(string(ev.ID), `"`)
	he := hookEvent{Provider: "postmark", MessageID: ev.MessageID, SendCode: ev.Metadata["hm_send"]}
	switch ev.RecordType {
	case "Bounce":
		if ev.Type != "HardBounce" && ev.Type != "BadEmailAddress" {
			return hookReply(http.StatusOK, "ignored")
		}
		he.Kind, he.Recipient, he.ID = "bounce", ev.Email, "Bounce:"+id
	case "SpamComplaint":
		he.Kind, he.Recipient, he.ID = "complaint", ev.Email, "SpamComplaint:"+id
	case "Open":
		he.Kind, he.ID = "open", "Open:"+ev.MessageID+":"+ev.ReceivedAt
	case "Click":
		he.Kind, he.ID = "click", "Click:"+ev.MessageID+":"+ev.ReceivedAt
	default:
		return hookReply(http.StatusOK, "ignored")
	}
	if he.ID == "Bounce:" || he.ID == "SpamComplaint:" || len(he.ID) > 200 {
		return hookReply(http.StatusBadRequest, "bad request")
	}
	if he.Kind == "open" || he.Kind == "click" {
		he.Recipient = ev.Recipient
	}
	return settleEvent(he)
}
