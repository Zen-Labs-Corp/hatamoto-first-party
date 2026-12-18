package main

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	posterSub    = `{"id":9,"email":"poster@example.com"}`
	secretFile   = "applicant-private-file.pdf"
	respSettings = `{"owner_email":"owner@example.com"}`
)

// responseHost is a mail host with a posted entry whose submitter is the
// poster, a recording db and a forms.file_link that mints one link per field.
// mode is the stored digest preference ("" = none); mintErr fails every mint.
type responseHost struct {
	*mailHost
	updates []call // UPDATE lst_responses
	inserts []call // INSERT INTO lst_responses
	minted  []string
}

func newResponseHost(t *testing.T, settings, mode string, mintErr error) *responseHost {
	t.Helper()
	h, _ := enquiryHost(t, settings)
	r := &responseHost{mailHost: h}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "method = 'submission'"):
			return posterSub, nil
		case strings.Contains(c.sql, "lst_claims"):
			return `["poster@example.com","second@example.com"]`, nil
		case strings.HasPrefix(c.sql, "INSERT INTO lst_responses"):
			r.inserts = append(r.inserts, c)
		case strings.HasPrefix(c.sql, "UPDATE lst_responses"):
			r.updates = append(r.updates, c)
		case strings.Contains(c.sql, "lst_digest_prefs"):
			if mode == "" {
				return "null", &sdk.HostError{Code: sdk.ErrNotFound}
			}
			return `"` + mode + `"`, nil
		}
		return inner(c)
	}
	prev := callHost
	t.Cleanup(func() { callHost = prev })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnFormsFileLink {
			return prev(fn, args, out)
		}
		a := args.(sdk.FormsFileLinkArgs)
		if a.TTLSeconds != 604800 {
			t.Errorf("ttl = %d", a.TTLSeconds)
		}
		if mintErr != nil {
			return mintErr
		}
		r.minted = append(r.minted, a.Field)
		*(out.(*sdk.FormsFileLink)) = sdk.FormsFileLink{URL: "/-/ff/tok-" + a.Field, ExpiresAt: "2027-01-08T12:00:00Z"}
		return nil
	}
	return r
}

func responseEvent() sdk.FormSubmittedEvent {
	ev := enquiryEvent("/entries/orchard-row")
	ev.Fields["cv"] = map[string]any{"id": "f1", "name": secretFile, "size": 412000.0, "type": "application/pdf"}
	return ev
}

func (r *responseHost) mailTo(to string) *outMail {
	for i := range r.sent {
		if r.sent[i].To == to {
			return &r.sent[i]
		}
	}
	return nil
}

func (r *responseHost) assertNoApplicantInLogs(t *testing.T) {
	t.Helper()
	for _, l := range r.logs {
		for _, s := range []string{"ann@example.com", "Ann", enquirerPhone, enquirerMessage, secretFile, "tok-cv"} {
			if strings.Contains(l, s) {
				t.Errorf("log %q holds %q", l, s)
			}
		}
	}
}

func TestResponseInstantMailsSubmitterCopyAndReply(t *testing.T) {
	r := newResponseHost(t, respSettings, "", nil)
	submit(t, responseEvent())
	if got := strings.Join(recipients(r.mailHost), ","); got != "poster@example.com,second@example.com,owner@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
	m := r.mailTo("poster@example.com")
	for _, want := range []string{"https://site.example/-/ff/tok-cv", "works until 8 Jan 2027", "Reply to ann@example.com"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("submitter mail lacks %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.Text, secretFile) {
		t.Error("file name in the mail")
	}
	if c := r.mailTo("owner@example.com"); !strings.HasPrefix(c.Subject, "Copy: New response") || strings.Contains(c.Text, "/-/ff/") || !strings.Contains(c.Text, ownerFileLine) || strings.Contains(c.Text, "dashboard") {
		t.Errorf("owner copy = %+v", c)
	}
	if strings.Contains(r.mailTo("second@example.com").Text, "tok-cv") {
		t.Error("manager staff mail holds a link")
	}
	if a := r.mailTo("ann@example.com"); !strings.Contains(a.Text, "was sent to 4 Orchard Row, Kingsbridge.") || strings.Contains(a.Text, enquirerMessage) {
		t.Errorf("auto-reply = %s", a.Text)
	}
	if len(r.minted) != 1 {
		t.Errorf("minted %v, want one mint for the submitter only", r.minted)
	}
	if len(r.inserts) != 1 || fmt.Sprint(r.inserts[0].args) != "[7 e1 9 cv]" {
		t.Errorf("inserts = %+v", r.inserts)
	}
	if len(r.updates) != 1 || r.updates[0].args[1] != "sent" {
		t.Errorf("updates = %+v", r.updates)
	}
	r.assertNoApplicantInLogs(t)
}

func TestResponseDailyLeavesSubmitterMailToTheCron(t *testing.T) {
	r := newResponseHost(t, respSettings, "daily", nil)
	submit(t, responseEvent())
	if got := strings.Join(recipients(r.mailHost), ","); got != "second@example.com,owner@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
	if len(r.inserts) != 1 || len(r.updates) != 0 {
		t.Errorf("inserts %d updates %d: notified_at must stay NULL", len(r.inserts), len(r.updates))
	}
	if c := r.mailTo("owner@example.com"); c == nil || strings.Contains(c.Text, "/-/ff/") || !strings.Contains(c.Text, ownerFileLine) || strings.Contains(c.Text, "dashboard") {
		t.Errorf("owner copy is instant without a link whatever the mode: %+v", c)
	}
	if len(r.minted) != 0 {
		t.Errorf("digest mode minted %v", r.minted)
	}
	r.assertNoApplicantInLogs(t)
}

func TestResponseSiteDefaultDaily(t *testing.T) {
	r := newResponseHost(t, `{"owner_email":"owner@example.com","response_digest_default":"daily"}`, "", nil)
	submit(t, responseEvent())
	if r.mailTo("poster@example.com") != nil {
		t.Error("daily default mailed the submitter at once")
	}
}

func TestResponseOwnerIsSubmitterGetsNoCopy(t *testing.T) {
	r := newResponseHost(t, `{"owner_email":"Poster@Example.com"}`, "", nil)
	submit(t, responseEvent())
	if got := strings.Join(recipients(r.mailHost), ","); got != "poster@example.com,second@example.com,ann@example.com" {
		t.Fatalf("recipients = %s", got)
	}
}

func TestResponseOwnerCopyOff(t *testing.T) {
	r := newResponseHost(t, `{"owner_email":"owner@example.com","owner_copy":false}`, "daily", nil)
	submit(t, responseEvent())
	if r.mailTo("owner@example.com") != nil || len(r.minted) != 0 {
		t.Errorf("copy or mint without need: %v", recipients(r.mailHost))
	}
}

func TestResponseEnquiryInsertFailureStillMailsInstantly(t *testing.T) {
	r := newResponseHost(t, respSettings, "daily", nil)
	inner := r.answer
	r.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH ins AS") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(c)
	}
	submit(t, responseEvent())
	if r.mailTo("poster@example.com") == nil {
		t.Errorf("recipients = %v", recipients(r.mailHost))
	}
	if len(r.inserts) != 0 || len(r.updates) != 0 {
		t.Error("response rows written without an enquiry row")
	}
	r.assertNoApplicantInLogs(t)
}

