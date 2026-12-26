package main

import (
	"fmt"
	"slices"
)

// extra is a paid add-on of a stay. CapPerNight nil means no limit. Left is
// the free count on the tightest night of the stay, -1 when there is no limit.
type extra struct {
	ID          int64  `json:"id"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Unit        string `json:"unit"` // stay, night, guest, guest_night
	PriceCents  int64  `json:"price_cents"`
	CapPerNight *int   `json:"cap_per_night"`
	Left        int    `json:"left"`
}

// usedExtras is the quantity of extra e on night d: held and confirmed bookings
// that cover the night.
const usedExtras = `COALESCE((SELECT sum(be.qty) FROM stay_booking_extras be
      JOIN stay_bookings b ON b.id = be.booking_id
      WHERE be.extra_id = %s AND b.status IN ('held', 'confirmed', 'arrived')
        AND b.check_in <= d.night::date AND b.check_out > d.night::date), 0)`

// listExtrasSQL ($1 check-in, $2 check-out) lists the active extras with the
// free count on the tightest night of the stay. The booked quantities are
// summed once per extra and night of the stay, not once per extra and night in
// a correlated subquery.
const listExtrasSQL = `WITH d AS (
  SELECT g::date AS night FROM generate_series($1::date, $2::date - 1, interval '1 day') AS g
),
u AS (
  SELECT be.extra_id, d.night, sum(be.qty) AS q
  FROM stay_booking_extras be
  JOIN stay_bookings b ON b.id = be.booking_id
  JOIN d ON b.check_in <= d.night AND b.check_out > d.night
  WHERE b.status IN ('held', 'confirmed', 'arrived') AND b.check_in < $2::date AND b.check_out > $1::date
  GROUP BY be.extra_id, d.night
)
SELECT COALESCE(jsonb_agg(jsonb_build_object(
  'id', e.id, 'code', e.code, 'name', e.name, 'unit', e.unit, 'price_cents', e.price_cents,
  'cap_per_night', e.cap_per_night,
  'left', CASE WHEN e.cap_per_night IS NULL THEN -1 ELSE GREATEST(0, (
      SELECT min(e.cap_per_night - COALESCE(u.q, 0))
      FROM d LEFT JOIN u ON u.extra_id = e.id AND u.night = d.night)) END
) ORDER BY e.sort, e.id), '[]'::jsonb)
FROM (SELECT * FROM stay_extras WHERE active ORDER BY sort, id LIMIT 50) e`

// listExtras lists what a guest can add to the stay, with what is left.
func listExtras(q stayQuery) ([]extra, error) {
	var out []extra
	err := dbJSON(listExtrasSQL, &out, q.CheckIn, q.CheckOut)
	return out, err
}

// extrasCapCTE is the capacity gate of the hold statement, three CTEs for its
// WITH list: xlk locks the wanted extras in id order (two holds never wait on
// each other in a circle), xused counts each night, xok is one row with ok =
// no capped night would pass its cap with one more. idsArg, inArg and outArg
// are the numbers of the $n placeholders (bigint[] of ids, check-in, check-out).
//
// The count reads the statement's snapshot, so two holds that start at the same
// instant can both see the last unit free. The caller therefore recounts after
// its insert and withdraws a booking that went over (createBooking).
func extrasCapCTE(idsArg, inArg, outArg int) string {
	return fmt.Sprintf(`xlk AS (SELECT id, cap_per_night FROM stay_extras
    WHERE id = ANY($%[1]d::bigint[]) AND active ORDER BY id FOR UPDATE),
  xused AS (SELECT xlk.id, xlk.cap_per_night, %[4]s AS n
    FROM xlk CROSS JOIN generate_series($%[2]d::date, $%[3]d::date - 1, interval '1 day') AS d(night)),
  xok AS (SELECT NOT EXISTS (SELECT 1 FROM xused WHERE cap_per_night IS NOT NULL AND n + 1 > cap_per_night) AS ok)`,
		idsArg, inArg, outArg, fmt.Sprintf(usedExtras, "xlk.id"))
}

// priceExtras prices the chosen extras for the stay: per stay once, per night
// by the nights, per guest by adults and children, per guest night by both.
func priceExtras(sel []extra, q stayQuery) (lines []quoteLine, total int64) {
	days, _ := nights(q.CheckIn, q.CheckOut)
	n, guests := int64(len(days)), int64(q.Adults+q.Children)
	for _, e := range sel {
		c := e.PriceCents
		switch e.Unit {
		case "night":
			c *= n
		case "guest":
			c *= guests
		case "guest_night":
			c *= guests * n
		}
		lines = append(lines, quoteLine{Label: e.Name, Cents: c, Kind: "extra"})
		total += c
	}
	return lines, total
}

// withExtras adds the extra lines to a quote. Each is taxed on its own with
// taxOf, as the room and fees are, and the tax joins the quote's tax. Prices
// that exclude tax raise the total by that tax too. q is not changed.
func withExtras(q quoteResult, lines []quoteLine, s settings) quoteResult {
	if len(lines) == 0 {
		return q
	}
	var net, tax int64
	for _, l := range lines {
		net += l.Cents
		tax += taxOf(l.Cents, s.TaxPercent, s.PricesIncludeTax)
	}
	out := q
	out.Tax += tax
	out.Total += net
	if !s.PricesIncludeTax {
		out.Total += tax
	}
	// Room, discount and fee lines, the extras, the tax line, then the city tax lines.
	var head, rest []quoteLine
	for _, l := range q.Lines {
		switch l.Kind {
		case "room", "discount", "fee", "extra":
			head = append(head, l)
		case "tax_included", "tax_added":
		default:
			rest = append(rest, l)
		}
	}
	out.Lines = slices.Concat(head, lines)
	if out.Tax > 0 {
		kind := "tax_added"
		if s.PricesIncludeTax {
			kind = "tax_included"
		}
		out.Lines = append(out.Lines, quoteLine{Label: "Tax", Cents: out.Tax, Kind: kind})
	}
	out.Lines = slices.Concat(out.Lines, rest)
	return out
}
