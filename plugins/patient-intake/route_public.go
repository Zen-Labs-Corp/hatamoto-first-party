package main

import (
	"fmt"
	"html"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The public routes of the form: GET /start and POST /step (POST /sign is in
// sign.go). Every answer is a 303 to a form page or the one friendly page.
// What a person typed is never echoed, logged or put in a URL; the state of a
// step travels as a suffix of the step query (D14).

const (
	maxPublicBody  = 1 << 20 // the host's own cap (D15)
	maxSiteStarts  = 300     // new site responses per rolling hour (D18)
	maxPostedValue = 200     // runes of the control values t, f, step and go
)

// headerValue looks a request header up whatever the case of its name.
func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// parsePublicForm reads a form post. The status is 0 when the body is usable,
// else the answer: 415 for another content type, 400 for a base64 body or one
// that does not parse, 413 above 1 MiB. There is no Origin check (D15): the
// protection is the 256-bit token.
func parsePublicForm(r sdk.HTTPRequest) (url.Values, int) {
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	if err != nil || mt != "application/x-www-form-urlencoded" {
		return nil, http.StatusUnsupportedMediaType
	}
	if r.BodyB64 != "" {
		return nil, http.StatusBadRequest
	}
	if len(r.Body) > maxPublicBody {
		return nil, http.StatusRequestEntityTooLarge
	}
	v, err := url.ParseQuery(r.Body)
	if err != nil {
		return nil, http.StatusBadRequest
	}
	return v, 0
}

// formValue is the first value of k, trimmed and capped.
func formValue(v url.Values, k string) string {
	s := strings.TrimSpace(v.Get(k))
	if utf8.RuneCountInString(s) > maxPostedValue {
		return string([]rune(s)[:maxPostedValue])
	}
	return s
}

// friendlyPage is the one page a refused request shows: the same text for
// every reason, never a detail.
func friendlyPage(code int, s settings) sdk.HTTPResponse {
	body := `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>` +
		`This link is not valid</title></head><body><main><h1>This link is not valid</h1><p>` + html.EscapeString(invalidText(s)) + `</p></main></body></html>`
	return sdk.HTTPResponse{Status: code, Headers: map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"}, Body: body}
}

// see303 answers with a redirect to /intake or /intake/done and the query.
func see303(path string, q url.Values) sdk.HTTPResponse {
	if path != pathIntake && path != pathDone {
		return plain(http.StatusInternalServerError, "bad redirect")
	}
	loc := path
	if len(q) > 0 {
		loc += "?" + q.Encode()
	}
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{
		"Location": loc, "Cache-Control": "no-store"}}
}

// intakeQuery is the query of a form page. The token goes in only when it has
// the token's shape; before a response exists the form slug stands for it.
func intakeQuery(tok, slug string, step int, state string) url.Values {
	q := url.Values{}
	switch {
	case tokenRe.MatchString(tok):
		q.Set(qToken, tok)
	case slugRe.MatchString(slug) && len(slug) <= maxSlugLen:
		q.Set(qForm, slug)
	}
	if step > 0 {
		q.Set(qStep, stepValue(step, state))
	}
	return q
}

// serveStart is GET /start?f=<slug>: it opens a site start. It writes
// nothing; the response is created by the first step posted. A query with v
// or d is a booking link (serveLinkStart).
func serveStart(r sdk.HTTPRequest) sdk.HTTPResponse {
	_, hasD := r.Query["d"]
	_, hasV := r.Query["v"]
	if hasD || hasV {
		return serveLinkStart(r)
	}
	slug := ""
	if v := r.Query[qForm]; len(v) > 0 {
		slug = strings.TrimSpace(v[0])
	}
	if slug == "" || len(slug) > maxSlugLen || !slugRe.MatchString(slug) {
		return friendlyPage(http.StatusNotFound, loadSettings())
	}
	f, err := liveSiteForm(slug)
	if err != nil || f == nil {
		return see303(pathIntake, intakeQuery("", slug, 0, ""))
	}
	return see303(pathIntake, intakeQuery("", slug, 1, ""))
}

// publicPost is a form post that passed the checks /step and /sign share.
type publicPost struct {
	Form url.Values
	Flow *flow  // the response; Response is 0 on the first step of a site start
	Tok  string // "" until a site start creates its response
	Slug string
	Step int // 1-based index into the definition
}

// readPublicPost reads and checks a post. A non-nil response is the answer;
// nothing was written. needToken is true for /sign, which only ever follows a
// first step.
func readPublicPost(r sdk.HTTPRequest, needToken bool) (*publicPost, *sdk.HTTPResponse) {
	reply := func(res sdk.HTTPResponse) (*publicPost, *sdk.HTTPResponse) { return nil, &res }
	form, status := parsePublicForm(r)
	if status != 0 {
		return reply(friendlyPage(status, loadSettings()))
	}
	p := &publicPost{Form: form, Tok: formValue(form, qToken), Slug: formValue(form, qForm)}
	n, _, ok := stepParam(formValue(form, qStep))
	if !ok {
		n = 0
	}
	if p.Tok == "" && (needToken || p.Slug == "") {
		return reply(friendlyPage(http.StatusNotFound, loadSettings()))
	}
	if p.Tok == "" {
		f, err := liveSiteForm(p.Slug)
		if err != nil {
			return reply(see303(pathIntake, intakeQuery("", p.Slug, 1, "")))
		}
		if f == nil {
			return reply(see303(pathIntake, intakeQuery("", p.Slug, 0, "")))
		}
		p.Flow, p.Step = f, 1
		if n != 1 || len(f.Def.Steps) == 0 {
			return reply(see303(pathIntake, intakeQuery("", p.Slug, 1, "")))
		}
		return p, nil
	}
	f, err := flowByToken(p.Tok)
	if err != nil {
		return reply(see303(pathIntake, intakeQuery(p.Tok, "", n, "")))
	}
	at := now()
	switch {
	case f == nil:
		return reply(friendlyPage(http.StatusNotFound, loadSettings()))
	case f.Status != "started":
		return reply(see303(pathDone, intakeQuery(p.Tok, "", 0, "")))
	case past(f.DraftUntil, at) || past(f.LinkExpires, at):
		return reply(see303(pathIntake, intakeQuery(p.Tok, "", 0, "")))
	case n < 1 || n > len(f.Def.Steps):
		return reply(see303(pathIntake, intakeQuery(p.Tok, "", 0, "")))
	}
	p.Flow, p.Step = f, n
	return p, nil
}

// back is the answer that shows the posted step again in the given state.
func (p *publicPost) back(state string) sdk.HTTPResponse {
	return see303(pathIntake, intakeQuery(p.Tok, p.Slug, p.Step, state))
}

// serveStep is POST /step: save one step and go to the next, the previous or
// the same step.
func serveStep(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readPublicPost(r, false)
	if res != nil {
		return *res
	}
	a, res := p.saveAnswers()
	if res != nil {
		return *res
	}
	s := loadSettings()
	guardian := p.guardian(a, s)
	visible := visibleSteps(p.Flow.Def, guardian)
	switch formValue(p.Form, pGo) {
	case goSave:
		return p.back("s")
	case goBack:
		if prev := neighbour(visible, p.Step, -1); prev > 0 {
			return see303(pathIntake, intakeQuery(p.Tok, "", prev, ""))
		}
		return p.back("")
	}
	if len(validateStep(p.Flow.Def.Steps[p.Step-1], a, guardian)) > 0 {
		return p.back("e")
	}
	if next := neighbour(visible, p.Step, 1); next > 0 {
		return see303(pathIntake, intakeQuery(p.Tok, "", next, ""))
	}
	if len(visible) > 0 && visible[len(visible)-1] == p.Step {
		return p.submit(a, s, guardian, visible)
	}
	return p.back("")
}

// neighbour is the visible step before (dir -1) or after (dir 1) step, 0 when
// there is none. step itself is always visible.
func neighbour(visible []int, step, dir int) int {
	i := slices.Index(visible, step)
	if j := i + dir; i >= 0 && j >= 0 && j < len(visible) {
		return visible[j]
	}
	return 0
}

// saveAnswers reads the posted answers of the step and stores them sealed. On
// the first step of a site start it first checks the name and the hourly cap
// and creates the response. A non-nil response is the answer; the answers
// that were saved are returned otherwise.
func (p *publicPost) saveAnswers() (answers, *sdk.HTTPResponse) {
	reply := func(res sdk.HTTPResponse) (answers, *sdk.HTTPResponse) { return nil, &res }
	name := ""
	if p.Flow.Response == 0 {
		name = strings.TrimSpace(p.Form.Get(pName))
		if name == "" || !plainText(name, 200) {
			return reply(p.back("e"))
		}
	}
	a, tooLong := readStepAnswers(p.Flow.Def.Steps[p.Step-1], p.Form)
	raw, err := marshalAnswers(a)
	if tooLong || err != nil || len(raw) > sdk.MaxSealPlaintextBytes {
		return reply(p.back("big"))
	}
	if p.Flow.Response == 0 {
		if res := p.createResponse(name); res != nil {
			return reply(*res)
		}
	}
	sealed := ""
	if len(a) > 0 {
		if sealed, err = sealValue(responseStepContext(p.Flow.Response, p.Step), string(raw)); err != nil {
			if err == errTooLarge {
				return reply(p.back("big"))
			}
			logLine(fmt.Sprintf("step seal failed response=%d step=%d", p.Flow.Response, p.Step))
			return reply(p.back(""))
		}
	}
	ok, err := saveStep(p.Flow.Response, p.Step, sealed, now())
	if err != nil {
		logLine(fmt.Sprintf("step save failed response=%d step=%d code=%s", p.Flow.Response, p.Step, hostCode(err)))
		return reply(p.back(""))
	}
	if !ok {
		return reply(see303(pathIntake, intakeQuery(p.Tok, "", 0, "")))
	}
	p.savePersonKeys(a)
	logLine(fmt.Sprintf("step saved response=%d step=%d", p.Flow.Response, p.Step))
	return a, nil
}

// createResponse starts the response of a site start: the hourly cap is
// checked first (D18), then the person, the response and the link are created
// and the new token is kept in p. A non-nil result is the answer.
func (p *publicPost) createResponse(name string) *sdk.HTTPResponse {
	res := func(r sdk.HTTPResponse) *sdk.HTTPResponse { return &r }
	n, err := siteStartsLastHour(now())
	if err != nil {
		return res(p.back(""))
	}
	if n >= maxSiteStarts {
		return res(p.back("busy"))
	}
	tok, err := newToken()
	if err != nil {
		return res(p.back(""))
	}
	resp, person, err := createSiteDraft(p.Flow.Form, p.Flow.FormVersion, name, tokenHash(tok), now())
	if err != nil {
		logLine("site start failed code=" + hostCode(err))
		return res(p.back(""))
	}
	p.Tok, p.Flow.Response, p.Flow.Person = tok, resp, person
	return nil
}

// savePersonKeys copies the email and the birth date key of the step to the
// person (D11, D12). A failure is logged and does not stop the save.
func (p *publicPost) savePersonKeys(a answers) {
	email, birth := personFromAnswers(p.Flow.Def.Steps[p.Step-1], a)
	if email == "" && birth == "" {
		return
	}
	ek, err := emailKey(email)
	if err == nil {
		var bk string
		if bk, err = birthKey(birth); err == nil {
			err = setPersonKeys(p.Flow.Person, email, ek, bk)
		}
	}
	if err != nil {
		logLine(fmt.Sprintf("person keys failed response=%d code=%s", p.Flow.Response, hostCode(err)))
	}
}

// guardian reports whether a guardian signs. The birth date is read from the
// posted step when it is there, else from the saved step that holds it.
func (p *publicPost) guardian(a answers, s settings) bool {
	bi := birthStep(p.Flow.Def)
	if bi == 0 {
		return false
	}
	saved := map[int]answers{}
	if bi == p.Step {
		saved[bi] = a
	} else if sealed, ok := p.Flow.Saved[bi]; ok {
		plain, opened := openValue(responseStepContext(p.Flow.Response, bi), sealed)
		if !opened {
			return false
		}
		if got, err := unmarshalAnswers([]byte(plain)); err == nil {
			saved[bi] = got
		}
	}
	return guardianOf(p.Flow.Def, saved, s, now(), siteLocation())
}

// birthStep is the 1-based step that holds the birth date field, 0 if none.
func birthStep(d definition) int {
	for i, st := range d.Steps {
		for _, fd := range st.Fields {
			if fd.Type == typeDate && fd.Key == birthKeyField {
				return i + 1
			}
		}
	}
	return 0
}
