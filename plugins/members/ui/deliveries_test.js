// Run with: node ui/deliveries_test.js
// Loads ui/deliveries.js without a DOM and checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");
const d = require("./deliveries.js");

assert.equal(d.countsLine({ to_send: 12, to_collect: 3, sent: 5, collected: 2, hold: 1, problem: 2 }), "To send 12 · To collect 3 · Sent 7 · Problems 3");
assert.equal(d.countsLine(undefined), "To send 0 · To collect 0 · Sent 0 · Problems 0");
assert.equal(d.listCounts({ to_send: 1, to_collect: 2, sent: 3, problems: 4 }), "To send 1 · To collect 2 · Sent 3 · Problems 4");

// itemAction: each of the six states, open run.
assert.deepEqual(d.itemAction({ state: "to_send" }), { actions: [{ label: "Mark sent", op: "sent" }] });
assert.deepEqual(d.itemAction({ state: "sent", mailed: true }), { note: "Sent" });
assert.deepEqual(d.itemAction({ state: "sent", mailed: false }), { actions: [{ label: "Send mail", op: "sent" }], note: "Sent" });
assert.deepEqual(d.itemAction({ state: "to_collect" }), { actions: [{ label: "Send \"ready\"", op: "ready" }, { label: "Mark collected", op: "collected" }] });
assert.deepEqual(d.itemAction({ state: "to_collect", ready_mailed: true }), { actions: [{ label: "Mark collected", op: "collected" }] });
assert.deepEqual(d.itemAction({ state: "collected" }), { note: "Collected" });
assert.deepEqual(d.itemAction({ state: "hold" }), { note: "Hold (payment failed)" });
assert.deepEqual(d.itemAction({ state: "problem", reason: "no_address" }), { note: "No address" });
assert.deepEqual(d.itemAction({ state: "problem", reason: "outside" }), { note: "Outside delivery area" });
assert.deepEqual(d.itemAction({ state: "problem" }), { note: "Problem" });
// A closed run has notes only.
for (const state of ["to_send", "sent", "to_collect", "collected", "hold", "problem"]) {
  const a = d.itemAction({ state, mailed: false }, true);
  assert.equal(a.actions, undefined, state);
  assert.ok(a.note, state);
}

assert.equal(d.shipTo({ method: "pickup", line1: "ignored" }), "Pickup");
assert.equal(d.shipTo({ method: "delivery", name_to: "Ada L", line1: "1 High St", line2: "", city: "Town", postcode: "X1 2YZ", country: "GB" }), "Ada L, 1 High St, Town, X1 2YZ, GB");
assert.equal(d.shipTo({ method: "delivery" }), "");

assert.equal(d.dateOnly("2027-06-30T05:00:00Z"), "2027-06-30");
assert.equal(d.dateOnly(null), "");

console.log("deliveries ok");
