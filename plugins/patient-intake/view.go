package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The content maps of the form pages. They are pure: no host call, and only
// the answers of the step on show go in. A done or reviewed response never
// reaches stepContent.

// consentText is the title and body of one consent text version.
type consentText struct{ Title, Body string }

// Fixed texts.
const (
	textSaved       = "Saved. You can stop and come back by the same link for 7 days."
	textTooLong     = "Your answers on this step are too long. Please shorten them."
	textErrorIntro  = "Please check these answers before you continue."
	textNameMissing = "Enter your full name"
	textSignSelf    = "Type your full name to sign"
	textSignParent  = "A parent or guardian types their full name to sign"
	textGuardian    = "This step is for a parent or guardian to fill in."
	textInvalid     = "This link has expired or is not valid."
)

// callLine is the contact line "Call {phone}.", "" without a phone.
func callLine(s settings) string {
	if s.ContactPhone == "" {
		return ""
	}
	return "Call " + s.ContactPhone + "."
}

// invalidText is the one text of a link that does not open a form, as the
// notice and the error page show it.
func invalidText(s settings) string {
	if c := callLine(s); c != "" {
		return textInvalid + " " + c
	}
	return textInvalid
}

// inputType is the type attribute of a typed-in field. A long text is one
// line input: the host refuses a text area.
func inputType(t string) string {
	switch t {
	case typePhone:
		return "tel"
	case typeEmail:
		return "email"
	case typeDate:
		return "date"
	}
	return "text"
}

// stepContent is the content of section pti_step for step number step (1-based
// index into the definition). a holds the saved answers of that step, errs the
// messages by field key (plus "_name" and "_sign"), state the suffix of the
// step query. token is empty before the response exists; slug then names the
// form. loc is the site time zone.
func stepContent(f *flow, step int, state string, a answers, errs map[string]string, guardian bool, s settings,
	texts map[string]consentText, askName bool, token, slug string, loc *time.Location) map[string]any {
	visible := visibleSteps(f.Def, guardian)
	pos := slices.Index(visible, step) + 1
	if pos == 0 {
		pos = 1
	}
	last := pos == len(visible)
	st := f.Def.Steps[step-1]

	steps := make([]map[string]any, 0, len(visible))
	for _, n := range visible {
		cur := "false"
		if n == step {
			cur = "step"
		}
		steps = append(steps, map[string]any{"title": f.Def.Steps[n-1].Title, "current": cur})
	}
	signLabel := textSignSelf
	if guardian {
		signLabel = textSignParent
	}
	hasSignature := false
	for _, fd := range st.Fields {
		hasSignature = hasSignature || fd.Type == typeSignature
	}

	var summary []map[string]any
	addErr := func(id, msg string) {
		summary = append(summary, map[string]any{"id": id, "msg": msg})
	}
	c := map[string]any{
		"title": f.Title, "pos": pos, "total": len(visible), "steps": steps,
		"step": strconv.Itoa(step), "action": routePrefix + routeStep, "next_label": "Next",
		"has_back": pos > 1, "demo": s.DemoBanner, "error_intro": textErrorIntro,
	}
	if token != "" {
		c["token"] = token
	} else {
		c["form"] = slug
	}
	if last {
		c["next_label"] = "Send my form"
		// Before the response exists only /step may be posted to; it creates
		// the draft and sends the form when this is the last visible step.
		if token != "" {
			c["action"] = routePrefix + routeSign
		}
	}
	if f.PersonName != "" {
		who := "For " + f.PersonName
		if f.AppointmentAt != nil {
			who += " · " + whenText(*f.AppointmentAt, loc)
		}
		c["for"] = who
	}
	switch state {
	case "s":
		c["notice"] = textSaved
	case "big":
		c["notice"] = textTooLong
	}
	if guardian && st.GuardianOnly {
		c["guardian"], c["guardian_note"] = true, textGuardian
	}
	if askName {
		c["ask_name"] = true
		if msg := errs["_name"]; msg != "" {
			c["name_error"] = msg
			addErr("pti-name", msg)
		}
	}

	fields := make([]map[string]any, 0, len(st.Fields))
	seenEmail := false
	for _, fd := range st.Fields {
		fa := a
		if fd.Type == typeEmail && !seenEmail {
			seenEmail = true
			if len(a[fd.Key]) == 0 && f.PersonEmail != "" {
				// Display only: the first email field starts with the address
				// the person is known by; saving goes through POST /step.
				fa = answers{fd.Key: {f.PersonEmail}}
			}
		}
		m := fieldContent(fd, fa, errs[fd.Key], signLabel, texts)
		if msg := errs[fd.Key]; msg != "" {
			addErr(m["id"].(string), msg)
		}
		fields = append(fields, m)
	}
	c["fields"] = fields
	if last && !hasSignature {
		c["ask_sign"], c["sign_label"] = true, signLabel
		if msg := errs["_sign"]; msg != "" {
			c["sign_error"] = msg
			addErr("pti-sign", msg)
		}
	}
	if len(summary) > 0 {
		c["errors"] = summary
	}
	return c
}

