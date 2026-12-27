package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnAction(sdk.EntityUpdated, onEntryUpdated)
	guest.OnAction(sdk.EntityDeleted, onEntryDeleted)
}

// entryColumns are the columns a class or an instructor entry fills on rules
// and sessions: the entry id, the cached name and the "entry is gone" flag.
var entryColumns = map[string]struct{ id, name, missing string }{
	classSchema:      {"class_id", "class_name", "class_missing"},
	instructorSchema: {"instructor_id", "instructor_name", "instructor_missing"},
}

// refreshEntrySQL writes the cached name on the rules and on the future
// sessions of an entry and clears its missing flag. Past sessions keep the
// name they had. The names of the columns come from entryColumns, never from
// the event.
func refreshEntrySQL(c struct{ id, name, missing string }) string {
	return `WITH r AS (UPDATE cb_rules SET ` + c.name + ` = COALESCE(NULLIF($2, ''), ` + c.name + `), ` + c.missing + ` = false, updated_at = now() WHERE ` + c.id + ` = $1 RETURNING 1)
UPDATE cb_sessions SET ` + c.name + ` = COALESCE(NULLIF($2, ''), ` + c.name + `), ` + c.missing + ` = false, updated_at = now() WHERE ` + c.id + ` = $1 AND starts_at > now()`
}

// markMissingSQL flags the rules and the future sessions of a deleted entry.
// It only sets the flag: bookings and sessions stay, and the Timetable asks
// the owner what to do.
func markMissingSQL(c struct{ id, name, missing string }) string {
	return `WITH r AS (UPDATE cb_rules SET ` + c.missing + ` = true, updated_at = now() WHERE ` + c.id + ` = $1 RETURNING 1)
UPDATE cb_sessions SET ` + c.missing + ` = true, updated_at = now() WHERE ` + c.id + ` = $1 AND starts_at > now()`
}

// The hooks never return an error: a failing refresh must not fail the save
// that triggered it. Entity hooks fire for every content type, so other
// schemas return before any host call. A missed refresh is repaired by the
// next update of the entry.

// onEntryUpdated refreshes the cached name of a class or an instructor.
func onEntryUpdated(ev sdk.EntityEvent) error {
	c, ok := entryColumns[ev.SchemaSlug]
	if !ok || ev.ID == "" {
		return nil
	}
	if err := dbExec(refreshEntrySQL(c), ev.ID, capText(ev.Name, 200)); err != nil {
		logStep("entry refresh", err)
	}
	return nil
}

// onEntryDeleted flags the rules and future sessions that use a deleted class
// or instructor, and drops the register email of a deleted instructor.
func onEntryDeleted(ev sdk.EntityEvent) error {
	c, ok := entryColumns[ev.SchemaSlug]
	if !ok || ev.ID == "" {
		return nil
	}
	if err := dbExec(markMissingSQL(c), ev.ID); err != nil {
		logStep("entry missing", err)
	}
	if ev.SchemaSlug == instructorSchema {
		if err := dbExec(instructorEmailDeleteSQL, ev.ID); err != nil {
			logStep("instructor email", err)
		}
	}
	return nil
}
