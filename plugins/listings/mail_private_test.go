package main

import (
	"os"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestSendMailIsPrivate(t *testing.T) {
	var got map[string]any
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			got, _ = args.(map[string]any)
			return nil
		}
		return inner(fn, args, out)
	}
	if err := sendMail(outMail{To: "jo@example.com", Subject: "s", Text: "t", HTML: "<p>t</p>"}); err != nil {
		t.Fatal(err)
	}
	if p, ok := got["private"].(bool); !ok || !p {
		t.Errorf("private = %v", got["private"])
	}
}

// sendMail is the only caller of mail.send, so the flag cannot be skipped.
func TestOnlySendMailCallsMailSend(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		name := f.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if name == "enquiry_mail.go" {
			want = 1
		}
		if n := strings.Count(string(src), "sdk.FnMailSend"); n != want {
			t.Errorf("%s references sdk.FnMailSend %d times, want %d", name, n, want)
		}
	}
}

// The host keeps the subject in its email log, so a subject never holds what
// the applicant typed.
func TestMailSubjectsHoldNoApplicant(t *testing.T) {
	check := func(t *testing.T, sent []outMail) {
		t.Helper()
		if len(sent) == 0 {
			t.Fatal("no mail sent")
		}
		for _, m := range sent {
			for _, typed := range []string{"Ann", "ann@example.com", "Visitor", "Ann_visitor", enquirerPhone, enquirerMessage} {
				if strings.Contains(m.Subject, typed) {
					t.Errorf("subject %q to %s holds %q", m.Subject, m.To, typed)
				}
			}
		}
	}
	t.Run("enquiry", func(t *testing.T) {
		h, _ := enquiryHost(t, respSettings)
		submit(t, enquiryEvent("/entries/orchard-row"))
		check(t, h.sent)
	})
	t.Run("application", func(t *testing.T) {
		r := newResponseHost(t, respSettings, "", nil)
		ev := responseEvent()
		ev.Fields["kind"] = "application"
		submit(t, ev)
		check(t, r.sent)
	})
	// Text a visitor types: a proposed entry's name, an alert's title, the
	// kind field of a form.
	const typed = "Ann Visitor ann@example.com"
	t.Run("declined suggestion", func(t *testing.T) {
		check(t, []outMail{bizDeclinedMail("jo@example.com", typed, "no")})
	})
	t.Run("alert renewal", func(t *testing.T) {
		a := testAlert
		a.Title = typed
		check(t, []outMail{renewalMail("https://shop.example", a)})
	})
	t.Run("staff subject kind", func(t *testing.T) {
		check(t, []outMail{{Subject: staffSubject(defaultSettings(), "ann_visitor", nil)}})
	})
}
