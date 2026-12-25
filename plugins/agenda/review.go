package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"

	"hatamoto.dev/sdk"
)

const (
	maxProposalRows     = 1000
	proposalsUnreadable = "The proposals cannot be read yet."
)

// proposalRow is one line of the reviewer list.
type proposalRow struct {
	ID         int64        `json:"id"`
	Title      string       `json:"title"`
	Format     string       `json:"format"`
	Level      string       `json:"level"`
	Track      string       `json:"track"`
	Status     string       `json:"status"`
	Mean       *float64     `json:"mean"`
	Reviews    int          `json:"reviews"`
	FewReviews bool         `json:"few_reviews"`
	Revealed   bool         `json:"revealed"`
	Speaker    *speakerView `json:"speaker,omitempty"` // nil while the speaker is hidden
}

// speakerView is what a reviewer may see of a speaker: the name in the list,
// everything in the detail, and only when anonymity is off or the owner revealed it.
type speakerView struct {
	Name  string   `json:"name"`
	Email string   `json:"email,omitempty"`
	Bio   string   `json:"bio,omitempty"`
	Links []string `json:"links,omitempty"`
}

type proposalList struct {
	Anonymous bool           `json:"anonymous"`
	Criteria  []string       `json:"criteria"`
	Counts    map[string]int `json:"counts"`
	Tracks    []string       `json:"tracks"`
	Formats   []string       `json:"formats"`
	Proposals []proposalRow  `json:"proposals"`
	Capped    bool           `json:"capped"`
	Error     string         `json:"error,omitempty"`
}

// aggSQL is the proposal list with its mean and reviewer count. Only scores of
// the current criteria ($1, a JSON array) count, so a renamed criterion does
// not skew the shortlist. It reads no speaker column.
const aggSQL = `WITH agg AS (
  SELECT p.id, p.title, p.format, p.level, p.track, p.status, p.speaker_id,
    avg(sc.score)::float8 AS mean, count(DISTINCT sc.reviewer)::int AS reviews
  FROM proposals p
  LEFT JOIN scores sc ON sc.proposal_id = p.id AND sc.criterion = ANY(ARRAY(SELECT jsonb_array_elements_text($1::jsonb)))
  WHERE p.status <> 'withdrawn'
  GROUP BY p.id)
`

// countsSQL counts the views of the tab bar.
const countsSQL = aggSQL + `SELECT jsonb_build_object(
  'all', count(*),
  'review', count(*) FILTER (WHERE status = 'submitted' AND reviews < 2),
  'shortlist', count(*) FILTER (WHERE status = 'submitted' AND reviews >= 2),
  'accepted', count(*) FILTER (WHERE status = 'accepted'),
  'waitlisted', count(*) FILTER (WHERE status = 'waitlisted')) FROM agg`

// listFilter takes $2 track, $3 format, $4 status, $5 view; an empty value is no filter.
const listFilter = ` WHERE ($2::text = '' OR a.track = $2::text) AND ($3::text = '' OR a.format = $3::text) AND ($4::text = '' OR a.status = $4::text)
  AND ($5::text = 'all'
    OR ($5::text = 'review' AND a.status = 'submitted' AND a.reviews < 2)
    OR ($5::text = 'shortlist' AND a.status = 'submitted' AND a.reviews >= 2)
    OR ($5::text = 'accepted' AND a.status = 'accepted')
    OR ($5::text = 'waitlisted' AND a.status = 'waitlisted'))`

const listOrder = ` ORDER BY CASE WHEN $5::text = 'shortlist' THEN a.mean END DESC NULLS LAST, a.id LIMIT 1001`

// listSQLAnon selects no speakers_map column: there is no join at all.
const listSQLAnon = aggSQL + `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.rn), '[]'::jsonb) FROM (
  SELECT a.id, a.title, a.format, a.level, a.track, a.status, a.mean, a.reviews,
    row_number() OVER (` + listOrder0 + `) AS rn
  FROM agg a` + listFilter + listOrder + `) t`

