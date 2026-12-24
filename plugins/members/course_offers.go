package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Course offers: what the owner sells, one course or a bundle. Owner only.
// The amount a buyer pays is always the stored row, never a request value.

const maxOfferTitle = 120

// offer is one row of course_offers. Amount is minor units of Currency, 0
// meaning free (course offers only). The Stripe ids and Price* record what
// was last synced.
type offer struct {
	ID            int64    `json:"id"`
	Kind          string   `json:"kind"`
	Title         string   `json:"title"`
	Courses       []int64  `json:"courses"`
	CourseTitles  []string `json:"course_titles"`
	Amount        int64    `json:"amount"`
	Currency      string   `json:"currency"`
	Open          bool     `json:"open"`
	ProductID     string   `json:"stripe_product_id"`
	PriceID       string   `json:"stripe_price_id"`
	PriceAmount   *int64   `json:"price_amount"`
	PriceCurrency string   `json:"price_currency"`
}

// priceReady says the Stripe price matches exactly this amount and currency
// (the same rule as tier.priceFor): only then can the offer be sold.
func (o offer) priceReady() bool {
	return o.Amount > 0 && stripeIDRe.MatchString(o.PriceID) && o.PriceAmount != nil && *o.PriceAmount == o.Amount && o.PriceCurrency == o.Currency
}

const offerCols = `jsonb_build_object('id', o.id, 'kind', o.kind, 'title', o.title, 'courses', o.courses, ` +
	`'course_titles', (SELECT coalesce(jsonb_agg(c.title ORDER BY c.title, c.id), '[]'::jsonb) FROM course_map c WHERE c.id = ANY(o.courses)), ` +
	`'amount', o.amount, 'currency', o.currency, 'open', o.open, 'stripe_product_id', coalesce(o.stripe_product_id, ''), ` +
	`'stripe_price_id', coalesce(o.stripe_price_id, ''), 'price_amount', o.price_amount, 'price_currency', coalesce(o.price_currency, ''))`

