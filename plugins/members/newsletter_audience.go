package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
)

// fanoutPageSize is how many members one fan-out page reads (the host caps a
// result at 1000 rows).
const fanoutPageSize = 1000

// The paid fragments are SQL over members m with the same rule as access.check
// (holdsPaid in access_paid.go): a subscription that is trialing or active, past
// due within the grace days of past_due_since, or canceled until the end of the
// period, and in every case not past the due date plus the grace days of an
// unpaid invoice (invoice_due_at); or a live comp (an end date ahead, or a comp tier with no end date).
// $at, $grace and $tiers are filled by planSQL: now, the grace days and the
// post's tier slugs as a jsonb array. Each fragment is never null, so NOT of it
// is the free members. A change here needs the same change in holdsPaid.
const (
	subLiveSQL = `((m.invoice_due_at IS NULL OR $at::timestamptz < ((m.invoice_due_at AT TIME ZONE 'UTC') + $grace::int * interval '1 day') AT TIME ZONE 'UTC') ` +
		`AND (m.plan_status IN ('trialing', 'active') ` +
		`OR (m.plan_status = 'past_due' AND m.past_due_since IS NOT NULL ` +
		`AND $at::timestamptz < ((m.past_due_since AT TIME ZONE 'UTC') + $grace::int * interval '1 day') AT TIME ZONE 'UTC') ` +
		`OR (m.plan_status = 'canceled' AND m.current_period_end IS NOT NULL AND $at::timestamptz < m.current_period_end)))`
	compLiveSQL = `((m.comp_until IS NOT NULL AND $at::timestamptz < m.comp_until) ` +
		`OR (m.comp_tier IS NOT NULL AND m.comp_tier <> '' AND m.comp_until IS NULL))`

	paidMemberSQL = `coalesce(` + subLiveSQL + ` OR ` + compLiveSQL + `, false)`
	tierMemberSQL = `coalesce((` + subLiveSQL + ` AND m.tier_slug IN (SELECT jsonb_array_elements_text($tiers))) ` +
		`OR (` + compLiveSQL + ` AND m.comp_tier IN (SELECT jsonb_array_elements_text($tiers))), false)`
)

// planSQL fills the placeholders of a paid fragment with arguments appended to
// args. The grace days are read from the settings.
func planSQL(frag string, args *[]any, tiers []string) (string, error) {
	s, err := loadSettings()
	if err != nil {
		return "", err
	}
	if tiers == nil {
		tiers = []string{}
	}
	b, _ := json.Marshal(tiers)
	for _, p := range []struct {
		name string
		val  any
	}{{"$at", timeArg(now())}, {"$grace", s.graceDays()}, {"$tiers", string(b)}} {
		if strings.Contains(frag, p.name) {
			n := addArg(args, p.val)
			if p.name == "$tiers" {
				n += "::jsonb"
			}
			frag = strings.ReplaceAll(frag, p.name, n)
		}
	}
	return frag, nil
}

