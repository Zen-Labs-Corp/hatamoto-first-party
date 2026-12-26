package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the wasm module has no zoneinfo files
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxQuoteLines        = 50
	maxQuoteBody         = 64 << 10
	maxDescRunes         = 200
	maxUnitRunes         = 20
	dateLayout           = "2006-01-02"
	msgTooManyForMinimum = "Too many lines to add the minimum spend line."
	msgQuoteChanged      = "The quote changed. Reload and try again."
	msgNeedEmail         = "Add the customer's email before sending the quote."
	msgNeedQuotePage     = "Add the /quote page to the site before sending."
	msgTooLarge          = "The quote total is too large."
)

// siteToday is today's date (YYYY-MM-DD) in the site time zone.
func siteToday() string {
	loc, err := time.LoadLocation(siteZone())
	if err != nil {
		loc = time.UTC
	}
	return time.Now().In(loc).Format(dateLayout)
}

// siteTitle is the site title, "" when the host cannot tell.
func siteTitle() string {
	var info sdk.SiteInfo
	if callHost(sdk.FnSiteInfo, struct{}{}, &info) != nil {
		return ""
	}
	return info.Title
}

// resolveDeposit is the deposit rule of a draft: its override where set, the
// settings otherwise.
func resolveDeposit(d *quoteVersion, s settings) depositRule {
	dep := depositRule{Rule: s.DepositRule, Percent: s.DepositPercent, FixedMinor: s.DepositFixedMinor}
	if d == nil {
		return dep
	}
	if d.DepositRule != "" {
		dep.Rule = d.DepositRule
	}
	if d.DepositPercent != nil {
		dep.Percent = *d.DepositPercent
	}
	if d.DepositFixedMinor != nil {
		dep.FixedMinor = *d.DepositFixedMinor
	}
	return dep
}

func moneyLines(lines []quoteLine) []moneyLine {
	out := make([]moneyLine, len(lines))
	for i, l := range lines {
		out[i] = moneyLine{QtyH: l.QtyH, UnitPriceMinor: l.UnitPriceMinor, Optional: l.Optional, Ticked: l.Ticked}
	}
	return out
}

// draftTotals computes the totals of a draft from the current settings.
func draftTotals(d *quoteVersion, s settings) (totals, error) {
	return computeTotals(moneyLines(d.Lines), s.TaxRateBP, s.PricesIncludeTax, resolveDeposit(d, s))
}

// sendBlocker is the plain reason a quote cannot be sent now, "" when it can.
// The /quote page check comes later, as it needs a host call.
func sendBlocker(q *quoteRow, s settings, today string) string {
	if strings.TrimSpace(q.CustomerEmail) == "" {
		return msgNeedEmail
	}
	if q.RequestStatus != "new" && q.RequestStatus != "quoted" {
		_, msg := canMove(q.RequestStatus, "quoted", true, "")
		return msg
	}
	if q.Draft == nil {
		if q.RequestStatus == "quoted" && q.Latest != nil {
			if q.Latest.ValidUntil != "" && q.Latest.ValidUntil < today {
				return "This quote has expired. Edit it to send a new version."
			}
			return ""
		}
		return "Nothing to send yet."
	}
	if len(q.Draft.Lines) == 0 {
		return "Add at least one line before sending the quote."
	}
	t, err := draftTotals(q.Draft, s)
	if err != nil {
		return msgTooLarge
	}
	if t.TotalMinor < 0 {
		return "The quote total cannot be negative."
	}
	if q.Draft.ValidUntil != "" && q.Draft.ValidUntil < today {
		return "The valid-until date is in the past."
	}
	return ""
}

// totalsReply is totals as the editor shows them.
func totalsReply(t totals) map[string]any {
	return map[string]any{
		"subtotal_minor": t.SubtotalMinor, "tax_minor": t.TaxMinor, "total_minor": t.TotalMinor,
		"deposit_minor": t.DepositMinor, "extras_minor": t.ExtrasMinor,
	}
}

// fillLineTotals sets the reply-only total of each line.
func fillLineTotals(lines []quoteLine) {
	for i, l := range lines {
		lines[i].LineTotalMinor, _ = lineTotal(moneyLine{QtyH: l.QtyH, UnitPriceMinor: l.UnitPriceMinor})
	}
}

