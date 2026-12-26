package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
)

// matchView is what one entry write needs (loaded by the store).
type matchView struct {
	Kickoff     time.Time `json:"kickoff"`
	Competition string    `json:"competition"`
	Division    string    `json:"division"`
	Round       int       `json:"round"`
	HomeName    string    `json:"home_name"`
	AwayName    string    `json:"away_name"`
	HomeTeam    string    `json:"home_team"` // team entry slug or ""
	AwayTeam    string    `json:"away_team"`
	Venue       string    `json:"venue"` // venue entry slug or ""
	VenueText   string    `json:"venue_text"`
	State       string    `json:"state"`
	StateReason string    `json:"state_reason"`
	HomeScore   *int      `json:"home_score"`
	AwayScore   *int      `json:"away_score"`
	ScoreText   string    `json:"score_text"`
}

func matchName(m matchView) string { return m.HomeName + " v " + m.AwayName }

// slugPart makes one side of a slug: lower-case ASCII letters and digits, runs
// of anything else become one hyphen, cut at max. No usable character gives "side".
func slugPart(s string, max int) string {
	var b strings.Builder
	dash := true
	for _, r := range strings.ToLower(s) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLower(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		case !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > max {
		out = strings.Trim(out[:max], "-")
	}
	if out == "" {
		return "side"
	}
	return out
}

// matchSlug is "<home>-v-<away>-<yyyy-mm-dd>", the date in the plugin time zone.
func matchSlug(m matchView, loc *time.Location) string {
	return slugPart(m.HomeName, 40) + "-v-" + slugPart(m.AwayName, 40) + "-" + m.Kickoff.In(loc).Format("2006-01-02")
}

// matchAttributes is the attributes object of an entry write. The report link
// is never sent here. On create an empty
// optional value is left out (schema formats refuse ""); on update it is sent
// as null, which the host merge reads as "drop the key".
func matchAttributes(m matchView, loc *time.Location, update bool) (jsontext.Value, error) {
	attrs := map[string]any{
		"kickoff":     m.Kickoff.In(loc).Format(time.RFC3339),
		"home_name":   m.HomeName,
		"away_name":   m.AwayName,
		"match_state": orDefault(m.State, "scheduled"),
	}
	optional := func(key string, v any, empty bool) {
		switch {
		case !empty:
			attrs[key] = v
		case update:
			attrs[key] = nil
		}
	}
	optional("competition", m.Competition, m.Competition == "")
	optional("division", m.Division, m.Division == "")
	optional("round", m.Round, m.Round == 0)
	optional("home_team", m.HomeTeam, m.HomeTeam == "")
	optional("away_team", m.AwayTeam, m.AwayTeam == "")
	optional("venue", m.Venue, m.Venue == "")
	optional("venue_text", m.VenueText, m.VenueText == "")
	optional("state_reason", m.StateReason, m.StateReason == "")
	optional("home_score", m.HomeScore, m.HomeScore == nil)
	optional("away_score", m.AwayScore, m.AwayScore == nil)
	optional("score_text", m.ScoreText, m.ScoreText == "")
	b, err := json.Marshal(attrs)
	return jsontext.Value(b), err
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

type entityRef struct{ ID, Slug string }

// entityHost is the entry writer the sync engine drives; hostEntities is the
// real one, tests pass a fake.
type entityHost interface {
	create(name, slug string, attrs jsontext.Value) (entityRef, error) // status "published"
	update(id, name string, attrs jsontext.Value) error
	remove(id string) error                      // not_found counts as done
	bySlug(slug string) (entityRef, bool, error) // a root `match` entry; not_found is (_, false, nil)
}

type hostEntities struct{}

func (hostEntities) create(name, slug string, attrs jsontext.Value) (entityRef, error) {
	var out struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	err := callHost(sdk.FnEntitiesCreate, sdk.EntityWrite{Name: name, Slug: slug, Attributes: attrs, Status: "published"}, &out)
	if err == nil && out.ID == "" {
		err = &sdk.HostError{Code: sdk.ErrInternal}
	}
	return entityRef{out.ID, out.Slug}, err
}

// update never sends a status: an entry is published at create and stays so.
func (hostEntities) update(id, name string, attrs jsontext.Value) error {
	return callHost(sdk.FnEntitiesUpdate, sdk.EntityWrite{ID: id, Name: name, Attributes: attrs}, nil)
}

func (hostEntities) remove(id string) error {
	err := callHost(sdk.FnEntitiesDelete, sdk.EntityDeleteArgs{ID: id}, nil)
	if hostCodeOf(err) == sdk.ErrNotFound {
		return nil
	}
	return err
}

func (hostEntities) bySlug(slug string) (entityRef, bool, error) {
	var out struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	args := map[string]any{"slug": slug, "parent_id": nil, "schema_slug": "match"}
	if err := callHost(sdk.FnEntitiesGet, args, &out); err != nil {
		if hostCodeOf(err) == sdk.ErrNotFound {
			return entityRef{}, false, nil
		}
		return entityRef{}, false, err
	}
	return entityRef{out.ID, out.Slug}, out.ID != "", nil
}

// hostCodeOf is the code of a host error, "" for any other error.
func hostCodeOf(err error) string {
	var he *sdk.HostError
	if errors.As(err, &he) {
		return he.Code
	}
	return ""
}
