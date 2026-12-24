package main

// sqlMyCourses lists the member's active enrolments in published courses,
// newest first, with the lessons they ticked. The active predicate is the one
// of sqlCourseEnrolled. Ticks are read without the course (see sqlCourseViewer).
const sqlMyCourses = `SELECT coalesce(jsonb_agg(jsonb_build_object('entity_id', c.entity_id, 'title', c.title, 'done', ` +
	`coalesce((SELECT jsonb_agg(p.lesson) FROM course_progress p WHERE p.member_id = e.member_id), '[]'::jsonb)) ` +
	`ORDER BY e.starts_at DESC, e.id DESC), '[]'::jsonb) FROM course_enrolments e JOIN course_map c ON c.id = e.course_id ` +
	`WHERE e.member_id = $1::bigint AND c.published AND e.revoked_at IS NULL AND e.starts_at <= $2::timestamptz ` +
	`AND (e.ends_at IS NULL OR e.ends_at > $2::timestamptz)`

// courseAccountList is the My courses block of the account page. It answers
// nil while courses are off, when the member has no active enrolment and on
// any error, so the page stays as it was. Progress counts only lessons that
// still exist and are published.
func courseAccountList(memberID int64) []map[string]any {
	cfg, err := loadSettings()
	if err != nil {
		logWarn("account: courses " + hostCode(err))
		return nil
	}
	if on, err := courseOn(cfg); err != nil || !on {
		return nil
	}
	var rows []struct {
		EntityID string   `json:"entity_id"`
		Title    string   `json:"title"`
		Done     []string `json:"done"`
	}
	if err := dbJSON(sqlMyCourses, &rows, memberID, timeArg(now())); err != nil {
		logWarn("account: courses " + hostCode(err))
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	lessons, err := courseLessons()
	if err != nil {
		logWarn("account: courses " + hostCode(err))
		return nil
	}
	var out []map[string]any
	for _, r := range rows {
		v := viewer{Enrolled: true, Done: map[string]bool{}}
		for _, id := range r.Done {
			v.Done[id] = true
		}
		o := buildOutline(lessons, r.EntityID, v, "")
		if len(o.Items) == 0 {
			continue
		}
		next := o.Items[0]
		finished := o.DoneCount == len(o.Items)
		title := next.Title
		if finished {
			title = "Review"
		} else {
			for _, it := range o.Items {
				if !it.Done {
					next, title = it, it.Title
					break
				}
			}
		}
		out = append(out, map[string]any{
			"title": oneLine(r.Title), "done": o.DoneCount, "total": len(o.Items), "finished": finished,
			"continue_url": next.URL, "continue_title": title,
		})
	}
	return out
}