// quoteReply is the editor document of GET /admin/quotes/{id}. Totals are the
// server's: the page does no maths.
func quoteReply(q *quoteRow, s settings) map[string]any {
	if q.Latest != nil {
		fillLineTotals(q.Latest.Lines)
	}
	reply := map[string]any{
		"ok": true, "id": q.ID, "ref": q.Ref, "request_id": q.RequestID, "request_status": q.RequestStatus,
		"customer": map[string]any{"name": q.CustomerName, "email": q.CustomerEmail},
		"currency": s.Currency, "sent": q.Sent, "latest": q.Latest,
		"mailed_at": q.MailedAt, "mailed_version": q.MailedVersion, "draft": nil, "min_total_minor": q.MinTotalMinor,
		"defaults": map[string]any{
			"tax_rate_bp": s.TaxRateBP, "prices_include_tax": s.PricesIncludeTax, "deposit_rule": s.DepositRule,
			"deposit_percent": s.DepositPercent, "deposit_fixed_minor": s.DepositFixedMinor, "valid_days": s.ValidDays,
		},
	}
	if q.Sent == nil {
		reply["sent"] = []sentSummary{}
	}
	if d := q.Draft; d != nil {
		if d.Lines == nil {
			d.Lines = []quoteLine{}
		}
		fillLineTotals(d.Lines)
		draft := map[string]any{
			"version": d.Version, "rev": d.Rev, "valid_until": d.ValidUntil, "lines": d.Lines,
			"deposit": map[string]any{"rule": d.DepositRule, "percent": d.DepositPercent, "fixed_minor": d.DepositFixedMinor},
			"totals":  nil,
		}
		if t, err := draftTotals(d, s); err == nil {
			draft["totals"] = totalsReply(t)
		}
		reply["draft"] = draft
	}
	reason := sendBlocker(q, s, siteToday())
	reply["can_send"] = map[string]any{"ok": reason == "", "reason": reason}
	return reply
}

// serveQuoteCreate is POST /admin/requests/{id}/quote: the quote of a request,
// made once.
func serveQuoteCreate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	rid, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var cur string
	if err := dbJSON(statusReadSQL, &cur, rid); err != nil {
		return unavailable()
	}
	if cur == "" {
		return notFound()
	}
	if cur == "done" || cur == "lost" {
		return failReply(http.StatusConflict, "A "+cur+" request cannot get a quote.")
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	id, err := createQuote(rid, s.QuotePrefix)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": id})
}

// serveQuote is GET /admin/quotes/{id}.
func serveQuote(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	return quoteDocument(id)
}

func quoteDocument(id int64) sdk.HTTPResponse { return quoteDocumentWith(id, nil) }

// quoteDocumentWith is quoteDocument plus extra keys on the reply.
func quoteDocumentWith(id int64, extra map[string]any) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	q, err := loadQuote(id)
	if err != nil {
		return unavailable()
	}
	if q == nil {
		return notFound()
	}
	reply := quoteReply(q, s)
	for k, v := range extra {
		reply[k] = v
	}
	return jsonReply(http.StatusOK, reply)
}

// validateDraft checks and tidies a draft; msg is a plain sentence, empty when fine.
func validateDraft(d *draftInput, today string) (msg string) {
	if len(d.Lines) < 1 || len(d.Lines) > maxQuoteLines {
		return "A quote needs 1 to 50 lines."
	}
	for i := range d.Lines {
		l := &d.Lines[i]
		l.Description = strings.TrimSpace(l.Description)
		l.Unit = strings.TrimSpace(l.Unit)
		switch {
		case l.Description == "" || utf8.RuneCountInString(l.Description) > maxDescRunes:
			return "Each line needs a description of up to 200 characters."
		case utf8.RuneCountInString(l.Unit) > maxUnitRunes:
			return "A unit can have up to 20 characters."
		case l.QtyH < 1 || l.QtyH > maxQtyH:
			return "Check the quantity of each line."
		case l.UnitPriceMinor > maxUnitPriceMinor || l.UnitPriceMinor < -maxUnitPriceMinor:
			return "Check the price of each line."
		case l.Ticked && !l.Optional:
			return "Only an optional line can be ticked."
		}
	}
	if d.ValidUntil != "" {
		if t, err := time.Parse(dateLayout, d.ValidUntil); err != nil || t.Format(dateLayout) != d.ValidUntil {
			return "Check the valid-until date."
		} else if d.ValidUntil < today {
			return "The valid-until date is in the past."
		}
	}
	dep := d.Deposit
	switch dep.Rule {
	case "", "none", "fixed", "percent":
	default:
		return "Check the deposit."
	}
	if dep.Percent != nil && (*dep.Percent < 0 || *dep.Percent > 100) || dep.FixedMinor != nil && (*dep.FixedMinor < 0 || *dep.FixedMinor > maxAmountMinor) {
		return "Check the deposit."
	}
	return ""
}

// serveQuoteSave is POST /admin/quotes/{id}: the whole draft, at the revision
// the editor loaded (0 when the last version is sent and this starts the next).
func serveQuoteSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var body struct {
		Rev int `json:"rev"`
		draftInput
	}
	if msg := decodeBodyMax(r, &body, maxQuoteBody); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if body.Rev < 0 {
		return failReply(http.StatusBadRequest, "bad request")
	}
	if msg := validateDraft(&body.draftInput, siteToday()); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	var minimum int64
	if err := dbJSON(quoteMinimumSQL, &minimum, id); err != nil {
		return unavailable()
	}
	if minimum > 0 {
		if body.Lines, err = withMinimumSpend(body.Lines, minimum); err != nil {
			return failReply(http.StatusBadRequest, msgTooManyForMinimum)
		}
	}
	candidate := &quoteVersion{Lines: body.Lines, DepositRule: body.Deposit.Rule, DepositPercent: body.Deposit.Percent, DepositFixedMinor: body.Deposit.FixedMinor}
	if _, err := draftTotals(candidate, s); err != nil {
		return failReply(http.StatusBadRequest, msgTooLarge)
	}
	saved, err := saveDraft(id, body.Rev, body.draftInput)
	if err != nil {
		return unavailable()
	}
	if !saved {
		q, err := loadQuote(id)
		if err != nil {
			return unavailable()
		}
		if q == nil {
			return notFound()
		}
		return failReply(http.StatusConflict, msgQuoteChanged)
	}
	return quoteDocument(id)
}

