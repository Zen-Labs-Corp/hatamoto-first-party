package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func sampleBooking() *flowBooking {
	return &flowBooking{
		ID: 7, Ref: "SB-ABCD2345", Secret: strings.Repeat("ab", 16), Status: "confirmed",
		StartsAt: "2027-01-15T10:00:00Z", EndsAt: "2027-01-15T11:45:00Z", StaffName: "Priya", ClientName: "Ana Souza",
		Items: []flowItem{
			{Name: "Root colour", Room: "Chair 1"},
			{Name: "Cut", Room: "Chair 1"},
		},
		Tests: []flowTest{{Name: "Colour test", StartsAt: "2027-01-12T09:00:00Z"}},
	}
}

func sampleEnv() mailEnv {
	set := defaultSettings()
	set.Address = "1 High Street, Springfield"
	set.Phone = "+1 555 0100"
	set.Timezone = "Europe/Paris"
	set.Loc, _ = time.LoadLocation("Europe/Paris")
	return mailEnv{set: set, origin: testOrigin, key: []byte("0123456789abcdef0123456789abcdef")}
}

func TestComposeConfirmationFacts(t *testing.T) {
	env := sampleEnv()
	doc, ok := composeDoc(mailConfirmation, "", sampleBooking(), env)
	if !ok {
		t.Fatal("no confirmation")
	}
	doc.To = "ana@example.test"
	m, _, err := doc.out()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Hello Ana,", "Services: Root colour + Cut", "When: Fri 15 Jan, 11:00 to 12:45", "With: Priya", "Room: Chair 1",
		"Test visit: Colour test, Tue 12 Jan, 10:00", "Booking: SB-ABCD2345",
		"Move or cancel your appointment: " + testOrigin + pathManage + "?t=", "Add to your calendar: " + testOrigin + routePrefix + "/ics/",
		"1 High Street, Springfield", "Phone: +1 555 0100", "A reminder comes the day before.",
	} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, m.Text)
		}
	}
	if m.Subject != "Your appointment on Fri 15 Jan, 11:00" {
		t.Errorf("subject = %q", m.Subject)
	}
	if !strings.Contains(m.HTML, `<a href="`+testOrigin+pathManage+"?t=") {
		t.Errorf("html lacks the manage link:\n%s", m.HTML)
	}
}

func TestComposeIsAServiceMessage(t *testing.T) {
	env := sampleEnv()
	for _, kind := range []string{mailConfirmation, mailChanged, mailReminder, mailCancelled, mailOwner} {
		b := sampleBooking()
		rest := ""
		switch kind {
		case mailReminder:
			rest = "1799999999"
			b.StartsAt = utcText(time.Unix(1799999999, 0))
		case mailCancelled:
			b.Status = "cancelled"
		case mailOwner:
			rest = "new"
		}
		doc, ok := composeDoc(kind, rest, b, env)
		if !ok {
			// the reminder needs a start in the future of the pinned clock
			t.Fatalf("%s: no mail", kind)
		}
		doc.To = "ana@example.test"
		m, _, _ := doc.out()
		all := strings.ToLower(m.Subject + m.Text + m.HTML)
		for _, word := range []string{"offer", "news", "subscribe", "discount", "% off", "unsubscribe", "marketing", "voucher"} {
			if strings.Contains(all, word) {
				t.Errorf("%s mail holds %q:\n%s", kind, word, m.Text)
			}
		}
		if strings.ContainsAny(m.Subject, "\r\n") {
			t.Errorf("%s subject is not one line", kind)
		}
	}
}

func TestComposeEscapesHTML(t *testing.T) {
	b := sampleBooking()
	b.ClientName = `<b>Ana</b> "x"`
	b.StaffName = `<script>alert(1)</script>`
	doc, ok := composeDoc(mailConfirmation, "", b, sampleEnv())
	if !ok {
		t.Fatal("no mail")
	}
	m, _, err := doc.out()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.HTML, "<b>") || strings.Contains(m.HTML, "<script>") {
		t.Errorf("html is not escaped:\n%s", m.HTML)
	}
	if !strings.Contains(m.HTML, "&lt;b&gt;") || !strings.Contains(m.HTML, "&lt;script&gt;") {
		t.Errorf("html lacks the escaped text:\n%s", m.HTML)
	}
}

