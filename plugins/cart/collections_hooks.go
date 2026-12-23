package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// A product change marks the collection caches stale. The hook only runs one
// UPDATE: the walk that rebuilds the caches belongs to the next view or to
// the maintain cron.

func init() {
	guest.OnAction(sdk.EntityPublished, onProductChange)
	guest.OnAction(sdk.EntityUpdated, onProductChange)
	guest.OnAction(sdk.EntityDeleted, onProductChange)
	guest.OnAction(sdk.ImportCompleted, onImportCompleted)
}

// onImportCompleted marks the caches stale. A changeset publish (the product
// import of this plugin ends in one) also applies the staged variants and
// stock of the products it made. It never fails.
func onImportCompleted(ev sdk.ImportEvent) error {
	markStale("import")
	if ev.Source == "changeset" {
		sweepFor("import sweep")
	}
	return nil
}

// onProductChange returns before any host call for an entity that is not a
// product. A published product also gets the staged variants and stock of an
// import that waits for its slug (one indexed read when none does). It never fails: a lost stale mark is caught by the 60 minute age
// of a cache row.
func onProductChange(e sdk.EntityEvent) error {
	if e.SchemaSlug == schemaProduct {
		markStale("entity")
		if e.Status == "published" && e.Slug != "" && validProductID(e.ID) {
			if err := applyBySlug(e.Slug, e.ID); err != nil {
				logStep("import apply", err)
			}
		}
	}
	return nil
}

// markStale marks every cache stale and logs a failure without returning it.
func markStale(step string) {
	if err := markCollectionsStale(); err != nil {
		logStep("collections stale "+step, err)
	}
}

// refreshStale builds the caches that are missing, stale or too old with one
// walk of the catalogue, the built-in "all" and the drafts included. It does
// not start once over() says the budget is gone, and a walk that runs into it
// writes nothing.
func refreshStale(over func() bool) error {
	if over() {
		return nil
	}
	var fresh []string
	if err := dbJSON(sqlMembersFreshList, &fresh, stamp(now().Add(-membersMaxAge))); err != nil {
		return err
	}
	all, err := readCollections(false)
	if err != nil {
		return err
	}
	var due []collection
	for _, c := range all {
		if !containsID(fresh, c.Slug) {
			due = append(due, c)
		}
	}
	if len(due) == 0 || over() {
		return nil
	}
	s, err := readSettings()
	if err != nil {
		return err
	}
	return refreshCollections(due, s.Currency, now(), over)
}
