package main

import (
	"encoding/json"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// sqlActivity reads the owner's activity view of a gallery in one statement. $1 gallery id. It answers null for an
// unknown id. events are the latest 200 of visits (one per day, with the visitors of that day), sends, downloads and
// mails, newest first; a mail event says only whether it went to the client or a visitor, the log holds no address.
// visitors are the latest 500.
const sqlActivity = `SELECT (SELECT jsonb_build_object(
  'closed_at', to_char(g.closed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
  'events', COALESCE((SELECT jsonb_agg(e.ev ORDER BY e.at DESC) FROM (
    SELECT * FROM (
      (SELECT (x.day::timestamp AT TIME ZONE 'UTC') AS at, jsonb_build_object('at', to_char(x.day, 'YYYY-MM-DD'), 'kind', 'visits', 'n', x.n, 'who', x.who) AS ev
        FROM (SELECT v.day, count(*)::int AS n, jsonb_agg(COALESCE(vi.email, 'link visitor') ORDER BY vi.id) AS who
          FROM cg_visits v JOIN cg_visitors vi ON vi.id = v.visitor_id WHERE v.gallery_id = g.id GROUP BY v.day ORDER BY v.day DESC LIMIT 200) x)
      UNION ALL
      (SELECT s.sent_at, jsonb_build_object('at', to_char(s.sent_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), 'kind', 'send',
          'who', COALESCE(vi.email, 'link visitor'), 'n', s.pick_count)
        FROM cg_sends s JOIN cg_visitors vi ON vi.id = s.visitor_id WHERE s.gallery_id = g.id ORDER BY s.sent_at DESC LIMIT 200)
      UNION ALL
      (SELECT d.at, jsonb_build_object('at', to_char(d.at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), 'kind', 'download',
          'who', COALESCE(vi.email, 'link visitor'), 'bundle', d.bundle, 'size', d.size,
          'what', CASE WHEN d.bundle THEN d.what ELSE COALESCE((SELECT f.filename FROM cg_files f WHERE f.gallery_id = d.gallery_id AND f.media_id = d.media_id LIMIT 1), 'file') END,
          'set', d.set_key)
        FROM cg_downloads d LEFT JOIN cg_visitors vi ON vi.id = d.visitor_id WHERE d.gallery_id = g.id ORDER BY d.at DESC LIMIT 200)
      UNION ALL
      (SELECT m.sent_at, jsonb_build_object('at', to_char(m.sent_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), 'kind', 'mail',
          'what', m.kind, 'who', CASE WHEN m.visitor_id IS NULL THEN 'client' ELSE 'visitor' END)
        FROM cg_mail_log m WHERE m.gallery_id = g.id AND m.kind IN ('invite', 'reminder', 'closed') ORDER BY m.sent_at DESC LIMIT 200)
    ) u(at, ev) ORDER BY at DESC LIMIT 200) e(at, ev)), '[]'::jsonb),
  'visitors', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', w.id, 'label', COALESCE(w.email, 'Link visitor ' || w.id),
      'first_seen', to_char(w.first_seen AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
      'last_seen', to_char(w.last_seen AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
      'unsubscribed', w.unsubscribed_at IS NOT NULL) ORDER BY w.last_seen DESC, w.id DESC)
    FROM (SELECT * FROM cg_visitors WHERE gallery_id = g.id ORDER BY last_seen DESC, id DESC LIMIT 500) w), '[]'::jsonb))
FROM cg_galleries g WHERE g.id = $1::bigint)`

// activityRow is the row sqlActivity answers.
type activityRow struct {
	ClosedAt *string           `json:"closed_at"`
	Events   []json.RawMessage `json:"events"`
	Visitors []json.RawMessage `json:"visitors"`
}

// deleteAfter is the day the visitor data of a gallery closed at closedAt (RFC 3339) goes: retention months later (clamped to the month end).
func deleteAfter(closedAt string, months int) *string {
	t, err := time.Parse(time.RFC3339, closedAt)
	if err != nil {
		return nil
	}
	d := closesOn(t.UTC(), months).Format(dayLayout)
	return &d
}

// serveActivity answers GET /admin/galleries/{id}/activity: who visited, sent and downloaded, and which mails
// went out, with the retention date once the gallery is closed.
func serveActivity(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var a *activityRow
	if err := dbJSON(sqlActivity, &a, id); err != nil {
		return unavailable()
	}
	if a == nil {
		return notFound()
	}
	months := loadSettings().RetentionMonths
	var after *string
	if a.ClosedAt != nil {
		after = deleteAfter(*a.ClosedAt, months)
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "events": a.Events, "visitors": a.Visitors,
		"retention_months": months, "closed_at": a.ClosedAt, "delete_after": after,
	})
}
