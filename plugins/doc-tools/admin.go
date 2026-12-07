package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

const (
	adminDays  = 30
	adminPages = 100
)

// sqlAdmin returns one jsonb document: the totals since $1 and the pages with
// the most No votes first (at most 100), each with its latest comment.
const sqlAdmin = `WITH f AS (
  SELECT page_path, vote, comment, created_at FROM feedback WHERE created_at >= $1
), p AS (
  SELECT page_path,
         count(*) FILTER (WHERE vote = 'yes') AS n_yes,
         count(*) FILTER (WHERE vote = 'no') AS n_no,
         (SELECT g.comment FROM f g WHERE g.page_path = f.page_path AND g.comment IS NOT NULL ORDER BY g.created_at DESC LIMIT 1) AS latest
  FROM f GROUP BY page_path
)
SELECT jsonb_build_object(
  'votes', (SELECT count(*) FROM f),
  'yes', (SELECT count(*) FROM f WHERE vote = 'yes'),
  'comments', (SELECT count(*) FROM f WHERE comment IS NOT NULL),
  'pages_under_60', (SELECT count(*) FROM p WHERE n_yes * 100 < 60 * (n_yes + n_no)),
  'pages', COALESCE((SELECT jsonb_agg(jsonb_build_object('path', page_path, 'yes', n_yes, 'no', n_no, 'latest_comment', latest) ORDER BY n_no DESC, n_yes ASC, page_path)
                     FROM (SELECT * FROM p ORDER BY n_no DESC, n_yes ASC, page_path LIMIT 100) t), '[]'::jsonb))`

type adminPage struct {
	Path          string  `json:"path"`
	Title         string  `json:"title"`
	Yes           int     `json:"yes"`
	No            int     `json:"no"`
	LatestComment *string `json:"latest_comment"`
}

type adminReply struct {
	Since         string      `json:"since"`
	Votes         int         `json:"votes"`
	YesPercent    int         `json:"yes_percent"`
	Comments      int         `json:"comments"`
	PagesUnder60  int         `json:"pages_under_60"`
	RetentionDays int         `json:"retention_days"`
	Pages         []adminPage `json:"pages"`
}

// handleAdmin answers the Feedback page of the admin: the last 30 days of
// votes, worst pages first. Titles come from the entities; a page that is
// gone keeps its path.
func handleAdmin() sdk.HTTPResponse {
	since := now().UTC().Add(-adminDays * 24 * time.Hour).Format(time.RFC3339)
	var raw struct {
		Votes        int         `json:"votes"`
		Yes          int         `json:"yes"`
		Comments     int         `json:"comments"`
		PagesUnder60 int         `json:"pages_under_60"`
		Pages        []adminPage `json:"pages"`
	}
	if err := dbJSON(sqlAdmin, &raw, since); err != nil {
		logf("warn", "feedback summary failed: %v", err)
		return reply(http.StatusServiceUnavailable, map[string]string{"error": "Feedback storage is not ready."})
	}
	out := adminReply{
		Since: since, Votes: raw.Votes, Comments: raw.Comments, PagesUnder60: raw.PagesUnder60,
		RetentionDays: loadConfig().retention, Pages: raw.Pages,
	}
	if raw.Votes > 0 {
		out.YesPercent = (raw.Yes*100 + raw.Votes/2) / raw.Votes
	}
	if out.Pages == nil {
		out.Pages = []adminPage{}
	}
	for i := range out.Pages {
		p := &out.Pages[i]
		p.Title = p.Path
		if e, found, err := getByPath(p.Path); err == nil && found && e.Name != "" {
			p.Title = e.Name
		}
	}
	return reply(http.StatusOK, out)
}
