package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"hatamoto.dev/sdk"
)

// Owner-only routes for the link key (CONTRACT sections 7 and 24). Only the
// reply of POST /admin/key/rotate carries the full key; nothing else, log
// lines included, ever holds more than the prefix.

const (
	msgKeyNone       = "No key yet: make a key first."
	msgKeyUnreadable = "The key cannot be read any more. Make a new key and paste it into Bookings again."
	msgNotPaired     = "Not paired yet: no link from Bookings has opened a form."
	msgKeyNote       = "A new key keeps the old one working for 24 hours."
)

// serveKeyGet is GET /admin/key: the state and the prefix. It never writes.
func serveKeyGet(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	st, err := loadLinkKeys(now())
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "state": st.State, "prefix": st.Prefix})
}

// serveKeyRotate is POST /admin/key/rotate: the first key or the next one.
func serveKeyRotate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	if r.Body != "" {
		var none struct{}
		if decodeBody(r, &none, maxBodyBytes) != "" {
			return failReply(http.StatusBadRequest, "bad request")
		}
	}
	key, err := rotateLinkKey(now())
	if errors.Is(err, errRotatedMeanwhile) {
		return failReply(http.StatusConflict, "try again")
	}
	if err != nil {
		logLine("key rotate failed code=" + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "key": key, "prefix": keyPrefix(key), "note": msgKeyNote})
}

// serveKeyTest is POST /admin/key/test: builds a link with the current key,
// reads it back, and says whether a real link from Bookings opened a form.
func serveKeyTest(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	st, err := loadLinkKeys(now())
	if err != nil {
		return unavailable()
	}
	reply := func(paired bool, msg string) sdk.HTTPResponse {
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "paired": paired, "message": msg})
	}
	switch st.State {
	case "none":
		return reply(false, msgKeyNone)
	case "unreadable":
		return reply(false, msgKeyUnreadable)
	}
	at := now().UTC()
	plain, _ := json.Marshal(map[string]any{
		"f": "test", "b": "TEST", "at": at.Format("2006-01-02T15:04:05Z"),
		"n": "Test", "e": "test@example.com", "x": at.Unix() + 60,
	})
	d, err := sealLink(st.Current, plain, nil)
	if err != nil {
		return unavailable()
	}
	if _, slot, res := readLink("1", d, []string{st.Current}, at); res != linkOK || slot != 0 {
		return unavailable()
	}
	slug, _, err := linkOpened()
	if err != nil {
		return unavailable()
	}
	if slug == "" {
		return reply(false, msgNotPaired)
	}
	var form struct {
		Title *string `json:"title"`
	}
	title := slug
	if err := dbJSON(`SELECT jsonb_build_object('title', (SELECT title FROM pti_forms WHERE slug = $1))`, &form, slug); err == nil && form.Title != nil && *form.Title != "" {
		title = *form.Title
	}
	return reply(true, "Working: a test link from Bookings opened "+title+".")
}
