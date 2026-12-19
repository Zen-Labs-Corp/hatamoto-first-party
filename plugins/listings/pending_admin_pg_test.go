package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"hatamoto.dev/sdk"
)

func postsGet(t *testing.T, user *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/submissions", Pattern: "/admin/submissions", User: user, Query: query})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func postsAct(t *testing.T, user *sdk.HTTPUser, id int64, action string) sdk.HTTPResponse {
	t.Helper()
	sid := strconv.FormatInt(id, 10)
	res, err := serve(sdk.HTTPRequest{Method: http.MethodPost, Path: "/admin/submissions/" + sid + "/" + action, Pattern: "/admin/submissions/{id}/{action}",
		User: user, PathValues: map[string]string{"id": sid, "action": action}})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func seedHeld(t *testing.T, e *pgEnvT, cid int64, name, state, reason, attrs string) int64 {
	t.Helper()
	var id int64
	if err := dbJSON(`INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state, reason) VALUES ($1::bigint, 'create', 'listing', $2::text, $3::jsonb, $4::text, $5::text)
RETURNING to_jsonb(id)`, &id, cid, name, attrs, state, reason); err != nil {
		t.Fatal(err)
	}
	return id
}

func pendingState(t *testing.T, id int64) string {
	t.Helper()
	var st string
	if err := dbJSON(`SELECT to_jsonb(state) FROM lst_pending WHERE id = $1::bigint`, &st, id); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestPGPostsQueueList(t *testing.T) {
	e := openPG(t)
	cid := pgContributor(t, e, "jo@example.com")
	clean := seedHeld(t, e, cid, "Night baker", "waiting_review", "first_post", `{"body":"Bake bread"}`)
	link := seedHeld(t, e, cid, "Link post", "waiting_review", "link", `{"apply_url":"http://x.example/a"}`)
	staged := seedHeld(t, e, cid, "Staged post", "staged", "link", `{"body":"x"}`)
	seedHeld(t, e, cid, "Done", "queued", "", `{"body":"x"}`)

	res := postsGet(t, owner, map[string][]string{"view": {"posts"}})
	if res.Status != 200 {
		t.Fatalf("status %d: %s", res.Status, res.Body)
	}
	var out struct {
		Count int `json:"count"`
		Rows  []struct {
			ID          int64    `json:"id"`
			Contributor string   `json:"contributor"`
			Reason      string   `json:"reason"`
			State       string   `json:"state"`
			CanQueue    bool     `json:"can_queue"`
			Payload     []string `json:"payload"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || len(out.Rows) != 3 {
		t.Fatalf("count %d rows %d, want 2 and 3", out.Count, len(out.Rows))
	}
	for _, r := range out.Rows {
		if r.Contributor != "j••••@example.com" {
			t.Errorf("contributor = %q", r.Contributor)
		}
		switch r.ID {
		case clean:
			if !r.CanQueue || r.Payload != nil {
				t.Errorf("clean row: %+v", r)
			}
		case link, staged:
			if r.CanQueue || len(r.Payload) == 0 {
				t.Errorf("row %d: %+v", r.ID, r)
			}
		default:
			t.Errorf("unexpected row %d", r.ID)
		}
	}
}

func TestPGPostsQueuePlainGetUnchanged(t *testing.T) {
	e := openPG(t)
	cid := pgContributor(t, e, "jo@example.com")
	seed(t, e, `INSERT INTO lst_submissions (id, contributor_id, fields, name_key, status) VALUES (7, $1, '{"name":"Shop","attrs":{}}'::jsonb, 'shop', 'open')`, cid)
	seedHeld(t, e, cid, "Post", "waiting_review", "link", `{"body":"x"}`)
	res := postsGet(t, owner, nil)
	var out struct {
		Rows []struct {
			ID int64 `json:"id"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil || len(out.Rows) != 1 || out.Rows[0].ID != 7 {
		t.Fatalf("plain list = %s (%v)", res.Body, err)
	}
}

func TestPGPostsQueueActions(t *testing.T) {
	e := openPG(t)
	cid := pgContributor(t, e, "jo@example.com")
	clean := seedHeld(t, e, cid, "Night baker", "waiting_review", "first_post", `{"body":"Bake bread"}`)
	link := seedHeld(t, e, cid, "Link post", "waiting_review", "link", `{"body":"see www.example.org"}`)
	newHost := seedHeld(t, e, cid, "New host", "waiting_review", "link", `{"apply_url":"https://fresh.example.net/a"}`)
	heldLink := seedHeld(t, e, cid, "Held link", "waiting_review", "first_post", `{"body":"see www.example.org"}`)
	other := seedHeld(t, e, cid, "Other", "waiting_review", "link", `{"body":"x"}`)

	if res := postsAct(t, owner, clean, "post_approve"); res.Status != 200 || pendingState(t, clean) != "queued" {
		t.Errorf("approve clean: %d %s", res.Status, pendingState(t, clean))
	}
	if res := postsAct(t, owner, clean, "post_approve"); res.Status != http.StatusConflict {
		t.Errorf("approve again: %d", res.Status)
	}
	if res := postsAct(t, owner, newHost, "post_approve"); res.Status != 200 || pendingState(t, newHost) != "queued" {
		t.Errorf("approve a new link host: %d %s", res.Status, pendingState(t, newHost))
	}
	for _, id := range []int64{link, heldLink} {
		if res := postsAct(t, owner, id, "post_approve"); res.Status != http.StatusConflict || pendingState(t, id) != "waiting_review" {
			t.Errorf("approve of row %d: %d %s", id, res.Status, pendingState(t, id))
		}
	}
	for i := 0; i < 2; i++ {
		if res := postsAct(t, owner, link, "post_stage"); res.Status != 200 || pendingState(t, link) != "staged" {
			t.Errorf("stage %d: %d %s", i, res.Status, pendingState(t, link))
		}
	}
	if res := postsAct(t, owner, link, "post_reject"); res.Status != 200 || pendingState(t, link) != "rejected" {
		t.Errorf("reject staged: %d %s", res.Status, pendingState(t, link))
	}
	if res := postsAct(t, owner, link, "post_stage"); res.Status != http.StatusConflict {
		t.Errorf("stage of a rejected row: %d", res.Status)
	}
	if res := postsAct(t, editor, other, "post_reject"); res.Status != http.StatusForbidden || pendingState(t, other) != "waiting_review" {
		t.Errorf("editor reject: %d", res.Status)
	}
	if res := postsAct(t, owner, other, "post_x"); res.Status != http.StatusNotFound {
		t.Errorf("unknown action: %d", res.Status)
	}
	if res := postsGet(t, editor, map[string][]string{"view": {"posts"}}); res.Status != http.StatusForbidden {
		t.Errorf("editor list: %d", res.Status)
	}
}

func TestPGPostsQueueStageStillHitsSubmissions(t *testing.T) {
	e := openPG(t)
	cid := pgContributor(t, e, "jo@example.com")
	seed(t, e, `INSERT INTO lst_submissions (id, contributor_id, fields, name_key, status) VALUES (3, $1, '{"name":"Shop","attrs":{}}'::jsonb, 'shop', 'open')`, cid)
	post := seedHeld(t, e, cid, "Post", "waiting_review", "link", `{"body":"x"}`)
	if res := postsAct(t, owner, 3, "stage"); res.Status != 200 {
		t.Fatalf("stage: %d %s", res.Status, res.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE id = 3 AND status = 'sent'`); n != 1 {
		t.Error("submission not sent")
	}
	if pendingState(t, post) != "waiting_review" {
		t.Error("post changed by a submission action")
	}
}
