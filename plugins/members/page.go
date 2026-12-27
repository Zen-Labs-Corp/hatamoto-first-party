package main

import (
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

const (
	pathSignin    = "/signin"
	pathWelcome   = "/welcome"
	pathSubscribe = "/subscribe"
	pathEnrol     = "/enrol"
	pathDirectory = "/directory"

	signinType  = "members_signin"
	welcomeType = "members_welcome"
	pricingType = "members_pricing"

	// placeholderAnchor marks a builder block the plugin may fill when the
	// page carries no block of the section's own type.
	placeholderAnchor = "members"
	mainBlockID       = "members-main"
)

// pageFilter fills the sign-in, welcome, subscribe, account and enrol pages and, while
// courses are on, the course and lesson pages under /courses/ and the member
// directory at /directory. Every other
// path returns at once, before any
// host call: the hook runs on every public page view of the site. It never
// fails a render: a host error or a panic leaves the page as it was.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	if p.Path == pathEnrol {
		return enrolFilter(p)
	}
	if strings.HasPrefix(p.Path, coursePrefix) {
		return coursePageFilter(p)
	}
	if p.Path == pathDirectory {
		return directoryPage(p)
	}
	if p.Path != pathSignin && p.Path != pathWelcome && p.Path != pathSubscribe && p.Path != pathAccount {
		return p, nil
	}
	// Feed-only mode: leave the page alone, before any session or cookie work.
	if s, err := loadSettings(); err == nil && !s.signInEnabled() {
		return p, nil
	}
	out = p
	defer func() {
		if recover() != nil {
			out, err = p, nil
		}
	}()
	raw := p.Cookies[sessionCookie]
	sess, cookies, ok := currentSession(raw)
	if !ok {
		return p, nil
	}
	switch p.Path {
	case pathSignin:
		c := signinContent(p.Query, sess, p.Cookies[sentCookie])
		if isHouseholdJoin(c["from"]) {
			c["household"] = true
		}
		if s, err := loadSettings(); err == nil && !s.freeSignup() {
			// Free sign-up is off: the plain sign-in form, except for a household join.
			if from, _ := c["from"].(string); !householdJoinTier(from) {
				delete(c, "join")
			}
		}
		out = placeBlock(p, signinType, c)
	case pathWelcome:
		s, err := loadSettings()
		if err != nil {
			return p, nil
		}
		var ret returnOutcome
		if id := p.Query["session_id"]; id != "" {
			// Back from Checkout: the payer is signed in with a fresh cookie, which
			// replaces whatever cookie the page view slid or cleared.
			if ret = completeCheckoutReturn(id, now(), sess); ret.Session != nil {
				sess, cookies = ret.Session, nil
				if ret.Cookie != nil {
					cookies = []sdk.SetCookie{*ret.Cookie}
				}
			}
		}
		if p.Query["claim"] == "held" && sess != nil {
			ret.Note = heldNote
		}
		if p.Query["sent"] == "invoice" && sess != nil {
			ret.Note = invoiceNote(sess)
		}
		out = placeBlock(p, welcomeType, paidWelcome(welcomeContent(p.Query["from"], sess, s), ret))
	case pathSubscribe:
		s, err := loadSettings()
		if err != nil {
			return p, nil
		}
		c := pricingContent(sess, p.Query["from"], s)
		if c == nil {
			return p, nil
		}
		invoiceNotice(c, p.Query, p.Cookies[sentCookie])
		out = placeBlock(p, pricingType, c)
	case pathAccount:
		out = placeBlock(p, accountType, accountContent(sess, p.Query))
	}
	out.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), cookies...)
	return out, nil
}

// currentSession resolves the session cookie of a page view. A session that
// slid gets its cookie renewed, a cookie that matches nothing is cleared. ok is
// false when the lookup failed and the page should stay as it was.
func currentSession(raw string) (sess *session, cookies []sdk.SetCookie, ok bool) {
	if raw == "" {
		return nil, nil, true
	}
	sess, err := lookupSession(raw)
	if err != nil {
		logWarn("page: session " + hostCode(err))
		return nil, nil, false
	}
	switch {
	case sess == nil:
		cookies = append(cookies, clearCookie(sessionCookie))
	case sess.Slid:
		cookies = append(cookies, sdk.SetCookie{Name: sessionCookie, Value: raw, MaxAge: int(sessionTTL / time.Second), Path: "/"})
	}
	return sess, cookies, true
}

// placeBlock puts a section on the page: it fills the kit block of the
// section's own type, else a block anchored "members", else it appends one
// block. The id and title of a filled block are kept. p is not changed.
func placeBlock(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for _, match := range []func(sdk.Block) bool{
		func(b sdk.Block) bool { return b.Type == typ },
		func(b sdk.Block) bool { return b.Fields["anchor"] == placeholderAnchor },
	} {
		for i, b := range blocks {
			if match(b) {
				blocks[i] = sdk.Block{ID: b.ID, Type: typ, Title: b.Title, Content: content}
				p.Blocks = blocks
				return p
			}
		}
	}
	p.Blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: typ, Content: content})
	return p
}

