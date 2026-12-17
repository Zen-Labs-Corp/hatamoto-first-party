package main

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	submitPersonDay = 3  // new entries one contributor may send per day
	submitSiteDay   = 50 // new entries the whole site takes per day

	minSubmitName     = 2
	maxSubmitName     = 120
	maxSubmitPostcode = 12
	maxSubmitAddress  = 120 // the address field's maxLength in the kits' schemas
)

// bizSubmission is a new entry a signed-in contributor proposes: the entry
// attributes under the site's attribute names, and the keys used to spot a
// duplicate.
type bizSubmission struct {
	Name        string
	Attrs       map[string]any
	NameKey     string
	PostcodeKey string
	PhoneKey    string
}

// nameKey is the name reduced to lower-case letters and digits.
func nameKey(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(unicode.ToLower(r))
		}
	}
	return sb.String()
}

// postcodeKey is the postcode upper-cased without spaces.
func postcodeKey(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

// phoneKey is the digits of a phone number, "" when there are fewer than 7.
func phoneKey(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			sb.WriteRune(r)
		}
	}
	if sb.Len() < 7 {
		return ""
	}
	return sb.String()
}

// readBizForm reads the new-entry form. The word is "missing" when the name,
// the postcode or the category is absent. Pure: no host call.
func readBizForm(s settings, form url.Values) (bizSubmission, string) {
	name := capRunes(plainText(form.Get("name"), false), maxSubmitName)
	postcode := capRunes(plainText(form.Get("postcode"), false), maxSubmitPostcode)
	var cats []string
	for _, v := range form["category"] {
		v = strings.TrimSpace(v)
		if entityIDRe.MatchString(v) && !containsString(cats, v) && len(cats) < maxSuggestCategories {
			cats = append(cats, v)
		}
	}
	if utf8.RuneCountInString(name) < minSubmitName || postcodeKey(postcode) == "" || len(cats) == 0 {
		return bizSubmission{}, "missing"
	}
	attrs := map[string]any{
		s.attr("category_attr"): cats,
		s.attr("postcode_attr"): postcode,
	}
	if v := strings.TrimSpace(form.Get("area")); entityIDRe.MatchString(v) {
		if s.attr("area_attr") == s.attr("category_attr") {
			return bizSubmission{}, "missing" // the area would replace the categories
		}
		attrs[s.attr("area_attr")] = []string{v}
	}
	if v := capRunes(plainText(form.Get("address"), false), maxSubmitAddress); v != "" {
		attrs[s.attr("address_line_attr")] = v
	}
	phone := strings.TrimSpace(form.Get("phone"))
	if suggestPhoneRe.MatchString(phone) {
		attrs[attrPhone] = phone
	} else {
		phone = ""
	}
	if v := strings.TrimSpace(form.Get("website")); v != "" && len(v) <= maxSuggestURL &&
		(strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://")) && !strings.ContainsAny(v, " \t\r\n<>\"") {
		attrs[attrWebsite] = v
	}
	if hours, ok := readSuggestHours(form, nil); ok {
		attrs[s.attr("hours_attr")] = hours
	}
	return bizSubmission{Name: name, Attrs: attrs, NameKey: nameKey(name), PostcodeKey: postcodeKey(postcode), PhoneKey: phoneKey(phone)}, ""
}

func containsString(list []string, v string) bool {
	for _, it := range list {
		if it == v {
			return true
		}
	}
	return false
}

// dupSQL finds a published entry or an open submission with the same name and
// postcode, or the same phone number. $1 name key, $2 postcode key, $3 phone
// key, $4 the postcode attribute.
const dupSQL = `SELECT jsonb_build_object('entity', m.entity_id, 'name', m.name,
 'sub', (SELECT id FROM lst_submissions WHERE status IN ('open', 'sent') AND ((name_key = $1::text AND postcode_key = $2::text) OR ($3::text <> '' AND phone_key = $3::text)) LIMIT 1))
FROM (SELECT 1) x LEFT JOIN LATERAL (SELECT e.entity_id, e.name FROM lst_entries e WHERE e.published
 AND ((lower(regexp_replace(e.name, '[^[:alnum:]]', '', 'g')) = $1::text AND upper(replace(COALESCE(e.facets->>$4::text, ''), ' ', '')) = $2::text)
 OR ($3::text <> '' AND regexp_replace(COALESCE(e.facets->>'phone', ''), '[^0-9]', '', 'g') = $3::text)) LIMIT 1) m ON true`