func TestResponseInsertFailureMailsInstantly(t *testing.T) {
	r := newResponseHost(t, respSettings, "daily", nil)
	inner := r.answer
	r.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "INSERT INTO lst_responses") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(c)
	}
	submit(t, responseEvent())
	if r.mailTo("poster@example.com") == nil {
		t.Errorf("recipients = %v", recipients(r.mailHost))
	}
	if len(r.updates) != 0 {
		t.Error("notified a row that was never stored")
	}
}

func TestResponseMintFailureMailsWithoutLink(t *testing.T) {
	r := newResponseHost(t, respSettings, "", &sdk.HostError{Code: sdk.ErrRateLimited})
	submit(t, responseEvent())
	m := r.mailTo("poster@example.com")
	if m == nil || strings.Contains(m.Text, "/-/ff/") || !strings.Contains(m.Text, dashboardLine) {
		t.Fatalf("mail = %+v", m)
	}
	r.assertNoApplicantInLogs(t)
	if len(r.logs) == 0 {
		t.Error("expected a log line for the failed mint")
	}
}

func TestResponseSubmitterMailFailureStaysPending(t *testing.T) {
	r := newResponseHost(t, respSettings, "", nil)
	r.sendErr = func(n int) error {
		if n == 1 {
			return &sdk.HostError{Code: sdk.ErrRateLimited}
		}
		return nil
	}
	submit(t, responseEvent())
	if len(r.updates) != 1 || r.updates[0].args[1] != "rate_limited" {
		t.Fatalf("updates = %+v", r.updates)
	}
	if !strings.Contains(r.updates[0].sql, "CASE WHEN $2::text = 'sent'") {
		t.Error("notified_at is not conditional on the send")
	}
}

func TestResponseCapsMintsAtThree(t *testing.T) {
	r := newResponseHost(t, `{"owner_email":"owner@example.com","owner_copy":false}`, "", nil)
	ev := responseEvent()
	for _, k := range []string{"doc_a", "doc_b", "doc_c"} {
		ev.Fields[k] = map[string]any{"id": k, "name": k + ".pdf"}
	}
	submit(t, ev)
	if len(r.minted) != 3 || fmt.Sprint(r.minted) != "[cv doc_a doc_b]" {
		t.Errorf("minted = %v", r.minted)
	}
	if !strings.Contains(r.mailTo("poster@example.com").Text, dashboardLine) {
		t.Error("no dashboard line for the file left without a link")
	}
}

func TestResponseRedeliverySendsNothing(t *testing.T) {
	r := newResponseHost(t, respSettings, "", nil)
	submit(t, responseEvent())
	n := len(r.sent)
	submit(t, responseEvent())
	if len(r.sent) != n || len(r.inserts) != 1 {
		t.Errorf("redelivery sent %d more, inserts %d", len(r.sent)-n, len(r.inserts))
	}
}

func TestResponseReportNeverReachesSubmitter(t *testing.T) {
	r := newResponseHost(t, respSettings, "", nil)
	ev := responseEvent()
	ev.FormSlug = "listing-report"
	delete(ev.Fields, "kind")
	submit(t, ev)
	if r.mailTo("poster@example.com") != nil || len(r.inserts) != 0 {
		t.Errorf("recipients = %v", recipients(r.mailHost))
	}
}
