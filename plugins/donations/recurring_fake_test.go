package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// fGift and fSub are the rows of the stateful fake database.
type fGift struct {
	id, donorID, amount, subID, paidAt int64
	frequency, status, label, first    string
	invoice, intent, currency          string
	receiptSent                        bool
	receiptTries                       int
}

type fSub struct {
	subRow
	subID string
}

// subWorld is a fake host with real table semantics for the statements of the
// recurring webhook: insert if absent, select by key, update when rev matches,
// unique invoice id. It holds no merge rule: that is the code under test.
type subWorld struct {
	*fakeHost
	gifts    map[int64]*fGift
	subs     map[string]*fSub
	events   map[string]string
	customer map[int64]string // donor id -> stripe customer
	nextGift int64
	nextSub  int64
	// beforeCAS runs just before a compare-and-set is judged, to play a concurrent writer.
	beforeCAS func(s *fSub)
	stripe    *stripeFake
}

const worldEmail = "donor@example.org"

func newSubWorld(t *testing.T) *subWorld {
	t.Helper()
	w := &subWorld{fakeHost: newFakeHost(t), gifts: map[int64]*fGift{}, subs: map[string]*fSub{},
		events: map[string]string{}, customer: map[int64]string{}, nextGift: 8, nextSub: 1}
	w.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	w.gifts[7] = &fGift{id: 7, donorID: 3, amount: 1000, currency: "GBP", frequency: "monthly", status: "pending",
		label: "Winter fund", first: "Ada"}
	fixed := time.Date(2027, 1, 2, 15, 4, 5, 0, time.UTC)
	origNow := now
	now = func() time.Time { return fixed }
	t.Cleanup(func() { now = origNow })

	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnDBQuery && fn != sdk.FnDBExec {
			return inner(fn, args, out)
		}
		a := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		w.calls = append(w.calls, call{fn, sql, ar})
		rows, cell, ok := w.run(sql, ar)
		if !ok {
			t.Errorf("unexpected SQL %.60q", sql)
			return nil
		}
		if out == nil {
			return nil
		}
		if fn == sdk.FnDBExec {
			return jsonInto(`{"rows_affected":`+strconv.FormatInt(rows, 10)+`}`, out)
		}
		if cell == nil {
			return jsonInto(`{"rows":[]}`, out)
		}
		b, _ := json.Marshal(cell)
		return jsonInto(`{"rows":[[`+string(b)+`]]}`, out)
	}
	w.stripe = useStripe(t)
	return w
}

func argI(v any) int64 {
	n, _ := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	return n
}

