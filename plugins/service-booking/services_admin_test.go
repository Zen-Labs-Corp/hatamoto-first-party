package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const goodServiceBody = `{"op":"save","row":{"service_id":"svc-root","payment_mode":"deposit","deposit_percent":null,
 "deposit_cents":2000,"noshow_fee_cents":null,"buffer_after_minutes":15,"bookable_online":true,
 "requires_service_id":"","requires_lead_hours":null,"requires_valid_days":null,
 "resource_ids":[3],"staff":[{"staff_id":1,"duration_minutes":null,"price_cents":6400}]}}`

func TestServiceListForOwnerAndEditor(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"deposit_percent_default":30,"test_lead_hours":24,"test_valid_days":90}`
	h.answer = func(call) (string, error) {
		return `[{"service_id":"svc-root","name":"Root colour","resource_ids":[3],"staff":[]}]`, nil
	}
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		code, body := adminGet(t, "/admin/services", u, nil)
		d, _ := body["defaults"].(map[string]any)
		if rs, _ := body["services"].([]any); code != http.StatusOK || len(rs) != 1 || d["deposit_percent_default"] != 30.0 ||
			d["test_lead_hours"] != 24.0 || d["test_valid_days"] != 90.0 {
			t.Errorf("%d %v", code, body)
		}
	}
	if code, _ := adminGet(t, "/admin/services", nil, nil); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
}

func TestServiceWriteRefusesEditorAndAnonymous(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := adminPost(t, "/admin/services", nil, asEditor, goodServiceBody); code != http.StatusForbidden {
		t.Errorf("editor = %d", code)
	}
	if code, _ := adminPost(t, "/admin/services", nil, nil, goodServiceBody); code != http.StatusForbidden {
		t.Errorf("anonymous = %d", code)
	}
	if len(h.calls) != 0 {
		t.Error("a refused request reached the database")
	}
}

func TestServiceWriteValidation(t *testing.T) {
	h := newFakeHost(t)
	row := func(extra string) string {
		return `{"op":"save","row":{"service_id":"svc-root","payment_mode":"none","buffer_after_minutes":0,"bookable_online":true` + extra + `}}`
	}
	cases := []struct{ name, body, msg string }{
		{"delete", `{"op":"delete","row":{"service_id":"svc-root"}}`, "a service is removed by deleting its page"},
		{"bad op", `{"op":"drop","row":{}}`, "op is save or delete"},
		{"bad id", strings.Replace(row(""), "svc-root", "a b", 1), "pick a service"},
		{"bad mode", strings.Replace(row(""), `"none"`, `"full"`, 1), "payment is none, deposit or card"},
		{"amount without deposit", row(`,"deposit_cents":100`), "a deposit amount needs the deposit payment"},
		{"percent without deposit", row(`,"deposit_percent":10`), "a deposit amount needs the deposit payment"},
		{"percent range", strings.Replace(row(`,"deposit_percent":101`), `"none"`, `"deposit"`, 1), "the deposit percent is 0 to 100"},
		{"cents range", strings.Replace(row(`,"deposit_cents":10000001`), `"none"`, `"deposit"`, 1), "amounts are 0 to 10000000 cents"},
		{"noshow range", row(`,"noshow_fee_cents":-1`), "amounts are 0 to 10000000 cents"},
		{"card without fee", strings.Replace(row(""), `"none"`, `"card"`, 1), "card on file needs a no-show fee"},
		{"card fee zero", strings.Replace(row(`,"noshow_fee_cents":0`), `"none"`, `"card"`, 1), "card on file needs a no-show fee"},
		{"buffer step", strings.Replace(row(""), `"buffer_after_minutes":0`, `"buffer_after_minutes":7`, 1), "the buffer is 0 to 240 minutes in steps of 5"},
		{"buffer max", strings.Replace(row(""), `"buffer_after_minutes":0`, `"buffer_after_minutes":245`, 1), "the buffer is 0 to 240 minutes in steps of 5"},
		{"bookable missing", `{"op":"save","row":{"service_id":"svc-root","payment_mode":"none"}}`, "bookable_online is true or false"},
		{"requires self", row(`,"requires_service_id":"svc-root"`), "a service cannot need itself"},
		{"requires bad", row(`,"requires_service_id":"a b"`), "the required service is not valid"},
		{"lead", row(`,"requires_lead_hours":721`), "the test lead time is 0 to 720 hours"},
		{"valid", row(`,"requires_valid_days":0`), "the test validity is 1 to 730 days"},
		{"dup rooms", row(`,"resource_ids":[1,1]`), "rooms are distinct positive ids"},
		{"room zero", row(`,"resource_ids":[0]`), "rooms are distinct positive ids"},
		{"dup staff", row(`,"staff":[{"staff_id":1},{"staff_id":1}]`), "people are distinct positive ids"},
		{"staff duration", row(`,"staff":[{"staff_id":1,"duration_minutes":7}]`), "a person's duration is 5 to 600 minutes in steps of 5"},
		{"staff price", row(`,"staff":[{"staff_id":1,"price_cents":-1}]`), "a person's price is 0 to 10000000 cents"},
		{"unknown key", row(`,"colour":"red"`), "bad request"},
		{"unknown staff key", row(`,"staff":[{"staff_id":1,"x":1}]`), "bad request"},
	}
	for _, c := range cases {
		code, body := adminPost(t, "/admin/services", nil, asOwner, c.body)
		if code != http.StatusBadRequest || body["error"] != c.msg {
			t.Errorf("%s: %d %v, want 400 %q", c.name, code, body["error"], c.msg)
		}
	}
	tooMany := make([]string, 51)
	for i := range tooMany {
		tooMany[i] = itoa(int64(i + 1))
	}
	if code, _ := adminPost(t, "/admin/services", nil, asOwner, row(`,"resource_ids":[`+strings.Join(tooMany, ",")+`]`)); code != http.StatusBadRequest {
		t.Errorf("51 rooms = %d", code)
	}
	if len(h.calls) != 0 {
		t.Errorf("a bad request reached the database: %d calls", len(h.calls))
	}
}

func TestValidateServiceCardNeedsFee(t *testing.T) {
	fee := func(v int64) *int64 { return &v }
	yes := true
	row := serviceRowIn{ServiceID: "svc-root", PaymentMode: "card", Bookable: &yes}
	if got := validateServiceRow(row); got != "card on file needs a no-show fee" {
		t.Errorf("no fee: %q", got)
	}
	row.NoShowFee = fee(0)
	if got := validateServiceRow(row); got != "card on file needs a no-show fee" {
		t.Errorf("fee 0: %q", got)
	}
	row.NoShowFee = fee(2000)
	if got := validateServiceRow(row); got != "" {
		t.Errorf("fee 2000: %q", got)
	}
}

func TestServiceSaveSendsJSONArrays(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"service_ok":true,"requires_ok":true,"unknown_resources":0,"unknown_staff":0}`, nil
	}
	code, body := adminPost(t, "/admin/services", nil, asOwner, goodServiceBody)
	if code != http.StatusOK || body["service_id"] != "svc-root" {
		t.Fatalf("%d %v", code, body)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if strings.Contains(strings.ToUpper(c.sql), "DELETE FROM SBK_SERVICES") {
		t.Error("a service is never deleted")
	}
	if len(c.args) != 17 || c.args[14] != modeInPerson || c.args[15] != "" || c.args[16] != requiresOffer || c.args[12] != locBusiness || c.args[13] != nil || c.args[0] != "svc-root" || c.args[1] != "deposit" || c.args[3] == nil || c.args[7] != nil ||
		c.args[10] != "[3]" || c.args[11] != `[{"staff_id":1,"duration_minutes":null,"price_cents":6400}]` {
		t.Errorf("args = %#v", c.args)
	}
}

