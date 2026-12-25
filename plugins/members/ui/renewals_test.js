// Run with: node ui/renewals_test.js
// Loads ui/renewals.js without a DOM and checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");
const r = require("./renewals.js");

assert.equal(r.summary({ due_30: 18, due_60: 27, due_90: 41, grace: 6, lapsed_year: 9 }),
  "18 due in 30 days · 27 due in 60 days · 41 due in 90 days · 6 in grace · 9 lapsed this year");
assert.equal(r.summary(undefined), "0 due in 30 days · 0 due in 60 days · 0 due in 90 days · 0 in grace · 0 lapsed this year");
assert.equal(r.summary({ due_30: 1234 }).startsWith("1,234 due"), true);

assert.equal(r.stateLabel({ state: "grace", grace_days_left: 3 }), "grace, 3 days left");
assert.equal(r.stateLabel({ state: "grace", grace_days_left: 1 }), "grace, 1 day left");
assert.equal(r.stateLabel({ state: "grace" }), "grace");
assert.equal(r.stateLabel({ state: "lapsed", grace_days_left: 4 }), "lapsed");
assert.equal(r.stateLabel({}), "");

assert.deepEqual(r.rowCells({ label: "Acme Ltd", tier: "Full", ends: "2027-04-01", pays_by: "invoice", state: "reminder sent" }),
  ["Acme Ltd", "Full", "2027-04-01", "invoice", "reminder sent"]);
assert.deepEqual(r.rowCells({}), ["", "", "", "", ""]);

assert.equal(r.fmtMoney(48000, "gbp"), "GBP 480");
assert.equal(r.fmtMoney(48050, "GBP"), "GBP 480.50");
assert.equal(r.fmtMoney(5000, "JPY"), "JPY 5,000");
assert.deepEqual(r.duesCells([{ tier: "Full", currency: "GBP", amount: 96000 }]), [["Full", "GBP 960"]]);
assert.deepEqual(r.duesCells(undefined), []);

console.log("renewals ok");
