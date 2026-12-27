package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// currentPlanSQL is "this member holds a current plan", the SQL twin of
// holdsPaid (access_paid.go): trialing or active; past due within the grace
// days of past_due_since; canceled before the period end; a comp that has not
// ended, or one with a tier and no end. Members alias m. Build it with
// currentPlan, naming the statement's own timestamptz and int placeholders.
const currentPlanSQL = `m.status = 'active' AND (coalesce(m.plan_status, '') IN ('trialing', 'active') ` +
	`OR (m.plan_status = 'past_due' AND m.past_due_since IS NOT NULL AND m.past_due_since + make_interval(days => %[2]s) > %[1]s) ` +
	`OR (m.plan_status = 'canceled' AND m.current_period_end > %[1]s) ` +
	`OR m.comp_until > %[1]s OR (m.comp_tier IS NOT NULL AND m.comp_until IS NULL))`

// currentPlan is currentPlanSQL for a statement whose placeholders are nowArg
// and graceArg, for example "$1::timestamptz" and "$2::int".
func currentPlan(nowArg, graceArg string) string {
	return fmt.Sprintf(currentPlanSQL, nowArg, graceArg)
}

// dirTierSQL is the tier a member shows under: the comp tier while the comp is
// live, else the paid tier. Its placeholder is now ($1).
const dirTierSQL = `coalesce(CASE WHEN m.comp_until > $1::timestamptz OR (m.comp_tier IS NOT NULL AND m.comp_until IS NULL) THEN m.comp_tier END, m.tier_slug)`

// sqlDirectoryPage is one page of the directory and the total, in one query.
// Only listed listings of members on a current plan. Arguments: 1 now, 2 grace
// days, 3 search pattern or ”, 4 public keys the search reads (jsonb array),
// 5 tier slug or ”, 6 letter or ”, 7 and 8 first filter key and value,
// 9 and 10 second filter key and value, 11 limit, 12 offset.
var sqlDirectoryPage = `WITH hits AS (SELECT l.member_id, l.slug, l.name, l.member_since_year, ` + dirTierSQL + ` AS tier ` +
	`FROM listings l JOIN members m ON m.id = l.member_id WHERE l.state = 'listed' AND l.slug IS NOT NULL AND ` + currentPlan("$1::timestamptz", "$2::int") + ` ` +
	`AND ($3::text = '' OR l.name ILIKE $3::text ESCAPE '\' OR EXISTS (SELECT 1 FROM listing_values v WHERE v.member_id = l.member_id ` +
	`AND v.field_key IN (SELECT jsonb_array_elements_text($4::jsonb)) AND v.value ILIKE $3::text ESCAPE '\')) ` +
	`AND ($5::text = '' OR ` + dirTierSQL + ` = $5::text) ` +
	`AND ($6::text = '' OR upper(left(l.name, 1)) = $6::text) ` +
	`AND ($7::text = '' OR EXISTS (SELECT 1 FROM listing_values v WHERE v.member_id = l.member_id AND v.field_key = $7::text AND v.value = $8::text)) ` +
	`AND ($9::text = '' OR EXISTS (SELECT 1 FROM listing_values v WHERE v.member_id = l.member_id AND v.field_key = $9::text AND v.value = $10::text))) ` +
	`SELECT jsonb_build_object('count', (SELECT count(*) FROM hits), 'rows', coalesce((SELECT jsonb_agg(jsonb_build_object(` + dirRowCols + `) ORDER BY lower(p.name), p.member_id) ` +
	`FROM (SELECT * FROM hits ORDER BY lower(name), member_id LIMIT $11::int OFFSET $12::int) p), '[]'::jsonb))`

const dirRowCols = `'member_id', p.member_id, 'slug', p.slug, 'name', p.name, 'since', p.member_since_year, 'tier', coalesce(p.tier, '')`

// sqlDirectoryProfile is the listed listing of one slug for a member on a
// current plan: an array of zero or one rows. Arguments: 1 now, 2 grace days, 3 slug.
var sqlDirectoryProfile = `SELECT coalesce((SELECT jsonb_agg(jsonb_build_object('member_id', l.member_id, 'slug', l.slug, 'name', l.name, ` +
	`'since', l.member_since_year, 'tier', coalesce(` + dirTierSQL + `, ''))) FROM listings l JOIN members m ON m.id = l.member_id ` +
	`WHERE l.slug = $3::text AND l.state = 'listed' AND ` + currentPlan("$1::timestamptz", "$2::int") + `), '[]'::jsonb)`

// sqlDirectoryValues is the values of the given listings, only for the given
// keys. Arguments: 1 member ids (jsonb array), 2 keys (jsonb array).
const sqlDirectoryValues = `SELECT coalesce(jsonb_agg(jsonb_build_object('member_id', v.member_id, 'key', v.field_key, 'value', v.value) ORDER BY v.member_id, v.id), '[]'::jsonb) ` +
	`FROM listing_values v WHERE v.member_id IN (SELECT jsonb_array_elements_text($1::jsonb)::bigint) AND v.field_key IN (SELECT jsonb_array_elements_text($2::jsonb))`

