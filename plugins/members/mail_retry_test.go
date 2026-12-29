package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// retryRig is a fake queue table for the mail_retry statements.
type retryRig struct {
	h    *fakeHost
	rows []waitingMail
}

func newRetryRig(t *testing.T) *retryRig {
	t.Helper()
	h, _ := site(t)
	r := &retryRig{h: h}
	h.db[sqlMailRetryAdd] = func(a []any) (string, int64, error) {
		exp, _ := time.Parse(time.RFC3339Nano, argStr(a, 5))
		r.rows = append(r.rows, waitingMail{Kind: argStr(a, 0), To: argStr(a, 1), Subject: argStr(a, 2), Text: argStr(a, 3), HTML: argStr(a, 4), ExpiresAt: exp})
		return "null", 1, nil
	}
	h.db[sqlMailRetryTake] = func(a []any) (string, int64, error) {
		at := argTime(a, 0)
		var live, out []waitingMail
		for _, w := range r.rows {
			if w.ExpiresAt.After(at) {
				live = append(live, w)
			}
		}
		n := min(len(live), int(argInt(a, 1)))
		out, r.rows = live[:n], append([]waitingMail(nil), live[n:]...)
		b, _ := json.Marshal(out)
		return string(b), 0, nil
	}
	h.db[sqlMailRetryPut] = func(a []any) (string, int64, error) {
		exp, _ := time.Parse(time.RFC3339Nano, argStr(a, 8))
		r.rows = append(r.rows, waitingMail{ID: argInt(a, 0), CreatedAt: argTime(a, 1), Kind: argStr(a, 2), To: argStr(a, 3), Subject: argStr(a, 4), Text: argStr(a, 5), HTML: argStr(a, 6), Attempts: int(argInt(a, 7)), ExpiresAt: exp})
		return "null", 1, nil
	}
	return r
}

// sealedRow is the body a queued mail holds, as the fake host seals it.
func sealedRow(text string) string {
	b, _ := json.Marshal([2]string{text, ""})
	return "S(mail_retry):" + string(b)
}

// TestSigninMailRateLimitedIsRetried: a sign-in link the host quota refused is
// queued and goes out on a later tick, once the quota has room. The visitor's
// answer is the same either way.
func TestSigninMailRateLimitedIsRetried(t *testing.T) {
	r := newRetryRig(t)
	m := r.h.useModel()
	addMember(m, 1, "active", t0, t0)
	m.member(1).Email = "ada@example.com"
	r.h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "x"}
	res := post("/signin", url.Values{"email": {"ada@example.com"}}, nil)
	if res.Status != 303 || len(r.h.mails) != 0 || len(r.rows) != 1 || r.rows[0].To != "ada@example.com" || !strings.HasPrefix(r.rows[0].Text, "S(mail_retry):") || r.rows[0].HTML != "" {
		t.Fatalf("%d, %d mails, queue %+v", res.Status, len(r.h.mails), r.rows)
	}
	// The link went through data.seal; the table holds only the sealed value.
	if len(r.h.seals) != 1 || !strings.Contains(r.h.seals[0].Plaintext, "/p/members/verify?t=") {
		t.Errorf("seals %+v", r.h.seals)
	}
	if r.rows[0].ExpiresAt.Sub(t0) != linkMailTTL {
		t.Errorf("expiry %v", r.rows[0].ExpiresAt)
	}
	// Still limited: the mail waits.
	_ = onMailRetry(sdk.CronEvent{})
	if len(r.h.mails) != 0 || len(r.rows) != 1 {
		t.Fatalf("limited tick: %d mails, queue %d", len(r.h.mails), len(r.rows))
	}
	// The quota has room.
	delete(r.h.hostErr, sdk.FnMailSend)
	_ = onMailRetry(sdk.CronEvent{})
	if len(r.h.mails) != 1 || len(r.rows) != 0 {
		t.Fatalf("free tick: %d mails, queue %d", len(r.h.mails), len(r.rows))
	}
}

// TestMailRetryExpires: a link mail past its 10 minutes is dropped, not sent.
func TestMailRetryExpires(t *testing.T) {
	r := newRetryRig(t)
	clock := useClock(t, t0)
	r.rows = []waitingMail{{Kind: "signin_signin", To: "ada@example.com", Subject: "s", Text: sealedRow("t"), ExpiresAt: t0.Add(linkMailTTL)}}
	*clock = t0.Add(linkMailTTL + time.Second)
	_ = onMailRetry(sdk.CronEvent{})
	if len(r.h.mails) != 0 || len(r.rows) != 0 {
		t.Fatalf("%d mails, queue %d", len(r.h.mails), len(r.rows))
	}
}

