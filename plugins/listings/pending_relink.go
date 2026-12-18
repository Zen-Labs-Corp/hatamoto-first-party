package main

import (
	"strconv"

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
		if linkPost(slug, r.ID, e, s) {
			logID("listings: post linked by the cron", strconv.FormatInt(r.ID, 10))
		}
	}
	return nil
}
