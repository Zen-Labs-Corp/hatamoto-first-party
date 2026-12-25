package main

import (
	"encoding/json"
	"net/http"
	"slices"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	maxOverviewSessions = 2000
	indexUnreadable     = "The agenda index cannot be read yet."
)

func init() { guest.OnHTTP(serve) }

// serve routes the plugin's HTTP requests on method and pattern (HEAD counts
// as GET). Routes that ship later answer 404. It never returns a Go error and
// never puts host error text in a body.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	switch method + " " + r.Pattern {
	case "GET /admin/overview":
		return serveOverview(r.User), nil
	case "GET /admin/clashes":
		return serveClashes(r.User), nil
	case "GET /admin/proposals":
		return serveProposals(r), nil
	case "GET /admin/proposal/{id}":
		return serveProposal(r), nil
	case "GET /admin/proposals.csv":
		return serveProposalsCSV(r), nil
	case "POST /admin/score":
		return serveScore(r), nil
	case "POST /admin/comment":
		return serveComment(r), nil
	case "POST /admin/decision":
		return serveDecision(r), nil
	case "GET /admin/drafts":
		return serveDrafts(r), nil
	case "POST /admin/reveal":
		return serveReveal(r), nil
	case "GET /agenda.ics":
		return serveAgendaICS(r), nil
	case "GET /mine.ics":
		return serveMineICS(r.Query), nil
	case "GET /session/{file}":
		return serveSessionICS(r.PathValues["file"]), nil
	case "POST /cfp":
		return serveCFPNew(r), nil
	case "POST /cfp/edit":
		return serveCFPEdit(r), nil
	case "POST /cfp/withdraw":
		return serveCFPWithdraw(r), nil
	case "POST /cfp/answer":
		return serveCFPAnswer(r), nil
	}
	return plain(http.StatusNotFound, "not found"), nil
}

func plain(code int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		Body:    body,
	}
}

func jsonReply(v any) sdk.HTTPResponse {
	body, err := json.Marshal(v)
	if err != nil {
		return plain(http.StatusInternalServerError, "error")
	}
	return sdk.HTTPResponse{
		Status:  http.StatusOK,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8"},
		Body:    string(body),
	}
}

