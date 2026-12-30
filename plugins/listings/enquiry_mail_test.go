package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func TestSubjectPerKind(t *testing.T) {
	s := defaultSettings()
	e := &entryRef{Name: "4 Orchard Row", Attributes: map[string]any{"town": "Kingsbridge"}}
	for kind, want := range map[string]string{
		"viewing": "Viewing request: 4 Orchard Row, Kingsbridge",
		"info":    "Question: 4 Orchard Row, Kingsbridge",
		"offer":   "Offer: 4 Orchard Row, Kingsbridge",
		"":        "Enquiry: 4 Orchard Row, Kingsbridge",
	} {
		if got := staffSubject(s, kind, e, ""); got != want {
			t.Errorf("subject(%q) = %q, want %q", kind, got, want)
		}
	}
	s.VisitLabel = "Appointment"
	if got := staffSubject(s, "viewing", e, ""); got != "Appointment request: 4 Orchard Row, Kingsbridge" {
		t.Errorf("custom label subject = %q", got)
	}
	if got := staffSubject(s, "info", nil, "Example Homes"); got != "Question: Example Homes" {
		t.Errorf("no entry subject = %q", got)
	}
	if got := staffSubject(s, "info", nil, ""); got != "Question" {
		t.Errorf("no entry, no site subject = %q", got)
	}
}

func TestSubjectLeadKinds(t *testing.T) {
	s := defaultSettings()
	e := &entryRef{Name: "4 Orchard Row", Attributes: map[string]any{"town": "Kingsbridge"}}
	for _, c := range []struct {
		kind string
		e    *entryRef
		site string
		want string
	}{
		{"test_drive", e, "Example Homes", "Test drive: 4 Orchard Row, Kingsbridge"},
		{"finance", e, "Example Homes", "Finance: 4 Orchard Row, Kingsbridge"},
		{"finance", nil, "Example Homes", "Finance: Example Homes"},
		{"part_exchange", nil, "Example Homes", "Part exchange: Example Homes"},
		{"part_exchange", nil, "", "Part exchange"},
		{"ann_visitor", e, "", "Enquiry: 4 Orchard Row, Kingsbridge"},
	} {
		if got := staffSubject(s, c.kind, c.e, c.site); got != c.want {
			t.Errorf("subject(%q) = %q, want %q", c.kind, got, c.want)
		}
	}
}

func TestStaffMailWithoutEntryNamesSite(t *testing.T) {
	h := newMailHost(t)
	h.siteInfo = `{"title":"Example Homes"}`
	ev := sdk.FormSubmittedEvent{SubmissionID: "s1", Fields: map[string]any{"name": "Ann", "email": "ann@example.com"}}
	sendEnquiryMails(defaultSettings(), route{Kind: "contact", To: "jo@example.com"}, nil, "part_exchange", ev, true)
	if len(h.sent) == 0 || h.sent[0].Subject != "Part exchange: Example Homes" {
		t.Fatalf("sent = %+v", h.sent)
	}
	if strings.Contains(h.sent[0].Subject+h.sent[0].Text+h.sent[0].HTML, "your site") {
		t.Errorf("staff mail says your site: %+v", h.sent[0])
	}
}

func TestMailSubjectIsOneLine(t *testing.T) {
	h := newMailHost(t)
	e := &entryRef{Name: "4 Orchard\r\nBcc: x@example.com Row"}
	if err := sendMail(outMail{To: "jo@example.com", Subject: staffSubject(defaultSettings(), "info", e, "")}); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(h.sent[0].Subject, "\r\n") {
		t.Errorf("subject = %q", h.sent[0].Subject)
	}
	long := outMail{To: "jo@example.com", Subject: strings.Repeat("x", 500)}
	_ = sendMail(long)
	if n := len(h.sent[1].Subject); n != 200 {
		t.Errorf("subject length %d", n)
	}
}

