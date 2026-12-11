package main

// payRule is the payment rule of one service (sbk_services).
type payRule struct {
	Mode         string `json:"mode"`
	DepositPct   *int64 `json:"deposit_percent"`
	DepositCents *int64 `json:"deposit_cents"`
	FeeCents     *int64 `json:"fee_cents"`
}

// payPlan is what a visit asks the client to do about money. Mode is none,
// deposit or card. Percent is the deposit percent when every deposit line uses
// the same percent and none is fixed, else 0 (the page then says "Deposit").
type payPlan struct {
	Mode         string
	DepositCents int64
	FeeCents     int64
	Percent      int64
}

// paid reports whether the visit goes through Stripe.
func (p payPlan) paid() bool { return p.Mode != "none" }

// payRulesSQL reads the payment rules of the given services in one statement.
const payRulesSQL = `SELECT COALESCE(jsonb_object_agg(service_id, jsonb_build_object('mode', payment_mode,
  'deposit_percent', deposit_percent, 'deposit_cents', deposit_cents, 'fee_cents', noshow_fee_cents)), '{}'::jsonb)
  FROM sbk_services WHERE service_id = ANY($1::text[])`

// loadPayRules returns the rules of the services by id.
func loadPayRules(ids []string) (map[string]payRule, error) {
	lit, err := textArray(ids)
	if err != nil {
		return nil, err
	}
	rules := map[string]payRule{}
	err = dbJSON(payRulesSQL, &rules, lit)
	return rules, err
}

// planPayment is computed on the server from the held lines and the services'
// rules; nothing in it comes from a form. A line's deposit is its fixed
// deposit (capped at the price) or the half-up percent of its price
// (the service's percent, else defPct). Test lines never count. Any deposit
// line makes the plan a deposit of their sum, and the card rule of the other
// lines is then not applied. Else a card line with a fee above 0 makes a
// card plan with the largest such fee. A card rule without a fee counts as
// none.
func planPayment(lines []holdItem, rules map[string]payRule, defPct int64) payPlan {
	var deposit, fee int64
	var pct int64
	pctSet, pctMixed := false, false
	for _, l := range lines {
		if l.Kind == "test" {
			continue
		}
		r, ok := rules[l.ServiceID]
		if !ok {
			continue
		}
		switch r.Mode {
		case "deposit":
			var d, p int64
			switch {
			case r.DepositCents != nil:
				d = min(*r.DepositCents, l.PriceCents)
				pctMixed = true
			default:
				p = defPct
				if r.DepositPct != nil {
					p = *r.DepositPct
				}
				d = (l.PriceCents*p + 50) / 100
				if pctSet && p != pct {
					pctMixed = true
				}
				pct, pctSet = p, true
			}
			deposit += d
		case "card":
			if r.FeeCents != nil && *r.FeeCents > fee {
				fee = *r.FeeCents
			}
		}
	}
	switch {
	case deposit > 0:
		p := payPlan{Mode: "deposit", DepositCents: deposit}
		if !pctMixed {
			p.Percent = pct
		}
		return p
	case fee > 0:
		return payPlan{Mode: "card", FeeCents: fee}
	}
	return payPlan{Mode: "none"}
}
