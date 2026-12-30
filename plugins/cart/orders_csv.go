package main

import (
	"bytes"
	"encoding/csv"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

const (
	maxCSVRows = 5000
	// maxOrdersCSVBytes is the largest JSON-encoded orders file: the wasm memory of one
	// instance (24 MiB) traps near 1.5 MB of CSV (builder, answer copy, JSON encode).
	maxOrdersCSVBytes = 1280 << 10
	// noLimit is the byte limit of a file whose size csvAnswer checks on the encoded body.
	noLimit  = math.MaxInt32
	csvBatch = 500
	csvBOM   = "\xEF\xBB\xBF"
)

// csvCell neutralises a text cell a spreadsheet would run as a formula: one
// that starts with = + - @ or a tab, carriage return or line feed gets a
// leading quote (a phone number's leading + is exported as '+44...). Money and
// counts are written as they are.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

// csvHeader is the export: what the owner needs to pack, post and do the
// books. No payment id, session id or token is in it, and no card data (the
// shop never has any).
var csvHeader = []string{"number", "created_utc", "status", "method", "name", "email", "phone",
	"address_line1", "address_line2", "city", "state", "postal_code", "country", "items",
	"subtotal", "discount", "delivery", "tax", "total", "refunded", "currency", "note", "region", "address_check"}

// csvOrder is one order of the export. Items is "SKU x2; SKU2 x1" (the name
// when a line has no SKU).
type csvOrder struct {
	ID           int64     `json:"id"`
	Number       int64     `json:"number"`
	Created      time.Time `json:"created"`
	Status       string    `json:"status"`
	Method       string    `json:"method"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	Phone        string    `json:"phone"`
	Line1        string    `json:"line1"`
	Line2        string    `json:"line2"`
	City         string    `json:"city"`
	State        string    `json:"state"`
	Postal       string    `json:"postal"`
	Country      string    `json:"country"`
	Items        string    `json:"items"`
	Subtotal     int64     `json:"subtotal"`
	Discount     int64     `json:"discount"`
	Delivery     int64     `json:"delivery"`
	Tax          int64     `json:"tax"`
	Total        int64     `json:"total"`
	Refunded     int64     `json:"refunded"`
	Currency     string    `json:"currency"`
	Note         string    `json:"note"`
	Region       string    `json:"region"`
	AddressCheck bool      `json:"address_check"`
}

// csvRecord is one order as a CSV record.
func csvRecord(prefix string, r csvOrder) []string {
	check := "no"
	if r.AddressCheck {
		check = "yes"
	}
	return []string{
		csvCell(orderRef(prefix, r.Number)), r.Created.UTC().Format(time.RFC3339), csvCell(r.Status), csvCell(r.Method),
		csvCell(r.Name), csvCell(r.Email), csvCell(r.Phone),
		csvCell(r.Line1), csvCell(r.Line2), csvCell(r.City), csvCell(r.State), csvCell(r.Postal), csvCell(r.Country),
		csvCell(r.Items),
		cartmath.Decimal(r.Subtotal, r.Currency), cartmath.Decimal(r.Discount, r.Currency), cartmath.Decimal(r.Delivery, r.Currency), cartmath.Decimal(r.Tax, r.Currency),
		cartmath.Decimal(r.Total, r.Currency), cartmath.Decimal(r.Refunded, r.Currency), csvCell(r.Currency),
		csvCell(r.Note), csvCell(r.Region), check,
	}
}

// ordersCSV renders the BOM, the header and the rows. It reports false when
// the file would pass maxBytes. Text cells go through csvCell; money is
// written with the order's currency exponent.
func ordersCSV(prefix string, rows []csvOrder, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(csvHeader); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		rec := csvRecord(prefix, r)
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

// csvSelectSQL is the head of a batch of orders after the id in $1; csvTailSQL
// ends it. A caller adds its conditions between them.
const csvSelectSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'number', x.number, 'created', x.created_at, 'status', x.status,
  'method', x.method, 'name', COALESCE(x.name, ''), 'email', COALESCE(x.email, ''), 'phone', COALESCE(x.phone, ''),
  'line1', COALESCE(x.ship_line1, ''), 'line2', COALESCE(x.ship_line2, ''), 'city', COALESCE(x.ship_city, ''),
  'state', COALESCE(x.ship_state, ''), 'postal', COALESCE(x.ship_postal_code, ''), 'country', COALESCE(x.ship_country, ''),
  'items', x.items, 'subtotal', x.items_total, 'discount', x.discount_total, 'delivery', x.shipping_total, 'tax', x.tax_included, 'total', x.total,
  'refunded', x.refunded_amount, 'currency', x.currency, 'note', x.note, 'region', x.region,
  'address_check', x.address_check) ORDER BY x.id), '[]'::jsonb)
FROM (SELECT o.*, COALESCE((SELECT string_agg(COALESCE(NULLIF(l.sku, ''), l.name) || ' x' || l.qty, '; ' ORDER BY l.pos)
    FROM order_lines l WHERE l.order_id = o.id), '') AS items
  FROM orders o WHERE o.id > $1::bigint`

const csvTailSQL = ` ORDER BY o.id LIMIT ` + csvBatchText + `) x`

// csvFilterSQL is the All tab's search ($2..$8, see sqlTabAll).
const csvFilterSQL = `
    AND ($2::bigint IS NULL OR o.number = $2::bigint)
    AND ($3::text IS NULL OR lower(COALESCE(o.email, '')) LIKE $3::text || '%' ESCAPE '\' OR lower(COALESCE(o.name, '')) LIKE $3::text || '%' ESCAPE '\')
    AND ($4::timestamptz IS NULL OR o.created_at >= $4::timestamptz)
    AND ($5::timestamptz IS NULL OR o.created_at < $5::timestamptz)
    AND ($6::text IS NULL OR o.status = $6::text)
    AND ($7::text IS NULL OR o.tags @> jsonb_build_array($7::text))
    AND ($8::text IS NULL OR lower(o.discount_code) = lower($8::text))`

// sqlOrdersCSV is a batch of numbered orders after the id in $1, narrowed by
// the All tab's search in $2..$8.
const sqlOrdersCSV = csvSelectSQL + ` AND o.number IS NOT NULL` + csvFilterSQL + csvTailSQL

const csvBatchText = "500"

const (
	// csvStartBytes is the first size of the export buffer.
	csvStartBytes = 64 << 10
	tooManyOrders = "Too many orders for one file (5000 at most). Search the All tab by date or status, then export again."
)

// serveOrdersCSV answers GET /admin/orders.csv (owner) as a file the download
// bridge can save. It takes the All tab's search (q, from, to, status, tag, code)
// and exports the orders it finds. A list that does not fit is refused with 413, as a cut file
// would look complete.
func serveOrdersCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	freeInstanceMemory()
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	fl, _, ok := parseOrderFilter(r, f.OrderPrefix)
	if !ok {
		return failReply(http.StatusBadRequest, "bad request")
	}
	// Each batch is written into the file and dropped, so the export holds the
	// file and one batch, never the whole list.
	var b strings.Builder
	b.Grow(csvStartBytes)
	b.WriteString(csvBOM)
	w := csv.NewWriter(&b)
	if err := w.Write(csvHeader); err != nil {
		return unavailable()
	}
	w.Flush()
	encoded := 2 + jsonEscapedLen(b.String())
	var after int64
	rows := 0
	for {
		var batch []csvOrder
		if err := dbJSON(sqlOrdersCSV, &batch, after, fl.number, fl.prefix, fl.from, fl.to, fl.status, fl.tag, fl.code); err != nil {
			return unavailable()
		}
		start := b.Len()
		for _, o := range batch {
			if err := w.Write(csvRecord(f.OrderPrefix, o)); err != nil {
				return unavailable()
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return unavailable()
		}
		rows += len(batch)
		encoded += jsonEscapedLen(b.String()[start:]) // a batch ends on a record, never inside a rune
		switch {
		case rows > maxCSVRows, encoded > maxOrdersCSVBytes:
			return failReply(http.StatusRequestEntityTooLarge, tooManyOrders)
		}
		if len(batch) < csvBatch {
			break
		}
		after = batch[len(batch)-1].ID
	}
	return csvAnswer("orders.csv", b.String(), tooManyOrders)
}

// maxAnswerBytes is the largest JSON-encoded body a CSV answer may have: the 4 MiB
// output cap is measured on the whole encoded answer, so the file leaves a margin.
const maxAnswerBytes = 4<<20 - 64<<10

// csvAnswer is a CSV download answer, or a 413 with the text tooBig when the
// JSON-encoded body would not fit. A file is never cut short.
func csvAnswer(filename, body, tooBig string) sdk.HTTPResponse {
	if 2+jsonEscapedLen(body) > maxAnswerBytes {
		return failReply(http.StatusRequestEntityTooLarge, tooBig)
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="` + filename + `"`,
		"Cache-Control":       "no-store",
	}}
}

func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many orders for one file")
}
