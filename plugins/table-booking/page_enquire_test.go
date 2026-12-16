package main

import (
	"strings"
	"testing"
)

func enquiryHost(t *testing.T) *flowHost {
	t.Helper()
	h := newFlowHost(t, nil)
	h.entities = func(string, map[string]any) (string, error) { return spacesJSON, nil }
	return h
}

func TestEnquiryPrefill(t *testing.T) {
	enquiryHost(t)
	out, err := pageFilter(pageIn("/enquire", map[string]string{"date": "2027-01-15", "time": "19:30", "party": "12", "space": "the-cellar"}))
	if err != nil {
		t.Fatal(err)
	}
	b := placed(t, out, "tb_enquiry")
	for k, want := range map[string]any{"date": "2027-01-15", "time": "19:30", "party": "12", "space": "the-cellar", "min_date": "2027-01-10"} {
		if b.Content[k] != want {
			t.Errorf("%s = %v, want %v", k, b.Content[k], want)
		}
	}
	html := renderSection(t, "tb_enquiry", b.Content)
	for _, want := range []string{`value="2027-01-15"`, `value="19:30"`, `value="12"`, `<option value="the-cellar" selected>The Cellar</option>`, `<option value="the-loft">The Loft</option>`} {
		if !strings.Contains(html, want) {
			t.Errorf("form lacks %q", want)
		}
	}
	// The link from /reserve for a party past the online maximum prefills too.
	out, _ = pageFilter(pageIn("/enquire", map[string]string{"date": "2027-01-15", "party": "9"}))
	b = placed(t, out, "tb_enquiry")
	if b.Content["date"] != "2027-01-15" || b.Content["party"] != "9" || b.Content["space"] != nil {
		t.Errorf("reserve link prefill = %v", b.Content)
	}
}

func TestEnquiryUnknownSpaceDropped(t *testing.T) {
	enquiryHost(t)
	for _, slug := range []string{"nope", "no-area", `"><script>`} {
		out, _ := pageFilter(pageIn("/enquire", map[string]string{"space": slug}))
		b := placed(t, out, "tb_enquiry")
		if b.Content["space"] != nil {
			t.Errorf("space %q kept: %v", slug, b.Content["space"])
		}
		html := renderSection(t, "tb_enquiry", b.Content)
		if strings.Contains(html, " selected") || strings.Contains(html, "<script") || strings.Contains(html, "nope") {
			t.Errorf("space %q echoed or selected", slug)
		}
	}
}

func TestEnquiryHostErrorsFailOpen(t *testing.T) {
	h := newFlowHost(t, nil) // entities answer is not a list: the form still renders
	h.entities = nil
	out, _ := pageFilter(pageIn("/enquire", nil))
	b := placed(t, out, "tb_enquiry")
	if b.Content["spaces"] != nil || b.Content["ft"] == "" {
		t.Errorf("content = %v", b.Content)
	}
}

func TestEnquiryStepNeverEchoed(t *testing.T) {
	enquiryHost(t)
	out, _ := pageFilter(pageIn("/enquire", map[string]string{"step": "<b>x"}))
	if m := placed(t, out, "tb_enquiry").Content["message"]; m != "" {
		t.Errorf("message = %q for an unknown step", m)
	}
	out, _ = pageFilter(pageIn("/enquire", map[string]string{"step": "email"}))
	if m := placed(t, out, "tb_enquiry").Content["message"]; m != fieldText["email"] {
		t.Errorf("message = %q", m)
	}
	out, _ = pageFilter(pageIn("/enquire", map[string]string{"step": "limit"}))
	if m := placed(t, out, "tb_enquiry").Content["message"]; m != enquiryText["limit"] {
		t.Errorf("message = %q", m)
	}
}

func TestEnquirySentSteps(t *testing.T) {
	h := newFlowHost(t, nil)
	for step, want := range map[string]string{
		"": "We reply within one working day. Nothing is booked or charged yet.", "paid": "deposit is paid", "unpaid": "payment was not completed",
		"<b>x": "We reply within one working day",
	} {
		out, _ := pageFilter(pageIn("/enquire/sent", map[string]string{"step": step}))
		text, _ := placed(t, out, "tb_enquiry_sent").Content["text"].(string)
		if !strings.Contains(text, want) || strings.Contains(text, "<b>") {
			t.Errorf("step %q text = %q, want %q", step, text, want)
		}
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "tb_") {
			t.Errorf("the sent page ran SQL: %.60q", c.sql)
		}
	}
	if len(h.entityCalls) != 0 {
		t.Error("the sent page read entries")
	}
}
