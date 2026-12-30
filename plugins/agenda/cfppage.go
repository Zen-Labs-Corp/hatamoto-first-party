package main

import (
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	typeCFPStatus = "cfp_status"
	typeCFPForm   = "cfp_form"
	typeCFPAnswer = "cfp_answer"
)

// cfpMessages are the visitor texts for the outcome code of a post, carried in
// the page query key "cfp".
var cfpMessages = map[string]struct {
	Text  string
	Alert bool
}{
	"sent":      {"Thank you. We have your proposal and are sending you a receipt with a link to edit it.", false},
	"saved":     {"Your changes are saved.", false},
	"withdrawn": {"Your proposal is withdrawn.", false},
	"closed":    {"The call for proposals is closed.", true},
	"limit":     {"This email address has already sent the most proposals allowed.", true},
	"busy":      {"Too many changes for this email address in the last hour. Please try again later.", true},
	"full":      {"Many proposals arrived in the last hour. Please try again in an hour.", true},
	"invalid":   {"Some fields were not filled in as asked. Please check them and send again.", true},
	"confirmed": {"Thank you. You are on the agenda; we will send the day and room once it is set.", false},
	"declined":  {"Thank you for telling us. Your talk is withdrawn.", false},
	"answered":  {"This talk already has an answer.", true},
	"early":     {"This was sent too quickly after the page opened, so nothing was saved. Go back, wait a few seconds and send it again.", true},
	"expired":   {"This form or link has expired. Please open the page again.", true},
	"error":     {"Something went wrong on our side. Please try again in a few minutes.", true},
}

// cfpFieldErrors are the visitor texts for a field named in the query key "f".
var cfpFieldErrors = map[string]struct{ Label, Text string }{
	"title": {"Title", "Enter a title."}, "format": {"Format", "Choose one of the formats."},
	"level": {"Level", "Choose one of the levels."}, "track": {"Track", "Choose one of the tracks."},
	"abstract": {"Abstract", "Enter an abstract."}, "notes": {"Notes for the reviewers", "Shorten the notes."},
	"name": {"Name", "Enter your name."}, "email": {"Email", "Enter one email address, like name@example.org."},
	"bio": {"Short bio", "Shorten the bio."}, "links": {"Links", "Enter up to 5 web addresses, separated by spaces."},
	"consent": {"Consent", "Tick the box to agree."},
}

// fieldErrors reads the fields a failed post named in the query key "f". Only
// names of the fixed field list count, and only for fields the form shows;
// anything else is dropped, so no visitor text ever reaches the page. invalid
// maps a field to its error text, errs lists them in form order for the summary
// and aria gives each field its aria-invalid value and the id of its error text
// (the template may not branch inside a tag).
func fieldErrors(q map[string]string, c map[string]any) (invalid map[string]string, errs []map[string]string, aria map[string]map[string]string) {
	invalid, aria = map[string]string{}, map[string]map[string]string{}
	for _, key := range cfpFields {
		aria[key] = map[string]string{"invalid": "false", "err": ""}
	}
	if q["cfp"] != "invalid" {
		return invalid, nil, aria
	}
	named := map[string]bool{}
	for _, f := range strings.Split(q["f"], ",") {
		named[f] = true
	}
	shown := func(key string) bool {
		switch key {
		case "format", "level", "track":
			list, _ := c[key+"s"].([]option)
			return len(list) > 0
		case "email", "consent":
			return c["mode"] == "new"
		}
		return true
	}
	for _, key := range cfpFields {
		if e, ok := cfpFieldErrors[key]; ok && named[key] && shown(key) {
			invalid[key] = e.Text
			aria[key] = map[string]string{"invalid": "true", "err": "cfp-" + key + "-err"}
			errs = append(errs, map[string]string{"field": key, "href": "#cfp-" + key, "label": e.Label, "text": e.Text})
		}
	}
	return invalid, errs, aria
}

