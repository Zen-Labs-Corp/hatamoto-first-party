package main

import (
	"errors"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

// mainBlockID is the id of the block appended when the page has no
// placeholder.
const mainBlockID = "patient-intake-main"

// pageFilter fills /intake and /intake/done. Every other path returns at
// once, before any host call: the hook runs on every public page view of the
// site. It never fails a render: a host error or a panic leaves the page as
// it was. A page view writes nothing.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	var res sdk.PageContext
	switch p.Path {
	case pathIntake:
		res, err = pageIntake(p)
	case pathDone:
		res, err = pageDone(p)
	default:
		return p, nil
	}
	if err != nil {
		return p, nil
	}
	return res, nil
}

// placeBlock puts a section on the page: it replaces the placeholder block
// (CONTRACT section 4) and keeps its id and title, else it appends one block.
// p is not changed.
func placeBlock(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Fields["anchor"] == placeholderAnchor {
			blocks[i] = sdk.Block{ID: b.ID, Type: typ, Title: b.Title, Content: content}
			p.Blocks = blocks
			return p
		}
	}
	p.Blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: typ, Content: content})
	return p
}

// pageNotice shows a notice; back, when set, is the link it offers.
func pageNotice(p sdk.PageContext, kind string, back string) sdk.PageContext {
	return placeBlock(p, secNotice, noticeContent(kind, loadSettings(), back))
}

// withToken is a page path with the token query.
func withToken(path, tok string) string {
	return path + "?" + url.Values{qToken: {tok}}.Encode()
}

// pageIntake is /intake?t=<token>[&step=..] (a saved draft) or /intake?f=<slug>
// (the first step of a site start).
func pageIntake(p sdk.PageContext) (sdk.PageContext, error) {
	if tok := p.Query[qToken]; tok != "" {
		return pageDraft(p, tok)
	}
	if slug := p.Query[qForm]; slug != "" {
		return pageSiteStart(p, slug)
	}
	return pageNotice(p, "invalid", ""), nil
}

// pageDraft shows the step of a started response.
func pageDraft(p sdk.PageContext, tok string) (sdk.PageContext, error) {
	f, err := flowByToken(tok)
	if err != nil {
		return p, err
	}
	at := now()
	switch {
	case f == nil:
		return pageNotice(p, "invalid", ""), nil
	case f.Status != "started":
		return pageNotice(p, "sent", withToken(pathDone, tok)), nil
	case past(f.DraftUntil, at) || past(f.LinkExpires, at):
		return pageNotice(p, "expired", ""), nil
	}
	s, loc := loadSettings(), siteLocation()
	if p.Query[qStep] == "" && len(f.Saved) == 0 {
		if out, ok := pageUnchanged(p, f, tok, s, at, loc); ok {
			return out, nil
		}
	}
	saved := map[int]answers{}
	for n, sealed := range f.Saved {
		plain, ok := openValue(responseStepContext(f.Response, n), sealed)
		if !ok {
			return p, errors.New("answers did not open")
		}
		a, err := unmarshalAnswers([]byte(plain))
		if err != nil {
			return p, err
		}
		saved[n] = a
	}
	guardian := guardianOf(f.Def, saved, s, at, loc)
	visible := visibleSteps(f.Def, guardian)
	if len(visible) == 0 {
		return p, errors.New("form has no step")
	}
	step, state := wantedStep(p.Query[qStep], visible, f.Saved)
	st := f.Def.Steps[step-1]
	var errs map[string]string
	if state == "e" {
		errs = validateStep(st, saved[step], guardian)
		if step == visible[len(visible)-1] && !hasSignatureField(st) && len(errs) == 0 {
			errs["_sign"] = "Please type your full name."
		}
	}
	texts, err := loadConsentTexts(st)
	if err != nil {
		return p, err
	}
	return placeBlock(p, secStep, stepContent(f, step, state, saved[step], errs, guardian, s, texts, false, tok, "", loc)), nil
}

// pageUnchanged shows the "anything changed?" question to a returning person
// whose last full response is still valid. It reports false, and the page
// shows the normal step, when there is none or the lookup fails (fail open,
// nothing is logged and nothing written).
func pageUnchanged(p sdk.PageContext, f *flow, tok string, s settings, at time.Time, loc *time.Location) (sdk.PageContext, bool) {
	prior, err := priorValid(f, at)
	if err != nil || prior == nil {
		return p, false
	}
	pins := consentPins(f.Def)
	var all formStep
	for _, pin := range pins {
		key, _ := pin["key"].(string)
		version, _ := pin["version"].(int)
		all.Fields = append(all.Fields, field{Type: typeConsent, Text: key, TextVersion: version})
	}
	texts, err := loadConsentTexts(all)
	if err != nil {
		return p, false
	}
	return placeBlock(p, secUnchanged, unchangedContent(f, prior, texts, pins, tok, s, loc)), true
}

