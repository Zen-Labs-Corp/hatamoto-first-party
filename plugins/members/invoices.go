package main

import (
	"strconv"
	"strings"
)

// Invoices a member's subscription raised. The row is kept per Stripe invoice
// and only moves forward by rank (draft, open, uncollectible, paid or void), so
// a replayed or out-of-order event changes nothing. members.invoice_due_at is
// recomputed from the rows after each change; holdsPaid reads it.

// invoiceRanks orders the statuses; a row never moves to a lower rank, and
// paid and void are final.
var invoiceRanks = []struct {
	status string
	rank   int
}{{"draft", 0}, {"open", 1}, {"uncollectible", 2}, {"paid", 3}, {"void", 3}}

const invoiceFinalRank = 3

// invoiceRankSQL is the rank of the status column col as a SQL expression.
func invoiceRankSQL(col string) string {
	var b strings.Builder
	b.WriteString("(CASE " + col)
	for _, r := range invoiceRanks {
		b.WriteString(" WHEN '" + r.status + "' THEN " + strconv.Itoa(r.rank))
	}
	b.WriteString(" END)")
	return b.String()
}

// invoiceAdvances is true when the incoming row (EXCLUDED) may replace the stored one.
var invoiceAdvances = "(" + invoiceRankSQL("invoices.status") + " < " + strconv.Itoa(invoiceFinalRank) +
	" AND " + invoiceRankSQL("EXCLUDED.status") + " >= " + invoiceRankSQL("invoices.status") + ")"

// sqlUpsertInvoice writes the invoice for the member who holds the
// subscription; no row when nobody does. $7 and $8 are epoch seconds or null.
var sqlUpsertInvoice = `INSERT INTO invoices (stripe_invoice_id, member_id, subscription_id, status, is_first, amount, currency, ` +
	`due_at, paid_at, created_at, updated_at) ` +
	`SELECT $1::text, m.id, $2::text, $3::text, $4::boolean, $5::bigint, $6::text, to_timestamp($7::bigint), to_timestamp($8::bigint), ` +
	`$9::timestamptz, $9::timestamptz FROM members m WHERE m.stripe_subscription_id = $2::text ` +
	`ON CONFLICT (stripe_invoice_id) DO UPDATE SET ` +
	`status = CASE WHEN ` + invoiceAdvances + ` THEN EXCLUDED.status ELSE invoices.status END, ` +
	`amount = CASE WHEN ` + invoiceAdvances + ` THEN EXCLUDED.amount ELSE invoices.amount END, ` +
	`is_first = invoices.is_first OR EXCLUDED.is_first, ` +
	`due_at = coalesce(invoices.due_at, EXCLUDED.due_at), paid_at = coalesce(invoices.paid_at, EXCLUDED.paid_at), ` +
	`updated_at = EXCLUDED.updated_at`

// sqlRecomputeInvoiceDue sets the due date that decides access: the earliest
// due date of an invoice still owed (open or uncollectible); the epoch for a
// first invoice that grants nothing until paid (policy $2 = none, or voided or
// uncollectible); null when nothing is owed. A voided renewal drops out.
const sqlRecomputeInvoiceDue = `UPDATE members SET invoice_due_at = (SELECT min(CASE ` +
	`WHEN i.is_first AND (i.status IN ('void', 'uncollectible') OR ($2::text = 'none' AND i.status = 'open')) THEN to_timestamp(0) ` +
	`WHEN i.status IN ('open', 'uncollectible') THEN i.due_at END) ` +
	`FROM invoices i WHERE i.subscription_id = members.stripe_subscription_id AND i.status IN ('open', 'uncollectible', 'void')) ` +
	`WHERE stripe_subscription_id = $1::text`

// applyInvoiceRecord keeps the invoice row of an invoice event and, for an
// invoice Stripe sends, recomputes the member's access gate. Both are idempotent.
func applyInvoiceRecord(p planPatch, firstAccess string) error {
	inv := p.Invoice
	if inv == nil {
		return nil
	}
	err := dbExec(sqlUpsertInvoice, inv.ID, p.SubscriptionID, inv.Status, inv.First, inv.Amount, inv.Currency, inv.DueAt, inv.PaidAt, timeArg(now()))
	if err != nil || !inv.SendInvoice {
		return err
	}
	return dbExec(sqlRecomputeInvoiceDue, p.SubscriptionID, firstAccess)
}