func argS(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// giftCell is the receipt view of a gift row.
func (w *subWorld) giftCell(g *fGift) map[string]any {
	return map[string]any{"id": g.id, "first_name": g.first, "last_name": "", "email": worldEmail, "tribute": "",
		"label": g.label, "currency": g.currency, "amount_minor": g.amount,
		"paid_at": time.Unix(g.paidAt, 0).UTC().Format(time.RFC3339), "frequency": g.frequency}
}

// run answers one statement: rows affected for an exec, the cell for a query.
func (w *subWorld) run(sql string, a []any) (n int64, cell any, ok bool) {
	switch sql {
	case claimEventSQL:
		if _, have := w.events[argS(a[0])]; have {
			return 0, nil, true
		}
		w.events[argS(a[0])] = "pending"
		return 1, nil, true
	case eventStateSQL:
		return 0, map[string]string{"outcome": w.events[argS(a[0])]}, true
	case finishEventSQL:
		w.events[argS(a[0])] = argS(a[1])
		return 1, nil, true
	case ensureSubSQL:
		g, sid := w.gifts[argI(a[0])], argS(a[1])
		if g == nil || g.frequency == "one_off" || w.subs[sid] != nil {
			return 0, nil, true
		}
		for _, s := range w.subs {
			if s.GiftID == g.id {
				return 0, nil, true
			}
		}
		w.subs[sid] = &fSub{subID: sid, subRow: subRow{ID: w.nextSub, GiftID: g.id, DonorID: g.donorID, subState: subState{Status: "incomplete"}}}
		w.nextSub++
		return 1, nil, true
	case subStateSQL:
		s := w.subs[argS(a[0])]
		if s == nil {
			return 0, nil, true
		}
		return 0, s.subRow, true
	case casSubSQL:
		var s *fSub
		for _, c := range w.subs {
			if c.ID == argI(a[0]) {
				s = c
			}
		}
		if s == nil {
			return 0, nil, true
		}
		if w.beforeCAS != nil {
			w.beforeCAS(s)
		}
		if s.Rev != argI(a[1]) {
			return 0, nil, true
		}
		s.subState = subState{Status: argS(a[2]), StatusAt: argI(a[3]), Customer: argS(a[4]), PeriodEnd: argI(a[5]),
			CancelAtEnd: a[6] == true, FailedAt: argI(a[7]), CancelledAt: argI(a[8]), StartedAt: argI(a[9])}
		s.Rev++
		return 1, nil, true
	case linkOriginSQL:
		if g := w.gifts[argI(a[0])]; g != nil && g.subID == 0 {
			g.subID = argI(a[1])
			return 1, nil, true
		}
		return 0, nil, true
	case donorCustomerSQL:
		if w.customer[argI(a[0])] == "" {
			w.customer[argI(a[0])] = argS(a[1])
			return 1, nil, true
		}
		return 0, nil, true
	case fillFirstInstalmentSQL:
		g := w.gifts[argI(a[0])]
		if g == nil || (g.status != "pending" && g.status != "expired") || g.invoice != "" || w.invoiceTaken(argS(a[1])) {
			return 0, nil, true
		}
		g.status, g.paidAt, g.invoice, g.intent = "paid", argI(a[3]), argS(a[1]), argS(a[2])
		g.amount, g.currency, g.subID = argI(a[4]), argS(a[5]), argI(a[6])
		return 1, w.giftCell(g), true
	case insertInstalmentSQL:
		o := w.gifts[argI(a[0])]
		if o == nil || w.invoiceTaken(argS(a[1])) {
			return 0, nil, true
		}
		g := *o
		g.id, g.status, g.paidAt, g.invoice, g.intent = w.nextGift, "paid", argI(a[3]), argS(a[1]), argS(a[2])
		g.amount, g.currency, g.subID, g.receiptSent, g.receiptTries = argI(a[4]), argS(a[5]), argI(a[6]), false, 0
		w.nextGift++
		w.gifts[g.id] = &g
		return 1, w.giftCell(&g), true
	case giftAidEndCancelledSQL:
		return 0, nil, true
	case receiptSentSQL:
		g := w.gifts[argI(a[0])]
		g.receiptSent, g.receiptTries = true, g.receiptTries+1
		return 1, nil, true
	case receiptFailedSQL:
		w.gifts[argI(a[0])].receiptTries++
		return 1, nil, true
	}
	return 0, nil, false
}

func (w *subWorld) invoiceTaken(inv string) bool {
	for _, g := range w.gifts {
		if g.invoice == inv {
			return true
		}
	}
	return false
}

// endState is what two deliveries orders must agree on.
type endState struct {
	Subs        int
	Status      string
	CancelledAt int64
	Customer    string
	Instalments string
	Paid        int // paid gift rows
	Receipts    int
}

func (w *subWorld) state() endState {
	e := endState{Subs: len(w.subs), Receipts: len(w.mails)}
	for _, s := range w.subs {
		e.Status, e.CancelledAt, e.Customer = s.Status, s.CancelledAt, s.Customer
	}
	var inv []string
	for _, g := range w.gifts {
		if g.status == "paid" {
			e.Paid++
		}
		if g.invoice != "" {
			inv = append(inv, g.invoice)
		}
	}
	sort.Strings(inv)
	e.Instalments = fmt.Sprint(inv)
	return e
}
