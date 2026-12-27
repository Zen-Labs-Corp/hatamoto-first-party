// Run with: node ui/tiers_test.js
// Loads ui/tiers.js on a minimal fake DOM and checks that every label of the
// New tier form points at an existing control.
"use strict";
const assert = require("node:assert/strict");

function node(tag) {
  return {
    tag, children: [], listeners: {},
    append(...kids) { this.children.push(...kids); },
    replaceChildren(...kids) { this.children = kids; },
    addEventListener(name, fn) { this.listeners[name] = fn; },
  };
}
global.document = { createElement: node };
const T = require("./tiers.js");

const a = T.fieldIds("x");
const b = T.fieldIds("x");
assert.notEqual(a.id, b.id);

assert.deepEqual(T.parseCountries("gb, ie  fr"), ["GB", "IE", "FR"]);
assert.deepEqual(T.parseCountries(" ; "), []);
assert.deepEqual(T.parseCountries(undefined), []);

const tierIn = {
  name: " Box ", benefits: "b", currency: "EUR", monthly: "", quarterly: " 99 ", annual: "", trial: "0", founding: false, cap: "5", order: "1",
  invoice: false, includesDelivery: true, pickupAllowed: true, countries: "gb, ie", pickupText: "desk", perksText: "perks", perksCode: " SPRING ", confirmText: "I agree",
  renewsMonth: "", renewsDay: "", instalments: false,
};
const body = T.tierBody(tierIn);
assert.deepEqual(body, {
  name: "Box", benefits: "b", currency: "EUR", monthly: "", quarterly_amount: "99", annual: "", trial_days: 0, founding: false, founding_cap: 0,
  sort_order: 1, invoice_allowed: false, includes_delivery: true, pickup_allowed: true, delivery_countries: ["GB", "IE"],
  pickup_text: "desk", perks_text: "perks", perks_code: "SPRING", confirm_text: "I agree",
  renews_month: 0, renews_day: 0, instalments_end_at_renewal: false,
  pricing: "single", max_adults: null, min_age: null, max_age: null,
});
const dated = T.tierBody({ ...tierIn, renewsMonth: "9", renewsDay: "1", instalments: true });
assert.deepEqual([dated.renews_month, dated.renews_day, dated.instalments_end_at_renewal], [9, 1, true]);

const family = T.tierBody({ ...tierIn, pricing: "family", maxAdults: " 2 ", minAge: "0", maxAge: "17" });
assert.deepEqual([family.pricing, family.max_adults, family.min_age, family.max_age], ["family", 2, 0, 17]);
assert.equal(T.optInt(""), null);
assert.equal(T.optInt("x"), null);
assert.equal(T.optInt("1.5"), null);
assert.equal(T.optInt(undefined), null);
assert.equal(T.optInt("0"), 0);

function walk(n, out) {
  out.push(n);
  for (const c of n.children || []) if (c && typeof c === "object") walk(c, out);
  return out;
}

(async () => {
  const panel = node("div");
  await globalThis.membersTiers.mount(panel, async () => ({ tiers: [], stripe: null, claims: null }), () => {});
  const open = walk(panel, []).find((n) => n.tag === "button" && n.textContent === "New tier");
  assert.ok(open, "New tier button");
  open.listeners.click();
  const all = walk(panel, []);
  const labels = all.filter((n) => n.tag === "label");
  assert.ok(labels.length >= 10, `labels: ${labels.length}`);
  const invoiceLabel = labels.find((l) => l.textContent === "Members may pay by invoice (needs an annual price)");
  assert.ok(invoiceLabel, "invoice checkbox label");
  const invoiceBox = all.find((n) => n.id === invoiceLabel.htmlFor);
  assert.equal(invoiceBox.type, "checkbox");
  assert.equal(invoiceBox.checked, false);
  const ids = new Set(all.filter((n) => n.tag !== "label" && n.id).map((n) => n.id));
  for (const l of labels) {
    assert.ok(l.htmlFor, `label "${l.textContent}" has no htmlFor`);
    assert.ok(ids.has(l.htmlFor), `label "${l.textContent}" points at no control`);
  }
  assert.equal(ids.size, labels.length);
  console.log("tiers_test ok");
})();