// TestMailRetrySendsFewPerTick: a tick sends at most retryPerTick mails.
func TestMailRetrySendsFewPerTick(t *testing.T) {
	r := newRetryRig(t)
	for range 8 {
		r.rows = append(r.rows, waitingMail{Kind: "course_receipt", To: "a@example.com", Subject: "s", Text: sealedRow("t"), ExpiresAt: t0.Add(time.Hour)})
	}
	_ = onMailRetry(sdk.CronEvent{})
	if len(r.h.mails) != retryPerTick || len(r.rows) != 8-retryPerTick {
		t.Fatalf("%d mails, queue %d", len(r.h.mails), len(r.rows))
	}
}

// TestMailRetryOtherErrorsAreNotQueued: only the quota is worth waiting for.
func TestMailRetryOtherErrorsAreNotQueued(t *testing.T) {
	r := newRetryRig(t)
	r.h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "x"}
	_ = sendMail(mailOut{Kind: "course_receipt", To: "a@example.com", Subject: "s", Text: "t", TTL: courseMailTTL})
	if len(r.rows) != 0 {
		t.Fatalf("queued %+v", r.rows)
	}
	r.h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "x"}
	_ = sendMail(mailOut{Kind: "course_receipt", To: "a@example.com", Subject: "s", Text: "t", TTL: courseMailTTL, Queue: true})
	if len(r.rows) != 1 || r.rows[0].ExpiresAt.Sub(t0) != courseMailTTL {
		t.Fatalf("queue %+v", r.rows)
	}
}

// TestMailRetryQueuesOnlyOptedInMails: a delivery or renewal mail has its own
// retry (it releases its claim on error), so a refused one must not also be
// queued; a one-shot course mail is.
func TestMailRetryQueuesOnlyOptedInMails(t *testing.T) {
	r := newRetryRig(t)
	r.h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "x"}
	s := settings{}
	for _, m := range []courseMail{
		{Kind: mailDeliverySent, Subject: "s", Lines: []string{"a"}},
		{Kind: "renewal_reminder", Subject: "s", Lines: []string{"a"}},
	} {
		if err := sendCourseMail("ada@example.com", m, s); err == nil {
			t.Fatalf("%s: want the error back", m.Kind)
		}
	}
	if len(r.rows) != 0 {
		t.Fatalf("queued %+v", r.rows)
	}
	if err := sendCourseMail("ada@example.com", welcomeFreeMail("Go", "https://x/y"), s); err == nil || len(r.rows) != 1 {
		t.Fatalf("welcome: %v, queue %d", err, len(r.rows))
	}
}

// TestMailRetryWithoutSealingQueuesNothing: a host that cannot seal gets no
// link in plain text in the table; the mail is dropped.
func TestMailRetryWithoutSealingQueuesNothing(t *testing.T) {
	r := newRetryRig(t)
	r.h.sealOff = true
	r.h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "x"}
	_ = sendMail(mailOut{Kind: "signin_signin", To: "a@example.com", Subject: "s", Text: "https://x/verify?t=abc", TTL: linkMailTTL, Queue: true})
	if len(r.rows) != 0 {
		t.Fatalf("queued %+v", r.rows)
	}
}

// TestMailRetryPutBackKeepsPlaceAndRetriesOtherErrors: a quota refusal puts the
// mail back with its id and creation time (so it stays first in line); another
// error puts it back with one more attempt until retryAttempts, then drops it.
func TestMailRetryPutBackKeepsPlaceAndRetriesOtherErrors(t *testing.T) {
	r := newRetryRig(t)
	made := t0.Add(-time.Minute)
	r.rows = []waitingMail{{ID: 7, CreatedAt: made, Kind: "course_receipt", To: "a@example.com", Subject: "s", Text: sealedRow("t"), ExpiresAt: t0.Add(time.Hour)}}
	r.h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "x"}
	_ = onMailRetry(sdk.CronEvent{})
	if len(r.rows) != 1 || r.rows[0].ID != 7 || !r.rows[0].CreatedAt.Equal(made) || r.rows[0].Attempts != 0 {
		t.Fatalf("after quota: %+v", r.rows)
	}
	r.h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "x"}
	for i := 1; i < retryAttempts; i++ {
		_ = onMailRetry(sdk.CronEvent{})
		if len(r.rows) != 1 || r.rows[0].Attempts != i || r.rows[0].ID != 7 {
			t.Fatalf("attempt %d: %+v", i, r.rows)
		}
	}
	_ = onMailRetry(sdk.CronEvent{})
	if len(r.rows) != 0 {
		t.Fatalf("not dropped after %d attempts: %+v", retryAttempts, r.rows)
	}
}
