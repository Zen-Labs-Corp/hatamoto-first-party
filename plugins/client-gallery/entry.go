package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"

	"hatamoto.dev/sdk"
)

// entryName is the only name the entry ever has; titles stay out of core.
const entryName = "Private gallery"

// codeAlphabet is the alphabet of gallery codes (36 characters).
const codeAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// urlPatternMsg is the owner message when the Gallery URL pattern is not /g/{slug}.
const urlPatternMsg = "Set the gallery address first: Settings > Content types > Gallery > URL pattern /g/{slug}. Nothing was created."

// entryAttrs is exactly the attributes the entry ever holds (entity_fields no_index, seo).
var entryAttrs = json.RawMessage(`{"no_index":true,"seo":{"include_in_llms_txt":false}}`)

// entryResult is the part of the entity that entities.create returns.
type entryResult struct {
	ID     string `json:"id"`
	Slug   string `json:"slug"`
	Path   string `json:"path"`
	Status string `json:"status"`
	URL    string `json:"url"`
}

var (
	// errURLPattern means the entry path is not /g/<code>.
	errURLPattern = errors.New("url pattern")
	// errSlugTaken means core gave the entry another slug (numeric suffix).
	errSlugTaken = errors.New("slug taken")
)

// newCode returns 10 characters of codeAlphabet from crypto/rand. Bytes of
// 252 or more are dropped so no character is likelier than another.
func newCode() (string, error) {
	code := make([]byte, 0, 10)
	buf := make([]byte, 16)
	for len(code) < 10 {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if b < 252 && len(code) < 10 {
				code = append(code, codeAlphabet[int(b)%len(codeAlphabet)])
			}
		}
	}
	return string(code), nil
}

// createEntry makes the draft entry, checks its slug and path, links it
// through link, then publishes it. Linking before publishing means a later
// failure leaves an entry the gallery row knows, so gallery delete can find it.
// On errURLPattern or errSlugTaken the draft is already deleted. A non-empty
// id with an error means the entry still exists and is linked: the caller
// removes it. url is the published address of the entry. Only the fixed name, the code and the fixed attributes reach core.
func createEntry(code string, link func(id string) error) (id, url string, err error) {
	var res entryResult
	err = callHost(sdk.FnEntitiesCreate, map[string]any{
		"name": entryName, "slug": code, "status": "draft", "attributes": entryAttrs,
	}, &res)
	if err != nil {
		return "", "", err
	}
	if res.Slug != code {
		_ = deleteEntry(res.ID)
		return "", "", errSlugTaken
	}
	if res.Path != "/g/"+code {
		_ = deleteEntry(res.ID)
		return "", "", errURLPattern
	}
	if err := link(res.ID); err != nil {
		_ = deleteEntry(res.ID)
		return "", "", err
	}
	var published entryResult
	if err := callHost(sdk.FnEntitiesUpdate, map[string]any{"id": res.ID, "status": "published"}, &published); err != nil {
		return res.ID, "", err
	}
	return res.ID, published.URL, nil
}

// deleteEntry deletes the entry; not_found counts as deleted.
func deleteEntry(id string) error {
	err := callHost(sdk.FnEntitiesDelete, map[string]any{"id": id}, nil)
	if err != nil && hostCode(err) == string(sdk.ErrNotFound) {
		return nil
	}
	return err
}

// storeEntryURL keeps the entry address for find mails when it is absolute;
// a relative path (no site address set) is stored as none. A failure is
// ignored: the gallery then gets no find mail.
func storeEntryURL(id int64, url string) {
	var v any
	if isAbsoluteURL(url) {
		v = url
	}
	_ = dbExec(sqlGalleryEntryURL, id, v)
}

// isAbsoluteURL reports whether u is an http(s) address.
func isAbsoluteURL(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

// sqlGalleryEntryRef reads the entry link of a gallery. $1 id. One row: JSON or null.
const sqlGalleryEntryRef = `SELECT (SELECT jsonb_build_object('entry_id', g.entry_id, 'entry_url', g.entry_url)
FROM cg_galleries g WHERE g.id = $1::bigint)`

// refreshEntryURL re-derives the stored entry address the way create does,
// for a gallery made before the site address was set. It returns the
// absolute address now stored, or "" when core still gives a relative one.
func refreshEntryURL(id int64, entryID string) string {
	var published entryResult
	if err := callHost(sdk.FnEntitiesUpdate, map[string]any{"id": entryID, "status": "published"}, &published); err != nil || !isAbsoluteURL(published.URL) {
		return ""
	}
	storeEntryURL(id, published.URL)
	return published.URL
}

// refreshStaleEntryURL refreshes the entry address of gallery id when it is
// linked but not absolute. Best effort: a failure leaves the address as it is.
func refreshStaleEntryURL(id int64) {
	var ref struct {
		EntryID  *string `json:"entry_id"`
		EntryURL *string `json:"entry_url"`
	}
	if dbJSON(sqlGalleryEntryRef, &ref, id) != nil || ref.EntryID == nil || (ref.EntryURL != nil && isAbsoluteURL(*ref.EntryURL)) {
		return
	}
	refreshEntryURL(id, *ref.EntryID)
}
