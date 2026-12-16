package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// liabilitySQL is what the venue still owes: the balance of every active,
// unexpired money card plus the purchase price of every active, unexpired
// experience card that has its use left. Pending, void, spent and expired
// cards count nothing.
const liabilitySQL = `SELECT jsonb_build_object('cents', COALESCE(SUM(CASE WHEN kind = 'money' THEN balance_cents ELSE amount_cents END), 0))
FROM tb_gift_cards WHERE state = 'active' AND valid_until > now() AND (kind = 'money' OR uses_left = 1)`

// giftListSQL lists the newest $1 cards. $2 narrows to a card whose code
// ends in it or whose recipient's name contains it (case-insensitive, no
// wildcards); $3 keeps cards that are not paid yet. The code column is the
// last four characters only, never the code, and no buyer data is selected.
const giftListSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY r.created_at DESC, r.id DESC), '[]'::jsonb) FROM (
  SELECT id, code_tail AS tail, COALESCE(recipient_name, '') AS recipient, kind, experience_name AS experience, party,
    amount_cents AS amount, CASE WHEN kind = 'money' THEN balance_cents ELSE 0 END AS balance, uses_left AS uses, currency, valid_until, send_at,
    COALESCE(paid_at, created_at) AS issued, created_at,
    CASE WHEN state = 'void' THEN 'void'
      WHEN state = 'pending' THEN 'pending'
      WHEN sent_at IS NULL AND send_at > now() THEN 'scheduled'
      WHEN valid_until <= now() THEN 'expired'
      WHEN (kind = 'money' AND balance_cents = 0) OR (kind = 'experience' AND uses_left = 0) THEN 'spent'
      ELSE 'active' END AS state
  FROM tb_gift_cards
  WHERE ($3::boolean OR state <> 'pending')
    AND ($2::text = '' OR code_tail = upper($2::text) OR position(lower($2::text) in lower(COALESCE(recipient_name, ''))) > 0)
  ORDER BY created_at DESC, id DESC LIMIT $1::int) r`

const (
	giftListDefault = 200
	giftExportMax   = 10000
)

// giftRow is one card of the staff list.
type giftRow struct {
	ID         int64      `json:"id"`
	Tail       string     `json:"tail"`
	To         string     `json:"recipient"`
	Kind       string     `json:"kind"`
	Experience string     `json:"experience"`
	Party      int        `json:"party"`
	Amount     int64      `json:"amount"`
	Left       int64      `json:"balance"`
	Uses       int        `json:"uses"`
	Currency   string     `json:"currency"`
	State      string     `json:"state"` // pending, scheduled, active, spent, expired, void
	ValidUntil *time.Time `json:"valid_until"`
	SendAt     *time.Time `json:"send_at"`
	Issued     *time.Time `json:"issued"`
}

// giftList returns the newest cards, narrowed by q; withPending keeps the
// ones not paid yet.
func giftList(limit int, q string, withPending bool) ([]giftRow, error) {
	if limit < 1 || limit > giftExportMax {
		limit = giftListDefault
	}
	var rows []giftRow
	if err := dbJSON(giftListSQL, &rows, limit, strings.TrimSpace(q), withPending); err != nil {
		return nil, err
	}
	return rows, nil
}

// liability is the outstanding value of all gift cards in minor units.
func liability() (int64, error) {
	var r struct {
		Cents int64 `json:"cents"`
	}
	if err := dbJSON(liabilitySQL, &r); err != nil {
		return 0, err
	}
	return r.Cents, nil
}

// csvCell neutralises a spreadsheet formula: a cell starting with = + - @ tab
// or CR gets a leading apostrophe.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func csvTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// giftCSV is the export of the rows: code (last four characters only), to,
// kind, value, left, valid_until, state, issued. cur is used for rows that
// carry no currency. No buyer or recipient address is exported.
func giftCSV(rows []giftRow, cur string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"code", "to", "kind", "value", "left", "valid_until", "state", "issued"})
	for _, r := range rows {
		c := r.Currency
		if c == "" {
			c = cur
		}
		value, left := decimalAmount(r.Amount, c), decimalAmount(r.Left, c)
		if r.Kind == "experience" {
			value = fmt.Sprintf("%s for %d", r.Experience, r.Party)
			left = strconv.Itoa(r.Uses) + " use"
			if r.Uses != 1 {
				left += "s"
			}
		}
		_ = w.Write([]string{
			csvCell("..." + r.Tail), csvCell(r.To), r.Kind, csvCell(value), left,
			csvTime(r.ValidUntil), r.State, csvTime(r.Issued),
		})
	}
	w.Flush()
	return buf.Bytes()
}
