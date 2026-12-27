package main

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The Tiers tab and the Stripe panel: owner only. Answers carry the Stripe
// state (ready, mode) but never the key, the webhook secret or Stripe's text.

const (
	maxTierName          = 80
	maxTierBenefits      = 2000
	maxPickupText        = 500
	maxPerksText         = 2000
	maxConfirmText       = 500
	maxDeliveryCountries = 50
	maxTrialDays         = 730
	maxSortOrder         = 100000
	defaultCurrency      = "EUR"
	adminStripeWait      = 8 * time.Second // inside the 10 s http_handle limit
)

// perksCodeRe is a Stripe promotion code as typed: letters, digits, _ and -.
var perksCodeRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)

// tierView is a tier as the Tiers tab shows it: amounts as decimal strings.
type tierView struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Benefits    string `json:"benefits"`
	Currency    string `json:"currency"`
	Monthly     string `json:"monthly"`
	Quarterly   string `json:"quarterly_amount"`
	Annual      string `json:"annual"`
	TrialDays   int    `json:"trial_days"`
	Founding    bool   `json:"founding"`
	FoundingCap int    `json:"founding_cap"`
	SortOrder   int    `json:"sort_order"`
	Synced      bool   `json:"synced"`
	Archived    bool   `json:"archived"`

	InvoiceAllowed bool `json:"invoice_allowed"`

	IncludesDelivery  bool     `json:"includes_delivery"`
	PickupAllowed     bool     `json:"pickup_allowed"`
	DeliveryCountries []string `json:"delivery_countries"`
	PickupText        string   `json:"pickup_text"`
	PerksText         string   `json:"perks_text"`
	PerksCode         string   `json:"perks_code"`
	ConfirmText       string   `json:"confirm_text"`

	RenewsMonth             int  `json:"renews_month"` // 0: no renewal date
	RenewsDay               int  `json:"renews_day"`
	InstalmentsEndAtRenewal bool `json:"instalments_end_at_renewal"`

	Pricing   string `json:"pricing"` // single (default), person or family
	MaxAdults *int   `json:"max_adults"`
	MinAge    *int   `json:"min_age"`
	MaxAge    *int   `json:"max_age"`
}

func viewOf(t tier) tierView {
	v := tierView{ID: t.ID, Slug: t.Slug, Name: t.Name, Benefits: t.Benefits, Currency: t.Currency, TrialDays: t.TrialDays,
		Founding: t.Founding, SortOrder: t.SortOrder, Synced: t.Synced && t.ProductID != "", Archived: t.Archived, InvoiceAllowed: t.InvoiceAllowed,
		IncludesDelivery: t.IncludesDelivery, PickupAllowed: t.PickupAllowed, DeliveryCountries: t.DeliveryCountries, PickupText: t.PickupText,
		PerksText: t.PerksText, PerksCode: t.PerksCode, ConfirmText: t.ConfirmText, InstalmentsEndAtRenewal: t.InstalmentsEndAtRenewal,
		Pricing: cmp.Or(t.Pricing, pricingSingle), MaxAdults: t.MaxAdults, MinAge: t.MinAge, MaxAge: t.MaxAge}
	if m, d, ok := t.renewal(); ok {
		v.RenewsMonth, v.RenewsDay = m, d
	}
	if v.DeliveryCountries == nil {
		v.DeliveryCountries = []string{}
	}
	if t.Quarterly != nil {
		v.Quarterly = decimalAmount(*t.Quarterly, t.Currency)
	}
	if t.Monthly != nil {
		v.Monthly = decimalAmount(*t.Monthly, t.Currency)
	}
	if t.Annual != nil {
		v.Annual = decimalAmount(*t.Annual, t.Currency)
	}
	if t.FoundingCap != nil {
		v.FoundingCap = *t.FoundingCap
	}
	return v
}

// tierID reads the {id} of a tier route.
func tierID(r sdk.HTTPRequest) (int64, bool) { return memberID(r) }

// stripeState is what the panel shows: whether payments can be taken.
func stripeState(s settings) map[string]any {
	return map[string]any{"ready": s.stripeReady(), "hook_ready": s.hookReady(), "mode": s.stripeMode()}
}

// syncReason names a Stripe failure for the owner without Stripe's text.
func syncReason(err error) string {
	if errors.Is(err, errProviderRefused) {
		return "refused"
	}
	return "down"
}

