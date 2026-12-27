package main

import "net/url"

// checkoutOptions adds the business and promotion fields the owner turned on.
// withCustomer is true when the form names an existing Stripe customer
// (customer_update is refused otherwise).
func checkoutOptions(form url.Values, s settings, withCustomer bool) {
	if s.CheckoutBusiness {
		form.Set("tax_id_collection[enabled]", "true")
		form.Set("billing_address_collection", "required")
		if withCustomer {
			form.Set("customer_update[name]", "auto")
			form.Set("customer_update[address]", "auto")
		}
	}
	if s.CheckoutPromo {
		form.Set("allow_promotion_codes", "true")
	}
}
