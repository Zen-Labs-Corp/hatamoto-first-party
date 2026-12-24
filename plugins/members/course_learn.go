package main

import "fmt"

// sqlCourseViewer says whether the member is actively enrolled in the course
// (same predicate as sqlCourseEnrolled) and which of its lessons they ticked.
const sqlCourseViewer = `SELECT jsonb_build_object('enrolled', EXISTS (SELECT 1 FROM course_enrolments e JOIN course_map c ON c.id = e.course_id ` +
	`WHERE e.member_id = $1::bigint AND c.entity_id = $2::text AND e.revoked_at IS NULL AND e.starts_at <= $3::timestamptz ` +
	`AND (e.ends_at IS NULL OR e.ends_at > $3::timestamptz)), 'done', coalesce((SELECT jsonb_agg(p.lesson ORDER BY p.lesson) ` +
	`FROM course_progress p JOIN course_map c ON c.id = p.course_id WHERE p.member_id = $1::bigint AND c.entity_id = $2::text), '[]'::jsonb))`

// courseViewer is the viewer of a course page. A signed-out visitor, or a
// member who is not active, is not enrolled and costs no query.
func courseViewer(sess *session, courseID string) (viewer, error) {
	if sess == nil || sess.Status != "active" {
		return viewer{}, nil
	}
	var res struct {
		Enrolled bool     `json:"enrolled"`
		Done     []string `json:"done"`
	}
	if err := dbJSON(sqlCourseViewer, &res, sess.MemberID, courseID, timeArg(now())); err != nil {
		return viewer{}, err
	}
	v := viewer{Enrolled: res.Enrolled, Done: map[string]bool{}}
	for _, id := range res.Done {
		v.Done[id] = true
	}
	return v, nil
}

// progressText is "6 of 14 lessons done".
func progressText(done, total int) string {
	return fmt.Sprintf("%d of %d lessons done", done, total)
}
