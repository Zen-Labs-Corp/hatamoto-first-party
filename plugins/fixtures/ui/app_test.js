// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");

const { isOwner, dateLabel, stateLabel, syncLabel, TABS } = require("./app.js");

assert.deepEqual(TABS, ["fixtures", "competitions", "sides"]);

assert.equal(dateLabel("2026-12-13T14:00:00Z", "Europe/London"), "Sun 13 Dec 14:00");
assert.equal(dateLabel("2026-07-11T13:00:00Z", "Europe/London"), "Sat 11 Jul 14:00");
assert.equal(dateLabel("2026-07-11T13:00:00Z", "UTC"), "Sat 11 Jul 13:00");
assert.equal(dateLabel("2026-07-11T13:00:00Z", ""), "Sat 11 Jul 13:00");
assert.equal(dateLabel("2026-07-11T13:00:00Z", "Not/AZone"), "Sat 11 Jul 13:00");
assert.equal(dateLabel("nope", "UTC"), "");
assert.equal(dateLabel("2026-07-11T23:30:00Z", "Europe/London"), "Sun 12 Jul 00:30");

assert.equal(stateLabel("scheduled", ""), "scheduled");
assert.equal(stateLabel("postponed", "waterlogged"), "postponed · waterlogged");
assert.equal(stateLabel("postponed", null), "postponed");
assert.equal(stateLabel("scheduled", "ignored"), "scheduled");

assert.equal(syncLabel("none", null), "");
assert.equal(syncLabel("", null), "");
assert.equal(syncLabel("create", null), "pending");
assert.equal(syncLabel("update", null), "pending");
assert.equal(syncLabel("error", "rate_limited"), "not written: rate_limited");

assert.equal(isOwner({ role: "owner" }), true);
assert.equal(isOwner({ role: "editor" }), false);
assert.equal(isOwner(null), false);
console.log("ok");
