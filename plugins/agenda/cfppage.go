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
	formMsg := msg
	if hasStatus {
		formMsg = map[string]any{} // the status block says it; the form would repeat it
	}
	var form map[string]any
	var formBuilt bool
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		switch b.Type {
		case typeCFPStatus:
			blocks[i].Content = status
		case typeCFPForm:
			if !formBuilt {
				form, formBuilt = buildCFPForm(p, s, phase, formMsg), true
			}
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
		"formats": options(formats, format),
		"levels":  options(s.Levels, level),
		"tracks":  options(tracks, track),
		"consent": s.Consent,
		"caps": map[string]int{"title": maxTitle, "abstract": maxAbstract, "notes": maxNotes,
			"name": maxName, "email": maxEmail, "bio": maxBio, "links": maxLinks * (maxLinkLen + 1)},
	}
}

func buildCFPForm(p sdk.PageContext, s settings, phase string, msg map[string]any) map[string]any {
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
	}
	for k, v := range msg {
		c[k] = v
	}
	return c
}