// sqlDirectoryTiers is the slug and name of every tier, for the tier labels.
const sqlDirectoryTiers = `SELECT coalesce(jsonb_agg(jsonb_build_object('slug', slug, 'name', name) ORDER BY sort_order, id), '[]'::jsonb) FROM tiers`

// sqlListingOwn is a member's own listing with its values, or {}.
const sqlListingOwn = `SELECT coalesce((SELECT jsonb_build_object('name', l.name, 'state', l.state, 'slug', coalesce(l.slug, ''), ` +
	`'values', coalesce((SELECT jsonb_agg(jsonb_build_object('key', v.field_key, 'value', v.value) ORDER BY v.id) FROM listing_values v WHERE v.member_id = l.member_id), '[]'::jsonb)) ` +
	`FROM listings l WHERE l.member_id = $1::bigint), '{}'::jsonb)`

// sqlListingSave creates a listing in the state $3, or renames an existing one.
// An edit of a listed listing stays listed and stamps changed_at; a declined
// one goes back to $3; a pending or hidden one keeps its state. Arguments:
// 1 member, 2 name, 3 first state, 4 now. Answers the resulting state and slug.
const sqlListingSave = `WITH s AS (INSERT INTO listings (member_id, name, state) VALUES ($1::bigint, $2::text, $3::text) ` +
	`ON CONFLICT (member_id) DO UPDATE SET name = EXCLUDED.name, ` +
	`state = CASE listings.state WHEN 'declined' THEN $3::text ELSE listings.state END, ` +
	`changed_at = CASE listings.state WHEN 'listed' THEN $4::timestamptz ELSE listings.changed_at END RETURNING state, slug) ` +
	`SELECT jsonb_build_object('state', state, 'slug', coalesce(slug, '')) FROM s`

// sqlListingValuesReplace swaps the values of a listing in one statement.
// Arguments: 1 member, 2 values (jsonb array of {key, value}).
const sqlListingValuesReplace = `WITH d AS (DELETE FROM listing_values WHERE member_id = $1::bigint) ` +
	`INSERT INTO listing_values (member_id, field_key, value) SELECT $1::bigint, x->>'key', x->>'value' FROM jsonb_array_elements($2::jsonb) x`

// sqlConsentGive records a consent. Arguments: 1 member, 2 wording version, 3 now.
const sqlConsentGive = `INSERT INTO listing_consents (member_id, version, given_at) VALUES ($1::bigint, $2::int, $3::timestamptz)`

// sqlConsentLatest is the newest consent not withdrawn, or {}.
const sqlConsentLatest = `SELECT coalesce((SELECT jsonb_build_object('version', version, 'given_at', given_at) FROM listing_consents ` +
	`WHERE member_id = $1::bigint AND withdrawn_at IS NULL ORDER BY id DESC LIMIT 1), '{}'::jsonb)`

// sqlListingWithdraw stamps the open consents (kept as proof) and deletes the
// values and the listing, in one statement. A listing the office hid stays as
// a hidden row, so that listing again cannot make it live. Arguments: 1 member, 2 now.
const sqlListingWithdraw = `WITH c AS (UPDATE listing_consents SET withdrawn_at = $2::timestamptz WHERE member_id = $1::bigint AND withdrawn_at IS NULL), ` +
	`v AS (DELETE FROM listing_values WHERE member_id = $1::bigint) DELETE FROM listings WHERE member_id = $1::bigint AND state <> 'hidden'`

// sqlListingApprove lists a listing: sets its slug (kept when it has one), the
// approval time and, once, the year of joining. Arguments: 1 member, 2 slug, 3 now.
const sqlListingApprove = `UPDATE listings l SET state = 'listed', slug = coalesce(l.slug, $2::text), approved_at = $3::timestamptz, ` +
	`member_since_year = coalesce(l.member_since_year, extract(year from m.created_at)::int) FROM members m WHERE m.id = l.member_id AND l.member_id = $1::bigint`

// sqlSlugTaken says whether a slug is in use.
const sqlSlugTaken = `SELECT coalesce((SELECT true FROM listings WHERE slug = $1::text), false)`

var (
	errListingName    = errors.New("listing name is empty or too long")
	errConsentNeeded  = errors.New("consent is needed")
	errSlugsExhausted = errors.New("no free slug")
)

// dirQuery is what the visitor asked of the directory.
type dirQuery struct {
	Q, Type, Letter string
	Page            int // 1-based
	F1, F2          string
}

