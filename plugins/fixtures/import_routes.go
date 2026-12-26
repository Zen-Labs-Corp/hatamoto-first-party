package main

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	handle("POST /admin/import/dry-run", false, serveDryRun)
	handle("POST /admin/import/commit", false, serveCommit)
}

const (
	maxImportBody = 256 << 10
	maxErrorRows  = 200 // error rows an import reply lists
)

type importBody struct {
	Kind          string `json:"kind"` // sides or fixtures
	SeasonID      int64  `json:"season_id"`
	CompetitionID int64  `json:"competition_id"`
	CSV           string `json:"csv"`
}

// decodeImport decodes a JSON body of at most maxImportBody bytes into v, as
// adminBody does for small ones. A non-nil response is the refusal.
func decodeImport(r sdk.HTTPRequest, v any) *sdk.HTTPResponse {
	refuse := func(res sdk.HTTPResponse) *sdk.HTTPResponse { return &res }
	if mt, _, err := mime.ParseMediaType(r.Headers["content-type"]); err != nil || mt != "application/json" {
		return refuse(failReply(http.StatusUnsupportedMediaType, "Unsupported media type."))
	}
	if r.BodyB64 != "" {
		return refuse(badRequest("Bad request."))
	}
	if len(r.Body) > maxImportBody {
		return refuse(failReply(http.StatusRequestEntityTooLarge, "The file is too large."))
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil {
		return refuse(badRequest("Bad request."))
	}
	if _, err := dec.Token(); err != io.EOF {
		return refuse(badRequest("Bad request."))
	}
	return nil
}

const sqlImportLookup = `SELECT jsonb_build_object(` +
	`'found', EXISTS (SELECT 1 FROM fx_seasons WHERE id = $1 AND NOT deleting), ` +
	`'sides', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'name', name)), '[]'::jsonb) FROM fx_sides WHERE season_id = $1), ` +
	`'competitions', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'name', name)), '[]'::jsonb) ` +
	`FROM fx_competitions WHERE season_id = $1), ` +
	`'divisions', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', d.id, 'name', d.name, 'competition_id', c.id)), '[]'::jsonb) ` +
	`FROM fx_divisions d JOIN fx_competitions c ON c.id = d.competition_id ` +
	`WHERE c.season_id = $1 AND ($2::bigint IS NULL OR c.id = $2::bigint)))`

type namedID struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	CompetitionID int64  `json:"competition_id"`
}

// loadLookup reads what the check compares a file against. Teams and venues
// come from the kit entries; without the kit they are empty and any team or
// venue cell is reported (venues fall back to text).
func loadLookup(b importBody) (lk importLookup, ok bool, err error) {
	var res struct {
		Found        bool      `json:"found"`
		Sides        []namedID `json:"sides"`
		Competitions []namedID `json:"competitions"`
		Divisions    []namedID `json:"divisions"`
	}
	if err := dbJSON(sqlImportLookup, &res, b.SeasonID, positiveOrNil(b.CompetitionID)); err != nil {
		return lk, false, err
	}
	if !res.Found {
		return lk, false, nil
	}
	lk = importLookup{
		Sides: map[string]int64{}, Divisions: map[string]int64{}, Competitions: map[string]int64{},
		Teams: map[string]string{}, Venues: map[string]string{}, TeamNames: map[string]string{}, VenueNames: map[string]string{},
		DivisionComp: map[int64]int64{}, Competition: b.CompetitionID,
	}
	for _, s := range res.Sides {
		lk.Sides[strings.ToLower(s.Name)] = s.ID
	}
	for _, c := range res.Competitions {
		lk.Competitions[strings.ToLower(c.Name)] = c.ID
	}
	for _, d := range res.Divisions {
		key := strings.ToLower(d.Name)
		if _, dup := lk.Divisions[key]; dup {
			lk.Divisions[key] = 0 // two competitions use this name
		} else {
			lk.Divisions[key] = d.ID
		}
		lk.DivisionComp[d.ID] = d.CompetitionID
	}
	if b.CompetitionID > 0 {
		found := false
		for _, c := range res.Competitions {
			found = found || c.ID == b.CompetitionID
		}
		if !found {
			return lk, false, nil
		}
	}
	return lk, true, nil
}

// prepareImport decodes the request, loads the lookup and checks the file. A
// non-nil response is the refusal.
func prepareImport(r sdk.HTTPRequest) (b importBody, rows []rowCheck, loc *time.Location, refusal *sdk.HTTPResponse) {
	refuse := func(res sdk.HTTPResponse) (importBody, []rowCheck, *time.Location, *sdk.HTTPResponse) {
		return b, nil, nil, &res
	}
	if bad := decodeImport(r, &b); bad != nil {
		return refuse(*bad)
	}
	if (b.Kind != "sides" && b.Kind != "fixtures") || b.SeasonID <= 0 || b.CompetitionID < 0 || strings.TrimSpace(b.CSV) == "" {
		return refuse(badRequest("Pick a season and choose a file."))
	}
	lk, ok, err := loadLookup(b)
	if err != nil {
		logWarn("fixtures: import lookup failed: " + hostCode(err))
		return refuse(unavailable())
	}
	if !ok {
		return refuse(notFound())
	}
	if b.Kind == "sides" {
		lk.Teams, lk.TeamNames = kitSlugs("team")
	} else {
		lk.Venues, lk.VenueNames = kitSlugs("venue")
	}
	loc, _ = siteLocation(loadSettings())
	rows, err = checkImport(b.Kind, b.CSV, lk, loc)
	if err != nil {
		return refuse(badRequest(err.Error()))
	}
	return b, rows, loc, nil
}

// kitSlugs maps the slug of each entry of a kit schema to its id and name.
func kitSlugs(schema string) (ids, names map[string]string) {
	ids, names = map[string]string{}, map[string]string{}
	for _, e := range listKit(schema) {
		key := strings.ToLower(e.Slug)
		ids[key], names[key] = e.ID, e.Name
	}
	return ids, names
}

type errorRow struct {
	Line   int      `json:"line"`
	Errors []string `json:"errors"`
}

// errorRows lists the rows with problems, the first maxErrorRows of them.
func errorRows(rows []rowCheck) []errorRow {
	out := []errorRow{}
	for _, r := range rows {
		if len(r.Errors) > 0 && len(out) < maxErrorRows {
			out = append(out, errorRow{r.Line, r.Errors})
		}
	}
	return out
}

// serveDryRun checks the file and says what a commit would do. It writes nothing.
func serveDryRun(r sdk.HTTPRequest) sdk.HTTPResponse {
	_, rows, _, refusal := prepareImport(r)
	if refusal != nil {
		return *refusal
	}
	valid, skipped := 0, 0
	for _, row := range rows {
		if len(row.Errors) > 0 {
			continue
		}
		valid++
		if row.Side != nil && row.Side.Exists {
			skipped++
		}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"rows": len(rows), "valid": valid, "skipped": skipped, "errors": errorRows(rows),
	})
}
