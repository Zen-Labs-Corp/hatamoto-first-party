package main

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// courseTierPrefix marks the per-course tier "course-<key>": it grants the
	// members enrolled in that course, on any entry.
	courseTierPrefix = "course-"
	// coursesSource is the builder source the courses switch declares: the
	// catalogue phase fills it, until then it answers no items.
	coursesSource = "courses"

	sqlCourseEnrolled = `SELECT to_jsonb(EXISTS (SELECT 1 FROM course_enrolments e JOIN course_map c ON c.id = e.course_id ` +
		`WHERE e.member_id = $1::bigint AND ($2::text = '' OR c.entity_id = $2::text) AND e.revoked_at IS NULL ` +
		`AND e.starts_at <= $3::timestamptz AND (e.ends_at IS NULL OR e.ends_at > $3::timestamptz)))`
	sqlCourseKeyEnrolled = `SELECT to_jsonb(EXISTS (SELECT 1 FROM course_enrolments e JOIN course_map c ON c.id = e.course_id ` +
		`WHERE e.member_id = $1::bigint AND c.key = ANY(SELECT jsonb_array_elements_text($2::jsonb)) ` +
		`AND NOT EXISTS (SELECT 1 FROM tiers t WHERE t.slug = 'course-' || c.key) AND e.revoked_at IS NULL ` +
		`AND e.starts_at <= $3::timestamptz AND (e.ends_at IS NULL OR e.ends_at > $3::timestamptz)))`
	sqlCourseOptions = `SELECT coalesce(jsonb_agg(jsonb_build_object('key', key, 'title', title) ORDER BY title, id), '[]'::jsonb) ` +
		`FROM course_map WHERE published`
)

// courseCase reports whether the requirement is the enrolled branch of a lesson.
func courseCase(c sdk.AccessCheckValue) bool {
	return c.Required.Level == sdk.AccessTiers && c.Entity.SchemaSlug == lessonSchema && slices.Contains(c.Required.Tiers, enrolledTier)
}

// courseKeys are the keys of the "course-<key>" slugs in tiers, nil when
// there are none. It makes no host call.
func courseKeys(tiers []string) []string {
	var keys []string
	for _, t := range tiers {
		if k, ok := strings.CutPrefix(t, courseTierPrefix); ok && courseKeyRe.MatchString(k) && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// courseAccess decides the course part of a tiers or paid requirement: the
// enrolled case of a lesson and the per-course tiers of any entry. It makes no
// call at all when the requirement names neither. Read only; any error is
// the caller's "denied".
func courseAccess(c sdk.AccessCheckValue, cfg settings, memberID int64, at time.Time) (bool, error) {
	lesson := courseCase(c)
	var keys []string
	if c.Required.Level == sdk.AccessTiers {
		keys = courseKeys(c.Required.Tiers)
	}
	if !lesson && len(keys) == 0 {
		return false, nil
	}
	on, err := courseOn(cfg)
	if err != nil || !on {
		return false, err
	}
	if lesson {
		if ok, err := courseGrant(memberID, c.Entity.ID, at); err != nil || ok {
			return ok, err
		}
	}
	if len(keys) > 0 {
		return courseKeyGrant(memberID, keys, at)
	}
	return false, nil
}

// lessonParent is the parent course of a lesson, "" for a root lesson.
func lessonParent(id string) (string, error) {
	var e struct {
		ParentID string `json:"parent_id"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]string{"id": id}, &e); err != nil {
		return "", err
	}
	return e.ParentID, nil
}

// courseGrant is one entities.get and one query: is the member actively
// enrolled in the lesson's course (in any course for a root lesson).
func courseGrant(memberID int64, lessonID string, at time.Time) (bool, error) {
	parent, err := lessonParent(lessonID)
	if err != nil {
		return false, err
	}
	var ok bool
	err = dbJSON(sqlCourseEnrolled, &ok, memberID, parent, timeArg(at))
	return ok, err
}

// courseKeyGrant is one query: is the member actively enrolled in a course of keys.
func courseKeyGrant(memberID int64, keys []string, at time.Time) (bool, error) {
	raw, _ := json.Marshal(keys)
	var ok bool
	err := dbJSON(sqlCourseKeyEnrolled, &ok, memberID, string(raw), timeArg(at))
	return ok, err
}

// courseOptionItems are the "Who can read this" choices of courses: the
// enrolled item, then one per published course. Nil while courses are off or
// on any error (logged), so the members items stay as they are.
func courseOptionItems() []sdk.BuilderDataItem {
	cfg, err := loadSettings()
	if err != nil {
		logWarn("access: options settings " + hostCode(err))
		return nil
	}
	on, err := courseOn(cfg)
	if err != nil {
		logWarn("access: options courses " + hostCode(err))
		return nil
	}
	if !on {
		return nil
	}
	var rows []struct {
		Key   string `json:"key"`
		Title string `json:"title"`
	}
	if err := dbJSON(sqlCourseOptions, &rows); err != nil {
		logWarn("access: options courses " + hostCode(err))
		return nil
	}
	items := []sdk.BuilderDataItem{
		{Title: "Students of this lesson's course (lessons only)", Attrs: map[string]string{"level": sdk.AccessTiers, "tier": enrolledTier}},
	}
	for _, r := range rows {
		if r.Title == "" || !courseKeyRe.MatchString(r.Key) {
			continue
		}
		items = append(items, sdk.BuilderDataItem{Title: "Students of " + r.Title, Attrs: map[string]string{"level": sdk.AccessTiers, "tier": courseTierPrefix + r.Key}})
	}
	return items
}
