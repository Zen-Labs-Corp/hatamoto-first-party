package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func sampleFacts() mailFacts {
	return mailFacts{
		Name: "Lea", Class: "Sample Class", When: "Mon 8 Dec, 07:00", Room: "Room A", Instructor: "Instructor One",
		Studio: "Sample Studio", Sign: "Sample Team", Minutes: "30",
		Links: [][2]string{{"Your account", "https://studio.example.test/account"}},
	}
}

func TestComposeEveryKind(t *testing.T) {
	for _, kind := range mailKinds {
		subject, text := composeMail(kind, sampleFacts(), mailDefaults[kind])
		if subject == "" || strings.ContainsAny(subject, "{}\n") {
			t.Errorf("%s: subject %q", kind, subject)
		}
		if strings.Contains(mailDefaults[kind].Subject, "{class}") && !strings.Contains(subject, "Sample Class") {
			t.Errorf("%s: subject %q lacks the class", kind, subject)
		}
		for _, want := range []string{"Hi Lea,\n", "Class: Sample Class\n", "When: Mon 8 Dec, 07:00\n", "Room: Room A\n",
			"Instructor: Instructor One\n", "Your account: https://studio.example.test/account\n", "\nSample Team\n"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: text lacks %q:\n%s", kind, want, text)
			}
		}
		if strings.Contains(text, "{") {
			t.Errorf("%s: placeholder left in\n%s", kind, text)
		}
	}
	_, text := composeMail("signin_link", sampleFacts(), mailDefaults["signin_link"])
	if !strings.Contains(text, "for 30 minutes") {
		t.Errorf("minutes not filled:\n%s", text)
	}
	f := mailFacts{Studio: "Sample Studio", Links: [][2]string{{"Sign in", "https://studio.example.test/x"}}}
	_, text = composeMail("signin_link", f, mailTemplate{})
	if !strings.HasPrefix(text, "Hi,\n") || !strings.HasSuffix(text, "\nSample Studio\n") || strings.Contains(text, "Class:") {
		t.Errorf("minimal facts:\n%s", text)
	}
}

func TestOverrideKeepsFacts(t *testing.T) {
	subject, text := composeMail("booked", sampleFacts(), mailTemplate{Subject: "Hello {name}", Intro: "Custom words for {class}."})
	if subject != "Hello Lea" || !strings.Contains(text, "Custom words for Sample Class.") {
		t.Errorf("override: %q\n%s", subject, text)
	}
	for _, want := range []string{"Your account: https://studio.example.test/account", "When: Mon 8 Dec, 07:00", "Sample Team"} {
		if !strings.Contains(text, want) {
			t.Errorf("an override dropped %q:\n%s", want, text)
		}
	}
	subject, text = composeMail("booked", sampleFacts(), mailTemplate{Intro: "Only the intro."})
	if !strings.Contains(subject, "You're booked") || !strings.Contains(text, "Only the intro.") {
		t.Errorf("empty field must fall back: %q\n%s", subject, text)
	}
}

func TestSubjectNoNewline(t *testing.T) {
	f := sampleFacts()
	f.Class = "Sample\r\nBcc: x@example.test"
	f.Name = "Lea\r\nX"
	subject, text := composeMail("booked", f, mailDefaults["booked"])
	if strings.ContainsAny(subject, "\r\n") {
		t.Errorf("subject = %q", subject)
	}
	if strings.Contains(text, "\nBcc:") || strings.Contains(text, "\r") {
		t.Errorf("a value broke the text:\n%s", text)
	}
	subject, _ = composeMail("booked", mailFacts{Class: strings.Repeat("é", 400)}, mailDefaults["booked"])
	if n := len([]rune(subject)); n != maxSubject {
		t.Errorf("subject has %d runes", n)
	}
}

func TestSendMailShape(t *testing.T) {
	newFakeHost(t)
	h := withBookHost(t)
	if err := sendMail("a@example.test", strings.Repeat("s", 300)+"\r\nX", "body"); err != nil {
		t.Fatal(err)
	}
	got := h.sent()
	if len(got) != 1 || len(got[0].To) != 1 || got[0].To[0] != "a@example.test" || got[0].Text != "body" {
		t.Fatalf("sent = %+v", got)
	}
	if n := len([]rune(got[0].Subject)); n > maxSubject || strings.ContainsAny(got[0].Subject, "\r\n") {
		t.Errorf("subject has %d runes", n)
	}
	h.mailErr = errors.New("no")
	if err := sendMail("a@example.test", "s", "b"); err == nil {
		t.Error("a send error was swallowed")
	}
}

func TestMailRetryable(t *testing.T) {
	for code, want := range map[string]bool{sdk.ErrRateLimited: true, sdk.ErrUnavailable: true, sdk.ErrInvalidArgument: false, sdk.ErrTimeout: false} {
		if got := mailRetryable(&sdk.HostError{Code: code}); got != want {
			t.Errorf("mailRetryable(%s) = %v", code, got)
		}
	}
	if mailRetryable(errors.New("plain")) || mailRetryable(nil) {
		t.Error("a plain error is retryable")
	}
}

func TestLoadTemplatesOverrides(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"booked":{"subject":"","intro":"Welcome."},"cancelled":{"subject":"Gone","intro":""},"other":{"subject":"x","intro":"y"}}`, nil
	}
	got := loadTemplates()
	if len(got) != len(mailKinds) {
		t.Errorf("%d kinds", len(got))
	}
	if got["booked"].Subject != mailDefaults["booked"].Subject || got["booked"].Intro != "Welcome." {
		t.Errorf("booked = %+v", got["booked"])
	}
	if got["cancelled"].Subject != "Gone" || got["cancelled"].Intro != mailDefaults["cancelled"].Intro {
		t.Errorf("cancelled = %+v", got["cancelled"])
	}
}

func TestLoadTemplatesFallsBack(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	got := loadTemplates()
	for _, k := range mailKinds {
		if got[k] != mailDefaults[k] {
			t.Errorf("%s = %+v, want the default", k, got[k])
		}
	}
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "down") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestWhenText(t *testing.T) {
	berlinLoc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2027, 12, 6, 6, 0, 0, 0, time.UTC)
	if got := whenText(at, berlinLoc); got != "Mon 6 Dec, 07:00" {
		t.Errorf("whenText = %q", got)
	}
}
