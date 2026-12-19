package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"testing"
)

const postEntity = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

type postEnv struct {
	e    *pgEnvT
	key  []byte
	hash string
}

func newPostEnv(t *testing.T, hold string) postEnv {
	t.Helper()
	e, _, _, key := pgSigninHost(t)
	e.settings = `{"submit_hold":"` + hold + `"}`
	e.entities = func(fn string, args map[string]any) (any, error) {
		if id, _ := args["id"].(string); id == "" {
			return map[string]any{"id": "p0", "url": "https://shop.example/account"}, nil // the site address (Origin check)
		}
		return map[string]any{"id": postEntity, "schema_slug": "listing", "name": "Live entry", "status": "published",
			"attributes": map[string]any{"valid_through": "2030-01-01", "summary": "Hello"}}, nil
	}
	sp, ok := parsePostSpec(specBlock(map[string]any{"fields": kitFields(), "fixed": map[string]any{"status": "open"}, "signin_path": "/employers"}))
	if !ok {
		t.Fatal("spec")
	}
	return postEnv{e: e, key: key, hash: storeSpec(sp)}
}

// post sends one fields-mode form as the contributor with the session sid and
// returns the message or view kind the redirect carries, and its view.
func (p postEnv) post(t *testing.T, sid, entity string, extra url.Values) view {
	t.Helper()
	v := url.Values{"b": {signBack(p.key, back{P: "/employers", E: entity})}, "c": {csrfFor(p.key, tokenHash(sid))}, "s": {p.hash}}
	for k, e := range extra {
		v[k] = e
	}
	r := serveSessionPost(contributorFormReq("/c/submit", v, map[string]string{"sid": sid}), submitOrPost)
	_, view := viewOf(t, p.key, location(t, r))
	return view
}

func goodFields(extra url.Values) url.Values {
	v := url.Values{"name": {"Night baker"}, "f_employment_type": {"full_time"}, "f_body": {"Bake bread"}, "f_salary_min": {"1200"}, "f_salary_currency": {"GBP"}}
	for k, e := range extra {
		v[k] = e
	}
	return v
}

// create saves and sends a create; it returns the pending id and the send view.
func (p postEnv) create(t *testing.T, sid string, extra url.Values) (int64, view) {
	t.Helper()
	v := goodFields(extra)
	v.Set("a", "save")
	saved := p.post(t, sid, "", v)
	if saved.K != "post" {
		t.Fatalf("save answered %+v", saved)
	}
	id, _ := strconv.ParseInt(saved.E, 10, 64)
	return id, p.post(t, sid, "", url.Values{"a": {"send"}, "p": {saved.E}})
}

func (p postEnv) state(t *testing.T, id int64) (string, string, string) {
	t.Helper()
	var r struct{ State, Reason, Kind string }
	if err := dbJSON(`SELECT jsonb_build_object('state', state, 'reason', reason, 'kind', kind) FROM lst_pending WHERE id = $1::bigint`, &r, id); err != nil {
		t.Fatal(err)
	}
	return r.State, r.Reason, r.Kind
}

func TestPGPostSendOutcomes(t *testing.T) {
	for _, c := range []struct {
		name, hold string
		extra      url.Values
		state, why string
		word       string
	}{
		{"none", "none", nil, "queued", "", "post_queued"},
		{"first holds the first post", "first", nil, "waiting_review", "first_post", "post_held"},
		{"all holds", "all", nil, "waiting_review", "all_posts", "post_held"},
		{"strict apply link is clean", "none", url.Values{"f_apply_url": {"https://jobs.example.org/apply"}}, "queued", "", "post_queued"},
		{"http link waits", "none", url.Values{"f_apply_url": {"http://jobs.example.org/apply"}}, "waiting_review", "link", "post_held_link"},
		{"image markup is refused", "none", url.Values{"f_body": {"<img src=x onerror=alert(2)>"}}, "draft", "", "image_markup"},
		{"link in the body waits", "none", url.Values{"f_body": {"see www.example.org"}}, "waiting_review", "link", "post_held_link"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPostEnv(t, c.hold)
			p.e.kv["link_host:jobs.example.org"] = json.RawMessage(`"2026-12-01"`) // a live entry already links there
			_, sid := pgClaimer(t, p.e, "a@example.com")
			id, v := p.create(t, sid, c.extra)
			if v.M != c.word {
				t.Errorf("message = %q, want %q", v.M, c.word)
			}
			if st, why, kind := p.state(t, id); st != c.state || why != c.why || kind != "create" {
				t.Errorf("row = %s/%s/%s, want %s/%s/create", st, why, kind, c.state, c.why)
			}
		})
	}
}