// audience is who an issue goes to. Kind is everyone, free, paid, list, tag,
// source or label; Value names the list, label or tag slug or the source path.
type audience struct {
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// validate returns "" or the sentence to show.
func (a audience) validate() string {
	switch a.Kind {
	case "everyone", "free", "paid":
		if a.Value != "" {
			return "This audience takes no value."
		}
	case "list", "label", "tag":
		if !slugRe.MatchString(a.Value) {
			return "Choose a list, label or tag."
		}
	case "source":
		if a.Value == "" || len(a.Value) > maxPath || strings.IndexFunc(a.Value, unicode.IsControl) >= 0 {
			return "Enter a source path."
		}
	default:
		return "Choose an audience."
	}
	return ""
}

// baseAudienceSQL is every recipient: active members, and when the site has
// lists, only those on at least one (the rule of the CSV export, D28).
const baseAudienceSQL = `m.status = 'active' AND (NOT EXISTS (SELECT 1 FROM segments WHERE kind = 'list') ` +
	`OR EXISTS (SELECT 1 FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE ms.member_id = m.id AND g.kind = 'list'))`

// postAccess is what the variant depends on: the post's access level and tiers.
type postAccess struct {
	Level string
	Tiers []string
}

func addArg(args *[]any, v any) string {
	*args = append(*args, v)
	return "$" + strconv.Itoa(len(*args))
}

// whereSQL is the predicate over members m for this audience, with its
// arguments appended to args. The tag segment reads the posts that carry the
// tag from the host first.
func (a audience) whereSQL(args *[]any) (string, error) {
	if msg := a.validate(); msg != "" {
		return "", errors.New(msg)
	}
	var seg string
	switch a.Kind {
	case "everyone":
		seg = "true"
	case "free":
		frag, err := planSQL(paidMemberSQL, args, nil)
		if err != nil {
			return "", err
		}
		seg = "NOT (" + frag + ")"
	case "paid":
		frag, err := planSQL(paidMemberSQL, args, nil)
		if err != nil {
			return "", err
		}
		seg = "(" + frag + ")"
	case "list", "label":
		seg = `EXISTS (SELECT 1 FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE ms.member_id = m.id AND g.kind = '` +
			a.Kind + `' AND g.slug = ` + addArg(args, a.Value) + `)`
	case "source":
		seg = "m.source = " + addArg(args, a.Value)
	case "tag":
		paths, err := tagPaths(a.Value)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(paths)
		seg = "m.source IN (SELECT jsonb_array_elements_text(" + addArg(args, string(b)) + "::jsonb))"
	}
	return baseAudienceSQL + " AND " + seg, nil
}

// tagPages is how many pages of posts the tag segment reads (200 each).
const tagPages = 5

// tagPaths are the paths of the entries that carry the tag.
func tagPaths(slug string) ([]string, error) {
	paths := []string{}
	cursor := ""
	for range tagPages {
		req := map[string]any{"term": map[string]string{"kind": "tag", "slug": slug}, "limit": 200}
		if cursor != "" {
			req["cursor"] = cursor
		}
		var res struct {
			Items []struct {
				Path string `json:"path"`
			} `json:"items"`
			Next *string `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, req, &res); err != nil {
			return nil, err
		}
		for _, it := range res.Items {
			if it.Path != "" {
				paths = append(paths, it.Path)
			}
		}
		if res.Next == nil || *res.Next == "" {
			break
		}
		cursor = *res.Next
	}
	return paths, nil
}

// fullExpr is a SQL boolean over members m: this member gets the full body.
// The arguments of a paid or tier predicate are appended to args.
func (p postAccess) fullExpr(args *[]any) (string, error) {
	switch p.Level {
	case "public", "members":
		// The members level is every active member, and every recipient is one.
		return "true", nil
	case "paid":
		return planSQL(paidMemberSQL, args, nil)
	case "tiers":
		return planSQL(tierMemberSQL, args, p.Tiers)
	}
	return "false", nil
}

// countAudience is the size of the audience and how many get the full body.
func countAudience(a audience, post postAccess) (total, full, teaser int, err error) {
	var args []any
	where, err := a.whereSQL(&args)
	if err != nil {
		return 0, 0, 0, err
	}
	expr, err := post.fullExpr(&args)
	if err != nil {
		return 0, 0, 0, err
	}
	var res struct{ Total, Full int }
	err = dbJSON(`SELECT jsonb_build_object('total', count(*), 'full', count(*) FILTER (WHERE `+expr+`)) FROM members m WHERE `+where, &res, args...)
	return res.Total, res.Full, res.Total - res.Full, err
}

// issue is the part of an issues row the tick works with.
type issue struct {
	ID          int64           `json:"id"`
	EntityID    string          `json:"entity_id"`
	Subject     string          `json:"subject"`
	Audience    audience        `json:"audience"`
	Mode        string          `json:"mode"`
	State       string          `json:"state"`
	Provider    string          `json:"provider"`
	FanoutAfter string          `json:"fanout_after"`
	Blocked     string          `json:"blocked_reason"`
	Access      json.RawMessage `json:"access"`
}

type fanRow struct {
	ID        int64      `json:"id"`
	Email     string     `json:"email"`
	Full      bool       `json:"is_full"`
	ConsentAt *time.Time `json:"consent_at"`
}

type suppRow struct {
	Hash    string    `json:"hash"`
	Reason  string    `json:"reason"`
	Created time.Time `json:"created_at"`
}

const (
	sqlSuppressionsFor = `SELECT coalesce(jsonb_agg(jsonb_build_object('hash', hash, 'reason', reason, 'created_at', created_at)), '[]'::jsonb) ` +
		`FROM suppressions WHERE hash IN (SELECT jsonb_array_elements_text($1::jsonb))`
	sqlFanoutInsert = `INSERT INTO sends (issue_id, member_id, code, variant, state, reason) ` +
		`SELECT $1::bigint, (x->>'m')::bigint, x->>'c', x->>'v', x->>'s', x->>'r' FROM jsonb_array_elements($2::jsonb) x ` +
		`WHERE EXISTS (SELECT 1 FROM issues WHERE id = $1::bigint AND state = 'started') ` +
		`ON CONFLICT (issue_id, member_id) DO NOTHING`
	sqlFanoutCursor = `UPDATE issues SET fanout_after = $2 WHERE id = $1::bigint`
)

// ignoredSuppression: an unsubscribe older than the member's latest confirmed
// consent no longer counts (a fresh opt-in is a new consent, D20). Bounces and
// complaints stay.
func ignoredSuppression(s suppRow, consent *time.Time) bool {
	return s.Reason == "unsubscribe" && consent != nil && consent.After(s.Created)
}

// fanoutPage writes the sends of the next page of the audience, after the
// issue's cursor (and moves it), and reports whether the audience is done. A member already
// in the issue is left alone, so a repeated page changes nothing.
func fanoutPage(is *issue, key []byte, post postAccess) (done bool, err error) {
	var after int64
	if is.FanoutAfter != "" {
		if after, err = strconv.ParseInt(is.FanoutAfter, 10, 64); err != nil {
			return false, fmt.Errorf("bad cursor")
		}
	}
	args := []any{after}
	where, err := is.Audience.whereSQL(&args)
	if err != nil {
		return false, err
	}
	expr, err := post.fullExpr(&args)
	if err != nil {
		return false, err
	}
	var rows []fanRow
	err = dbJSON(`SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'email', x.email, 'is_full', x.is_full, 'consent_at', x.consent_at) ORDER BY x.id), '[]'::jsonb) `+
		`FROM (SELECT m.id, m.email, `+expr+` AS is_full, `+
		`(SELECT max(c.confirmed_at) FROM consents c WHERE c.member_id = m.id AND c.confirmed) AS consent_at `+
		`FROM members m WHERE m.id > $1::bigint AND `+where+` ORDER BY m.id LIMIT `+strconv.Itoa(fanoutPageSize)+`) x`, &rows, args...)
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return true, nil
	}
	hashes := make([]string, len(rows))
	for i := range rows {
		hashes[i] = suppressHash(key, rows[i].Email)
	}
	hb, _ := json.Marshal(hashes)
	var supp []suppRow
	if err := dbJSON(sqlSuppressionsFor, &supp, string(hb)); err != nil {
		return false, err
	}
	byHash := make(map[string]suppRow, len(supp))
	for _, s := range supp {
		byHash[s.Hash] = s
	}
	type insRow struct {
		M int64  `json:"m"`
		C string `json:"c"`
		V string `json:"v"`
		S string `json:"s"`
		R string `json:"r"`
	}
	ins := make([]insRow, len(rows))
	for i, r := range rows {
		code, err := newCode()
		if err != nil {
			return false, err
		}
		row := insRow{M: r.ID, C: code, V: "teaser", S: "queued"}
		if r.Full {
			row.V = "full"
		}
		if s, ok := byHash[hashes[i]]; ok && !ignoredSuppression(s, r.ConsentAt) {
			row.S, row.R = "suppressed", s.Reason
		}
		ins[i] = row
	}
	ib, _ := json.Marshal(ins)
	if err := dbExec(sqlFanoutInsert, is.ID, string(ib)); err != nil {
		return false, err
	}
	last := rows[len(rows)-1].ID
	if err := dbExec(sqlFanoutCursor, is.ID, strconv.FormatInt(last, 10)); err != nil {
		return false, err
	}
	is.FanoutAfter = strconv.FormatInt(last, 10)
	return len(rows) < fanoutPageSize, nil
}
