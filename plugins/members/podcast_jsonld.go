package main

import (
	"encoding/json"

	"hatamoto.dev/sdk"
)

const sqlPodcastItemLevel = `SELECT coalesce(jsonb_agg(access_level), '[]'::jsonb) FROM podcast_items WHERE entity_id = $1::text`

// enrichJSONLD runs every jsonld.enrich step of the plugin in turn (the SDK
// accepts one handler per export).
func enrichJSONLD(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
	d, _ = courseJSONLD(d)
	return podcastJSONLD(d)
}

// podcastJSONLD drops associatedMedia (the audio URL) from the document of an
// entry of the show's type unless the entry is public. It fails closed: any
// lookup error drops it too. It never returns an error (the page would become
// uncacheable) and never changes the input document.
func podcastJSONLD(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
	if _, ok := d.Doc["associatedMedia"]; !ok {
		return d, nil
	}
	show, err := loadShow()
	if err == nil && show.ContentType != "" && d.Entity.SchemaSlug != show.ContentType {
		return d, nil
	}
	if err == nil && entryPublic(d.Entity.ID) {
		return d, nil
	}
	doc := make(map[string]any, len(d.Doc))
	for k, v := range d.Doc {
		if k != "associatedMedia" {
			doc[k] = v
		}
	}
	d.Doc = doc
	return d, nil
}

// entryPublic reports whether the entry's feed item is public. A stored item
// decides; with none, the entry's access attribute is read as buildItem does.
// Any error is false.
func entryPublic(id string) bool {
	var levels []string
	if err := dbJSON(sqlPodcastItemLevel, &levels, id); err != nil {
		return false
	}
	if len(levels) > 0 {
		return levels[0] == "public"
	}
	var e podcastEntry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		return false
	}
	raw, _ := json.Marshal(e.Attributes["access"])
	level, tiers := accessOf(raw)
	return level == "public" && len(tiers) == 0
}
