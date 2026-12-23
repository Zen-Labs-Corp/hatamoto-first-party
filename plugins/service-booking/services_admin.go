package main

import (
	"encoding/json"
	"net/http"
	"regexp"

	"hatamoto.dev/sdk"
)

const (
	maxServiceRooms = 50
	maxServiceStaff = 100
	maxCents        = 10_000_000
)

const serviceListSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object(
   'service_id', s.service_id, 'name', s.name, 'duration_minutes', s.duration_minutes,
   'price_from_cents', s.price_from_cents, 'active', s.active, 'payment_mode', s.payment_mode,
   'deposit_percent', s.deposit_percent, 'deposit_cents', s.deposit_cents,
   'noshow_fee_cents', s.noshow_fee_cents, 'buffer_after_minutes', s.buffer_after_minutes,
   'bookable_online', s.bookable_online, 'requires_service_id', s.requires_service_id,
   'location', s.location, 'arrival_windows', COALESCE(s.arrival_windows, $1::jsonb),
   'requires_lead_hours', s.requires_lead_hours, 'requires_valid_days', s.requires_valid_days,
   'mode', s.mode, 'intake_form', s.intake_form, 'requires_mode', s.requires_mode,
   'resource_ids', COALESCE((SELECT jsonb_agg(r.resource_id ORDER BY r.resource_id)
     FROM sbk_service_resources r WHERE r.service_id = s.service_id), '[]'::jsonb),
   'staff', COALESCE((SELECT jsonb_agg(jsonb_build_object('staff_id', ss.staff_id, 'name', p.name,
       'duration_minutes', ss.duration_minutes, 'price_cents', ss.price_cents) ORDER BY p.sort, p.name, p.id)
     FROM sbk_staff_services ss JOIN sbk_staff p ON p.id = ss.staff_id WHERE ss.service_id = s.service_id), '[]'::jsonb))
   ORDER BY s.sort, s.name, s.service_id), '[]'::jsonb)
  FROM (SELECT * FROM sbk_services ORDER BY sort, name, service_id LIMIT 200) s`

// serveServiceList is GET /admin/services for owner and editor: every service
// with its rules, the rooms it can use and who does it. The defaults are the
// settings a rule left empty falls back to.
func serveServiceList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var rows []json.RawMessage
	defaults, err := json.Marshal(defaultWindows)
	if err != nil {
		return unavailable()
	}
	if err := dbJSON(serviceListSQL, &rows, string(defaults)); err != nil {
		return unavailable()
	}
	if rows == nil {
		rows = []json.RawMessage{}
	}
	s := loadSettings()
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "services": rows,
		"defaults": map[string]int64{
			"deposit_percent_default": s.DepositPercentDefault,
			"test_lead_hours":         s.TestLeadHours,
			"test_valid_days":         s.TestValidDays,
		},
	})
}

type serviceStaffIn struct {
	StaffID  int64  `json:"staff_id"`
	Duration *int64 `json:"duration_minutes"`
	Price    *int64 `json:"price_cents"`
}

type serviceRowIn struct {
	ServiceID    string           `json:"service_id"`
	PaymentMode  string           `json:"payment_mode"`
	DepositPct   *int64           `json:"deposit_percent"`
	DepositCents *int64           `json:"deposit_cents"`
	NoShowFee    *int64           `json:"noshow_fee_cents"`
	Buffer       int64            `json:"buffer_after_minutes"`
	Bookable     *bool            `json:"bookable_online"`
	Requires     string           `json:"requires_service_id"`
	LeadHours    *int64           `json:"requires_lead_hours"`
	ValidDays    *int64           `json:"requires_valid_days"`
	ResourceIDs  []int64          `json:"resource_ids"`
	Staff        []serviceStaffIn `json:"staff"`
	// Location is at_business (also when empty) or at_customer; the windows
	// only count for at_customer.
	Location       string          `json:"location"`
	ArrivalWindows []arrivalWindow `json:"arrival_windows"`
	// Mode is in_person (also when empty), video or either. IntakeForm is the
	// slug of the form to send ("" = none). RequiresMode is offer (also when
	// empty) or only_after.
	Mode         string `json:"mode"`
	IntakeForm   string `json:"intake_form"`
	RequiresMode string `json:"requires_mode"`
}

var intakeFormRe = regexp.MustCompile(`^$|^[a-z0-9][a-z0-9-]{0,62}$`)

// inRange reports whether v is unset or lo..hi.
func inRange(v *int64, lo, hi int64) bool { return v == nil || (*v >= lo && *v <= hi) }

// validateServiceRow returns a message for the first problem in row.
func validateServiceRow(row serviceRowIn) string {
	switch {
	case !serviceIDPattern.MatchString(row.ServiceID):
		return "pick a service"
	case row.PaymentMode != "none" && row.PaymentMode != "deposit" && row.PaymentMode != "card":
		return "payment is none, deposit or card"
	case row.PaymentMode != "deposit" && (row.DepositPct != nil || row.DepositCents != nil):
		return "a deposit amount needs the deposit payment"
	case !inRange(row.DepositPct, 0, 100):
		return "the deposit percent is 0 to 100"
	case !inRange(row.DepositCents, 0, maxCents), !inRange(row.NoShowFee, 0, maxCents):
		return "amounts are 0 to 10000000 cents"
	case row.PaymentMode == "card" && (row.NoShowFee == nil || *row.NoShowFee <= 0):
		return "card on file needs a no-show fee"
	case row.Buffer < 0 || row.Buffer > 240 || row.Buffer%5 != 0:
		return "the buffer is 0 to 240 minutes in steps of 5"
	case row.Bookable == nil:
		return "bookable_online is true or false"
	case row.Requires == row.ServiceID:
		return "a service cannot need itself"
	case row.Requires != "" && !serviceIDPattern.MatchString(row.Requires):
		return "the required service is not valid"
	case !inRange(row.LeadHours, 0, 720):
		return "the test lead time is 0 to 720 hours"
	case !inRange(row.ValidDays, 1, 730):
		return "the test validity is 1 to 730 days"
	case len(row.ResourceIDs) > maxServiceRooms:
		return "at most 50 rooms per service"
	case len(row.Staff) > maxServiceStaff:
		return "at most 100 people per service"
	case row.Location != "" && row.Location != locBusiness && row.Location != locCustomer:
		return "a visit is at the business or at the customer's address"
	case row.Location == locCustomer && len(row.ResourceIDs) > 0:
		return "A visit at the customer's address cannot need a room."
	case row.Mode != "" && row.Mode != modeInPerson && row.Mode != modeVideo && row.Mode != modeEither:
		return "an appointment is in person, by video or either"
	case row.Location == locCustomer && row.Mode != "" && row.Mode != modeInPerson:
		return "A visit at the customer's address cannot be a video appointment."
	case !intakeFormRe.MatchString(row.IntakeForm):
		return "Form slug: lowercase letters, digits and dashes."
	case row.RequiresMode != "" && row.RequiresMode != requiresOffer && row.RequiresMode != requiresOnlyAfter:
		return "if missing is offer or only after"
	case row.RequiresMode == requiresOnlyAfter && row.Requires == "":
		return "only after needs a required service"
	}
	if row.Location == locCustomer {
		if msg := validWindows(row.ArrivalWindows); msg != "" {
			return msg
		}
	}
	seen := map[int64]bool{}
	for _, id := range row.ResourceIDs {
		if id < 1 || seen[id] {
			return "rooms are distinct positive ids"
		}
		seen[id] = true
	}
	seen = map[int64]bool{}
	for _, s := range row.Staff {
		switch {
		case s.StaffID < 1 || seen[s.StaffID]:
			return "people are distinct positive ids"
		case s.Duration != nil && (*s.Duration < 5 || *s.Duration > 600 || *s.Duration%5 != 0):
			return "a person's duration is 5 to 600 minutes in steps of 5"
		case !inRange(s.Price, 0, maxCents):
			return "a person's price is 0 to 10000000 cents"
		}
		seen[s.StaffID] = true
	}
	return ""
}

// serviceSaveSQL stores the rules of one service, its rooms and who does it in
// one statement. Nothing is written unless the service exists and every room,
// person and required service exists. Rooms and people that are not in the new
// lists go; the others are upserted, so no key is deleted and inserted at once.
const serviceSaveSQL = `WITH ids AS (SELECT jsonb_array_elements_text($11::jsonb)::bigint AS id),
 st AS (SELECT * FROM jsonb_to_recordset($12::jsonb) AS x(staff_id bigint, duration_minutes int, price_cents bigint)),
 chk AS (SELECT
    EXISTS (SELECT 1 FROM sbk_services WHERE service_id = $1) AS service_ok,
    ($8::text IS NULL OR EXISTS (SELECT 1 FROM sbk_services WHERE service_id = $8::text)) AS requires_ok,
    (SELECT count(*) FROM ids WHERE id NOT IN (SELECT id FROM sbk_resources)) AS unknown_resources,
    (SELECT count(*) FROM st WHERE staff_id NOT IN (SELECT id FROM sbk_staff)) AS unknown_staff),
 go AS (SELECT 1 FROM chk WHERE service_ok AND requires_ok AND unknown_resources = 0 AND unknown_staff = 0),
 sv AS (UPDATE sbk_services SET payment_mode = $2::text, deposit_percent = $3::int, deposit_cents = $4::bigint,
    noshow_fee_cents = $5::bigint, buffer_after_minutes = $6::int, bookable_online = $7::boolean,
    requires_service_id = $8::text, requires_lead_hours = $9::int, requires_valid_days = $10::int,
    location = $13::text, arrival_windows = $14::jsonb,
    mode = $15::text, intake_form = $16::text, requires_mode = $17::text, updated_at = now()
  WHERE service_id = $1 AND EXISTS (SELECT 1 FROM go) RETURNING 1),
 rd AS (DELETE FROM sbk_service_resources WHERE service_id = $1 AND resource_id NOT IN (SELECT id FROM ids)
  AND EXISTS (SELECT 1 FROM go) RETURNING 1),
 ri AS (INSERT INTO sbk_service_resources (service_id, resource_id) SELECT $1, id FROM ids
  WHERE EXISTS (SELECT 1 FROM go) ON CONFLICT (service_id, resource_id) DO NOTHING RETURNING 1),
 sd AS (DELETE FROM sbk_staff_services WHERE service_id = $1 AND staff_id NOT IN (SELECT staff_id FROM st)
  AND EXISTS (SELECT 1 FROM go) RETURNING 1),
 si AS (INSERT INTO sbk_staff_services (staff_id, service_id, duration_minutes, price_cents)
  SELECT staff_id, $1, duration_minutes, price_cents FROM st WHERE EXISTS (SELECT 1 FROM go)
  ON CONFLICT (staff_id, service_id) DO UPDATE SET duration_minutes = EXCLUDED.duration_minutes,
    price_cents = EXCLUDED.price_cents RETURNING 1)
