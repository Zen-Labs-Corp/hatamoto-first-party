package main

import (
	"fmt"
	"html"
	"maps"
	"slices"
	"strconv"
	"strings"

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
	"finish_title": "Finish signing in", "finish": "Finish signing in",
	"signin_email": "Your work email", "signin_continue": "Continue", "signin_note": "We send a sign-in link. No password.",
	// The fields mode (a form the site declares).
	"post_title": "Add an entry", "preview_title": "Check your entry", "save": "Preview", "send_post": "Send", "edit_post": "Edit",
	"post_queued": "Thanks. Your entry goes live in a few minutes.", "post_held": "Thanks. Your entry goes live after the site owner checks it.",
	"image_markup":   "Your entry has image code in it (for example <img or ![...]). Images cannot be posted here. Remove it and send again.",
	"post_held_link": "Thanks. Your entry has a link to another site, so it goes live after the site owner checks it.",
	"see_entries":    "See your entries", "field_missing": "Fill in %s.", "field_invalid": "Check %s and try again.",
	"page_changed": "This form changed. Reload the page and try again.", "no_allowance": "You cannot send more entries right now.",
	"comma_hint": "Separate with commas", "yes": "Yes", "no": "No",
	// Empty until a kit or block sets them: nothing renders by default.
	"step_form": "", "step_preview": "", "cost_note": "",
}

// submitStatusWords are the dashText words the section shows as a message.
var submitStatusWords = []string{"submit_sent", "duplicate", "claim_instead", "missing", "bad_category", "limit", "too_long", "unavailable", "signed_out", "gone", "busy", "sent", "signed_in", "signin_limit"}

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
	if sp, ok := parsePostSpec(b); ok {
		return postPage(p, b, sp, key, words)
	}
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

