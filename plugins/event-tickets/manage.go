package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// manageTokRe is the shape of a manage token: 32 random bytes as 64 hex
// characters. It is unlike the signed `<32 hex>.<32 hex>` tokens, so neither
// parses as the other.
var manageTokRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// newManageToken makes a manage token and the hash that is stored for it. The
// clear token exists only in the mail that carries it.
func newManageToken() (tok, hash string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	tok = hex.EncodeToString(b[:])
	return tok, manageHash(tok), nil
}

// manageHash is what orders.manage_hash holds: the hex SHA-256 of the token.
func manageHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func managePath(tok string) string { return "/p/event-tickets/manage/" + tok }

func manageURL(origin, tok string) string { return origin + managePath(tok) }

func manageMAC(key []byte, action, hash, arg, ms string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("manage:" + action + ":" + hash + ":" + arg + ":" + ms))
	return hex.EncodeToString(m.Sum(nil))
}

// manageSig signs a confirm link: "<unix-ms>.<64 hex>", a MAC over the action,
// the token hash, the target and the issue time.
func manageSig(key []byte, action, hash, arg string, issued time.Time) string {
	ms := strconv.FormatInt(issued.UnixMilli(), 10)
	return ms + "." + manageMAC(key, action, hash, arg, ms)
}

// manageSigCheck verifies a confirm value. The state is "ok", "stale" (a valid
// MAC issued less than three seconds or more than an hour ago) or "bad". ms is
// the issue time of a value that is not bad.
func manageSigCheck(key []byte, action, hash, arg, sig string) (ms string, state string) {
	ms, mac, ok := strings.Cut(sig, ".")
	if !ok {
		return "", "bad"
	}
	got, err := hex.DecodeString(mac)
	want, _ := hex.DecodeString(manageMAC(key, action, hash, arg, ms))
	if err != nil || !hmac.Equal(got, want) {
		return "", "bad"
	}
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return "", "bad"
	}
	if age := now().Sub(time.UnixMilli(n)); age < tokenMinAge || age > tokenMaxAge {
		return ms, "stale"
	}
	return ms, "ok"
}

// managed is a live booking found by its manage token.
type managed struct {
	ID       int64           `json:"id"`
	SlotID   int64           `json:"slot_id"`
	EventID  string          `json:"event_id"`
	Status   string          `json:"status"`
	Provider string          `json:"provider"`
	PayCode  string          `json:"pay_code"`
	Ref      string          `json:"payment_ref"`
	Currency string          `json:"currency"`
	Total    int64           `json:"total_cents"`
	Refunded int64           `json:"refunded_cents"`
	Starts   time.Time       `json:"starts_at"` // zero when the booking has no start
	Tickets  []managedTicket `json:"tickets"`
	Places   int             `json:"places"`
	Count    int             `json:"count"`
	Whole    bool            `json:"whole"` // a ticket takes the whole time
}

type managedTicket struct {
	Code     string `json:"code"`
	TypeName string `json:"type_name"`
	TypeID   int64  `json:"type_id"`
	Places   int    `json:"places"`
}

// readManaged finds the live booking of a manage token hash. It is nil for
// every other state (unknown, pending, cancelled, refunded, anonymised), so
// callers cannot tell them apart.
func readManaged(hash string) (*managed, error) {
	var m *managed
	err := dbJSON(`SELECT coalesce((SELECT jsonb_build_object('id', o.id, 'slot_id', coalesce(o.slot_id, 0), 'event_id', o.event_id,
    'status', o.status, 'provider', coalesce(o.provider, ''), 'pay_code', coalesce(o.pay_code, ''), 'payment_ref', coalesce(o.payment_ref, ''),
    'currency', coalesce(o.currency, ''), 'total_cents', o.total_cents, 'refunded_cents', o.refunded_cents,
    'starts_at', coalesce(sl.starts_at, e.starts_at),
    'tickets', (SELECT coalesce(jsonb_agg(jsonb_build_object('code', a.code, 'type_name', `+ticketNameSQL+`, 'type_id', a.type_id, 'places', a.places) ORDER BY a.id), '[]'::jsonb)
                FROM attendees a JOIN ticket_types t ON t.id = a.type_id
                WHERE a.order_id = o.id AND a.status = 'active'),
    'places', (SELECT coalesce(sum(a.places), 0) FROM attendees a WHERE a.order_id = o.id AND a.status = 'active'),
    'count', (SELECT count(*) FROM attendees a WHERE a.order_id = o.id AND a.status = 'active'),
    'whole', (SELECT coalesce(bool_or(t.whole_slot), false) FROM attendees a JOIN ticket_types t ON t.id = a.type_id
                WHERE a.order_id = o.id AND a.status = 'active'))
FROM orders o LEFT JOIN slots sl ON sl.id = o.slot_id LEFT JOIN events e ON e.entity_id = o.event_id
WHERE o.manage_hash = $1 AND o.anonymised_at IS NULL AND o.status IN ('paid', 'confirmed')
  AND EXISTS (SELECT 1 FROM attendees a WHERE a.order_id = o.id AND a.status = 'active')), 'null'::jsonb)`, &m, hash)
	return m, err
}
