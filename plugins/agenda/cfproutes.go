package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	pathCFP     = "/call-for-proposals"
	pathCFPEdit = "/cfp-edit"
)

// cfpPost is a form post that passed the guards every public CFP post shares.
// page and q are where the answers to it go: the edit page with its token when
// the post carries one (edit and withdraw), else the call page.
type cfpPost struct {
	s    settings
	v    url.Values
	page string
	q    url.Values
}

// guardPost runs the checks every public post shares, in this order: settings
// readable, form parsed, honeypot, signed and old and fresh enough form token
// that is not yet used up, call open (only with needOpen: an answer to an acceptance comes
// after the call closed, and goes back to the answer page). It answers with a
// non-nil response when the post stops here. Honeypot hits and forged tokens
// get the same "sent" answer as a real post (a plain redirect for an answer)
// and store nothing; a signed token younger than the minimum age gets "early"
// and a used up one "expired". The token is spent later
// by spend, once the post is valid. All of it fails closed.
func guardPost(r sdk.HTTPRequest, withToken, needOpen bool) (*cfpPost, *sdk.HTTPResponse) {
	stop := func(res sdk.HTTPResponse) (*cfpPost, *sdk.HTTPResponse) { return nil, &res }
	s := loadSettings()
	if s.unread {
		return stop(back(pathCFP, "error", nil))
	}
	v, st := parseForm(r, siteOrigin(s))
	if st != 0 {
		return stop(formError(st))
	}
	p := &cfpPost{s: s, v: v, page: pathCFP}
	if tok := v.Get("token"); withToken && editTokenRe.MatchString(tok) {
		p.page, p.q = pathCFPEdit, url.Values{"token": {tok}}
		if !needOpen {
			p.page = pathCFPConfirm
		}
	}
	silent := func() (*cfpPost, *sdk.HTTPResponse) {
		if !needOpen {
			return stop(see303(p.page, p.q))
		}
		return stop(back(p.page, "sent", p.q))
	}
	if v.Get("website") != "" {
		return silent()
	}
	key, err := hmacKey()
	if err != nil {
		return stop(back(p.page, "error", p.q))
	}
	signed, age := formTokenCheck(key, v.Get("ft"))
	switch {
	case !signed:
		return silent()
	case age < formTokenMinAge:
		// a person who sends fast (autofill, paste) is told to resend
		return stop(back(p.page, "early", p.q))
	case age > formTokenMaxAge:
		return stop(back(p.page, "expired", p.q))
	}
	used, err := formTokenUsed(v.Get("ft"))
	if err != nil {
		return stop(back(p.page, "error", p.q))
	}
	if used {
		return stop(back(p.page, "expired", p.q))
	}
	if needOpen && s.cfpPhase(clock()) != phaseOpen {
		return stop(back(p.page, "closed", p.q))
	}
	return p, nil
}

// spend uses up the form token just before the post writes. It answers with a
// non-nil response when another post with the same token got there first.
func (p *cfpPost) spend() *sdk.HTTPResponse {
	first, err := consumeFormToken(p.v.Get("ft"))
	if err != nil {
		res := back(p.page, "error", p.q)
		return &res
	}
	if !first {
		res := back(p.page, "expired", p.q)
		return &res
	}
	return nil
}

// refund gives the token back when the write stored nothing.
func (p *cfpPost) refund() { releaseFormToken(p.v.Get("ft")) }

// serveCFPNew stores a new proposal.
func serveCFPNew(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := guardPost(r, false, true)
	if res != nil {
		return *res
	}
	in, bad := cleanProposal(p.v, p.s, false)
	if len(bad) > 0 {
		return back(pathCFP, "invalid", url.Values{"f": {strings.Join(bad, ",")}})
	}
	now := clock()
	n, err := recentMails(in.Email, now)
	if err != nil {
		return back(pathCFP, "error", nil)
	}
	if n >= cfpMailsPerHour {
		return back(pathCFP, "busy", nil)
	}
	total, err := recentProposals(now)
	if err != nil {
		return back(pathCFP, "error", nil)
	}
	if total >= cfpNewPerHour {
		return back(pathCFP, "full", nil)
	}
	if res := p.spend(); res != nil {
		return *res
	}
	switch _, err := insertProposal(in, p.s.PerEmail, now); err {
	case nil:
		return back(pathCFP, "sent", nil)
	case errLimit:
		p.refund()
		return back(pathCFP, "limit", nil)
	case errFull:
		p.refund()
		return back(pathCFP, "full", nil)
	case errBusy:
		p.refund()
		return back(pathCFP, "busy", nil)
	}
	// A generic error may follow a committed insert (a lost reply), so the
	// token stays spent: a resend answers "expired" instead of storing twice.
	return back(pathCFP, "error", nil)
}

// serveCFPEdit saves an edit made with an edit link.
func serveCFPEdit(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := guardPost(r, true, true)
	if res != nil {
		return *res
	}
	tok := p.v.Get("token")
	if !editTokenRe.MatchString(tok) {
		return back(pathCFP, "expired", nil)
	}
	hash, now := tokenHashHex(tok), clock()
	cur, err := loadEditable(hash, now)
	if err != nil {
		return back(p.page, "error", p.q)
	}
	if cur == nil {
		return back(pathCFP, "expired", nil)
	}
	in, bad := cleanProposal(p.v, p.s, true)
	if len(bad) > 0 {
		q := url.Values{}
		for k, v := range p.q {
			q[k] = v
		}
		q.Set("f", strings.Join(bad, ","))
		return back(p.page, "invalid", q)
	}
	n, err := recentMails(cur.Email, now)
	if err != nil {
		return back(p.page, "error", p.q)
	}
	if n >= cfpMailsPerHour {
		return back(p.page, "busy", p.q)
	}
	if res := p.spend(); res != nil {
		return *res
	}
	saved, err := updateProposal(hash, in, now)
	if err != nil {
		p.refund()
		return back(p.page, "error", p.q)
	}
	if !saved {
		return back(pathCFP, "expired", nil)
	}
	return back(p.page, "saved", p.q)
}

// serveCFPWithdraw withdraws a proposal with its edit link.
func serveCFPWithdraw(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := guardPost(r, true, true)
	if res != nil {
		return *res
	}
	tok := p.v.Get("token")
	if !editTokenRe.MatchString(tok) {
		return back(pathCFP, "expired", nil)
	}
	if res := p.spend(); res != nil {
		return *res
	}
	done, err := withdrawProposal(tokenHashHex(tok), clock())
	if err != nil {
		p.refund()
		return back(p.page, "error", p.q)
	}
	if !done {
		return back(pathCFP, "expired", nil)
	}
	return back(pathCFP, "withdrawn", nil)
}
