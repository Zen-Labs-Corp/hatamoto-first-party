package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The People tab: every person on every membership, for owner and editor. A
// row says whether a sealed detail is on file, never what it is.

const (
	// maxPeopleRows bounds one list query (a host result is capped at 1 MiB); a
	// site with more people than this lists the first ones by name.
	maxPeopleRows = 2000

	// maxPeopleCountRows bounds the counts query; its rows are small.
	maxPeopleCountRows = 10000

	// maxPeopleExportRows bounds the CSV and trip sheet query, whose rows carry answers.
	maxPeopleExportRows = 1000

	filterUnpaid  = "unpaid"
	filterNoPhoto = "no_photo"
)

// adminPersonRow is one person as the list query returns it: the payer's plan
// columns, the paid flag and presence flags. No sealed text.
type adminPersonRow struct {
	ID           int64      `json:"id"`
	MemberID     int64      `json:"member_id"`
	Name         string     `json:"name"`
	DOB          *string    `json:"dob"`
	TierSlug     string     `json:"tier_slug"`
	TierName     string     `json:"tier_name"`
	PayerName    string     `json:"payer_name"`
	Paid         bool       `json:"paid"`
	InvoiceDueAt *time.Time `json:"invoice_due_at"`
	PeriodEnd    *time.Time `json:"current_period_end"`
	HasEmergency bool       `json:"has_emergency"`
	HasMedical   bool       `json:"has_medical"`
	Photo        bool       `json:"photo"`
	ConductOK    int        `json:"conduct_version"` // version accepted, 0 when none
}

