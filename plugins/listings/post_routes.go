package main

import (
	"net/url"
	"strconv"

	"hatamoto.dev/sdk"
)

const (
	postPersonDay = 20  // drafts one contributor may save per day
	postSiteDay   = 300 // drafts the whole site takes per day
)

// submitOrPost sends a fields-mode form (it carries the spec hash s) to
// postAction; every other form goes to submitBiz unchanged.
func submitOrPost(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	if form.Get("s") != "" {
		return postAction(key, b, c, form)
	}
	return submitBiz(key, b, c, form)
}

// fieldMsgBack answers with a message that names a form field.
func fieldMsgBack(key []byte, b back, msg, field string) sdk.HTTPResponse {
	return seeOther(backURL(b, signView(key, view{K: "msg", M: msg, L: field, X: now().Add(viewMsgTTL).Unix()})))
}

// postAction is POST /c/submit of the fields mode: save a draft (and show its
// preview) or send it. Not found and not yours get the same "gone" answer.
func postAction(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	sp, ok := loadSpec(form.Get("s"))
	if !ok {
		return msgBack(key, b, "page_changed")
	}
	switch form.Get("a") {
	case "save":
		return postSave(key, b, c, form, sp)
	case "send":
		return postSend(key, b, c, form, sp)
	}
	return plain(400, "bad request")
}

// draftID reads the optional id of an existing draft; 0 when absent or bad.
func draftID(form url.Values) (int64, bool) {
	p := form.Get("p")
	if p == "" {
		return 0, true
	}
	if !alertIDRe.MatchString(p) {
		return 0, false
	}
	id, err := strconv.ParseInt(p, 10, 64)
	return id, err == nil
}

func postSave(key []byte, b back, c *contributor, form url.Values, sp postSpec) sdk.HTTPResponse {
	name, attrs, _, msg, field := readPostForm(sp, form)
	if msg != "" {
		return fieldMsgBack(key, b, msg, field)
	}
	id, ok := draftID(form)
	if !ok {
		return msgBack(key, b, "gone")
	}
	schema := defaultSlug
	if slugs := loadSettings().SchemaSlugs; len(slugs) > 0 {
		schema = slugs[0]
	}
	kind, entityID, days := "create", "", sp.Days
	if b.E != "" {
		x, err := managedEntry(c.ID, b.E)
		if err != nil {
			if err == errNoRows {
				return msgBack(key, b, "gone")
			}
			return unavailableReply()
		}
		kind, entityID, days = "edit", b.E, x.Days
		for _, k := range ruleFields {
			delete(attrs, k) // the fixed values are for a create: an edit never reopens an entry
		}
		if x.Schema != "" {
			schema = x.Schema
		}
	} else {
		attrs[sp.DaysAttr] = renewDate(now(), "", sp.Days)
	}
	for _, l := range []struct {
		what, id string
		max      int
	}{
		{"post-person", strconv.FormatInt(c.ID, 10), postPersonDay},
		{"post-site", "", postSiteDay},
	} {
		under, err := limitHit("glob", keyedHash(key, l.what, l.id), l.max)
		switch {
		case err != nil:
			return unavailableReply()
		case !under:
			return msgBack(key, b, "limit")
		}
	}
	id, err := saveDraft(c.ID, id, kind, entityID, schema, name, attrs, days)
	switch {
	case err == errNoRows:
		return msgBack(key, b, "gone")
	case err == errTooLong:
		return msgBack(key, b, "too_long")
	case err != nil:
		return unavailableReply()
	}
	return seeOther(backURL(b, signView(key, view{K: "post", E: strconv.FormatInt(id, 10), X: now().Add(viewMsgTTL).Unix()})))
}

func postSend(key []byte, b back, c *contributor, form url.Values, sp postSpec) sdk.HTTPResponse {
	id, ok := draftID(form)
	if !ok || id == 0 {
		return msgBack(key, b, "gone")
	}
	row, err := ownPending(c.ID, id)
	switch {
	case err == errNoRows || err == nil && row.State != "draft":
		return msgBack(key, b, "gone")
	case err != nil:
		return unavailableReply()
	}
	if imageMarkup(row.Name, row.Attrs) { // the host never publishes it automatically: nothing is sent or spent
		return seeOther(backURL(b, signView(key, view{K: "post", E: strconv.FormatInt(id, 10), M: "image_markup", X: now().Add(viewMsgTTL).Unix()})))
	}
	s := loadSettings()
	var live map[string]any
	liveName := ""
	if row.Kind == "edit" {
		var ok bool
		if liveName, live, ok = liveEntry(c.ID, row.EntityID); !ok {
			return msgBack(key, b, "gone")
		}
	}
	reason := waitReason(row.Kind, row.Name, row.Attrs, urlAttrs(sp), live)
	if reason == "" && row.Kind == "edit" && row.Name != liveName {
		reason = "text_edit"
	}
	kind := row.Kind
	if kind == "edit" && reason == "" {
		kind = "update"
	}
	if reason == "" && kind == "create" {
		has, err := hasPublished(c.ID)
		if err != nil {
			return unavailableReply()
		}
		reason = holdReason(s.SubmitHold, has)
	}
	if reason == "" && row.Kind == "create" && s.HoldNewLinkHosts && !knownLinkHost(linkHostOf(row.Attrs), s) {
		reason = "new_link_host"
	}
	if reason == "" && row.Schema != suggestSchema {
		reason = "not_covered" // the standing rule covers the listing type only; nothing is staged
	}
	action := "post"
	if row.Kind == "edit" {
		action = "edit" // changes to a live entry spend nothing
	}
	spendID, ok := spendAllowance(c.ID, action, row.EntityID, id)
	if !ok {
		return msgBack(key, b, "no_allowance")
	}
	state, word := "queued", "post_queued"
	switch reason {
	case "":
	case "link", "new_link_host":
		state, word = "waiting_review", "post_held_link"
	default:
		state, word = "waiting_review", "post_held"
	}
	if reason == "new_link_host" {
		reason = "link" // the stored reasons are a fixed set; a clean post held as "link" is a new-host hold
	}
	switch err := sendPending(c.ID, id, kind, state, reason); {
	case err == errBusy:
		ledgerGiveBack(spendID)
		return msgBack(key, b, "busy")
	case err == errNoRows:
		ledgerGiveBack(spendID)
		return msgBack(key, b, "gone")
	case err != nil:
		ledgerGiveBack(spendID)
		return unavailableReply()
	}
	return msgBack(key, b, word)
}

// urlAttrs lists the attributes the spec declares as links.
func urlAttrs(sp postSpec) []string {
	var out []string
	for _, f := range sp.Fields {
		if f.Kind == "url" {
			out = append(out, f.Attr)
		}
	}
	return out
}