// listSQLNamed joins the speaker's name only.
const listSQLNamed = aggSQL + `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY t.rn), '[]'::jsonb) FROM (
  SELECT a.id, a.title, a.format, a.level, a.track, a.status, a.mean, a.reviews, COALESCE(s.name, '') AS name,
    row_number() OVER (` + listOrder0 + `) AS rn
  FROM agg a LEFT JOIN speakers_map s ON s.id = a.speaker_id` + listFilter + listOrder + `) t`

const listOrder0 = `ORDER BY CASE WHEN $5::text = 'shortlist' THEN a.mean END DESC NULLS LAST, a.id`

// revealedNamesSQL names the speakers of revealed proposals only: the reveal
// condition is part of the statement, not a check after reading.
const revealedNamesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', p.id, 'name', COALESCE(s.name, ''))), '[]'::jsonb)
FROM proposals p
JOIN decisions d ON d.proposal_id = p.id AND d.revealed_at IS NOT NULL
JOIN speakers_map s ON s.id = p.speaker_id
WHERE p.id IN (SELECT value::bigint FROM jsonb_array_elements_text($1::jsonb))`

type listRow struct {
	ID      int64    `json:"id"`
	Title   string   `json:"title"`
	Format  string   `json:"format"`
	Level   string   `json:"level"`
	Track   string   `json:"track"`
	Status  string   `json:"status"`
	Mean    *float64 `json:"mean"`
	Reviews int      `json:"reviews"`
	Name    string   `json:"name"`
}

var listViews = []string{"all", "review", "shortlist", "accepted", "waitlisted"}
var listStatuses = []string{"submitted", "accepted", "waitlisted", "declined", "confirmed", "cancelled"}

func criteriaJSON(s settings) string {
	b, _ := json.Marshal(s.Criteria)
	return string(b)
}

func queryValue(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// serveProposals answers the reviewer list with filters and counts.
func serveProposals(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return plain(http.StatusForbidden, "forbidden")
	}
	s := loadSettings()
	out := proposalList{Anonymous: s.Anonymous, Criteria: s.Criteria, Counts: map[string]int{},
		Tracks: []string{}, Formats: []string{}, Proposals: []proposalRow{}}
	for _, t := range s.Tracks {
		out.Tracks = append(out.Tracks, t.Name)
	}
	for _, f := range s.Formats {
		out.Formats = append(out.Formats, f.Name)
	}
	track, format := queryValue(r, "track"), queryValue(r, "format")
	if !slices.Contains(out.Tracks, track) {
		track = ""
	}
	if !slices.Contains(out.Formats, format) {
		format = ""
	}
	status, view := queryValue(r, "status"), queryValue(r, "view")
	if !slices.Contains(listStatuses, status) {
		status = ""
	}
	if !slices.Contains(listViews, view) {
		view = "all"
	}
	crit := criteriaJSON(s)
	var rows []listRow
	listSQL := listSQLNamed
	if s.Anonymous {
		listSQL = listSQLAnon
	}
	if dbJSON(countsSQL, &out.Counts, crit) != nil || dbJSON(listSQL, &rows, crit, track, format, status, view) != nil {
		out.Counts = map[string]int{}
		out.Error = proposalsUnreadable
		return jsonReply(out)
	}
	if len(rows) > maxProposalRows {
		rows, out.Capped = rows[:maxProposalRows], true
	}
	revealed := map[int64]string{}
	if s.Anonymous && len(rows) > 0 {
		ids := make([]int64, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		idDoc, _ := json.Marshal(ids)
		var names []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		if dbJSON(revealedNamesSQL, &names, string(idDoc)) != nil {
			out.Counts = map[string]int{}
			out.Error = proposalsUnreadable
			return jsonReply(out)
		}
		for _, n := range names {
			revealed[n.ID] = n.Name
		}
	}
	for _, row := range rows {
		p := proposalRow{ID: row.ID, Title: row.Title, Format: row.Format, Level: row.Level, Track: row.Track,
			Status: row.Status, Mean: row.Mean, Reviews: row.Reviews, FewReviews: row.Reviews < 2}
		if s.Anonymous {
			if name, ok := revealed[row.ID]; ok {
				p.Revealed, p.Speaker = true, &speakerView{Name: name}
			}
		} else {
			p.Speaker = &speakerView{Name: row.Name}
		}
		out.Proposals = append(out.Proposals, p)
	}
	return jsonReply(out)
}

type revealInfo struct {
	By string `json:"by"`
	At string `json:"at"`
}

type criterionMean struct {
	Criterion string   `json:"criterion"`
	Mean      *float64 `json:"mean"`
	N         int      `json:"n"`
}

type commentView struct {
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

// decisionInfo is what the owner and editors see of a decision. Outcome is ""
// while the proposal is undecided; MailSent says the speaker's mail went out.
type decisionInfo struct {
	Outcome  string  `json:"outcome"`
	MailSent bool    `json:"mail_sent"`
	Answer   string  `json:"answer"`
	AnswerBy *string `json:"answer_by"`
}

type proposalDetail struct {
	ID        int64           `json:"id"`
	Title     string          `json:"title"`
	Abstract  string          `json:"abstract"`
	Format    string          `json:"format"`
	Level     string          `json:"level"`
	Track     string          `json:"track"`
	Notes     string          `json:"notes"`
	Status    string          `json:"status"`
	Role      string          `json:"role"`
	Anonymous bool            `json:"anonymous"`
	Criteria  []string        `json:"criteria"`
	Mine      map[string]int  `json:"mine"`
	Revealed  *revealInfo     `json:"revealed"`
	Means     []criterionMean `json:"means"`
	Comments  []commentView   `json:"comments"`
	Decision  decisionInfo    `json:"decision"`
	Speaker   *speakerView    `json:"speaker,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// detailFields are the proposal columns and the reveal record ($1 proposal id).
