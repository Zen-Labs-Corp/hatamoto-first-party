package main

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/stripe", serveStripeAdmin) }

// webhookPath is where the studio points Stripe's endpoint, relative to the site.
const webhookPath = "/p/class-booking/stripe/webhook"

const lastWebhookSQL = `SELECT to_jsonb((SELECT max(received_at) FROM cb_webhook_events))`

// serveStripeAdmin is GET /admin/stripe: whether the keys are set, the mode,
// when a webhook was last seen and what to enter in Stripe. It never returns
// a secret or any part of one. Owner only.
func serveStripeAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !owner(r) {
		return forbidden()
	}
	c, err := loadStripeConfig()
	if err != nil {
		logStep("stripe admin", err)
		return unavailable()
	}
	ensureStripeMode(c)
	var last *time.Time
	if err := dbJSON(lastWebhookSQL, &last); err != nil {
		logStep("stripe admin events", err)
		return unavailable()
	}
	pending := 0
	if ps, err := loadProducts(); err != nil {
		logStep("stripe admin products", err)
	} else {
		for _, p := range ps {
			if p.Active && !strings.HasPrefix(p.AppliesTo, "room:") && !p.sellable() {
				pending++
			}
		}
	}
	events := make([]string, 0, len(hookTypes))
	for typ := range hookTypes {
		events = append(events, typ)
	}
	sort.Strings(events)
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "secret_key_set": c.SecretKey != "", "webhook_secret_set": c.WebhookSecret != "", "ready": c.ready(),
		"mode": c.mode(), "last_webhook_at": last, "webhook_path": webhookPath, "events": events, "products_pending": pending,
	})
}
