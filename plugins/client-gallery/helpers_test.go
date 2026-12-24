package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var (
	asOwner  = &sdk.HTTPUser{ID: "u-owner", Role: "owner"}
	asEditor = &sdk.HTTPUser{ID: "u-editor", Role: "editor"}
)

// jsonInto decodes raw into out.
func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

// call is one recorded host call. For a db call sql and args are set; for any
// call raw holds the arguments as the host would receive them (JSON round trip).
type call struct {
	fn   string
	sql  string
	args []any
	raw  map[string]any
}

// fakeHost fakes the host API for route tests and records every call.
type fakeHost struct {
	t     *testing.T
	calls []call
	// answer returns the single jsonb cell a db.query yields; db.exec ignores
	// it. nil answers null.
	answer func(c call) (string, error)
	// execRows is rows_affected for db.exec, default 1.
	execRows int64
	settings string // settings.get answer, default {}
	// media answers media.list by lower-case folder without a leading slash:
	// items {id, filename, public_url?, access?}.
	media map[string][]map[string]any
	// mediaMax, when above 0, clamps a media.list page to that many items like core.
	mediaMax int
	mediaErr error
	// entities answers entities.create|update|delete; nil uses the default stub.
	entities func(fn string, args map[string]any) (string, error)
	created  int
	mailErr  error // mail.send error
	// mailErrs are the mail.send errors in call order (nil entries succeed); mailErr answers once they are used up.
	mailErrs []error
	// siteTitle is the site.info title; siteErr makes site.info fail.
	siteTitle string
	siteErr   error
	logs      []string // messages of log calls
	signErr   error    // media.sign error
	// signMissing are ids media.sign refuses with invalid_argument, like core does for an unknown or no longer private file.
	signMissing map[string]bool
	// signURL is the prefix of media.sign URLs, default "/-/pm/t-"; set "https://site.test/-/pm/t-" to test absolute links.
	signURL string
	// bundle answers media.bundle; nil gives one part {"/-/pm/b1", 1000}.
	bundle func(args map[string]any) (sdk.MediaBundle, error)
}

// newFakeHost installs a fake callHost for the test.
func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}", execRows: 1}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = h.host
	return h
}

// host is the fake callHost.
func (h *fakeHost) host(fn string, args, out any) error {
	raw := map[string]any{}
	if b, err := json.Marshal(args); err == nil {
		_ = json.Unmarshal(b, &raw)
	}
	c := call{fn: fn, raw: raw}
	switch fn {
	case sdk.FnSettingsGet:
		return jsonInto(h.settings, out)
	case sdk.FnLog:
		if m, ok := raw["message"].(string); ok {
			h.logs = append(h.logs, m)
		}
		return nil
	case sdk.FnSiteInfo:
		h.calls = append(h.calls, c)
		if h.siteErr != nil {
			return h.siteErr
		}
		return jsonInto(`{"title":`+jsonString(h.siteTitle)+`}`, out)
	case sdk.FnDBQuery, sdk.FnDBExec:
		c.sql, _ = raw["sql"].(string)
		c.args, _ = raw["args"].([]any)
		h.calls = append(h.calls, c)
		cell := "null"
		if h.answer != nil {
			var err error
			if cell, err = h.answer(c); err != nil {
				return err
			}
		}
		if out == nil {
			return nil
		}
		if fn == sdk.FnDBExec {
			return jsonInto(`{"rows_affected":`+strconv.FormatInt(h.execRows, 10)+`}`, out)
		}
		return jsonInto(`{"rows":[[`+cell+`]]}`, out)
	case sdk.FnMediaList:
		h.calls = append(h.calls, c)
		if h.mediaErr != nil {
			return h.mediaErr
		}
		return jsonInto(h.mediaPage(raw), out)
	case sdk.FnMailSend:
		sent := len(h.fnCalls(sdk.FnMailSend))
		h.calls = append(h.calls, c)
		if sent < len(h.mailErrs) {
			if err := h.mailErrs[sent]; err != nil {
				return err
			}
		} else if h.mailErr != nil {
			return h.mailErr
		}
		if out == nil {
			return nil
		}
		return jsonInto(`{"sent":1}`, out)
	case sdk.FnMediaSign:
		h.calls = append(h.calls, c)
		if h.signErr != nil {
			return h.signErr
		}
		links := []map[string]any{}
		ids, _ := raw["ids"].([]any)
		prefix := h.signURL
		if prefix == "" {
			prefix = "/-/pm/t-"
		}
		for _, id := range ids {
			if h.signMissing[id.(string)] {
				return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "media.sign: unknown media id " + id.(string)}
			}
		}
		for _, id := range ids {
			links = append(links, map[string]any{"id": id, "url": prefix + id.(string), "expires_at": "2030-01-01T00:00:00Z"})
		}
		b, _ := json.Marshal(links)
		return jsonInto(string(b), out)
	case sdk.FnMediaBundle:
		h.calls = append(h.calls, c)
		b := sdk.MediaBundle{Parts: []sdk.MediaBundlePart{{URL: "/-/pm/b1", Bytes: 1000}}}
		if h.bundle != nil {
			var err error
			if b, err = h.bundle(raw); err != nil {
				return err
			}
		}
		raw, _ := json.Marshal(b)
		return jsonInto(string(raw), out)
	case sdk.FnEntitiesCreate, sdk.FnEntitiesUpdate, sdk.FnEntitiesDelete:
		h.calls = append(h.calls, c)
		answer := h.entities
		if answer == nil {
			answer = h.defaultEntities
		}
		cell, err := answer(fn, raw)
		if err != nil {
			return err
		}
		if out == nil {
			return nil
		}
		return jsonInto(cell, out)
	}
	h.t.Errorf("unexpected host call %q", fn)
	return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unsupported call " + fn}
}

