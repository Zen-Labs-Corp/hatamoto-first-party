package main

import (
	"errors"

	"hatamoto.dev/sdk"
)

const (
	listLimit    = 50
	maxListPages = 20
	maxDocs      = 1000
	maxDepth     = 32
)

// entity is the part of a host entity the plugin reads.
type entity struct {
	ID           string         `json:"id"`
	SchemaSlug   string         `json:"schema_slug"`
	Slug         string         `json:"slug"`
	Name         string         `json:"name"`
	Status       string         `json:"status"`
	ParentID     string         `json:"parent_id"`
	Path         string         `json:"path"`
	URL          string         `json:"url"`
	UpdatedAt    string         `json:"updated_at"`
	BodyWithheld bool           `json:"body_withheld"`
	Attributes   map[string]any `json:"attributes"`
}

// attr returns a string attribute, or "" when it is missing or not a string.
func (e entity) attr(k string) string {
	s, _ := e.Attributes[k].(string)
	return s
}

// visible is the one rule for what a reader may get: a published doc of the
// configured content type, with its body, and a public path.
func visible(e entity, slug string) bool {
	return e.Status == "published" && e.SchemaSlug == slug && !e.BodyWithheld && e.Path != ""
}

// listPublished reads the published docs of slug, page by page, up to maxDocs.
func listPublished(slug string) ([]entity, error) {
	var docs []entity
	cursor := ""
	for range maxListPages {
		args := map[string]any{"schema_slug": slug, "status": "published", "limit": listLimit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []entity `json:"items"`
			NextCursor *string  `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return nil, err
		}
		for _, e := range res.Items {
			if visible(e, slug) && len(docs) < maxDocs {
				docs = append(docs, e)
			}
		}
		if res.NextCursor == nil || *res.NextCursor == "" || len(docs) >= maxDocs {
			break
		}
		cursor = *res.NextCursor
	}
	return docs, nil
}

// getByPath reads one entity by its public path. found is false, with no
// error, when there is none.
func getByPath(p string) (e entity, found bool, err error) {
	err = callHost(sdk.FnEntitiesGet, map[string]string{"path": p}, &e)
	var he *sdk.HostError
	if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
		return entity{}, false, nil
	}
	if err != nil {
		return entity{}, false, err
	}
	return e, true, nil
}

// sectionAndGroup names the section (the title of the root ancestor, "" for a
// root doc) and the group (guide, reference or other) of e. Ancestors come
// from byID; the walk makes no host call and stops at maxDepth steps.
func sectionAndGroup(e entity, byID map[string]entity) (section, group string) {
	root := e
	for range maxDepth {
		parent, ok := byID[root.ParentID]
		if root.ParentID == "" || !ok {
			break
		}
		root = parent
	}
	if root.ID != e.ID {
		section = root.attr("nav_title")
		if section == "" {
			section = root.Name
		}
	}
	switch {
	case root.Slug == "reference" || root.Slug == "api" || root.Slug == "cli":
		return section, "reference"
	case section != "":
		return section, "guide"
	}
	return section, "other"
}