const detailFields = `p.id, p.title, p.abstract, p.format, p.level, p.track, p.notes, p.status,
    CASE WHEN d.revealed_at IS NULL THEN NULL ELSE jsonb_build_object('by', d.revealed_by, 'at', d.revealed_at) END AS revealed,
    jsonb_build_object('outcome', COALESCE(d.outcome, ''), 'answer', COALESCE(d.answer, ''), 'answer_by', p.answer_by,
      'mail_sent', EXISTS (SELECT 1 FROM outbox o WHERE o.proposal_id = p.id AND o.mail = 'decision-' || d.outcome
        AND o.ref = to_char(d.decided_at AT TIME ZONE 'UTC', ` + refFmt + `) AND o.sent_at IS NOT NULL)) AS decision`

// detailSQLAnon reads no speaker column.
const detailSQLAnon = `SELECT (SELECT to_jsonb(r) FROM (SELECT ` + detailFields + `
  FROM proposals p LEFT JOIN decisions d ON d.proposal_id = p.id
  WHERE p.id = $1 AND p.status <> 'withdrawn') r)`

// detailSQLNamed is for anonymous review off: the speaker comes with the row.
const detailSQLNamed = `SELECT (SELECT to_jsonb(r) FROM (SELECT ` + detailFields + `,
    jsonb_build_object('name', COALESCE(s.name, ''), 'email', COALESCE(s.email, ''), 'bio', COALESCE(s.bio, ''),
      'links', COALESCE(s.links, '[]'::jsonb)) AS speaker
  FROM proposals p LEFT JOIN decisions d ON d.proposal_id = p.id LEFT JOIN speakers_map s ON s.id = p.speaker_id
  WHERE p.id = $1 AND p.status <> 'withdrawn') r)`

