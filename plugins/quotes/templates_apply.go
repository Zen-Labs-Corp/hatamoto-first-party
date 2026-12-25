package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// applySourceSQL is what the request and the hold of a quote say about the
	// date, the space and the units.
	applySourceSQL = `SELECT COALESCE((SELECT jsonb_build_object('units', r.units, 'asked_date', to_char(r.asked_date, 'YYYY-MM-DD'),
  'resource', r.resource, 'held_resource', q.date_resource, 'held_on', to_char(q.date_on, 'YYYY-MM-DD'))
  FROM quotes q JOIN requests r ON r.id = q.request_id WHERE q.id = $1::bigint), 'null'::jsonb)`

	templateByIDSQL = `SELECT COALESCE((SELECT ` + templateObjectSQL + ` FROM templates t WHERE t.id = $1::bigint), 'null'::jsonb)`

	upsertMinimumSQL = `INSERT INTO quote_minimums (quote_id, template_id, min_total_minor)
VALUES ($1::bigint, $2::bigint, $3::bigint)
ON CONFLICT (quote_id) DO UPDATE SET template_id = EXCLUDED.template_id,
  min_total_minor = EXCLUDED.min_total_minor, updated_at = now()`

	quoteMinimumSQL = `SELECT COALESCE((SELECT to_jsonb(min_total_minor) FROM quote_minimums WHERE quote_id = $1::bigint), '0'::jsonb)`
)

// applySource is the request side of an apply.
type applySource struct {
	Units        *int   `json:"units"`
	AskedDate    string `json:"asked_date"`
	Resource     string `json:"resource"`
	HeldResource string `json:"held_resource"`
	HeldOn       string `json:"held_on"`
}

// serveQuoteTemplate is POST /admin/quotes/{id}/template: the draft becomes
// the lines of a template, resolved with what the request and the calendar
// know, and the template's minimum spend is kept on the quote.
func serveQuoteTemplate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var body struct {
		TemplateID int64 `json:"template_id"`
		Rev        int   `json:"rev"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if body.Rev < 0 || body.TemplateID < 1 {
		return failReply(http.StatusBadRequest, "bad request")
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
	var t *quoteTemplate
	if err := dbJSON(templateByIDSQL, &t, body.TemplateID); err != nil {
		return unavailable()
	}
	if t == nil {
		return notFound()
	}
	var src *applySource
	if err := dbJSON(applySourceSQL, &src, id); err != nil {
		return unavailable()
	}
	if src == nil {
		return notFound()
	}
	in := applyInput{UnitsLabel: s.Dates.UnitsLabel}
	if src.Units != nil {
		in.Units = *src.Units
	}
	date, slug := src.HeldOn, src.HeldResource
	if date == "" {
		date = src.AskedDate
	}
	if slug == "" && src.Resource != "" && datesOn(s) {
		if rs, err := ensureResources(s); err == nil {
			if m, ok := matchResource(rs, src.Resource); ok {
				slug = m.Slug
			}
		}
	}
	if day, err := time.Parse(dateLayout, date); err == nil {
		in.DayGroup = groupOfWeekday(s.Dates.DayGroups, weekDays[(int(day.Weekday())+6)%7])
		if slug != "" && datesOn(s) {
			if book, err := loadPriceBook(s, date, date); err == nil {
				if p := priceFor(book, slug, date); p.Has && !p.Closed {
					in.DatePrice = &p.Amount
				}
			}
		}
	}
	res, err := applyTemplate(*t, in)
	if err != nil {
		return failReply(http.StatusBadRequest, msgTooManyForMinimum)
	}
	draft := draftInput{Lines: res.Lines}
	if d := q.Draft; d != nil {
		draft.ValidUntil = d.ValidUntil
		draft.Deposit = draftDeposit{Rule: d.DepositRule, Percent: d.DepositPercent, FixedMinor: d.DepositFixedMinor}
	}
	candidate := &quoteVersion{Lines: draft.Lines, DepositRule: draft.Deposit.Rule, DepositPercent: draft.Deposit.Percent, DepositFixedMinor: draft.Deposit.FixedMinor}
	if _, err := draftTotals(candidate, s); err != nil {
		return failReply(http.StatusBadRequest, msgTooLarge)
	}
	saved, err := saveDraft(id, body.Rev, draft)
	if err != nil {
		return unavailable()
	}
	if !saved {
		return failReply(http.StatusConflict, msgQuoteChanged)
	}
	if err := dbExec(upsertMinimumSQL, id, t.ID, res.MinTotalMinor); err != nil {
		return unavailable()
	}
	return quoteDocumentWith(id, map[string]any{"unpriced": res.Unpriced})
}