type dirRow struct {
	MemberID int64  `json:"member_id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Since    *int   `json:"since"`
	Tier     string `json:"tier"`
}

type dirPage struct {
	Count int      `json:"count"`
	Rows  []dirRow `json:"rows"`
}

type dirValue struct {
	MemberID int64  `json:"member_id"`
	Key      string `json:"key"`
	Value    string `json:"value"`
}

type listingValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ownListing is a member's own listing; State is "" when there is none.
type ownListing struct {
	Name   string         `json:"name"`
	State  string         `json:"state"`
	Slug   string         `json:"slug"`
	Values []listingValue `json:"values"`
}

func jsonArg(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// loadDirectoryPage reads one page of listed members. The search reads the
// listing name and the values of public fields only; a filter applies only on
// the first two filter fields.
func loadDirectoryPage(q dirQuery, d dirFields, s settings) (dirPage, error) {
	pattern := ""
	if t := strings.TrimSpace(q.Q); t != "" {
		pattern = "%" + likeEscape(t) + "%"
	}
	var public []string
	for _, f := range d.listing() {
		if f.Visibility == "public" && f.Kind != "email" && f.Kind != "phone" {
			public = append(public, f.Key)
		}
	}
	slot := func(f *directoryField, val string) (string, string) {
		if f == nil || val == "" {
			return "", ""
		}
		return f.Key, val
	}
	k1, v1 := slot(d.F1, q.F1)
	k2, v2 := slot(d.F2, q.F2)
	size := s.dirPageSize()
	var page dirPage
	err := dbJSON(sqlDirectoryPage, &page, timeArg(now()), s.graceDays(), pattern, jsonArg(append([]string{}, public...)),
		q.Type, strings.ToUpper(q.Letter), k1, v1, k2, v2, size, (max(q.Page, 1)-1)*size)
	return page, err
}

// loadDirectoryProfile reads one listed profile, or nil when the slug is not
// listed or its member has no current plan.
func loadDirectoryProfile(slug string, s settings) (*dirRow, error) {
	var rows []dirRow
	if err := dbJSON(sqlDirectoryProfile, &rows, timeArg(now()), s.graceDays(), slug); err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// loadDirectoryValues reads the values of some listings for the keys the
// viewer may see, and keeps only those keys again in Go.
func loadDirectoryValues(ids []int64, d dirFields, current, anonymous bool) ([]dirValue, error) {
	keys := d.visibleKeys(current, anonymous)
	if len(ids) == 0 || len(keys) == 0 {
		return nil, nil
	}
	var vals []dirValue
	if err := dbJSON(sqlDirectoryValues, &vals, jsonArg(ids), jsonArg(keys)); err != nil {
		return nil, err
	}
	out := vals[:0]
	for _, v := range vals {
		for _, k := range keys {
			if v.Key == k {
				out = append(out, v)
				break
			}
		}
	}
	return out, nil
}

// loadTierNames maps a tier slug to its name.
func loadTierNames() (map[string]string, error) {
	var rows []struct{ Slug, Name string }
	if err := dbJSON(sqlDirectoryTiers, &rows); err != nil {
		return nil, err
	}
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		names[r.Slug] = r.Name
	}
	return names, nil
}

func loadOwnListing(memberID int64) (ownListing, error) {
	var l ownListing
	err := dbJSON(sqlListingOwn, &l, memberID)
	return l, err
}

// uniqueSlug is the slug of a name (slugify, "member" when nothing is left), with -2, -3 and so on while the slug is taken.
func uniqueSlug(name string) (string, error) {
	base := slugify(name)
	if base == "" {
		base = "member"
	}
	for n := 1; n <= 50; n++ {
		slug := base
		if n > 1 {
			slug = base + fmt.Sprintf("-%d", n)
		}
		var taken bool
		if err := dbJSON(sqlSlugTaken, &taken, slug); err != nil {
			return "", err
		}
		if !taken {
			return slug, nil
		}
	}
	return "", errSlugsExhausted
}

// saveListing writes a member's own listing, without a transaction: consent,
// listing, values, then the slug of a listing that went live at once. A first
// listing waits (pending) while approval is on. consent says the member ticked
// the box; a listing with no consent at the current wording version is refused.
func saveListing(memberID int64, name string, values []listingValue, consent bool, s settings) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 120 {
		return errListingName
	}
	var latest struct {
		Version int `json:"version"`
	}
	if err := dbJSON(sqlConsentLatest, &latest, memberID); err != nil {
		return err
	}
	if latest.Version != s.dirConsentVersion() {
		if !consent {
			return errConsentNeeded
		}
		if err := dbExec(sqlConsentGive, memberID, s.dirConsentVersion(), timeArg(now())); err != nil {
			return err
		}
	}
	first := "pending"
	if !s.dirApproval() {
		first = "listed"
	}
	var saved struct{ State, Slug string }
	if err := dbJSON(sqlListingSave, &saved, memberID, name, first, timeArg(now())); err != nil {
		return err
	}
	if values == nil {
		values = []listingValue{}
	}
	if err := dbExec(sqlListingValuesReplace, memberID, jsonArg(values)); err != nil {
		return err
	}
	if saved.State == "listed" && saved.Slug == "" {
		return approveListing(memberID, name, now())
	}
	return nil
}

// approveListing lists a listing, giving it a slug when it has none.
func approveListing(memberID int64, name string, at time.Time) error {
	slug, err := uniqueSlug(name)
	if err != nil {
		return err
	}
	return dbExec(sqlListingApprove, memberID, slug, timeArg(at))
}

// withdrawListing unlists a member: the consent is stamped and kept, the
// listing and its values are deleted (an office-hidden listing keeps its row).
func withdrawListing(memberID int64) error {
	return dbExec(sqlListingWithdraw, memberID, timeArg(now()))
}
