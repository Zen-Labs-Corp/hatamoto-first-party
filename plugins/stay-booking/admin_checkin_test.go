package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// cardHost has a booking with two sealed guests behind the card queries.
func cardHost(t *testing.T, mutate func(g1, g2, c map[string]any)) *checkinHost {
	t.Helper()
	h := newCheckinHost(t)
	h.settings = `{"hotel_name":"Casa Albero","checkin_preset":"es","retention_id_days":30}`
	atDay(t, 2027, 6, 10)
	b1, _ := sealGuest(42, 1, map[string]string{"document_type": "passport", "document_no": secretDoc, "address_street": secretAddr})
	b2, _ := sealGuest(42, 2, map[string]string{"document_type": "passport", "document_no": "QR-4455-0307"})
	g1 := map[string]any{"no": 1, "first_name": "Marta", "surname": "Lindqvist", "nationality": "Sweden", "birth_date": "1988-03-04",
		"masked": map[string]string{}, "complete": true, "deleted": false, "has_sealed": true, "sealed": b1}
	g2 := map[string]any{"no": 2, "first_name": "Jonas", "surname": "Berg", "nationality": "Sweden", "birth_date": "1986-09-11",
		"masked": map[string]string{}, "complete": true, "deleted": false, "has_sealed": true, "sealed": b2}
	c := map[string]any{"status": "done", "preset": "es", "arrival_time": "18:00", "car_plate": "ABC 123", "requests": "Quiet room",
		"signed_name": "Marta Lindqvist", "signed_at": "2027-06-10T14:02:00Z"}
	if mutate != nil {
		mutate(g1, g2, c)
	}
	doc, _ := json.Marshal(map[string]any{
		"b": map[string]any{"id": 42, "code": "CA-4K7Q", "status": "confirmed", "secret": testSecret, "check_in": "2027-06-12",
			"check_out": "2027-06-15", "guest_name": "Marta Lindqvist", "site_origin": "https://casa-albero.example"},
		"room": "Courtyard Double", "unit": "104",
		"c": c, "g": []any{g1, g2}})
	h.db = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_meta"):
			return `"` + testKeyHex + `"`, nil
		case strings.Contains(c.sql, "'sealed', g.fields_sealed"):
			return string(doc), nil
		case strings.Contains(c.sql, "FROM stay_bookings WHERE check_in"):
			return `[{"id":42,"code":"CA-4K7Q","guest":"Marta Lindqvist","room":"Courtyard Double","unit":"104","status":"done"}]`, nil
		}
		return "null", nil
	}
	return h
}

func adminReq(method, pattern string, role string, id string, query map[string][]string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: method, Pattern: pattern, Path: pattern, PathValues: map[string]string{"id": id}, Query: query}
	if role != "" {
		r.User = &sdk.HTTPUser{ID: "u1", Role: role}
	}
	return r
}

