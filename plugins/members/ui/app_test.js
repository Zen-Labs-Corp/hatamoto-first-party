// Run with: node ui/app_test.js
// Loads ui/app.js without a DOM (the page wiring only starts in a browser) and
// checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");
const { emailsLabel, sinceLabel, parseLabels, planLabel, csvPath, TABS } = require("./app.js");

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

assert.equal(csvPath(), "/api/v1/p/members/admin/members.csv");
assert.deepEqual(TABS, ["members", "emails"]);
console.log("members ui: ok");
