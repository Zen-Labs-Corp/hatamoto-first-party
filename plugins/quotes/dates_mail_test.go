package main

import (
	"regexp"
	"strings"
	"testing"
)

const mailName = "Priya <b>Shah</b>"

func TestDateMailsSubjectsAndBodies(t *testing.T) {
	const link = "https://example.com/p/quotes/quote?t=abc"
	type mail struct{ subject, text, html string }
	cases := map[string]struct {
		m    mail
		subj string
		has  []string
	}{}
	add := func(name, subj string, has []string, s, tx, h string) {
		cases[name] = struct {
			m    mail
			subj string
			has  []string
		}{mail{s, tx, h}, subj, has}
	}
	s, tx, h := holdPlacedMail("Q-1042", mailName, "Great <Hall>", "2030-03-20", "2030-03-27", "Acme", link)
	add("hold_placed", "Your date is held (Q-1042)", []string{"Hi Priya,", "Great <Hall> on 20 March 2030", "27 March 2030", link}, s, tx, h)
	s, tx, h = holdReminderMail("Q-1042", mailName, "Great <Hall>", "2030-03-20", "2030-03-27", "Acme", link)
	add("hold_reminder", "Your held date ends soon (Q-1042)", []string{"ends at the end of 27 March 2030", link}, s, tx, h)
	s, tx, h = holdEndedMail("Q-1042", mailName, "Great <Hall>", "2030-03-20", "Acme")
	add("hold_ended", "Your date hold has ended (Q-1042)", []string{"has now ended"}, s, tx, h)
	s, tx, h = queueHoldPassedMail("", mailName, "Great <Hall>", "2030-03-20", "2030-03-27", "Acme", link)
	add("queue_hold_passed", "The date you waited for is held for you", []string{"has come free", "27 March 2030"}, s, tx, h)
	n := ownerNote{Ref: "Q-1042", Customer: mailName, Email: "priya@example.com", Resource: "Great <Hall>", Day: "2030-03-20", Until: "2030-03-27", Deposit: "£1,000"}
	s, tx, h = ownerHoldEnding(n)
	add("owner_hold_ending", "A date hold is ending (Q-1042)", []string{"priya@example.com", "Calendar"}, s, tx, h)
	s, tx, h = ownerLostDatePaid(n)
	add("owner_lost_date_paid", "A deposit was paid for a date that is no longer free (Q-1042)", []string{"£1,000", "no longer free", "Refund"}, s, tx, h)

	banned := regexp.MustCompile(`(?i)venue|wedding|couple|space|guest|barn|ceremony|event`)
	for name, c := range cases {
		if c.m.subject != c.subj {
			t.Errorf("%s: subject %q, want %q", name, c.m.subject, c.subj)
		}
		if strings.ContainsAny(c.m.subject, "<>@") || strings.Contains(c.m.subject, "Priya") || strings.Contains(c.m.subject, "Hall") {
			t.Errorf("%s: subject holds more than the reference: %q", name, c.m.subject)
		}
		for _, want := range c.has {
			if !strings.Contains(c.m.text, want) {
				t.Errorf("%s: text lacks %q: %q", name, want, c.m.text)
			}
		}
		if strings.Contains(c.m.html, "<b>Shah") || strings.Contains(c.m.html, "<Hall>") {
			t.Errorf("%s: html is not escaped: %q", name, c.m.html)
		}
		if name == "hold_placed" && !strings.Contains(c.m.html, "&lt;Hall&gt;") {
			t.Errorf("%s: resource not escaped in html: %q", name, c.m.html)
		}
		for _, part := range []string{c.m.subject, c.m.text, c.m.html} {
			if banned.MatchString(part) {
				t.Errorf("%s: banned word %q in %q", name, banned.FindString(part), part)
			}
		}
	}
}

func TestDateMailsWithoutLinkOrBusiness(t *testing.T) {
	_, text, html := holdPlacedMail("", "", "Hall", "2030-03-20", "2030-03-27", "", "")
	if !strings.HasPrefix(text, "Hello,") || strings.Contains(text, "open your quote") || strings.Contains(html, "<a ") || !strings.Contains(text, "Thank you\n") {
		t.Errorf("mail = %q", text)
	}
}

func TestOwnerMailDispatchesDateKinds(t *testing.T) {
	for kind, want := range map[string]string{"hold_ending": "A date hold is ending (Q-1)", "lost_date": "A deposit was paid for a date that is no longer free (Q-1)"} {
		if got, _, _ := ownerMail(ownerNote{Kind: kind, Ref: "Q-1"}); got != want {
			t.Errorf("%s subject = %q", kind, got)
		}
	}
}