func decodeCard(t *testing.T, res sdk.HTTPResponse) cardView {
	t.Helper()
	if res.Status != http.StatusOK {
		t.Fatalf("status %d: %s", res.Status, res.Body)
	}
	var v cardView
	if err := json.Unmarshal([]byte(res.Body), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCheckinCardMaskedForOwnerAndEditor(t *testing.T) {
	for _, role := range []string{"owner", "editor"} {
		h := cardHost(t, nil)
		res, err := serve(adminReq("GET", routeAdminCheckinCard, role, "42", nil))
		if err != nil {
			t.Fatal(err)
		}
		v := decodeCard(t, res)
		if strings.Contains(res.Body, secretDoc) || strings.Contains(res.Body, "QR-4455-0307") {
			t.Errorf("%s: full number in the card", role)
		}
		if len(v.Guests) != 2 || v.Guests[0].Name != "Marta Lindqvist" {
			t.Fatalf("%s: guests %+v", role, v.Guests)
		}
		var doc, street string
		for _, f := range v.Guests[0].Fields {
			switch f.Key {
			case "document_no":
				doc = f.Value
			case "address_street":
				street = f.Value
			}
		}
		if doc != "•••••SEAL" || street != secretAddr {
			t.Errorf("%s: document %q address %q", role, doc, street)
		}
		if v.Code != "CA-4K7Q" || v.Stay != "Sat 12 to Tue 15 Jun" || v.Nights != 3 || v.Room != "Courtyard Double" || v.ArrivalTime != "18:00" ||
			v.SignedName != "Marta Lindqvist" || v.DeletesOn != "2027-07-16" || !strings.HasPrefix(v.QR, "data:image/png;base64,") {
			t.Errorf("%s: card %+v", role, v)
		}
		if got := strings.Join(h.opened, " "); got != "checkin:42:1 checkin:42:2" {
			t.Errorf("%s: open contexts %q", role, got)
		}
	}
}

func TestCheckinCardRefusals(t *testing.T) {
	cardHost(t, nil)
	for _, c := range []struct {
		name, role, id string
		want           int
	}{{"anonymous", "", "42", 403}, {"viewer", "viewer", "42", 403}, {"bad id", "owner", "4x2", 400}, {"empty id", "owner", "", 400}} {
		res, _ := serve(adminReq("GET", routeAdminCheckinCard, c.role, c.id, nil))
		if res.Status != c.want {
			t.Errorf("%s: status %d", c.name, res.Status)
		}
		if res2, _ := serve(adminReq("POST", routeAdminCheckinReveal, c.role, c.id, nil)); res2.Status != c.want {
			t.Errorf("%s reveal: status %d", c.name, res2.Status)
		}
	}
}

func TestCheckinCardUnknownBooking(t *testing.T) {
	h := cardHost(t, nil)
	inner := h.db
	h.db = func(c call) (string, error) {
		if strings.Contains(c.sql, "'sealed', g.fields_sealed") {
			return "null", nil
		}
		return inner(c)
	}
	if res, _ := serve(adminReq("GET", routeAdminCheckinCard, "owner", "99", nil)); res.Status != 404 {
		t.Errorf("status %d", res.Status)
	}
}

func TestCheckinCardRevealShowsFullAndLogsNoValue(t *testing.T) {
	h := cardHost(t, nil)
	res, _ := serve(adminReq("POST", routeAdminCheckinReveal, "editor", "42", nil))
	if res.Status != 200 || !strings.Contains(res.Body, secretDoc) || !strings.Contains(res.Body, "QR-4455-0307") {
		t.Fatalf("reveal: %d %s", res.Status, res.Body)
	}
	if len(h.logs) != 1 || h.logs[0] != "checkin reveal editor booking=42" {
		t.Errorf("logs %v", h.logs)
	}
	scanForSecrets(t, h, "", secretDoc, secretAddr, "QR-4455-0307", "Lindqvist")
}

func TestCheckinCardPrintIsStandaloneAndMasked(t *testing.T) {
	cardHost(t, func(g1, g2, c map[string]any) { g1["first_name"] = "<b>Marta</b>" })
	res, _ := serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", map[string][]string{"format": {"print"}}))
	if res.Status != 200 || !strings.HasPrefix(res.Headers["Content-Type"], "text/html") {
		t.Fatalf("print: %d %v", res.Status, res.Headers)
	}
	for _, want := range []string{"@media print", "Registration card CA-4K7Q", "•••••SEAL", "&lt;b&gt;Marta&lt;/b&gt;", "Signed: Marta Lindqvist", "deleted automatically on 2027-07-16"} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("print lacks %q", want)
		}
	}
	for _, bad := range []string{"<script", "<form", "<nav", secretDoc, "QR-4455-0307", "<b>"} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("print holds %q", bad)
		}
	}
}

func TestCheckinCardAfterRetention(t *testing.T) {
	cardHost(t, func(g1, g2, c map[string]any) {
		for _, g := range []map[string]any{g1, g2} {
			g["deleted"], g["has_sealed"], g["sealed"], g["first_name"], g["surname"], g["nationality"], g["birth_date"] = true, false, "", "", "", "", ""
		}
	})
	res, _ := serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", nil))
	v := decodeCard(t, res)
	if !v.Guests[0].Deleted || len(v.Guests[0].Fields) != 0 || v.Guests[0].Name != "" {
		t.Errorf("guest %+v", v.Guests[0])
	}
	cardHost(t, func(g1, g2, c map[string]any) {
		g1["deleted"], g1["sealed"] = true, ""
		c["signed_name"], c["signed_at"], c["id_deleted_at"] = "", "", "2027-07-16T03:00:00Z"
	})
	res, _ = serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", map[string][]string{"format": {"print"}}))
	if !strings.Contains(res.Body, "ID details deleted on 2027-07-16") || strings.Contains(res.Body, "Signed: Marta") {
		t.Errorf("print after retention: %s", res.Body)
	}
}

// A blob copied from another row does not open: the card says unavailable.
func TestCheckinCardSwappedBlobIsUnavailable(t *testing.T) {
	cardHost(t, func(g1, g2, c map[string]any) {
		g1["sealed"], _ = sealGuest(42, 2, map[string]string{"document_no": "QR-4455-0307"})
	})
	res, _ := serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", nil))
	v := decodeCard(t, res)
	if v.Guests[0].Note != "unavailable" || len(v.Guests[0].Fields) != 0 {
		t.Errorf("guest 1 %+v", v.Guests[0])
	}
	if len(v.Guests[1].Fields) == 0 {
		t.Error("guest 2 lost its own fields")
	}
}

