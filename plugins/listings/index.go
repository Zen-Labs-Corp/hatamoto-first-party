package main

import (
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// entityDTO is the part of a core entity the index reads. The body is never
// stored (see facetsFor).
type entityDTO struct {
	ID          string         `json:"id"`
	SchemaSlug  string         `json:"schema_slug"`
	Name        string         `json:"name"`
	Status      string         `json:"status"`
	Version     int            `json:"version"`
	PublishedAt string         `json:"published_at"`
	Path        string         `json:"path"` // canonical public path
	URL         string         `json:"url"`  // absolute address of the entry
	Attributes  map[string]any `json:"attributes"`
}

// entryRow is one lst_entries row as the upsert statement receives it; the
// json tags are the column names.
type entryRow struct {
	EntityID          string         `json:"entity_id"`
	SchemaSlug        string         `json:"schema_slug"`
	Status            string         `json:"status"`
	Market            string         `json:"market"`
	PriceMinor        *int64         `json:"price_minor"`
	Currency          string         `json:"currency"`
	Featured          bool           `json:"featured"`
	AreaID            *string        `json:"area_id"`
	ContactID         *string        `json:"contact_id"`
	Latitude          *float64       `json:"latitude"`
	Longitude         *float64       `json:"longitude"`
	LocationPrecision string         `json:"location_precision"`
	Facets            map[string]any `json:"facets"`
	Name              string         `json:"name"`
	ListedAt          *string        `json:"listed_at"`
	Version           int            `json:"version"`
	Path              string         `json:"path"`
	Photo             string         `json:"photo"`
	AddressHash       string         `json:"address_hash"`
	Refs              []string       `json:"refs"`
	Ancestors         []string       `json:"ancestors"`
	SearchText        string         `json:"search_text"`
	LD                *entryLD       `json:"ld"`
}

// entryLD is what the structured-data filter needs besides the indexed
// columns: the schema.org type and the opening hours.
type entryLD struct {
	Type  string     `json:"type,omitempty"`
	Hours []hoursRow `json:"hours,omitempty"`
	Card  *entryCard `json:"card,omitempty"`
}

// hoursRow is one opening-hours rule: day names, then opens and closes as HH:MM.
type hoursRow struct {
	Days   []string `json:"days"`
	Opens  string   `json:"opens"`
	Closes string   `json:"closes"`
}

const (
	maxFacetBytes = 256 // largest encoded facet value kept
	maxFacetKeys  = 64
	maxChunkBytes = 128 << 10 // encoded rows per db.exec; the host caps a request at 1 MiB
	maxTextRunes  = 64
	maxUnits      = 1_000_000_000_000 // prices are below 10^12 whole units
	maxLinkBytes  = 512               // longest path or photo address kept
)

// precisionOf is "exact" or "area": the entry's own precision attribute, else
// the default of the settings.
func precisionOf(attrs map[string]any, s settings) string {
	switch attrText(attrs[s.attr("location_precision_attr")]) {
	case "exact":
		return "exact"
	case "area":
		return "area"
	}
	if s.DefaultPrecision == "exact" {
		return "exact"
	}
	return "area"
}

// rowFor maps an entity to its index row. The attribute names come from the
// settings; a missing or odd value becomes the column default or NULL.
func rowFor(e entityDTO, s settings) entryRow {
	attr := func(key string) any { return e.Attributes[s.attr(key)] }
	facets := facetsFor(e.Attributes, s.attr("latitude_attr"), s.attr("longitude_attr"))
	var ld *entryLD
	if h := hoursRows(attr("hours_attr")); len(h) > 0 {
		ld = &entryLD{Hours: h}
	}
	price, currency := priceMinor(attr("price_attr")), s.Currency
	if price == nil {
		if p, c := rolePrice(facets); p != nil {
			price, currency = p, c
		}
	}
	if card := cardFor(e.Attributes, s, facets); card != nil {
		if ld == nil {
			ld = &entryLD{}
		}
		ld.Card = card
	}
	return entryRow{
		EntityID:          e.ID,
		SchemaSlug:        e.SchemaSlug,
		Status:            attrText(attr("status_attr")),
		Market:            attrText(attr("market_attr")),
		PriceMinor:        price,
		Currency:          currency,
		Featured:          isTrue(attr("featured_attr")),
		AreaID:            refID(attr("area_attr")),
		ContactID:         refID(attr("contact_attr")),
		Latitude:          coord(attr("latitude_attr"), 90),
		Longitude:         coord(attr("longitude_attr"), 180),
		LocationPrecision: precisionOf(e.Attributes, s),
		Facets:            facets,
		Name:              capRunes(strings.TrimSpace(e.Name), 200),
		ListedAt:          timestamp(e.PublishedAt),
		Version:           e.Version,
		Path:              sitePath(e.Path),
		Photo:             rowPhoto(e.Attributes),
		AddressHash:       addressHash(entryAddress(e.Attributes, s)),
		Refs:              refIDs(attr("category_attr"), attr("area_attr")),
		SearchText:        summaryText(attr("summary_attr")),
		LD:                ld,
	}
}

// sitePath keeps a clean site path ("/x/y") and returns "" for anything else:
// no scheme-relative "//", no control characters, spaces or backslashes.
func sitePath(p string) string {
	if len(p) > maxLinkBytes || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return ""
	}
	for _, r := range p {
		if r <= ' ' || r == 0x7f || r == '\\' {
			return ""
		}
	}
	return p
}