type dayInfo struct {
	Day   string `json:"day"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type roomInfo struct {
	Name   string `json:"name"`
	Listed bool   `json:"listed"`
}

type sessionView struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	URL      string   `json:"url"`
	Day      string   `json:"day"`
	Start    string   `json:"start"`
	End      string   `json:"end"`
	Room     string   `json:"room"`
	Track    string   `json:"track"`
	Kind     string   `json:"kind"`
	Speakers []string `json:"speakers"`
}

type overview struct {
	Role        string        `json:"role"`
	TimeZone    string        `json:"time_zone"`
	TZWarning   bool          `json:"tz_warning"`
	Days        []dayInfo     `json:"days"`
	Rooms       []roomInfo    `json:"rooms"`
	Sessions    []sessionView `json:"sessions"`
	Clashes     []clash       `json:"clashes"`
	Unscheduled int           `json:"unscheduled"`
	Capped      bool          `json:"capped"`
	Error       string        `json:"error,omitempty"`
}

// agendaData is the index as the admin routes read it.
type agendaData struct {
	rows   []sessionRow
	names  map[string]string
	capped bool
}

// loadAgenda reads the session rows (one query) and the speaker names (one
// query). Names are optional: without them clashes say "A speaker".
func loadAgenda() (agendaData, error) {
	var d agendaData
	err := dbJSON(`SELECT COALESCE(jsonb_agg(to_jsonb(t)), '[]'::jsonb) FROM (
 SELECT entry_id, title, url, day, start_min, end_min, room, track, kind, speaker_ids, locale
 FROM idx_sessions ORDER BY day, start_min, entry_id LIMIT 2001) t`, &d.rows)
	if err != nil {
		return agendaData{}, err
	}
	d.rows = oneLocale(d.rows)
	if len(d.rows) > maxOverviewSessions {
		d.rows, d.capped = d.rows[:maxOverviewSessions], true
	}
	if dbJSON(`SELECT COALESCE(jsonb_object_agg(entry_id, name), '{}'::jsonb) FROM idx_speakers`, &d.names) != nil {
		d.names = nil
	}
	return d, nil
}

// oneLocale keeps the rows of one locale, so a session that exists in several
// languages shows once: the locale with the most rows, the smaller name on a
// tie. Rows without a locale always stay.
func oneLocale(rows []sessionRow) []sessionRow {
	count := map[string]int{}
	for _, r := range rows {
		if r.Locale != "" {
			count[r.Locale]++
		}
	}
	if len(count) < 2 {
		return rows
	}
	best := ""
	for l, n := range count {
		if best == "" || n > count[best] || (n == count[best] && l < best) {
			best = l
		}
	}
	out := rows[:0:0]
	for _, r := range rows {
		if r.Locale == "" || r.Locale == best {
			out = append(out, r)
		}
	}
	return out
}

// serveOverview answers the sessions by day and room with the clash list. The
// first call on an empty index fills it from the entries.
func serveOverview(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return plain(http.StatusForbidden, "forbidden")
	}
	s := loadSettings()
	if empty, err := indexEmpty(); err == nil && empty {
		_ = reconcileOnce(s, clock().Add(reconcileBudget))
	}
	out := overview{Role: u.Role, TimeZone: s.TimeZone, Days: []dayInfo{}, Rooms: []roomInfo{}, Sessions: []sessionView{}, Clashes: []clash{}}
	d, err := loadAgenda()
	if err != nil {
		out.Error = indexUnreadable
		for _, r := range s.Rooms {
			out.Rooms = append(out.Rooms, roomInfo{Name: r, Listed: true})
		}
		return jsonReply(out)
	}
	out.Capped = d.capped
	out.Clashes = findClashes(d.rows, s, d.names)
	out.TZWarning = s.tzUnset() && len(d.rows) > 0
	for _, r := range s.Rooms {
		out.Rooms = append(out.Rooms, roomInfo{Name: r, Listed: true})
	}
	for _, r := range d.rows {
		v := sessionView{ID: r.EntryID, Title: r.Title, URL: r.URL, Track: r.Track, Kind: r.Kind, Speakers: []string{}}
		v.Room, _ = s.roomIndex(r.Room)
		if r.Day == nil || r.StartMin == nil || r.EndMin == nil {
			out.Unscheduled++
		} else {
			v.Day, v.Start, v.End = *r.Day, hhmm(*r.StartMin), hhmm(*r.EndMin)
			if i := slices.IndexFunc(out.Days, func(x dayInfo) bool { return x.Day == v.Day }); i >= 0 {
				out.Days[i].Count++
			} else {
				out.Days = append(out.Days, dayInfo{Day: v.Day, Label: dayLabel(v.Day), Count: 1})
			}
		}
		if v.Room != "" && !slices.ContainsFunc(out.Rooms, func(x roomInfo) bool { return x.Name == v.Room }) {
			out.Rooms = append(out.Rooms, roomInfo{Name: v.Room})
		}
		for _, id := range r.SpeakerIDs {
			if n := d.names[id]; n != "" {
				v.Speakers = append(v.Speakers, n)
			}
		}
		out.Sessions = append(out.Sessions, v)
	}
	return jsonReply(out)
}

// serveClashes answers the clash list alone.
func serveClashes(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return plain(http.StatusForbidden, "forbidden")
	}
	d, err := loadAgenda()
	if err != nil {
		return jsonReply(map[string]any{"clashes": []clash{}, "error": indexUnreadable})
	}
	return jsonReply(map[string]any{"clashes": findClashes(d.rows, loadSettings(), d.names)})
}
