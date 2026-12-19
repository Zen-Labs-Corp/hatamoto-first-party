package main

import (
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// Every hook fails open: it logs the entity id and returns nil, so a host or
// database error never fails the save or the import that fired it. The next
// reconcile repairs the row.

func init() {
	guest.OnAction(sdk.EntityCreated, onEntity)
	guest.OnAction(sdk.EntityPublished, onEntity)
	guest.OnAction(sdk.EntityUpdated, onEntityUpdated)
	guest.OnAction(sdk.EntityDeleted, onEntityDeleted)
}

// onEntity keeps the row of one entry in step with the entry: a published
// entry of a configured type is upserted, anything else loses its row. An
// unpublish arrives as entity.updated with a status other than published.
func onEntity(ev sdk.EntityEvent) error { return handleEntity(ev, true) }

// onEntityUpdated is onEntity without post linking: an edit of an existing
// entry never makes it the entry of a post.
func onEntityUpdated(ev sdk.EntityEvent) error { return handleEntity(ev, false) }

func handleEntity(ev sdk.EntityEvent, mayLink bool) error {
	s := loadSettings()
	if ev.ID == "" {
		return nil
	}
	if !s.accepts(ev.SchemaSlug) {
		dropMapPage(ev.ID)
		markIfReferenced(ev.ID)
		return nil
	}
	if ev.Status != "published" {
		dropRow(ev.ID)
		return nil
	}
	var e entityDTO
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": ev.ID}, &e); err != nil {
		if isNotFound(err) {
			dropRow(ev.ID)
		} else {
			logID("listings: read failed", ev.ID)
		}
		return nil
	}
	if e.Status != "published" {
		dropRow(ev.ID)
		return nil
	}
	if e.ID == "" {
		e.ID = ev.ID
	}
	if e.SchemaSlug == "" {
		e.SchemaSlug = ev.SchemaSlug
	}
	if e.Version == 0 {
		e.Version = ev.Version
	}
	// A fresh entry has no row yet; on doubt it is not fresh, so nothing links.
	indexed, ierr := entryIndexed(ev.ID)
	fresh := ierr == nil && !indexed
	row := rowFor(e, s)
	withRefs(&row, e, s, newResolver(hookRefCalls, time.Time{}))
	if err := upsertRows([]entryRow{row}); err != nil {
		logID("listings: write failed", ev.ID)
		return nil
	}
	noteLinkHost(e)
	syncRating(ev.ID) // a re-indexed entry gets its rating back at once
	enqueueGeocode(e, s)
	noteSuggestionOutcome(e)
	if linked := notePostOutcome(ev, e, s, mayLink && fresh); !linked && fresh {
		linkSubmission(e, s)
	}
	return nil
}

// markIfReferenced asks for a reconcile pass when the entity that changed is
// referenced by an indexed row (a category or an area, which are not indexed
// themselves): the rows hold its name and its parent chain. It fails open.
func markIfReferenced(id string) {
	if !entryIDRe.MatchString(id) {
		return
	}
	var on bool
	if err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_entries WHERE refs @> ARRAY[$1::text] OR ancestors @> ARRAY[$1::text]))`, &on, id); err != nil {
		logID("listings: reference check failed", id)
		return
	}
	if on {
		onImport(sdk.ImportEvent{})
	}
}

// onEntityDeleted removes the row of a deleted entry of a configured type and,
// whatever its type, its reviews (their replies and reports follow by cascade).
func onEntityDeleted(ev sdk.EntityEvent) error {
	if ev.ID == "" {
		return nil
	}
	if err := dbExec(`DELETE FROM lst_reviews WHERE entity_id = $1`, ev.ID); err != nil {
		logID("listings: delete failed", ev.ID)
	}
	if err := dbExec(`DELETE FROM lst_out_clicks WHERE entity_id = $1`, ev.ID); err != nil {
		logID("listings: delete failed", ev.ID)
	}
	dropLatestCache()
	dropMapPage(ev.ID)
	dropExpiry(ev.ID)
	if loadSettings().accepts(ev.SchemaSlug) {
		dropRow(ev.ID)
	}
	return nil
}

// dropMapPage forgets that a page shows a map; the next view of a page that
// still holds the section records it again.
func dropMapPage(id string) {
	if err := dbExec(`DELETE FROM lst_map_pages WHERE entity_id = $1`, id); err != nil {
		logID("listings: delete failed", id)
	}
}

func dropRow(id string) {
	if err := deleteRow(id); err != nil {
		logID("listings: delete failed", id)
	}
	if err := dbExec(unqueueSQL, id); err != nil {
		logID("listings: delete failed", id)
	}
}

// logID writes a warning with the entity id only, never names, prices or
// attributes. A failing log call is ignored.
func logID(msg, id string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": msg + " " + id}, nil)
}
