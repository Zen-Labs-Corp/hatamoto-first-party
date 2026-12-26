package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"
)

// The customer side of the quote store. A customer never writes to a sent
// version or its lines: ticks live on the acceptance row, and every total is
// computed here from the frozen version and the stored ticks.

const (
	// clientQuoteSQL is what the customer page and the customer routes need:
	// the quote, its request status, the latest sent version, the acceptance of
	// that version and the newest payment session of the acceptance.
	clientQuoteSQL = `SELECT COALESCE((SELECT jsonb_build_object(
  'id', q.id, 'ref', q.prefix || q.number, 'request_status', r.status, 'lost_reason', r.lost_reason,
  'customer_name', c.name, 'customer_email', c.email, 'postcode', c.postcode, 'service', r.service,
  'mailed_at', q.mailed_at, 'event_date', q.date_on,
  'event_space', COALESCE((SELECT rc.name FROM resources_cache rc WHERE rc.slug = q.date_resource), q.date_resource, ''),
  'latest', (SELECT ` + versionObjectSQL + ` FROM quote_versions v WHERE v.quote_id = q.id AND v.sent_at IS NOT NULL ORDER BY v.version DESC LIMIT 1),
  'acceptance', (SELECT to_jsonb(a) FROM acceptances a WHERE a.quote_id = q.id AND a.version =
    (SELECT max(version) FROM quote_versions WHERE quote_id = q.id AND sent_at IS NOT NULL)),
  'payment', (SELECT to_jsonb(p) FROM payments p JOIN acceptances a ON a.id = p.acceptance_id
    WHERE a.quote_id = q.id AND a.version = (SELECT max(version) FROM quote_versions WHERE quote_id = q.id AND sent_at IS NOT NULL)
    ORDER BY p.attempt DESC LIMIT 1))
  FROM quotes q JOIN requests r ON r.id = q.request_id JOIN customers c ON c.id = r.customer_id
  WHERE q.id = $1::bigint), 'null'::jsonb)`

	// saveTicksSQL stores the customer's ticks on a draft acceptance of the
	// latest sent version. It changes nothing once the acceptance left draft,
	// when the version is no longer the latest or the request left quoted.
	saveTicksSQL = `INSERT INTO acceptances (quote_id, version, ticked, created_at, updated_at)
SELECT q.id, $2::int, $3::text::jsonb, $4::timestamptz, $4::timestamptz
FROM quotes q JOIN requests r ON r.id = q.request_id
WHERE q.id = $1::bigint AND r.status = 'quoted'
  AND $2::int = (SELECT max(version) FROM quote_versions WHERE quote_id = q.id AND sent_at IS NOT NULL)
ON CONFLICT (quote_id, version) DO UPDATE SET ticked = EXCLUDED.ticked, updated_at = EXCLUDED.updated_at
WHERE acceptances.state = 'draft'`
)

// acceptanceRow is the acceptance of a sent version; the tags are the columns.
type acceptanceRow struct {
	ID             int64  `json:"id"`
	Version        int    `json:"version"`
	State          string `json:"state"`
	Ticked         []int  `json:"ticked"`
	TypedName      string `json:"typed_name"`
	TermsTicked    bool   `json:"terms_ticked"`
	EarlyStart     bool   `json:"early_start"`
	EarlyStartText string `json:"early_start_text"`
	NoticeText     string `json:"notice_text"`
	VersionHash    string `json:"version_hash"`
	TotalMinor     int64  `json:"total_minor"`
	DepositMinor   int64  `json:"deposit_minor"`
	Currency       string `json:"currency"`
	AcceptedAt     string `json:"accepted_at"`
	PaidAt         string `json:"paid_at"`
}

