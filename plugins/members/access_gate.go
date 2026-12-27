package main

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFilter(sdk.AccessGate, accessGate)
}

const (
	gateCheckoutAction = "/p/members/checkout"
	gateSignupAction   = "/p/members/signup"
	freePlanID         = "free"
)

// accessGate answers the core's gate question for a visitor who is not
// granted an entry: the plans on offer, who the viewer is and where the
// checkout and signup forms post. It reads the database only (no write, no
// outbound call) and touches no entry data.
//
// It fails open: any doubt (a host error, a panic, nothing to offer) returns
// the input unchanged, which the core treats as "no gate data" and shows the
// plain gate. The core drops a broken answer whole, so owner-typed tier text is
// cleaned per item and a tier that cannot be shown is skipped.
//
// A lesson locked to its course gets one course plan instead (course_gate.go).
func accessGate(v sdk.AccessGateValue) (out sdk.AccessGateValue, err error) {
	defer func() {
		if recover() != nil {
			out, err = v, nil
		}
	}()
	cfg, e := loadSettings()
	if e != nil {
		logWarn("gate: settings " + hostCode(e))
		return v, nil
	}
	if !cfg.signInEnabled() {
		return v, nil // the checkout and signup routes answer 404: offer nothing
	}
	if cv, ok := courseGate(v, cfg); ok {
		return cv, nil
	}
	if !cfg.stripeReady() {
		return v, nil // /subscribe shows no checkout either: nothing to buy
	}
	tiers, e := offeredTiers()
	if e != nil {
		logWarn("gate: tiers " + hostCode(e))
		return v, nil
	}
	plans := gatePlans(tiers, v.Required, cfg.freeSignup())
	if !slices.ContainsFunc(plans, func(p sdk.GatePlan) bool { return !p.Free }) {
		return v, nil // nothing to buy: the plain gate says it better than Free alone
	}
	signedIn, viewer, e := gateViewer(v.Cookies[sessionCookie], plans, cfg)
	if e != nil {
		logWarn("gate: viewer " + hostCode(e))
		return v, nil
	}
	return sdk.AccessGateValue{
		Plans:          plans,
		ViewerPlan:     viewer,
		SignedIn:       signedIn,
		CheckoutAction: gateCheckoutAction,
		SignupAction:   gateSignupAction,
	}, nil
}

// gatePlans is Free first, then the offered tiers that can be shown, at most
// sdk.MaxGatePlans in all. A tier slugged "free" replaces the synthetic Free
// plan (two plans must not share an id); with free sign-up off there is no
// synthetic Free plan.
func gatePlans(tiers []tier, req sdk.AccessRequirement, freeSignup bool) []sdk.GatePlan {
	var paid []sdk.GatePlan
	for _, t := range tiers {
		if p, ok := gatePlan(t); ok {
			paid = append(paid, p)
		}
	}
	var plans []sdk.GatePlan
	if freeSignup && !slices.ContainsFunc(paid, func(p sdk.GatePlan) bool { return p.ID == freePlanID }) {
		plans = append(plans, sdk.GatePlan{ID: freePlanID, Name: "Free", Free: true})
	}
	plans = append(plans, paid...)
	if len(plans) > sdk.MaxGatePlans {
		plans = plans[:sdk.MaxGatePlans]
	}
	if i := recommendedPlan(plans, req); i >= 0 {
		plans[i].Recommended = true
	}
	return plans
}

// recommendedPlan is the index of the one plan to highlight, or -1: for a
// tiers requirement the first listed plan that satisfies it (none when no
// listed plan does: a plan that cannot unlock the post is not pushed), else
// the first paid plan. Free is never recommended.
func recommendedPlan(plans []sdk.GatePlan, req sdk.AccessRequirement) int {
	if req.Level == sdk.AccessTiers {
		for i, p := range plans {
			if !p.Free && slices.Contains(req.Tiers, p.ID) {
				return i
			}
		}
		return -1
	}
	return slices.IndexFunc(plans, func(p sdk.GatePlan) bool { return !p.Free })
}

// gatePlan converts a tier to a plan the core will accept, or reports that it
// cannot be shown.
func gatePlan(t tier) (sdk.GatePlan, bool) {
	name := gateClean(t.Name, sdk.MaxGatePlanNameBytes)
	cur := strings.ToUpper(t.Currency)
	if !tierSlugRe.MatchString(t.Slug) || name == "" || !currencyRe.MatchString(cur) {
		return sdk.GatePlan{}, false
	}
	p := sdk.GatePlan{ID: t.Slug, Name: name, Currency: cur, Monthly: gatePrice(t.Monthly), Yearly: gatePrice(t.Annual)}
	if p.Monthly == nil && p.Yearly == nil {
		return sdk.GatePlan{}, false
	}
	// The admin allows longer trials than the gate can say: omit rather than misstate.
	if t.TrialDays > 0 && t.TrialDays <= sdk.MaxGateTrialDays {
		p.TrialDays = t.TrialDays
	}
	for _, line := range strings.Split(t.Benefits, "\n") {
		if line = gateClean(line, sdk.MaxGateFeatureBytes); line != "" && len(p.Features) < sdk.MaxGatePlanFeatures {
			p.Features = append(p.Features, line)
		}
	}
	return p, true
}

// gatePrice copies an amount the core accepts; any other is dropped.
func gatePrice(a *int64) *int64 {
	if a == nil || *a < 0 || *a > sdk.MaxGatePrice {
		return nil
	}
	v := *a
	return &v
}

// gateViewer says whether the cookie is an active member session and which
// listed plan they hold: Free for a member without paid access (a lapsed
// subscription included), else their tier. An anonymous visitor costs no
// query beyond the session lookup.
func gateViewer(cookie string, plans []sdk.GatePlan, cfg settings) (signedIn bool, viewer string, err error) {
	s, err := sessionStatus(cookie)
	if err != nil || s == nil || s.Status != "active" {
		return false, "", err
	}
	plan, e := planOf(s.MemberID)
	if e != nil {
		return false, "", e
	}
	paid, held := holdsPaid(plan, now(), cfg.graceDays())
	if !paid {
		viewer = freePlanID
	} else {
		// The first held tier that is listed; one that is not (archived) is passed over.
		for _, slug := range held {
			if slices.ContainsFunc(plans, func(p sdk.GatePlan) bool { return p.ID == slug && !p.Free }) {
				viewer = slug
				break
			}
		}
	}
	// Free only when it is the synthetic plan (a tier slugged "free" is not it).
	if !slices.ContainsFunc(plans, func(p sdk.GatePlan) bool { return p.ID == viewer && p.Free == !paid }) {
		viewer = ""
	}
	return true, viewer, nil
}

// gateClean makes owner text safe for the core's gate rules: invalid UTF-8,
// control characters and the invisible or direction-changing runes it refuses
// are dropped, the result is trimmed and cut to max bytes at a rune boundary.
func gateClean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) || gateDangerous(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > max {
		cut := max
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = strings.TrimSpace(s[:cut])
	}
	return s
}

// gateDangerous is the runes the core refuses in gate text: bidirectional
// controls, zero-width and invisible format characters, line and paragraph
// separators.
func gateDangerous(r rune) bool {
	switch {
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069,
		r >= 0x2060 && r <= 0x2064, r >= 0x206A && r <= 0x206F,
		r >= 0xFFF9 && r <= 0xFFFB:
		return true
	}
	switch r {
	case 0x200E, 0x200F, 0x061C, 0x200B, 0x180E, 0xFEFF, 0x2028, 0x2029:
		return true
	}
	return false
}