// runSync syncs a tier when Stripe is set up. A failure is a result, not an
// HTTP error: the tier is saved and the owner can sync again.
func runSync(s settings, t tier) syncResult {
	if !s.stripeReady() {
		return syncResult{Reason: "not_configured"}
	}
	res, err := syncTier(s, t, newDeadline(adminStripeWait))
	if err != nil {
		logWarn("admin: tier sync " + syncReason(err))
		return syncResult{Reason: syncReason(err)}
	}
	return res
}

func serveAdminTiers(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		s, err := loadSettings()
		if err != nil {
			logWarn("admin: tiers settings " + hostCode(err))
			return unavailable()
		}
		tiers, err := listTiers(true)
		if err != nil {
			logWarn("admin: tiers " + hostCode(err))
			return unavailable()
		}
		views := make([]tierView, 0, len(tiers))
		for _, t := range tiers {
			views = append(views, viewOf(t))
		}
		claims, err := listWaitingClaims()
		if err != nil {
			logWarn("admin: claims " + hostCode(err))
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "tiers": views, "stripe": stripeState(s), "claims": claims})
	})
}

// tierInput is the body of POST /admin/tiers. Amounts are typed as the owner
// writes them ("9", "9.50"); an empty one means no price for that interval.
type tierInput struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Benefits    string `json:"benefits"`
	Currency    string `json:"currency"`
	Monthly     string `json:"monthly"`
	Quarterly   string `json:"quarterly_amount"`
	Annual      string `json:"annual"`
	TrialDays   int    `json:"trial_days"`
	Founding    bool   `json:"founding"`
	FoundingCap int    `json:"founding_cap"`
	SortOrder   int    `json:"sort_order"`

	InvoiceAllowed bool `json:"invoice_allowed"`

	IncludesDelivery  bool     `json:"includes_delivery"`
	PickupAllowed     bool     `json:"pickup_allowed"`
	DeliveryCountries []string `json:"delivery_countries"`
	PickupText        string   `json:"pickup_text"`
	PerksText         string   `json:"perks_text"`
	PerksCode         string   `json:"perks_code"`
	ConfirmText       string   `json:"confirm_text"`

	RenewsMonth             int  `json:"renews_month"` // 0: no renewal date
	RenewsDay               int  `json:"renews_day"`
	InstalmentsEndAtRenewal bool `json:"instalments_end_at_renewal"`

	Pricing   string `json:"pricing"` // single (default), person or family
	MaxAdults *int   `json:"max_adults"`
	MinAge    *int   `json:"min_age"`
	MaxAge    *int   `json:"max_age"`
}

