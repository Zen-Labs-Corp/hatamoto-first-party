package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// claimAnswer answers the claim-by-id statement with a row for the id asked.
func claimAnswer(c call) (string, error) {
	if strings.Contains(c.sql, "attempts = 0") {
		return fmt.Sprintf(`{"id":%d,"to":"a@example.com","subject":"S","body":"B","attempts":1}`, c.args[2]), nil
	}
	return "null", nil
}

func deletes(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if strings.Contains(c.sql, "DELETE FROM pti_mail_queue") {
			out = append(out, c)
		}
	}
	return out
}

func TestSendNowSendsByIDAndDeletes(t *testing.T) {
	h := newFakeHost(t)
	h.answer = claimAnswer
	sendNow([]int64{4, 5})
	if len(h.mails) != 2 {
		t.Fatalf("mails = %d, want 2", len(h.mails))
	}
	for _, m := range h.mails {
		if !m.Private {
			t.Fatalf("mail not private: %+v", m)
		}
	}
	d := deletes(h)
	if len(d) != 2 || d[0].args[0] != int64(4) || d[1].args[0] != int64(5) {
		t.Fatalf("deletes = %+v", d)
	}
}

func TestSendNowSkipsClaimedRow(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "null", nil }
	sendNow([]int64{4})
	if len(h.mails) != 0 || len(deletes(h)) != 0 {
		t.Fatalf("mails %d deletes %d, want none", len(h.mails), len(deletes(h)))
	}
}

func TestSendNowFailureKeepsRowAndLogsNoAddress(t *testing.T) {
	h := newFakeHost(t)
	h.answer = claimAnswer
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(fn, args, out)
	}
	sendNow([]int64{4, 5})
	claims := 0
	for _, c := range h.calls {
		if strings.Contains(c.sql, "attempts = 0") {
			claims++
		}
	}
	if claims != 1 || len(deletes(h)) != 0 {
		t.Fatalf("claims %d deletes %d, want 1 and 0", claims, len(deletes(h)))
	}
	want, _ := json.Marshal([]string{"mail failed id=4 code=unavailable"})
	got, _ := json.Marshal(h.logs)
	if string(got) != string(want) {
		t.Fatalf("logs = %s", got)
	}
}
