package main

import (
	"strings"
	"testing"
	"time"
)

func TestReceiptMail(t *testing.T) {
	subject, body := receiptMail("Test site", "555-0100")
	if subject != "Your form is with Test site" || !strings.Contains(body, "Your answers are not in this email") || !strings.Contains(body, "Call 555-0100.") {
		t.Errorf("receipt = %q %q", subject, body)
	}
	subject, body = receiptMail("", "")
	if subject != "Your form was received" || strings.Contains(body, "Call") {
		t.Errorf("receipt without site or phone = %q %q", subject, body)
	}
	if subject, _ = receiptMail("Evil\r\nBcc: x@example.com", ""); strings.ContainsAny(subject, "\r\n") {
		t.Errorf("subject has a line break: %q", subject)
	}
}

func TestStaffNotice(t *testing.T) {
	at := time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)
	subject, body := staffNotice("Jane Q. Smith", &at, time.UTC)
	if subject != "New form for Wed 14 Jan 10:00" || !strings.HasPrefix(body, "New form from J. Smith for Wed 14 Jan 10:00.") ||
		!strings.Contains(body, "Open Forms in your site admin to read it.") {
		t.Errorf("notice = %q %q", subject, body)
	}
	subject, body = staffNotice("Jane Smith", nil, time.UTC)
	if subject != "New form" || !strings.HasPrefix(body, "New form from J. Smith.") {
		t.Errorf("notice without time = %q %q", subject, body)
	}
	for _, s := range []string{subject, "New form for Wed 14 Jan 10:00"} {
		if strings.Contains(s, "Jane") || strings.Contains(s, "Smith") {
			t.Errorf("subject %q carries the name", s)
		}
	}
	if _, body = staffNotice("", nil, time.UTC); strings.Contains(body, " from ") {
		t.Errorf("body without a name: %q", body)
	}
}

func TestFormLinkMail(t *testing.T) {
	link := "https://site.example/intake?t=abc"
	subject, body := formLinkMail("Test site", link, "555-0100", 14)
	if subject != "A form from Test site" || !strings.Contains(body, link) || !strings.Contains(body, "14 days") ||
		!strings.HasPrefix(body, "Test site sent you a form") || !strings.Contains(body, "Call 555-0100.") {
		t.Errorf("form link mail = %q %q", subject, body)
	}
	subject, body = formLinkMail("", link, "", 14)
	if subject != "A form to fill in" || !strings.HasPrefix(body, "We sent") || strings.Contains(body, "Call") {
		t.Errorf("form link mail without site or phone = %q %q", subject, body)
	}
	if strings.Contains(subject, "intake") || strings.Contains(subject, "http") {
		t.Errorf("subject = %q", subject)
	}
	if subject, _ = formLinkMail("Evil\r\nBcc: x", link, "", 14); strings.ContainsAny(subject, "\r\n") {
		t.Errorf("subject has a line break: %q", subject)
	}
}

func TestAccessRequestMail(t *testing.T) {
	subject, body := accessRequestMail("Test site", "u-editor")
	if subject != "Request to read forms" || strings.Contains(subject, "u-editor") {
		t.Errorf("subject = %q", subject)
	}
	if !strings.Contains(body, "User id: u-editor") || !strings.Contains(body, "Test site") || strings.Contains(body, "@") {
		t.Errorf("body = %q", body)
	}
	if len(subject) < 1 || len(subject) > 200 || len(body) > 20000 {
		t.Errorf("lengths %d %d outside the queue checks", len(subject), len(body))
	}
	if _, body = accessRequestMail("", "u-editor"); !strings.Contains(body, "on the site.") {
		t.Errorf("body without a site title = %q", body)
	}
}