func wantsCFP(p sdk.PageContext) bool {
	if p.Path != pathCFP && p.Path != pathCFPEdit && p.Path != pathCFPConfirm {
		return false
	}
	for _, b := range p.Blocks {
		if b.Type == typeCFPStatus || b.Type == typeCFPForm || b.Type == typeCFPAnswer {
			return true
		}
	}
	return false
}

// answerView is the accepted talk an answer token opens.
type answerView struct {
	Title    string  `json:"title"`
	Format   string  `json:"format"`
	Track    string  `json:"track"`
	AnswerBy *string `json:"answer_by"`
}

// answerViewSQL reads the talk of a live answer token: unused, not expired,
// proposal accepted and not answered. It gives null otherwise. $1 token hash
// as hex, $2 now.
const answerViewSQL = `SELECT COALESCE((SELECT to_jsonb(r) FROM (SELECT p.title, p.format, p.track, p.answer_by
  FROM tokens t JOIN proposals p ON p.id = t.proposal_id JOIN decisions d ON d.proposal_id = p.id
  WHERE t.hash = decode($1, 'hex') AND t.purpose = 'answer' AND t.expires_at > $2::timestamptz AND t.used_at IS NULL
    AND p.status = 'accepted' AND d.answer IS NULL) r), 'null'::jsonb)`

// fillAnswer fills the cfp_answer blocks of /cfp-confirm: the talk and the two
// answer forms for a live token, else a "gone" block with the message of the
// outcome code (a link that no longer works says so). It fails open: settings
// or database errors leave the page as it was.
func fillAnswer(p sdk.PageContext) sdk.PageContext {
	s := loadSettings()
	if s.unread {
		return p
	}
	c := map[string]any{"state": "gone"}
	code := p.Query["cfp"]
	m, known := cfpMessages[code]
	if !known {
		m = cfpMessages["expired"]
	}
	if tok := p.Query["token"]; editTokenRe.MatchString(tok) {
		var v *answerView
		if err := dbJSON(answerViewSQL, &v, tokenHashHex(tok), stamp(clock())); err != nil {
			return p
		}
		if v != nil {
			key, err := hmacKey()
			if err != nil {
				return p
			}
			c["state"], c["title"], c["line"] = "open", v.Title, talkLine(s, v.Format, v.Track)
			c["token"], c["ft"], c["action"] = tok, formToken(key), "/p/agenda/cfp/answer"
			if v.AnswerBy != nil {
				if d, err := time.Parse(time.DateOnly, *v.AnswerBy); err == nil {
					c["answer_by"] = d.Format("2 January")
				}
			}
			if !known {
				m.Text = ""
			}
		}
	}
	if m.Text != "" {
		c["message"], c["alert"] = m.Text, m.Alert
	}
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Type == typeCFPAnswer {
			blocks[i].Content = c
		}
	}
	p.Blocks = blocks
	return p
}

// fillCFP fills the cfp_status and cfp_form blocks. It fails open: when the
// settings cannot be read the page stays as it was.
func fillCFP(p sdk.PageContext) sdk.PageContext {
	if p.Path == pathCFPConfirm {
		return fillAnswer(p)
	}
	s := loadSettings()
	if s.unread {
		return p
	}
	now := clock()
	phase := s.cfpPhase(now)
	msg := map[string]any{}
	if m, ok := cfpMessages[p.Query["cfp"]]; ok {
		msg["message"], msg["alert"] = m.Text, m.Alert
	}
	status := map[string]any{"state": phase, "line": s.statusLine(now)}
	for k, v := range msg {
		status[k] = v
	}
	hasStatus := false
	for _, b := range p.Blocks {
		if b.Type == typeCFPStatus {
			hasStatus = true
			break
		}
	}
	var form map[string]any
	for _, b := range p.Blocks {
		if b.Type == typeCFPForm {
			form = buildCFPForm(p, s, phase)
			break
		}
	}
	// An alert goes next to the fields when the form shows them; any other
	// message is said once, by the status block when the page has one.
	formShown := form != nil && (form["mode"] == "new" || form["mode"] == "edit")
	if formShown && msg["alert"] == true {
		delete(status, "message")
		delete(status, "alert")
	} else if hasStatus {
		msg = map[string]any{}
	}
	for k, v := range msg {
		if form != nil {
			form[k] = v
		}
	}
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		switch b.Type {
		case typeCFPStatus:
			blocks[i].Content = status
		case typeCFPForm:
			if form != nil {
				blocks[i].Content = form
			}
		}
	}
	p.Blocks = blocks
	return p
}

