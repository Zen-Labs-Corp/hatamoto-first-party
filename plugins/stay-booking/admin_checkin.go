package main

import (
	"bytes"
	"html/template"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The desk's side of check-in: the arrivals of a day, one registration card,
// and "Show full numbers". Only these admin routes (and the export) call
// data.open, and each call uses the context of the row it reads.

var (
	numericIDRe = regexp.MustCompile(`^[0-9]{1,18}$`)
	dateRe      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// deskUser is the signed-in owner or editor behind an admin request, or nil.
// The manifest limits the routes by role as well.
func deskUser(u *sdk.HTTPUser) *sdk.HTTPUser {
	if u == nil || (u.Role != "owner" && u.Role != "editor") {
		return nil
	}
	return u
}

func queryValue(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// serveCheckinList is GET /admin/checkin?date=: the arrivals of a day with
// their check-in status, and the check-in settings (read only: a plugin cannot
// write its own settings).
func serveCheckinList(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	s, _ := loadCheckinSettings()
	date := queryValue(r, "date")
	if !dateRe.MatchString(date) {
		date = hotelToday(s.Flow.Loc)
	}
	if _, err := time.Parse(dateLayout, date); err != nil {
		return failReply(http.StatusBadRequest, "bad date")
	}
	var arrivals []map[string]any
	err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('id', b.id, 'code', b.code, 'guest', b.guest_name,
    'room', rt.name, 'unit', u.label, 'status', COALESCE(c.status, 'none')) ORDER BY b.code), '[]'::jsonb)
FROM (SELECT * FROM stay_bookings WHERE check_in = $1::date AND status IN ('confirmed', 'arrived') ORDER BY code LIMIT 500) b
LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id
LEFT JOIN stay_units u ON u.id = b.unit_id
LEFT JOIN stay_checkin c ON c.booking_id = b.id`, &arrivals, date)
	if err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "date": date, "role": u.Role, "arrivals": arrivals,
		"settings": map[string]any{"preset": s.Preset, "days_before": s.DaysBefore, "retention_days": s.RetentionDays,
			"arrival_notes": s.ArrivalNotes, "de_foreign_only": s.DEForeignOnly}})
}

// cardDoc is the card's query answer: the booking, its check-in row and its
// guests with their sealed blobs (read here, opened per row).
type cardDoc struct {
	B struct {
		ID          int64  `json:"id"`
		Code        string `json:"code"`
		Status      string `json:"status"`
		Secret      string `json:"secret"`
		CheckIn     string `json:"check_in"`
		CheckOut    string `json:"check_out"`
		GuestName   string `json:"guest_name"`
		SiteOrigin  string `json:"site_origin"`
		CancelledOn string `json:"cancelled_on"`
	} `json:"b"`
	Room string `json:"room"`
	Unit string `json:"unit"`
	C    *struct {
		checkinRow
		IDDeletedAt string `json:"id_deleted_at"`
	} `json:"c"`
	G []struct {
		guestRow
		Sealed string `json:"sealed"`
	} `json:"g"`
}

func loadCard(id int64) (*cardDoc, error) {
	var d *cardDoc
	err := dbJSON(`SELECT COALESCE((SELECT jsonb_build_object(
    'b', jsonb_build_object('id', b.id, 'code', b.code, 'status', b.status, 'secret', b.secret, 'check_in', b.check_in,
      'check_out', b.check_out, 'guest_name', b.guest_name, 'site_origin', b.site_origin,
      'cancelled_on', b.cancelled_at::date),
    'room', rt.name, 'unit', u.label, 'c', (SELECT to_jsonb(c) FROM stay_checkin c WHERE c.booking_id = b.id),
    'g', COALESCE((SELECT jsonb_agg(jsonb_build_object('no', g.guest_no, 'first_name', g.first_name, 'surname', g.surname,
        'nationality', g.nationality, 'birth_date', g.birth_date, 'masked', g.fields_masked, 'complete', g.complete,
        'deleted', g.deleted_at IS NOT NULL, 'has_sealed', g.fields_sealed <> '', 'sealed', g.fields_sealed) ORDER BY g.guest_no)
      FROM stay_checkin_guests g WHERE g.booking_id = b.id), '[]'::jsonb))
  FROM stay_bookings b LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id LEFT JOIN stay_units u ON u.id = b.unit_id
  WHERE b.id = $1), 'null'::jsonb)`, &d, id)
	return d, err
}

type regField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

type cardGuest struct {
	No          int        `json:"no"`
	Name        string     `json:"name"`
	Nationality string     `json:"nationality"`
	BirthDate   string     `json:"birth_date"`
	Deleted     bool       `json:"deleted"`
	Note        string     `json:"note,omitempty"`
	Fields      []regField `json:"fields"`
}

// cardGuests opens each guest's blob with the guest's own context and lists
// the preset's sealed fields. Numbers are masked unless reveal. A guest whose
// data retention deleted, whose blob does not open, or who gave the document at
// the desk, shows a note instead of values.
func cardGuests(d *cardDoc, pr preset, reveal bool) []cardGuest {
	out := make([]cardGuest, 0, len(d.G))
	for _, g := range d.G {
		cg := cardGuest{No: g.No, Name: plainText(g.FirstName+" "+g.Surname, false), Nationality: g.Nationality,
			BirthDate: g.BirthDate, Deleted: g.Deleted, Fields: []regField{}}
		switch {
		case g.Deleted:
			cg.Name, cg.Nationality, cg.BirthDate = "", "", ""
		case g.Sealed == "" && g.Masked["id"] == "desk":
			cg.Note = "Document goes to the desk"
		case g.Sealed == "":
		default:
			opened, ok := openGuest(d.B.ID, g.No, g.Sealed)
			if !ok {
				cg.Note = "unavailable"
				break
			}
			for _, f := range pr.Fields {
				v := opened[f.Key]
				if !f.Sealed || v == "" {
					continue
				}
				if f.Masked && !reveal {
					v = maskTail(v)
				}
				cg.Fields = append(cg.Fields, regField{Key: f.Key, Label: f.Label, Value: v})
			}
		}
		out = append(out, cg)
	}
	return out
}

// cardView is the registration card as the admin page and the print view
// show it.
type cardView struct {
	OK          bool        `json:"ok"`
	Code        string      `json:"code"`
	Hotel       string      `json:"hotel"`
	Stay        string      `json:"stay"`
	Nights      int         `json:"nights"`
	Room        string      `json:"room"`
	Unit        string      `json:"unit"`
	ArrivalTime string      `json:"arrival_time"`
	CarPlate    string      `json:"car_plate"`
	Requests    string      `json:"requests"`
	Status      string      `json:"status"`
	SignedName  string      `json:"signed_name"`
	SignedAt    string      `json:"signed_at"`
	Guests      []cardGuest `json:"guests"`
	DeletesOn   string      `json:"deletes_on"`
	DeletedAt   string      `json:"id_deleted_at"`
	QR          string      `json:"qr,omitempty"`
}

func buildCard(d *cardDoc, s checkinSettings) cardView {
	v := cardView{OK: true, Code: d.B.Code, Hotel: s.Flow.Base.HotelName, Stay: dateRange(d.B.CheckIn, d.B.CheckOut),
		Room: d.Room, Unit: d.Unit, Status: ckNone, DeletesOn: idDeletesOn(retentionDay(d.B.Status, d.B.CheckOut, d.B.CancelledOn), s.RetentionDays)}
	if a, err1 := time.Parse(dateLayout, d.B.CheckIn); err1 == nil {
		if z, err2 := time.Parse(dateLayout, d.B.CheckOut); err2 == nil {
			v.Nights = int(z.Sub(a).Hours() / 24)
		}
	}
	preset := s.Preset
	if d.C != nil {
		v.Status, v.ArrivalTime, v.CarPlate, v.Requests = d.C.Status, d.C.ArrivalTime, d.C.CarPlate, d.C.Requests
		v.SignedName, v.SignedAt, v.DeletedAt = d.C.SignedName, d.C.SignedAt, capRunes(d.C.IDDeletedAt, 10) // the day
		if d.C.Preset != "" {
			preset = d.C.Preset
		}
	}
	pr, _ := presetFor(preset)
	v.Guests = cardGuests(d, pr, false)
	return v
}

// cardRequest reads the path id and the card, for the card and reveal routes.
func cardRequest(r sdk.HTTPRequest) (*sdk.HTTPUser, *cardDoc, *sdk.HTTPResponse) {
	fail := func(res sdk.HTTPResponse) (*sdk.HTTPUser, *cardDoc, *sdk.HTTPResponse) { return nil, nil, &res }
	u := deskUser(r.User)
	if u == nil {
		res := forbidden()
		return fail(res)
	}
	if !numericIDRe.MatchString(r.PathValues["id"]) {
		return fail(failReply(http.StatusBadRequest, "bad id"))
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	d, err := loadCard(id)
	if err != nil {
		return fail(unavailable())
	}
	if d == nil {
		return fail(failReply(http.StatusNotFound, "not found"))
	}
	return u, d, nil
}

// serveCheckinCard is GET /admin/checkin/{id}: the registration card as JSON
// for the admin page, or with ?format=print as a standalone page to print.
// Both show numbers masked.
func serveCheckinCard(r sdk.HTTPRequest) sdk.HTTPResponse {
	_, d, res := cardRequest(r)
	if res != nil {
		return *res
	}
	s, _ := loadCheckinSettings()
	v := buildCard(d, s)
	if queryValue(r, "format") == "print" {
		return printCard(v)
	}
	if tok, err := checkinToken(d.B.Secret); err == nil {
		origin := originOf(d.B.SiteOrigin)
		if origin == "" {
			origin = siteOrigin()
		}
		if origin != "" {
			v.QR = qrDataURI(checkinDoneURL(origin, tok))
		}
	}
	return jsonReply(http.StatusOK, v)
}

// serveCheckinReveal is POST /admin/checkin/{id}/reveal: the full numbers of
// that booking's guests for the screen. The log line carries the booking id
// and the role, no value.
func serveCheckinReveal(r sdk.HTTPRequest) sdk.HTTPResponse {
	u, d, res := cardRequest(r)
	if res != nil {
		return *res
	}
	s, _ := loadCheckinSettings()
	preset := s.Preset
	if d.C != nil && d.C.Preset != "" {
		preset = d.C.Preset
	}
	pr, _ := presetFor(preset)
	checkinLog(d.B.ID, "reveal "+u.Role)
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "guests": cardGuests(d, pr, true)})
}

var printTmpl = template.Must(template.New("card").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>Registration card {{.Code}}</title>
<style>
body{font:15px/1.5 system-ui,sans-serif;margin:0;padding:24px;color:#1b1b1f;background:#fff}
main{max-width:720px;margin:0 auto}
h1{font-size:1.3rem;margin:0 0 4px}h2{font-size:1rem;margin:16px 0 4px}
p{margin:2px 0}.guest{border-top:1px solid #ccc;padding:8px 0}.note{color:#666}
@media print{body{padding:0}main{max-width:none}}
</style></head><body><main>
<h1>{{with .Hotel}}{{.}} · {{end}}Registration card {{.Code}}</h1>
<p>Stay {{.Stay}}{{if .Nights}} ({{.Nights}} nights){{end}}{{with .Room}} · {{.}}{{end}}{{with .Unit}} {{.}}{{end}}{{with .ArrivalTime}} · Arrival ~{{.}}{{end}}</p>
{{with .CarPlate}}<p>Car {{.}}</p>{{end}}{{with .Requests}}<p>Requests: {{.}}</p>{{end}}
{{range .Guests}}<div class="guest"><p><strong>Guest {{.No}}</strong>{{if .Deleted}} <span class="note">ID details deleted</span>{{else}} {{.Name}}{{with .Nationality}} · {{.}}{{end}}{{with .BirthDate}} · {{.}}{{end}}{{end}}</p>
{{range .Fields}}<p>{{.Label}}: {{.Value}}</p>
{{end}}{{with .Note}}<p class="note">{{.}}</p>{{end}}</div>
{{end}}{{if .SignedName}}<p>Signed: {{.SignedName}}{{with .SignedAt}} ({{.}}){{end}}</p>{{else if eq .Status "done"}}<p>Signed</p>{{end}}
{{if .DeletedAt}}<p class="note">ID details deleted on {{.DeletedAt}}</p>{{else if .DeletesOn}}<p class="note">ID details are deleted automatically on {{.DeletesOn}}</p>{{end}}
</main></body></html>`))

func printCard(v cardView) sdk.HTTPResponse {
	var buf bytes.Buffer
	if err := printTmpl.Execute(&buf, v); err != nil {
		return unavailable()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store, private"}}
}