func TestComposeStateChecks(t *testing.T) {
	env := sampleEnv() // the pinned clock is 2027-01-01 12:00 UTC
	b := func(status string) *flowBooking { x := sampleBooking(); x.Status = status; return x }
	startUnix := "1673776800" // 2023-01-15T10:00Z, not the booking's start
	cases := []struct {
		name, kind, rest string
		b                *flowBooking
		want             bool
	}{
		{"confirmation of a confirmed booking", mailConfirmation, "", b("confirmed"), true},
		{"confirmation of a cancelled booking", mailConfirmation, "", b("cancelled"), false},
		{"changed of a held booking", mailChanged, "1", b("held"), false},
		{"changed", mailChanged, "1", b("confirmed"), true},
		{"cancelled of a confirmed booking", mailCancelled, "", b("confirmed"), false},
		{"cancelled", mailCancelled, "", b("cancelled"), true},
		{"reminder for the booking's start", mailReminder, "1800007200", b("confirmed"), true},
		{"reminder for an old start", mailReminder, startUnix, b("confirmed"), false},
		{"reminder, not a number", mailReminder, "soon", b("confirmed"), false},
		{"owner new", mailOwner, "new", b("confirmed"), true},
		{"owner new of a cancelled booking", mailOwner, "new", b("cancelled"), false},
		{"owner moved", mailOwner, "moved:2", b("confirmed"), true},
		{"owner cancelled", mailOwner, "cancelled", b("cancelled"), true},
		{"owner cancelled while confirmed", mailOwner, "cancelled", b("confirmed"), false},
		{"unknown kind", "marketing", "", b("confirmed"), false},
	}
	for _, c := range cases {
		if _, ok := composeDoc(c.kind, c.rest, c.b, env); ok != c.want {
			t.Errorf("%s: ok = %v, want %v", c.name, ok, c.want)
		}
	}
	// A reminder whose start matches and lies ahead is sent; one that started is not.
	future := sampleBooking()
	future.StartsAt = "2027-01-15T10:00:00Z"
	if _, ok := composeDoc(mailReminder, "1800007200", future, env); !ok {
		t.Error("the reminder for the current start is not sent")
	}
	past := sampleBooking()
	past.StartsAt = "2026-12-31T10:00:00Z"
	if _, ok := composeDoc(mailReminder, "1798711200", past, env); ok {
		t.Error("a reminder for a visit in the past is sent")
	}
}

func TestComposeWithoutSiteAddressHasNoLinks(t *testing.T) {
	env := sampleEnv()
	env.origin, env.key = "", nil
	doc, ok := composeDoc(mailConfirmation, "", sampleBooking(), env)
	if !ok || len(doc.Links) != 0 {
		t.Fatalf("ok=%v links=%v", ok, doc.Links)
	}
}

func TestCancelledMailLeavesTheTestVisitOut(t *testing.T) {
	b := sampleBooking()
	b.Status = "cancelled"
	doc, _ := composeDoc(mailCancelled, "", b, sampleEnv())
	for _, r := range doc.Rows {
		if r[0] == "Test visit" {
			t.Error("a cancelled booking lists its test visit")
		}
	}
	if len(doc.Links) != 0 {
		t.Error("a cancelled booking carries links")
	}
}

func TestSplitMailRef(t *testing.T) {
	for ref, want := range map[string]struct {
		id   int64
		rest string
		ok   bool
	}{
		"12":                   {12, "", true},
		"12:3":                 {12, "3", true},
		"12:moved:2":           {12, "moved:2", true},
		"12:1800007200":        {12, "1800007200", true},
		"x:1":                  {0, "", false},
		"":                     {0, "", false},
		"0":                    {0, "", false},
		"-4:new":               {0, "", false},
		"99999999999999999999": {0, "", false},
	} {
		id, rest, ok := splitMailRef(ref)
		if ok != want.ok || (ok && (id != want.id || rest != want.rest)) {
			t.Errorf("splitMailRef(%q) = %d %q %v", ref, id, rest, ok)
		}
	}
}

