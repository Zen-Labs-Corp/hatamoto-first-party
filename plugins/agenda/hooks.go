package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	reconcileBudget = 8 * time.Second // the cron call may run 10 s
	reconcilePages  = 10              // per type: 2,000 sessions and 2,000 speakers
)

func init() {
	guest.OnAction(sdk.EntityUpdated, onEntity)
	guest.OnAction(sdk.EntityPublished, onEntity)
	guest.OnAction(sdk.EntityDeleted, onEntityDeleted)
	guest.OnAction(sdk.ImportCompleted, onImport)
	guest.OnCron("index", func(sdk.CronEvent) error {
		_ = reconcileOnce(loadSettings(), clock().Add(reconcileBudget))
		return nil
	})
}

// onImport reindexes after a published change set, which fires no
// entity.published per entry and whose event carries no ids, so it runs the
// bounded reconcile of the hourly job. A change set that only deletes
// reconciles too. Other import sources arrive in many batches and are left to
// the hourly job. It never returns an error.
func onImport(ev sdk.ImportEvent) error {
	if ev.Source != "changeset" {
		return nil
	}
	_ = reconcileOnce(loadSettings(), clock().Add(reconcileBudget))
	return nil
}

func tableOf(kind string) string {
	if kind == "speaker" {
		return tableSpeakers
	}
	return tableSessions
}

// The hooks never return an error: a failing index must not fail the save
// that triggered them. The hourly index cron repairs what they missed.

// onEntity indexes an updated or published entry, or drops it from the index
// when it is no longer published. Entity hooks fire for every content type, so
// other types return before any other host call.
func onEntity(ev sdk.EntityEvent) error {
	s := loadSettings()
	kind, ok := s.accepts(ev.SchemaSlug)
	if !ok || ev.ID == "" {
		return nil
	}
	var e entityDTO
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": ev.ID}, &e); err != nil {
		if isNotFound(err) {
			_ = deleteIndexed(tableOf(kind), ev.ID)
		}
		return nil
	}
	if kind == "session" {
		// a draft session links too: the owner has not published it yet
		_ = linkSession(e.ID, attrString(e.Attributes, "source_uid"))
	}
	if e.Status != "published" {
		_ = deleteIndexed(tableOf(kind), ev.ID)
		return nil
	}
	if kind == "speaker" {
		r := speakerFrom(e)
		if upsertSpeakers([]speakerRow{r}) == nil {
			_ = linkSpeaker(r)
		}
		return nil
	}
	_ = upsertSessions([]sessionRow{sessionFrom(e)})
	return nil
}

// onEntityDeleted drops a deleted entry; the entry may no longer be readable.
func onEntityDeleted(ev sdk.EntityEvent) error {
	if kind, ok := loadSettings().accepts(ev.SchemaSlug); ok && ev.ID != "" {
		_ = deleteIndexed(tableOf(kind), ev.ID)
		if kind == "session" {
			_ = dbExec(`UPDATE proposals SET session_entry_id = NULL WHERE session_entry_id = $1`, ev.ID)
		}
	}
	return nil
}

// reconcileOnce lists the published entries of both types and writes them to
// the index. When a type was listed to its end, it removes the rows of
// entries that are gone. A listing that is cut short (page cap, time, an
// error) deletes nothing. Running it again repeats the same writes.
func reconcileOnce(s settings, until time.Time) error {
	if s.unread {
		// the default type slugs may be the wrong types: list and delete nothing
		return errors.New("settings not read")
	}
	started := clock()
	var firstErr error
	for _, kind := range []string{"session", "speaker"} {
		slug := s.SessionType
		if kind == "speaker" {
			slug = s.SpeakerType
		}
		seen, complete, err := listAndIndex(kind, slug, until)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if !complete {
			continue
		}
		indexed, err := indexedIDs(tableOf(kind))
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for id, updated := range indexed {
			// a row written after this run began was not in the listing
			if !seen[id] && !writtenSince(updated, started) {
				if err := deleteIndexed(tableOf(kind), id); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	return firstErr
}

// listAndIndex writes the published entries of one type to the index, page by
// page. It returns the ids it saw and whether it read the whole listing.
func listAndIndex(kind, slug string, until time.Time) (seen map[string]bool, complete bool, err error) {
	seen = map[string]bool{}
	cursor := ""
	for pages := 0; ; pages++ {
		if pages >= reconcilePages || !clock().Before(until) {
			return seen, false, nil
		}
		args := map[string]any{"schema_slug": slug, "status": "published", "limit": listPageSize}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var out struct {
			Items      []entityDTO `json:"items"`
			NextCursor string      `json:"next_cursor"`
		}
		if lerr := callHost(sdk.FnEntitiesList, args, &out); lerr != nil {
			if isNotFound(lerr) {
				return seen, true, nil // the type does not exist: it has no entries
			}
			return seen, false, lerr
		}
		var sessions []sessionRow
		var speakers []speakerRow
		for _, e := range out.Items {
			if e.SchemaSlug != slug || e.Status != "published" || e.ID == "" {
				continue
			}
			seen[e.ID] = true
			if kind == "speaker" {
				speakers = append(speakers, speakerFrom(e))
			} else {
				sessions = append(sessions, sessionFrom(e))
			}
		}
		if kind == "speaker" {
			err = upsertSpeakers(speakers)
			for _, r := range speakers {
				_ = linkSpeaker(r)
			}
		} else {
			err = upsertSessions(sessions)
			for _, r := range sessions {
				_ = linkSession(r.EntryID, r.SourceUID)
			}
		}
		if err != nil {
			return seen, false, err
		}
		if out.NextCursor == "" {
			return seen, true, nil
		}
		cursor = out.NextCursor
	}
}

// writtenSince reports whether an updated_at from the index is at or after t.
// An unreadable value counts as old.
func writtenSince(updated string, t time.Time) bool {
	u, err := time.Parse(time.RFC3339Nano, updated)
	return err == nil && !u.Before(t)
}
