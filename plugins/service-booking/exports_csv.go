package main

import (
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The exports hold no sealed field: no note, no test note, no opened value.

var clientsCSVHead = []string{"id", "name", "email", "phone", "marketing_opt_in", "visits", "no_shows", "last_visit", "created"}

// clientsCSVSQL reads one batch of clients after id $1.
const clientsCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'name', x.name, 'email', x.email, 'phone', x.phone,
  'marketing_opt_in', x.marketing_opt_in, 'visits', x.visits, 'no_shows', x.no_show_count, 'last_visit', x.last_visit_at,
  'created', x.created_at) ORDER BY x.id), '[]'::jsonb)
FROM (SELECT c.*, (SELECT count(*) FROM sbk_bookings b WHERE b.client_id = c.id AND b.status = 'done' AND b.parent_booking_id IS NULL) AS visits
  FROM sbk_clients c WHERE c.id > $1::bigint ORDER BY c.id LIMIT 500) x`

type csvClient struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Email          string  `json:"email"`
	Phone          string  `json:"phone"`
	MarketingOptIn bool    `json:"marketing_opt_in"`
	Visits         int     `json:"visits"`
	NoShows        int     `json:"no_shows"`
	LastVisit      *string `json:"last_visit"`
	Created        string  `json:"created"`
}

// localDate is the site-local YYYY-MM-DD of an RFC 3339 instant, "" when none.
func localDate(instant *string, loc *time.Location) string {
	if instant == nil {
		return ""
	}
	t, err := time.Parse(time.RFC3339, *instant)
	if err != nil {
		return ""
	}
	return t.In(loc).Format(dateLayout)
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// serveClientsCSV is GET /admin/exports/clients.csv (owner only), shown by the
// page as a copyable address. The export is audited before the file is built;
// if the audit cannot be written, nothing is exported.
func serveClientsCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	set := loadSettings()
	if err := deskAudit(r.User.Role, actExportClients, nil, nil); err != nil {
		return unavailable()
	}
	clients, tooMany, err := csvFetch(clientsCSVSQL, func(c csvClient) int64 { return c.ID })
	if err != nil {
		return unavailable()
	}
	if tooMany {
		return csvTooLarge()
	}
	rows := make([][]string, 0, len(clients))
	for _, c := range clients {
		created := c.Created
		rows = append(rows, []string{strconv.FormatInt(c.ID, 10), csvCell(c.Name), csvCell(c.Email), csvCell(c.Phone), yesNo(c.MarketingOptIn),
			strconv.Itoa(c.Visits), strconv.Itoa(c.NoShows), localDate(c.LastVisit, set.Loc), localDate(&created, set.Loc)})
	}
	body, fits, err := renderCSV(clientsCSVHead, rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	return csvReply("clients-"+now().In(set.Loc).Format(dateLayout)+".csv", body)
}

var bookingsCSVHead = []string{"ref", "date", "start", "end", "status", "source", "client", "services", "person", "total", "paid",
	"currency", "payment_mode"}

// bookingsCSVSQL reads one batch of treatments (not test visits, holds or
// expired holds) that start in [$1, $2), after id $3.
const bookingsCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', b.id, 'ref', b.ref, 'starts_at', b.starts_at, 'ends_at', b.ends_at,
  'status', b.status, 'source', b.source, 'client', COALESCE(NULLIF(b.guest_name, ''), cl.name, ''),
  'services', COALESCE((SELECT string_agg(sv.name, ' + ' ORDER BY i.position) FROM sbk_booking_items i
     JOIN sbk_services sv ON sv.service_id = i.service_id WHERE i.booking_id = b.id), ''),
  'person', COALESCE((SELECT p.name FROM sbk_staff p WHERE p.id = b.staff_id), ''),
  'total_cents', b.total_cents, 'paid_cents', b.paid_cents, 'currency', b.currency, 'payment_mode', b.payment_mode) ORDER BY b.id), '[]'::jsonb)
FROM (SELECT * FROM sbk_bookings WHERE id > $3::bigint AND parent_booking_id IS NULL AND status NOT IN ('held', 'expired')
  AND starts_at >= $1::timestamptz AND starts_at < $2::timestamptz ORDER BY id LIMIT 500) b
LEFT JOIN sbk_clients cl ON cl.id = b.client_id`

type csvBooking struct {
	ID          int64  `json:"id"`
	Ref         string `json:"ref"`
	StartsAt    string `json:"starts_at"`
	EndsAt      string `json:"ends_at"`
	Status      string `json:"status"`
	Source      string `json:"source"`
	Client      string `json:"client"`
	Services    string `json:"services"`
	Person      string `json:"person"`
	TotalCents  int64  `json:"total_cents"`
	PaidCents   int64  `json:"paid_cents"`
	Currency    string `json:"currency"`
	PaymentMode string `json:"payment_mode"`
}

// csvRange reads the optional from and to dates (site-local, inclusive) as
// instants [from, to). Without them the range is open: the year 2000 to 2101.
func csvRange(r sdk.HTTPRequest, loc *time.Location) (from, to time.Time, msg string) {
	from, to = localInstant(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), 0, loc), localInstant(time.Date(2101, 1, 1, 0, 0, 0, 0, time.UTC), 0, loc)
	if v := queryValue(r, "from"); v != "" {
		d, ok := parseDate(v)
		if !ok {
			return from, to, "from is YYYY-MM-DD"
		}
		from = localInstant(d, 0, loc)
	}
	if v := queryValue(r, "to"); v != "" {
		d, ok := parseDate(v)
		if !ok {
			return from, to, "to is YYYY-MM-DD"
		}
		to = localInstant(d, 1440, loc)
	}
	if !from.Before(to) {
		return from, to, "from is after to"
	}
	return from, to, ""
}

// serveBookingsCSV is GET /admin/exports/bookings.csv?from=&to= (owner only).
// Money is written with the booking's currency exponent. A list that does not
// fit is refused with 413, never cut.
func serveBookingsCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	set := loadSettings()
	from, to, msg := csvRange(r, set.Loc)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if err := deskAudit(r.User.Role, actExportBookings, nil, nil); err != nil {
		return unavailable()
	}
	list, tooMany, err := csvFetch(bookingsCSVSQL, func(b csvBooking) int64 { return b.ID },
		from.UTC().Format(instantLayout), to.UTC().Format(instantLayout))
	if err != nil {
		return unavailable()
	}
	if tooMany {
		return csvTooLarge()
	}
	rows := make([][]string, 0, len(list))
	for _, b := range list {
		s, e := localInstantText(b.StartsAt, set.Loc), localInstantText(b.EndsAt, set.Loc)
		rows = append(rows, []string{csvCell(b.Ref), s.date, s.clock, e.clock, csvCell(b.Status), csvCell(b.Source), csvCell(b.Client),
			csvCell(b.Services), csvCell(b.Person), decimalAmount(b.TotalCents, b.Currency), decimalAmount(b.PaidCents, b.Currency),
			csvCell(b.Currency), csvCell(b.PaymentMode)})
	}
	body, fits, err := renderCSV(bookingsCSVHead, rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	return csvReply("bookings-"+now().In(set.Loc).Format(dateLayout)+".csv", body)
}

type localParts struct{ date, clock string }

// localInstantText splits an RFC 3339 instant into its site-local date and clock.
func localInstantText(instant string, loc *time.Location) localParts {
	t, err := time.Parse(time.RFC3339, instant)
	if err != nil {
		return localParts{}
	}
	l := t.In(loc)
	return localParts{l.Format(dateLayout), l.Format("15:04")}
}