// rowPhoto is the first string of the gallery attribute (the rule of cardOf),
// kept when it is an https address with a host or a site path.
func rowPhoto(attrs map[string]any) string {
	g, ok := attrs["gallery"].([]any)
	if !ok || len(g) == 0 {
		return ""
	}
	p, ok := g[0].(string)
	if !ok {
		return ""
	}
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "https://") {
		if u, err := url.Parse(p); err == nil && u.Host != "" && len(p) <= maxLinkBytes {
			return p
		}
		return ""
	}
	return sitePath(p)
}

// maxBodyFacetBytes caps a body-key value kept as a facet: only a short label.
const maxBodyFacetBytes = 64

// bodyKeys are the attributes that hold an entry's body; not stored as facets
// unless the value is a short plain label (see keepBodyKey).
var bodyKeys = map[string]bool{"content": true, "body": true, "page_doc": true, "page_sections": true, "excerpt": true}

// keepBodyKey reports whether a body-key value is a short plain string (a
// label such as a style name), not rich text: at most 64 bytes, no '<', no
// line break. page_doc and page_sections are never kept.
func keepBodyKey(k string, v any) bool {
	if k == "page_doc" || k == "page_sections" {
		return false
	}
	s, ok := v.(string)
	return ok && s != "" && len(s) <= maxBodyFacetBytes && !strings.ContainsAny(s, "<\n\r")
}

// facetsFor keeps the small attributes of an entry for filters: not the body
// keys (unless a short plain label), and not a value whose encoding is over maxFacetBytes (such a value is
// dropped, not cut). The drop keys (the coordinate attributes) are never kept:
// a facet is readable by every filter, and an area entry must not leak its
// exact point. At most maxFacetKeys keys are kept, in name order.
func facetsFor(attrs map[string]any, drop ...string) map[string]any {
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		if (!bodyKeys[k] || keepBodyKey(k, attrs[k])) && !slices.Contains(drop, k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := map[string]any{}
	for _, k := range keys {
		if len(out) == maxFacetKeys {
			break
		}
		if raw, err := json.Marshal(attrs[k]); err == nil && len(raw) <= maxFacetBytes && len(k) <= maxFacetBytes {
			out[k] = attrs[k]
		}
	}
	return out
}

// summaryText is the short summary kept for the search text: a string
// attribute with control characters turned into spaces, capped at maxSummary.
func summaryText(v any) string {
	s, _ := v.(string)
	return capRunes(plainText(s, false), maxSummary)
}

func capRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// attrText returns a string attribute trimmed and capped, a number as decimal
// text, and "" for anything else.
func attrText(v any) string {
	switch x := v.(type) {
	case string:
		return capRunes(strings.TrimSpace(x), maxTextRunes)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return capRunes(x.String(), maxTextRunes)
	}
	return ""
}

func isTrue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true")
	}
	return false
}

// refID returns the id of an entry reference: the first string of an array, or
// a plain string.
func refID(v any) *string {
	if a, ok := v.([]any); ok {
		if len(a) == 0 {
			return nil
		}
		v = a[0]
	}
	if s, ok := v.(string); ok {
		if s = strings.TrimSpace(s); s != "" {
			return &s
		}
	}
	return nil
}

// coord returns a number or numeric string within [-lim, lim], else nil.
func coord(v any, lim float64) *float64 {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case json.Number:
		f, _ = x.Float64()
	case string:
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(x), 64); err != nil {
			return nil
		}
	default:
		return nil
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > lim {
		return nil
	}
	return &f
}

// timestamp returns an RFC 3339 time normalised to UTC, or nil.
func timestamp(s string) *string {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	out := t.UTC().Format(time.RFC3339Nano)
	return &out
}

var priceText = regexp.MustCompile(`^(\d{1,12})(?:\.(\d{1,2}))?$`)

// priceMinor converts a price in whole units to minor units (x 100). It takes
// a number, or text such as "425,000", " 1150.50" or a leading currency sign;
// at most 2 decimals, from 0 up to but not including 10^12 units, else nil.
func priceMinor(v any) *int64 {
	var text string
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x < 0 || x >= maxUnits {
			return nil
		}
		m := int64(math.Round(x * 100))
		return &m
	case json.Number:
		text = x.String()
	case string:
		text = x
	default:
		return nil
	}
	text = strings.NewReplacer(" ", "", ",", "").Replace(text)
	if r, n := utf8.DecodeRuneInString(text); n > 0 && !unicode.IsDigit(r) && r != '.' && r != '-' && r != '+' && !unicode.IsLetter(r) {
		text = text[n:]
	}
	m := priceText.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	units, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || units >= maxUnits {
		return nil
	}
	cents := int64(0)
	if m[2] != "" {
		frac, _ := strconv.ParseInt((m[2] + "0")[:2], 10, 64)
		cents = frac
	}
	out := units*100 + cents
	return &out
}

