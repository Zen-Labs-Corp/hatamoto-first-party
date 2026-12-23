package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

const bookingDetailSQL = `SELECT (SELECT jsonb_build_object('id', b.id, 'ref', b.ref, 'status', b.status, 'source', b.source,
   'starts_at', b.starts_at, 'ends_at', b.ends_at, 'payment_mode', b.payment_mode, 'deposit_cents', b.deposit_cents,
   'paid_cents', b.paid_cents, 'total_cents', b.total_cents, 'currency', b.currency,
   'mode', b.mode, 'location', b.location, 'address', b.address, 'postcode', b.postcode, 'access_notes', b.access_notes,
   'window_starts_at', b.window_starts_at, 'window_ends_at', b.window_ends_at,
   'staff', (SELECT jsonb_build_object('id', p.id, 'name', p.name) FROM sbk_staff p WHERE p.id = b.staff_id),
   'client', (SELECT jsonb_build_object('id', c.id, 'name', c.name, 'email', c.email, 'phone', c.phone,
       'no_show_count', c.no_show_count) FROM sbk_clients c WHERE c.id = b.client_id),
   'items', COALESCE((SELECT jsonb_agg(jsonb_build_object('position', bi.position, 'kind', bi.kind, 'service_id', bi.service_id,
       'service_name', sv.name, 'staff_id', bi.staff_id, 'staff_name', p.name, 'resource_id', bi.resource_id,
       'resource_name', r.name, 'starts_at', bi.starts_at, 'ends_at', bi.ends_at, 'price_cents', bi.price_cents)
       ORDER BY bi.position)
     FROM sbk_booking_items bi JOIN sbk_services sv ON sv.service_id = bi.service_id JOIN sbk_staff p ON p.id = bi.staff_id
       LEFT JOIN sbk_resources r ON r.id = bi.resource_id WHERE bi.booking_id = b.id), '[]'::jsonb))
  FROM sbk_bookings b WHERE b.id = $1)`

type bookingItemView struct {
	Position     int     `json:"position"`
	Kind         string  `json:"kind"`
	ServiceID    string  `json:"service_id"`
	ServiceName  string  `json:"service_name"`
	StaffID      int64   `json:"staff_id"`
	StaffName    string  `json:"staff_name"`
	ResourceID   *int64  `json:"resource_id"`
	ResourceName *string `json:"resource_name"`
	StartsAt     string  `json:"starts_at"`
	EndsAt       string  `json:"ends_at"`
	PriceCents   int64   `json:"price_cents"`
	Start        string  `json:"start"`
	End          string  `json:"end"`
}

type bookingView struct {
	ID          int64  `json:"id"`
	Ref         string `json:"ref"`
	Status      string `json:"status"`
	Source      string `json:"source"`
	StartsAt    string `json:"starts_at"`
	EndsAt      string `json:"ends_at"`
	Date        string `json:"date"`
	Start       string `json:"start"`
	End         string `json:"end"`
	PaymentMode string `json:"payment_mode"`
	Deposit     int64  `json:"deposit_cents"`
	Paid        int64  `json:"paid_cents"`
	Total       int64  `json:"total_cents"`
	Currency    string `json:"currency"`
	// The visit: Location is at_business or at_customer; Window is "8am to 12pm"
	// when the booking has an arrival window.
	Location       string  `json:"location"`
	Mode           string  `json:"mode"` // in_person or video; never the link
	Address        string  `json:"address"`
	Postcode       string  `json:"postcode"`
	AccessNotes    string  `json:"access_notes"`
	WindowStartsAt *string `json:"window_starts_at"`
	WindowEndsAt   *string `json:"window_ends_at"`
	Window         string  `json:"window,omitempty"`
	Staff          *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"staff"`
	Client *struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Email       string `json:"email"`
		Phone       string `json:"phone"`
		NoShowCount int    `json:"no_show_count"`
	} `json:"client"`
	Items []bookingItemView `json:"items"`
}

// localClock is the local "HH:MM" of an RFC 3339 instant; "" when unreadable.
func localClock(v string, loc *time.Location) string {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return ""
	}
	return t.In(loc).Format("15:04")
}

// serveBookingGet is GET /admin/bookings/{id} for owner and editor: the view
// the desk needs to call the client back, with the client's contact.
func serveBookingGet(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusBadRequest, "pick a booking")
	}
	var b *bookingView
	if err := dbJSON(bookingDetailSQL, &b, id); err != nil {
		return unavailable()
	}
	if b == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	loc := loadSettings().Loc
	if s, err := time.Parse(time.RFC3339, b.StartsAt); err == nil {
		b.Date = s.In(loc).Format(dateLayout)
	}
	if b.WindowStartsAt != nil && b.WindowEndsAt != nil {
		ws, err1 := time.Parse(time.RFC3339, *b.WindowStartsAt)
		we, err2 := time.Parse(time.RFC3339, *b.WindowEndsAt)
		if err1 == nil && err2 == nil {
			b.Window = windowText(ws, we, loc)
		}
	}
	b.Start, b.End = localClock(b.StartsAt, loc), localClock(b.EndsAt, loc)
	if b.Items == nil {
		b.Items = []bookingItemView{}
	}
	for i := range b.Items {
		b.Items[i].Start, b.Items[i].End = localClock(b.Items[i].StartsAt, loc), localClock(b.Items[i].EndsAt, loc)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "booking": b})
}