func TestPGPostNewLinkHost(t *testing.T) {
	apply := url.Values{"f_apply_url": {"https://fresh.example.net/apply"}}
	for _, c := range []struct {
		name, settings, state, why, word string
	}{
		{"unseen host waits", `{"submit_hold":"none"}`, "waiting_review", "link", "post_held_link"},
		{"setting off queues", `{"submit_hold":"none","hold_new_link_hosts":false}`, "queued", "", "post_queued"},
		{"site host passes", `{"submit_hold":"none","site_host":"fresh.example.net"}`, "queued", "", "post_queued"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPostEnv(t, "none")
			p.e.settings = c.settings
			_, sid := pgClaimer(t, p.e, "a@example.com")
			id, v := p.create(t, sid, apply)
			if v.M != c.word {
				t.Errorf("message = %q, want %q", v.M, c.word)
			}
			if st, why, _ := p.state(t, id); st != c.state || why != c.why {
				t.Errorf("row = %s/%s, want %s/%s", st, why, c.state, c.why)
			}
		})
	}
}

func TestPGPostFirstHoldEndsAfterALivePost(t *testing.T) {
	p := newPostEnv(t, "first")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	seed(t, p.e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', 'open')`, postEntity)
	seed(t, p.e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, postEntity, a)
	seed(t, p.e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, '2030-01-01', 1, 30, 'open')`, postEntity)
	id, v := p.create(t, sid, nil)
	if st, why, _ := p.state(t, id); v.M != "post_queued" || st != "queued" || why != "" {
		t.Errorf("second post = %s/%s (%s)", st, why, v.M)
	}
}

func TestPGPostEdits(t *testing.T) {
	p := newPostEnv(t, "none")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	seed(t, p.e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', 'open')`, postEntity)
	seed(t, p.e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, postEntity, a)
	seed(t, p.e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, '2030-01-01', 1, 30, 'open')`, postEntity)

	// A change of text waits for the owner.
	save := goodFields(url.Values{"a": {"save"}, "name": {"Live entry"}, "f_summary": {"Changed"}})
	v := p.post(t, sid, postEntity, save)
	if v.K != "post" {
		t.Fatalf("save answered %+v", v)
	}
	if v := p.post(t, sid, postEntity, url.Values{"a": {"send"}, "p": {v.E}}); v.M != "post_held" {
		t.Errorf("text edit answered %q", v.M)
	}
	id, _ := strconv.ParseInt(v.E, 10, 64)
	if st, why, kind := p.state(t, id); st != "waiting_review" || why != "text_edit" || kind != "edit" {
		t.Errorf("text edit row = %s/%s/%s", st, why, kind)
	}
	seed(t, p.e, `UPDATE lst_pending SET state = 'rejected' WHERE id = $1`, id)

	// A change of a rule field only is an update, queued at once.
	id2, err := saveDraft(a, 0, "edit", postEntity, "listing", "Live entry", map[string]any{"valid_through": "2031-01-01", "summary": "Hello"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	// An edit with image markup is refused and stays a draft.
	id3, err := saveDraft(a, 0, "edit", postEntity, "listing", "Live entry", map[string]any{"summary": "&lt;img src=x&gt;"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if v := p.post(t, sid, postEntity, url.Values{"a": {"send"}, "p": {strconv.FormatInt(id3, 10)}}); v.K != "post" || v.M != "image_markup" {
		t.Errorf("image edit answered %+v", v)
	}
	if st, _, _ := p.state(t, id3); st != "draft" {
		t.Errorf("image edit state = %s, want draft", st)
	}
	seed(t, p.e, `UPDATE lst_pending SET state = 'rejected' WHERE id = $1`, id3)
	if v := p.post(t, sid, postEntity, url.Values{"a": {"send"}, "p": {strconv.FormatInt(id2, 10)}}); v.M != "post_queued" {
		t.Errorf("rule edit answered %q", v.M)
	}
	if st, why, kind := p.state(t, id2); st != "queued" || why != "" || kind != "update" {
		t.Errorf("rule edit row = %s/%s/%s", st, why, kind)
	}
}

// An edit never carries the fixed status of the form: it could reopen an entry
// the owner closed or filled while the draft waited.
func TestPGPostEditDropsRuleFields(t *testing.T) {
	p := newPostEnv(t, "none")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	seed(t, p.e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', 'open')`, postEntity)
	seed(t, p.e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, postEntity, a)
	seed(t, p.e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, '2030-01-01', 1, 30, 'open')`, postEntity)
	v := p.post(t, sid, postEntity, goodFields(url.Values{"a": {"save"}, "name": {"Live entry"}}))
	id, _ := strconv.ParseInt(v.E, 10, 64)
	if n := count(t, p.e, `SELECT count(*) FROM lst_pending WHERE id = $1 AND attrs ?| ARRAY['status', 'valid_through', 'featured', 'featured_until']`, id); n != 0 {
		t.Errorf("the edit draft carries a rule field")
	}
}

func TestPGPostGoneForOthers(t *testing.T) {
	p := newPostEnv(t, "none")
	a, _ := pgClaimer(t, p.e, "a@example.com")
	_, sidB := pgClaimer(t, p.e, "b@example.com")
	seed(t, p.e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', 'open')`, postEntity)
	seed(t, p.e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, postEntity, a)
	seed(t, p.e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, '2030-01-01', 1, 30, 'open')`, postEntity)
	draft, err := saveDraft(a, 0, "create", "", "listing", "Night baker", map[string]any{"body": "x"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	editDraft, err := saveDraft(a, 0, "edit", postEntity, "listing", "Live entry", map[string]any{"valid_through": "2031-01-01"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		entity string
		form   url.Values
	}{
		"send A's create":         {"", url.Values{"a": {"send"}, "p": {strconv.FormatInt(draft, 10)}}},
		"send A's edit":           {postEntity, url.Values{"a": {"send"}, "p": {strconv.FormatInt(editDraft, 10)}}},
		"save over A's create":    {"", mergeForm(goodFields(nil), url.Values{"a": {"save"}, "p": {strconv.FormatInt(draft, 10)}})},
		"save an edit of A's one": {postEntity, mergeForm(goodFields(nil), url.Values{"a": {"save"}})},
		"send a missing id":       {"", url.Values{"a": {"send"}, "p": {"99999"}}},
	} {
		if v := p.post(t, sidB, c.entity, c.form); v.M != "gone" {
			t.Errorf("%s answered %q", name, v.M)
		}
	}
	for _, id := range []int64{draft, editDraft} {
		if st, _, _ := p.state(t, id); st != "draft" {
			t.Errorf("row %d state = %s", id, st)
		}
	}
	if n := count(t, p.e, `SELECT count(*) FROM lst_pending`); n != 2 {
		t.Errorf("rows = %d", n)
	}
	var name string
	if err := dbJSON(`SELECT to_jsonb(name) FROM lst_pending WHERE id = $1::bigint`, &name, draft); err != nil || name != "Night baker" {
		t.Errorf("A's draft changed: %q %v", name, err)
	}
}

func mergeForm(a, b url.Values) url.Values {
	for k, v := range b {
		a[k] = v
	}
	return a
}

func TestPGPostMissingSpecLimitAndOldForm(t *testing.T) {
	p := newPostEnv(t, "none")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	bad := p.post(t, sid, "", url.Values{"a": {"save"}, "s": {"00000000000000000000000000000000"}})
	if bad.M != "page_changed" {
		t.Errorf("missing spec answered %q", bad.M)
	}
	if v := p.post(t, sid, "", mergeForm(goodFields(nil), url.Values{"a": {"save"}, "f_body": {""}})); v.M != "field_missing" || v.L != "Description" {
		t.Errorf("missing field answered %+v", v)
	}
	seed(t, p.e, `INSERT INTO lst_alert_limits (key_hash, kind, day, count) VALUES ($1, 'glob', current_date, $2)`,
		keyedHash(p.key, "post-person", strconv.FormatInt(a, 10)), postPersonDay)
	if v := p.post(t, sid, "", mergeForm(goodFields(nil), url.Values{"a": {"save"}})); v.M != "limit" {
		t.Errorf("limit answered %q", v.M)
	}
	if n := count(t, p.e, `SELECT count(*) FROM lst_pending`); n != 0 {
		t.Errorf("rows = %d", n)
	}
	// A form without s is the directory form: submitBiz answers, not postAction.
	v := url.Values{"b": {signBack(p.key, back{P: "/employers"})}, "c": {csrfFor(p.key, tokenHash(sid))}, "name": {"Corner Cafe"}}
	r := serveSessionPost(contributorFormReq("/c/submit", v, map[string]string{"sid": sid}), submitOrPost)
	if _, view := viewOf(t, p.key, location(t, r)); view.M != "missing" {
		t.Errorf("old form answered %q", view.M)
	}
}

// The standing rule covers the listing type only: a post of another type waits
// for the owner instead of looping through core's hold.
func TestPGPostOfAnotherSchemaWaits(t *testing.T) {
	p := newPostEnv(t, "none")
	p.e.settings = `{"submit_hold":"none","schema_slugs":"offer,listing"}`
	_, sid := pgClaimer(t, p.e, "a@example.com")
	id, v := p.create(t, sid, nil)
	if st, why, _ := p.state(t, id); v.M != "post_held" || st != "waiting_review" || why != "not_covered" {
		t.Errorf("row = %s/%s (%s)", st, why, v.M)
	}
	if n := count(t, p.e, `SELECT count(*) FROM lst_pending WHERE id = $1 AND schema_slug = 'offer'`, id); n != 1 {
		t.Errorf("the post is not of the first type")
	}
}

// A contributor's first post of an uncovered type still records first_post.
func TestPGPostOfAnotherSchemaKeepsTheFirstPostHold(t *testing.T) {
	p := newPostEnv(t, "first")
	p.e.settings = `{"submit_hold":"first","schema_slugs":"offer,listing"}`
	_, sid := pgClaimer(t, p.e, "a@example.com")
	id, v := p.create(t, sid, nil)
	if st, why, _ := p.state(t, id); v.M != "post_held" || st != "waiting_review" || why != "first_post" {
		t.Errorf("row = %s/%s (%s)", st, why, v.M)
	}
}
