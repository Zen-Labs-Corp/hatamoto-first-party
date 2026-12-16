package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	giftsPageSize = 50
	maxCSVBytes   = 700 << 10 // well under the answer cap of a plugin call
	maxCSVRows    = 10000
	csvBatch      = 500
	csvBOM        = "\xEF\xBB\xBF"
	dateInput     = "2006-01-02"
)

var giftStatuses = map[string]bool{"pending": true, "paid": true, "failed": true, "expired": true, "refunded": true}

func isOwner(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// summarySQL sums paid gifts minus what was refunded since $1 (the UTC day)
// and $2 (the UTC month), in the currency $3. Gifts in another currency are
// left out, so the figures never mix units.
const summarySQL = `SELECT jsonb_build_object(
  'today', COALESCE(sum(amount_minor - refunded_minor) FILTER (WHERE paid_at >= $1::timestamptz), 0),
  'month', COALESCE(sum(amount_minor - refunded_minor), 0),
  'paid_today', count(*) FILTER (WHERE paid_at >= $1::timestamptz),
  'paid_month', count(*))
FROM gifts WHERE status IN ('paid', 'refunded') AND currency = $3 AND paid_at >= $2::timestamptz`

// byDesignationSQL totals the gifts since $1 (the UTC month) per designation,
// in the currency $2, for the 20 biggest. The label is the newest snapshot.
const byDesignationSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('label', x.label, 'gifts', x.n, 'total', x.total) ORDER BY x.total DESC), '[]'::jsonb)
FROM (SELECT (array_agg(designation_label ORDER BY id DESC))[1] AS label, count(*) AS n, sum(amount_minor - refunded_minor) AS total
 FROM gifts WHERE status IN ('paid', 'refunded') AND currency = $2::text AND paid_at >= $1::timestamptz
 GROUP BY designation_kind, designation_ref ORDER BY total DESC LIMIT 20) x`

const (
	destPageSize = 100
	destMaxPages = 2
	destMaxItems = 100
)

// byDesignation is the month's gifts per designation, formatted. A database
// error is logged and leaves the list empty.
func byDesignation(s settings, month time.Time) []map[string]any {
	var rows []struct {
		Label string `json:"label"`
		Gifts int    `json:"gifts"`
		Total int64  `json:"total"`
	}
	out := []map[string]any{}
	if err := dbJSON(byDesignationSQL, &rows, month.Format(time.RFC3339), s.Currency); err != nil {
		logWarn("by designation failed: " + hostCode(err))
		return out
	}
	for _, r := range rows {
		out = append(out, map[string]any{"label": r.Label, "gifts": r.Gifts, "total": formatAmount(r.Total, s.Currency)})
	}
	return out
}

// destinations lists where an offline gift can go: every fund (where most
// needed first, for = "fund:<slug>"), then the published entries that may take
// gifts (for = the entry path), at most destMaxItems of them. A host error
// leaves the funds only.
func destinations(s settings) []map[string]string {
	out := []map[string]string{}
	for _, f := range s.funds() {
		out = append(out, map[string]string{"for": "fund:" + f.Slug, "label": f.Label})
	}
	schemas := s.DesignationTypes
	if len(schemas) == 0 {
		schemas = []string{""}
	}
	n := 0
	for _, schema := range schemas {
		cursor := ""
		for range destMaxPages {
			args := map[string]any{"status": "published", "limit": destPageSize}
			if schema != "" {
				args["schema_slug"] = schema
			}
			if cursor != "" {
				args["cursor"] = cursor
			}
			var res struct {
				Items      []entryDTO `json:"items"`
				NextCursor *string    `json:"next_cursor"`
			}
			if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
				logWarn("destinations failed: " + hostCode(err))
				return out
			}
			for _, e := range res.Items {
				label := capRunes(plainText(e.Name), 120)
				if n >= destMaxItems || label == "" || !entryPathOK(e.Path) || !entryAllowed(s, e) {
					continue
				}
				out = append(out, map[string]string{"for": e.Path, "label": label})
				n++
			}
			if res.NextCursor == nil || *res.NextCursor == "" {
				break
			}
			cursor = *res.NextCursor
		}
	}
	return out
}

// serveSummary is GET /admin/summary: today's and this month's totals.
func serveSummary(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, ok := loadSettings()
	if !ok {
		return unavailable()
	}
	t := now().UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	month := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	var sums struct {
		Today     int64 `json:"today"`
		Month     int64 `json:"month"`
		PaidToday int   `json:"paid_today"`
		PaidMonth int   `json:"paid_month"`
	}
	if err := dbJSON(summarySQL, &sums, day.Format(time.RFC3339), month.Format(time.RFC3339), s.Currency); err != nil {
		logWarn("summary failed: " + hostCode(err))
		return unavailable()
	}
	out := map[string]any{
		"currency":       s.Currency,
		"today":          formatAmount(sums.Today, s.Currency),
		"month":          formatAmount(sums.Month, s.Currency),
		"month_name":     t.Month().String(),
		"paid_today":     sums.PaidToday,
		"paid_month":     sums.PaidMonth,
		"can_export":     isOwner(r.User),
		"by_designation": byDesignation(s, month),
		"destinations":   destinations(s),
	}
	if siteOrigin() == "" {
		out["site_address_missing"] = true
	}
	if isOwner(r.User) && s.giftAidOn() {
		var ga struct {
			Total int64 `json:"total"`
		}
		since := t.AddDate(-4, 0, 0).Format(time.RFC3339)
		if err := dbJSON(giftAidClaimSQL, &ga, since); err != nil {
			logWarn("giftaid sum failed: " + hostCode(err)) // the summary still answers
		} else {
			out["giftaid_claim"] = formatAmount(ga.Total/4, "GBP")
			out["giftaid_csv"] = "/admin/giftaid.csv"
		}
	}
	return jsonReply(http.StatusOK, out)
}

// giftsSQL lists one page of gifts, newest id first. $1 and $2 are the
// inclusive date bounds (NULL for none), $3 the status and $4 the designation
// ("" for any), $5 the paging id (0 for the first page) and $6 the row count.
// The email is never selected.
const giftsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'when', x.at, 'first_name', x.first_name,
  'last_name', x.last_name, 'amount_minor', x.amount_minor, 'currency', x.currency,
  'to', x.designation_label, 'status', x.status, 'method', x.method) ORDER BY x.id DESC), '[]'::jsonb)
FROM (SELECT g.*, COALESCE(g.paid_at, g.created_at) AS at FROM gifts g
  WHERE ($1::timestamptz IS NULL OR COALESCE(g.paid_at, g.created_at) >= $1::timestamptz)
    AND ($2::timestamptz IS NULL OR COALESCE(g.paid_at, g.created_at) < $2::timestamptz)
    AND ($3::text = '' OR g.status = $3::text)
    AND ($4::text = '' OR g.designation_ref = $4::text)
    AND ($5::bigint = 0 OR g.id < $5::bigint)
  ORDER BY g.id DESC LIMIT $6::int) x`

