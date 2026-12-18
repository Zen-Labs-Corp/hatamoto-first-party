package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func orchard(t *testing.T, attrs map[string]any) *entryRef {
	t.Helper()
	var e entryRef
	if err := json.Unmarshal([]byte(hookEntry), &e); err != nil {
		t.Fatal(err)
	}
	for k, v := range attrs {
		e.Attributes[k] = v
	}
	return &e
}

func testLinks() []responseLink {
	exp := time.Date(2026, 1, 9, 10, 0, 0, 0, time.UTC)
	return []responseLink{responseLinkFor(
		fileAnswer{Field: "cv", Name: "private-name.pdf", Type: "application/pdf", Size: 412000},
		fileLink{URL: "https://site.example/-/ff/tok1", Expires: exp})}
}

func TestResponseBodyHasLinkUntilAndReplyLine(t *testing.T) {
	ev := enquiryEvent("/entries/orchard-row")
	subject, text, html := responseBody(defaultSettings(), orchard(t, nil), ev, testLinks(), 0, "https://site.example/dash")
	if !strings.HasPrefix(subject, "New response: 4 Orchard Row") {
		t.Errorf("subject = %q", subject)
	}
	for _, want := range []string{"https://site.example/-/ff/tok1", "Download CV (PDF, 402 KB)", "works until 9 Jan 2026 (UTC)",
		"Reply to ann@example.com to write to Ann Example.", "Phone: " + enquirerPhone, enquirerMessage, "https://site.example/dash"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(html, `href="https://site.example/-/ff/tok1"`) || !strings.Contains(html, "Open your dashboard") {
		t.Errorf("html = %s", html)
	}
	for _, body := range []string{text, html} {
		low := strings.ToLower(body)
		if strings.Contains(low, "attachment") || strings.Contains(low, "base64") || strings.Contains(body, "private-name") {
			t.Errorf("body mentions an attachment or the file name: %s", body)
		}
	}
}

func TestResponseBodyNoLinksAndFailedLine(t *testing.T) {
	ev := enquiryEvent("/entries/orchard-row")
	ev.Fields["cv"] = map[string]any{"id": "f1", "name": "cv.pdf"}
	_, text, _ := responseBody(defaultSettings(), orchard(t, nil), ev, nil, 1, "")
	if !strings.Contains(text, dashboardLine) || strings.Contains(text, "works until") || strings.Contains(text, "attached") {
		t.Errorf("text = %s", text)
	}
	ev.Fields["email"] = "not an address"
	_, text, _ = responseBody(defaultSettings(), orchard(t, nil), ev, nil, 0, "")
	if strings.Contains(text, "Reply to") {
		t.Errorf("reply line for an invalid address: %s", text)
	}
}

func TestResponseBodyEscapesHTML(t *testing.T) {
	ev := enquiryEvent("/entries/orchard-row")
	ev.Fields["name"] = "<script>alert(1)</script>"
	ev.Fields["message"] = "<img src=x onerror=alert(1)>"
	_, _, html := responseBody(defaultSettings(), orchard(t, nil), ev, nil, 0, "javascript:alert(1)")
	if strings.Contains(html, "<script>") || strings.Contains(html, "<img src=x") || strings.Contains(html, "javascript:") {
		t.Errorf("html = %s", html)
	}
}

func TestResponseBodyMessageFallsBackToNote(t *testing.T) {
	ev := enquiryEvent("/entries/orchard-row")
	delete(ev.Fields, "message")
	ev.Fields["note"] = "from the note field"
	_, text, _ := responseBody(defaultSettings(), orchard(t, nil), ev, nil, 0, "")
	if !strings.Contains(text, "from the note field") {
		t.Errorf("text = %s", text)
	}
}

func TestResponseReplyNamesOrganisation(t *testing.T) {
	s := defaultSettings()
	_, text, html := responseReply(s, orchard(t, map[string]any{"company_name": "Harbour Works Ltd"}), "")
	if !strings.Contains(text, "Your message about 4 Orchard Row, Kingsbridge was sent to Harbour Works Ltd.") || !strings.Contains(html, "Harbour Works Ltd") {
		t.Errorf("text = %s", text)
	}
	_, text, _ = responseReply(s, orchard(t, nil), "")
	if !strings.Contains(text, "was sent to 4 Orchard Row, Kingsbridge.") {
		t.Errorf("fallback text = %s", text)
	}
	_, text, _ = responseReply(s, orchard(t, map[string]any{"company_name": strings.Repeat("x", 200)}), "")
	if strings.Contains(text, strings.Repeat("x", 81)) {
		t.Errorf("org name not capped: %s", text)
	}
}

func TestResponseReplyEchoesNothingTyped(t *testing.T) {
	subject, text, html := responseReply(defaultSettings(), orchard(t, nil), "")
	if subject != "Your message was sent" || !strings.Contains(text, defaultReply) {
		t.Errorf("subject %q text %s", subject, text)
	}
	for _, typed := range []string{"Ann Example", "ann@example.com", enquirerPhone, enquirerMessage} {
		if strings.Contains(text, typed) || strings.Contains(html, typed) {
			t.Errorf("reply echoes %q", typed)
		}
	}
}

func TestDigestBodyListsResponsesInOrder(t *testing.T) {
	a, b := enquiryEvent("/x"), enquiryEvent("/x")
	a.Fields["name"], b.Fields["name"] = "First Person", "Second Person"
	e := orchard(t, nil)
	subject, text, html := digestBody(defaultSettings(), []digestItem{
		{Entry: e, Fields: a.Fields, Links: testLinks()}, {Entry: e, Fields: b.Fields},
	}, "https://site.example/dash")
	if subject != "2 new responses" {
		t.Errorf("subject = %q", subject)
	}
	if i, j := strings.Index(text, "First Person"), strings.Index(text, "Second Person"); i < 0 || j < i {
		t.Errorf("order in text: %d %d", i, j)
	}
	if i, j := strings.Index(html, "First Person"), strings.Index(html, "Second Person"); i < 0 || j < i {
		t.Errorf("order in html: %d %d", i, j)
	}
	if s, _, _ := digestBody(defaultSettings(), []digestItem{{Entry: e, Fields: a.Fields}}, ""); s != "1 new response" {
		t.Errorf("subject = %q", s)
	}
}

func TestResponseReplyApplicationWords(t *testing.T) {
	s := defaultSettings()
	e := orchard(t, map[string]any{"company_name": "Harbour Works Ltd"})
	subject, text, _ := responseReply(s, e, kindApplication)
	for _, want := range []string{"Your application for 4 Orchard Row, Kingsbridge was sent to Harbour Works Ltd.",
		"Application sent. We emailed you a copy; the employer replies to you directly."} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q: %s", want, text)
		}
	}
	if subject != "Your application was sent" {
		t.Errorf("subject = %q", subject)
	}
	subject, text, _ = responseReply(s, e, "")
	if subject != "Your message was sent" || !strings.Contains(text, "Your message about ") || !strings.Contains(text, defaultReply) || strings.Contains(text, "Application sent") {
		t.Errorf("default kind changed: %q %s", subject, text)
	}
}

