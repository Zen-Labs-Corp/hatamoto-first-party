package main

import (
	"encoding/json"
	"maps"
	"strconv"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// The publish_entries run is started by the cron "publish" every minute. It
// stages what the hook cron "pending" made ready: one create, or a batch of
// updates. The owner's standing rule publishes them. The run only reads
// (db.query); every state change lives in the hooks and routes.

const (
	runPublishEntries = "publish_entries"
	maxReadyBatch     = 20
)

// readySQL lists ready rows still inside the ready window. An update carries
// the source key id of the create its entry came from.
var readySQL = `SELECT coalesce(json_agg(r ORDER BY r.id), '[]') FROM (SELECT p.id, p.kind, coalesce(p.entity_id, '') AS entity_id,
 p.schema_slug, p.name, p.attrs, p.days, x.pending_id AS create_pending
 FROM lst_pending p LEFT JOIN lst_entry_expiry x ON x.entity_id = p.entity_id
 WHERE p.state = 'ready' AND p.ready_at > now() - make_interval(secs => ` + strconv.Itoa(readyWindow) + `) ORDER BY p.id LIMIT ` + strconv.Itoa(maxReadyBatch) + `) r`

// readyItem is one row of readySQL.
type readyItem struct {
	ID            int64          `json:"id"`
	Kind          string         `json:"kind"`
	EntityID      string         `json:"entity_id"`
	Schema        string         `json:"schema_slug"`
	Name          string         `json:"name"`
	Attrs         map[string]any `json:"attrs"`
	Days          int            `json:"days"`
	CreatePending *int64         `json:"create_pending"`
}

// liveEntity is the part of entities.get the update merge needs.
type liveEntity struct {
	ID         string         `json:"id"`
	SchemaSlug string         `json:"schema_slug"`
	Slug       string         `json:"slug"`
	Name       string         `json:"name"`
	Attributes map[string]any `json:"attributes"`
}

func publishTransform() (sdk.RunStepResult, error) {
	var items []readyItem
	if err := dbJSON(readySQL, &items); err != nil {
		// A failed run discards its changeset; finishing one that staged
		// nothing is refused by core as an empty changeset.
		return sdk.RunStepResult{}, guest.RunFail(callHost, "Nothing to publish: the queue could not be read.")
	}
	updates := false
	for _, it := range items {
		if it.Kind == "update" {
			updates = true
		}
	}
	staged, create := 0, false
	for _, it := range items {
		var ok bool
		switch {
		case it.Kind == "update":
			ok = stageUpdate(it)
		case it.Kind == "create" && !updates && !create:
			create = true
			ok = stageCreate(it)
		}
		if ok {
			staged++
		}
	}
	if staged == 0 {
		return sdk.RunStepResult{}, guest.RunFail(callHost, "Nothing to publish.")
	}
	return sdk.RunStepResult{}, guest.RunFinish(callHost, map[string]any{"staged": staged})
}

// stageCreate stages a published create under the source key pending:<id>,
// unless the slug is already taken (an earlier tick staged it). A refusal by
// core skips the item; the hook cron then holds it for the owner.
func stageCreate(it readyItem) bool {
	slug := entrySlug(it.Name, it.ID)
	if taken, err := guest.SlugTaken(callHost, it.Schema, slug, ""); err != nil || taken {
		return false
	}
	raw, err := json.Marshal(endFromToday(it.Attrs, it.Days))
	if err != nil {
		return false
	}
	_, err = guest.EntityUpsert(callHost, sdk.EntityUpsert{
		SourceKey: pendingKey(it.ID), Schema: it.Schema, Slug: slug, Name: it.Name, Attributes: raw, Status: "published",
	})
	return stageOK(it.ID, err)
}

// stageUpdate stages the rule-field update of an entry the plugin made: the
// create's source key maps it to its target, and the entry's name, slug and
// other attributes are sent again as they are.
func stageUpdate(it readyItem) bool {
	if it.CreatePending == nil {
		return false
	}
	var e liveEntity
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": it.EntityID}, &e); err != nil || e.ID == "" {
		return false
	}
	merged := maps.Clone(e.Attributes)
	if merged == nil {
		merged = map[string]any{}
	}
	same := true
	for k, v := range it.Attrs {
		if !sameValue(v, merged[k]) {
			same = false
		}
		merged[k] = v
	}
	if same {
		return false
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return false
	}
	_, err = guest.EntityUpsert(callHost, sdk.EntityUpsert{
		SourceKey: pendingKey(*it.CreatePending), Schema: e.SchemaSlug, Slug: e.Slug, Name: e.Name, Attributes: raw,
	})
	return stageOK(it.ID, err)
}

// stageOK logs a refused item by number and reports whether it was staged.
func stageOK(id int64, err error) bool {
	if err != nil {
		logID("listings publish skipped", strconv.FormatInt(id, 10))
		return false
	}
	return true
}