// sqlAdminPeople lists people with their payer's plan, filtered by search,
// tier, unpaid and missing photo consent; the age group is Go's. Arguments:
// 1 now, 2 grace days, 3 search pattern or ”, 4 tier slug or ”, 5 only
// unpaid, 6 only without photo consent, 7 row limit.
var sqlAdminPeople = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'member_id', x.member_id, 'name', x.name, 'dob', x.dob, ` +
	`'tier_slug', x.tier_slug, 'tier_name', x.tier_name, 'payer_name', x.payer_name, 'paid', x.paid, 'invoice_due_at', x.invoice_due_at, ` +
	`'current_period_end', x.current_period_end, 'has_emergency', x.has_emergency, 'has_medical', x.has_medical, 'photo', x.photo, ` +
	`'conduct_version', x.conduct) ORDER BY x.name, x.id), '[]'::jsonb) FROM (` + adminPeopleSelect +
	` WHERE ($3::text = '' OR p.name ILIKE $3::text ESCAPE '\' OR m.name ILIKE $3::text ESCAPE '\' OR m.email ILIKE $3::text ESCAPE '\') ` +
	`AND ($4::text = '' OR t.slug = $4::text) ` +
	`AND (NOT $5::boolean OR NOT (` + currentPlan("$1::timestamptz", "$2::int") + `)) ` +
	`AND (NOT $6::boolean OR NOT coalesce((SELECT c.granted FROM consents_people c WHERE c.person_id = p.id AND c.kind = 'photo'), false)) ` +
	`ORDER BY p.name, p.id LIMIT $7::int) x`

var adminPeopleSelect = `SELECT p.id, p.member_id, p.name, to_char(p.dob, 'YYYY-MM-DD') AS dob, coalesce(t.slug, '') AS tier_slug, coalesce(t.name, '') AS tier_name, ` +
	`m.name AS payer_name, m.email AS payer_email, m.invoice_due_at, m.current_period_end, p.emergency_sealed IS NOT NULL AS has_emergency, p.medical_sealed IS NOT NULL AS has_medical, ` +
	`coalesce((SELECT c.granted FROM consents_people c WHERE c.person_id = p.id AND c.kind = 'photo'), false) AS photo, ` +
	`coalesce((SELECT c.version FROM consents_people c WHERE c.person_id = p.id AND c.kind = 'conduct' AND c.granted), 0) AS conduct, ` +
	`coalesce((SELECT c.granted FROM consents_people c WHERE c.person_id = p.id AND c.kind = 'parental'), false) AS parental, ` +
	`coalesce((SELECT jsonb_object_agg(a.field_key, a.value) FROM person_answers a WHERE a.person_id = p.id AND a.value IS NOT NULL), '{}'::jsonb) AS answers, ` +
	`(` + currentPlan("$1::timestamptz", "$2::int") + `) AS paid FROM people p JOIN members m ON m.id = p.member_id LEFT JOIN tiers t ON t.id = p.tier_id`

// sqlAdminPeopleCounts is date of birth, paid and photo consent of every
// person, for the counts. Arguments: 1 now, 2 grace days, 3 row limit.
var sqlAdminPeopleCounts = `SELECT coalesce(jsonb_agg(jsonb_build_object('dob', x.dob, 'paid', x.paid, 'photo', x.photo)), '[]'::jsonb) FROM (` +
	`SELECT to_char(p.dob, 'YYYY-MM-DD') AS dob, (` + currentPlan("$1::timestamptz", "$2::int") + `) AS paid, ` +
	`coalesce((SELECT c.granted FROM consents_people c WHERE c.person_id = p.id AND c.kind = 'photo'), false) AS photo ` +
	`FROM people p JOIN members m ON m.id = p.member_id ORDER BY p.id LIMIT $3::int) x`

type peopleCountRow struct {
	DOB   *string `json:"dob"`
	Paid  bool    `json:"paid"`
	Photo bool    `json:"photo"`
}

type groupCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// peopleDetails is what the office should look at, from presence only.
func peopleDetails(r adminPersonRow, conduct int) []string {
	var out []string
	if r.DOB == nil {
		out = append(out, "missing date of birth")
	}
	if !r.HasEmergency {
		out = append(out, "missing emergency contact")
	}
	if r.HasMedical {
		out = append(out, "medical note")
	}
	if conduct > 0 && r.ConductOK < conduct {
		out = append(out, "needs re-acceptance")
	}
	if len(out) == 0 {
		return []string{"complete"}
	}
	return out
}

// paymentLabel is "Paid", "due <date>" or "Unpaid".
func paymentLabel(r adminPersonRow) string {
	switch {
	case r.Paid:
		return "Paid"
	case r.InvoiceDueAt != nil:
		return "due " + r.InvoiceDueAt.UTC().Format("2 Jan 2006")
	case r.PeriodEnd != nil:
		return "due " + r.PeriodEnd.UTC().Format("2 Jan 2006")
	}
	return "Unpaid"
}

func dobOf(s *string) *time.Time {
	if s == nil {
		return nil
	}
	d, err := time.Parse("2006-01-02", *s)
	if err != nil {
		return nil
	}
	return &d
}

// servePeopleList answers GET /admin/members?view=people: q, filter (an age
// group name, a tier slug, unpaid or no_photo) and page.
func servePeopleList(r sdk.HTTPRequest) sdk.HTTPResponse {
	q := oneLine(first(r.Query["q"]))
	if utf8.RuneCountInString(q) > maxSearch {
		return badRequest("search too long")
	}
	pattern := ""
	if q != "" {
		pattern = "%" + likeEscape(q) + "%"
	}
	page := 1
	if p := first(r.Query["page"]); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 10000 {
			return badRequest("bad page")
		}
		page = n
	}
	s, err := loadSettings()
	if err != nil {
		logWarn("admin: people settings " + hostCode(err))
		return unavailable()
	}
	groups := s.ageGroups()
	filter := oneLine(first(r.Query["filter"]))
	group, tierSlug := "", ""
	switch {
	case filter == "", filter == filterUnpaid, filter == filterNoPhoto:
	case ageGroupNamed(groups, filter):
		group = filter
	default:
		tierSlug = filter
	}
	at := now()
	grace := s.graceDays()
	var rows []adminPersonRow
	if err := dbJSON(sqlAdminPeople, &rows, timeArg(at), grace, pattern, tierSlug, filter == filterUnpaid, filter == filterNoPhoto, maxPeopleRows); err != nil {
		logWarn("admin: people " + hostCode(err))
		return unavailable()
	}
	var all []peopleCountRow
	if err := dbJSON(sqlAdminPeopleCounts, &all, timeArg(at), grace, maxPeopleCountRows); err != nil {
		logWarn("admin: people counts " + hostCode(err))
		return unavailable()
	}

	month, day := s.ageCutoff()
	cutoff := seasonCutoff(month, day, at)
	conduct := s.conductVersion()
	out := make([]map[string]any, 0, adminPageSize)
	total := 0
	for _, row := range rows {
		g, age := "", -1
		if d := dobOf(row.DOB); d != nil {
			age = ageOn(*d, cutoff)
			g = ageGroupOf(groups, age)
		}
		if group != "" && g != group {
			continue
		}
		total++
		if total <= (page-1)*adminPageSize || len(out) >= adminPageSize {
			continue
		}
		item := map[string]any{"id": row.ID, "member_id": row.MemberID, "name": row.Name, "group": g, "tier": row.TierSlug, "tier_name": row.TierName,
			"payer": row.PayerName, "paid": row.Paid, "payment": paymentLabel(row), "photo": row.Photo,
			"has_emergency": row.HasEmergency, "has_medical": row.HasMedical, "details": peopleDetails(row, conduct)}
		if age >= 0 {
			item["age"] = age
		}
		out = append(out, item)
	}

	counts := make([]groupCount, len(groups))
	for i, g := range groups {
		counts[i].Name = g.Name
	}
	unpaid, noPhoto := 0, 0
	for _, c := range all {
		if !c.Paid {
			unpaid++
		}
		if !c.Photo {
			noPhoto++
		}
		if d := dobOf(c.DOB); d != nil {
			if g := ageGroupOf(groups, ageOn(*d, cutoff)); g != "" {
				for i := range counts {
					if counts[i].Name == g {
						counts[i].Count++
					}
				}
			}
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "people": out, "total": total, "page": page, "page_size": adminPageSize,
		"counts": map[string]any{"all": len(all), "groups": counts, "unpaid": unpaid, "no_photo": noPhoto}})
}

func ageGroupNamed(groups []ageGroup, name string) bool {
	for _, g := range groups {
		if g.Name == name {
			return true
		}
	}
	return false
}

// peopleExportRow is a person with every plain column the CSV and the trip
// sheet need: the list row plus the payer's address, parental consent and
// plain answers. Sealed values are loaded apart, by sqlLoggedPeopleSealed.
type peopleExportRow struct {
	adminPersonRow
	PayerEmail string            `json:"payer_email"`
	Parental   bool              `json:"parental"`
	Answers    map[string]string `json:"answers"`
}

// sqlPeopleExport lists people with all plain columns, by name. Arguments:
// 1 now, 2 grace days, 3 tier slug or ”, 4 row limit.
var sqlPeopleExport = `SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.name, x.id), '[]'::jsonb) FROM (` + adminPeopleSelect +
	` WHERE ($3::text = '' OR t.slug = $3::text) ORDER BY p.name, p.id LIMIT $4::int) x`

// sqlLoggedPeopleSealed loads the sealed built-ins and sealed answers of the
// people in $1 (a jsonb array of ids) and writes one seal_opens row per person
// found, field 'all', in the same statement. Arguments: 1 ids, 2 user id,
// 3 now, 4 action (trip_sheet or csv).
const sqlLoggedPeopleSealed = `WITH p AS (SELECT p.id, p.emergency_sealed, p.medical_sealed, ` +
	`coalesce((SELECT jsonb_object_agg(a.field_key, a.sealed) FROM person_answers a WHERE a.person_id = p.id AND a.sealed IS NOT NULL), '{}'::jsonb) AS answers ` +
	`FROM people p WHERE p.id IN (SELECT (e)::bigint FROM jsonb_array_elements_text($1::jsonb) e)), ` +
	`l AS (INSERT INTO seal_opens (user_id, person_id, field, action, at) SELECT $2::text, id, 'all', $4::text, $3::timestamptz FROM p RETURNING id) ` +
	`SELECT coalesce((SELECT jsonb_agg(jsonb_build_object('id', id, 'emergency', emergency_sealed, 'medical', medical_sealed, 'answers', answers) ORDER BY id) FROM p), '[]'::jsonb)`

// peopleSealed is one person's sealed text, as the logged statement returns it.
type peopleSealed struct {
	ID        int64             `json:"id"`
	Emergency *string           `json:"emergency"`
	Medical   *string           `json:"medical"`
	Answers   map[string]string `json:"answers"`
}

// openedPerson is the plaintext of one person's sealed details; a value that
// cannot be opened stays empty and Unreadable says so.
type openedPerson struct {
	EmergencyName, EmergencyPhone, Medical string
	Answers                                map[string]string
	Unreadable                             bool
}

// loadPeopleExport reads the people for the tier ("" all) and keeps those in
// the age group ("" all). ok is false when the list hit the row limit, which
// would hide people.
func loadPeopleExport(s settings, tierSlug, group string) (rows []peopleExportRow, groupOf func(peopleExportRow) string, ok bool, err error) {
	at := now()
	var all []peopleExportRow
	if err := dbJSON(sqlPeopleExport, &all, timeArg(at), s.graceDays(), tierSlug, maxPeopleExportRows); err != nil {
		return nil, nil, false, err
	}
	month, day := s.ageCutoff()
	cutoff := seasonCutoff(month, day, at)
	groups := s.ageGroups()
	groupOf = func(r peopleExportRow) string {
		if d := dobOf(r.DOB); d != nil {
			return ageGroupOf(groups, ageOn(*d, cutoff))
		}
		return ""
	}
	for _, r := range all {
		if group == "" || groupOf(r) == group {
			rows = append(rows, r)
		}
	}
	return rows, groupOf, len(all) < maxPeopleExportRows, nil
}

// openPeople opens the sealed details of people and logs it (action), in one
// statement. Plaintext lives only in the returned values.
func openPeople(ids []int64, u *sdk.HTTPUser, action string) (map[int64]openedPerson, error) {
	var sealed []peopleSealed
	if err := dbJSON(sqlLoggedPeopleSealed, &sealed, jsonArg(ids), u.ID, timeArg(now()), action); err != nil {
		return nil, err
	}
	out := make(map[int64]openedPerson, len(sealed))
	for _, p := range sealed {
		o := openedPerson{Answers: map[string]string{}}
		open := func(sealedText *string, field string) string {
			if sealedText == nil {
				return ""
			}
			v, ok := openValue(*sealedText, sealContext("person", p.ID, field))
			if !ok {
				o.Unreadable = true
			}
			return v
		}
		o.Medical = open(p.Medical, "medical")
		if e := open(p.Emergency, "emergency"); e != "" {
			var c struct{ Name, Phone string }
			if json.Unmarshal([]byte(e), &c) == nil {
				o.EmergencyName, o.EmergencyPhone = c.Name, c.Phone
			}
		}
		for key, text := range p.Answers {
			t := text
			if v := open(&t, key); v != "" {
				o.Answers[key] = v
			}
		}
		out[p.ID] = o
	}
	return out, nil
}

// sensitiveFields are the sealed questions asked of each person, in order.
func sensitiveFields(s settings) []directoryField {
	var out []directoryField
	for _, f := range normaliseFields(s.DirectoryFields).registration(scopeEachPerson) {
		if f.Sensitive {
			out = append(out, f)
		}
	}
	return out
}

// plainFields are the questions asked of each person whose answers are not sealed.
func plainFields(s settings) []directoryField {
	var out []directoryField
	for _, f := range normaliseFields(s.DirectoryFields).registration(scopeEachPerson) {
		if !f.Sensitive {
			out = append(out, f)
		}
	}
	return out
}

func personIDs(rows []peopleExportRow) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}