const insertSubmissionSQL = `WITH r AS (
INSERT INTO lst_submissions (contributor_id, fields, name_key, postcode_key, phone_key, duplicate_of)
VALUES ($1::bigint, $2::jsonb, $3::text, $4::text, $5::text, $6::text) RETURNING id)
SELECT jsonb_build_object('id', id) FROM r`

// msgBackEntry is msgBack with an entry id in the signed view, for the
// duplicate message.
func msgBackEntry(key []byte, b back, word, entityID string) sdk.HTTPResponse {
	return seeOther(backURL(b, signView(key, view{K: "msg", M: word, E: entityID, X: now().Add(viewMsgTTL).Unix()})))
}

// submitBiz is POST /c/submit: a signed-in contributor proposes a new entry.
// It is stored only, even when a duplicate is found: the owner decides.
func submitBiz(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	s := loadSettings()
	sub, word := readBizForm(s, form)
	if word != "" {
		return msgBack(key, b, word)
	}
	if !submitRefsOK(s, sub.Attrs) {
		return msgBack(key, b, "missing")
	}
	raw, err := json.Marshal(map[string]any{"name": sub.Name, "attrs": sub.Attrs})
	if err != nil {
		return unavailableReply()
	}
	if len(raw) > maxSuggestBytes {
		return msgBack(key, b, "too_long")
	}
	for _, l := range []struct {
		what, id string
		max      int
	}{
		{"submit-person", strconv.FormatInt(c.ID, 10), submitPersonDay},
		{"submit-site", "", submitSiteDay},
	} {
		under, err := limitHit("glob", keyedHash(key, l.what, l.id), l.max)
		switch {
		case err != nil:
			return unavailableReply()
		case !under:
			return msgBack(key, b, "limit")
		}
	}
	var dup struct {
		Entity string `json:"entity"`
		Name   string `json:"name"`
		Sub    *int64 `json:"sub"`
	}
	if err := dbJSON(dupSQL, &dup, sub.NameKey, sub.PostcodeKey, sub.PhoneKey, s.attr("postcode_attr")); err != nil {
		return unavailableReply()
	}
	dupOf := ""
	switch {
	case dup.Entity != "":
		dupOf = dup.Entity
	case dup.Sub != nil:
		dupOf = "submission:" + strconv.FormatInt(*dup.Sub, 10)
	}
	var row struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(insertSubmissionSQL, &row, c.ID, string(raw), sub.NameKey, sub.PostcodeKey, sub.PhoneKey, dupOf); err != nil {
		return unavailableReply()
	}
	if s.OwnerEmail != "" {
		if err := sendMail(ownerSubmitMail(s.OwnerEmail)); err != nil {
			logMailStep("submission owner notice", err)
		}
	}
	if handOff(handItem{Kind: "new", ID: row.ID}) {
		if err := dbExec(`UPDATE lst_submissions SET status = 'sent', sent_at = now() WHERE id = $1::bigint AND status = 'open'`, row.ID); err != nil {
			logID("listings submission mark sent failed", strconv.FormatInt(row.ID, 10))
		}
	}
	if dup.Entity != "" {
		return msgBackEntry(key, b, "duplicate", dup.Entity)
	}
	return msgBack(key, b, "submit_sent")
}

// submitRefsOK checks the chosen category and area ids with entities.get: each
// must be published and of a schema the directory does not list itself.
func submitRefsOK(s settings, attrs map[string]any) bool {
	cats, ok := attrs[s.attr("category_attr")].([]string)
	if !ok {
		return false // a colliding attribute setting overwrote the list
	}
	ids := slices.Clone(cats)
	if a, ok := attrs[s.attr("area_attr")].([]string); ok {
		ids = append(ids, a...)
	}
	return refIDsOK(s, ids)
}

// refIDsOK reports whether every id is a published entry of a schema the
// directory does not list itself (a category or an area, not a listing).
func refIDsOK(s settings, ids []string) bool {
	for _, id := range ids {
		var e entryRef
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
			return false
		}
		if e.ID == "" || e.Status != "published" || s.accepts(e.SchemaSlug) {
			return false
		}
	}
	return true
}