// serveQuoteSend is POST /admin/quotes/{id}/send. A draft is frozen as the
// next version and mailed; with no draft the latest sent version is mailed
// again. Every send mints a new token and the old link stops working. The
// token is never returned or logged.
func serveQuoteSend(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var body struct {
		Rev  int       `json:"rev"`
		Hold *sendHold `json:"hold"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	q, err := loadQuote(id)
	if err != nil {
		return unavailable()
	}
	if q == nil {
		return notFound()
	}
	today := siteToday()
	if msg := sendBlocker(q, s, today); msg != "" {
		return failReply(http.StatusConflict, msg)
	}
	if q.Draft != nil && q.Draft.Rev != body.Rev {
		return failReply(http.StatusConflict, msgQuoteChanged)
	}
	origin := siteOrigin()
	if origin == "" {
		return failReply(http.StatusConflict, msgNeedQuotePage)
	}
	token := newToken()
	version, validUntil := 0, ""
	var older []string // open sessions of earlier versions, closed once the mail is out
	if q.Draft != nil {
		args, err := freezeFor(q, s, today, r.User.ID, token)
		if err != nil {
			return failReply(http.StatusBadRequest, msgTooLarge)
		}
		frozen, err := freezeDraft(args)
		if err != nil {
			return unavailable()
		}
		if !frozen {
			return failReply(http.StatusConflict, msgQuoteChanged)
		}
		version, validUntil = args.Version.Version, args.ValidUntil
		older = olderSessions(id, version)
	} else {
		reset, err := setToken(id, hashToken(token))
		if err != nil {
			return unavailable()
		}
		if !reset {
			return failReply(http.StatusConflict, msgQuoteChanged)
		}
		version, validUntil = q.Latest.Version, q.Latest.ValidUntil
	}
	hold := holdOnSend(s, q, version, body.Hold)
	until, _ := time.Parse(dateLayout, validUntil)
	subject, text, htmlBody := quoteMail(q.Ref, q.CustomerName, origin, token, until, siteTitle())
	mailErr := sendQuoteMail(q.CustomerEmail, subject, text, htmlBody)
	expireSessions(s, older, newDeadline(expireBudget))
	if err := mailErr; err != nil {
		logf("warn", "quote mail failed for version %d", version)
		return failReply(http.StatusServiceUnavailable, "The quote is saved as sent (version "+strconv.Itoa(version)+
			") but the email did not go out: "+mailErrorText(err)+". Press Send again to retry.")
	}
	if err := markMailed(id, version); err != nil {
		logf("warn", "quote mailed flag not saved for version %d", version)
	}
	reply := map[string]any{"ok": true, "version": version, "ref": q.Ref}
	if hold != "" {
		reply["hold"] = hold
	}
	return jsonReply(http.StatusOK, reply)
}

// freezeFor builds what freezing the draft of q writes: the resolved terms and
// amounts, the version hash and the token hash.
func freezeFor(q *quoteRow, s settings, today, by, token string) (freezeArgs, error) {
	d := q.Draft
	dep := resolveDeposit(d, s)
	t, err := draftTotals(d, s)
	if err != nil {
		return freezeArgs{}, err
	}
	validUntil := d.ValidUntil
	if validUntil == "" {
		base, _ := time.Parse(dateLayout, today)
		validUntil = base.AddDate(0, 0, s.ValidDays).Format(dateLayout)
	}
	lines := make([]frozenLine, len(d.Lines))
	for i, l := range d.Lines {
		lines[i] = frozenLine{Description: l.Description, QtyH: l.QtyH, Unit: l.Unit, UnitPriceMinor: l.UnitPriceMinor, Optional: l.Optional, Ticked: l.Ticked}
	}
	v := frozenVersion{
		Ref: q.Ref, Version: d.Version, Currency: s.Currency, Lines: lines, TaxRateBP: s.TaxRateBP,
		PricesIncludeTax: s.PricesIncludeTax, DepositRule: dep.Rule, DepositPercent: dep.Percent,
		DepositFixedMinor: dep.FixedMinor, ValidUntil: validUntil, Terms: s.QuoteTerms, Notice: s.CancellationNotice,
		SubtotalMinor: t.SubtotalMinor, TaxMinor: t.TaxMinor, TotalMinor: t.TotalMinor, DepositMinor: t.DepositMinor,
	}
	return freezeArgs{
		QuoteID: q.ID, Rev: d.Rev, RequestStatus: q.RequestStatus, SentBy: capRunes(by, 64), ValidUntil: validUntil,
		Version: v, Hash: versionHash(v), TokenHash: hashToken(token),
	}, nil
}