func TestServiceWriteVisitRules(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"service_ok":true,"requires_ok":true,"unknown_resources":0,"unknown_staff":0}`, nil
	}
	save := func(extra string) call {
		h.calls = nil
		body := `{"op":"save","row":{"service_id":"svc-survey","payment_mode":"none","buffer_after_minutes":0,"bookable_online":true` + extra + `}}`
		if code, b := adminPost(t, "/admin/services", nil, asOwner, body); code != http.StatusOK {
			t.Fatalf("%d %v", code, b)
		}
		return h.dbCalls()[0]
	}
	defaults := `[{"label":"8am to 12pm","start":"08:00","end":"12:00"},{"label":"12pm to 4pm","start":"12:00","end":"16:00"}]`
	if c := save(`,"location":"at_customer","arrival_windows":` + defaults); c.args[12] != locCustomer || c.args[13] != nil {
		t.Errorf("default windows are stored as NULL: %#v", c.args[12:])
	}
	custom := `[{"label":"Morning","start":"07:00","end":"11:00"}]`
	if c := save(`,"location":"at_customer","arrival_windows":` + custom); c.args[13] != `[{"label":"Morning","start":"07:00","end":"11:00"}]` {
		t.Errorf("custom windows: %#v", c.args[13])
	}
	if c := save(`,"location":"at_business","arrival_windows":` + custom); c.args[12] != locBusiness || c.args[13] != nil {
		t.Errorf("at the business drops windows: %#v", c.args[12:])
	}
	h.calls = nil
	for _, extra := range []string{`,"location":"at_customer","resource_ids":[3],"arrival_windows":` + defaults, `,"location":"at_customer"`} {
		body := `{"op":"save","row":{"service_id":"svc-survey","payment_mode":"none","buffer_after_minutes":0,"bookable_online":true` + extra + `}}`
		if code, _ := adminPost(t, "/admin/services", nil, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d", extra, code)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused visit rule reached the database")
	}
}

func TestServiceWriteModeRules(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"service_ok":true,"requires_ok":true,"unknown_resources":0,"unknown_staff":0}`, nil
	}
	post := func(extra string) (int, map[string]any) {
		body := `{"op":"save","row":{"service_id":"svc-survey","payment_mode":"none","buffer_after_minutes":0,"bookable_online":true` + extra + `}}`
		return adminPost(t, "/admin/services", nil, asOwner, body)
	}
	if code, b := post(`,"mode":"video","intake_form":"first-visit","requires_service_id":"svc-root","requires_mode":"only_after"`); code != http.StatusOK {
		t.Fatalf("valid save: %d %v", code, b)
	}
	c := h.dbCalls()[0]
	if c.args[14] != "video" || c.args[15] != "first-visit" || c.args[16] != "only_after" {
		t.Errorf("mode args = %#v", c.args[14:])
	}
	assertGuardWords(t, c.sql)
	h.calls = nil
	bad := []struct{ name, extra, msg string }{
		{"unknown mode", `,"mode":"phone"`, "an appointment is in person, by video or either"},
		{"video at customer", `,"mode":"video","location":"at_customer","arrival_windows":[{"label":"Morning","start":"07:00","end":"11:00"}]`, "A visit at the customer's address cannot be a video appointment."},
		{"either at customer", `,"mode":"either","location":"at_customer","arrival_windows":[{"label":"Morning","start":"07:00","end":"11:00"}]`, "A visit at the customer's address cannot be a video appointment."},
		{"upper form", `,"intake_form":"First"`, "Form slug: lowercase letters, digits and dashes."},
		{"dash first", `,"intake_form":"-a"`, "Form slug: lowercase letters, digits and dashes."},
		{"long form", `,"intake_form":"` + strings.Repeat("a", 64) + `"`, "Form slug: lowercase letters, digits and dashes."},
		{"unknown requires mode", `,"requires_service_id":"svc-root","requires_mode":"never"`, "if missing is offer or only after"},
		{"only after alone", `,"requires_mode":"only_after"`, "only after needs a required service"},
	}
	for _, b := range bad {
		code, body := post(b.extra)
		if code != http.StatusBadRequest || body["error"] != b.msg {
			t.Errorf("%s: %d %v, want 400 %q", b.name, code, body["error"], b.msg)
		}
	}
	if len(h.calls) != 0 {
		t.Error("a refused mode rule reached the database")
	}
}

