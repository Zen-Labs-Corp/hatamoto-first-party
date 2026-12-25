package main

import (
	"strings"
	"testing"
)

var testVars = mailVars{Name: "Ada Example", Title: "Fast pages", Link: "https://example.org/cfp-confirm?token=abc", AnswerBy: "20 March", Format: "Talk", Track: "Frontend"}

func TestFillPlaceholders(t *testing.T) {
	got := fillMail("{name}|{title}|{link}|{answer_by}|{name}|{other}", testVars)
	want := "Ada Example|Fast pages|https://example.org/cfp-confirm?token=abc|20 March|Ada Example|{other}"
	if got != want {
		t.Errorf("fill = %q", got)
	}
}

func TestDecisionTextFlattensControlChars(t *testing.T) {
	v := testVars
	v.Name, v.Title = "Ada\r\nBcc: x@example.org", "Line one\nLine two"
	for _, mail := range []string{"decision-accepted", "decision-waitlisted", "decision-declined", "answer-reminder"} {
		_, text := decisionText(mail, settings{}, v)
		if strings.Contains(text, "Ada\r") || strings.Contains(text, "Ada\n") || strings.Contains(text, "one\nLine") {
			t.Errorf("%s keeps a control character: %q", mail, text)
		}
	}
	custom := settings{MailAccepted: "Hi {name}: {title}"}
	if _, text := decisionText("decision-accepted", custom, v); strings.Contains(text, "Ada\r\n") {
		t.Errorf("custom text: %q", text)
	}
}

func TestDecisionSubjectsCarryNoPersonalData(t *testing.T) {
	s := settings{MailAccepted: "{name} {title}", SenderName: "Team"}
	wantSubject := map[string]string{
		"decision-accepted": "Your talk is in", "decision-waitlisted": "About your proposal",
		"decision-declined": "About your proposal", "answer-reminder": "Please answer about your talk",
	}
	for mail, want := range wantSubject {
		sub, _ := decisionText(mail, s, testVars)
		if sub != want {
			t.Errorf("%s subject = %q, want %q", mail, sub, want)
		}
	}
	for _, a := range []string{"confirmed", "declined"} {
		sub, text := noticeText(a, testVars)
		if sub != "A speaker answered" || strings.Contains(sub, "Ada") || !strings.Contains(text, "Ada Example") || !strings.Contains(text, "Fast pages") {
			t.Errorf("notice %s = %q / %q", a, sub, text)
		}
	}
	if _, text := noticeText("declined", testVars); !strings.Contains(text, "can no longer come") || !strings.Contains(text, "withdrawn") {
		t.Errorf("decline notice = %q", text)
	}
}

func TestDecisionAcceptDefaultHasLinkAndDate(t *testing.T) {
	s := settings{Formats: []format{{Name: "Talk", Minutes: 30}}}
	_, text := decisionText("decision-accepted", s, testVars)
	for _, want := range []string{"Hello Ada Example", "Accepted: Fast pages", "Talk, 30 minutes, Frontend track. We will tell you the day and room",
		"Please answer by 20 March: https://example.org/cfp-confirm?token=abc", "Yes, I will speak"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q: %q", want, text)
		}
	}
	for _, mail := range []string{"decision-waitlisted", "decision-declined"} {
		if _, text := decisionText(mail, s, testVars); strings.Contains(text, "token=") {
			t.Errorf("%s has a link: %q", mail, text)
		}
	}
}

func TestDecisionCustomTextUsed(t *testing.T) {
	s := settings{MailDeclined: "No, {name}. <b>{title}</b>", SenderName: " Team\nX "}
	sub, text := decisionText("decision-declined", s, testVars)
	if sub != "About your proposal" || text != "No, Ada Example. <b>Fast pages</b>\n\nTeam X\n" {
		t.Errorf("text = %q", text)
	}
	if sub, text := decisionText("proposal-received", s, testVars); sub != "" || text != "" {
		t.Errorf("unknown mail = %q %q", sub, text)
	}
}

func TestTalkLine(t *testing.T) {
	s := settings{Formats: []format{{Name: "Talk", Minutes: 30}, {Name: "Poster"}}}
	for _, c := range []struct{ format, track, want string }{
		{"Talk", "Frontend", "Talk, 30 minutes, Frontend track"},
		{"Talk", "", "Talk, 30 minutes"},
		{"Poster", "Web", "Poster, Web track"},
		{"Unlisted", "", "Unlisted"},
		{"", "Web", "Web track"},
		{"", "", ""},
	} {
		if got := talkLine(s, c.format, c.track); got != c.want {
			t.Errorf("talkLine(%q, %q) = %q, want %q", c.format, c.track, got, c.want)
		}
	}
}