// speakerRevealedSQL returns the speaker of one proposal only when it was revealed.
const speakerRevealedSQL = `SELECT (SELECT jsonb_build_object('name', COALESCE(s.name, ''), 'email', COALESCE(s.email, ''),
    'bio', COALESCE(s.bio, ''), 'links', COALESCE(s.links, '[]'::jsonb))
  FROM proposals p
  JOIN decisions d ON d.proposal_id = p.id AND d.revealed_at IS NOT NULL
  JOIN speakers_map s ON s.id = p.speaker_id
  WHERE p.id = $1)`

const meansSQL = `SELECT COALESCE(jsonb_object_agg(criterion, jsonb_build_object('mean', m, 'n', n)), '{}'::jsonb) FROM (
  SELECT criterion, avg(score)::float8 AS m, count(*)::int AS n FROM scores
  WHERE proposal_id = $1 AND criterion = ANY(ARRAY(SELECT jsonb_array_elements_text($2::jsonb))) GROUP BY criterion) t`

const mineSQL = `SELECT COALESCE(jsonb_object_agg(criterion, score), '{}'::jsonb) FROM scores
WHERE proposal_id = $1 AND reviewer = $2 AND criterion = ANY(ARRAY(SELECT jsonb_array_elements_text($3::jsonb)))`

const commentsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('author', author, 'body', body, 'created_at', created_at) ORDER BY created_at, id), '[]'::jsonb)
FROM comments WHERE proposal_id = $1`

// serveProposal answers one proposal with the caller's own scores.
func serveProposal(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return plain(http.StatusForbidden, "forbidden")
	}
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	if err != nil || id < 1 || id > maxProposalID {
		return failJSON(http.StatusNotFound, "not found")
	}
	s := loadSettings()
	out := proposalDetail{ID: id, Role: r.User.Role, Anonymous: s.Anonymous, Criteria: s.Criteria,
		Mine: map[string]int{}, Means: []criterionMean{}, Comments: []commentView{}}
	unreadable := func() sdk.HTTPResponse {
		out.Error = proposalsUnreadable
		return jsonReply(out)
	}
	var row *struct {
		Title    string       `json:"title"`
		Abstract string       `json:"abstract"`
		Format   string       `json:"format"`
		Level    string       `json:"level"`
		Track    string       `json:"track"`
		Notes    string       `json:"notes"`
		Status   string       `json:"status"`
		Revealed *revealInfo  `json:"revealed"`
		Decision decisionInfo `json:"decision"`
		Speaker  *speakerView `json:"speaker"`
	}
	sql := detailSQLNamed
	if s.Anonymous {
		sql = detailSQLAnon
	}
	if dbJSON(sql, &row, id) != nil {
		return unreadable()
	}
	if row == nil {
		return failJSON(http.StatusNotFound, "not found")
	}
	out.Title, out.Abstract, out.Format, out.Level, out.Track, out.Notes, out.Status =
		row.Title, row.Abstract, row.Format, row.Level, row.Track, row.Notes, row.Status
	out.Revealed = row.Revealed
	out.Decision = row.Decision
	crit := criteriaJSON(s)
	var means map[string]struct {
		Mean *float64 `json:"mean"`
		N    int      `json:"n"`
	}
	if dbJSON(meansSQL, &means, id, crit) != nil || dbJSON(mineSQL, &out.Mine, id, r.User.ID, crit) != nil ||
		dbJSON(commentsSQL, &out.Comments, id) != nil {
		return unreadable()
	}
	for _, c := range s.Criteria {
		m := means[c]
		out.Means = append(out.Means, criterionMean{Criterion: c, Mean: m.Mean, N: m.N})
	}
	if !s.Anonymous {
		out.Speaker = row.Speaker
	} else if row.Revealed != nil {
		if dbJSON(speakerRevealedSQL, &out.Speaker, id) != nil {
			return unreadable()
		}
	}
	return jsonReply(out)
}

// maxProposalID keeps ids inside what a JSON number holds exactly.
const maxProposalID = 1 << 53

func failJSON(code int, msg string) sdk.HTTPResponse {
	res := jsonReply(map[string]string{"error": msg})
	res.Status = code
	res.Headers["Cache-Control"] = "no-store"
	return res
}
