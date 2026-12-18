package main

import (
	"maps"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// relinkBatch caps the posts one pending tick looks up; each costs one
// entities.get.
const relinkBatch = 5

// relinkSQL lists unlinked creates a run may have published, newest first. $1 limit.
const relinkSQL = `SELECT coalesce(jsonb_agg(` + pendingCols + `), '[]'::jsonb)
FROM (SELECT * FROM lst_pending WHERE ` + linkableCreate + ` AND coalesce(entity_id, '') = '' AND updated_at > now() - interval '3 days'
ORDER BY updated_at DESC, id DESC LIMIT $1::int) q`

// relinkPosts links each listed create whose slug is a published entry of its
// schema. A run publishes through a changeset, and the entity event is not
// delivered for it on every host, so the cron does not wait for the event. A
// row whose entry is not live yet is tried again on the next tick.
func relinkPosts(s settings) error {
	var rows []pendingRow
	if err := dbJSON(relinkSQL, &rows, relinkBatch); err != nil {
		return err
	}
	for _, r := range rows {
		slug := entrySlug(r.Name, r.ID)
		var e entityDTO
		err := callHost(sdk.FnEntitiesGet, map[string]any{"slug": slug, "schema_slug": r.Schema, "parent_id": nil}, &e)
		if err != nil || e.ID == "" || e.Status != "published" {
			continue
		}
		if e.SchemaSlug == "" {
			e.SchemaSlug = r.Schema
		}
		if !ownEntry(r, e) {
			continue
		}
		if linkPost(slug, r.ID, e, s) {
			refreshEndDate(e)
			logID("listings: post linked by the cron", strconv.FormatInt(r.ID, 10))
		}
	}
	return nil
}

// entryTakenSQL is true when the entry already has an expiry row or an
// approved claim, so it belongs to a post or a manager already. $1 entity id.
const entryTakenSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_entry_expiry WHERE entity_id = $1::text)
 OR EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1::text AND status = 'approved'))`

// relinkAttrsLive compares the post's attributes with the live ones, except
// valid_through: the run rewrites it from the day it stages the post, so the
// live date may only be the same or later.
func relinkAttrsLive(r pendingRow, e entityDTO) bool {
	want := maps.Clone(r.Attrs)
	delete(want, validThroughAttr)
	if !attrsLive(want, e.Attributes) {
		return false
	}
	posted, live := attrText(r.Attrs[validThroughAttr]), attrText(e.Attributes[validThroughAttr])
	return !validDate(posted) || !validDate(live) || live >= posted
}

// ownEntry is the provenance check of the cron, which has no event to say the
// entry is new: the entity was published after the post was created, it carries
// the post's name and attributes, and nobody holds it yet. The host does not
// return the changeset source key, so this stands in for it. It fails closed.
func ownEntry(r pendingRow, e entityDTO) bool {
	created, err1 := time.Parse(time.RFC3339Nano, r.CreatedAt)
	published, err2 := time.Parse(time.RFC3339Nano, e.PublishedAt)
	if err1 != nil || err2 != nil || published.Before(created) {
		return false
	}
	if !nameLive(r.Name, e.Name) || !relinkAttrsLive(r, e) {
		return false
	}
	var taken bool
	if err := dbJSON(entryTakenSQL, &taken, e.ID); err != nil || taken {
		return false
	}
	return true
}
