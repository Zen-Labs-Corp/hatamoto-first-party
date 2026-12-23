package main

import (
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

// serveStatus is GET /admin/status: what the plugin holds, for the Status tab.
// The manifest limits the route to owner and editor; a request without a user
// is refused here as well. It first syncs the entries when the window is due,
// so a service or person created through the CLI shows within one request.
func serveStatus(u *sdk.HTTPUser) sdk.HTTPResponse {
	if u == nil {
		return forbidden()
	}
	syncEntriesIfDue()
	var out map[string]any
	err := dbJSON(`SELECT jsonb_build_object('ok', true,
 'staff', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', id, 'name', name, 'linked', entry_id IS NOT NULL,
     'active', active, 'bookable', bookable) ORDER BY sort, name, id)
   FROM (SELECT * FROM sbk_staff ORDER BY sort, name, id LIMIT 200) s), '[]'::jsonb),
 'services', COALESCE((SELECT jsonb_agg(jsonb_build_object('service_id', service_id, 'name', name,
     'duration_minutes', duration_minutes, 'active', active, 'bookable_online', bookable_online)
     ORDER BY sort, name, service_id)
   FROM (SELECT * FROM sbk_services ORDER BY sort, name, service_id LIMIT 200) v), '[]'::jsonb),
 'visit_services', (SELECT count(*) FROM sbk_services WHERE active AND location = 'at_customer'),
 'resources', (SELECT count(*) FROM sbk_resources WHERE active),
 'upcoming_bookings', (SELECT count(*) FROM sbk_bookings WHERE starts_at >= now() AND status IN ('confirmed', 'arrived')),
 'live_holds', (SELECT count(*) FROM sbk_holds WHERE expires_at > now()),
 'refunds_failed', (SELECT count(*) FROM sbk_payments WHERE status = 'refund_failed'),
 'refunds_auth_waiting', (SELECT CASE WHEN EXISTS (SELECT 1 FROM sbk_meta WHERE key = '`+refundAuthKey+`')
   THEN (SELECT count(*) FROM sbk_payments WHERE status = 'refund_due') ELSE 0 END),
 'services_need_payment', (SELECT count(*) FROM sbk_services WHERE active AND payment_mode <> 'none'),
 'synced_at', (SELECT value FROM sbk_meta WHERE key = 'entries_synced_at'))`, &out)
	if err != nil {
		return unavailable()
	}
	statusPayments(out)
	statusAreas(out)
	statusSite(out)
	return jsonReply(http.StatusOK, out)
}

// statusPayments adds what the Status tab shows about online payment: the
// booleans of the Stripe setup (never the keys) and a warning while services
// that take a payment cannot be booked online.
func statusPayments(out map[string]any) {
	need, _ := out["services_need_payment"].(float64)
	delete(out, "services_need_payment")
	failed, _ := out["refunds_failed"].(float64)
	delete(out, "refunds_failed")
	authWaiting, _ := out["refunds_auth_waiting"].(float64)
	delete(out, "refunds_auth_waiting")
	keys := loadStripeKeys()
	out["payments"] = map[string]any{
		"stripe_ready": keys.ready(), "test_mode": keys.ready() && keys.testMode(), "services_need_payment": int64(need),
	}
	warnings := []string{}
	if need > 0 && !keys.ready() {
		warnings = append(warnings, "Online payment is not set up: "+strconv.FormatInt(int64(need), 10)+
			" services that take a deposit or a card show Call to book. Add the Stripe keys in Settings.")
	}
	if failed > 0 {
		warnings = append(warnings, strconv.FormatInt(int64(failed), 10)+
			" refunds were refused by Stripe and gave up after repeated tries. Refund them in the Stripe dashboard.")
	}
	if authWaiting > 0 {
		warnings = append(warnings, "Stripe rejected the keys; "+strconv.FormatInt(int64(authWaiting), 10)+
			" refunds waiting. Update the keys in Settings.")
	}
	out["warnings"] = warnings
}

// siteAddressWarning is the Status line shown while the site address is
// blank: the booking pages then say "Online booking is not open".
const siteAddressWarning = "The site address is not set, so the booking pages say Online booking is not open. " +
	"Set it in Settings > General > Site address."

// statusSite puts a warning first while the plugin cannot learn the site's
// address (the booking page has no public URL yet).
func statusSite(out map[string]any) {
	if siteOrigin() != "" {
		return
	}
	warnings, _ := out["warnings"].([]string)
	out["warnings"] = append([]string{siteAddressWarning}, warnings...)
}

// noAreasWarning is the Status line while a visit at the customer's address
// is offered but no postcode check can run.
const noAreasWarning = "No published areas: visits at the customer's address are booked without a postcode check."

// statusAreas adds what the Status tab shows about coverage: the area type,
// how many published areas it holds and a warning when an at-customer service
// exists but the postcode check is off. The areas are read only when such a
// service exists.
func statusAreas(out map[string]any) {
	visits, _ := out["visit_services"].(float64)
	delete(out, "visit_services")
	set := loadSettings()
	areas := map[string]any{"type": set.AreaType, "count": 0, "warning": ""}
	if visits > 0 {
		list, ok := currentAreas(set)
		areas["count"] = len(list)
		if !ok || !anyPrefix(list) {
			areas["warning"] = noAreasWarning
		}
	}
	out["areas"] = areas
}