func TestResponseBodyShowsNoteOnce(t *testing.T) {
	ev := enquiryEvent("/entries/orchard-row")
	delete(ev.Fields, "message")
	ev.Fields["note"] = "Hello from the note"
	_, text, _ := responseBody(defaultSettings(), orchard(t, nil), ev, testLinks(), 0, "")
	if n := strings.Count(text, "Hello from the note"); n != 1 {
		t.Errorf("note shown %d times:\n%s", n, text)
	}
	if !strings.Contains(text, "Download CV (") {
		t.Errorf("text lacks the CV label:\n%s", text)
	}
	ev = enquiryEvent("/entries/orchard-row")
	ev.Fields["note"] = "Side note"
	_, text, _ = responseBody(defaultSettings(), orchard(t, nil), ev, nil, 0, "")
	if strings.Count(text, "Side note") != 1 || strings.Count(text, enquirerMessage) != 1 {
		t.Errorf("message and note should each show once:\n%s", text)
	}
}

func TestOwnerCopyPointsToTheAdminNotTheDashboard(t *testing.T) {
	ev := enquiryEvent("/entries/orchard-row")
	ev.Fields["cv"] = map[string]any{"id": "f1", "name": "cv.pdf"}
	_, text, html := ownerCopyBody(defaultSettings(), orchard(t, nil), ev, 1)
	for _, body := range []string{text, html} {
		if !strings.Contains(body, ownerFileLine) || strings.Contains(strings.ToLower(body), "dashboard") || strings.Contains(body, "/-/ff/") {
			t.Errorf("owner copy = %s", body)
		}
	}
}