// mediaPage answers media.list for the folder, limit (default 50, max 200) and offset.
func (h *fakeHost) mediaPage(args map[string]any) string {
	folder, _ := args["folder"].(string)
	items := h.media[strings.ToLower(strings.TrimLeft(folder, "/"))]
	limit, offset := 50, 0
	if v, ok := args["limit"].(float64); ok && v > 0 {
		limit = min(int(v), 200)
	}
	if v, ok := args["offset"].(float64); ok && v > 0 {
		offset = int(v)
	}
	if h.mediaMax > 0 {
		limit = min(limit, h.mediaMax)
	}
	page := []map[string]any{}
	if offset < len(items) {
		page = items[offset:min(offset+limit, len(items))]
	}
	b, _ := json.Marshal(map[string]any{"items": page, "total": len(items)})
	return string(b)
}

// defaultEntities answers create, update and delete like core: the entity
// echoes name, slug, attributes and status, and path is /g/<slug>.
func (h *fakeHost) defaultEntities(fn string, args map[string]any) (string, error) {
	if fn == sdk.FnEntitiesDelete {
		return `{}`, nil
	}
	id, _ := args["id"].(string)
	if fn == sdk.FnEntitiesCreate {
		h.created++
		id = "e-" + strconv.Itoa(h.created)
	}
	slug, _ := args["slug"].(string)
	status, _ := args["status"].(string)
	if status == "" {
		status = "published"
	}
	b, _ := json.Marshal(map[string]any{
		"id": id, "slug": slug, "path": "/g/" + slug, "url": "https://example.test/g/" + slug, "status": status,
		"name": args["name"], "attributes": args["attributes"],
	})
	return string(b), nil
}

// fnCalls returns the recorded calls of one host function.
func (h *fakeHost) fnCalls(fn string) []call {
	var out []call
	for _, c := range h.calls {
		if c.fn == fn {
			out = append(out, c)
		}
	}
	return out
}

// count returns how many times fn was called.
func (h *fakeHost) count(fn string) int { return len(h.fnCalls(fn)) }

// mails returns the raw arguments (to, subject, text, headers) of each mail.send call in order.
func (h *fakeHost) mails() []map[string]any {
	var out []map[string]any
	for _, c := range h.fnCalls(sdk.FnMailSend) {
		out = append(out, c.raw)
	}
	return out
}

// publicGet runs a public GET through serve.
func publicGet(t *testing.T, pattern string, pathValues map[string]string, cookies map[string]string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, PathValues: pathValues, Cookies: cookies})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// publicPost runs a public form post through serve.
func publicPost(t *testing.T, pattern string, pathValues map[string]string, body string, cookies map[string]string, addrKey string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{
		Method: http.MethodPost, Path: pattern, Pattern: pattern, PathValues: pathValues, Body: body, Cookies: cookies, AddrKey: addrKey,
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// noCalls fails the test when any host call was made.
func (h *fakeHost) noCalls() {
	h.t.Helper()
	if len(h.calls) != 0 {
		h.t.Fatalf("unexpected host calls: %+v", h.calls)
	}
}

// guardWords are refused by core's SQL guard anywhere in a statement.
var guardWords = map[string]bool{
	"public": true, "set_config": true, "current_setting": true, "copy": true,
	"information_schema": true, "session_user": true,
}

var guardWord = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// assertGuardWords fails when sql holds a word the host's SQL guard refuses.
func assertGuardWords(t *testing.T, sql string) {
	t.Helper()
	for _, w := range guardWord.FindAllString(strings.ToLower(sql), -1) {
		if guardWords[w] || strings.HasPrefix(w, "pg_") || strings.HasPrefix(w, "dblink") {
			t.Errorf("SQL holds the refused word %q: %.80q", w, sql)
		}
	}
}

// adminRequest runs one admin request through serve and decodes the JSON body.
func adminRequest(t *testing.T, r sdk.HTTPRequest) (int, map[string]any) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if strings.HasPrefix(res.Headers["Content-Type"], "application/json") {
		if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
			t.Fatalf("%s %s: body %q: %v", r.Method, r.Pattern, res.Body, err)
		}
	}
	return res.Status, body
}

