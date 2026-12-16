package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// sharer is a provider that stores an issue's body once and then sends only
// each reader's tokens.
type sharer interface {
	share(issueID int64, variant string, sb sharedBody, b *budget) (alias string, ok bool)
	// forget drops the cached answer for alias (the provider no longer knows it).
	forget(issueID int64, alias string)
	// refuse marks the issue's template as unusable: its mail goes plain.
	refuse(issueID int64, alias string)
}

// cleaner deletes what the provider stored for issues that are over.
type cleaner interface{ cleanup(b *budget) }

const (
	pmTplBase = "https://api.postmarkapp.com/templates"
	// pmTplKV prefixes the kv keys pm_tpl:<issue>:<alias>. The value is "ok"
	// (stored), "no" (refused: the plain path is used) or "pending" (set before
	// the create, so a kill cannot leave a template cleanup does not know).
	pmTplKV = "pm_tpl:"
)

// pmAlias names an issue's template: letters, digits and "-" only, starting
// with a letter (Postmark's alias rule). The hash makes a changed body a new alias.
func pmAlias(issueID int64, variant string, sb sharedBody) string {
	sum := sha256.Sum256([]byte(sb.Subject + "\x00" + sb.HTML + "\x00" + sb.Text))
	return "hm-nl-" + strconv.FormatInt(issueID, 10) + "-" + variant + "-" + hex.EncodeToString(sum[:8])
}

func pmTplKey(issueID int64, alias string) string {
	return pmTplKV + strconv.FormatInt(issueID, 10) + ":" + alias
}

func (p postmark) tplHeaders() map[string]string {
	return map[string]string{
		"Accept": "application/json", "Content-Type": "application/json",
		"X-Postmark-Server-Token": p.s.PostmarkToken,
	}
}

func kvGet(key string) (string, bool) {
	var kv struct {
		Found bool
		Value string
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": key}, &kv); err != nil || !kv.Found {
		return "", false
	}
	return kv.Value, true
}

func kvPut(key, value string) bool {
	return callHost(sdk.FnKVSet, map[string]any{"key": key, "value": value}, nil) == nil
}

// pmErrorCode reads the ErrorCode of an API answer body.
func pmErrorCode(body string) int {
	var e struct{ ErrorCode int }
	_ = json.Unmarshal([]byte(body), &e)
	return e.ErrorCode
}

// pmTplGone reports an answer that says the template does not exist: a 404, or
// Postmark's 422 with error code 1101.
func pmTplGone(r fetchResp) bool {
	return r.Code == "" && (r.Status == 404 || (r.Status == 422 && pmErrorCode(r.Body) == 1101))
}

// share makes sure the issue's template exists at Postmark. ok is false when
// the plain path must be used (refused, cached) or when this tick could not
// finish (retried next tick).
func (p postmark) share(issueID int64, variant string, sb sharedBody, b *budget) (string, bool) {
	alias := pmAlias(issueID, variant, sb)
	key := pmTplKey(issueID, alias)
	switch v, _ := kvGet(key); v {
	case "ok":
		return alias, true
	case "no":
		return "", false
	}
	if !kvPut(key, "pending") {
		return "", false
	}
	get := fetchFn(fetchReq{Method: "GET", URL: pmTplBase + "/" + alias, Headers: p.tplHeaders()}, b)
	switch {
	case get.Code == "" && get.Status == 200:
		kvPut(key, "ok")
		return alias, true
	case !pmTplGone(get):
		logWarn("send: postmark template check " + fetchWhy(get))
		return "", false
	}
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]string{
		"Name": alias, "Alias": alias, "Subject": sb.Subject, "HtmlBody": sb.HTML, "TextBody": sb.Text,
		"TemplateType": "Standard",
	})
	if body.Len() > pmMaxOne {
		// Too large to send in one request: this issue goes plain.
		kvPut(key, "no")
		return "", false
	}
	post := fetchFn(fetchReq{Method: "POST", URL: pmTplBase, Body: body.String(), Headers: p.tplHeaders()}, b)
	switch {
	case post.Code == "" && post.Status >= 200 && post.Status < 300:
		kvPut(key, "ok")
		return alias, true
	case post.Code == "" && post.Status == 422 && pmAccountReason(pmErrorCode(post.Body)) == "":
		// The template itself is refused (a limit, a field, the syntax): permanent.
		kvPut(key, "no")
		logWarn("send: postmark template refused")
	default:
		logWarn("send: postmark template create " + fetchWhy(post))
	}
	return "", false
}

// fetchWhy names a failed answer for a log line: the host code or the status.
func fetchWhy(r fetchResp) string {
	if r.Code != "" {
		return r.Code
	}
	return strconv.Itoa(r.Status)
}

func (p postmark) forget(issueID int64, alias string) {
	_ = callHost(sdk.FnKVDelete, map[string]any{"key": pmTplKey(issueID, alias)}, nil)
}

// refuse caches "no" for alias: Postmark failed a send with it, so asking again
// would only fail again.
func (p postmark) refuse(issueID int64, alias string) {
	kvPut(pmTplKey(issueID, alias), "no")
}

// sqlOverIssues keeps the issue ids that are over or gone: only an issue that
// is planned, started or sending still needs its templates.
const sqlOverIssues = `SELECT coalesce(jsonb_agg(x::bigint), '[]'::jsonb) FROM jsonb_array_elements_text($1::jsonb) x
WHERE NOT EXISTS (SELECT 1 FROM issues WHERE id = x::bigint AND state NOT IN ('done', 'stopped', 'cancelled'))`

// cleanup deletes the templates of issues that are over, as far as the budget allows.
func (p postmark) cleanup(b *budget) {
	var list struct{ Keys []string }
	if err := callHost(sdk.FnKVList, map[string]any{"prefix": pmTplKV, "limit": 100}, &list); err != nil || len(list.Keys) == 0 {
		return
	}
	byIssue := map[string][]string{}
	var ids []string
	for _, k := range list.Keys {
		id, alias, ok := strings.Cut(strings.TrimPrefix(k, pmTplKV), ":")
		if !ok || id == "" || alias == "" {
			continue
		}
		if _, seen := byIssue[id]; !seen {
			ids = append(ids, id)
		}
		byIssue[id] = append(byIssue[id], alias)
	}
	if len(ids) == 0 {
		return
	}
	arg, _ := json.Marshal(ids)
	var over []int64
	if err := dbJSON(sqlOverIssues, &over, string(arg)); err != nil {
		logWarn("send: postmark template cleanup " + hostCode(err))
		return
	}
	for _, issue := range over {
		id := strconv.FormatInt(issue, 10)
		for _, alias := range byIssue[id] {
			if !b.ok() {
				return
			}
			if v, _ := kvGet(pmTplKV + id + ":" + alias); v == "no" {
				p.forget(issue, alias)
				continue
			}
			r := fetchFn(fetchReq{Method: "DELETE", URL: pmTplBase + "/" + alias, Headers: p.tplHeaders()}, b)
			if r.Code == "" && ((r.Status >= 200 && r.Status < 300) || pmTplGone(r)) {
				p.forget(issue, alias)
			}
		}
	}
}
