package main

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	perPage   = 50
	maxPage   = 1000
	maxSearch = 100
	maxFilter = 64
)

// invFilter is the query of the inventory list and the CSV.
type invFilter struct {
	pattern string // ILIKE pattern for the name, "" for no search
	status  string
	market  string
	page    int
}

func queryValue(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}

// likeEscape makes s literal inside an ILIKE pattern (ESCAPE '\').
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// parseFilter reads q, status, market and page; unknown keys are ignored. msg
// is empty when the query is fine, else a fixed message for a 400.
func parseFilter(r sdk.HTTPRequest) (f invFilter, msg string) {
	f.page = 1
	if q := queryValue(r, "q"); q != "" {
		if utf8.RuneCountInString(q) > maxSearch || !utf8.ValidString(q) {
			return f, "search is too long"
		}
		f.pattern = "%" + likeEscape(q) + "%"
	}
	for _, v := range []struct {
		key string
		dst *string
	}{{"status", &f.status}, {"market", &f.market}} {
		*v.dst = queryValue(r, v.key)
		if utf8.RuneCountInString(*v.dst) > maxFilter || !utf8.ValidString(*v.dst) {
			return f, v.key + " is too long"
		}
	}
	if p := queryValue(r, "page"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > maxPage {
			return f, "page must be a number from 1 to " + strconv.Itoa(maxPage)
		}
		f.page = n
	}
	return f, ""
}

// invWhere ($1 pattern, $2 status, $3 market) is the filter of the list and
// the CSV.
const invWhere = `($1::text = '' OR name ILIKE $1::text ESCAPE '\') AND ($2::text = '' OR status = $2::text) AND ($3::text = '' OR market = $3::text)`

// inventorySQL answers one jsonb document. Args: $1 pattern, $2 status,
// $3 market, $4 offset, $5 limit.
const inventorySQL = `SELECT jsonb_build_object(
 'items', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.entity_id, 'name', x.name, 'schema_slug', x.schema_slug,
    'status', x.status, 'market', x.market, 'price_minor', x.price_minor, 'previous_price_minor', x.previous_price_minor,
    'currency', x.currency, 'price_changed_at', x.price_changed_at, 'listed_at', x.listed_at,
    'days_listed', floor(extract(epoch FROM now() - x.listed_at) / 86400)::int,
    'enquiries', (SELECT count(*) FROM lst_enquiries q WHERE q.entity_id = x.entity_id),
    'booked', (SELECT count(*) FROM lst_enquiries q WHERE q.entity_id = x.entity_id AND q.status = 'booked'),
    'kinds', (SELECT COALESCE(jsonb_object_agg(k.kind, k.n), '{}'::jsonb) FROM (SELECT q.kind, count(*) AS n FROM lst_enquiries q
       WHERE q.entity_id = x.entity_id AND q.kind <> '' GROUP BY q.kind) k),
    'alert_matches', (SELECT count(*) FROM lst_alert_sends m WHERE m.entity_id = x.entity_id)) ORDER BY x.listed_at DESC, x.entity_id)
  FROM (SELECT * FROM lst_entries WHERE ` + invWhere + ` ORDER BY listed_at DESC, entity_id LIMIT $5::int OFFSET $4::int) x), '[]'::jsonb),
 'total', (SELECT count(*) FROM lst_entries WHERE ` + invWhere + `),
 'all', (SELECT count(*) FROM lst_entries),
 'statuses', COALESCE((SELECT jsonb_agg(s) FROM (SELECT DISTINCT status AS s FROM lst_entries WHERE status <> '' ORDER BY 1 LIMIT 50) y), '[]'::jsonb),
 'markets', COALESCE((SELECT jsonb_agg(m) FROM (SELECT DISTINCT market AS m FROM lst_entries WHERE market <> '' ORDER BY 1 LIMIT 50) z), '[]'::jsonb))`

// serveInventory is GET /admin/inventory: one page of the index.
func serveInventory(r sdk.HTTPRequest) sdk.HTTPResponse {
	f, msg := parseFilter(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out map[string]any
	if err := dbJSON(inventorySQL, &out, f.pattern, f.status, f.market, (f.page-1)*perPage, perPage); err != nil {
		return unavailable()
	}
	out["page"] = f.page
	out["per_page"] = perPage
	out["currency"] = loadSettings().Currency
	if r.User != nil {
		out["role"] = r.User.Role // the page shows the Alerts tab to the owner
	}
	out["last_reconciled"] = lastReconciled()
	return jsonReply(http.StatusOK, out)
}

// lastReconciled is the time the last complete pass ended, or nil when there
// is none yet or the kv read fails.
func lastReconciled() any {
	var st passState
	if _, err := kvGet(keyCursor, &st); err != nil || st.LastCompleteAt == "" {
		return nil
	}
	return st.LastCompleteAt
}
