package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"

	"hatamoto.dev/sdk"
)

const (
	sqlCourseUpsert = `INSERT INTO course_map (entity_id, key, slug, title, published, lessons, previews, updated_at) ` +
		`VALUES ($1::text, $2::text, $3::text, $4::text, true, $5::int, $6::int, $7::timestamptz) ` +
		`ON CONFLICT (entity_id) DO UPDATE SET title = excluded.title, published = true, ` +
		`lessons = excluded.lessons, previews = excluded.previews, updated_at = excluded.updated_at`
	sqlCourseUnpublishOthers = `UPDATE course_map SET published = false, updated_at = $2::timestamptz ` +
		`WHERE published AND NOT (entity_id = ANY(SELECT jsonb_array_elements_text($1::jsonb)))`

	courseListLimit   = 200
	courseListPages   = 5
	lessonListLimit   = 50 // lesson bodies count toward the 2 MiB result cap
	lessonListPages   = 40
	courseTitleMax    = 300
	courseSlugMax     = 200
	courseKeyMaxChars = 33
)

// courseKeyRe is the CHECK of course_map.key: "course-"+key then passes
// tierSlugRe within its 40 characters.
var courseKeyRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9]|-[a-z0-9]){0,32}$`)

type listedEntity struct {
	ID         string         `json:"id"`
	Slug       string         `json:"slug"`
	Name       string         `json:"name"`
	ParentID   string         `json:"parent_id"`
	Attributes map[string]any `json:"attributes"`
	Path       string         `json:"path"`
	// PublishedAt is RFC 3339, so it sorts as text.
	PublishedAt string `json:"published_at"`
	// SortOrder is not in core's plugin DTO yet and then stays 0.
	SortOrder int `json:"sort_order"`
}

// courseEntityEvent keeps course_map in step with course and lesson entries.
// It returns at once, with no host call, for any other schema, and never
// fails the event.
func courseEntityEvent(ev sdk.EntityEvent) {
	if ev.SchemaSlug != courseSchema && ev.SchemaSlug != lessonSchema {
		return
	}
	cfg, err := loadSettings()
	if err != nil {
		logWarn("courses: settings " + hostCode(err))
		return
	}
	if cfg.coursesMode() == "off" {
		return
	}
	if err := courseSync(); err != nil {
		logWarn("courses: sync " + hostCode(err))
	}
}

// courseSync mirrors the published course entries into course_map with their
// lesson and preview counts, marks the missing ones unpublished (rows are
// never deleted: enrolments point at them) and sets the courses_on flag.
func courseSync() error {
	courses, truncated, err := listPublished(courseSchema, courseListLimit, courseListPages)
	if err != nil {
		return err
	}
	if truncated {
		return errors.New("too many courses")
	}
	lessons, truncated, err := listPublished(lessonSchema, lessonListLimit, lessonListPages)
	if err != nil {
		return err
	}
	if truncated {
		logWarn("courses: lesson list cut, counts may be low")
	}
	type count struct{ lessons, previews int }
	counts := map[string]count{}
	for _, l := range lessons {
		c := counts[l.ParentID]
		c.lessons++
		if p, _ := l.Attributes["preview"].(bool); p {
			c.previews++
		}
		counts[l.ParentID] = c
	}
	stamp := timeArg(now())
	ids := make([]string, 0, len(courses))
	for _, c := range courses {
		n := counts[c.ID]
		slug := truncRunes(oneLine(c.Slug), courseSlugMax)
		title := truncRunes(oneLine(c.Name), courseTitleMax)
		key := courseKey(c.Slug, c.ID)
		err := dbExec(sqlCourseUpsert, c.ID, key, slug, title, n.lessons, n.previews, stamp)
		if alt := courseFallbackKey(c.ID); err != nil && alt != key {
			// Another course may hold the slug key: take the id key.
			err = dbExec(sqlCourseUpsert, c.ID, alt, slug, title, n.lessons, n.previews, stamp)
		}
		if err != nil {
			return err
		}
		ids = append(ids, c.ID)
	}
	raw, _ := json.Marshal(ids)
	if err := dbExec(sqlCourseUnpublishOthers, string(raw), stamp); err != nil {
		return err
	}
	return setCoursesFlag(len(ids) > 0)
}

// listPublished reads the published entries of a schema, page by page. A page
// that is short but carries a cursor is not the last one. truncated reports
// that maxPages ran out.
func listPublished(schema string, limit, maxPages int) (items []listedEntity, truncated bool, err error) {
	cursor := ""
	for range maxPages {
		args := map[string]any{"schema_slug": schema, "status": "published", "limit": limit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []listedEntity `json:"items"`
			NextCursor *string        `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return nil, false, err
		}
		items = append(items, res.Items...)
		if res.NextCursor == nil || *res.NextCursor == "" {
			return items, false, nil
		}
		cursor = *res.NextCursor
	}
	return items, true, nil
}

// courseKey is the slug when it fits course_map.key, else the id key.
func courseKey(slug, entityID string) string {
	if len(slug) <= courseKeyMaxChars && courseKeyRe.MatchString(slug) {
		return slug
	}
	return courseFallbackKey(entityID)
}

func courseFallbackKey(entityID string) string {
	sum := sha256.Sum256([]byte(entityID))
	return "c" + hex.EncodeToString(sum[:])[:8]
}