func TestMailSQLHasNoGuardWord(t *testing.T) {
	for _, s := range []string{queueRemindersSQL, claimMailSQL, bookingByIDSQL, bookingBySecretSQL} {
		assertGuardWords(t, s)
	}
}

func TestMailCronOnlyLogsErrors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "ana@example.test is down"}
	}
	mailCron(time.Minute)
	if len(h.logs) == 0 {
		t.Fatal("nothing logged")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") || !strings.HasPrefix(l, "service-booking mail ") || !strings.HasSuffix(l, "failed: "+sdk.ErrUnavailable) {
			t.Errorf("log line %q", l)
		}
	}
}

func TestMailCronStopsAtTheBudget(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"expired":0,"due":0}`, nil }
	clock(t, time.Hour)
	mailCron(time.Minute)
	if n := len(h.dbCalls()); n > 1 {
		t.Errorf("%d db calls after the budget was used", n)
	}
}

func TestQueueRemindersIsOneStatementOnTheGoClock(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"due":0,"queued":0}`, nil }
	if err := queueReminders(time.Date(2027, 1, 14, 10, 1, 0, 0, time.UTC), 24); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].args[0] != "2027-01-14T10:01:00Z" || c[0].args[1] != int64(24) && c[0].args[1] != 24 {
		t.Fatalf("calls = %+v", c)
	}
	if strings.Contains(c[0].sql, "now()") {
		t.Error("the reminder due time reads the database clock")
	}
}

func visitBooking() *flowBooking {
	b := sampleBooking()
	b.Tests = nil
	b.Location, b.Address, b.Postcode = locCustomer, "12 Elm Road, Kelford", "KF1 4RD"
	b.WindowStart, b.WindowEnd = "2027-01-15T08:00:00Z", "2027-01-15T12:00:00Z"
	return b
}

