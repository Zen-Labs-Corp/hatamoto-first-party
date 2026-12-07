package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.AccessCheck, accessCheck) }

// accessCheck answers the core's content-access question for the members
// level. It fails closed and never returns an error: any doubt (no cookie, a
// forged or expired session, a member who is not active, a host error, a
// panic) is "not granted". It only reads: no session slide, no cookie, no row.
//
// An active session always answers Level members (what the visitor holds, for
// display); Granted is true only when the entry requires exactly members.
// Paid and tier levels are not granted until the paid part exists.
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
	out.Granted = c.Required.Level == sdk.AccessMembers
	return out, nil
}
