package main

// ledgerSettings are the credit plan settings (jobs contract section 6).
type ledgerSettings struct {
	FreeFirstEntry bool // free_first_entry: a contributor's first entry needs no credit
	StripeTax      bool // stripe_tax: automatic_tax on credits Checkout
	StripeInvoices bool // stripe_invoices: invoice_creation on credits Checkout
}

// readLedgerSettings parses the three keys; all default to false and only a
// JSON true turns one on.
func readLedgerSettings(raw map[string]any) ledgerSettings {
	on := func(key string) bool {
		v, _ := raw[key].(bool)
		return v
	}
	return ledgerSettings{
		FreeFirstEntry: on("free_first_entry"),
		StripeTax:      on("stripe_tax"),
		StripeInvoices: on("stripe_invoices"),
	}
}
