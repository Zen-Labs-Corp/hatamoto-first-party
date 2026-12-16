package main

import (
	"strings"
	"testing"
)

func enquiryContent() map[string]any {
	return map[string]any{
		"venue": "Osteria Marea", "date": "2027-01-15", "time": "19:30", "party": "12", "ft": "1700000000000.abcd",
		"min_date": "2027-01-10", "contact": "Questions? Please call +351 000 000 000.",
		"spaces": []any{map[string]any{"slug": "the-cellar", "name": "The Cellar", "selected": true}},
	}
}

func TestEnquiryFormNoScript(t *testing.T) {
	out := renderSection(t, "tb_enquiry", enquiryContent())
	assertFlowMarkup(t, "tb_enquiry", out)
	m := markup(out)
	for _, want := range []string{
		`<form class="tb-form" method="post" action="/p/table-booking/enquire">`, `name="ft" value="1700000000000.abcd"`,
		`name="website"`, `name="email"`, `name="notes"`, `Send enquiry`, "We reply within one working day. Nothing is booked or charged yet.",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("form lacks %q", want)
		}
	}
	if strings.Contains(m, "<script") || strings.Contains(m, "<textarea") {
		t.Error("form prints a script or a textarea")
	}
}

func TestEnquiryFormWithoutSpacesHasNoSelect(t *testing.T) {
	c := enquiryContent()
	delete(c, "spaces")
	if m := markup(renderSection(t, "tb_enquiry", c)); strings.Contains(m, "<select") {
		t.Error("a select without spaces")
	}
}

func TestEnquirySentRenders(t *testing.T) {
	out := renderSection(t, "tb_enquiry_sent", map[string]any{"venue": "Osteria Marea", "text": "Thank you.", "contact": "Questions?"})
	assertFlowMarkup(t, "tb_enquiry_sent", out)
	if m := markup(out); !strings.Contains(m, "Thank you.") || !strings.Contains(m, `href="/"`) {
		t.Errorf("sent = %q", m)
	}
}
