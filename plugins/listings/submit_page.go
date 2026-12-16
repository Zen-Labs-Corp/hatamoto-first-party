package main

import (
	"fmt"
	"maps"

	"hatamoto.dev/sdk"
)

const (
	submitType     = "listing_submit"
	submitOptsKey  = "submit_opts:"
	submitOptsTTL  = 600 // seconds the category and area options are kept
	defaultSignin  = "/account"
	submitBase     = "/p/listings/c"
	submitCategory = "category"
	submitArea     = "area"
)

// submitText are the words of the listing_submit section; the text prop
// overrides each one. The status words match the keys /c/submit puts in a view
// token and are copied from dashText.
var submitText = map[string]string{
	"title": "Add your business", "name": "Name", "category": "Category", "area": "Area", "address": "Address",
	"postcode": "Postcode", "phone": "Phone", "website": "Website", "hours": "Opening hours", "closed": "Closed",
	"send": "Send for checking", "note": "We check every new place before it appears.",
	"signin": "Sign in to add your business.", "signin_label": "Sign in", "none": "-",
}

// submitStatusWords are the dashText words the section shows as a message.
var submitStatusWords = []string{"submit_sent", "duplicate", "claim_instead", "missing", "bad_category", "limit", "too_long", "unavailable", "signed_out"}

func submitWords(b sdk.Block) map[string]string {
	words := maps.Clone(submitText)
	for _, k := range submitStatusWords {
		words[k] = dashText[k]
	}
	if m, ok := b.Content["text"].(map[string]any); ok {
		for k := range words {
			if v, ok := m[k].(string); ok && label(v) != "" {
				words[k] = label(v)
			}
		}
	}
	return words
}

// fillSubmit sets the view model of the first visible listing_submit block. It
// only reads: no cookie, no row change, and a failure leaves the block as it was.
func fillSubmit(p sdk.PageContext, blocks []sdk.Block, s settings) {
	for i, b := range blocks {
		if b.Type != submitType || b.Hidden {
			continue
		}
		if nb, ok := submitPage(p, b); ok {
			blocks[i] = nb
		}
		return
	}
}

func submitProp(b sdk.Block, name, def string) string {
	if v, ok := b.Content[name].(string); ok && v != "" {
		return v
	}
	return def
}

func submitPage(p sdk.PageContext, b sdk.Block) (sdk.Block, bool) {
	key, err := hmacSecret()
	if err != nil {
		return b, false
	}
	words := submitWords(b)
	lst := map[string]any{"title": words["title"], "note": words["note"]}
	if t := p.Query["t"]; t != "" {
		if v, ok := readView(key, t); ok && v.K == "msg" {
			submitMessage(lst, v, words)
		}
	}
	me := sessionOf(p.Cookies)
	bk := signBack(key, back{P: p.Path})
	if me == nil || bk == "" {
		href := submitProp(b, "signin_path", defaultSignin)
		if !alertsPathRe.MatchString(href) {
			href = defaultSignin
		}
		lst["signin"] = map[string]any{"text": words["signin"], "href": href, "label": words["signin_label"]}
	} else {
		cats := optionRows(submitOptions(submitProp(b, "category_schema", submitCategory)))
		areas := optionRows(submitOptions(submitProp(b, "area_schema", submitArea)))
		selects := make([]map[string]any, maxSuggestCategories)
		for i := range selects {
			selects[i] = map[string]any{"required": i == 0, "options": cats}
		}
		lst["form"] = map[string]any{
			"action": submitBase + "/submit", "b": bk, "c": csrfFor(key, me.SidHash),
			"categories": selects, "areas": areas, "hours": editHoursRows(nil), "w": words,
		}
	}
	c := maps.Clone(b.Content)
	if c == nil {
		c = map[string]any{}
	}
	c["lst"] = lst
	b.Content = c
	return b, true
}

// submitMessage sets the status message of a view token; a duplicate also names
// the existing entry and links to its claim page.
func submitMessage(lst map[string]any, v view, words map[string]string) {
	w, ok := words[v.M]
	if !ok || v.M == "" {
		return
	}
	if v.M != "duplicate" {
		lst["message"] = w
		return
	}
	var e entryRef
	if v.E == "" || callHost(sdk.FnEntitiesGet, map[string]any{"id": v.E}, &e) != nil || e.ID == "" {
		return
	}
	lst["message"] = fmt.Sprintf(w, plainText(e.Name, false))
	lst["claim"] = map[string]any{"href": "/claim?t=" + e.ID, "label": words["claim_instead"]}
}

// submitOpt is one option of a category or area select.
type submitOpt struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// optionRows is the template form of the options.
func optionRows(opts []submitOpt) []map[string]any {
	rows := make([]map[string]any, len(opts))
	for i, o := range opts {
		rows[i] = map[string]any{"id": o.ID, "name": o.Name}
	}
	return rows
}

// submitOptions lists the published entries of a content type by name, cached
// in kv. A host error gives an empty list.
func submitOptions(schema string) []submitOpt {
	var opts []submitOpt
	if ok, err := kvGet(submitOptsKey+schema, &opts); err == nil && ok {
		return opts
	}
	opts = []submitOpt{}
	for _, o := range areaOptions(schema) {
		opts = append(opts, submitOpt{ID: o.Text, Name: o.Label})
	}
	if len(opts) > 0 { // an empty list may be a host error: do not keep it
		_ = kvSetTTL(submitOptsKey+schema, opts, submitOptsTTL)
	}
	return opts
}
