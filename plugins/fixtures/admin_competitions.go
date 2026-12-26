package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"hatamoto.dev/sdk"
)

func init() {
	handle("GET /admin/competitions", false, serveCompetitions)
	handle("POST /admin/competitions", false, saveCompetition)
}

var tieBreakerSet = []string{"difference", "scored", "head_to_head", "wins"}

const sqlCompetitions = `SELECT jsonb_build_object('competitions', coalesce(jsonb_agg(jsonb_build_object(` +
	`'id', c.id, 'name', c.name, ` +
	`'points', jsonb_build_object('win', c.points_win, 'draw', c.points_draw, 'loss', c.points_loss, 'forfeit', c.points_forfeit), ` +
	`'bonus_enabled', c.bonus_enabled, 'tie_breakers', to_jsonb(c.tie_breakers), ` +
	`'divisions', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', d.id, 'name', d.name, 'sort', d.sort, ` +
	`'sides', (SELECT count(*) FROM fx_sides x WHERE x.division_id = d.id)) ORDER BY d.sort, d.id), '[]'::jsonb) ` +
	`FROM fx_divisions d WHERE d.competition_id = c.id)) ORDER BY c.id), '[]'::jsonb)) ` +
	`FROM fx_competitions c WHERE c.season_id = $1`

func serveCompetitions(r sdk.HTTPRequest) sdk.HTTPResponse {
	season, ok := queryID(r, "season")
	if !ok {
		return badRequest("Pick a season.")
	}
	var out map[string]any
	if err := dbJSON(sqlCompetitions, &out, season); err != nil {
		logWarn("fixtures: competitions query failed: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, out)
}

type pointsBody struct {
	Win     *int `json:"win"`
	Draw    *int `json:"draw"`
	Loss    *int `json:"loss"`
	Forfeit *int `json:"forfeit"`
}

type competitionBody struct {
	ID           int64      `json:"id"`
	SeasonID     int64      `json:"season_id"`
	Name         string     `json:"name"`
	Points       pointsBody `json:"points"`
	BonusEnabled *bool      `json:"bonus_enabled"`
	TieBreakers  []string   `json:"tie_breakers"`
}

// The defaults are the contract's: 3/1/0/0, no bonus, the four tie-breakers.
// On create an absent value takes its default; on update it keeps the stored one.
const (
	sqlCompetitionInsert = `INSERT INTO fx_competitions (season_id, name, points_win, points_draw, points_loss, points_forfeit, bonus_enabled, tie_breakers) ` +
		`SELECT s.id, $2, coalesce($3::int, 3), coalesce($4::int, 1), coalesce($5::int, 0), coalesce($6::int, 0), coalesce($7::boolean, false), ` +
		`CASE WHEN $8::jsonb IS NULL THEN ARRAY['difference','scored','head_to_head','wins'] ELSE ARRAY(SELECT jsonb_array_elements_text($8::jsonb)) END ` +
		`FROM fx_seasons s WHERE s.id = $1 AND NOT s.deleting RETURNING jsonb_build_object('id', id)`
	sqlCompetitionUpdate = `UPDATE fx_competitions c SET name = $2, points_win = coalesce($3::int, c.points_win), ` +
		`points_draw = coalesce($4::int, c.points_draw), points_loss = coalesce($5::int, c.points_loss), ` +
		`points_forfeit = coalesce($6::int, c.points_forfeit), bonus_enabled = coalesce($7::boolean, c.bonus_enabled), ` +
		`tie_breakers = CASE WHEN $8::jsonb IS NULL THEN c.tie_breakers ELSE ARRAY(SELECT jsonb_array_elements_text($8::jsonb)) END ` +
		`WHERE c.id = $1 AND EXISTS (SELECT 1 FROM fx_seasons s WHERE s.id = c.season_id AND NOT s.deleting)`
)

func validPoints(p ...*int) bool {
	for _, v := range p {
		if v != nil && (*v < -99 || *v > 99) {
			return false
		}
	}
	return true
}

func validTieBreakers(tb []string) bool {
	if len(tb) < 1 || len(tb) > len(tieBreakerSet) {
		return false
	}
	for i, v := range tb {
		if !slices.Contains(tieBreakerSet, v) || slices.Contains(tb[:i], v) {
			return false
		}
	}
	return true
}

// saveCompetition adds a competition to a season, or edits the one in "id".
func saveCompetition(r sdk.HTTPRequest) sdk.HTTPResponse {
	var b competitionBody
	if bad := adminBody(r, &b); bad != nil {
		return *bad
	}
	name, ok := cleanText(b.Name, 80)
	if !ok || name == "" {
		return badRequest("Give the competition a name of up to 80 characters.")
	}
	p := b.Points
	if !validPoints(p.Win, p.Draw, p.Loss, p.Forfeit) {
		return badRequest("Points go from -99 to 99.")
	}
	var tb any
	if b.TieBreakers != nil {
		if !validTieBreakers(b.TieBreakers) {
			return badRequest("Tie-breakers are difference, scored, head_to_head and wins, each once.")
		}
		raw, _ := json.Marshal(b.TieBreakers)
		tb = string(raw)
	}
	if b.ID < 0 || b.SeasonID < 0 || (b.ID == 0 && b.SeasonID == 0) {
		return badRequest("Pick a season.")
	}
	if b.ID == 0 {
		var out struct {
			ID int64 `json:"id"`
		}
		err := dbJSON(sqlCompetitionInsert, &out, b.SeasonID, name, p.Win, p.Draw, p.Loss, p.Forfeit, b.BonusEnabled, tb)
		if errors.Is(err, errNoRows) {
			return notFound()
		}
		if err != nil {
			logWarn("fixtures: competition insert failed: " + hostCode(err))
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"id": out.ID})
	}
	n, err := dbExecN(sqlCompetitionUpdate, b.ID, name, p.Win, p.Draw, p.Loss, p.Forfeit, b.BonusEnabled, tb)
	if err != nil {
		logWarn("fixtures: competition update failed: " + hostCode(err))
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"id": b.ID})
}
