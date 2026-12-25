package main

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Column caps, equal to the CHECK constraints of migration 001.
const (
	maxNameRunes     = 200
	maxEmailRunes    = 254
	maxPhoneRunes    = 40
	maxPostcodeRunes = 16
	maxServiceRunes  = 200
	maxMessageRunes  = 4000
	maxUrgencyRunes  = 100
	maxSourceRunes   = 512
	maxPhoneKey      = 20
	maxExtrasBytes   = 4096
	maxResourceRunes = 200
	maxBudgetRunes   = 200
	maxAskedUnits    = 100000
)

// intakeSQL stores one delivery in ONE statement, so a retry or a second
// delivery cannot leave half a request: dup finds an earlier delivery, found
// the customer by email (or by phone when there is no email), newc adds one
// when none matches, req inserts the request (the unique constraint turns a
// concurrent duplicate into a no-op), upd fills the customer's empty fields
// and the last insert records the "new" event. Every write depends on req or
// on dup being empty, so a duplicate writes nothing. A CTE cannot update a row
// inserted in the same statement, hence NOT IN newc.
const intakeSQL = `WITH dup AS (SELECT id FROM requests WHERE form_id = $1::text AND submission_id = $2::text),
found AS (SELECT id FROM customers WHERE ($6::text <> '' AND email_key = $6::text) OR ($6::text = '' AND $8::text <> '' AND phone_key = $8::text) ORDER BY id LIMIT 1),
newc AS (INSERT INTO customers (name, email, email_key, phone, phone_key, postcode)
  SELECT $4::text, $5::text, $6::text, $7::text, $8::text, $9::text
  WHERE NOT EXISTS (SELECT 1 FROM found) AND NOT EXISTS (SELECT 1 FROM dup) RETURNING id),
cust AS (SELECT id FROM found UNION ALL SELECT id FROM newc),
req AS (INSERT INTO requests (form_id, form_slug, submission_id, customer_id, service, message, urgency, extras, photo_count, consent, source_path, submitted_at, asked_date, units, resource, budget)
  SELECT $1::text, $3::text, $2::text, (SELECT id FROM cust LIMIT 1), $10::text, $11::text, $12::text, $13::text, $14::integer, $15::boolean, $16::text, $17::timestamptz,
  NULLIF($18::text, '')::date, NULLIF($19::integer, 0), $20::text, $21::text
  WHERE NOT EXISTS (SELECT 1 FROM dup) AND EXISTS (SELECT 1 FROM cust)
  ON CONFLICT ON CONSTRAINT requests_submission_key DO NOTHING RETURNING id, customer_id),
upd AS (UPDATE customers c SET
    name = CASE WHEN c.name = '' THEN $4::text ELSE c.name END,
    phone = CASE WHEN c.phone = '' THEN $7::text ELSE c.phone END,
    phone_key = CASE WHEN c.phone_key = '' THEN $8::text ELSE c.phone_key END,
    postcode = CASE WHEN $9::text <> '' THEN $9::text ELSE c.postcode END,
    email = CASE WHEN c.email = '' THEN $5::text ELSE c.email END,
    email_key = CASE WHEN c.email_key = '' THEN $6::text ELSE c.email_key END,
    last_request_at = now()
  FROM req WHERE c.id = req.customer_id AND c.id NOT IN (SELECT id FROM newc) RETURNING c.id)
INSERT INTO request_events (request_id, from_status, to_status, actor)
SELECT id, '', 'new', 'form' FROM req`

// now is the clock; tests replace it.
var now = time.Now

// intake is one form answer reduced to the columns of a request.
type intake struct {
	formID, formSlug, submissionID              string
	name, email, emailKey, phone, phoneKey      string
	postcode, service, message, urgency, extras string
	sourcePath                                  string
	consent                                     bool
	photos                                      int
	submittedAt                                 time.Time
	askedDate, resource, budget                 string // askedDate "" stores NULL
	units                                       int    // 0 stores NULL
}

// args lists the statement parameters in $1..$21 order.
func (in intake) args() []any {
	return []any{
		in.formID, in.submissionID, in.formSlug,
		in.name, in.email, in.emailKey, in.phone, in.phoneKey, in.postcode,
		in.service, in.message, in.urgency, in.extras, in.photos, in.consent,
		in.sourcePath, in.submittedAt.UTC().Format(time.RFC3339),
		in.askedDate, in.units, in.resource, in.budget,
	}
}

// formLayout is the form's field order and labels, from forms.list. The zero
// value (host error) makes the extras fall back to sorted field ids.
type formLayout struct {
	order  []string
	labels map[string]string
}

// onFormSubmitted turns a watched form's answer into a request. It never
// returns an error (an action hook is async; a failure is only logged) and a
// log line carries only fixed words, never an answer.
func onFormSubmitted(ev sdk.FormSubmittedEvent) error {
	s, err := loadSettings()
	if err != nil {
		logf("warn", "quotes: settings unreadable")
		return nil
	}
	rf, ok := s.formFor(ev.FormSlug)
	if !ok {
		return nil
	}
	if ev.FormID == "" || ev.SubmissionID == "" {
		logf("warn", "quotes: submission without id")
		return nil
	}
	in := buildIntake(ev, rf, loadLayout(ev.FormSlug))
	if _, err := dbExecN(intakeSQL, in.args()...); err != nil {
		logf("warn", "quotes: could not store a request")
	}
	return nil
}