func TestServiceSaveOutcomes(t *testing.T) {
	h := newFakeHost(t)
	cases := []struct {
		answer string
		code   int
		msg    string
	}{
		{`{"service_ok":false,"requires_ok":true,"unknown_resources":0,"unknown_staff":0}`, http.StatusNotFound, "service not found"},
		{`{"service_ok":true,"requires_ok":false,"unknown_resources":0,"unknown_staff":0}`, http.StatusBadRequest, "the required service does not exist"},
		{`{"service_ok":true,"requires_ok":true,"unknown_resources":1,"unknown_staff":0}`, http.StatusBadRequest, "unknown room"},
		{`{"service_ok":true,"requires_ok":true,"unknown_resources":0,"unknown_staff":2}`, http.StatusBadRequest, "unknown staff member"},
	}
	for _, c := range cases {
		h.answer = func(call) (string, error) { return c.answer, nil }
		code, body := adminPost(t, "/admin/services", nil, asOwner, goodServiceBody)
		if code != c.code || body["error"] != c.msg {
			t.Errorf("%s: %d %v", c.msg, code, body)
		}
	}
}

func TestPGServiceRules(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes) VALUES ('svc-root', 'Root colour', 60), ('svc-test', 'Test visit', 15)`)
	seed(t, e, `INSERT INTO sbk_staff (name) VALUES ('Priya'), ('Sam')`)
	seed(t, e, `INSERT INTO sbk_resources (name) VALUES ('Room 1'), ('Room 2')`)
	save := func(extra string) (int, map[string]any) {
		return adminPost(t, "/admin/services", nil, asOwner,
			`{"op":"save","row":{"service_id":"svc-root","payment_mode":"card","noshow_fee_cents":2000,"buffer_after_minutes":15,"bookable_online":false`+extra+`}}`)
	}
	if code, body := save(`,"resource_ids":[1,2],"staff":[{"staff_id":1,"price_cents":6400},{"staff_id":2,"duration_minutes":90}]`); code != http.StatusOK {
		t.Fatalf("first save: %d %v", code, body)
	}
	if code, body := save(`,"requires_service_id":"svc-test","requires_lead_hours":12,"resource_ids":[2],"staff":[{"staff_id":1,"price_cents":7000}]`); code != http.StatusOK {
		t.Fatalf("second save: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_staff_services WHERE service_id = 'svc-root'`); n != 1 {
		t.Errorf("%d staff rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_staff_services WHERE staff_id = 1 AND price_cents = 7000 AND duration_minutes IS NULL`); n != 1 {
		t.Error("the remaining override was not updated")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_service_resources WHERE service_id = 'svc-root' AND resource_id = 2`); n != 1 {
		t.Error("room 2 missing")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_service_resources`); n != 1 {
		t.Errorf("%d room rows, want 1", n)
	}
	if code, _ := save(`,"requires_service_id":"svc-root"`); code != http.StatusBadRequest {
		t.Errorf("requires self = %d", code)
	}
	if code, _ := save(`,"requires_service_id":"nope"`); code != http.StatusBadRequest {
		t.Errorf("requires unknown = %d", code)
	}
	if code, _ := save(`,"resource_ids":[9]`); code != http.StatusBadRequest {
		t.Errorf("unknown room = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_staff_services`); n != 1 {
		t.Error("a refused save changed the staff rows")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_services WHERE service_id = 'svc-root' AND payment_mode = 'card'
      AND buffer_after_minutes = 15 AND NOT bookable_online AND requires_service_id = 'svc-test' AND requires_lead_hours = 12`); n != 1 {
		t.Error("rules not stored")
	}
	if code, _ := adminPost(t, "/admin/services", nil, asOwner, `{"op":"save","row":{"service_id":"ghost","payment_mode":"none","buffer_after_minutes":0,"bookable_online":true}}`); code != http.StatusNotFound {
		t.Errorf("unknown service = %d", code)
	}
	code, body := adminGet(t, "/admin/services", asEditor, nil)
	svcs, _ := body["services"].([]any)
	if code != http.StatusOK || len(svcs) != 2 {
		t.Fatalf("list: %d %v", code, body)
	}
	for _, s := range svcs {
		m := s.(map[string]any)
		if m["service_id"] == "svc-root" && (m["payment_mode"] != "card" || len(m["staff"].([]any)) != 1 || len(m["resource_ids"].([]any)) != 1) {
			t.Errorf("read back = %v", m)
		}
	}
}

func TestPGServiceVisitRules(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes) VALUES ('svc-root', 'Root colour', 60)`)
	save := func(extra string) (int, map[string]any) {
		return adminPost(t, "/admin/services", nil, asOwner,
			`{"op":"save","row":{"service_id":"svc-root","payment_mode":"none","buffer_after_minutes":0,"bookable_online":true`+extra+`}}`)
	}
	if code, body := save(`,"location":"at_customer","arrival_windows":[{"label":"Morning","start":"07:00","end":"11:00"}]`); code != http.StatusOK {
		t.Fatalf("visit rules: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_services WHERE service_id = 'svc-root' AND location = 'at_customer'
      AND arrival_windows->0->>'label' = 'Morning'`); n != 1 {
		t.Error("visit rules not stored")
	}
	if code, body := save(``); code != http.StatusOK {
		t.Fatalf("back to the business: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_services WHERE service_id = 'svc-root' AND location = 'at_business' AND arrival_windows IS NULL`); n != 1 {
		t.Error("windows not cleared")
	}
	code, body := adminGet(t, "/admin/services", asEditor, nil)
	if svcs, _ := body["services"].([]any); code != http.StatusOK || len(svcs) != 1 ||
		svcs[0].(map[string]any)["location"] != locBusiness || len(svcs[0].(map[string]any)["arrival_windows"].([]any)) != 2 {
		t.Errorf("list: %d %v", code, body)
	}
}
