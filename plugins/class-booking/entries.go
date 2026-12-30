package main

import (
	"errors"

	"hatamoto.dev/sdk"
)

// The classes and the instructors are content entries the kit owns. The
// plugin reads them with entities.read and never writes them.

const (
	classSchema      = "class"
	instructorSchema = "instructor"

	listLimit    = 200
	maxListPages = 5
)

// entry is the part of an entry the plugin shows: id, name and status.
type entry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// listEntries reads the entries of one schema, page by page, at most
// maxListPages pages of listLimit. A page that is short but carries a cursor
// is not the last one.
func listEntries(schema string) ([]entry, error) {
	all := []entry{}
	cursor := ""
	for range maxListPages {
		args := map[string]any{"schema_slug": schema, "limit": listLimit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []entry `json:"items"`
			NextCursor *string `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			// A site without the content type (a kit with no classes) has no
			// entries: that is an empty list, not a failure.
			var he *sdk.HostError
			if errors.As(err, &he) && he.Code == sdk.ErrNotFound && cursor == "" {
				return all, nil
			}
			return nil, err
		}
		all = append(all, res.Items...)
		if res.NextCursor == nil || *res.NextCursor == "" {
			return all, nil
		}
		cursor = *res.NextCursor
	}
	return all, nil
}

// resolveEntry looks one entry up by id and checks its schema. found is false
// for an unknown id or an entry of another schema; err is a host failure.
func resolveEntry(schema, id string) (e entry, found bool, err error) {
	var got struct {
		entry
		SchemaSlug string `json:"schema_slug"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &got); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && (he.Code == sdk.ErrNotFound || he.Code == sdk.ErrInvalidArgument) {
			return entry{}, false, nil
		}
		return entry{}, false, err
	}
	if got.SchemaSlug != schema {
		return entry{}, false, nil
	}
	return got.entry, true, nil
}
