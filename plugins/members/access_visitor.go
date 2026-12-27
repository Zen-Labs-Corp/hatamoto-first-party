package main

import (
	"errors"
	"strconv"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.AccessVisitor, accessVisitor) }

// accessVisitor answers access.visitor: what the signed-in visitor holds, for
// the plugins that read it. This plugin shares identity (shares_identity), so
// an active session also gives the subject "m<member id>" and the verified
// sign-in address; never a person on the membership, only the payer. Any
// failure (session, plan or settings), panic or doubt answers public, with no identity: it never lends access.
func accessVisitor(v sdk.AccessVisitorValue) (out sdk.AccessVisitorValue, err error) {
	out = sdk.AccessVisitorValue{Cookies: v.Cookies, Level: sdk.AccessPublic}
	defer func() {
		if recover() != nil {
			out, err = sdk.AccessVisitorValue{Cookies: v.Cookies, Level: sdk.AccessPublic}, nil
		}
	}()
	s, e := sessionStatus(v.Cookies[sessionCookie])
	if e != nil {
		logWarn("access: visitor " + hostCode(e))
		return out, nil
	}
	if s == nil || s.Status != "active" {
		return out, nil
	}
	plan, e := planOf(s.MemberID)
	cfg, e2 := loadSettings()
	if e != nil || e2 != nil {
		logWarn("access: visitor plan " + hostCode(errors.Join(e, e2)))
		return out, nil
	}
	out.Level = sdk.AccessMembers
	out.Subject = "m" + strconv.FormatInt(s.MemberID, 10)
	out.Email = s.Email
	if paid, tiers := holdsPaid(plan, now(), cfg.graceDays()); paid {
		out.Level, out.Tiers = sdk.AccessPaid, tiers
	}
	return out, nil
}
