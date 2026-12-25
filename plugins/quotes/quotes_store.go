package main

import (
	"encoding/json"
	"errors"
)

// The quote store. Sent versions are frozen: every write below is guarded by
// sent_at IS NULL, so a sent version and its lines are never touched again.
// Every statement is one host call.

const (
	// createQuoteSQL makes the quote and its first (empty) draft. It does
	// nothing when the request already has a quote.
	createQuoteSQL = `WITH q AS (
  INSERT INTO quotes (request_id, prefix)
  SELECT $1::bigint, $2::text WHERE NOT EXISTS (SELECT 1 FROM quotes WHERE request_id = $1::bigint)
  ON CONFLICT (request_id) DO NOTHING RETURNING id)
INSERT INTO quote_versions (quote_id, version, rev) SELECT id, 1, 1 FROM q`

	quoteIDByRequestSQL = `SELECT COALESCE((SELECT to_jsonb(id) FROM quotes WHERE request_id = $1::bigint), 'null'::jsonb)`

	// versionObjectSQL is one version of alias v as a jsonb object, lines included.
	versionObjectSQL = `jsonb_build_object(
    'version', v.version, 'rev', v.rev, 'sent_at', v.sent_at, 'sent_by', v.sent_by,
    'valid_until', to_char(v.valid_until, 'YYYY-MM-DD'),
    'deposit_rule', v.deposit_rule, 'deposit_percent', v.deposit_percent, 'deposit_fixed_minor', v.deposit_fixed_minor,
    'currency', v.currency, 'tax_rate_bp', v.tax_rate_bp, 'prices_include_tax', v.prices_include_tax,
    'terms', v.terms, 'notice', v.notice,
    'subtotal_minor', v.subtotal_minor, 'tax_minor', v.tax_minor, 'total_minor', v.total_minor, 'deposit_minor', v.deposit_minor,
    'hash', v.hash,
    'lines', COALESCE((SELECT jsonb_agg(jsonb_build_object('position', l.position, 'description', l.description,
      'qty_h', l.qty_h, 'unit', l.unit, 'unit_price_minor', l.unit_price_minor, 'optional', l.optional, 'ticked', l.ticked)
      ORDER BY l.position, l.id) FROM quote_lines l WHERE l.version_id = v.id), '[]'::jsonb))`

	// quoteSQL is the quote, its request status and customer, the draft, the
	// latest sent version and a summary of every sent version.
	quoteSQL = `SELECT COALESCE((SELECT jsonb_build_object(
  'id', q.id, 'ref', q.prefix || q.number, 'request_id', q.request_id, 'request_status', r.status,
  'customer_name', c.name, 'customer_email', c.email,
  'mailed_at', q.mailed_at, 'mailed_version', q.mailed_version,
  'min_total_minor', COALESCE((SELECT m.min_total_minor FROM quote_minimums m WHERE m.quote_id = q.id), 0),
  'draft', (SELECT ` + versionObjectSQL + ` FROM quote_versions v WHERE v.quote_id = q.id AND v.sent_at IS NULL),
  'latest', (SELECT ` + versionObjectSQL + ` FROM quote_versions v WHERE v.quote_id = q.id AND v.sent_at IS NOT NULL ORDER BY v.version DESC LIMIT 1),
  'sent', COALESCE((SELECT jsonb_agg(jsonb_build_object('version', s.version, 'sent_at', s.sent_at,
      'total_minor', s.total_minor, 'currency', s.currency, 'hash', s.hash) ORDER BY s.version DESC)
    FROM quote_versions s WHERE s.quote_id = q.id AND s.sent_at IS NOT NULL), '[]'::jsonb))
  FROM quotes q JOIN requests r ON r.id = q.request_id JOIN customers c ON c.id = r.customer_id
  WHERE q.id = $1::bigint), 'null'::jsonb)`

	// saveDraftSQL replaces the draft whole. $2 is the revision the editor
	// saw: 0 means "no draft yet" and starts the next version, which happens
	// only when no draft exists. A stale revision changes nothing.
	saveDraftSQL = `WITH d AS (
  SELECT id FROM quote_versions WHERE quote_id = $1::bigint AND sent_at IS NULL AND $2::int > 0 AND rev = $2::int),
nv AS (
  INSERT INTO quote_versions (quote_id, version, rev, valid_until, deposit_rule, deposit_percent, deposit_fixed_minor)
  SELECT q.id, COALESCE((SELECT max(version) FROM quote_versions WHERE quote_id = q.id), 0) + 1, 1,
    NULLIF($3::text, '')::date, $4::text, $5::int, $6::bigint
  FROM quotes q WHERE q.id = $1::bigint AND $2::int = 0
    AND NOT EXISTS (SELECT 1 FROM quote_versions WHERE quote_id = q.id AND sent_at IS NULL)
  RETURNING id),
u AS (
  UPDATE quote_versions v SET rev = v.rev + 1, valid_until = NULLIF($3::text, '')::date, deposit_rule = $4::text,
    deposit_percent = $5::int, deposit_fixed_minor = $6::bigint, updated_at = now()
  FROM d WHERE v.id = d.id AND v.sent_at IS NULL AND v.rev = $2::int RETURNING v.id),
del AS (
  DELETE FROM quote_lines WHERE version_id IN (SELECT id FROM u))
INSERT INTO quote_lines (version_id, position, description, qty_h, unit, unit_price_minor, optional, ticked)
SELECT t.id, l.position, l.description, l.qty_h, l.unit, l.unit_price_minor, l.optional, l.ticked
FROM (SELECT id FROM u UNION ALL SELECT id FROM nv) t
CROSS JOIN jsonb_to_recordset($7::text::jsonb) AS l(position int, description text, qty_h bigint, unit text,
  unit_price_minor bigint, optional boolean, ticked boolean)`

	// freezeSQL sends the draft: it freezes the version, sets the token hash,
	// moves the request to quoted and records the event, only while the draft
	// is still at revision $2 and the request is still in status $3. It
	// changes one row (the event) when it worked.
	freezeSQL = `WITH f AS (
  UPDATE quote_versions v SET sent_at = now(), sent_by = $4::text, valid_until = $5::text::date, currency = $6::text,
    tax_rate_bp = $7::int, prices_include_tax = $8::boolean, terms = $9::text, notice = $10::text,
    subtotal_minor = $11::bigint, tax_minor = $12::bigint, total_minor = $13::bigint, deposit_minor = $14::bigint,
    deposit_rule = $15::text, deposit_percent = $16::int, deposit_fixed_minor = $17::bigint, hash = $18::text,
    updated_at = now()
  FROM quotes q JOIN requests r ON r.id = q.request_id
  WHERE v.quote_id = $1::bigint AND q.id = v.quote_id AND v.sent_at IS NULL AND v.rev = $2::int AND r.status = $3::text
  RETURNING v.id),
t AS (
  UPDATE quotes SET token_hash = $19::text, token_at = now(), updated_at = now()
  WHERE id = $1::bigint AND EXISTS (SELECT 1 FROM f) RETURNING request_id),
m AS (
  UPDATE requests SET status = 'quoted', updated_at = now()
  WHERE id IN (SELECT request_id FROM t) AND status = $3::text RETURNING id)
INSERT INTO request_events (request_id, from_status, to_status, actor)
SELECT id, $3::text, 'quoted', $4::text FROM m`

	// sentVersionSQL is one sent version, lines included.
	sentVersionSQL = `SELECT COALESCE((SELECT ` + versionObjectSQL + ` FROM quote_versions v
  WHERE v.quote_id = $1::bigint AND v.version = $2::int AND v.sent_at IS NOT NULL), 'null'::jsonb)`

	// rotateTokenSQL replaces the token hash of a quote that has a sent version.
	rotateTokenSQL = `UPDATE quotes SET token_hash = $2::text, token_at = now(), updated_at = now()
WHERE id = $1::bigint AND EXISTS (SELECT 1 FROM quote_versions WHERE quote_id = $1::bigint AND sent_at IS NOT NULL)`

	markMailedSQL = `UPDATE quotes SET mailed_at = now(), mailed_version = $2::int, updated_at = now() WHERE id = $1::bigint`

	quoteByTokenSQL = `SELECT COALESCE((SELECT to_jsonb(id) FROM quotes WHERE token_hash = $1::text AND token_hash <> ''), 'null'::jsonb)`
)