// postPage is the fields mode of the section: the declared form, and the
// preview of a saved draft. It only reads (and caches the spec in kv).
func postPage(p sdk.PageContext, b sdk.Block, sp postSpec, key []byte, words map[string]string) (sdk.Block, bool) {
	hash := storeSpec(sp)
	if hash == "" {
		return b, false
	}
	rememberPostPath(p.Path)
	lst := map[string]any{"title": words["post_title"], "note": words["note"], "step": words["step_form"]}
	var v view
	if t := p.Query["t"]; t != "" {
		if rv, ok := readView(key, t); ok {
			v = rv
		}
	}
	if v.K == "msg" || (v.K == "post" && v.M != "") {
		postMessage(lst, v, words, sp.SigninPath)
	}
	me := sessionOf(p.Cookies)
	if bk := signBack(key, back{P: p.Path}); me == nil && v.K == "link" {
		lst["finish"] = map[string]any{"action": submitBase + "/link", "title": words["finish_title"], "button": words["finish"], "t": p.Query["t"]}
	} else if me == nil && bk != "" {
		lst["signin_form"] = map[string]any{"action": submitBase + "/signin", "b": bk, "email": words["signin_email"], "send": words["signin_continue"], "note": words["signin_note"]}
	} else if me == nil || bk == "" {
		lst["signin"] = map[string]any{"text": words["signin"], "href": sp.SigninPath, "label": words["signin_label"]}
	} else {
		form := func(entityID string, name string, vals map[string]any, draftID int64) map[string]any {
			f := map[string]any{
				"action": submitBase + "/submit", "b": signBack(key, back{P: p.Path, E: entityID}), "c": csrfFor(key, me.SidHash),
				"s": hash, "name_value": name, "fields": formFields(sp, vals, words), "w": words,
			}
			if draftID > 0 {
				f["p"] = strconv.FormatInt(draftID, 10)
			}
			return f
		}
		row, haveRow := ownDraftOf(me.ID, v)
		switch {
		case haveRow:
			lst["title"] = words["preview_title"]
			lst["step"] = words["step_preview"]
			f := form(row.EntityID, row.Name, row.Attrs, row.ID)
			lst["post"] = f
			lst["preview"] = map[string]any{
				"rows": previewRows(sp, row, words), "w": words,
				"send": map[string]any{"action": f["action"], "b": f["b"], "c": f["c"], "s": hash, "p": f["p"]},
			}
		case v.K == "post_edit":
			if name, vals, ok := liveEntry(me.ID, v.E); ok {
				lst["post"] = form(v.E, name, vals, 0)
				break
			}
			lst["post"] = form("", "", nil, 0)
		default:
			lst["post"] = form("", "", nil, 0)
		}
		if !haveRow {
			lst["cost"] = words["cost_note"]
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

// postMessage sets the message of a view token; a sent post also links to the
// contributor's account page.
func postMessage(lst map[string]any, v view, words map[string]string, signinPath string) {
	w, ok := words[v.M]
	if !ok || v.M == "" {
		return
	}
	if v.L == "name" {
		v.L = words["name"] // the built-in name input: say what the kit calls it
	}
	if strings.Contains(w, "%s") {
		w = fmt.Sprintf(w, plainText(v.L, false))
	}
	lst["message"] = w
	if v.M == "post_queued" || v.M == "post_held" || v.M == "post_held_link" {
		lst["claim"] = map[string]any{"href": signinPath, "label": words["see_entries"]}
	}
}

// ownDraftOf returns the contributor's own unsent post named by a post view.
// Another contributor's id, a sent post or a bad id gives false.
func ownDraftOf(cid int64, v view) (pendingRow, bool) {
	if v.K != "post" || !alertIDRe.MatchString(v.E) {
		return pendingRow{}, false
	}
	id, err := strconv.ParseInt(v.E, 10, 64)
	if err != nil {
		return pendingRow{}, false
	}
	row, err := ownPending(cid, id)
	return row, err == nil && row.State == "draft"
}

// liveEntry reads the name and attributes of an entry the contributor manages.
func liveEntry(cid int64, entityID string) (string, map[string]any, bool) {
	if !entityIDRe.MatchString(entityID) {
		return "", nil, false
	}
	if _, err := managedEntry(cid, entityID); err != nil {
		return "", nil, false
	}
	var e entryRef
	if callHost(sdk.FnEntitiesGet, map[string]any{"id": entityID}, &e) != nil || e.ID == "" {
		return "", nil, false
	}
	return e.Name, e.Attributes, true
}

// formFields is the template form of the declared fields, prefilled from vals.
func formFields(sp postSpec, vals map[string]any, words map[string]string) []map[string]any {
	rows := make([]map[string]any, len(sp.Fields))
	for i, f := range sp.Fields {
		v := vals[f.Attr]
		row := map[string]any{"name": formFieldPref + f.Attr, "kind": f.Kind, "label": f.Label, "required": f.Required}
		switch f.Kind {
		case "text":
			row["max"], row["value"] = maxOr(f.Max, 200), valueText(v)
		case "textarea":
			row["max"], row["value"] = maxOr(f.Max, 5000), plainRich(valueText(v))
		case "number":
			row["max"], row["value"] = "", valueText(v)
			if f.Max > 0 {
				row["max"] = strconv.Itoa(f.Max)
			}
		case "bool":
			on, _ := v.(bool)
			row["checked"] = on
		case "multi":
			have := valueList(v)
			if len(f.Options) == 0 {
				row["value"], row["hint"] = strings.Join(have, ", "), words["comma_hint"]
				break
			}
			row["options"] = optRows(f.Options, have)
		case "select":
			row["options"] = optRows(f.Options, valueList(v))
		default: // date, url
			row["value"] = valueText(v)
		}
		rows[i] = row
	}
	return rows
}

// optRows lists options with the chosen ones marked.
func optRows(opts []fieldOpt, chosen []string) []map[string]any {
	rows := make([]map[string]any, len(opts))
	for i, o := range opts {
		rows[i] = map[string]any{"value": o.Value, "label": o.Label, "selected": slices.Contains(chosen, o.Value)}
	}
	return rows
}

// previewRows lists the name and the filled fields of a draft as label and value.
func previewRows(sp postSpec, row pendingRow, words map[string]string) []map[string]any {
	rows := []map[string]any{{"label": words["name"], "value": row.Name}}
	for _, f := range sp.Fields {
		v, ok := row.Attrs[f.Attr]
		if !ok {
			continue
		}
		var val string
		switch f.Kind {
		case "bool":
			val = words["no"]
			if on, _ := v.(bool); on {
				val = words["yes"]
			}
		case "select", "multi":
			var labels []string
			for _, x := range valueList(v) {
				labels = append(labels, specOptLabel(f, x))
			}
			val = strings.Join(labels, ", ")
		case "textarea":
			val = plainRich(valueText(v))
		default:
			val = valueText(v)
		}
		if val != "" {
			rows = append(rows, map[string]any{"label": f.Label, "value": val})
		}
	}
	return rows
}

func specOptLabel(f fieldSpec, value string) string {
	for _, o := range f.Options {
		if o.Value == value {
			return o.Label
		}
	}
	return value
}

// valueText shows a stored value as input text.
func valueText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

// valueList shows a stored value as a list of strings.
func valueList(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []string:
		return t
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// plainRich undoes richText: paragraphs become blank-line separated text.
func plainRich(s string) string {
	s = strings.ReplaceAll(s, "</p><p>", "\n\n")
	s = strings.NewReplacer("<p>", "", "</p>", "", "<br>", "\n").Replace(s)
	return html.UnescapeString(s)
}