// past reports whether t is set and before at.
func past(t *time.Time, at time.Time) bool { return t != nil && at.After(*t) }

// hasSignatureField reports whether a step holds a signature field.
func hasSignatureField(st formStep) bool {
	for _, fd := range st.Fields {
		if fd.Type == typeSignature {
			return true
		}
	}
	return false
}

// guardianOf reports whether a guardian signs: the birth date among the saved
// answers gives an age under the guardian age, in the site time zone. An
// absent or unreadable date means the person signs.
func guardianOf(d definition, saved map[int]answers, s settings, at time.Time, loc *time.Location) bool {
	for i, st := range d.Steps {
		for _, fd := range st.Fields {
			if fd.Type != typeDate || fd.Key != birthKeyField {
				continue
			}
			if v := saved[i+1][fd.Key]; len(v) > 0 {
				age, ok := ageOn(v[0], at.In(loc))
				return ok && int64(age) < s.GuardianAge
			}
		}
	}
	return false
}

// wantedStep is the step the query asks for and its state suffix. A missing
// value gives the first visible step without a saved row, else the last
// visible one; a step that is not visible gives the nearest visible one.
func wantedStep(q string, visible []int, saved map[int]string) (step int, state string) {
	n, state, ok := stepParam(q)
	if !ok {
		for _, v := range visible {
			if _, has := saved[v]; !has {
				return v, ""
			}
		}
		return visible[len(visible)-1], ""
	}
	best := visible[0]
	for _, v := range visible {
		if abs(v-n) < abs(best-n) {
			best = v
		}
	}
	return best, state
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// $1 JSON list of {key, version}. One jsonb cell: the matching texts.
const sqlConsentTexts = `SELECT coalesce(jsonb_agg(jsonb_build_object('key', t.key, 'title', t.title, 'body', t.body)), '[]'::jsonb)
 FROM pti_consent_texts t JOIN jsonb_to_recordset($1::jsonb) AS w(key text, version int) ON t.key = w.key AND t.version = w.version`

// loadConsentTexts reads the pinned text version of each consent field of a
// step, by text key. Without a consent field it makes no host call.
func loadConsentTexts(st formStep) (map[string]consentText, error) {
	var want []map[string]any
	for _, fd := range st.Fields {
		if fd.Type == typeConsent && fd.TextVersion > 0 {
			want = append(want, map[string]any{"key": fd.Text, "version": fd.TextVersion})
		}
	}
	texts := map[string]consentText{}
	if len(want) == 0 {
		return texts, nil
	}
	var rows []struct {
		Key   string `json:"key"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := dbJSON(sqlConsentTexts, &rows, want); err != nil {
		return nil, err
	}
	for _, r := range rows {
		texts[r.Key] = consentText{Title: r.Title, Body: r.Body}
	}
	return texts, nil
}

// pageSiteStart shows the first step of a live site-start form. No response
// exists yet, so the person types a name and nothing is written.
func pageSiteStart(p sdk.PageContext, slug string) (sdk.PageContext, error) {
	if !slugRe.MatchString(slug) || len(slug) > maxSlugLen {
		return pageNotice(p, "closed", ""), nil
	}
	f, err := liveSiteForm(slug)
	if err != nil {
		return p, err
	}
	if f == nil {
		return pageNotice(p, "closed", ""), nil
	}
	if len(f.Def.Steps) == 0 {
		return p, errors.New("form has no step")
	}
	_, state, _ := stepParam(p.Query[qStep])
	if state == "busy" {
		return pageNotice(p, "busy", ""), nil
	}
	var errs map[string]string
	if state == "e" {
		errs = map[string]string{"_name": textNameMissing}
	}
	texts, err := loadConsentTexts(f.Def.Steps[0])
	if err != nil {
		return p, err
	}
	return placeBlock(p, secStep, stepContent(f, 1, state, answers{}, errs, false, loadSettings(), texts, true, "", slug, siteLocation())), nil
}

// pageDone is /intake/done?t=<token>: the thank-you page of a sent form.
func pageDone(p sdk.PageContext) (sdk.PageContext, error) {
	tok := p.Query[qToken]
	if tok == "" {
		return pageNotice(p, "invalid", ""), nil
	}
	f, err := flowByToken(tok)
	if err != nil {
		return p, err
	}
	switch {
	case f == nil:
		return pageNotice(p, "invalid", ""), nil
	case f.Status == "started":
		return pageNotice(p, "unfinished", withToken(pathIntake, tok)), nil
	}
	return placeBlock(p, secDone, doneContent(f, loadSettings(), f.PersonEmail != "", siteLocation())), nil
}