// quoteLine is one line of a draft or sent version.
type quoteLine struct {
	Position       int    `json:"position"`
	Description    string `json:"description"`
	QtyH           int64  `json:"qty_h"`
	Unit           string `json:"unit"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
	Optional       bool   `json:"optional"`
	Ticked         bool   `json:"ticked"`
	// LineTotalMinor is filled for replies only: the editor does no maths.
	LineTotalMinor int64 `json:"line_total_minor"`
}

// quoteVersion is a draft (SentAt empty) or a sent version.
type quoteVersion struct {
	Version           int         `json:"version"`
	Rev               int         `json:"rev"`
	SentAt            string      `json:"sent_at"`
	SentBy            string      `json:"sent_by"`
	ValidUntil        string      `json:"valid_until"`
	DepositRule       string      `json:"deposit_rule"`
	DepositPercent    *int        `json:"deposit_percent"`
	DepositFixedMinor *int64      `json:"deposit_fixed_minor"`
	Currency          string      `json:"currency"`
	TaxRateBP         int         `json:"tax_rate_bp"`
	PricesIncludeTax  bool        `json:"prices_include_tax"`
	Terms             string      `json:"terms"`
	Notice            string      `json:"notice"`
	SubtotalMinor     int64       `json:"subtotal_minor"`
	TaxMinor          int64       `json:"tax_minor"`
	TotalMinor        int64       `json:"total_minor"`
	DepositMinor      int64       `json:"deposit_minor"`
	Hash              string      `json:"hash"`
	Lines             []quoteLine `json:"lines"`
}

// sentSummary is one row of the list of sent versions.
type sentSummary struct {
	Version    int    `json:"version"`
	SentAt     string `json:"sent_at"`
	TotalMinor int64  `json:"total_minor"`
	Currency   string `json:"currency"`
	Hash       string `json:"hash"`
}

// quoteRow is a quote with everything the admin editor and the send path need.
type quoteRow struct {
	ID            int64         `json:"id"`
	Ref           string        `json:"ref"`
	RequestID     int64         `json:"request_id"`
	RequestStatus string        `json:"request_status"`
	CustomerName  string        `json:"customer_name"`
	CustomerEmail string        `json:"customer_email"`
	MailedAt      string        `json:"mailed_at"`
	MailedVersion *int          `json:"mailed_version"`
	Draft         *quoteVersion `json:"draft"`
	Latest        *quoteVersion `json:"latest"`
	Sent          []sentSummary `json:"sent"`
	MinTotalMinor int64         `json:"min_total_minor"`
}

// draftDeposit is the deposit override of a draft: rule "" follows the settings.
type draftDeposit struct {
	Rule       string `json:"rule"`
	Percent    *int   `json:"percent"`
	FixedMinor *int64 `json:"fixed_minor"`
}

// draftInput is the whole editable draft.
type draftInput struct {
	ValidUntil string       `json:"valid_until"`
	Deposit    draftDeposit `json:"deposit"`
	Lines      []quoteLine  `json:"lines"`
}

// createQuote makes the quote of a request (once) and returns its id.
func createQuote(requestID int64, prefix string) (int64, error) {
	if _, err := dbExecN(createQuoteSQL, requestID, prefix); err != nil {
		return 0, err
	}
	var id *int64
	if err := dbJSON(quoteIDByRequestSQL, &id, requestID); err != nil {
		return 0, err
	}
	if id == nil {
		return 0, errors.New("quote was not created")
	}
	return *id, nil
}

// loadQuote returns nil when the quote does not exist.
func loadQuote(id int64) (*quoteRow, error) {
	var q *quoteRow
	if err := dbJSON(quoteSQL, &q, id); err != nil {
		return nil, err
	}
	return q, nil
}

// loadSentVersion returns nil when the quote has no sent version n.
func loadSentVersion(id int64, version int) (*quoteVersion, error) {
	var v *quoteVersion
	if err := dbJSON(sentVersionSQL, &v, id, version); err != nil {
		return nil, err
	}
	return v, nil
}

// saveDraft stores the draft. It returns false when nothing was saved: the
// revision is stale (or a draft exists when rev is 0).
func saveDraft(id int64, rev int, d draftInput) (bool, error) {
	lines := make([]quoteLine, len(d.Lines))
	for i, l := range d.Lines {
		l.Position = i
		lines[i] = l
	}
	raw, err := json.Marshal(lines)
	if err != nil {
		return false, err
	}
	n, err := dbExecN(saveDraftSQL, id, rev, d.ValidUntil, d.Deposit.Rule, d.Deposit.Percent, d.Deposit.FixedMinor, string(raw))
	return n > 0, err
}

// freezeArgs are the values a send writes into the draft it freezes.
type freezeArgs struct {
	QuoteID       int64
	Rev           int
	RequestStatus string
	SentBy        string
	ValidUntil    string
	Version       frozenVersion
	Hash          string
	TokenHash     string
}

// freezeDraft freezes the draft and moves the request. It returns false when
// the draft or the request status changed since they were read.
func freezeDraft(f freezeArgs) (bool, error) {
	v := f.Version
	n, err := dbExecN(freezeSQL, f.QuoteID, f.Rev, f.RequestStatus, f.SentBy, f.ValidUntil, v.Currency,
		v.TaxRateBP, v.PricesIncludeTax, v.Terms, v.Notice,
		v.SubtotalMinor, v.TaxMinor, v.TotalMinor, v.DepositMinor,
		v.DepositRule, v.DepositPercent, v.DepositFixedMinor, f.Hash, f.TokenHash)
	return n == 1, err
}

// setToken replaces the token hash; false when the quote has no sent version.
func setToken(id int64, hash string) (bool, error) {
	n, err := dbExecN(rotateTokenSQL, id, hash)
	return n == 1, err
}

func markMailed(id int64, version int) error {
	return dbExec(markMailedSQL, id, version)
}

// quoteByToken finds the quote a link token belongs to. A malformed token is
// not found without a database call.
func quoteByToken(token string) (int64, bool, error) {
	if !validTokenShape(token) {
		return 0, false, nil
	}
	var id *int64
	if err := dbJSON(quoteByTokenSQL, &id, hashToken(token)); err != nil {
		return 0, false, err
	}
	if id == nil {
		return 0, false, nil
	}
	return *id, true, nil
}