func TestMailCode(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, "sent"},
		{&sdk.HostError{Code: sdk.ErrUnavailable}, "unavailable"},
		{&sdk.HostError{Code: sdk.ErrRateLimited}, "rate_limited"},
		{&sdk.HostError{Code: sdk.ErrInvalidArgument}, "failed"},
	} {
		if got := mailCode(c.err); got != c.want {
			t.Errorf("mailCode(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

func TestStaffBodyEscapesHTML(t *testing.T) {
	ev := sdk.FormSubmittedEvent{SubmissionID: "s1", Fields: map[string]any{
		"name": "<script>alert(1)</script>", "message": "<b>hi</b>", "email": "ann@example.com",
	}}
	text, html := staffBody(defaultSettings(), &entryRef{Name: "4 Orchard Row"}, "info", ev, "")
	if strings.Contains(html, "<script>") || strings.Contains(html, "<b>hi") || !strings.Contains(html, "&lt;script&gt;") {
		t.Errorf("html not escaped: %s", html)
	}
	if !strings.Contains(text, "<script>alert(1)</script>") || !strings.Contains(text, "Reply to the enquirer at ann@example.com") {
		t.Errorf("text = %s", text)
	}
}

func TestFormatPrice(t *testing.T) {
	for _, c := range []struct {
		minor    int64
		currency string
		want     string
	}{
		{42500000, "GBP", "£425,000"},
		{115050, "EUR", "€1,150.50"},
		{120000, "CHF", "CHF 1,200"},
		{500, "USD", "$5"},
		{7, "GBP", "£0.07"},
		{123456700, "GBP", "£1,234,567"},
	} {
		if got := formatPrice(c.minor, c.currency); got != c.want {
			t.Errorf("formatPrice(%d, %s) = %q, want %q", c.minor, c.currency, got, c.want)
		}
	}
}

func TestCardPhotoRules(t *testing.T) {
	s := defaultSettings()
	for _, c := range []struct {
		name, url, gallery, want string
	}{
		{"https kept", "", `["https://cdn.example/a.jpg"]`, "https://cdn.example/a.jpg"},
		{"path with origin", "https://site.example/entries/x", `["/media/x.jpg"]`, "https://site.example/media/x.jpg"},
		{"path without origin", "/entries/x", `["/media/x.jpg"]`, ""},
		{"media id", "https://site.example/entries/x", `["c1"]`, ""},
		{"http refused", "", `["http://cdn.example/a.jpg"]`, ""},
		{"scheme relative", "https://site.example/entries/x", `["//evil.example/a.jpg"]`, ""},
		{"empty", "https://site.example/entries/x", `[]`, ""},
		{"not a list", "https://site.example/entries/x", `"/media/x.jpg"`, ""},
	} {
		var g any
		if err := jsonInto(c.gallery, &g); err != nil {
			t.Fatal(err)
		}
		got := cardOf(s, &entryRef{Name: "4 Orchard Row", URL: c.url, Attributes: map[string]any{"gallery": g}}).Photo
		if got != c.want {
			t.Errorf("%s: photo = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestReplyHasNoSubmitterText(t *testing.T) {
	e := &entryRef{Name: "Flat 2, The Maltings", URL: "https://site.example/entries/flat-2", Attributes: map[string]any{"price": 1150.5}}
	s := defaultSettings()
	s.Currency = "EUR"
	subject, text, html := replyBody(s, e)
	if subject != "Thanks, we have your request" || !strings.Contains(text, "€1,150.50") || !strings.Contains(html, "Flat 2, The Maltings") {
		t.Errorf("reply = %q %q %q", subject, text, html)
	}
	if !strings.Contains(html, `href="https://site.example/entries/flat-2"`) {
		t.Errorf("no link: %s", html)
	}
}

func TestMailSubjectCapIsBytesOnRuneBoundary(t *testing.T) {
	h := newMailHost(t)
	// 100 three-byte runes: 300 bytes, so the cap falls inside a rune at 200.
	_ = sendMail(outMail{To: "jo@example.com", Subject: strings.Repeat("家", 100)})
	got := h.sent[0].Subject
	if len(got) > 200 || !utf8.ValidString(got) || got != strings.Repeat("家", 66) {
		t.Errorf("subject = %d bytes, %q", len(got), got)
	}
}

func TestSubjectTownNotRepeated(t *testing.T) {
	s := defaultSettings()
	for _, c := range []struct{ name, town, want string }{
		{"4 Orchard Row", "Kingsbridge", "Enquiry: 4 Orchard Row, Kingsbridge"},
		{"4 Orchard Row, Kingsbridge", "Kingsbridge", "Enquiry: 4 Orchard Row, Kingsbridge"},
		{"4 Orchard Row, KINGSBRIDGE", " kingsbridge ", "Enquiry: 4 Orchard Row, KINGSBRIDGE"},
		{"4 Orchard Row", "", "Enquiry: 4 Orchard Row"},
	} {
		e := &entryRef{Name: c.name, Attributes: map[string]any{"town": c.town}}
		if got := staffSubject(s, "", e, ""); got != c.want {
			t.Errorf("name %q town %q: got %q, want %q", c.name, c.town, got, c.want)
		}
	}
}

func TestAutoReplyCapPerAddress(t *testing.T) {
	h := newMailHost(t)
	h.siteInfo = `{"title":"Example Homes"}`
	clock := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return clock }
	rt := route{Kind: "contact", To: "jo@example.com"}
	send := func(addr string) mailStatus {
		ev := sdk.FormSubmittedEvent{SubmissionID: "s1", Fields: map[string]any{"name": "Ann", "email": addr}}
		return sendEnquiryMails(defaultSettings(), rt, nil, "info", ev, true)
	}
	count := func(to string) int {
		n := 0
		for _, m := range h.sent {
			if m.To == to {
				n++
			}
		}
		return n
	}
	var last mailStatus
	for i, addr := range []string{"Ann@Example.com", "ann@example.com", "ann@example.com", "ANN@example.com"} {
		last = send(addr)
		if want := i < 3; (last.Reply == statusSent) != want {
			t.Errorf("send %d: Reply = %q", i+1, last.Reply)
		}
	}
	if last.Reply != "rate_limited" {
		t.Errorf("4th Reply = %q, want rate_limited", last.Reply)
	}
	if got := count("ann@example.com") + count("Ann@Example.com") + count("ANN@example.com"); got != 3 {
		t.Errorf("replies to the buyer = %d, want 3", got)
	}
	if got := count("jo@example.com"); got != 4 {
		t.Errorf("staff mails = %d, want 4", got)
	}
	for k := range h.kv {
		if strings.Contains(strings.ToLower(k), "ann@") {
			t.Errorf("kv key holds the address: %q", k)
		}
	}
	if st := send("bob@example.com"); st.Reply != statusSent {
		t.Errorf("other address Reply = %q", st.Reply)
	}
	clock = clock.Add(24 * time.Hour)
	if st := send("ann@example.com"); st.Reply != statusSent {
		t.Errorf("next UTC day Reply = %q", st.Reply)
	}

	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnKVGet || fn == sdk.FnKVSet {
			return &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(fn, args, out)
	}
	for i := 0; i < 5; i++ {
		if st := send("cy@example.com"); st.Reply != statusSent {
			t.Errorf("kv error send %d: Reply = %q, want sent", i+1, st.Reply)
		}
	}
}

func TestAutoReplyCapPlusAlias(t *testing.T) {
	h := newMailHost(t)
	h.siteInfo = `{"title":"Example Homes"}`
	rt := route{Kind: "contact", To: "jo@example.com"}
	var last mailStatus
	for _, addr := range []string{"ann@example.com", "ann+1@example.com", "Ann+x@example.com", "ann+y@example.com"} {
		ev := sdk.FormSubmittedEvent{SubmissionID: "s1", Fields: map[string]any{"name": "Ann", "email": addr}}
		last = sendEnquiryMails(defaultSettings(), rt, nil, "info", ev, true)
	}
	if last.Reply != "rate_limited" {
		t.Errorf("4th alias Reply = %q, want rate_limited", last.Reply)
	}
}

func TestAutoReplyCapSkipsSubmitter(t *testing.T) {
	h := newMailHost(t)
	h.siteInfo = `{"title":"Example Jobs"}`
	rt := route{Kind: "submitter", To: "poster@example.com"}
	for i := 1; i <= 5; i++ {
		ev := sdk.FormSubmittedEvent{SubmissionID: "s1", Fields: map[string]any{"name": "Ann", "email": "ann@example.com"}}
		if st := sendEnquiryMails(defaultSettings(), rt, nil, "info", ev, false); st.Reply != statusSent {
			t.Fatalf("application %d: Reply = %q, want sent", i, st.Reply)
		}
	}
}