const upsertSQL = `INSERT INTO lst_entries AS le (entity_id, schema_slug, status, market, price_minor, currency, featured, area_id, contact_id, latitude, longitude, location_precision, published, facets, name, listed_at, version, path, photo, address_hash, refs, ancestors, search_text, ld, updated_at)
SELECT r.entity_id, r.schema_slug, r.status, r.market, r.price_minor, r.currency, r.featured, r.area_id, r.contact_id, r.latitude, r.longitude, r.location_precision, true, COALESCE(r.facets, '{}'::jsonb), r.name, COALESCE(r.listed_at, now()), r.version, COALESCE(r.path, ''), COALESCE(r.photo, ''), COALESCE(r.address_hash, ''), COALESCE(r.refs, '{}'), COALESCE(r.ancestors, '{}'), COALESCE(r.search_text, ''), r.ld, now()
FROM jsonb_to_recordset($1::jsonb) AS r(entity_id text, schema_slug text, status text, market text, price_minor bigint, currency text, featured boolean, area_id text, contact_id text, latitude double precision, longitude double precision, location_precision text, facets jsonb, name text, listed_at timestamptz, version integer, path text, photo text, address_hash text, refs text[], ancestors text[], search_text text, ld jsonb)
ON CONFLICT (entity_id) DO UPDATE SET
 previous_price_minor = CASE WHEN le.price_minor IS NOT NULL AND EXCLUDED.price_minor IS NOT NULL AND le.price_minor IS DISTINCT FROM EXCLUDED.price_minor THEN le.price_minor ELSE le.previous_price_minor END,
 price_changed_at = CASE WHEN le.price_minor IS NOT NULL AND EXCLUDED.price_minor IS NOT NULL AND le.price_minor IS DISTINCT FROM EXCLUDED.price_minor THEN now() ELSE le.price_changed_at END,
 previous_status = CASE WHEN le.status IS DISTINCT FROM EXCLUDED.status THEN le.status ELSE le.previous_status END,
 status_changed_at = CASE WHEN le.status IS DISTINCT FROM EXCLUDED.status THEN now() ELSE le.status_changed_at END,
 schema_slug = EXCLUDED.schema_slug, status = EXCLUDED.status, market = EXCLUDED.market, price_minor = EXCLUDED.price_minor, currency = EXCLUDED.currency,
 featured = EXCLUDED.featured, area_id = EXCLUDED.area_id, contact_id = EXCLUDED.contact_id, latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude,
 location_precision = EXCLUDED.location_precision, published = true, facets = EXCLUDED.facets, name = EXCLUDED.name,
 listed_at = le.listed_at, version = EXCLUDED.version, path = EXCLUDED.path, photo = EXCLUDED.photo, address_hash = EXCLUDED.address_hash,
 refs = EXCLUDED.refs, ancestors = EXCLUDED.ancestors, search_text = EXCLUDED.search_text, ld = EXCLUDED.ld, updated_at = now()
WHERE EXCLUDED.version >= le.version`

// upsertRows writes the rows in statements of at most maxChunkBytes of encoded
// rows each, so a page never goes over the host's request cap. The price
// history rule lives in the SQL (no read then write): previous_price_minor and
// price_changed_at change only when the stored and the new price are both set
// and differ. A row whose version is older than the stored one changes nothing.
func upsertRows(rows []entryRow) error {
	if len(rows) == 0 {
		return nil
	}
	chunk := []byte{'['}
	wrote := false
	// A chunk that committed before a later one failed still changed the index.
	defer func() {
		if wrote {
			bumpIndexVersion()
		}
	}()
	flush := func() error {
		if len(chunk) == 1 {
			return nil
		}
		chunk = append(chunk, ']')
		err := dbExec(upsertSQL, string(chunk))
		chunk = chunk[:1]
		wrote = wrote || err == nil
		return err
	}
	for _, r := range rows {
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if len(chunk) > 1 && len(chunk)+len(raw)+1 > maxChunkBytes {
			if err := flush(); err != nil {
				return err
			}
		}
		if len(chunk) > 1 {
			chunk = append(chunk, ',')
		}
		chunk = append(chunk, raw...)
	}
	return flush()
}

// deleteRow removes the row of an entry, if any.
func deleteRow(id string) error {
	err := dbExec(`DELETE FROM lst_entries WHERE entity_id = $1`, id)
	if err == nil {
		bumpIndexVersion()
	}
	return err
}