// The client's mail names the window and the address, never the start; the
// owner's has the start, the window and the postcode, and no address.
func TestComposeVisitRows(t *testing.T) {
	env := sampleEnv()
	text := func(kind, rest string) (string, string) {
		doc, ok := composeDoc(kind, rest, visitBooking(), env)
		if !ok {
			t.Fatalf("no %s mail", kind)
		}
		doc.To = "ana@example.test"
		m, _, err := doc.out()
		if err != nil {
			t.Fatal(err)
		}
		return m.Subject, m.Text
	}
	for _, kind := range []string{mailConfirmation, mailChanged, mailReminder} {
		rest := ""
		if kind == mailReminder {
			rest = strconv.FormatInt(visitBooking().start().Unix(), 10) // the pinned clock is before it
		}
		subject, body := text(kind, rest)
		if !strings.Contains(subject, "arrival 9am to 1pm") || strings.Contains(subject, "11:00") {
			t.Errorf("%s subject = %q", kind, subject)
		}
		for _, want := range []string{"When: Arrival 9am to 1pm on Fri 15 Jan", "Where: 12 Elm Road, Kelford, KF1 4RD"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q:\n%s", kind, want, body)
			}
		}
		if strings.Contains(body, "11:00") || strings.Contains(body, "Postcode:") {
			t.Errorf("%s shows the start or a postcode row:\n%s", kind, body)
		}
	}
	subject, body := text(mailOwner, "new")
	for _, want := range []string{"When: Fri 15 Jan, 11:00 to 12:45", "Arrival window: 9am to 1pm", "Postcode: KF1 4RD"} {
		if !strings.Contains(body, want) {
			t.Errorf("owner mail lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Elm Road") || strings.Contains(subject, "Elm") {
		t.Errorf("the owner mail carries the address:\n%s", body)
	}
}

func TestComposeAfterVisit(t *testing.T) {
	on := sampleEnv()
	on.set.AfterVisitEmail, on.set.ReviewURL = true, "https://reviews.example/kelford"
	doc, ok := composeDoc(mailAfterVisit, "", sampleBooking(), on)
	if !ok || doc.Subject != "Thank you for your visit" || len(doc.Links) != 1 || doc.Links[0] != [2]string{"Leave a review", "https://reviews.example/kelford"} {
		t.Fatalf("after-visit doc = %+v, %v", doc, ok)
	}
	for _, status := range []string{"arrived", "done"} {
		b := sampleBooking()
		b.Status = status
		if _, ok := composeDoc(mailAfterVisit, "", b, on); !ok {
			t.Errorf("status %s is dropped", status)
		}
	}
	for _, status := range []string{"cancelled", "no_show", "held", "expired"} {
		b := sampleBooking()
		b.Status = status
		if _, ok := composeDoc(mailAfterVisit, "", b, on); ok {
			t.Errorf("status %s is mailed", status)
		}
	}
	off := on
	off.set.AfterVisitEmail = false
	if _, ok := composeDoc(mailAfterVisit, "", sampleBooking(), off); ok {
		t.Error("mailed with the setting off")
	}
	noURL := on
	noURL.set.ReviewURL = ""
	if _, ok := composeDoc(mailAfterVisit, "", sampleBooking(), noURL); ok {
		t.Error("mailed without a review address")
	}
}

// With discreet messages on, no page, mail or calendar text names a service,
// and each carries the neutral title instead.
func TestDiscreetMessagesHideServiceNames(t *testing.T) {
	env := sampleEnv()
	env.set.DiscreetMessages = true
	env.set.AfterVisitEmail, env.set.ReviewURL = true, "https://reviews.example/kelford"
	names := []string{"Root colour", "Cut", "Colour test"}
	check := func(what, text string) {
		t.Helper()
		for _, n := range names {
			if strings.Contains(text, n) {
				t.Errorf("%s names %q:\n%s", what, n, text)
			}
		}
		if !strings.Contains(text, "Appointment with Priya") {
			t.Errorf("%s lacks the neutral title:\n%s", what, text)
		}
	}
	for _, kind := range []string{mailConfirmation, mailChanged, mailReminder, mailCancelled, mailOwner} {
		b := sampleBooking()
		rest := ""
		switch kind {
		case mailReminder:
			rest = "1799999999"
			b.StartsAt = utcText(time.Unix(1799999999, 0))
		case mailCancelled:
			b.Status = "cancelled"
		case mailOwner:
			rest = "new"
		}
		doc, ok := composeDoc(kind, rest, b, env)
		if !ok {
			t.Fatalf("%s: no mail", kind)
		}
		doc.To = "ana@example.test"
		m, _, _ := doc.out()
		check(kind, m.Subject+"\n"+m.Text+"\n"+m.HTML)
	}
	fee := clientDoc("No-show fee", "A fee applies.", sampleBooking(), env)
	check("fee mail", strings.Join(fee.Lead, "\n")+fee.text())
	b, set := icsSample()
	set.DiscreetMessages = true
	check("ics", strings.ReplaceAll(unfoldICS(writeICS(b, set, "h", time.Now())), "SUMMARY:Appointment with Priya", "")+"Appointment with Priya")
	if !strings.Contains(unfoldICS(writeICS(b, set, "h", time.Now())), "SUMMARY:Appointment with Priya") {
		t.Error("ics summary is not the neutral title")
	}
	c := confirmedContent(env.set, sampleBooking(), env.key)
	if c["services"] != "Appointment with Priya" {
		t.Errorf("confirmed services = %v", c["services"])
	}
	if tests, _ := c["tests"].([]map[string]any); len(tests) != 1 || tests[0]["name"] != "Appointment with Priya" {
		t.Errorf("confirmed tests = %v", c["tests"])
	}
	if got := discreetTitle(&flowBooking{}); got != "Appointment" {
		t.Errorf("no team member: %q", got)
	}
}