// toTier validates the input; the string is the refusal for the owner.
func (in tierInput) toTier() (tier, string) {
	t := tier{ID: in.ID, Slug: in.Slug, Name: strings.TrimSpace(in.Name), Benefits: strings.TrimSpace(in.Benefits),
		Currency: strings.ToUpper(strings.TrimSpace(in.Currency)), TrialDays: in.TrialDays, Founding: in.Founding, SortOrder: in.SortOrder, InvoiceAllowed: in.InvoiceAllowed,
		IncludesDelivery: in.IncludesDelivery, PickupAllowed: in.PickupAllowed, PickupText: strings.TrimSpace(in.PickupText),
		PerksText: strings.TrimSpace(in.PerksText), PerksCode: strings.TrimSpace(in.PerksCode), ConfirmText: oneLine(in.ConfirmText)}
	if t.Currency == "" {
		t.Currency = defaultCurrency
	}
	switch {
	case in.ID == 0 && !tierSlugRe.MatchString(t.Slug):
		return t, "bad slug"
	case in.ID == 0 && (t.Slug == enrolledTier || strings.HasPrefix(t.Slug, courseTierPrefix)):
		return t, "reserved slug"
	case t.Name == "" || utf8.RuneCountInString(t.Name) > maxTierName:
		return t, "bad name"
	case utf8.RuneCountInString(t.Benefits) > maxTierBenefits:
		return t, "benefits too long"
	case !currencyRe.MatchString(t.Currency):
		return t, "bad currency"
	case t.TrialDays < 0 || t.TrialDays > maxTrialDays:
		return t, "bad trial"
	case t.SortOrder < -maxSortOrder || t.SortOrder > maxSortOrder:
		return t, "bad order"
	case in.FoundingCap < 0 || (in.FoundingCap > 0 && !in.Founding):
		return t, "bad founding cap"
	case utf8.RuneCountInString(t.PickupText) > maxPickupText:
		return t, "pickup text too long"
	case utf8.RuneCountInString(t.PerksText) > maxPerksText:
		return t, "perks too long"
	case t.PerksCode != "" && !perksCodeRe.MatchString(t.PerksCode):
		return t, "bad perks code"
	case utf8.RuneCountInString(t.ConfirmText) > maxConfirmText:
		return t, "statement too long"
	}
	if in.FoundingCap > 0 {
		t.FoundingCap = &in.FoundingCap
	}
	for _, p := range []struct {
		text string
		dst  **int64
	}{{in.Monthly, &t.Monthly}, {in.Quarterly, &t.Quarterly}, {in.Annual, &t.Annual}} {
		if strings.TrimSpace(p.text) == "" {
			continue
		}
		n, err := parseAmount(p.text, t.Currency)
		if err != nil || n <= 0 {
			return t, "bad price"
		}
		*p.dst = &n
	}
	if t.Monthly == nil && t.Quarterly == nil && t.Annual == nil {
		return t, "Set at least one price."
	}
	switch {
	case (in.RenewsMonth == 0) != (in.RenewsDay == 0):
		return t, "Set both the day and the month, or neither."
	case in.RenewsMonth < 0 || in.RenewsMonth > 12 || in.RenewsDay < 0 || in.RenewsDay > 28:
		return t, "Pick a renewal day from 1 to 28."
	case in.RenewsDay > 0 && t.TrialDays > 0:
		return t, "A tier with a renewal date cannot have a free trial."
	case in.InstalmentsEndAtRenewal && (in.RenewsDay == 0 || t.Monthly == nil):
		return t, "Monthly instalments need a renewal date and a monthly price."
	}
	if in.RenewsDay > 0 {
		t.RenewsMonth, t.RenewsDay = &in.RenewsMonth, &in.RenewsDay
		t.InstalmentsEndAtRenewal = in.InstalmentsEndAtRenewal
	}
	if refusal := in.householdInto(&t); refusal != "" {
		return t, refusal
	}
	codes, bad := cleanCountries(in.DeliveryCountries)
	switch {
	case bad:
		return t, "Unknown country code."
	case in.IncludesDelivery && len(codes) == 0:
		return t, "Add at least one delivery country."
	case in.InvoiceAllowed && (in.IncludesDelivery || in.PickupAllowed || t.ConfirmText != ""):
		return t, "A tier paid by invoice cannot include a delivery, a pickup or a statement."
	}
	if in.IncludesDelivery {
		t.DeliveryCountries = codes
	}
	if t.InvoiceAllowed && t.Annual == nil {
		return t, "Invoices need an annual price."
	}
	return t, ""
}

// householdInto validates the price shape and age limits and sets them on t.
func (in tierInput) householdInto(t *tier) string {
	t.Pricing = cmp.Or(in.Pricing, pricingSingle)
	inRange := func(n *int, lo, hi int) bool { return n == nil || (*n >= lo && *n <= hi) }
	switch {
	case t.Pricing != pricingSingle && t.Pricing != pricingPerson && t.Pricing != pricingFamily:
		return "Pick one person, per person or one family."
	case in.MaxAdults != nil && t.Pricing != pricingFamily:
		return "Adults at most applies to a family price."
	case !inRange(in.MaxAdults, 1, 20):
		return "Adults at most is from 1 to 20."
	case !inRange(in.MinAge, 0, 120) || !inRange(in.MaxAge, 0, 120):
		return "Ages are from 0 to 120."
	case in.MinAge != nil && in.MaxAge != nil && *in.MinAge > *in.MaxAge:
		return "Age from cannot be above age to."
	}
	t.MaxAdults, t.MinAge, t.MaxAge = in.MaxAdults, in.MinAge, in.MaxAge
	return ""
}

// cleanCountries upper-cases and de-duplicates country codes. bad is true for
// a code outside the list or for more than the maximum.
func cleanCountries(in []string) (codes []string, bad bool) {
	seen := map[string]bool{}
	for _, c := range in {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" || seen[c] {
			continue
		}
		if _, ok := countryName(c); !ok {
			return nil, true
		}
		seen[c] = true
		codes = append(codes, c)
	}
	return codes, len(codes) > maxDeliveryCountries
}

