package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// membersCSVHead is the header of GET /admin/members.csv. The README lists
// the same columns.
var membersCSVHead = []string{"id", "email", "name", "note", "subscribed_to_emails", "complimentary_plan", "stripe_customer_id",
	"created_at", "deleted_at", "labels", "tiers", "courses", "courses_finished"}

const (
	csvPage     = 500       // the host caps a result at 1000 rows and 1 MiB
	csvMaxBytes = 900 << 10 // the response output cap is 1 MiB
)

const sqlMembersCSV = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'email', x.email, 'name', x.name, 'note', x.note, 'status', x.status, ` +
	`'created_at', x.created_at, 'comp_until', x.comp_until, 'comp_tier', coalesce(x.comp_tier, ''), 'stripe_customer_id', coalesce(x.stripe_customer_id, ''), ` +
	`'tier_slug', coalesce(x.tier_slug, ''), 'plan_status', coalesce(x.plan_status, ''), 'current_period_end', x.current_period_end, 'past_due_since', x.past_due_since, 'invoice_due_at', x.invoice_due_at, ` +
	`'lists_on', x.lists_on, 'labels', x.labels, 'courses', x.courses, 'courses_finished', x.courses_finished) ORDER BY x.id), '[]'::jsonb) ` +
	`FROM (SELECT m.id, m.email, m.name, m.note, m.status, m.created_at, m.comp_until, m.comp_tier, m.stripe_customer_id, m.tier_slug, m.plan_status, ` +
	`m.current_period_end, m.past_due_since, m.invoice_due_at, ` +
	`(SELECT count(*) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id WHERE ms.member_id = m.id AND g.kind = 'list') AS lists_on, ` +
	`coalesce((SELECT jsonb_agg(g.name ORDER BY g.name) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id ` +
	`WHERE ms.member_id = m.id AND g.kind = 'label'), '[]'::jsonb) AS labels, ` +
	`coalesce((SELECT jsonb_agg(c.key ORDER BY c.key) FROM course_enrolments e JOIN course_map c ON c.id = e.course_id ` +
	`WHERE e.member_id = m.id AND e.revoked_at IS NULL AND (e.ends_at IS NULL OR e.ends_at > $2::timestamptz)), '[]'::jsonb) AS courses, ` +
	`coalesce((SELECT jsonb_agg(c.key ORDER BY c.key) FROM course_certificates k JOIN course_map c ON c.id = k.course_id ` +
	`WHERE k.member_id = m.id), '[]'::jsonb) AS courses_finished ` +
	`FROM members m WHERE m.id > $1::bigint ORDER BY m.id LIMIT 500) x`

// csvMember is one row of the export query.
type csvMember struct {
	ID        int64      `json:"id"`
	Email     string     `json:"email"`
	Name      string     `json:"name"`
	Note      string     `json:"note"`
	Status    string     `json:"status"`
	Created   time.Time  `json:"created_at"`
	CompUntil *time.Time `json:"comp_until"`
	ListsOn   int        `json:"lists_on"`
	Labels    []string   `json:"labels"`
	Courses   []string   `json:"courses"`
	Finished  []string   `json:"courses_finished"`

	CompTier     string     `json:"comp_tier"`
	CustomerID   string     `json:"stripe_customer_id"`
	TierSlug     string     `json:"tier_slug"`
	PlanStatus   string     `json:"plan_status"`
	PeriodEnd    *time.Time `json:"current_period_end"`
	PastDueSince *time.Time `json:"past_due_since"`
	InvoiceDueAt *time.Time `json:"invoice_due_at"`
}

// csvCell neutralises a text cell a spreadsheet would run as a formula: one
// that starts with = + - @ or a tab, carriage return or line feed gets a
// leading quote.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

// plan is the plan columns of the row, for the access rules of access.check.
func (m csvMember) plan() planState {
	return planState{Tier: m.TierSlug, Status: m.PlanStatus, PeriodEnd: m.PeriodEnd, PastDueSince: m.PastDueSince, InvoiceDueAt: m.InvoiceDueAt, CompTier: m.CompTier, CompUntil: m.CompUntil}
}

// record is one CSV line. complimentary_plan is true while a comp is active
// (a date ahead, or a tier with no end); tiers is the tier slugs the member
// holds now, by the same rules as access.check.
func (m csvMember) record(at time.Time, graceDays int) []string {
	comp := (m.CompUntil != nil && m.CompUntil.After(at)) || (m.CompTier != "" && m.CompUntil == nil)
	return []string{
		strconv.FormatInt(m.ID, 10), csvCell(m.Email), csvCell(m.Name), csvCell(m.Note),
		strconv.FormatBool(m.Status == "active" && m.ListsOn > 0), strconv.FormatBool(comp), csvCell(m.CustomerID),
		m.Created.UTC().Format(time.RFC3339), "", csvCell(strings.Join(m.Labels, ",")), strings.Join(grantedTiers(m.plan(), at, graceDays), ","),
		csvCell(strings.Join(m.Courses, ",")), csvCell(strings.Join(m.Finished, ",")),
	}
}

// serveMembersCSV answers GET /admin/members.csv. The list is read page by
// page by id; a file past csvMaxBytes is refused with 413 because a cut file
// would look complete.
func serveMembersCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if first(r.Query["view"]) == "renewals" {
		return ownerRoute(r, serveRenewalsCSV)
	}
	if first(r.Query["view"]) == "deliveries" {
		return adminRoute(r, serveDeliveriesCSV)
	}
	if first(r.Query["view"]) == "people" {
		return adminRoute(r, servePeopleCSV)
	}
	return adminRoute(r, func(sdk.HTTPRequest) sdk.HTTPResponse {
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		_ = w.Write(membersCSVHead)
		at := now()
		grace := defaultGraceDays
		if s, err := loadSettings(); err == nil {
			grace = s.graceDays()
		}
		var after int64
		for {
			var rows []csvMember
			if err := dbJSON(sqlMembersCSV, &rows, after, timeArg(at)); err != nil {
				logWarn("csv: members " + hostCode(err))
				return unavailable()
			}
			for _, m := range rows {
				_ = w.Write(m.record(at, grace))
				after = m.ID
			}
			w.Flush()
			if buf.Len() > csvMaxBytes {
				return failReply(http.StatusRequestEntityTooLarge, "export too large")
			}
			if len(rows) < csvPage {
				break
			}
		}
		return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
			"Content-Type":        "text/csv; charset=utf-8",
			"Content-Disposition": `attachment; filename="members.csv"`,
			"Cache-Control":       "no-store",
		}}
	})
}