// resendHref is the "send it again" link: base, plus the reader's from path
// when there is one. It is built here because a template may not put an if
// inside a tag.
func resendHref(base string, c map[string]any) string {
	from, _ := c["from"].(string)
	if from == "" {
		return base
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "from=" + url.QueryEscape(from)
}

// isHouseholdJoin reports whether from is the account page's household join
// path, /account?join=<slug>.
func isHouseholdJoin(from any) bool {
	s, _ := from.(string)
	return householdJoinSlug(s) != ""
}

func householdJoinSlug(from string) string {
	u, err := url.Parse(from)
	if err != nil || u.Path != pathAccount {
		return ""
	}
	return u.Query().Get("join")
}

// householdJoinTier reports whether from leads to the people form of an offered
// household tier. A payer may create an account there even with free sign-up
// off. It fails closed when the tiers cannot be read.
func householdJoinTier(from string) bool {
	slug := householdJoinSlug(from)
	if slug == "" {
		return false
	}
	tiers, err := offeredTiers()
	if err != nil {
		logWarn("signin: tiers " + hostCode(err))
		return false
	}
	for _, t := range tiers {
		if t.Slug == slug && t.household() {
			return true
		}
	}
	return false
}

// signinContent is the state of the sign-in section. A token in the query only
// switches the page to the Continue form: it is not looked up, consumed or
// logged here, and a value that is not token-shaped is never echoed. The sent
// states show the address the link went to, read back through the nonce cookie.
func signinContent(q map[string]string, sess *session, sentNonce string) map[string]any {
	c := map[string]any{"state": "form"}
	if from := pathOrEmpty(q["from"]); from != "" {
		c["from"] = from
	}
	if q["join"] == "1" {
		c["join"] = true
	}
	switch t := q["t"]; {
	case t != "" && validTokenShape(t):
		c["state"], c["token"] = "continue", t
	case t != "":
		c["state"] = "link"
	case sess != nil:
		c["state"], c["email"] = "signed_in", sess.Email
	case q["sent"] == "join":
		c["state"], c["resend_href"] = "joined", resendHref("/signin?join=1", c)
		if a := sentTo(sentNonce); a != "" {
			c["sent_to"] = a
		}
	case q["sent"] == "1":
		c["state"], c["resend_href"] = "sent", resendHref("/signin", c)
		if a := sentTo(sentNonce); a != "" {
			c["sent_to"] = a
		}
	case q["e"] == "link":
		c["state"] = "link"
	case q["e"] == "email":
		c["state"] = "email"
	}
	return c
}

const sqlListsForMember = `SELECT coalesce(jsonb_agg(jsonb_build_object('slug', g.slug, 'name', g.name, 'description', g.description, 'on', ms.member_id IS NOT NULL) ORDER BY g.name), '[]'::jsonb) ` +
	`FROM segments g LEFT JOIN member_segments ms ON ms.segment_id = g.id AND ms.member_id = $1::bigint WHERE g.kind = 'list'`

// mailingList is one email list and whether the member is on it.
type mailingList struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	On          bool   `json:"on"`
}

func listsFor(memberID int64) ([]mailingList, error) {
	var lists []mailingList
	err := dbJSON(sqlListsForMember, &lists, memberID)
	return lists, err
}

// welcomeContent is the welcome section: the owner's text, the member's email
// lists, and a link back to the page they came from.
func welcomeContent(from string, sess *session, s settings) map[string]any {
	if sess == nil || sess.Status != "active" {
		return map[string]any{"state": "signed_out"}
	}
	c := map[string]any{"state": "member", "csrf": sess.CSRF, "email": sess.Email, "text": oneLine(s.WelcomeText)}
	if lists, err := listsFor(sess.MemberID); err != nil {
		logWarn("page: lists " + hostCode(err))
	} else if len(lists) > 0 {
		out := make([]map[string]any, len(lists))
		for i, l := range lists {
			out[i] = map[string]any{"slug": l.Slug, "name": l.Name, "description": l.Description, "on": l.On}
		}
		c["lists"] = out
	}
	if s.DirectoryEnabled {
		if v := directoryViewer(sess, s); canList(v) {
			c["directory"] = listingContent(v, s)
		}
	}
	if href := pathOrEmpty(from); href != "" {
		c["back_href"], c["back_title"] = href, backTitle(href)
	}
	return c
}

// backTitle is the title of the page at path, or a plain phrase when the path
// is not an entry the host knows.
func backTitle(path string) string {
	var e struct {
		Name string `json:"name"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]string{"path": path}, &e); err != nil || oneLine(e.Name) == "" {
		return "where you were"
	}
	return oneLine(e.Name)
}

// enrolFilter fills the enrolment page. In feed-only mode it leaves the page
// alone before any session lookup.
func enrolFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	out = p
	defer func() {
		if recover() != nil {
			out, err = p, nil
		}
	}()
	cfg, err := loadSettings()
	if err != nil || !cfg.signInEnabled() {
		return p, nil
	}
	sess, cookies, ok := currentSession(p.Cookies[sessionCookie])
	if !ok {
		return p, nil
	}
	out = enrolPage(p, sess, cfg)
	out.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), cookies...)
	return out, nil
}