// adminGet runs a GET admin request.
func adminGet(t *testing.T, pattern string, user *sdk.HTTPUser, query map[string][]string) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, User: user, Query: query})
}

// adminPost runs a POST admin request with a JSON body.
func adminPost(t *testing.T, pattern string, pathValues map[string]string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodPost, Path: pattern, Pattern: pattern, PathValues: pathValues, User: user, Body: body})
}

// TestFakeHostMediaPaging checks 250 files come in pages of 200 and 50, folder match ignoring case and a leading slash.
func TestFakeHostMediaPaging(t *testing.T) {
	h := newFakeHost(t)
	items := make([]map[string]any, 250)
	for i := range items {
		items[i] = map[string]any{"id": "m" + strconv.Itoa(i), "filename": "f" + strconv.Itoa(i) + ".jpg"}
	}
	h.media = map[string][]map[string]any{"clients/one": items}
	page := func(offset int) (n, total int) {
		var res struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		}
		args := map[string]any{"folder": "/Clients/One", "limit": 500, "offset": offset}
		if err := callHost(sdk.FnMediaList, args, &res); err != nil {
			t.Fatal(err)
		}
		return len(res.Items), res.Total
	}
	if n, total := page(0); n != 200 || total != 250 {
		t.Errorf("page 1: %d of %d", n, total)
	}
	if n, total := page(200); n != 50 || total != 250 {
		t.Errorf("page 2: %d of %d", n, total)
	}
	if n, total := page(250); n != 0 || total != 250 {
		t.Errorf("page 3: %d of %d", n, total)
	}
}

// TestFakeHostEntitiesDefault checks the default entity stub.
func TestFakeHostEntitiesDefault(t *testing.T) {
	h := newFakeHost(t)
	var e struct {
		ID, Slug, Path, Status, Name string
	}
	err := callHost(sdk.FnEntitiesCreate, map[string]any{"name": "Private gallery", "slug": "abc1234567", "status": "draft"}, &e)
	if err != nil || e.ID != "e-1" || e.Path != "/g/abc1234567" || e.Status != "draft" || e.Name != "Private gallery" {
		t.Fatalf("create: %+v %v", e, err)
	}
	if err := callHost(sdk.FnEntitiesUpdate, map[string]any{"id": "e-1", "slug": "abc1234567", "status": "published"}, &e); err != nil || e.Status != "published" {
		t.Fatalf("update: %+v %v", e, err)
	}
	if err := callHost(sdk.FnEntitiesDelete, map[string]any{"id": "e-1"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := len(h.fnCalls(sdk.FnEntitiesCreate)); got != 1 || len(h.calls) != 3 {
		t.Errorf("calls = %d create, %d total", got, len(h.calls))
	}
}

// TestFakeHostBundleAndMail checks the default bundle answer, a custom one, the absolute sign prefix and mail errors by call order.
func TestFakeHostBundleAndMail(t *testing.T) {
	h := newFakeHost(t)
	var b sdk.MediaBundle
	if err := callHost(sdk.FnMediaBundle, sdk.MediaBundleArgs{IDs: []string{"a"}, Size: "large", Name: "x", TTLSeconds: 60}, &b); err != nil || len(b.Parts) != 1 || b.Parts[0].URL != "/-/pm/b1" {
		t.Fatalf("default bundle: %+v %v", b, err)
	}
	h.bundle = func(map[string]any) (sdk.MediaBundle, error) {
		return sdk.MediaBundle{}, &sdk.HostError{Code: sdk.ErrRateLimited}
	}
	if err := callHost(sdk.FnMediaBundle, sdk.MediaBundleArgs{IDs: []string{"a"}}, &b); hostCode(err) != sdk.ErrRateLimited {
		t.Errorf("bundle error code = %q", hostCode(err))
	}
	h.signURL = "https://site.test/-/pm/t-"
	var links []sdk.MediaLink
	if err := callHost(sdk.FnMediaSign, sdk.MediaSignArgs{IDs: []string{"m1"}}, &links); err != nil || links[0].URL != "https://site.test/-/pm/t-m1" {
		t.Errorf("sign: %+v %v", links, err)
	}
	h.mailErrs = []error{nil, &sdk.HostError{Code: sdk.ErrRateLimited}}
	h.mailErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	args := sdk.MailSendArgs{To: []string{"a@example.com"}, Subject: "s", Text: "t", Headers: map[string]string{sdk.HeaderListUnsubscribe: "<https://x.test/u>"}}
	want := []string{"", sdk.ErrRateLimited, sdk.ErrUnavailable}
	for i, w := range want {
		err := callHost(sdk.FnMailSend, args, nil)
		if (w == "") != (err == nil) || (err != nil && hostCode(err) != w) {
			t.Errorf("mail %d: err %v, want code %q", i, err, w)
		}
	}
	if m := h.mails(); len(m) != 3 || m[0]["subject"] != "s" || m[0]["headers"] == nil {
		t.Errorf("mails = %v", m)
	}
}
