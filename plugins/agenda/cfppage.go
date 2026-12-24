package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

const (
	typeCFPStatus = "cfp_status"
	typeCFPForm   = "cfp_form"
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
	"invalid":   {"Some fields were not filled in as asked. Please check them and send again.", true},
	"expired":   {"This form or link has expired. Please open the page again.", true},
	"error":     {"Something went wrong on our side. Please try again in a few minutes.", true},
}

func wantsCFP(p sdk.PageContext) bool {
	if p.Path != pathCFP && p.Path != pathCFPEdit {
		return false
	}
	for _, b := range p.Blocks {
		if b.Type == typeCFPStatus || b.Type == typeCFPForm {
			return true
		}
	}
	return false
}

// fillCFP fills the cfp_status and cfp_form blocks. It fails open: when the
// settings cannot be read the page stays as it was.
func fillCFP(p sdk.PageContext) sdk.PageContext {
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
	var form map[string]any
	var formBuilt bool
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		switch b.Type {
		case typeCFPStatus:
			blocks[i].Content = status
		case typeCFPForm:
			if !formBuilt {
				form, formBuilt = buildCFPForm(p, s, phase, msg), true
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
