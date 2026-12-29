package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fullEvent(t *testing.T, name string) stripeEvent {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "stripe_full", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var ev stripeEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	return ev
}

// TestExportMeCarriesPlan guards the plan part of the export statement.
func TestExportMeCarriesPlan(t *testing.T) {
	for _, want := range []string{"'plan'", "'current_period_end'", "'status', plan_status", "'tier', tier_slug"} {
		if !strings.Contains(sqlExportMe, want) {
			t.Errorf("sqlExportMe lacks %s", want)
		}
	}
}

// TestMapEventFullStripeShape runs the mapper over events as Stripe sends them
// (every field, not the trimmed ones of testdata/events).
func TestMapEventFullStripeShape(t *testing.T) {
	for _, name := range []string{"checkout_completed", "invoice_paid", "invoice_payment_failed", "subscription_deleted", "subscription_updated"} {
		t.Run(name, func(t *testing.T) {
			ev := fullEvent(t, name)
			p, handled, err := mapEvent(ev)
			if err != nil || !handled {
				t.Fatalf("handled %v err %v", handled, err)
			}
			if p.EventAt != 1800000000 {
				t.Errorf("event_at %d", p.EventAt)
			}
			switch name {
			case "subscription_deleted":
				var o struct {
					EndedAt int64 `json:"ended_at"`
				}
				if err := json.Unmarshal(ev.Data.Object, &o); err != nil || o.EndedAt == 0 {
					t.Fatalf("fixture ended_at %d err %v", o.EndedAt, err)
				}
				if p.Status != "canceled" || p.PeriodEnd == nil || *p.PeriodEnd != o.EndedAt {
					t.Errorf("status %q period end %v", p.Status, p.PeriodEnd)
				}
			case "invoice_payment_failed":
				if !p.PastDue {
					t.Errorf("past_due not set: %+v", p)
				}
			case "invoice_paid":
				if !p.ExtendOnly || p.Invoice == nil {
					t.Errorf("extend_only %v invoice %v", p.ExtendOnly, p.Invoice)
				}
			case "subscription_updated":
				if p.Status != "past_due" || !p.Ours {
					t.Errorf("status %q ours %v", p.Status, p.Ours)
				}
			case "checkout_completed":
				if !p.Ours || p.Match != "email" || p.Tier == "" {
					t.Errorf("patch %+v", p)
				}
			}
		})
	}
}