func serveAdminSaveTier(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		var in tierInput
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		t, refusal := in.toTier()
		if refusal != "" {
			return badRequest(refusal)
		}
		var old *tier
		if in.ID != 0 {
			var err error
			if old, err = tierByID(in.ID); err != nil {
				logWarn("admin: tier " + hostCode(err))
				return unavailable()
			}
			switch {
			case old == nil:
				return failReply(http.StatusNotFound, "not found")
			case in.Slug != "" && in.Slug != old.Slug:
				return badRequest("the slug cannot change")
			case old.Archived:
				return badRequest("archived")
			}
			t.Slug = old.Slug
		}
		s, err := loadSettings()
		if err != nil {
			logWarn("admin: tier settings " + hostCode(err))
			return unavailable()
		}
		id, err := saveTier(t)
		if errors.Is(err, errSlugTaken) {
			return failReply(http.StatusConflict, "slug taken")
		}
		if err != nil {
			logWarn("admin: save tier " + hostCode(err))
			return unavailable()
		}
		saved, err := tierByID(id)
		if err != nil || saved == nil {
			logWarn("admin: reload tier")
			return unavailable()
		}
		sync := syncResult{Reason: "not_configured"}
		if s.stripeReady() {
			if old != nil && old.ProductID != "" && old.Name != t.Name {
				if err := renameProduct(s, old.ProductID, t.Name); err != nil {
					logWarn("admin: product name " + syncReason(err))
				}
			}
			sync = runSync(s, *saved)
			if again, err := tierByID(id); err == nil && again != nil {
				saved = again // shows the synced state
			}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "tier": viewOf(*saved), "sync": sync})
	})
}

// renameProduct puts the new tier name on the Stripe product.
func renameProduct(s settings, productID, name string) error {
	if !stripeIDRe.MatchString(productID) {
		return errProviderRefused
	}
	form := url.Values{"name": {name}}
	return stripeCall(s, "POST", "/v1/products/"+productID, form, idemKey("tier", productID, "name", attemptHash(form)), newDeadline(adminStripeWait), nil)
}

// loadTierRoute reads the {id} and the tier of a tier route; a non-nil
// response is the answer.
func loadTierRoute(r sdk.HTTPRequest) (*tier, *sdk.HTTPResponse) {
	refuse := func(res sdk.HTTPResponse) (*tier, *sdk.HTTPResponse) { return nil, &res }
	id, ok := tierID(r)
	if !ok {
		return refuse(badRequest("bad id"))
	}
	t, err := tierByID(id)
	if err != nil {
		logWarn("admin: tier " + hostCode(err))
		return refuse(unavailable())
	}
	if t == nil {
		return refuse(failReply(http.StatusNotFound, "not found"))
	}
	return t, nil
}

func serveAdminTierSync(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		t, bad := loadTierRoute(r)
		if bad != nil {
			return *bad
		}
		if t.Archived {
			return badRequest("archived")
		}
		s, err := loadSettings()
		if err != nil {
			logWarn("admin: tier settings " + hostCode(err))
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "sync": runSync(s, *t)})
	})
}

func serveAdminTierArchive(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		t, bad := loadTierRoute(r)
		if bad != nil {
			return *bad
		}
		s, err := loadSettings()
		if err != nil {
			logWarn("admin: tier settings " + hostCode(err))
			return unavailable()
		}
		if err := archiveTier(t.ID); err != nil {
			logWarn("admin: archive tier " + hostCode(err))
			return unavailable()
		}
		if s.stripeReady() && stripeIDRe.MatchString(t.ProductID) {
			form := url.Values{"active": {"false"}}
			key := idemKey("tier", strconv.FormatInt(t.ID, 10), "archive")
			if err := stripeCall(s, "POST", "/v1/products/"+t.ProductID, form, key, newDeadline(adminStripeWait), nil); err != nil {
				logWarn("admin: product archive " + syncReason(err)) // best effort: the tier is archived here
			}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}

func serveAdminStripeTest(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		s, err := loadSettings()
		if err != nil {
			logWarn("admin: stripe settings " + hostCode(err))
			return unavailable()
		}
		if !s.stripeReady() {
			return jsonReply(http.StatusOK, map[string]any{"ok": false, "reason": "not_configured"})
		}
		dl := newDeadline(adminStripeWait)
		if err := stripeCall(s, "GET", "/v1/products?limit=1", nil, "", dl, nil); err != nil {
			return jsonReply(http.StatusOK, map[string]any{"ok": false, "reason": syncReason(err)})
		}
		out := map[string]any{"ok": true, "mode": s.stripeMode()}
		if on, err := courseOn(s); err == nil && on {
			if missing := courseScopes(s, dl); len(missing) > 0 {
				out["missing"] = missing
			}
		}
		return jsonReply(http.StatusOK, out)
	})
}