const (
	sqlOffers      = `SELECT coalesce(jsonb_agg(` + offerCols + ` ORDER BY o.id DESC), '[]'::jsonb) FROM course_offers o`
	sqlOfferByID   = `SELECT coalesce(jsonb_agg(` + offerCols + `), '[]'::jsonb) FROM course_offers o WHERE o.id = $1::bigint`
	sqlOfferCourse = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'title', title)), '[]'::jsonb) FROM course_map WHERE published`
	sqlOfferClash  = `SELECT jsonb_build_object('n', count(*)) FROM course_offers WHERE kind = 'course' AND open AND courses[1] = $1::bigint AND id <> $2::bigint`

	sqlInsertOffer = `WITH i AS (INSERT INTO course_offers (kind, title, courses, amount, currency, open) ` +
		`VALUES ($1, $2, ARRAY(SELECT x::bigint FROM jsonb_array_elements_text($3::jsonb) x), $4::bigint, $5, $6::boolean) RETURNING id) ` +
		`SELECT coalesce(jsonb_agg(jsonb_build_object('id', id)), '[]'::jsonb) FROM i`
	// sqlUpdateOffer never touches the kind or the courses: orders point at them.
	sqlUpdateOffer = `UPDATE course_offers SET title = $2, amount = $3::bigint, currency = $4, open = $5::boolean, updated_at = $6::timestamptz WHERE id = $1::bigint`
)

// offerByID is nil, nil when there is no such offer.
func offerByID(id int64) (*offer, error) {
	var out []offer
	if err := dbJSON(sqlOfferByID, &out, id); err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}

// offerView is an offer as the Offers tab shows it: the amount as a decimal string.
type offerView struct {
	ID           int64    `json:"id"`
	Kind         string   `json:"kind"`
	Title        string   `json:"title"`
	Courses      []int64  `json:"courses"`
	CourseTitles []string `json:"course_titles"`
	Amount       string   `json:"amount"`
	Currency     string   `json:"currency"`
	Open         bool     `json:"open"`
	Free         bool     `json:"free"`
	Synced       bool     `json:"synced"`
}

func offerViewOf(o offer) offerView {
	return offerView{ID: o.ID, Kind: o.Kind, Title: o.Title, Courses: o.Courses, CourseTitles: o.CourseTitles,
		Amount: decimalAmount(o.Amount, o.Currency), Currency: o.Currency, Open: o.Open, Free: o.Amount == 0, Synced: o.priceReady()}
}

type offerCourse struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

func serveAdminOffers(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		cfg, bad := coursesGuard()
		if bad != nil {
			return *bad
		}
		var offers []offer
		if err := dbJSON(sqlOffers, &offers); err != nil {
			logWarn("admin: offers " + hostCode(err))
			return unavailable()
		}
		var courses []offerCourse
		if err := dbJSON(sqlOfferCourse, &courses); err != nil {
			logWarn("admin: offer courses " + hostCode(err))
			return unavailable()
		}
		views := make([]offerView, 0, len(offers))
		for _, o := range offers {
			views = append(views, offerViewOf(o))
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "stripe": stripeState(cfg), "tax": cfg.StripeTax, "offers": views, "courses": courses})
	})
}

// offerInput is the body of POST /admin/courses/offers. The amount is typed as
// the owner writes it ("89", "89.50", "0" for a free course).
type offerInput struct {
	ID       int64   `json:"id"`
	Kind     string  `json:"kind"`
	Title    string  `json:"title"`
	Courses  []int64 `json:"courses"`
	Amount   string  `json:"amount"`
	Currency string  `json:"currency"`
	Open     bool    `json:"open"`
}

// toOffer validates the input against the published courses; the string is
// the refusal for the owner.
func (in offerInput) toOffer(published []offerCourse) (offer, string) {
	o := offer{ID: in.ID, Kind: in.Kind, Courses: in.Courses, Open: in.Open,
		Title: oneLine(in.Title), Currency: strings.ToUpper(strings.TrimSpace(in.Currency))}
	if o.Currency == "" {
		o.Currency = defaultCurrency
	}
	titles := map[int64]string{}
	for _, c := range published {
		titles[c.ID] = c.Title
	}
	switch o.Kind {
	case "course":
		if len(o.Courses) != 1 {
			return o, "a course offer sells exactly one course"
		}
	case "bundle":
		if len(o.Courses) < 2 || len(o.Courses) > 20 {
			return o, "a bundle holds 2 to 20 courses"
		}
	default:
		return o, "bad kind"
	}
	seen := map[int64]bool{}
	for _, id := range o.Courses {
		if _, ok := titles[id]; !ok || seen[id] {
			return o, "unknown or repeated course"
		}
		seen[id] = true
	}
	slices.Sort(o.Courses)
	if o.Title == "" && o.Kind == "course" {
		o.Title = oneLine(titles[o.Courses[0]])
	}
	if o.Title == "" || utf8.RuneCountInString(o.Title) > maxOfferTitle {
		return o, "bad title"
	}
	if !currencyRe.MatchString(o.Currency) {
		return o, "bad currency"
	}
	n, err := parseAmount(in.Amount, o.Currency)
	switch {
	case err != nil:
		return o, "bad price"
	case n == 0 && o.Kind == "bundle":
		return o, "a bundle needs a price"
	}
	o.Amount = n
	return o, ""
}

func serveAdminSaveOffer(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		cfg, bad := coursesGuard()
		if bad != nil {
			return *bad
		}
		var in offerInput
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		var published []offerCourse
		if err := dbJSON(sqlOfferCourse, &published); err != nil {
			logWarn("admin: offer courses " + hostCode(err))
			return unavailable()
		}
		o, refusal := in.toOffer(published)
		if refusal != "" {
			return badRequest(refusal)
		}
		if in.ID != 0 {
			old, err := offerByID(in.ID)
			if err != nil {
				logWarn("admin: offer " + hostCode(err))
				return unavailable()
			}
			switch {
			case old == nil:
				return failReply(http.StatusNotFound, "not found")
			case old.Kind != o.Kind || !slices.Equal(old.Courses, o.Courses):
				return badRequest("the kind and the courses cannot change")
			}
		}
		if o.Kind == "course" && o.Open {
			var clash struct {
				N int `json:"n"`
			}
			if err := dbJSON(sqlOfferClash, &clash, o.Courses[0], o.ID); err != nil {
				logWarn("admin: offer clash " + hostCode(err))
				return unavailable()
			}
			if clash.N > 0 {
				return failReply(http.StatusConflict, "this course already has an open offer")
			}
		}
		id, err := saveOffer(o)
		if err != nil {
			logWarn("admin: save offer " + hostCode(err))
			return unavailable()
		}
		saved, err := offerByID(id)
		if err != nil || saved == nil {
			logWarn("admin: reload offer")
			return unavailable()
		}
		sync := runOfferSync(cfg, *saved)
		if again, err := offerByID(id); err == nil && again != nil {
			saved = again // shows the synced state
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "offer": offerViewOf(*saved), "sync": sync})
	})
}

// saveOffer inserts an offer (ID 0) or updates the editable fields of one. It
// returns the id.
func saveOffer(o offer) (int64, error) {
	if o.ID != 0 {
		return o.ID, dbExec(sqlUpdateOffer, o.ID, o.Title, o.Amount, o.Currency, o.Open, timeArg(now()))
	}
	ids, _ := json.Marshal(o.Courses)
	var out []struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(sqlInsertOffer, &out, o.Kind, o.Title, string(ids), o.Amount, o.Currency, o.Open); err != nil {
		return 0, err
	}
	if len(out) == 0 {
		return 0, errors.New("offer insert returned no row")
	}
	return out[0].ID, nil
}
