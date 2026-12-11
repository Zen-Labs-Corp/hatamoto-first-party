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
	guest.OnAction(sdk.ImportCompleted, func(sdk.ImportEvent) error {
		markStale("import")
		return nil
	})
}

// onProductChange returns before any host call for an entity that is not a
// product. It never fails: a lost stale mark is caught by the 60 minute age
// of a cache row.
func onProductChange(e sdk.EntityEvent) error {
	if e.SchemaSlug == schemaProduct {
		markStale("entity")
	}
	return nil
}

// markStale marks every cache stale and logs a failure without returning it.
func markStale(step string) {
	if err := markCollectionsStale(); err != nil {
		logStep("collections stale "+step, err)
	}
}

// refreshStale rebuilds the caches that are stale or too old with one walk of
// the catalogue, unless over() says the budget is gone.
func refreshStale(over func() bool) error {
	if over() {
		return nil
	}
	var slugs []string
	if err := dbJSON(sqlMembersStaleList, &slugs, stamp(now().Add(-membersMaxAge))); err != nil || len(slugs) == 0 {
		return err
	}
	all, err := readCollections(false)
	if err != nil {
		return err
	}
	var due []collection
	for _, c := range all {
		if containsID(slugs, c.Slug) {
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
	return refreshCollections(due, s.Currency, now())
}