// paymentRow is one Checkout session of an acceptance.
type paymentRow struct {
	ID          int64  `json:"id"`
	Attempt     int    `json:"attempt"`
	SessionID   string `json:"session_id"`
	CheckoutURL string `json:"checkout_url"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	ExpiresAt   string `json:"expires_at"`
	DateID      *int64 `json:"date_id"`
}

// clientQuote is a quote as its customer sees it.
type clientQuote struct {
	ID            int64          `json:"id"`
	Ref           string         `json:"ref"`
	RequestStatus string         `json:"request_status"`
	LostReason    string         `json:"lost_reason"`
	CustomerName  string         `json:"customer_name"`
	CustomerEmail string         `json:"customer_email"`
	Postcode      string         `json:"postcode"`
	Service       string         `json:"service"`
	MailedAt      string         `json:"mailed_at"`
	EventDate     string         `json:"event_date"`
	EventSpace    string         `json:"event_space"`
	Latest        *quoteVersion  `json:"latest"`
	Acceptance    *acceptanceRow `json:"acceptance"`
	Payment       *paymentRow    `json:"payment"`
	// Hold is the date hold of the request; attachHold fills it while dates are on.
	Hold *holdView `json:"-"`
}

// loadClient finds the quote a link token belongs to. Nil means no such quote
// or no sent version yet.
func loadClient(token string) (*clientQuote, error) {
	id, ok, err := quoteByToken(token)
	if err != nil || !ok {
		return nil, err
	}
	var cq *clientQuote
	if err := dbJSON(clientQuoteSQL, &cq, id); err != nil {
		return nil, err
	}
	if cq == nil || cq.Latest == nil {
		return nil, nil
	}
	return cq, nil
}

// cleanTicks keeps the posted positions that parse as numbers and belong to an
// optional line of v: once each, ascending.
func cleanTicks(v *quoteVersion, posted []string) []int {
	optional := map[int]bool{}
	for _, l := range v.Lines {
		if l.Optional {
			optional[l.Position] = true
		}
	}
	ticks := []int{}
	for _, s := range posted {
		p, err := strconv.Atoi(s)
		if err == nil && optional[p] && !slices.Contains(ticks, p) {
			ticks = append(ticks, p)
		}
	}
	slices.Sort(ticks)
	return ticks
}

// effectiveTicks are the ticked optional lines: the stored ticks when the
// customer has an acceptance row, the owner's defaults otherwise.
func effectiveTicks(v *quoteVersion, a *acceptanceRow) []int {
	if a != nil {
		return a.Ticked
	}
	ticks := []int{}
	for _, l := range v.Lines {
		if l.Optional && l.Ticked {
			ticks = append(ticks, l.Position)
		}
	}
	return ticks
}

// clientTotals computes the totals of a frozen version with the given ticks.
// It is the only source of the amounts a customer is charged or shown.
func clientTotals(v *quoteVersion, ticks []int) (totals, error) {
	lines := make([]moneyLine, len(v.Lines))
	for i, l := range v.Lines {
		lines[i] = moneyLine{QtyH: l.QtyH, UnitPriceMinor: l.UnitPriceMinor, Optional: l.Optional,
			Ticked: l.Optional && slices.Contains(ticks, l.Position)}
	}
	dep := depositRule{Rule: v.DepositRule}
	if dep.Rule == "" {
		dep.Rule = "none"
	}
	if v.DepositPercent != nil {
		dep.Percent = *v.DepositPercent
	}
	if v.DepositFixedMinor != nil {
		dep.FixedMinor = *v.DepositFixedMinor
	}
	return computeTotals(lines, v.TaxRateBP, v.PricesIncludeTax, dep)
}

// saveTicks stores the ticks on the draft acceptance of a version; false when
// nothing changed (not the latest version, not quoted, or already answered).
func saveTicks(quoteID int64, version int, ticks []int, at time.Time) (bool, error) {
	raw, err := json.Marshal(ticks)
	if err != nil {
		return false, err
	}
	n, err := dbExecN(saveTicksSQL, quoteID, version, string(raw), at)
	return n == 1, err
}
