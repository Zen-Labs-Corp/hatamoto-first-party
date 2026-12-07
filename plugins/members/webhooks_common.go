package main

import (
	"mime"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// maxHookBody caps a provider's webhook body.
const maxHookBody = 256 << 10

// hookEvent is one provider event reduced to what the plugin uses. Recipient is
// only ever hashed or matched: it is never stored or logged.
type hookEvent struct {
	Provider  string
	ID        string
	Kind      string // bounce, complaint, open or click
	Recipient string
	MessageID string
	SendCode  string
}

const (
	sqlHookSeen = `SELECT to_jsonb(EXISTS (SELECT 1 FROM webhook_events WHERE provider = $1 AND event_id = $2))`
	sqlHookKeep = `INSERT INTO webhook_events (provider, event_id, received_at) VALUES ($1, $2, $3::timestamptz) ON CONFLICT (provider, event_id) DO NOTHING`
	// A complaint or bounce replaces an unsubscribe: the first outlasts a new
	// consent, the second does not.
	sqlHookSuppress = `INSERT INTO suppressions (hash, reason, created_at) VALUES ($1, $2, $3::timestamptz) ` +
		`ON CONFLICT (hash) DO UPDATE SET reason = EXCLUDED.reason WHERE suppressions.reason = 'unsubscribe'`
	sqlHookDropQueue = `UPDATE sends SET state = 'cancelled', reason = $2 WHERE state = 'queued' AND member_id IN (SELECT id FROM members WHERE email = $1)`
	sqlHookOpen      = `UPDATE sends SET opened_at = coalesce(opened_at, $3::timestamptz) WHERE state = 'sent' ` +
		`AND (($1::text <> '' AND code = $1::text) OR ($2::text <> '' AND provider_message_id = $2::text))`
	sqlHookClick = `UPDATE sends SET clicked_at = coalesce(clicked_at, $3::timestamptz), opened_at = coalesce(opened_at, $3::timestamptz) WHERE state = 'sent' ` +
		`AND (($1::text <> '' AND code = $1::text) OR ($2::text <> '' AND provider_message_id = $2::text))`
)

// hookReply is the answer of a webhook route: a word, never provider data.
func hookReply(code int, word string) sdk.HTTPResponse {
	res := plain(code, word)
	res.Headers["Cache-Control"] = "no-store"
	return res
}

// hookBody checks the request shape: one of the content types, no base64 body,
// not empty, at most maxHookBody. false is a 400.
func hookBody(r sdk.HTTPRequest, types ...string) bool {
	if r.BodyB64 != "" || len(r.Body) == 0 || len(r.Body) > maxHookBody {
		return false
	}
	mt, _, err := mime.ParseMediaType(r.Headers["content-type"])
	if err != nil {
		return false
	}
	for _, t := range types {
		if mt == t {
			return true
		}
	}
	return false
}

// eventSeen reports whether an event of the provider was handled before.
func eventSeen(provider, id string) (bool, error) {
	var seen bool
	err := dbJSON(sqlHookSeen, &seen, provider, id)
	return seen, err
}

// recordEvent remembers a handled event. It runs after the event's effect,
// which is idempotent, so a crash in between repeats the effect as a no-op.
func recordEvent(provider, id string) error {
	return dbExec(sqlHookKeep, provider, id, timeArg(now()))
}

// applyEvent writes what an event says. A bounce or complaint suppresses the
// address (by keyed hash) and cancels what is queued for it; an open or click
// is counted once per send, whichever event comes first.
func applyEvent(e hookEvent) error {
	switch e.Kind {
	case "bounce", "complaint":
		key, err := nlKey()
		if err != nil {
			return err
		}
		addr := strings.ToLower(strings.TrimSpace(e.Recipient))
		if addr == "" {
			return nil
		}
		if err := dbExec(sqlHookSuppress, suppressHash(key, addr), e.Kind, timeArg(now())); err != nil {
			return err
		}
		return dbExec(sqlHookDropQueue, addr, e.Kind)
	case "open":
		return dbExec(sqlHookOpen, e.SendCode, e.MessageID, timeArg(now()))
	case "click":
		return dbExec(sqlHookClick, e.SendCode, e.MessageID, timeArg(now()))
	}
	return nil
}

// settleEvent handles the common end of a verified event: skip a replay, apply,
// record. Our own trouble is a 503, so the provider sends the event again.
func settleEvent(e hookEvent) sdk.HTTPResponse {
	seen, err := eventSeen(e.Provider, e.ID)
	if err != nil {
		logWarn("webhook: " + e.Provider + " seen " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if seen {
		return hookReply(http.StatusOK, "ok")
	}
	if err := applyEvent(e); err != nil {
		logWarn("webhook: " + e.Provider + " apply " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if err := recordEvent(e.Provider, e.ID); err != nil {
		logWarn("webhook: " + e.Provider + " record " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	return hookReply(http.StatusOK, "ok")
}
