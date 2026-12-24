package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// The data behind the Submissions and Imports tabs of the admin page. Owners
// and editors read the submissions (the submitter's email is shown to them and
// goes nowhere else); only the owner deletes one or sees a source's address.

var submissionStatuses = []string{"pending", "approved", "published", "rejected"}

// submissionItem is one row of the Submissions tab.
type submissionItem struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Start       string `json:"start_at"`
	End         string `json:"end_at"`
	Venue       string `json:"venue"`
	Description string `json:"description"`
	Email       string `json:"email"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
}

type submissionList struct {
	Role    string           `json:"role"`
	Enabled bool             `json:"enabled"` // the public form is on
	Counts  map[string]int   `json:"counts"`
	Items   []submissionItem `json:"items"`
	Total   int              `json:"total"` // the submissions that match status and search
	Page    int              `json:"page"`
	PerPage int              `json:"per_page"`
}

const (
	submissionsPerPage = 50
	maxListPage        = 10000
)

func unavailable() sdk.HTTPResponse { return plain(http.StatusServiceUnavailable, "unavailable") }

// serveSubmissions answers GET /admin/submissions?status=pending|approved|rejected|published|all
// with q (search) and page (50 a page).
func serveSubmissions(u *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	if u == nil {
		return plain(http.StatusForbidden, "forbidden")
	}
	status := "pending"
	if v := queryValue(query["status"]); v != "" {
		status = v
	}
	if status != "all" && !slices.Contains(submissionStatuses, status) {
		return plain(http.StatusBadRequest, "bad status")
	}
	q := queryValue(query["q"])
	page, ok := pageParam(query)
	if !ok || len(q) > maxQueryBytes {
		return jsonReply(http.StatusBadRequest, map[string]string{"error": "bad request"})
	}
	rows, total, err := listSubmissionsPage(status, q, submissionsPerPage, (page-1)*submissionsPerPage)
	if err != nil {
		return unavailable()
	}
	counts, err := submissionCounts()
	if err != nil {
		return unavailable()
	}
	all := 0
	for _, n := range counts {
		all += n
	}
	for _, s := range submissionStatuses {
		counts[s] += 0
	}
	counts["all"] = all
	out := submissionList{
		Role: u.Role, Enabled: loadSettings().SubmissionsEnabled, Counts: counts, Items: make([]submissionItem, 0, len(rows)),
		Total: total, Page: page, PerPage: submissionsPerPage,
	}
	for _, r := range rows {
		out.Items = append(out.Items, submissionItem{
			ID: r.ID, Title: r.Title, Start: r.Start, End: r.End, Venue: r.Venue,
			Description: r.Description, Email: r.Email, Status: r.Status, CreatedAt: r.CreatedAt,
		})
	}
	return jsonReply(http.StatusOK, out)
}

// pageParam reads the page number of a query: 1 when missing, false when it
// is not a whole number from 1 to maxListPage.
func pageParam(query map[string][]string) (int, bool) {
	v := queryValue(query["page"])
	if v == "" {
		return 1, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 1 && n <= maxListPage
}

// queryValue is the first value of a query parameter. Core's bridge turns a
// non-string value the page sends into its JSON text, so an array arrives as
// `["pending"]`; its first element is taken.
func queryValue(v []string) string {
	s := first(v)
	if strings.HasPrefix(s, "[") {
		var list []string
		if json.Unmarshal([]byte(s), &list) == nil {
			return first(list)
		}
	}
	return s
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return strings.TrimSpace(v[0])
}

// serveSubmissionAction answers POST /admin/submissions/{id}/reject and
// /delete. Rejecting is open to editors, deleting is the owner's.
func serveSubmissionAction(u *sdk.HTTPUser, rawID string, del bool) sdk.HTTPResponse {
	if u == nil || del && u.Role != "owner" {
		return jsonReply(http.StatusForbidden, submitAnswer{Error: "not allowed"})
	}
	if !submissionIDRe.MatchString(rawID) {
		return jsonReply(http.StatusBadRequest, submitAnswer{Error: "bad id"})
	}
	id, _ := strconv.ParseInt(rawID, 10, 64)
	var changed bool
	if del {
		var err error
		if changed, err = deleteSubmission(id); err != nil {
			return jsonReply(http.StatusServiceUnavailable, submitAnswer{Error: "try again"})
		}
	} else {
		changed = setSubmissionStatus(id, "rejected", "pending", "approved")
	}
	if !changed {
		return jsonReply(http.StatusNotFound, submitAnswer{Error: "not found"})
	}
	return submitOK()
}

// serveRejectAll answers POST /admin/submissions/reject-all: every pending
// submission becomes rejected. It is the owner's, since one click clears the
// queue.
func serveRejectAll(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil || u.Role != "owner" {
		return jsonReply(http.StatusForbidden, submitAnswer{Error: "not allowed"})
	}
	n, err := rejectAllPending()
	if err != nil {
		return jsonReply(http.StatusServiceUnavailable, submitAnswer{Error: "try again"})
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "rejected": n})
}

// importRow is one source of the Imports tab. The tab is the owner's: the Run
// now button needs the address for the run form.
type importRow struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Host         string  `json:"host"`
	Category     string  `json:"category"`
	Enabled      bool    `json:"enabled"`
	LastImported *string `json:"last_imported"`
	URL          string  `json:"url,omitempty"`
	Schedule     string  `json:"schedule"`      // "off" or "daily"
	ScheduledOK  bool    `json:"scheduled_ok"`  // a scheduled run can read the source
	LastNew      *string `json:"last_new"`      // when the index first saw the newest event of the source
	CreatedToday int     `json:"created_today"` // events first seen since midnight UTC

	Imported    int     `json:"imported"`     // events of the source on the site, drafts included
	Cursor      string  `json:"cursor"`       // where the next manual run continues: "<RFC3339 UTC>|<key>"
	Found       *int    `json:"found"`        // events in the feed at the last count
	FoundCapped bool    `json:"found_capped"` // the feed has more than found
	Remaining   *int    `json:"remaining"`    // events after the cursor at the last count
	CountedAt   *string `json:"counted_at"`
	Finished    bool    `json:"finished"` // the last count found nothing left to import
}

type importList struct {
	Role     string      `json:"role"`
	DailyCap int         `json:"daily_cap"` // creates a day: two scheduled runs
	RunCap   int         `json:"run_cap"`   // creates a scheduled run
	BatchCap int         `json:"batch_cap"` // creates a manual run
	Sources  []importRow `json:"sources"`
}

// sourceStatsSQL is one document per source: the latest update, the newest
// first-seen time, the events first seen today (UTC), how many events there
// are and the latest of them by start, then key. The key prefix and the kind
// are arguments.
const sourceStatsSQL = `SELECT jsonb_build_object('last', max(updated_at), 'last_new', max(first_seen),
 'today', count(*) FILTER (WHERE first_seen >= (date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC')),
 'imported', count(*), 'cursor_start', max(starts_at),
 'cursor_key', (SELECT l.source_uid FROM events l WHERE l.source_kind = $2 AND left(l.source_uid, length($1::text)) = $1::text
  ORDER BY l.starts_at DESC, l.source_uid COLLATE "C" DESC LIMIT 1))
 FROM events WHERE source_kind = $2 AND left(source_uid, length($1::text)) = $1::text`

// sealedKeys tells which of the sealed import keys are set. The keys
// themselves are never kept past the check.
type sealedKeys struct{ eventbrite, bandsintown bool }

// importRowOf is the row of a source before its progress is read.
func importRowOf(r settingsSource, src importSource, keys sealedKeys) importRow {
	row := importRow{Name: src.Name, Kind: r.Kind, Host: hostOf(src.URL), Category: src.Category, Enabled: r.enabled(), Schedule: "off", URL: src.URL}
	if r.Schedule == "daily" {
		row.Schedule = "daily"
	}
	row.ScheduledOK = hostListed(src.URL) || (r.Kind == "eventbrite" && src.OrganizationID != "" && keys.eventbrite) ||
		(r.Kind == "bandsintown" && src.AccountName != "" && keys.bandsintown)
	return row
}

// fillProgress adds what the site holds of the source and the stored count.
func fillProgress(row *importRow, st sourceStats, c storedCount) {
	row.LastImported, row.LastNew, row.CreatedToday = st.Last, st.New, st.Today
	row.Imported, row.Cursor = st.Imported, st.mark().String()
	row.Found, row.FoundCapped, row.Remaining, row.CountedAt = c.Found, c.FoundCapped, c.Remaining, c.CountedAt
	// A capped count (a first page, or a read limit) cannot tell that nothing is
	// left. Counts are approximate: an event behind the cursor that was skipped
	// or deleted is not chased; Run now picks up what was missed.
	row.Finished = c.Remaining != nil && *c.Remaining == 0 && !c.FoundCapped
}

// serveImports answers GET /admin/imports: the import_sources setting, the
// disabled ones included, each with its schedule, the events it brought and
// where the next manual run continues. It is the owner's: another role gets
// 403. With ?count=<name> it counts that source's feed. The Eventbrite token is
// read only to tell whether it is set.
func serveImports(u *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	if u == nil || u.Role != "owner" {
		return jsonReply(http.StatusForbidden, submitAnswer{Error: "not allowed"})
	}
	if name := queryValue(query["count"]); name != "" {
		return serveCount(name)
	}
	var raw struct {
		Token   string           `json:"eventbrite_token"`
		BitKey  string           `json:"bandsintown_key"`
		Sources []settingsSource `json:"import_sources"`
	}
	settingsErr := callHost(sdk.FnSettingsGet, struct{}{}, &raw)
	if settingsErr != nil {
		return unavailable() // without the settings every source looks removed: nothing is pruned
	}
	sealed := sealedKeys{eventbrite: strings.TrimSpace(raw.Token) != "", bandsintown: strings.TrimSpace(raw.BitKey) != ""}
	out := importList{Role: u.Role, DailyCap: 2 * scheduledCreateCap, RunCap: scheduledCreateCap, BatchCap: manualCreateCap, Sources: []importRow{}}
	if len(raw.Sources) > maxSources {
		raw.Sources = raw.Sources[:maxSources]
	}
	var drafts []draftRow
	if len(raw.Sources) > 0 {
		if rows, _, err := scanDrafts(loadSettings(), "", clock().Add(draftBudget)); err == nil {
			drafts = rows
		}
	}
	keys, stats := []string{}, []*sourceStats{}
	for _, r := range raw.Sources {
		src := r.source()
		out.Sources = append(out.Sources, importRowOf(r, src, sealed))
		keys = append(keys, importPrefix(r.Kind, src.Name))
		var st *sourceStats
		if got, ok := sourceProgress(r, src.Name, drafts); ok {
			st = &got
		}
		stats = append(stats, st)
	}
	pruneProgress(keys)
	for i, st := range stats {
		if st != nil {
			storeProgress(keys[i], *st)
		}
	}
	counts := readCounts(keys)
	for i, st := range stats {
		if st != nil {
			fillProgress(&out.Sources[i], *st, counts[keys[i]])
		}
	}
	return jsonReply(http.StatusOK, out)
}
