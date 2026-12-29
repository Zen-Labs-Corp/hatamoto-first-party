// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");

// A minimal fake DOM, enough for toolbar() and copyField().
class Node {
  constructor(tag) { this.tag = tag; this.children = []; }
  append(...kids) { this.children.push(...kids); }
  addEventListener() {}
  find(pred, out = []) {
    if (pred(this)) out.push(this);
    for (const c of this.children) if (typeof c !== "string") c.find(pred, out);
    return out;
  }
}
global.document = { createElement: (tag) => new Node(tag) };
const { emailsLabel, sinceLabel, parseLabels, planLabel, csvPath, canDelete, TABS, toolbar, copyField, signInNotice, siteAddressNotice } = require("./app.js");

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
assert.equal(planLabel({ plan_status: "active", tier_slug: "box", tier_name: "Box", plan_interval: "quarter" }, now), "Box, every 3 months");
assert.equal(planLabel({ plan_status: "trialing", tier_slug: "pro", plan_interval: "month" }, now), "pro, monthly");
assert.equal(planLabel({ plan_status: "past_due", tier_slug: "pro", tier_name: "Pro" }, now), "Pro, payment failed");
assert.equal(planLabel({ plan_status: "canceled", tier_name: "Pro", plan_interval: "year", current_period_end: "2027-04-01T00:00:00Z" }, now), "Pro, yearly");
assert.equal(planLabel({ plan_status: "canceled", tier_name: "Pro", current_period_end: "2027-03-01T00:00:00Z" }, now), "Free");
assert.equal(planLabel({ plan_status: "active", tier_name: "Pro", plan_interval: "year", comp_until: "2027-04-02T23:59:59Z" }, now), "Pro, yearly");

assert.equal(canDelete({ role: "owner" }), true);
assert.equal(canDelete({ role: "editor" }), false);
assert.equal(canDelete(null), false);

assert.equal(csvPath(), "/api/v1/p/members/admin/members.csv");
assert.deepEqual(TABS, ["members", "people", "directory", "deliveries", "emails", "podcast", "tiers", "renewals", "courses", "import", "dashboard"]);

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

// Every toolbar control is named by a label tied to its id.
const bar = toolbar();
const controls = bar.find((n) => n.tag === "select" || (n.tag === "input" && !["hidden", "radio", "checkbox"].includes(n.type)));
assert.equal(controls.length, 3);
const labels = bar.find((n) => n.tag === "label");
for (const c of controls) {
  assert.ok(c.id, "control has an id");
  const l = labels.find((x) => x.htmlFor === c.id);
  assert.ok(l && l.textContent, `label for ${c.id}`);
}
const field = copyField("/x");
assert.equal(field.tag, "label");
assert.equal(field.find((n) => n.tag === "input").length, 1);
assert.equal(field.find((n) => n.tag === "span")[0].textContent, "CSV address");
assert.equal(copyField("/x", "Other").find((n) => n.tag === "span")[0].textContent, "Other");

for (const tab of ["members", "tiers", "emails"]) assert.equal(signInNotice({ sign_in: false }, tab), true);
for (const tab of ["podcast", "people", "dashboard"]) assert.equal(signInNotice({ sign_in: false }, tab), false);
assert.equal(signInNotice({ sign_in: true }, "members"), false);
assert.equal(signInNotice({}, "members"), false);
assert.equal(signInNotice(null, "members"), false);

assert.equal(siteAddressNotice({ site_address: false }), true);
assert.equal(siteAddressNotice({ site_address: true }), false);
assert.equal(siteAddressNotice({}), false);
assert.equal(siteAddressNotice(null), false);