// loadLayout reads the form's field order and labels; an error gives the zero layout.
func loadLayout(slug string) formLayout {
	var res struct {
		Items []struct {
			Slug   string `json:"slug"`
			Fields []struct {
				Name  string `json:"name"`
				Label string `json:"label"`
			} `json:"fields"`
		} `json:"items"`
	}
	if callHost(sdk.FnFormsList, struct{}{}, &res) != nil {
		return formLayout{}
	}
	for _, f := range res.Items {
		if f.Slug != slug {
			continue
		}
		l := formLayout{labels: map[string]string{}}
		for _, fd := range f.Fields {
			l.order = append(l.order, fd.Name)
			if fd.Label != "" {
				l.labels[fd.Name] = fd.Label
			}
		}
		return l
	}
	return formLayout{}
}

// buildIntake maps the event onto request columns. It is pure.
func buildIntake(ev sdk.FormSubmittedEvent, rf requestForm, layout formLayout) intake {
	m := rf.Map
	field := func(id string, max int) string {
		if id == "" {
			return ""
		}
		return capRunes(fieldText(ev.Fields[id]), max)
	}
	in := intake{
		formID: ev.FormID, formSlug: ev.FormSlug, submissionID: ev.SubmissionID,
		name:        field(m.Name, maxNameRunes),
		email:       field(m.Email, maxEmailRunes),
		phone:       field(m.Phone, maxPhoneRunes),
		postcode:    field(m.Postcode, maxPostcodeRunes),
		service:     field(m.Service, maxServiceRunes),
		message:     field(m.Message, maxMessageRunes),
		urgency:     field(m.Urgency, maxUrgencyRunes),
		sourcePath:  capRunes(strings.TrimSpace(ev.SourcePath), maxSourceRunes),
		submittedAt: ev.SubmittedAt,
	}
	in.emailKey = strings.ToLower(in.email)
	in.phoneKey = digitsOf(in.phone, maxPhoneKey)
	if m.Consent != "" {
		in.consent = truthy(ev.Fields[m.Consent])
	}
	for _, id := range m.Photos {
		if ref, ok := ev.Fields[id].(map[string]any); ok {
			if fid, _ := ref["id"].(string); fid != "" {
				in.photos++
			}
		}
	}
	if in.submittedAt.IsZero() {
		in.submittedAt = now()
	}
	// An answer that does not parse is not counted as mapped: it stays in extras.
	mapped := m.mapped()
	if m.Date != "" {
		if d, ok := parseAskedDate(ev.Fields[m.Date]); ok {
			in.askedDate = d
		} else {
			delete(mapped, m.Date)
		}
	}
	if m.Units != "" {
		if n, ok := parseUnits(ev.Fields[m.Units]); ok {
			in.units = n
		} else {
			delete(mapped, m.Units)
		}
	}
	in.resource = field(m.Resource, maxResourceRunes)
	in.budget = field(m.Budget, maxBudgetRunes)
	in.extras = buildExtras(ev.Fields, mapped, layout)
	return in
}

// parseAskedDate accepts YYYY-MM-DD only, years 2000 to 2100.
func parseAskedDate(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	t, err := time.Parse(dateLayout, s)
	if err != nil || t.Format(dateLayout) != s || t.Year() < 2000 || t.Year() > 2100 {
		return "", false
	}
	return s, true
}

// parseUnits accepts a whole JSON number or a digit string from 1 to maxAskedUnits.
func parseUnits(v any) (int, bool) {
	var n int
	switch x := v.(type) {
	case float64:
		if x < 1 || x > maxAskedUnits || x != float64(int(x)) {
			return 0, false
		}
		n = int(x)
	case string:
		s := strings.TrimSpace(x)
		if s == "" || len(s) > 6 || strings.Trim(s, "0123456789") != "" {
			return 0, false
		}
		n, _ = strconv.Atoi(s)
	default:
		return 0, false
	}
	return n, n >= 1 && n <= maxAskedUnits
}

// buildExtras renders the unmapped answers as "Label: value" lines, in form
// order and then by id, cut at maxExtrasBytes on a rune boundary.
func buildExtras(fields map[string]any, mapped map[string]bool, layout formLayout) string {
	var ids []string
	seen := map[string]bool{}
	for _, id := range layout.order {
		if _, ok := fields[id]; ok && !mapped[id] && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	var rest []string
	for id := range fields {
		if !mapped[id] && !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	ids = append(ids, rest...)

	var b strings.Builder
	for _, id := range ids {
		v := fieldText(fields[id])
		if v == "" {
			continue
		}
		label := layout.labels[id]
		if label == "" {
			label = id
		}
		line := label + ": " + v
		if b.Len() > 0 {
			line = "\n" + line
		}
		if b.Len()+len(line) > maxExtrasBytes {
			b.WriteString(cutBytes(line, maxExtrasBytes-b.Len()))
			break
		}
		b.WriteString(line)
	}
	return b.String()
}

// fieldText renders one answer as plain text. File references show as "(file)".
func fieldText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			if t := fieldText(e); t != "" {
				parts = append(parts, t)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if _, ok := x["id"]; ok {
			return "(file)"
		}
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return slices.Contains([]string{"true", "on", "yes", "1"}, strings.ToLower(strings.TrimSpace(x)))
	case float64:
		return x != 0
	}
	return false
}

// digitsOf keeps the ASCII digits of s, at most max of them.
func digitsOf(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' && b.Len() < max {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func capRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// cutBytes shortens s to at most n bytes without splitting a rune.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
