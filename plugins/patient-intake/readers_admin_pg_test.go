package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPGAccessRequestQueuesOneMail(t *testing.T) {
	e := openPG(t)
	e.settings = `{"notify_email":"desk@example.test"}`
	for i := 0; i < 2; i++ {
		code, body := adminSend(t, http.MethodPost, "/admin/access-request", "", asEditor, "")
		if code != http.StatusOK || body["requested"] != true {
			t.Fatalf("request %d = %d %v", i, code, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_requests WHERE user_id = 'u-editor'`); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE kind = 'access_request' AND "to" = 'desk@example.test'`); n != 1 {
		t.Errorf("%d access_request mails, want 1", n)
	}
	_, body := adminSend(t, http.MethodGet, "/admin/readers", "", asOwner, "")
	reqs, _ := body["requests"].([]any)
	if len(reqs) != 1 || reqs[0].(map[string]any)["user_id"] != "u-editor" || body["owner_id"] != "u-owner" {
		t.Errorf("readers reply = %v", body)
	}
}

func TestPGReaderFlow(t *testing.T) {
	e := openPG(t)
	fixedClock(t, time.Date(2027, 1, 14, 9, 30, 0, 0, time.UTC))
	resp, _ := seedSubmitted(t, e, "Ann Reader", nil)
	adminSend(t, http.MethodPost, "/admin/access-request", "", asEditor, "")
	if code, _ := responseGet(t, asEditor, resp); code != http.StatusForbidden {
		t.Fatalf("open before the grant = %d, want 403", code)
	}
	if code, _ := adminSend(t, http.MethodPost, "/admin/readers", "", asEditor, `{"user_id":"u-editor"}`); code != http.StatusForbidden {
		t.Fatalf("an editor added a reader: %d", code)
	}
	if code, _ := adminSend(t, http.MethodPost, "/admin/readers", "", asOwner, `{"user_id":"u-editor"}`); code != http.StatusOK {
		t.Fatalf("add = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_readers WHERE user_id = 'u-editor' AND added_by = 'u-owner'`); n != 1 {
		t.Error("no reader row by the owner")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_requests`); n != 0 {
		t.Error("the request is still pending after the add")
	}
	if code, _ := responseGet(t, asEditor, resp); code != http.StatusOK {
		t.Errorf("open as reader = %d, want 200", code)
	}
	if code, _ := adminSend(t, http.MethodPost, "/admin/access-request", "", asEditor, ""); code != http.StatusOK {
		t.Error("request as reader")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_requests`); n != 0 {
		t.Error("a reader's request was stored")
	}
	if code, _ := adminRemove(t, "u-editor"); code != http.StatusOK {
		t.Errorf("remove = %d", code)
	}
	if code, _ := adminRemove(t, "u-editor"); code != http.StatusOK {
		t.Errorf("second remove = %d, want 200 (idempotent)", code)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_readers`); n != 0 {
		t.Error("the reader is still there")
	}
	if code, body := responseGet(t, asEditor, resp); code != http.StatusForbidden || body["ask"] != true {
		t.Errorf("open after the removal = %d %v", code, body)
	}
}

func TestPGDismissDeletesTheRequest(t *testing.T) {
	e := openPG(t)
	adminSend(t, http.MethodPost, "/admin/access-request", "", asEditor, "")
	if code, _ := adminRemove(t, "u-editor"); code != http.StatusOK {
		t.Fatalf("dismiss = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_requests`) + count(t, e, `SELECT count(*) FROM pti_readers`); n != 0 {
		t.Errorf("%d rows left after the dismiss", n)
	}
}

func TestPGAccessRequestWithoutNoticeAddressQueuesNoMail(t *testing.T) {
	e := openPG(t)
	e.settings = `{"notify_email":""}`
	if code, _ := adminSend(t, http.MethodPost, "/admin/access-request", "", asEditor, ""); code != http.StatusOK {
		t.Fatalf("request = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_requests`); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue`); n != 0 {
		t.Errorf("%d mails, want 0", n)
	}
	if len(e.logs) != 1 || strings.Contains(e.logs[0], "@") || strings.Contains(e.logs[0], "u-editor") {
		t.Errorf("logs = %q", e.logs)
	}
}

// adminRemove calls DELETE readers/{user} as the owner.
func adminRemove(t *testing.T, user string) (int, map[string]any) {
	t.Helper()
	req := responseRequest(http.MethodDelete, "/admin/readers/{user}", asOwner)
	req.PathValues = map[string]string{"user": user}
	return adminRequest(t, req)
}

// Dismiss deletes the request, so asking again is allowed; the mail of the
// first ask is still queued, and a second one must not join it.
func TestPGAskAgainAfterDismissQueuesNoSecondMail(t *testing.T) {
	e := openPG(t)
	e.settings = `{"notify_email":"desk@example.test"}`
	for i := 0; i < 3; i++ {
		if code, _ := adminSend(t, http.MethodPost, "/admin/access-request", "", asEditor, ""); code != http.StatusOK {
			t.Fatalf("request %d = %d", i, code)
		}
		if code, _ := adminRemove(t, "u-editor"); code != http.StatusOK {
			t.Fatalf("dismiss %d = %d", i, code)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE kind = 'access_request'`); n != 1 {
		t.Errorf("%d access_request mails, want 1", n)
	}
}