type option struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	Selected bool   `json:"selected"`
}

func options(list []string, chosen string) []option {
	out := make([]option, len(list))
	for i, v := range list {
		out[i] = option{v, v, chosen != "" && strings.EqualFold(v, chosen)}
	}
	return out
}

func formContent(s settings, ft string, v *editView) map[string]any {
	var formats, tracks []string
	for _, f := range s.Formats {
		formats = append(formats, f.Name)
	}
	for _, t := range s.Tracks {
		tracks = append(tracks, t.Name)
	}
	var format, level, track string
	if v != nil {
		format, level, track = v.Format, v.Level, v.Track
	}
	return map[string]any{
		"ft":      ft,
		"values":  map[string]string{},
		"oneLine": map[string]string{},
		"invalid": map[string]string{},
		"aria":    map[string]map[string]string{},
		"formats": options(formats, format),
		"levels":  options(s.Levels, level),
		"tracks":  options(tracks, track),
		"consent": s.Consent,
		"caps": map[string]int{"title": maxTitle, "abstract": maxAbstract, "notes": maxNotes,
			"name": maxName, "email": maxEmail, "bio": maxBio, "links": maxLinks * (maxLinkLen + 1)},
	}
}

// buildCFPForm is the content of a cfp_form block: the form to fill in, the
// closed state, or nil when the block must stay as it was.
func buildCFPForm(p sdk.PageContext, s settings, phase string) map[string]any {
	var c map[string]any
	switch {
	case phase != phaseOpen:
		c = map[string]any{"mode": phase}
		if p.Path == pathCFPEdit {
			c["mode"] = "gone"
		}
	default:
		key, err := hmacKey()
		if err != nil {
			return map[string]any{"mode": "unavailable"}
		}
		if p.Path == pathCFP {
			c = formContent(s, formToken(key), nil)
			c["mode"], c["action"] = "new", "/p/agenda/cfp"
			break
		}
		tok := p.Query["token"]
		if !editTokenRe.MatchString(tok) {
			return map[string]any{"mode": "gone"}
		}
		v, err := loadEditable(tokenHashHex(tok), clock())
		if err != nil {
			return nil // fail open: the block stays as it was
		}
		if v == nil {
			return map[string]any{"mode": "gone"}
		}
		c = formContent(s, formToken(key), v)
		c["mode"], c["action"], c["withdraw"], c["token"] = "edit", "/p/agenda/cfp/edit", "/p/agenda/cfp/withdraw", tok
		c["until"] = s.closeLabel()
		c["values"] = map[string]string{"title": v.Title, "abstract": v.Abstract, "notes": v.Notes, "email": v.Email,
			"name": v.Name, "bio": v.Bio, "links": strings.Join(v.Links, " ")}
		c["oneLine"] = map[string]string{"abstract": oneLine(v.Abstract), "notes": oneLine(v.Notes), "bio": oneLine(v.Bio)}
	}
	c["invalid"], c["errors"], c["aria"] = fieldErrors(p.Query, c)
	return c
}

// lineBreaks turns every line break into one space.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// oneLine is a long text as a one-line input shows it. An input drops line
// breaks from its value and so joins the words around them; the form shows
// a space there and carries the real text in data-value for the page script.
func oneLine(s string) string { return lineBreaks.Replace(s) }
