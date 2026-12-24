package main

import (
	"fmt"
	"slices"

	"hatamoto.dev/sdk"
)

const (
	// courseGateAction is the checkout and signup action of a course gate
	// answer, and the marker members_gate.html looks for.
	courseGateAction = "/p/members/enrol"

	sqlCourseByEntity = `SELECT coalesce((SELECT jsonb_build_object('key', key, 'title', title, 'lessons', lessons, 'previews', previews) ` +
		`FROM course_map WHERE entity_id = $1::text AND published), 'null'::jsonb)`
)

// courseGate answers the gate of a lesson locked to its course with one plan,
// the course. The plan is marked free because it has no price yet: the core
// drops a whole answer that holds a paid plan without one. ok is false for any other entry and on any doubt (courses off,
// unknown course, a host or database error): accessGate then goes on as
// before. It only reads.
func courseGate(v sdk.AccessGateValue, cfg settings) (sdk.AccessGateValue, bool) {
	if v.Entity.SchemaSlug != lessonSchema || v.Required.Level != sdk.AccessTiers || !slices.Contains(v.Required.Tiers, enrolledTier) {
		return v, false
	}
	on, err := courseOn(cfg)
	if err != nil || !on {
		return v, false
	}
	parent, err := lessonParent(v.Entity.ID)
	if err != nil || parent == "" {
		if err != nil {
			logWarn("gate: lesson " + hostCode(err))
		}
		return v, false
	}
	var row *struct {
		Key      string `json:"key"`
		Title    string `json:"title"`
		Lessons  int    `json:"lessons"`
		Previews int    `json:"previews"`
	}
	if err := dbJSON(sqlCourseByEntity, &row, parent); err != nil {
		logWarn("gate: course " + hostCode(err))
		return v, false
	}
	name := ""
	if row != nil {
		name = gateClean(row.Title, sdk.MaxGatePlanNameBytes)
	}
	if row == nil || name == "" || !tierSlugRe.MatchString(courseTierPrefix+row.Key) {
		return v, false
	}
	s, err := sessionStatus(v.Cookies[sessionCookie])
	if err != nil {
		logWarn("gate: viewer " + hostCode(err))
		return v, false
	}
	return sdk.AccessGateValue{
		Plans:          []sdk.GatePlan{{ID: courseTierPrefix + row.Key, Name: name, Free: true, Features: courseFeatures(row.Lessons, row.Previews)}},
		SignedIn:       s != nil && s.Status == "active",
		CheckoutAction: courseGateAction,
		SignupAction:   courseGateAction,
	}, true
}

// courseFeatures says how many lessons a course has and how many are free previews.
func courseFeatures(lessons, previews int) []string {
	out := []string{plural(lessons, "lesson", "lessons")}
	if previews > 0 {
		out = append(out, plural(previews, "free preview", "free previews"))
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
