package main

import (
	"net/url"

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
// readable, form parsed, honeypot, signed and fresh single-use form token,
// call open. It answers with a non-nil response when the post stops here.
// Posts that look forged or doubled get the same "sent" answer as a real one
// and store nothing. All of it fails closed.
func guardPost(r sdk.HTTPRequest, withToken bool) (*cfpPost, *sdk.HTTPResponse) {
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
	}
	if v.Get("website") != "" {
		return stop(back(p.page, "sent", p.q))
	}
	key, err := hmacKey()
	if err != nil {
		return stop(back(p.page, "error", p.q))
	}
	signed, age := formTokenCheck(key, v.Get("ft"))
	switch {
	case !signed || age < formTokenMinAge:
		return stop(back(p.page, "sent", p.q))
	case age > formTokenMaxAge:
		return stop(back(p.page, "expired", p.q))
	}
	first, err := consumeFormToken(v.Get("ft"))
	if err != nil {
		return stop(back(p.page, "error", p.q))
	}
	if !first {
		return stop(back(p.page, "sent", p.q))
	}
	if s.cfpPhase(clock()) != phaseOpen {
		return stop(back(p.page, "closed", p.q))
	}
	return p, nil
}

// serveCFPNew stores a new proposal.
func serveCFPNew(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := guardPost(r, false)
	if res != nil {
		return *res
	}
	in, ok := cleanProposal(p.v, p.s, false)
	if !ok {
		return back(pathCFP, "invalid", nil)
	}
	now := clock()
	n, err := recentMails(in.Email, now)
	if err != nil {
		return back(pathCFP, "error", nil)
	}
	if n >= cfpMailsPerHour {
		return back(pathCFP, "busy", nil)
	}
	switch _, err := insertProposal(in, p.s.PerEmail, now); err {
	case nil:
		return back(pathCFP, "sent", nil)
	case errLimit:
		return back(pathCFP, "limit", nil)
	case errBusy:
		return back(pathCFP, "busy", nil)
	}
	return back(pathCFP, "error", nil)
}

// serveCFPEdit saves an edit made with an edit link.
func serveCFPEdit(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := guardPost(r, true)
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
	in, ok := cleanProposal(p.v, p.s, true)
	if !ok {
		return back(p.page, "invalid", p.q)
	}
	n, err := recentMails(cur.Email, now)
	if err != nil {
		return back(p.page, "error", p.q)
	}
	if n >= cfpMailsPerHour {
		return back(p.page, "busy", p.q)
	}
	saved, err := updateProposal(hash, in, now)
	if err != nil {
		return back(p.page, "error", p.q)
	}
	if !saved {
		return back(pathCFP, "expired", nil)
	}
	return back(p.page, "saved", p.q)
}

// serveCFPWithdraw withdraws a proposal with its edit link.
func serveCFPWithdraw(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := guardPost(r, true)
	if res != nil {
		return *res
	}
	tok := p.v.Get("token")
	if !editTokenRe.MatchString(tok) {
		return back(pathCFP, "expired", nil)
	}
	done, err := withdrawProposal(tokenHashHex(tok), clock())
	if err != nil {
		return back(p.page, "error", p.q)
	}
	if !done {
		return back(pathCFP, "expired", nil)
	}
	return back(pathCFP, "withdrawn", nil)
}