// fieldContent is one entry of the fields list. The map holds the flag of its
// kind (text, radio, yesno, multi or consent) the template switches on.
func fieldContent(fd field, a answers, errMsg, signLabel string, texts map[string]consentText) map[string]any {
	id := "pti-" + fd.Key
	helpID, errID := id+"-help", id+"-err"
	m := map[string]any{
		"id": id, "name": prefixAnswer + fd.Key, "label": fd.Label, "required": fd.Required,
		"invalid": "false", "errid": errID,
	}
	var desc []string
	if fd.Help != "" {
		m["help"], m["helpid"] = fd.Help, helpID
		desc = append(desc, helpID)
	}
	if errMsg != "" {
		m["invalid"], m["error"] = "true", errMsg
		desc = append(desc, errID)
	}
	if len(desc) > 0 {
		m["describedby"] = joinSpace(desc)
	}
	val := ""
	if v := a[fd.Key]; len(v) > 0 {
		val = v[0]
	}
	options := func(list []string) []map[string]any {
		out := make([]map[string]any, 0, len(list))
		for i, o := range list {
			out = append(out, map[string]any{"id": id + "-" + strconv.Itoa(i+1), "value": o, "label": o,
				"checked": slices.Contains(a[fd.Key], o)})
		}
		return out
	}
	switch fd.Type {
	case typeChoice:
		m["radio"], m["class"], m["options"] = true, "", options(fd.Options)
	case typeScale:
		m["radio"], m["class"], m["options"] = true, "pti-scale", options(fd.Buckets)
	case typeMulti:
		m["multi"], m["options"] = true, options(fd.Options)
	case typeYesNo:
		m["yesno"], m["yes_checked"], m["no_checked"] = true, val == "yes", val == "no"
		if fd.MoreOn == "yes" || fd.MoreOn == "no" {
			m["more"], m["more_label"] = true, "If "+fd.MoreOn+", tell us more"
			m["more_name"], m["more_value"] = prefixFollowUp+fd.Key, first(a[fd.Key+".more"])
		}
	case typeConsent:
		ct := texts[fd.Text]
		m["consent"], m["version"], m["body"], m["checked"] = true, fd.TextVersion, ct.Body, val == "yes"
	default:
		if fd.Type == typeSignature {
			m["label"] = signLabel
		}
		m["text"], m["itype"], m["max"], m["value"] = true, inputType(fd.Type), capOf(fd.Type), val
	}
	return m
}

// joinSpace joins ids for aria-describedby.
func joinSpace(ids []string) string {
	out := ""
	for i, s := range ids {
		if i > 0 {
			out += " "
		}
		out += s
	}
	return out
}

// doneContent is the content of section pti_done. The receipt line shows only
// when a receipt was queued (emailed).
func doneContent(f *flow, s settings, emailed bool, loc *time.Location) map[string]any {
	c := map[string]any{
		"title":     "Thank you, your form is sent",
		"who_reads": "The team will read it before your visit.",
		"encrypted": "Encrypted. Only the team can read your answers.",
	}
	if f.StaffName != "" && f.AppointmentAt != nil {
		c["who_reads"] = f.StaffName + " will read it before you arrive on " + whenText(*f.AppointmentAt, loc) + "."
	}
	if emailed {
		c["receipt"] = "We sent a confirmation to your email address."
	}
	if s.ContactPhone != "" {
		c["contact"] = "Something to add? Call " + s.ContactPhone + "."
	}
	return c
}

// noticeContent is the content of section pti_notice for one kind: invalid,
// expired, sent, unfinished, closed, busy or error (any other kind is error).
// back, when set, is the link the notice offers.
func noticeContent(kind string, s settings, back string) map[string]any {
	c := map[string]any{}
	switch kind {
	case "invalid":
		c["title"], c["text"] = "This link is not valid", textInvalid
	case "expired":
		c["title"], c["text"] = "This form has expired", "Please ask the team for a new link."
	case "sent":
		c["title"], c["text"], c["link_label"] = "Your form was already sent", "Thank you. There is nothing more to do.", "What happens next"
	case "unfinished":
		c["title"], c["text"], c["link_label"] = "Your form is not sent yet", "Please finish the form first.", "Back to your form"
	case "closed":
		c["title"], c["text"] = "This form is not open", "Please check back later."
	case "busy":
		c["title"], c["text"] = "Please try again in a little while", "Many people are filling in forms right now."
	default:
		c["title"], c["text"] = "Something went wrong", "Please try again in a moment."
	}
	if back != "" {
		c["link"] = back
		if c["link_label"] == nil {
			c["link_label"] = "Back"
		}
	}
	if line := callLine(s); line != "" && kind != "sent" && kind != "unfinished" {
		c["phone"] = line
	}
	return c
}

// unchangedContent is the content of section pti_unchanged (client view J5):
// the question asked of a returning person instead of the full form. It
// carries no answer. texts holds the consent texts of the pins.
func unchangedContent(f *flow, prior *priorFull, texts map[string]consentText, pins []map[string]any, tok string, s settings, loc *time.Location) map[string]any {
	c := map[string]any{
		"title":  f.Title,
		"text":   "Your answers from " + prior.SubmittedAt.In(loc).Format("2 Jan") + " are still up to date. Has anything changed since?",
		"action": routePrefix + routeUnchanged,
		"token":  tok,
		"choices": []map[string]any{
			{"value": goSame, "label": "No changes", "id": "pti-go-same"},
			{"value": goChanged, "label": "Something changed", "id": "pti-go-changed"},
		},
		"button": "Confirm",
		"note":   fmt.Sprintf("These questions are asked again after %d months.", prior.ValidMonths),
	}
	if first, _, _ := strings.Cut(strings.TrimSpace(f.PersonName), " "); first != "" {
		c["welcome"] = "Welcome back, " + first
	}
	consents := []string{}
	for _, p := range pins {
		key, _ := p["key"].(string)
		if t, ok := texts[key]; ok {
			consents = append(consents, fmt.Sprintf("%s v%v still applies", t.Title, p["version"]))
		}
	}
	if len(consents) > 0 {
		c["consents"] = consents
	}
	if line := callLine(s); line != "" {
		c["phone"] = line
	}
	return c
}
