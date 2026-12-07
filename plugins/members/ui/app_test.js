// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");
const { emailsLabel, sinceLabel, parseLabels, planLabel, csvPath, canDelete, TABS } = require("./app.js");

assert.equal(emailsLabel(2, 3), "2 of 3");
assert.deepEqual(parseLabels(" a, b ,,a"), ["a", "b"]);
assert.deepEqual(parseLabels(""), []);

const now = "2027-03-10T12:00:00Z";
assert.equal(sinceLabel("2027-03-10T01:00:00Z", now), "today");
assert.equal(sinceLabel("2027-03-09T01:00:00Z", now), "yesterday");
assert.equal(sinceLabel("2027-03-05T12:00:00Z", now), "5 days ago");
assert.equal(sinceLabel("2026-11-02T08:00:00Z", now), "2026-11-02");
assert.equal(sinceLabel("garbage", now), "");

assert.equal(planLabel({ comp_until: "2027-04-02T23:59:59Z" }, now), "Comp, ends Apr 2");
assert.equal(planLabel({ comp_until: "2027-03-01T23:59:59Z" }, now), "Free");
assert.equal(planLabel({ comp_until: null }, now), "Free");
assert.equal(planLabel({}, now), "Free");
assert.equal(planLabel({ comp_tier: "pro", comp_until: null }, now), "Comp");
assert.equal(planLabel({ plan_status: "active", tier_slug: "pro", tier_name: "Pro", plan_interval: "year" }, now), "Pro, yearly");
assert.equal(planLabel({ plan_status: "trialing", tier_slug: "pro", plan_interval: "month" }, now), "pro, monthly");
assert.equal(planLabel({ plan_status: "past_due", tier_slug: "pro", tier_name: "Pro" }, now), "Pro, payment failed");
assert.equal(planLabel({ plan_status: "canceled", tier_name: "Pro", plan_interval: "year", current_period_end: "2027-04-01T00:00:00Z" }, now), "Pro, yearly");
assert.equal(planLabel({ plan_status: "canceled", tier_name: "Pro", current_period_end: "2027-03-01T00:00:00Z" }, now), "Free");
assert.equal(planLabel({ plan_status: "active", tier_name: "Pro", plan_interval: "year", comp_until: "2027-04-02T23:59:59Z" }, now), "Pro, yearly");

assert.equal(canDelete({ role: "owner" }), true);
assert.equal(canDelete({ role: "editor" }), false);
assert.equal(canDelete(null), false);

assert.equal(csvPath(), "/api/v1/p/members/admin/members.csv");
assert.deepEqual(TABS, ["members", "emails", "tiers", "import", "dashboard"]);

const tiers = require("./tiers.js");
assert.equal(tiers.stripeLabel({ ready: true, mode: "test" }), "Stripe: connected, test mode");
assert.equal(tiers.stripeLabel({ ready: true, mode: "" }), "Stripe: connected");
assert.match(tiers.stripeLabel({ ready: false }), /not set up/);
assert.match(tiers.stripeLabel(undefined), /not set up/);
assert.equal(tiers.waitingLines(undefined).heading, "Payments waiting for a sign-in: 0");
assert.deepEqual(tiers.waitingLines({ total: 3, rows: [{ email: "a***@example.com", tier: "pro", status: "active", created: "2027-01-01", customer_id: "cus_1" }] }).rows,
  [["a***@example.com", "pro", "active", "2027-01-01", "cus_1"]]);
assert.equal(tiers.waitingLines({ total: 3, rows: [{}] }).more, "Showing the newest 1 of 3.");
assert.equal(tiers.waitingLines({ total: 1, rows: [{}] }).more, "");
assert.equal(tiers.syncMessage({ synced: true }, false), "Tier synced with Stripe.");
assert.equal(tiers.syncMessage({ synced: true }, true), "Tier saved. Tier synced with Stripe.");
assert.match(tiers.syncMessage({ reason: "again" }), /press Sync again/);
assert.match(tiers.syncMessage({ reason: "not_configured" }), /not set up/);
assert.match(tiers.syncMessage({ reason: "refused" }), /refused/);
assert.match(tiers.syncMessage({}), /could not be reached/);
assert.equal(tiers.keyMessage({ ok: true }), "Stripe accepted the key.");
assert.equal(tiers.keyMessage({ ok: false, reason: "refused" }), "Stripe refused the key.");
assert.equal(tiers.keyMessage({ ok: false, reason: "not_configured" }), "No key is saved yet.");
assert.equal(tiers.keyMessage({ ok: false, reason: "down" }), "Could not reach Stripe.");
assert.equal(tiers.priceLabel("EUR", "9.50"), "EUR 9.50");
assert.equal(tiers.priceLabel("EUR", ""), "-");
assert.equal(tiers.foundingLabel({ founding: true, founding_cap: 50 }), "50 seats");
assert.equal(tiers.foundingLabel({ founding: false }), "-");
assert.equal(tiers.trialLabel(14), "14 days");
assert.equal(tiers.trialLabel(0), "-");
console.log("members ui: ok");