SELECT jsonb_build_object('service_ok', service_ok, 'requires_ok', requires_ok,
  'unknown_resources', unknown_resources, 'unknown_staff', unknown_staff) FROM chk`

// serveServiceWrite is POST /admin/services, owner only: save stores the
// owner's rules for one service (the entry-derived columns are not touched);
// a service is removed by deleting its page, so delete is refused.
func serveServiceWrite(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	op, row, bad := readOp[serviceRowIn](r)
	if bad != nil {
		return *bad
	}
	if op == "delete" {
		return failReply(http.StatusBadRequest, "a service is removed by deleting its page")
	}
	if msg := validateServiceRow(row); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var requires any
	if row.Requires != "" {
		requires = row.Requires
	}
	rooms := row.ResourceIDs
	if rooms == nil {
		rooms = []int64{}
	}
	staff := row.Staff
	if staff == nil {
		staff = []serviceStaffIn{}
	}
	roomsJSON, err1 := json.Marshal(rooms)
	staffJSON, err2 := json.Marshal(staff)
	if err1 != nil || err2 != nil {
		return unavailable()
	}
	// Stored rules: NULL windows mean the defaults.
	location, windows := locBusiness, any(nil)
	if row.Location == locCustomer {
		location = locCustomer
		if !sameWindows(row.ArrivalWindows, defaultWindows) {
			raw, err := json.Marshal(row.ArrivalWindows)
			if err != nil {
				return unavailable()
			}
			windows = string(raw)
		}
	}
	mode, requiresMode := row.Mode, row.RequiresMode
	if mode == "" {
		mode = modeInPerson
	}
	if requiresMode == "" {
		requiresMode = requiresOffer
	}
	var out struct {
		ServiceOK        bool  `json:"service_ok"`
		RequiresOK       bool  `json:"requires_ok"`
		UnknownResources int64 `json:"unknown_resources"`
		UnknownStaff     int64 `json:"unknown_staff"`
	}
	if err := dbJSON(serviceSaveSQL, &out, row.ServiceID, row.PaymentMode, row.DepositPct, row.DepositCents,
		row.NoShowFee, row.Buffer, *row.Bookable, requires, row.LeadHours, row.ValidDays,
		string(roomsJSON), string(staffJSON), location, windows, mode, row.IntakeForm, requiresMode); err != nil {
		return unavailable()
	}
	switch {
	case !out.ServiceOK:
		return failReply(http.StatusNotFound, "service not found")
	case !out.RequiresOK:
		return failReply(http.StatusBadRequest, "the required service does not exist")
	case out.UnknownResources > 0:
		return failReply(http.StatusBadRequest, "unknown room")
	case out.UnknownStaff > 0:
		return failReply(http.StatusBadRequest, "unknown staff member")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "service_id": row.ServiceID})
}
