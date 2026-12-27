package main

import (
	"errors"

	"hatamoto.dev/sdk"
)

// spaceSchema is the content schema of the rooms an hourly room links to.
const spaceSchema = "space"

// spaceEntry is a space entry of the site: the name, address and facts a room
// page shows. Its fields come from the host only.
type spaceEntry struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	SchemaSlug string `json:"schema_slug"`
	Attributes struct {
		Capacity  int      `json:"capacity"`
		SizeM2    float64  `json:"size_m2"`
		Equipment []string `json:"equipment"`
		Location  string   `json:"location"`
	} `json:"attributes"`
}

// listSpaces reads every space entry in one list call (paged like listEntries),
// keyed by entry id.
func listSpaces() (map[string]spaceEntry, error) {
	out := map[string]spaceEntry{}
	cursor := ""
	for range maxListPages {
		args := map[string]any{"schema_slug": spaceSchema, "limit": listLimit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []spaceEntry `json:"items"`
			NextCursor *string      `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return nil, err
		}
		for _, e := range res.Items {
			out[e.ID] = e
		}
		if res.NextCursor == nil || *res.NextCursor == "" {
			break
		}
		cursor = *res.NextCursor
	}
	return out, nil
}

// getSpace reads one space entry by id; nil for an unknown id or another schema.
func getSpace(id string) (*spaceEntry, error) {
	return getSpaceBy(map[string]any{"id": id})
}

// spaceBySlug reads a top-level space entry by slug; nil when there is none.
func spaceBySlug(slug string) (*spaceEntry, error) {
	return getSpaceBy(map[string]any{"slug": slug, "parent_id": nil, "schema_slug": spaceSchema})
}

func getSpaceBy(args map[string]any) (*spaceEntry, error) {
	var e spaceEntry
	if err := callHost(sdk.FnEntitiesGet, args, &e); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && (he.Code == sdk.ErrNotFound || he.Code == sdk.ErrInvalidArgument) {
			return nil, nil
		}
		return nil, err
	}
	if e.SchemaSlug != spaceSchema {
		return nil, nil
	}
	return &e, nil
}
