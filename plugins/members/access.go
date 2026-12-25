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

// builderData answers the access_options source: Members, Paid subscribers,
// then one item per tier, then the course items while courses are on. The
// courses source lists the published courses. A database error answers that request with Error set
// (the editor then offers Public only); it never fails the whole call.
func builderData(r sdk.BuilderDataRequest) (sdk.BuilderDataRequest, error) {
	for _, q := range r.Requests {
		if q.Source == "ext.members."+coursesSource {
			r.Results = append(r.Results, coursesResult(q))
			continue
		}
		if q.Source != "ext.members."+accessOptionsSource {
			continue
		}
		items, err := accessOptions(q.Limit)
		res := sdk.BuilderDataResult{ID: q.ID, Items: items}
		if err != nil {
			logWarn("access: options " + hostCode(err))
			res = sdk.BuilderDataResult{ID: q.ID, Error: "unavailable"}
		}
		r.Results = append(r.Results, res)
	}
	return r, nil
}

// accessOptions lists the choices: the two levels, then the active tiers by
// sort order, then the archived ones titled "<name> (archived)" so a post that
// is already gated by one keeps a label. The answer is cut at limit, never
// above sdk.MaxBuilderDataItems (the host fails a longer one whole), so the
// course items, then the archived tiers are the first to go. It reads the database only.
func accessOptions(limit int) ([]sdk.BuilderDataItem, error) {
	if limit <= 0 || limit > sdk.MaxBuilderDataItems {
		limit = sdk.MaxBuilderDataItems
	}
	items := []sdk.BuilderDataItem{
		{Title: "Members", Attrs: map[string]string{"level": sdk.AccessMembers}},
		{Title: "Paid subscribers", Attrs: map[string]string{"level": sdk.AccessPaid}},
	}
	tiers, err := listTiers(true)
	if err != nil {
		return nil, err
	}
	for _, archived := range []bool{false, true} {
		for _, t := range tiers {
			if t.Archived != archived || !tierSlugRe.MatchString(t.Slug) || t.Name == "" {
				continue
			}
			title := t.Name
			if archived {
				title += " (archived)"
			}
			items = append(items, sdk.BuilderDataItem{Title: title, Attrs: map[string]string{"level": sdk.AccessTiers, "tier": t.Slug}})
		}
	}
	items = append(items, courseOptionItems()...)
	return items[:min(len(items), limit)], nil
}

// accessCheck answers the core's content-access question for the members
// level. It fails closed and never returns an error: any doubt (no cookie, a
// forged or expired session, a member who is not active, a host error, a
// panic) is "not granted". It only reads: no session slide, no cookie, no row.
//
// An active session always answers Level members (what the visitor holds, for
// display); Granted is true only when the entry requires exactly members.
// With free_signup off the members level needs paid access too. A paid or tiers requirement is decided from the plan columns (access_paid.go):
// the database only, never a call to Stripe. While courses are on, a lesson
// that requires the tier "enrolled" is also granted to a member with an active
// enrolment in its course, and any entry that requires a tier "course-<key>"
// to one enrolled in that course (course_access.go); the other slugs decide as before.
// A media item (SDK 0.32) is decided by the same rules; a value naming neither or both is denied.
func accessCheck(c sdk.AccessCheckValue) (out sdk.AccessCheckValue, err error) {
	out = c
	out.Granted, out.Level = false, ""
	defer func() {
		if recover() != nil {
			out.Granted, out.Level, err = false, "", nil
		}
	}()
	if !wellFormedTarget(c) {
		logWarn("access: target refused")
		return out, nil
	}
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
		// With free sign-up off the members level is for paying members (and
		// comps): a free session alone does not open it.
		cfg, e := loadSettings()
		if e != nil {
			logWarn("access: settings " + hostCode(e))
			return out, nil
		}
		if cfg.freeSignup() {
			out.Granted = true
			break
		}
		plan, e := planOf(s.MemberID)
		if e != nil {
			logWarn("access: plan " + hostCode(e))
			return out, nil
		}
		out.Granted, _ = holdsPaid(plan, now(), cfg.graceDays())
	case sdk.AccessPaid, sdk.AccessTiers:
		plan, e := planOf(s.MemberID)
		cfg, e2 := loadSettings()
		if e != nil || e2 != nil {
			logWarn("access: plan " + hostCode(errors.Join(e, e2)))
			return out, nil
		}
		at, grace := now(), cfg.graceDays()
		granted, e := courseAccess(c, cfg, s.MemberID, at)
		if e != nil {
			logWarn("access: course " + hostCode(e))
			return out, nil
		}
		out.Granted = granted || paidGrant(plan, c.Required.Level, c.Required.Tiers, at, grace)
		if paid, _ := holdsPaid(plan, at, grace); paid {
			out.Level = sdk.AccessPaid
		}
	}
	return out, nil
}