func TestCheckinCardSealUnavailableFailsOpen(t *testing.T) {
	h := cardHost(t, nil)
	h.openErr = &sdk.HostError{Code: sdk.ErrUnknownFunction, Message: "no sealing"}
	res, _ := serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", nil))
	v := decodeCard(t, res)
	if v.Guests[0].Note != "unavailable" || v.Guests[1].Note != "unavailable" {
		t.Errorf("guests %+v", v.Guests)
	}
}

func TestCheckinCardDeskNote(t *testing.T) {
	cardHost(t, func(g1, g2, c map[string]any) {
		g1["sealed"], g1["has_sealed"], g1["masked"] = "", false, map[string]string{"id": "desk"}
	})
	res, _ := serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", nil))
	if v := decodeCard(t, res); v.Guests[0].Note != "Document goes to the desk" {
		t.Errorf("guest 1 %+v", v.Guests[0])
	}
}

func TestCheckinCardList(t *testing.T) {
	h := cardHost(t, nil)
	res, _ := serve(adminReq("GET", routeAdminCheckinList, "editor", "", map[string][]string{"date": {"2027-06-12"}}))
	if res.Status != 200 {
		t.Fatalf("status %d", res.Status)
	}
	var out struct {
		Date     string           `json:"date"`
		Role     string           `json:"role"`
		Arrivals []map[string]any `json:"arrivals"`
		Settings map[string]any   `json:"settings"`
	}
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
		t.Fatal(err)
	}
	if out.Date != "2027-06-12" || out.Role != "editor" || len(out.Arrivals) != 1 || out.Arrivals[0]["status"] != "done" || out.Settings["preset"] != "es" {
		t.Errorf("list %+v", out)
	}
	// A bad date falls back to today.
	serve(adminReq("GET", routeAdminCheckinList, "owner", "", map[string][]string{"date": {"x'; DROP"}}))
	q := h.callsOf(sdk.FnDBQuery)
	if last := q[len(q)-1]; last.args[0] != "2027-06-10" {
		t.Errorf("date arg %v", last.args)
	}
	if res, _ := serve(adminReq("GET", routeAdminCheckinList, "", "", nil)); res.Status != 403 {
		t.Errorf("anonymous: %d", res.Status)
	}
	if len(h.callsOf(sdk.FnDataOpen)) != 0 {
		t.Error("the list opened sealed data")
	}
}

func TestCheckinCardQueriesPassGuard(t *testing.T) {
	h := cardHost(t, nil)
	serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", nil))
	serve(adminReq("GET", routeAdminCheckinList, "owner", "", nil))
	for _, c := range h.callsOf(sdk.FnDBQuery) {
		assertGuardWords(t, c.sql)
	}
}

// A cancelled booking's data goes at the earlier of check-out and the
// cancellation day, like the retention statements; the card says so.
func TestCheckinCardDeletesOnForCancelledBooking(t *testing.T) {
	h := cardHost(t, nil)
	inner := h.db
	h.db = func(c call) (string, error) {
		out, err := inner(c)
		if strings.Contains(c.sql, "'sealed', g.fields_sealed") {
			if !strings.Contains(c.sql, "cancelled_at::date") {
				t.Error("the card does not select the cancellation day")
			}
			out = strings.Replace(out, `"status":"confirmed"`, `"status":"cancelled","cancelled_on":"2027-05-01"`, 1)
		}
		return out, err
	}
	res, err := serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", nil))
	if err != nil {
		t.Fatal(err)
	}
	if v := decodeCard(t, res); v.DeletesOn != "2027-06-01" {
		t.Errorf("deletes on %q: want 2027-05-01 plus 30 days plus 1", v.DeletesOn)
	}
}

func TestRetentionDay(t *testing.T) {
	for _, c := range []struct{ status, out, cancelled, want string }{
		{"confirmed", "2027-06-15", "", "2027-06-15"},
		{"confirmed", "2027-06-15", "2027-05-01", "2027-06-15"},
		{"cancelled", "2027-06-15", "2027-05-01", "2027-05-01"},
		{"cancelled", "2027-06-15", "2027-07-01", "2027-06-15"},
		{"cancelled", "2027-06-15", "", "2027-06-15"},
	} {
		if got := retentionDay(c.status, c.out, c.cancelled); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

// The date the arrivals list opens on is today in the hotel's time zone, not
// the UTC date.
func TestCheckinListDefaultsToHotelToday(t *testing.T) {
	h := cardHost(t, nil)
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, 6, 10, 20, 0, 0, 0, time.UTC) }
	h.settings = strings.Replace(h.settings, `{`, `{"timezone":"Pacific/Auckland",`, 1)
	res, _ := serve(adminReq("GET", routeAdminCheckinList, "owner", "", nil))
	if res.Status != 200 || !strings.Contains(res.Body, `"date":"2027-06-11"`) {
		t.Errorf("status %d body %.80s", res.Status, res.Body)
	}
}
