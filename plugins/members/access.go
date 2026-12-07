package main

import (
	"errors"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFilter(sdk.AccessCheck, accessCheck)
	guest.OnFilter(sdk.BuilderData, builderData)
}

// accessOptionsSource is the builder.data source the core reads for the
// "Who can read this" choices of the post editor. The core adds Public itself.
const accessOptionsSource = "access_options"

// builderData answers the access_options source with the levels this version
// can grant. It reads nothing. Tier items come with the paid part.
func builderData(r sdk.BuilderDataRequest) (sdk.BuilderDataRequest, error) {
	for _, q := range r.Requests {
		if q.Source != "ext.members."+accessOptionsSource {
			continue
		}
		r.Results = append(r.Results, sdk.BuilderDataResult{ID: q.ID, Items: []sdk.BuilderDataItem{
			{Title: "Members", Attrs: map[string]string{"level": sdk.AccessMembers}},
		}})
	}
	return r, nil
}

// accessCheck answers the core's content-access question for the members
// level. It fails closed and never returns an error: any doubt (no cookie, a
// forged or expired session, a member who is not active, a host error, a
// panic) is "not granted". It only reads: no session slide, no cookie, no row.
//
// An active session always answers Level members (what the visitor holds, for
// display); Granted is true only when the entry requires exactly members.
// A paid or tiers requirement is decided from the plan columns (access_paid.go):
// the database only, never a call to Stripe.
func accessCheck(c sdk.AccessCheckValue) (out sdk.AccessCheckValue, err error) {
	out = c
	out.Granted, out.Level = false, ""
	defer func() {
		if recover() != nil {
			out.Granted, out.Level, err = false, "", nil
		}
	}()
	s, e := sessionStatus(c.Cookies[sessionCookie])
	if e != nil {
		logWarn("access: session " + hostCode(e))
		return out, nil
	}
	if s == nil || s.Status != "active" {
		return out, nil
	}
	out.Level = sdk.AccessMembers
	switch c.Required.Level {
	case sdk.AccessMembers:
		out.Granted = true
	case sdk.AccessPaid, sdk.AccessTiers:
		plan, e := planOf(s.MemberID)
		cfg, e2 := loadSettings()
		if e != nil || e2 != nil {
			logWarn("access: plan " + hostCode(errors.Join(e, e2)))
			return out, nil
		}
		at, grace := now(), cfg.graceDays()
		out.Granted = paidGrant(plan, c.Required.Level, c.Required.Tiers, at, grace)
		if paid, _ := holdsPaid(plan, at, grace); paid {
			out.Level = sdk.AccessPaid
		}
	}
	return out, nil
}
