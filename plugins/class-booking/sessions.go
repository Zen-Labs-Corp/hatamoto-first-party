package main

import (
	"encoding/json"
	"time"
)

// A rule is a weekly class. The generator turns each rule into one session
// per matching day over a rolling horizon. Local times are worked out here, in
// Go, so the daylight-saving behaviour is a unit test and not a SQL detail.

// rule is the part of a cb_rules row the generator needs.
type rule struct {
	ID         int64  `json:"id"`
	Weekday    int    `json:"weekday"` // ISO: Monday 1 .. Sunday 7
	Start      string `json:"start_local"`
	Minutes    int    `json:"duration_minutes"`
	ValidFrom  string `json:"valid_from"`  // YYYY-MM-DD
	ValidUntil string `json:"valid_until"` // YYYY-MM-DD or empty
}

// occurrence is one session a rule yields: the local day it is keyed on and
// its start and end as instants.
type occurrence struct {
	RuleID   int64
	On       string
	StartsAt time.Time
	EndsAt   time.Time
}

const dayLayout = "2006-01-02"

// isoWeekday maps Go's Sunday-first weekday to ISO (Monday 1 .. Sunday 7).
func isoWeekday(d time.Weekday) int {
	if d == time.Sunday {
		return 7
	}
	return int(d)
}

// expandRule lists the occurrences of r on the local calendar days
// [from, to) of loc, inside the rule's valid_from and valid_until. A class at
// 07:00 local stays at 07:00 local across a clock change.
func expandRule(r rule, from, to time.Time, loc *time.Location) []occurrence {
	var hh, mm int
	if t, err := time.Parse("15:04", r.Start); err == nil {
		hh, mm = t.Hour(), t.Minute()
	} else {
		return nil
	}
	var out []occurrence
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	for ; day.Before(end); day = day.AddDate(0, 0, 1) {
		if isoWeekday(day.Weekday()) != r.Weekday {
			continue
		}
		on := day.Format(dayLayout)
		if on < r.ValidFrom || (r.ValidUntil != "" && on > r.ValidUntil) {
			continue
		}
		start := time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, loc)
		out = append(out, occurrence{RuleID: r.ID, On: on, StartsAt: start, EndsAt: start.Add(time.Duration(r.Minutes) * time.Minute)})
	}
	return out
}

const activeRulesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', r.id, 'weekday', r.weekday, 'start_local', r.start_local,
  'duration_minutes', r.duration_minutes, 'valid_from', r.valid_from::text, 'valid_until', COALESCE(r.valid_until::text, '')) ORDER BY r.id), '[]'::jsonb)
FROM (SELECT * FROM cb_rules WHERE active AND ($1::bigint = 0 OR id = $1::bigint) ORDER BY id LIMIT 500) r`

// insertOccurrencesSQL inserts the occurrences that do not exist yet. A
// session is keyed on (rule, local day), so a moved session is never
// regenerated in its old slot. Past starts are never generated.
const insertOccurrencesSQL = `WITH o AS (SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(rule_id bigint, occurs_on date, starts_at timestamptz, ends_at timestamptz)),
 ins AS (INSERT INTO cb_sessions (rule_id, occurs_on, kind, class_id, class_name, instructor_id, instructor_name, room_id, starts_at, ends_at, capacity, class_missing, instructor_missing)
   SELECT o.rule_id, o.occurs_on, r.kind, r.class_id, r.class_name, r.instructor_id, r.instructor_name, r.room_id, o.starts_at, o.ends_at,
     COALESCE(r.capacity, rm.capacity), r.class_missing, r.instructor_missing
   FROM o JOIN cb_rules r ON r.id = o.rule_id AND r.active JOIN cb_rooms rm ON rm.id = r.room_id
   WHERE o.starts_at > now()
   ON CONFLICT ON CONSTRAINT cb_sessions_occurrence_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('inserted', (SELECT count(*) FROM ins))`

// occurrenceBatch is how many occurrences one insert carries.
const occurrenceBatch = 200

// generateSessions tops up the sessions of one rule (ruleID > 0) or of every
// active rule (0) over [today, today + horizon) in the plugin zone. It is
// idempotent. over reports that the time budget is spent (nil: no budget); the
// next run resumes. It returns the number of sessions inserted.
func generateSessions(ruleID int64, over func() bool) (int, error) {
	s, err := loadSettings()
	if err != nil {
		return 0, err
	}
	var rules []rule
	if err := dbJSON(activeRulesSQL, &rules, ruleID); err != nil {
		return 0, err
	}
	today := now().In(s.Loc)
	to := today.AddDate(0, 0, s.horizonDays())
	var occ []map[string]any
	for _, r := range rules {
		for _, o := range expandRule(r, today, to, s.Loc) {
			occ = append(occ, map[string]any{
				"rule_id": o.RuleID, "occurs_on": o.On,
				"starts_at": o.StartsAt.UTC().Format(time.RFC3339), "ends_at": o.EndsAt.UTC().Format(time.RFC3339),
			})
		}
	}
	total := 0
	for len(occ) > 0 {
		if over != nil && over() {
			break
		}
		n := min(occurrenceBatch, len(occ))
		batch, err := json.Marshal(occ[:n])
		if err != nil {
			return total, err
		}
		occ = occ[n:]
		var res struct {
			Inserted int `json:"inserted"`
		}
		if err := dbJSON(insertOccurrencesSQL, &res, string(batch)); err != nil {
			return total, err
		}
		total += res.Inserted
	}
	return total, nil
}