type giftRow struct {
	ID          int64     `json:"id"`
	When        time.Time `json:"when"`
	FirstName   string    `json:"first_name"`
	LastName    string    `json:"last_name"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	To          string    `json:"to"`
	Status      string    `json:"status"`
	Method      string    `json:"method"`
}

func (g giftRow) donorName() string {
	return giftView{FirstName: g.FirstName, LastName: g.LastName}.donorName()
}

// parseDay reads an optional YYYY-MM-DD value as a UTC midnight.
func parseDay(v string) (any, bool) {
	if v == "" {
		return nil, true
	}
	d, err := time.Parse(dateInput, v)
	if err != nil {
		return nil, false
	}
	return d, true
}

func queryValue(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}

// serveGifts is GET /admin/gifts: one page of gifts without any email.
func serveGifts(r sdk.HTTPRequest) sdk.HTTPResponse {
	from, okFrom := parseDay(queryValue(r, "from"))
	to, okTo := parseDay(queryValue(r, "to"))
	if !okFrom || !okTo {
		return failReply(http.StatusBadRequest, "dates are YYYY-MM-DD")
	}
	if d, ok := to.(time.Time); ok {
		to = d.AddDate(0, 0, 1).Format(time.RFC3339)
	}
	if d, ok := from.(time.Time); ok {
		from = d.Format(time.RFC3339)
	}
	status := queryValue(r, "status")
	if status != "" && !giftStatuses[status] {
		return failReply(http.StatusBadRequest, "unknown status")
	}
	designation := queryValue(r, "designation")
	if len(designation) > 300 {
		return failReply(http.StatusBadRequest, "designation is too long")
	}
	var before int64
	if v := queryValue(r, "before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			return failReply(http.StatusBadRequest, "before is a gift id")
		}
		before = n
	}
	var rows []giftRow
	if err := dbJSON(giftsSQL, &rows, from, to, status, designation, before, giftsPageSize+1); err != nil {
		logWarn("gifts failed: " + hostCode(err))
		return unavailable()
	}
	var next any
	if len(rows) > giftsPageSize {
		rows = rows[:giftsPageSize]
		next = rows[len(rows)-1].ID
	}
	gifts := make([]map[string]any, 0, len(rows))
	for _, g := range rows {
		gifts = append(gifts, map[string]any{
			"id":     g.ID,
			"when":   g.When.UTC().Format("2006-01-02 15:04"),
			"name":   g.donorName(),
			"amount": formatAmount(g.AmountMinor, g.Currency),
			"to":     g.To,
			"status": g.Status,
			"method": g.Method,
		})
	}
	return jsonReply(http.StatusOK, map[string]any{"gifts": gifts, "next_before": next})
}

// csvCell neutralises a text cell a spreadsheet would run as a formula: one
// that starts with = + - @ or a tab, carriage return or line feed gets a
// leading quote. Money and counts are written as they are.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

var giftsCSVHead = []string{"Date (UTC)", "Gift reference", "First name", "Last name", "Email", "Marketing consent",
	"Amount", "Currency", "To", "Status", "Refunded", "In memory of"}

type csvGift struct {
	ID            int64     `json:"id"`
	When          time.Time `json:"when"`
	FirstName     string    `json:"first_name"`
	LastName      string    `json:"last_name"`
	Email         string    `json:"email"`
	Marketing     bool      `json:"marketing"`
	AmountMinor   int64     `json:"amount_minor"`
	Currency      string    `json:"currency"`
	To            string    `json:"to"`
	Status        string    `json:"status"`
	RefundedMinor int64     `json:"refunded_minor"`
	Tribute       string    `json:"tribute"`
}

// giftsCSV renders the BOM, the header and the rows. It reports false when the
// file would pass maxBytes.
func giftsCSV(rows []csvGift, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(giftsCSVHead); err != nil {
		return "", false, err
	}
	for _, g := range rows {
		consent := "No"
		if g.Marketing {
			consent = "Yes"
		}
		rec := []string{
			g.When.UTC().Format(time.RFC3339), "G-" + strconv.FormatInt(g.ID, 10),
			csvCell(g.FirstName), csvCell(g.LastName), csvCell(g.Email), consent,
			decimalAmount(g.AmountMinor, g.Currency), csvCell(g.Currency), csvCell(g.To), csvCell(g.Status),
			decimalAmount(g.RefundedMinor, g.Currency), csvCell(g.Tribute),
		}
		if err := w.Write(rec); err != nil {
			return "", false, err
		}
		w.Flush()
		if buf.Len() > maxBytes {
			return "", false, w.Error()
		}
	}
	w.Flush()
	return buf.String(), true, w.Error()
}

// giftsCSVSQL returns up to 500 gifts with an id above $1, oldest first.
const giftsCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'when', x.at, 'first_name', x.first_name,
  'last_name', x.last_name, 'email', COALESCE(x.email, ''), 'marketing', x.marketing_consent,
  'amount_minor', x.amount_minor, 'currency', x.currency, 'to', x.designation_label, 'status', x.status,
  'refunded_minor', x.refunded_minor, 'tribute', x.tribute_name) ORDER BY x.id), '[]'::jsonb)
FROM (SELECT g.*, COALESCE(g.paid_at, g.created_at) AS at, d.email
  FROM gifts g LEFT JOIN donors d ON d.id = g.donor_id
  WHERE g.id > $1::bigint ORDER BY g.id LIMIT 500) x`

// serveGiftsCSV is GET /admin/gifts.csv (owner only), shown by the page as a
// copyable address. A list that does not fit is refused with 413: a cut file
// would look complete.
func serveGiftsCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	var rows []csvGift
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []csvGift
		if err := dbJSON(giftsCSVSQL, &batch, after); err != nil {
			logWarn("csv failed: " + hostCode(err))
			return unavailable()
		}
		rows = append(rows, batch...)
		if len(batch) < csvBatch {
			break
		}
	}
	if len(rows) > maxCSVRows {
		return csvTooLarge()
	}
	body, fits, err := giftsCSV(rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="gifts.csv"`,
		"Cache-Control":       "no-store",
	}}
}

func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many gifts for one file")
}
